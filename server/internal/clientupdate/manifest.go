package clientupdate

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const Platform = "windows-amd64"
const MaxPackageSize int64 = 512 << 20
const signatureDomain = "QuizLock Client Update v1\n"

var versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
var idPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

type Manifest struct {
	ID          string    `json:"id"`
	Version     string    `json:"version"`
	Platform    string    `json:"platform"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	Notes       string    `json:"notes"`
	PublishedAt time.Time `json:"publishedAt"`
	Signature   string    `json:"signature,omitempty"`
}

type PackageInfo struct {
	Version       string `json:"version"`
	Platform      string `json:"platform"`
	PackageFormat int    `json:"packageFormat"`
}

type Progress struct {
	State         string `json:"state"`
	TargetVersion string `json:"targetVersion,omitempty"`
	Error         string `json:"error,omitempty"`
}

func ValidVersion(version string) bool {
	return len(version) <= 64 && versionPattern.MatchString(version) && semver.IsValid("v"+version)
}

func Newer(candidate, current string) bool {
	return ValidVersion(candidate) && ValidVersion(current) && semver.Compare("v"+candidate, "v"+current) > 0
}

func signingBytes(m Manifest) ([]byte, error) {
	m.Signature = ""
	raw, err := json.Marshal(m)
	return append([]byte(signatureDomain), raw...), err
}

func (m Manifest) Validate() error {
	digest, err := hex.DecodeString(m.SHA256)
	if !idPattern.MatchString(m.ID) || !ValidVersion(m.Version) || m.Platform != Platform || m.Size <= 0 || m.Size > MaxPackageSize || err != nil || len(digest) != 32 || m.SHA256 != strings.ToLower(m.SHA256) || len(m.Notes) > 8000 || m.PublishedAt.IsZero() {
		return errors.New("客户端更新清单无效或平台不匹配")
	}
	return nil
}

func Sign(m Manifest, key ed25519.PrivateKey) (Manifest, error) {
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	if len(key) != ed25519.PrivateKeySize {
		return Manifest{}, errors.New("未配置更新签发私钥")
	}
	raw, err := signingBytes(m)
	if err != nil {
		return Manifest{}, err
	}
	m.Signature = base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, raw))
	return m, nil
}

func Verify(m Manifest, key ed25519.PublicKey) error {
	if err := m.Validate(); err != nil {
		return err
	}
	signature, err := base64.RawURLEncoding.DecodeString(m.Signature)
	raw, marshalErr := signingBytes(m)
	if err != nil || marshalErr != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, raw, signature) {
		return errors.New("客户端更新签名校验失败")
	}
	return nil
}

func StateLabel(state string) string {
	return map[string]string{"idle": "暂无更新", "available": "发现新版本", "downloading": "正在下载", "ready": "等待桌面恢复", "installing": "正在安装", "succeeded": "更新成功", "error": "更新失败，可重试"}[state]
}
