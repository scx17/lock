package license

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"quizlock.local/server/internal/storage"
)

var ErrIssuerUnavailable = errors.New("未配置授权签发私钥")

type Service struct {
	Store      *storage.Store
	Verifier   Verifier
	PrivateKey ed25519.PrivateKey
}

type IssueInput struct {
	OperationID       string `json:"operationId"`
	MachineID         string `json:"machineId"`
	Term              string `json:"term"`
	ExpectedLicenseID string `json:"expectedLicenseId"`
	Remark            string `json:"remark"`
}

type Preview struct {
	MachineID     string     `json:"machineId"`
	Term          string     `json:"term"`
	BaseLicenseID string     `json:"baseLicenseId"`
	StartsAt      time.Time  `json:"startsAt"`
	ExpiresAt     *time.Time `json:"expiresAt"`
	Renewal       bool       `json:"renewal"`
}

type Issued struct {
	Claims
	Code        string `json:"code"`
	OperationID string `json:"operationId"`
	Remark      string `json:"remark"`
	State       string `json:"state"`
}

func NewService(store *storage.Store, privatePath string) (*Service, error) {
	service := &Service{Store: store, Verifier: DefaultVerifier()}
	if len(service.Verifier.PublicKey) != ed25519.PublicKeySize {
		return nil, errors.New("缺少固定发行公钥，请先准备授权密钥后重新构建")
	}
	if privatePath != "" {
		key, err := LoadPrivateKey(privatePath)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(key.Public().(ed25519.PublicKey), service.Verifier.PublicKey) {
			return nil, errors.New("授权签发私钥与程序内置发行公钥不匹配")
		}
		service.PrivateKey = key
	}
	return service, nil
}

func (s *Service) Ready() bool { return len(s.PrivateKey) == ed25519.PrivateKeySize }

type rowReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func latest(ctx context.Context, db rowReader, machine string) (Claims, error) {
	var raw string
	err := db.QueryRowContext(ctx, "SELECT claims_json FROM license_issues WHERE machine_id=? ORDER BY serial DESC LIMIT 1", machine).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Claims{}, nil
	}
	if err != nil {
		return Claims{}, err
	}
	var claims Claims
	if err := json.Unmarshal([]byte(raw), &claims); err != nil {
		return Claims{}, err
	}
	return claims, claims.Validate()
}

func normalizeInput(in IssueInput) (IssueInput, error) {
	machine, err := NormalizeMachineID(in.MachineID)
	if err != nil {
		return in, err
	}
	in.MachineID, in.Remark = machine, strings.TrimSpace(in.Remark)
	if TermMonths(in.Term) < 0 || len(in.Remark) > 2000 || len(in.OperationID) > 128 || len(in.ExpectedLicenseID) > 128 {
		return in, errors.New("授权期限、备注或操作编号无效")
	}
	return in, nil
}

func preview(in IssueInput, previous Claims, now time.Time) (Preview, error) {
	result := Preview{MachineID: in.MachineID, Term: in.Term, BaseLicenseID: previous.LicenseID, StartsAt: now.UTC()}
	base := now
	if previous.LicenseID != "" {
		if previous.Term == "perpetual" && in.Term != "perpetual" {
			return result, errors.New("本机已有永久授权，不能改为限时授权")
		}
		if previous.Term == "perpetual" || (previous.ExpiresAt != nil && now.Before(*previous.ExpiresAt)) {
			result.Renewal, result.StartsAt = true, previous.StartsAt
			if previous.ExpiresAt != nil {
				base = *previous.ExpiresAt
			}
		}
	}
	if months := TermMonths(in.Term); months > 0 {
		end := AddMonths(base, months)
		result.ExpiresAt = &end
	}
	return result, nil
}

func (s *Service) Preview(ctx context.Context, in IssueInput, now time.Time) (Preview, error) {
	in, err := normalizeInput(in)
	if err != nil {
		return Preview{}, err
	}
	previous, err := latest(ctx, s.Store.DB, in.MachineID)
	if err != nil {
		return Preview{}, err
	}
	return preview(in, previous, now)
}

