package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
)

func LoadPrivateKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("无法读取授权签发私钥，请检查私有配置")
	}
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" || len(rest) != 0 {
		return nil, errors.New("授权私钥需为Ed25519 PKCS#8 PEM格式")
	}
	value, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("授权签发私钥格式无效")
	}
	key, ok := value.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("授权签发私钥必须使用Ed25519")
	}
	return key, nil
}

// PrepareKeys 保留已有私钥，只在首次准备时生成；公钥输出到明确指定的构建文件。
func PrepareKeys(privatePath, publicPath string) error {
	if privatePath == "" || publicPath == "" {
		return errors.New("必须分别指定私钥路径与公钥输出路径")
	}
	privatePath, err := filepath.Abs(privatePath)
	if err != nil {
		return err
	}
	publicPath, err = filepath.Abs(publicPath)
	if err != nil {
		return err
	}
	if privatePath == publicPath {
		return errors.New("私钥和公钥不能使用同一路径")
	}
	var key ed25519.PrivateKey
	if _, err := os.Stat(privatePath); err == nil {
		key, err = LoadPrivateKey(privatePath)
		if err != nil {
			return err
		}
	} else if errors.Is(err, os.ErrNotExist) {
		_, key, err = ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		encoded, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(privatePath), 0700); err != nil {
			return err
		}
		file, err := os.OpenFile(privatePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		if err := restrictPrivateFile(privatePath); err != nil {
			file.Close()
			return err
		}
		writeErr := pem.Encode(file, &pem.Block{Type: "PRIVATE KEY", Bytes: encoded})
		closeErr := file.Close()
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
	} else {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(publicPath), 0755); err != nil {
		return err
	}
	return os.WriteFile(publicPath, []byte(hex.EncodeToString(key.Public().(ed25519.PublicKey))+"\n"), 0644)
}
