package clientupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"quizlock.local/server/internal/storage"
)

type Repository struct {
	Store      *storage.Store
	PrivateKey ed25519.PrivateKey
}

type Release struct {
	Manifest
	Active bool `json:"active"`
}

func (r Repository) packagePath(id string) string {
	return filepath.Join(r.Store.DataDir, "client-updates", id+".zip")
}

func (r Repository) Publish(ctx context.Context, version, notes string, source io.Reader) (Manifest, error) {
	if !ValidVersion(version) || len(notes) > 8000 {
		return Manifest{}, errors.New("请填写完整版本号（例如0.7.0）及不超过8000字节的更新说明")
	}
	if len(r.PrivateKey) != ed25519.PrivateKeySize {
		return Manifest{}, errors.New("请先配置授权签发私钥，再发布客户端更新")
	}
	directory := filepath.Join(r.Store.DataDir, "client-updates")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return Manifest{}, err
	}
	file, err := os.CreateTemp(directory, "upload-*.zip")
	if err != nil {
		return Manifest{}, err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	hash := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(source, MaxPackageSize+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil || size == 0 || size > MaxPackageSize {
		return Manifest{}, errors.New("更新包上传不完整或超过512MiB")
	}
	if err := ValidateArchive(temporary, version); err != nil {
		return Manifest{}, err
	}
	m, err := Sign(Manifest{ID: strings.ReplaceAll(uuid.NewString(), "-", ""), Version: version, Platform: Platform, Size: size, SHA256: hex.EncodeToString(hash.Sum(nil)), Notes: notes, PublishedAt: time.Now().UTC()}, r.PrivateKey)
	if err != nil {
		return Manifest{}, err
	}
	target := r.packagePath(m.ID)
	if err := os.Rename(temporary, target); err != nil {
		return Manifest{}, err
	}
	committed := false
	defer func() {
		if !committed {
			os.Remove(target)
		}
	}()
	tx, err := r.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return Manifest{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE client_releases SET active=0 WHERE platform=? AND active=1", Platform); err != nil {
		return Manifest{}, err
	}
	raw, _ := json.Marshal(m)
	if _, err := tx.ExecContext(ctx, "INSERT INTO client_releases(id,version,platform,manifest_json,active) VALUES(?,?,?,?,1)", m.ID, m.Version, m.Platform, string(raw)); err != nil {
		return Manifest{}, errors.New("此版本已经发布，请使用新的版本号")
	}
	if err := tx.Commit(); err != nil {
		return Manifest{}, err
	}
	committed = true
	return m, nil
}

func (r Repository) List(ctx context.Context) ([]Release, error) {
	rows, err := r.Store.DB.QueryContext(ctx, "SELECT manifest_json,active FROM client_releases ORDER BY rowid DESC LIMIT 50")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Release{}
	for rows.Next() {
		var raw string
		var item Release
		if err := rows.Scan(&raw, &item.Active); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &item.Manifest); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r Repository) Current(ctx context.Context) (*Manifest, error) {
	var raw string
	err := r.Store.DB.QueryRowContext(ctx, "SELECT manifest_json FROM client_releases WHERE platform=? AND active=1", Platform).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result Manifest
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (r Repository) Withdraw(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return errors.New("版本标识无效")
	}
	_, err := r.Store.DB.ExecContext(ctx, "UPDATE client_releases SET active=0 WHERE id=?", id)
	return err
}

func (r Repository) OpenCurrent(ctx context.Context, id string) (*os.File, *Manifest, error) {
	m, err := r.Current(ctx)
	if err != nil || m == nil || m.ID != id {
		return nil, nil, os.ErrNotExist
	}
	file, err := os.Open(r.packagePath(m.ID))
	if err != nil {
		return nil, nil, err
	}
	return file, m, nil
}
