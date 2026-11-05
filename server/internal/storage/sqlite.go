package storage

import (
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

type Store struct {
	DB      *sql.DB
	DataDir string
}

func OpenSQLite(filename string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filename)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, statement := range []string{"PRAGMA journal_mode=WAL", "PRAGMA foreign_keys=ON", "PRAGMA busy_timeout=5000"} {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			return nil, err
		}
	}
	return db, nil
}

func Open(dataDir string) (*Store, error) {
	db, err := OpenSQLite(filepath.Join(dataDir, "quizlock.sqlite3"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}

	for _, table := range []string{"questions", "question_lessons", "textbooks", "lessons"} {
		for _, operation := range []string{"INSERT", "UPDATE", "DELETE"} {
			statement := fmt.Sprintf("CREATE TRIGGER IF NOT EXISTS catalog_%s_%s AFTER %s ON %s BEGIN UPDATE client_catalog_state SET generation=generation+1 WHERE id=1; END", table, operation, operation, table)
			if _, err := db.Exec(statement); err != nil {
				db.Close()
				return nil, err
			}
		}
	}
	store := &Store{DB: db, DataDir: dataDir}
	for key, count := range map[string]int{"cookie_auth_key": 64, "cookie_encrypt_key": 32, "csrf_key": 32} {
		if _, err := store.Secret(key, count); err != nil {
			db.Close()
			return nil, err
		}
	}
	return store, nil
}

func (s *Store) Close() error { return s.DB.Close() }

func (s *Store) Secret(key string, size int) ([]byte, error) {
	var encoded string
	err := s.DB.QueryRow("SELECT value FROM settings WHERE key=?", key).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		value := make([]byte, size)
		if _, err := rand.Read(value); err != nil {
			return nil, err
		}
		encoded = base64.StdEncoding.EncodeToString(value)
		if _, err := s.DB.Exec("INSERT OR IGNORE INTO settings(key,value) VALUES(?,?)", key, encoded); err != nil {
			return nil, err
		}
		if err := s.DB.QueryRow("SELECT value FROM settings WHERE key=?", key).Scan(&encoded); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	value, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(value) != size {
		return nil, fmt.Errorf("持久密钥 %s 格式不正确", key)
	}
	return value, nil
}

func (s *Store) Initialized() (bool, error) {
	var count int
	err := s.DB.QueryRow("SELECT count(*) FROM administrator").Scan(&count)
	return count == 1, err
}

func (s *Store) CreateAdministrator(username, password string) error {
	if len(username) < 2 || len(username) > 64 || len(password) < 10 || len(password) > 72 {
		return errors.New("用户名需为 2～64 字符，密码需为 10～72 字节")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec("INSERT INTO administrator(id,username,password_hash,created_at) VALUES(1,?,?,?)", username, string(hash), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return errors.New("账号已经初始化或无法保存，请检查服务端日志")
	}
	return nil
}

func (s *Store) CheckAdministrator(username, password string) bool {
	var storedName, hash string
	if err := s.DB.QueryRow("SELECT username,password_hash FROM administrator WHERE id=1").Scan(&storedName, &hash); err != nil {
		return false
	}
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil && username == storedName
}
