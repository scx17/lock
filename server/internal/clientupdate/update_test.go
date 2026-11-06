package clientupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"quizlock.local/server/internal/storage"
)

func packageFixture(t *testing.T, version string, extra map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, name := range requiredFiles {
		file, err := writer.Create("QuizLock/" + name)
		if err != nil {
			t.Fatal(err)
		}
		content := []byte("测试程序内容 " + version)
		if name == "version.json" {
			content, _ = json.Marshal(PackageInfo{Version: version, Platform: Platform, PackageFormat: 1})
		}
		if _, err := file.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range extra {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func manifestFixture(t *testing.T, raw []byte, key ed25519.PrivateKey) Manifest {
	t.Helper()
	hash := sha256.Sum256(raw)
	m, err := Sign(Manifest{ID: strings.Repeat("a", 32), Version: "0.7.0", Platform: Platform, Size: int64(len(raw)), SHA256: hex.EncodeToString(hash[:]), PublishedAt: time.Now().UTC()}, key)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestVersionOrderingAndSignedManifest(t *testing.T) {
	for _, pair := range [][2]string{{"0.10.0", "0.9.0"}, {"1.0.0", "1.0.0-rc.2"}, {"1.0.0-rc.10", "1.0.0-rc.2"}} {
		if !Newer(pair[0], pair[1]) || Newer(pair[1], pair[0]) {
			t.Fatal("版本顺序错误", pair)
		}
	}
	for _, version := range []string{"1.0", "v1.0.0", "1.0.0-01", "../1.0.0", "1.0.0;exit"} {
		if ValidVersion(version) {
			t.Fatal("接受了无效版本", version)
		}
	}
	if Newer("1.0.0+second", "1.0.0+first") || Newer("1.0.0", "dev") {
		t.Fatal("相同版本或未知当前版本被升级")
	}
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	m := manifestFixture(t, []byte("测试数据"), private)
	if err := Verify(m, public); err != nil {
		t.Fatal(err)
	}
	m.Version = "99.0.0"
	if Verify(m, public) == nil {
		t.Fatal("接受了被篡改的版本")
	}
	m = manifestFixture(t, []byte("测试数据"), private)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if Verify(m, other) == nil {
		t.Fatal("接受了其他发行者签名")
	}
	m.Signature = ""
	raw, _ := json.Marshal(m)
	m.Signature = base64.RawURLEncoding.EncodeToString(ed25519.Sign(private, raw))
	if Verify(m, public) == nil {
		t.Fatal("接受了没有更新签名域的签名")
	}
}

func TestArchiveRejectsUnsafeAndMismatchedPackages(t *testing.T) {
	directory := t.TempDir()
	filename := filepath.Join(directory, "package.zip")
	valid := packageFixture(t, "0.7.0", nil)
	if err := os.WriteFile(filename, valid, 0600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateArchive(filename, "0.7.0"); err != nil {
		t.Fatal(err)
	}
	if ValidateArchive(filename, "0.8.0") == nil {
		t.Fatal("接受了不一致的版本")
	}
	for _, bad := range []string{"QuizLock/../escape.exe", "QuizLock\\Engine\\evil.exe", "QuizLock/Engine/../../escape.exe", "QuizLock/Engine/C:evil.exe", "QuizLock/Engine/CON.txt", "QuizLock/engine/QUIZLOCK-CLIENT.EXE", "QuizLock/Engine/file. ", "QuizLock/runtime/database.sqlite3", "QuizLock/Source/private.pem", "QuizLock/Source/tizhuang-api-key.txt", "outside.exe"} {
		t.Run(bad, func(t *testing.T) {
			os.WriteFile(filename, packageFixture(t, "0.7.0", map[string]string{bad: "不应安装"}), 0600)
			if ValidateArchive(filename, "0.7.0") == nil {
				t.Fatal("接受了不安全路径", bad)
			}
		})
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	header := &zip.FileHeader{Name: "QuizLock/Engine/link"}
	header.SetMode(os.ModeSymlink | 0777)
	file, _ := writer.CreateHeader(header)
	file.Write([]byte("../../outside"))
	writer.Close()
	os.WriteFile(filename, buffer.Bytes(), 0600)
	if ValidateArchive(filename, "0.7.0") == nil {
		t.Fatal("接受了链接")
	}
	if err := os.WriteFile(filename, valid[:len(valid)/2], 0600); err != nil {
		t.Fatal(err)
	}
	if ValidateArchive(filename, "0.7.0") == nil {
		t.Fatal("接受了截断ZIP")
	}
	buffer.Reset()
	writer = zip.NewWriter(&buffer)
	file, _ = writer.CreateRaw(&zip.FileHeader{Name: "QuizLock/Engine/bomb.bin", Method: zip.Store, UncompressedSize64: maxUnpackedSize + 1})
	file.Write(nil)
	writer.Close()
	os.WriteFile(filename, buffer.Bytes(), 0600)
	if ValidateArchive(filename, "0.7.0") == nil {
		t.Fatal("接受了超限的解压体积")
	}
}

func TestPublishWithdrawAndVersionUniqueness(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	r := Repository{Store: store, PrivateKey: private}
	if current, err := r.Current(ctx); err != nil || current != nil {
		t.Fatal(current, err)
	}
	m, err := r.Publish(ctx, "0.7.0", "首个更新版本", bytes.NewReader(packageFixture(t, "0.7.0", nil)))
	if err != nil || Verify(m, public) != nil {
		t.Fatal(m, err)
	}
	file, current, err := r.OpenCurrent(ctx, m.ID)
	if err != nil || current.ID != m.ID {
		t.Fatal(current, err)
	}
	file.Close()
	if _, err := r.Publish(ctx, "0.7.0", "重复", bytes.NewReader(packageFixture(t, "0.7.0", nil))); err == nil {
		t.Fatal("允许重复版本")
	}
	if current, err = r.Current(ctx); err != nil || current.ID != m.ID {
		t.Fatal("失败发布改变了当前版本", current, err)
	}
	if err := r.Withdraw(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if file, _, err := r.OpenCurrent(ctx, m.ID); err == nil {
		file.Close()
		t.Fatal("撤回后还能开始下载")
	}
	items, err := r.List(ctx)
	if err != nil || len(items) != 1 || items[0].Active {
		t.Fatal(items, err)
	}
}

type simulatedService struct {
	root        string
	failVersion string
	stops       int
	starts      int
}

func (s *simulatedService) Stop(context.Context) error  { s.stops++; return nil }
func (s *simulatedService) Start(context.Context) error { s.starts++; return nil }
func (s *simulatedService) Healthy(_ context.Context, version string) error {
	current, err := installedVersion(s.root)
	if err != nil || current != version || version == s.failVersion {
		return errors.New("模拟健康检查失败")
	}
	return nil
}

func TestInstallPreservesDataAndRollsBackStartupFailure(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "rollback"}[failure], func(t *testing.T) {
			base := t.TempDir()
			data, root := filepath.Join(base, "private"), filepath.Join(base, "QuizLock")
			updates := filepath.Join(data, "updates")
			os.MkdirAll(updates, 0700)
			os.Mkdir(root, 0755)
			WriteJSON(filepath.Join(root, "version.json"), PackageInfo{Version: "0.6.0", Platform: Platform, PackageFormat: 1})
			os.WriteFile(filepath.Join(root, "old-only.dll"), []byte("旧程序"), 0644)
			os.WriteFile(filepath.Join(data, "client.sqlite3"), []byte("密码授权题库及作答"), 0600)
			public, private, _ := ed25519.GenerateKey(rand.Reader)
			raw := packageFixture(t, "0.7.0", nil)
			m := manifestFixture(t, raw, private)
			os.WriteFile(filepath.Join(updates, "package.zip"), raw, 0600)
			WriteJSON(filepath.Join(updates, "plan.json"), Plan{Release: m, CurrentVersion: "0.6.0"})
			service := &simulatedService{root: root}
			if failure {
				service.failVersion = "0.7.0"
			}
			err := Install(context.Background(), data, root, public, service)
			if (err != nil) != failure {
				t.Fatal(err)
			}
			current, err := installedVersion(root)
			expected := "0.7.0"
			if failure {
				expected = "0.6.0"
			}
			if err != nil || current != expected {
				t.Fatal(current, err)
			}
			content, _ := os.ReadFile(filepath.Join(data, "client.sqlite3"))
			if string(content) != "密码授权题库及作答" {
				t.Fatal("更新改变了私有数据")
			}
			_, oldErr := os.Stat(filepath.Join(root, "old-only.dll"))
			if failure != (oldErr == nil) {
				t.Fatal("完整替换或回滚未保留正确文件", oldErr)
			}
			var result Result
			if err := ReadJSON(filepath.Join(updates, "result.json"), &result); err != nil || result.Success == failure || result.ID != m.ID {
				t.Fatal(result, err)
			}
			if !failure && (service.starts != 1 || service.stops != 1) {
				t.Fatal("服务操作次数错误", service)
			}
		})
	}
}

func TestInstallRejectsTamperedPackageBeforeStoppingService(t *testing.T) {
	base := t.TempDir()
	data, root := filepath.Join(base, "private"), filepath.Join(base, "QuizLock")
	os.MkdirAll(filepath.Join(data, "updates"), 0700)
	os.Mkdir(root, 0755)
	WriteJSON(filepath.Join(root, "version.json"), PackageInfo{Version: "0.6.0", Platform: Platform, PackageFormat: 1})
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	raw := packageFixture(t, "0.7.0", nil)
	m := manifestFixture(t, raw, private)
	WriteJSON(filepath.Join(data, "updates", "plan.json"), Plan{Release: m, CurrentVersion: "0.6.0"})
	raw[0] ^= 1
	os.WriteFile(filepath.Join(data, "updates", "package.zip"), raw, 0600)
	service := &simulatedService{root: root}
	if Install(context.Background(), data, root, public, service) == nil || service.stops != 0 || service.starts != 0 {
		t.Fatal("篡改包触发了服务操作", service)
	}
}
