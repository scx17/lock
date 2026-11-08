package device

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/reminder"
	"quizlock.local/server/internal/storage"
)

type Service struct {
	Store           *storage.Store
	LicenseVerifier *license.Verifier
}

type Device struct {
	License          license.Info     `json:"license"`
	ID               string           `json:"id"`
	Name             string           `json:"name"`
	DesiredMode      string           `json:"desiredMode"`
	ActualMode       string           `json:"actualMode"`
	SuspensionID     string           `json:"suspensionId"`
	ControlRevision  int64            `json:"controlRevision"`
	ExecutedRevision int64            `json:"executedControlRevision"`
	PolicyVersion    int64            `json:"policyVersion"`
	ReceivedVersion  int64            `json:"receivedPolicyVersion"`
	AppliedVersion   int64            `json:"appliedPolicyVersion"`
	LocalSequence    int64            `json:"localSequence"`
	PasswordReady    bool             `json:"passwordReady"`
	CycleID          string           `json:"cycleId"`
	Phase            string           `json:"phase"`
	LastSeen         string           `json:"lastSeen"`
	Online           bool             `json:"online"`
	Client           *ClientTelemetry `json:"client,omitempty"`
}

type Invitation struct {
	Code      string `json:"code"`
	ExpiresAt string `json:"expiresAt"`
}
type Registration struct {
	Device Device `json:"device"`
	Token  string `json:"token"`
}

type CommandInput struct {
	OperationID     string `json:"operationId"`
	Kind            string `json:"kind"`
	ControlRevision int64  `json:"controlRevision"`
	SuspensionID    string `json:"suspensionId"`
}
type Command struct {
	OperationID          string `json:"operationId"`
	Revision             int64  `json:"revision"`
	Kind                 string `json:"kind"`
	SuspensionID         string `json:"suspensionId"`
	ExpectedSuspensionID string `json:"expectedSuspensionId"`
	Status               string `json:"status"`
}
type Event struct {
	EventID         string `json:"eventId"`
	Sequence        int64  `json:"sequence"`
	Kind            string `json:"kind"`
	SuspensionID    string `json:"suspensionId"`
	ControlRevision int64  `json:"controlRevision"`
}
type Receipt struct {
	OperationID string `json:"operationId"`
	Revision    int64  `json:"revision"`
	Status      string `json:"status"`
}
type SyncInput struct {
	License          *license.Report    `json:"license,omitempty"`
	Mode             string             `json:"mode"`
	SuspensionID     string             `json:"suspensionId"`
	ExecutedRevision int64              `json:"executedControlRevision"`
	ReceivedVersion  int64              `json:"receivedPolicyVersion"`
	AppliedVersion   int64              `json:"appliedPolicyVersion"`
	PasswordReady    bool               `json:"passwordReady"`
	CycleID          string             `json:"cycleId"`
	Phase            string             `json:"phase"`
	Events           []Event            `json:"events"`
	Receipts         []Receipt          `json:"receipts"`
	ReminderReceipts []reminder.Receipt `json:"reminderReceipts"`
	Client           *ClientTelemetry   `json:"client,omitempty"`
}
type SyncResult struct {
	Device             Device             `json:"device"`
	Policy             quiz.Policy        `json:"policy"`
	Command            *Command           `json:"command,omitempty"`
	AcknowledgedEvents []string           `json:"acknowledgedEvents"`
	Reminders          []reminder.Message `json:"reminders"`
	ServerTime         string             `json:"serverTime"`
}

const columns = `id,name,desired_mode,actual_mode,suspension_id,control_revision,executed_revision,policy_version,received_version,applied_version,local_sequence,password_ready,cycle_id,phase,last_seen`

type scanner interface{ Scan(...any) error }

