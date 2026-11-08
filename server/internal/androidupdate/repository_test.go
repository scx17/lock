package androidupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quizlock.local/server/internal/storage"
)

func fixture(t *testing.T, code string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "update-"+code+".apk"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestInspectSignedAPKAndRejectOtherPackages(t *testing.T) {
	info, err := Inspect(filepath.Join("testdata", "update-42.apk"))
	if err != nil || info.PackageName != PackageName || info.VersionCode != 42 || info.VersionName != "0.2.1-dev" || info.MinSDK != 30 || len(info.SignerSHA256) != 64 {
		t.Fatal(info, err)
	}
	if _, err := Inspect(filepath.Join("testdata", "update-44.apk")); err == nil {
		t.Fatal("接受了其他包名的 APK")
	}
	directory := t.TempDir()
	filename := filepath.Join(directory, "corrupt.apk")
	raw := fixture(t, "42")
	raw[80] ^= 1
	if err := os.WriteFile(filename, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(filename); err == nil {
		t.Fatal("接受了被篡改的 APK")
	}
	reader, err := zip.NewReader(bytes.NewReader(fixture(t, "42")), int64(len(fixture(t, "42"))))
	if err != nil {
		t.Fatal(err)
	}
	var unsigned bytes.Buffer
	writer := zip.NewWriter(&unsigned)
	for _, entry := range reader.File {
		input, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		output, err := writer.Create(entry.Name)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(output, input)
		input.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, unsigned.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(filename); err == nil || !strings.Contains(err.Error(), "签名") {
		t.Fatal("没有拒绝清单正确但签名缺失的 APK", err)
	}
	if err := os.WriteFile(filename, []byte("not an apk"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(filename); err == nil {
		t.Fatal("接受了非 APK 文件")
	}
}

func TestPublishDownloadWithdrawAndDuplicateRollback(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	repository := Repository{Store: store}
	if current, err := repository.Current(ctx); err != nil || current != nil {
		t.Fatal(current, err)
	}
	raw := fixture(t, "42")
	release, err := repository.Publish(ctx, "真实 APK 夹具", bytes.NewReader(raw))
	hash := sha256.Sum256(raw)
	if err != nil || release.Format != 1 || release.Size != int64(len(raw)) || release.SHA256 != hex.EncodeToString(hash[:]) {
		t.Fatal(release, err)
	}
	if _, err := repository.Publish(ctx, "重复版本", bytes.NewReader(raw)); err == nil {
		t.Fatal("接受了重复 versionCode")
	}
	if current, err := repository.Current(ctx); err != nil || current.ID != release.ID {
		t.Fatal("失败发布改变了当前版本", current, err)
	}
	file, current, err := repository.OpenCurrent(ctx, release.ID)
	if err != nil || current.ID != release.ID {
		t.Fatal(current, err)
	}
	downloaded, err := io.ReadAll(file)
	file.Close()
	if err != nil || !bytes.Equal(downloaded, raw) {
		t.Fatal("下载内容与发布不一致", err)
	}
	second, err := repository.Publish(ctx, "下一版本", bytes.NewReader(fixture(t, "43")))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repository.OpenCurrent(ctx, release.ID); err == nil {
		t.Fatal("旧版本仍可开始下载")
	}
	if err := repository.Withdraw(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repository.OpenCurrent(ctx, second.ID); err == nil {
		t.Fatal("撤回版本仍可下载")
	}
	if current, err := repository.Current(ctx); err != nil || current != nil {
		t.Fatal(current, err)
	}
	items, err := repository.List(ctx)
	if err != nil || len(items) != 2 || items[0].Active || items[1].Active {
		t.Fatal(items, err)
	}
	var windows int
	if err := store.DB.QueryRow("SELECT count(*) FROM client_releases").Scan(&windows); err != nil || windows != 0 {
		t.Fatal("Android 发布改变了 Windows 发布记录", err)
	}
}
