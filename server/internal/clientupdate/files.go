package clientupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

type Plan struct {
	Release        Manifest `json:"release"`
	CurrentVersion string   `json:"currentVersion"`
}

type Result struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

type Health struct {
	Version string `json:"version"`
	PID     int    `json:"pid"`
}

func WriteJSON(filename string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(filename), ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(raw)
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filename)
}

func ReadJSON(filename string, value any) error {
	file, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, (32<<10)+1))
	if err != nil || len(raw) > 32<<10 {
		return errors.New("更新状态文件过大或无法读取")
	}
	return json.Unmarshal(raw, value)
}

func VerifyFile(filename string, m Manifest) error {
	file, err := os.Open(filename)
	if err != nil {
		return errors.New("更新包尚未准备好")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != m.Size {
		return errors.New("更新包大小校验失败")
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil || hex.EncodeToString(hash.Sum(nil)) != m.SHA256 {
		return errors.New("更新包SHA-256校验失败")
	}
	return ValidateArchive(filename, m.Version)
}