func (s *Service) Issue(ctx context.Context, input IssueInput, now time.Time) (Issued, error) {
	if !s.Ready() {
		return Issued{}, ErrIssuerUnavailable
	}
	in, err := normalizeInput(input)
	if err != nil || in.OperationID == "" {
		return Issued{}, errors.New("请提供机器码、期限及唯一操作编号")
	}
	raw, _ := json.Marshal(in)
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return Issued{}, err
	}
	defer tx.Rollback()
	var request, oldClaims, oldCode string
	err = tx.QueryRowContext(ctx, "SELECT request_json,claims_json,code FROM license_issues WHERE operation_id=?", in.OperationID).Scan(&request, &oldClaims, &oldCode)
	if err == nil {
		if request != string(raw) {
			return Issued{}, ErrConflict
		}
		var claims Claims
		if err := json.Unmarshal([]byte(oldClaims), &claims); err != nil {
			return Issued{}, err
		}
		return Issued{Claims: claims, Code: oldCode, OperationID: in.OperationID, Remark: in.Remark, State: Evaluate(claims, in.MachineID, now).State}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Issued{}, err
	}
	previous, err := latest(ctx, tx, in.MachineID)
	if err != nil {
		return Issued{}, err
	}
	if previous.LicenseID != in.ExpectedLicenseID {
		return Issued{}, ErrConflict
	}
	value, err := preview(in, previous, now)
	if err != nil {
		return Issued{}, err
	}
	claims := Claims{Version: 1, LicenseID: uuid.NewString(), ProductID: ProductID, MachineID: in.MachineID, Term: in.Term, IssuedAt: now.UTC(), StartsAt: value.StartsAt, ExpiresAt: value.ExpiresAt}
	code, err := Sign(claims, s.PrivateKey)
	if err != nil {
		return Issued{}, err
	}
	encoded, _ := json.Marshal(claims)
	if _, err := tx.ExecContext(ctx, "INSERT INTO license_issues(license_id,machine_id,operation_id,request_json,claims_json,code,remark) VALUES(?,?,?,?,?,?,?)", claims.LicenseID, in.MachineID, in.OperationID, string(raw), string(encoded), code, in.Remark); err != nil {
		return Issued{}, err
	}
	return Issued{Claims: claims, Code: code, OperationID: in.OperationID, Remark: in.Remark, State: Evaluate(claims, in.MachineID, now).State}, tx.Commit()
}

func (s *Service) List(ctx context.Context, machine string, now time.Time) ([]Issued, error) {
	query := "SELECT claims_json,code,operation_id,remark FROM license_issues"
	args := []any{}
	if machine != "" {
		var err error
		machine, err = NormalizeMachineID(machine)
		if err != nil {
			return nil, err
		}
		query += " WHERE machine_id=?"
		args = append(args, machine)
	}
	query += " ORDER BY serial DESC LIMIT 100"
	rows, err := s.Store.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Issued{}
	for rows.Next() {
		var item Issued
		var raw string
		if err := rows.Scan(&raw, &item.Code, &item.OperationID, &item.Remark); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &item.Claims); err != nil {
			return nil, err
		}
		item.State = Evaluate(item.Claims, item.MachineID, now).State
		result = append(result, item)
	}
	return result, rows.Err()
}

// RecordDevice 独立验签后保存可展示元数据，错误授权不阻断设备停用与恢复同步。
func RecordDevice(ctx context.Context, tx *sql.Tx, id string, report *Report, verifier Verifier, now time.Time) (Info, error) {
	if report == nil {
		return deviceInfo(ctx, tx, id, now)
	}
	machine, _ := NormalizeMachineID(report.MachineID)
	code := ""
	if len(report.Code) <= 8192 {
		code = NormalizeCode(report.Code)
	}
	info := verifier.Inspect(code, machine, now)
	encoded := ""
	if claims, err := verifier.Verify(code); err == nil {
		raw, _ := json.Marshal(claims)
		encoded = string(raw)
	} else if report.Code != "" {
		info = Info{State: "invalid", Label: "授权码无效", MachineID: machine}
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO device_licenses(device_id,machine_id,claims_json,state,confirmed_at) VALUES(?,?,?,?,?) ON CONFLICT(device_id) DO UPDATE SET machine_id=excluded.machine_id,claims_json=excluded.claims_json,state=excluded.state,confirmed_at=excluded.confirmed_at", id, machine, encoded, info.State, now.UTC().Format(time.RFC3339Nano))
	return info, err
}

func deviceInfo(ctx context.Context, db rowReader, id string, now time.Time) (Info, error) {
	var machine, raw, state string
	err := db.QueryRowContext(ctx, "SELECT machine_id,claims_json,state FROM device_licenses WHERE device_id=?", id).Scan(&machine, &raw, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return Info{State: "unlicensed", Label: "未授权"}, nil
	}
	if err != nil {
		return Info{}, err
	}
	if raw == "" {
		label := "未授权"
		if state == "invalid" {
			label = "授权码无效"
		}
		return Info{State: state, Label: label, MachineID: machine}, nil
	}
	var claims Claims
	if err := json.Unmarshal([]byte(raw), &claims); err != nil {
		return Info{}, err
	}
	if err := claims.Validate(); err != nil {
		return Info{State: "invalid", Label: "授权记录无效", MachineID: machine}, nil
	}
	return Evaluate(claims, machine, now), nil
}

func DeviceInfo(ctx context.Context, db *sql.DB, id string, now time.Time) (Info, error) {
	return deviceInfo(ctx, db, id, now)
}

func RequireDevice(ctx context.Context, db *sql.DB, id string, now time.Time) error {
	info, err := deviceInfo(ctx, db, id, now)
	if err != nil {
		return err
	}
	if !info.Authorized {
		return ErrRequired
	}
	return nil
}