func scanDevice(row scanner) (Device, error) {
	var d Device
	err := row.Scan(&d.ID, &d.Name, &d.DesiredMode, &d.ActualMode, &d.SuspensionID, &d.ControlRevision, &d.ExecutedRevision, &d.PolicyVersion, &d.ReceivedVersion, &d.AppliedVersion, &d.LocalSequence, &d.PasswordReady, &d.CycleID, &d.Phase, &d.LastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return d, quiz.ErrNotFound
	}
	return d, err
}
func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
func (s *Service) Get(ctx context.Context, id string) (Device, error) {
	d, err := scanDevice(s.Store.DB.QueryRowContext(ctx, "SELECT "+columns+" FROM devices WHERE id=?", id))
	if err != nil {
		return d, err
	}
	err = s.decorate(ctx, &d)
	return d, err
}
func (s *Service) Authenticate(ctx context.Context, token string) (Device, error) {
	if len(token) < 32 || len(token) > 128 {
		return Device{}, quiz.ErrNotFound
	}
	return scanDevice(s.Store.DB.QueryRowContext(ctx, "SELECT "+columns+" FROM devices WHERE token_hash=?", digest(token)))
}
func (s *Service) List(ctx context.Context) ([]Device, error) {
	rows, err := s.Store.DB.QueryContext(ctx, "SELECT "+columns+" FROM devices ORDER BY name,id")
	if err != nil {
		return nil, err
	}
	items := []Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range items {
		if err := s.decorate(ctx, &items[i]); err != nil {
			return nil, err
		}
	}
	return items, nil
}
func (s *Service) Invite(ctx context.Context, name string, now time.Time) (Invitation, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 120 {
		return Invitation{}, errors.New("设备名称需为 1～120 字节")
	}
	code := rand.Text() + rand.Text()
	expires := now.Add(10 * time.Minute).UTC().Format(time.RFC3339Nano)
	_, err := s.Store.DB.ExecContext(ctx, "INSERT INTO device_invitations(id,name,code_hash,expires_at) VALUES(?,?,?,?)", uuid.NewString(), name, digest(code), expires)
	return Invitation{Code: code, ExpiresAt: expires}, err
}
func (s *Service) Register(ctx context.Context, code string, now time.Time) (Registration, error) {
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return Registration{}, err
	}
	defer tx.Rollback()
	var id, name, expires string
	var used bool
	err = tx.QueryRowContext(ctx, "SELECT id,name,expires_at,used FROM device_invitations WHERE code_hash=?", digest(code)).Scan(&id, &name, &expires, &used)
	deadline, _ := time.Parse(time.RFC3339Nano, expires)
	if errors.Is(err, sql.ErrNoRows) || used || !now.Before(deadline) {
		return Registration{}, errors.New("登记凭据无效、已使用或已过期")
	}
	if err != nil {
		return Registration{}, err
	}
	token := rand.Text() + rand.Text()
	suspension := uuid.NewString()
	if _, err := tx.ExecContext(ctx, "INSERT INTO devices(id,name,token_hash,suspension_id) VALUES(?,?,?,?)", id, name, digest(token), suspension); err != nil {
		return Registration{}, err
	}
	policy := quiz.Policy{IntervalSeconds: 300, PolicyVersion: 1, QuestionScopes: []quiz.Scope{{}}}
	raw, _ := json.Marshal(policy)
	if _, err := tx.ExecContext(ctx, "INSERT INTO device_policies(device_id,version,policy_json) VALUES(?,1,?)", id, string(raw)); err != nil {
		return Registration{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE device_invitations SET used=1 WHERE id=?", id); err != nil {
		return Registration{}, err
	}
	d, err := scanDevice(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM devices WHERE id=?", id))
	if err != nil {
		return Registration{}, err
	}
	return Registration{Device: d, Token: token}, tx.Commit()
}
func (s *Service) SavePolicy(ctx context.Context, id string, policy quiz.Policy) (quiz.Preview, error) {
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return quiz.Preview{}, err
	}
	defer tx.Rollback()
	d, err := scanDevice(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM devices WHERE id=?", id))
	if err != nil {
		return quiz.Preview{}, err
	}
	if policy.PolicyVersion != d.PolicyVersion {
		return quiz.Preview{}, quiz.ErrConflict
	}
	preview, err := quiz.PreviewPolicy(ctx, tx, policy)
	if err != nil {
		return preview, err
	}
	preview.Policy.PolicyVersion = d.PolicyVersion + 1
	raw, _ := json.Marshal(preview.Policy)
	if _, err := tx.ExecContext(ctx, "INSERT INTO device_policies(device_id,version,policy_json) VALUES(?,?,?)", id, preview.Policy.PolicyVersion, string(raw)); err != nil {
		return preview, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE devices SET policy_version=? WHERE id=?", preview.Policy.PolicyVersion, id); err != nil {
		return preview, err
	}
	return preview, tx.Commit()
}
func readCommand(row scanner) (Command, error) {
	var c Command
	err := row.Scan(&c.OperationID, &c.Revision, &c.Kind, &c.SuspensionID, &c.ExpectedSuspensionID, &c.Status)
	return c, err
}

const commandColumns = `operation_id,revision,kind,suspension_id,expected_suspension_id,status`

func (s *Service) Commands(ctx context.Context, id string) ([]Command, error) {
	rows, err := s.Store.DB.QueryContext(ctx, "SELECT "+commandColumns+" FROM device_commands WHERE device_id=? ORDER BY revision DESC LIMIT 30", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Command{}
	for rows.Next() {
		c, err := readCommand(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, c)
	}
	return items, rows.Err()
}
func (s *Service) Command(ctx context.Context, id string, input CommandInput) (Command, error) {
	if input.OperationID == "" || len(input.OperationID) > 128 || (input.Kind != "suspend" && input.Kind != "enable") {
		return Command{}, errors.New("控制操作格式无效")
	}
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return Command{}, err
	}
	defer tx.Rollback()
	request, _ := json.Marshal(input)
	var previous string
	err = tx.QueryRowContext(ctx, "SELECT request_json FROM device_commands WHERE device_id=? AND operation_id=?", id, input.OperationID).Scan(&previous)
	if err == nil {
		if previous != string(request) {
			return Command{}, quiz.ErrConflict
		}
		return readCommand(tx.QueryRowContext(ctx, "SELECT "+commandColumns+" FROM device_commands WHERE device_id=? AND operation_id=?", id, input.OperationID))
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Command{}, err
	}
	d, err := scanDevice(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM devices WHERE id=?", id))
	if err != nil {
		return Command{}, err
	}
	if input.Kind == "enable" && input.ControlRevision != d.ControlRevision {
		return Command{}, quiz.ErrConflict
	}
	c := Command{OperationID: input.OperationID, Revision: d.ControlRevision + 1, Kind: input.Kind, Status: "pending"}
	mode := "suspended"
	if input.Kind == "enable" {
		if input.SuspensionID != d.SuspensionID || d.ActualMode == "unknown" {
			return Command{}, quiz.ErrConflict
		}
		if !d.PasswordReady {
			return Command{}, errors.New("设备尚未确认本地管理密码已配置")
		}
		c.ExpectedSuspensionID = d.SuspensionID
		mode = "enabled"
	} else {
		c.SuspensionID = uuid.NewString()
	}
	if _, err := tx.ExecContext(ctx, "UPDATE device_commands SET status='superseded' WHERE device_id=? AND status='pending'", id); err != nil {
		return c, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO device_commands(device_id,operation_id,revision,kind,suspension_id,expected_suspension_id,request_json) VALUES(?,?,?,?,?,?,?)", id, c.OperationID, c.Revision, c.Kind, c.SuspensionID, c.ExpectedSuspensionID, string(request)); err != nil {
		return c, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE devices SET desired_mode=?,control_revision=? WHERE id=?", mode, c.Revision, id); err != nil {
		return c, err
	}
	return c, tx.Commit()
}

func (s *Service) Sync(ctx context.Context, id string, input SyncInput, now time.Time) (SyncResult, error) {
	if (input.Mode != "enabled" && input.Mode != "suspended") || (input.Mode == "suspended" && input.SuspensionID == "") || (input.Mode == "enabled" && input.SuspensionID != "") || len(input.SuspensionID) > 128 || input.ExecutedRevision < 0 || input.AppliedVersion < 0 || input.ReceivedVersion < input.AppliedVersion || len(input.Events) > 100 || len(input.Receipts) > 100 || len(input.ReminderReceipts) > 100 || len(input.CycleID) > 128 || !slices.Contains([]string{"NotReady", "Counting", "StartingQuiz", "Locked", "Password", "Restoring", "Exempt", "Recovering"}, input.Phase) {
		return SyncResult{}, errors.New("设备同步状态无效")
	}
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return SyncResult{}, err
	}
	defer tx.Rollback()
	d, err := scanDevice(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM devices WHERE id=?", id))
	if err != nil {
		return SyncResult{}, err
	}
	if input.ReceivedVersion > d.PolicyVersion {
		return SyncResult{}, quiz.ErrConflict
	}
	// 备份恢复后先接受设备已持久化的较高控制版本，不重放旧库中的启用操作。
	if input.ExecutedRevision > d.ControlRevision {
		d.ControlRevision, d.ExecutedRevision = input.ExecutedRevision, input.ExecutedRevision
		d.ActualMode, d.DesiredMode, d.SuspensionID = input.Mode, input.Mode, input.SuspensionID
		if _, err := tx.ExecContext(ctx, "UPDATE device_commands SET status='superseded' WHERE device_id=? AND status='pending'", id); err != nil {
			return SyncResult{}, err
		}
	}
	result := SyncResult{AcknowledgedEvents: []string{}, ServerTime: now.UTC().Format(time.RFC3339Nano)}
	localControlFloor := int64(-1)
	cancelSessions := false
	events := slices.Clone(input.Events)
	slices.SortFunc(events, func(a, b Event) int {
		if a.Sequence < b.Sequence {
			return -1
		}
		if a.Sequence > b.Sequence {
			return 1
		}
		return 0
	})
	for _, event := range events {
		if event.EventID == "" || len(event.EventID) > 128 || event.Sequence < 1 ||
			(event.Kind != "password_suspend" && event.Kind != "local_enable") ||
			(event.Kind == "password_suspend" && event.SuspensionID == "") ||
			(event.Kind == "local_enable" && (event.SuspensionID != "" || !input.PasswordReady)) ||
			len(event.SuspensionID) > 128 || event.ControlRevision < 0 || event.ControlRevision > input.ExecutedRevision {
			return result, errors.New("本地启停事件格式无效")
		}
		raw, _ := json.Marshal(event)
		var previous string
		err := tx.QueryRowContext(ctx, "SELECT event_json FROM device_events WHERE device_id=? AND (event_id=? OR sequence=?)", id, event.EventID, event.Sequence).Scan(&previous)
		if err == nil {
			if previous != string(raw) {
				return result, quiz.ErrConflict
			}
			result.AcknowledgedEvents = append(result.AcknowledgedEvents, event.EventID)
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO device_events(device_id,event_id,sequence,event_json) VALUES(?,?,?,?)", id, event.EventID, event.Sequence, string(raw)); err != nil {
			return result, err
		}
		if event.Sequence > d.LocalSequence && event.ControlRevision >= d.ExecutedRevision {
			if event.Kind == "local_enable" {
				d.ActualMode, d.DesiredMode, d.SuspensionID = "enabled", "enabled", ""
			} else {
				d.ActualMode, d.DesiredMode, d.SuspensionID = "suspended", "suspended", event.SuspensionID
				cancelSessions = true
			}
			localControlFloor = max(localControlFloor, event.ControlRevision)
		}
		d.LocalSequence = max(d.LocalSequence, event.Sequence)
		result.AcknowledgedEvents = append(result.AcknowledgedEvents, event.EventID)
	}
	for _, receipt := range input.Receipts {
		c, err := readCommand(tx.QueryRowContext(ctx, "SELECT "+commandColumns+" FROM device_commands WHERE device_id=? AND operation_id=?", id, receipt.OperationID))
		if err != nil {
			return result, quiz.ErrConflict
		}
		if receipt.Revision != c.Revision || (receipt.Status != "executed" && receipt.Status != "conflict") {
			return result, errors.New("控制回执无效")
		}
		if c.Status != "pending" {
			if c.Status == receipt.Status || c.Status == "conflict" || (c.Status == "superseded" && (receipt.Status != "executed" || c.Revision <= d.ExecutedRevision)) {
				continue
			}
			if c.Status != "superseded" {
				return result, quiz.ErrConflict
			}
		}
		status := receipt.Status
		if c.Revision <= d.ExecutedRevision {
			status = "superseded"
		} else if status == "executed" {
			if c.Kind == "suspend" {
				cancelSessions = true
			}
			if c.Revision <= localControlFloor {
				// 事件产生前已执行的控制只补记回执，不覆盖其后的本地启停。
			} else if c.Kind == "enable" {
				if c.ExpectedSuspensionID != d.SuspensionID || !input.PasswordReady {
					return result, quiz.ErrConflict
				}
				d.ActualMode, d.SuspensionID = "enabled", ""
				if c.Revision == d.ControlRevision {
					d.DesiredMode = "enabled"
				}
			} else {
				d.ActualMode, d.SuspensionID = "suspended", c.SuspensionID
				if c.Revision == d.ControlRevision {
					d.DesiredMode = "suspended"
				}
			}
			d.ExecutedRevision = c.Revision
		}
		if _, err := tx.ExecContext(ctx, "UPDATE device_commands SET status=? WHERE device_id=? AND operation_id=?", status, id, c.OperationID); err != nil {
			return result, err
		}
		if status == "conflict" && c.Revision == d.ControlRevision {
			d.DesiredMode = d.ActualMode
		}
	}
	if d.ActualMode == "unknown" {
		d.ActualMode, d.SuspensionID = input.Mode, input.SuspensionID
		if d.ControlRevision == 0 {
			d.DesiredMode = input.Mode
		}
	}
	if input.ExecutedRevision != d.ExecutedRevision || input.Mode != d.ActualMode || input.SuspensionID != d.SuspensionID {
		return result, quiz.ErrConflict
	}
	d.ReceivedVersion = max(d.ReceivedVersion, input.ReceivedVersion)
	d.AppliedVersion = max(d.AppliedVersion, input.AppliedVersion)
	d.PasswordReady, d.CycleID, d.Phase, d.LastSeen = input.PasswordReady, input.CycleID, input.Phase, now.UTC().Format(time.RFC3339Nano)
	if cancelSessions || d.ActualMode == "suspended" {
		if _, err := tx.ExecContext(ctx, "UPDATE quiz_sessions SET state='cancelled' WHERE device_id=? AND state IN ('active','passed')", id); err != nil {
			return result, err
		}
	}
	c, err := readCommand(tx.QueryRowContext(ctx, "SELECT "+commandColumns+" FROM device_commands WHERE device_id=? AND status='pending' ORDER BY revision DESC LIMIT 1", id))
	if err == nil {
		if c.Kind == "enable" && c.ExpectedSuspensionID != d.SuspensionID {
			if _, err := tx.ExecContext(ctx, "UPDATE device_commands SET status='conflict' WHERE device_id=? AND operation_id=?", id, c.OperationID); err != nil {
				return result, err
			}
			d.DesiredMode = d.ActualMode
		} else {
			result.Command = &c
			if c.Kind == "suspend" {
				d.DesiredMode = "suspended"
			} else {
				d.DesiredMode = "enabled"
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE devices SET desired_mode=?,actual_mode=?,suspension_id=?,control_revision=?,executed_revision=?,received_version=?,applied_version=?,local_sequence=?,password_ready=?,cycle_id=?,phase=?,last_seen=? WHERE id=?`, d.DesiredMode, d.ActualMode, d.SuspensionID, d.ControlRevision, d.ExecutedRevision, d.ReceivedVersion, d.AppliedVersion, d.LocalSequence, d.PasswordReady, d.CycleID, d.Phase, d.LastSeen, id)
	if err != nil {
		return result, err
	}
	if input.Client != nil {
		info := input.Client
		if info.Update != nil && (len(info.Update.TargetVersion) > 64 || len(info.Update.Error) > 1600 || !slices.Contains([]string{"idle", "available", "downloading", "ready", "installing", "succeeded", "error"}, info.Update.State)) {
			return result, errors.New("客户端更新状态格式无效")
		}
		if len(info.Version) > 64 || info.QuestionCount < 0 || info.QuestionCount > 1000000 || info.PendingAnswers < 0 || info.PendingAnswers > 1000000 || info.IntervalSeconds < 30 || info.IntervalSeconds > 86400 || len(info.LastError) > 1600 || !slices.Contains([]string{"offline", "syncing", "up_to_date", "error", "license_required"}, info.SyncState) {
			return result, errors.New("客户端状态格式无效")
		}
		raw, _ := json.Marshal(info)
		if _, err := tx.ExecContext(ctx, "INSERT INTO client_telemetry(device_id,payload_json) VALUES(?,?) ON CONFLICT(device_id) DO UPDATE SET payload_json=excluded.payload_json", id, string(raw)); err != nil {
			return result, err
		}
		d.Client = info
	}
	d.Online = true
	verifier := license.DefaultVerifier()
	if s.LicenseVerifier != nil {
		verifier = *s.LicenseVerifier
	}
	d.License, err = license.RecordDevice(ctx, tx, id, input.License, verifier, now)
	if err != nil {
		return result, err
	}
	result.Device = d
	result.Policy, err = quiz.PolicyAt(ctx, tx, id, d.PolicyVersion)
	if err != nil {
		return result, err
	}
	result.Reminders, err = reminder.Sync(ctx, tx, id, input.ReminderReceipts, now)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}
