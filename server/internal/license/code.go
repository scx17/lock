package license

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
)

const ProductID = "quizlock-windows"

var (
	ErrRequired = errors.New("设备未授权或授权已到期")
	ErrConflict = errors.New("授权记录已经变化，请刷新后重试")
)

//go:embed public-key.txt
var publicKeyText string

type Claims struct {
	Version   int        `json:"version"`
	LicenseID string     `json:"licenseId"`
	ProductID string     `json:"productId"`
	MachineID string     `json:"machineId"`
	Term      string     `json:"term"`
	IssuedAt  time.Time  `json:"issuedAt"`
	StartsAt  time.Time  `json:"startsAt"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

type Info struct {
	State            string     `json:"state"`
	Label            string     `json:"label"`
	Authorized       bool       `json:"authorized"`
	MachineID        string     `json:"machineId,omitempty"`
	LicenseID        string     `json:"licenseId,omitempty"`
	Term             string     `json:"term,omitempty"`
	StartsAt         *time.Time `json:"startsAt,omitempty"`
	ExpiresAt        *time.Time `json:"expiresAt,omitempty"`
	LastCalibratedAt *time.Time `json:"lastCalibratedAt,omitempty"`
}

type Report struct {
	MachineID string `json:"machineId"`
	Code      string `json:"code"`
}

type Verifier struct{ PublicKey ed25519.PublicKey }

func DefaultVerifier() Verifier {
	key, _ := hex.DecodeString(strings.TrimSpace(publicKeyText))
	return Verifier{PublicKey: ed25519.PublicKey(key)}
}

func NormalizeMachineID(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	decoded, err := hex.DecodeString(value)
	if err != nil || len(decoded) != sha256.Size {
		return "", errors.New("机器码需为64位十六进制字符串")
	}
	return value, nil
}

func MachineHash(value string) string {
	sum := sha256.Sum256([]byte(ProductID + "\n" + strings.ToLower(strings.TrimSpace(value))))
	return hex.EncodeToString(sum[:])
}

func NormalizeCode(code string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, code)
}

func (v Verifier) Verify(code string) (Claims, error) {
	var claims Claims
	if len(code) > 8192 || len(v.PublicKey) != ed25519.PublicKeySize {
		return claims, errors.New("授权码或发行公钥无效")
	}
	code = NormalizeCode(code)
	parts := strings.Split(code, ".")
	if len(code) > 4096 || len(parts) != 3 || parts[0] != "QL1" {
		return claims, errors.New("授权码格式无效，请完整复制")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return claims, errors.New("授权码内容无效")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) != ed25519.SignatureSize || !ed25519.Verify(v.PublicKey, payload, signature) {
		return claims, errors.New("授权码签名无效")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&claims); err != nil {
		return Claims{}, errors.New("授权码内容格式无效")
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return Claims{}, errors.New("授权码包含多份内容")
	}
	if err := claims.Validate(); err != nil {
		return Claims{}, err
	}
	return claims, nil
}

func (c Claims) Validate() error {
	machine, err := NormalizeMachineID(c.MachineID)
	if err != nil || machine != c.MachineID || c.Version != 1 || c.ProductID != ProductID || c.LicenseID == "" || len(c.LicenseID) > 128 || c.IssuedAt.IsZero() || c.StartsAt.IsZero() || c.StartsAt.After(c.IssuedAt) {
		return errors.New("授权码产品、机器码或生效时间无效")
	}
	months := TermMonths(c.Term)
	if months < 0 || (months == 0 && c.ExpiresAt != nil) || (months > 0 && (c.ExpiresAt == nil || !c.ExpiresAt.After(c.IssuedAt))) {
		return errors.New("授权期限无效")
	}
	return nil
}

func Sign(claims Claims, key ed25519.PrivateKey) (string, error) {
	if err := claims.Validate(); err != nil {
		return "", err
	}
	if len(key) != ed25519.PrivateKeySize {
		return "", errors.New("未配置授权签发私钥")
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signature := ed25519.Sign(key, payload)
	return "QL1." + base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func TermMonths(term string) int {
	switch term {
	case "month_1":
		return 1
	case "month_6":
		return 6
	case "year_1":
		return 12
	case "perpetual":
		return 0
	default:
		return -1
	}
}

func TermLabel(term string) string {
	switch term {
	case "month_1":
		return "1个月"
	case "month_6":
		return "半年"
	case "year_1":
		return "1年"
	case "perpetual":
		return "永久"
	default:
		return "未授权"
	}
}

// AddMonths 按北京时间自然月顺延，目标月份没有原日期时取月末。
func AddMonths(at time.Time, months int) time.Time {
	local := at.In(time.FixedZone("北京时间", 8*60*60))
	first := time.Date(local.Year(), local.Month()+time.Month(months), 1, local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), local.Location())
	lastDay := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, first.Location()).Day()
	return time.Date(first.Year(), first.Month(), min(local.Day(), lastDay), first.Hour(), first.Minute(), first.Second(), first.Nanosecond(), first.Location()).UTC()
}

func Evaluate(claims Claims, machine string, now time.Time) Info {
	if err := claims.Validate(); err != nil {
		return Info{State: "invalid", Label: "授权码无效", MachineID: machine}
	}
	info := Info{State: "valid", Label: "已授权", Authorized: true, MachineID: machine, LicenseID: claims.LicenseID, Term: claims.Term, StartsAt: &claims.StartsAt, ExpiresAt: claims.ExpiresAt}
	if machine == "" || machine != claims.MachineID {
		info.State, info.Label, info.Authorized = "wrong_machine", "授权码与本机不匹配", false
	} else if claims.Term != "perpetual" {
		if now.Before(claims.StartsAt) {
			info.State, info.Label, info.Authorized = "not_started", "授权尚未生效", false
		} else if !now.Before(*claims.ExpiresAt) {
			info.State, info.Label, info.Authorized = "expired", "授权已到期", false
		} else if claims.ExpiresAt.Sub(now) <= 7*24*time.Hour {
			info.State, info.Label = "expiring", "授权即将到期"
		}
	}
	return info
}

func (v Verifier) Inspect(code, machine string, now time.Time) Info {
	if code == "" {
		return Info{State: "unlicensed", Label: "未授权", MachineID: machine}
	}
	claims, err := v.Verify(code)
	if err != nil {
		return Info{State: "invalid", Label: "授权码无效", MachineID: machine}
	}
	return Evaluate(claims, machine, now)
}
