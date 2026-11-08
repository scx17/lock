package androidupdate

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/avast/apkparser"
	"github.com/avast/apkverifier"
	"github.com/google/uuid"
	"quizlock.local/server/internal/clientupdate"
	"quizlock.local/server/internal/storage"
)

const PackageName = "cn.quizlock.android"
const MaxPackageSize int64 = 128 << 20

var idPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

type Release struct {
	Format       int       `json:"format"`
	ID           string    `json:"id"`
	PackageName  string    `json:"packageName"`
	VersionName  string    `json:"versionName"`
	VersionCode  int64     `json:"versionCode"`
	MinSDK       int       `json:"minSdk"`
	Size         int64     `json:"size"`
	SHA256       string    `json:"sha256"`
	SignerSHA256 string    `json:"signerSha256"`
	Notes        string    `json:"notes"`
	PublishedAt  time.Time `json:"publishedAt"`
	Active       bool      `json:"active"`
}

type Repository struct{ Store *storage.Store }

type manifest struct {
	Release
	seen bool
}

func (m *manifest) EncodeToken(token xml.Token) error {
	start, ok := token.(xml.StartElement)
	if !ok {
		return nil
	}
	if start.Name.Local != "manifest" && start.Name.Local != "uses-sdk" {
		return nil
	}
	if start.Name.Local == "manifest" {
		if m.seen {
			return errors.New("APK 包含重复的清单根元素")
		}
		m.seen = true
	}
	for _, attr := range start.Attr {
		switch attr.Name.Local {
		case "package":
			m.PackageName = attr.Value
		case "versionName":
			m.VersionName = attr.Value
		case "versionCode":
			value, err := strconv.ParseInt(attr.Value, 0, 64)
			if err != nil {
				return errors.New("APK 版本编号无效")
			}
			m.VersionCode = value
		case "versionCodeMajor", "split":
			if attr.Value != "" && attr.Value != "0" && attr.Value != "0x00000000" {
				return errors.New("请上传单一基础 APK，不支持拆分包或扩展版本编号")
			}
		case "minSdkVersion":
			value, err := strconv.ParseInt(attr.Value, 0, 32)
			if err != nil || value < 1 {
				return errors.New("APK 最低系统版本无效")
			}
			m.MinSDK = int(value)
		}
	}
	return nil
}
func (m *manifest) Flush() error { return nil }

// Inspect 在签发更新元数据前校验真实 APK，版本和签名不采信表单字段。
func Inspect(filename string) (Release, error) {
	archive, err := zip.OpenReader(filename)
	if err != nil {
		return Release{}, errors.New("文件不是有效 APK")
	}
	defer archive.Close()
	if len(archive.File) > 100000 {
		return Release{}, errors.New("APK 条目过多")
	}
	manifests := 0
	var unpacked uint64
	for _, file := range archive.File {
		if file.UncompressedSize64 > 512<<20 || unpacked > (512<<20)-file.UncompressedSize64 {
			return Release{}, errors.New("APK 解压体积超过限制")
		}
		unpacked += file.UncompressedSize64
		if file.Name == "AndroidManifest.xml" {
			manifests++
			if file.UncompressedSize64 > 1<<20 {
				return Release{}, errors.New("APK 清单过大")
			}
		}
		if file.Name == "resources.arsc" && file.UncompressedSize64 > 32<<20 {
			return Release{}, errors.New("APK 资源表过大")
		}
	}
	if manifests != 1 {
		return Release{}, errors.New("APK 必须包含唯一的 AndroidManifest.xml")
	}
	metadata := manifest{Release: Release{MinSDK: 1}}
	zipErr, _, manifestErr := apkparser.ParseApk(filename, &metadata)
	if zipErr != nil || manifestErr != nil || !metadata.seen {
		return Release{}, errors.New("无法解析 APK 清单")
	}
	if metadata.PackageName != PackageName || !clientupdate.ValidVersion(metadata.VersionName) || metadata.VersionCode < 1 || metadata.VersionCode > 2100000000 {
		return Release{}, errors.New("APK 包名或版本无效，请上传本项目的完整 Android 安装包")
	}
	verified, err := apkverifier.Verify(filename, nil)
	if err != nil || verified.SigningSchemeId < 2 || len(verified.SignerCerts) != 1 || len(verified.SignerCerts[0]) == 0 {
		return Release{}, errors.New("APK 签名校验失败，需使用单一证书和 v2 或更新签名方案")
	}
	hash := sha256.Sum256(verified.SignerCerts[0][0].Raw)
	metadata.SignerSHA256 = hex.EncodeToString(hash[:])
	return metadata.Release, nil
}

func (r Repository) packagePath(id string) string {
	return filepath.Join(r.Store.DataDir, "android-updates", id+".apk")
}

func (r Repository) Publish(ctx context.Context, notes string, source io.Reader) (Release, error) {
	if len(notes) > 8000 {
		return Release{}, errors.New("更新说明不能超过8000字节")
	}
	directory := filepath.Join(r.Store.DataDir, "android-updates")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return Release{}, err
	}
	file, err := os.CreateTemp(directory, "upload-*.apk")
	if err != nil {
		return Release{}, err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	hash := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(source, MaxPackageSize+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil || size == 0 || size > MaxPackageSize {
		return Release{}, errors.New("APK 上传不完整或超过128MiB")
	}
	release, err := Inspect(temporary)
	if err != nil {
		return Release{}, err
	}
	release.Format, release.ID, release.Size = 1, strings.ReplaceAll(uuid.NewString(), "-", ""), size
	release.SHA256, release.Notes, release.PublishedAt, release.Active = hex.EncodeToString(hash.Sum(nil)), notes, time.Now().UTC(), true
	target := r.packagePath(release.ID)
	if err := os.Rename(temporary, target); err != nil {
		return Release{}, err
	}
	committed := false
	defer func() {
		if !committed {
			os.Remove(target)
		}
	}()
	tx, err := r.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return Release{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE android_releases SET active=0 WHERE active=1"); err != nil {
		return Release{}, err
	}
	raw, _ := json.Marshal(release)
	if _, err := tx.ExecContext(ctx, "INSERT INTO android_releases(id,version_code,release_json,active) VALUES(?,?,?,1)", release.ID, release.VersionCode, string(raw)); err != nil {
		return Release{}, errors.New("该 APK 版本编号已发布，请递增 versionCode 后重新构建")
	}
	if err := tx.Commit(); err != nil {
		return Release{}, err
	}
	committed = true
	return release, nil
}

func (r Repository) List(ctx context.Context) ([]Release, error) {
	rows, err := r.Store.DB.QueryContext(ctx, "SELECT release_json,active FROM android_releases ORDER BY rowid DESC LIMIT 50")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Release{}
	for rows.Next() {
		var raw string
		var item Release
		var active bool
		if err := rows.Scan(&raw, &active); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			return nil, err
		}
		item.Active = active
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r Repository) Current(ctx context.Context) (*Release, error) {
	var raw string
	err := r.Store.DB.QueryRowContext(ctx, "SELECT release_json FROM android_releases WHERE active=1").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result Release
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (r Repository) Withdraw(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return errors.New("版本标识无效")
	}
	_, err := r.Store.DB.ExecContext(ctx, "UPDATE android_releases SET active=0 WHERE id=?", id)
	return err
}

func (r Repository) OpenCurrent(ctx context.Context, id string) (*os.File, *Release, error) {
	release, err := r.Current(ctx)
	if err != nil || release == nil || release.ID != id {
		return nil, nil, os.ErrNotExist
	}
	file, err := os.Open(r.packagePath(id))
	return file, release, err
}
