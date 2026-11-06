package clientupdate

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const maxUnpackedSize uint64 = 1536 << 20

var requiredFiles = []string{"version.json", "Service/SafeExamBrowser.Service.exe", "Runtime/SafeExamBrowser.exe", "Agent/QuizLock.Agent.exe", "Engine/quizlock-client.exe", "install-client.ps1", "configure-client.ps1", "uninstall-client.ps1"}

func archiveName(file *zip.File) (string, error) {
	name := file.Name
	trimmed := strings.TrimSuffix(name, "/")
	if !strings.HasPrefix(name, "QuizLock/") || strings.ContainsAny(name, "\\:\x00") || path.Clean(trimmed) != trimmed || strings.HasSuffix(trimmed, ".") || file.Mode()&os.ModeSymlink != 0 || (!file.FileInfo().IsDir() && !file.Mode().IsRegular()) {
		return "", fmt.Errorf("更新包包含不安全的路径或链接：%q", name)
	}
	for _, part := range strings.Split(trimmed, "/") {
		if strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") || strings.ContainsAny(part, "<>\"|?*") || strings.ContainsAny(part, "\r\n\t") {
			return "", errors.New("更新包包含无效的 Windows 路径")
		}
		stem := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
		if stem == "CON" || stem == "PRN" || stem == "AUX" || stem == "NUL" || (len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '0' && stem[3] <= '9') {
			return "", errors.New("更新包包含 Windows 保留名称")
		}
	}
	relative := strings.TrimPrefix(trimmed, "QuizLock/")
	if relative == "QuizLock" && file.FileInfo().IsDir() {
		return "", nil
	}
	first := strings.SplitN(relative, "/", 2)[0]
	switch first {
	case "Service", "Runtime", "Agent", "Engine", "Prerequisites", "Licenses", "Source", "version.json", "install-client.ps1", "configure-client.ps1", "uninstall-client.ps1", "SEB-LICENSE.txt", "使用说明.md", "初始题库核对.md", "授权部署说明.md", "版本更新说明.md":
	default:
		return "", errors.New("更新包包含非程序目录或未识别文件")
	}
	if strings.HasSuffix(strings.ToLower(relative), ".pem") || strings.HasSuffix(strings.ToLower(relative), ".key") || strings.EqualFold(path.Base(relative), "tizhuang-api-key.txt") {
		return "", errors.New("更新包不能包含私钥或题库凭据")
	}
	return relative, nil
}

func ValidateArchive(filename, version string) error {
	archive, err := zip.OpenReader(filename)
	if err != nil {
		return errors.New("更新包不是有效的 ZIP 文件")
	}
	defer archive.Close()
	if len(archive.File) == 0 || len(archive.File) > 10000 {
		return errors.New("更新包文件数量无效")
	}
	files := map[string]bool{}
	var total uint64
	var info PackageInfo
	for _, file := range archive.File {
		relative, err := archiveName(file)
		if err != nil {
			return err
		}
		if relative == "" {
			continue
		}
		lower := strings.ToLower(relative)
		if _, exists := files[lower]; exists {
			return errors.New("更新包包含重复路径")
		}
		files[lower] = !file.FileInfo().IsDir()
		if file.UncompressedSize64 > maxUnpackedSize-total {
			return errors.New("更新包解压后过大")
		}
		total += file.UncompressedSize64
		if file.FileInfo().IsDir() {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			return errors.New("无法读取更新包内容")
		}
		if relative == "version.json" {
			raw, readErr := io.ReadAll(io.LimitReader(reader, 4097))
			if readErr != nil || len(raw) > 4096 || json.Unmarshal(raw, &info) != nil {
				reader.Close()
				return errors.New("更新包缺少有效版本信息")
			}
		} else if _, err := io.Copy(io.Discard, reader); err != nil {
			reader.Close()
			return errors.New("更新包内容损坏")
		}
		reader.Close()
	}
	for _, required := range requiredFiles {
		if !files[strings.ToLower(required)] {
			return errors.New("更新包缺少必要程序文件：" + required)
		}
	}
	if !ValidVersion(version) || info.Version != version || info.Platform != Platform || info.PackageFormat != 1 {
		return errors.New("更新包版本、平台或格式与发布信息不一致")
	}
	return nil
}

func extractArchive(filename, destination string) error {
	archive, err := zip.OpenReader(filename)
	if err != nil {
		return err
	}
	defer archive.Close()
	for _, file := range archive.File {
		relative, err := archiveName(file)
		if err != nil {
			return err
		}
		if relative == "" {
			continue
		}
		target := filepath.Join(destination, filepath.FromSlash(relative))
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		source, err := file.Open()
		if err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			source.Close()
			return err
		}
		_, copyErr := io.Copy(output, source)
		closeErr := output.Close()
		source.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
