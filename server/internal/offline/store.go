package offline

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/reminder"
	"quizlock.local/server/internal/starter"
	"quizlock.local/server/internal/storage"
)

const schema = `
CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY,value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS state(id INTEGER PRIMARY KEY CHECK(id=1),json TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS cache(id TEXT PRIMARY KEY,json TEXT NOT NULL,revision INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS cache_stage(id TEXT PRIMARY KEY,json TEXT NOT NULL,revision INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS cache_meta(id INTEGER PRIMARY KEY CHECK(id=1),cursor TEXT NOT NULL,stage TEXT NOT NULL DEFAULT '',through INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS cycles(id TEXT PRIMARY KEY,token TEXT NOT NULL,pool TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS answers(cycle_id TEXT NOT NULL,request_id TEXT NOT NULL,request TEXT NOT NULL,response TEXT NOT NULL,PRIMARY KEY(cycle_id,request_id));
CREATE TABLE IF NOT EXISTS stats(question_id TEXT PRIMARY KEY,attempts INTEGER NOT NULL,wrong INTEGER NOT NULL,level INTEGER NOT NULL CHECK(level BETWEEN 0 AND 4));
CREATE TABLE IF NOT EXISTS pending_answers(sequence INTEGER PRIMARY KEY,event_id TEXT NOT NULL UNIQUE,json TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS displayed_reminders(id TEXT PRIMARY KEY,displayed_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS cached_books(id INTEGER PRIMARY KEY,json TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS cached_lessons(id INTEGER PRIMARY KEY,book_id INTEGER NOT NULL,json TEXT NOT NULL);
`

type Clock interface {
	Now() time.Time
	Reading() (string, int64, error)
}
type Network struct {
	ServerURL        string `json:"serverUrl"`
	RegistrationCode string `json:"registrationCode"`
}
type Configuration struct {
	Password    string `json:"password"`
	LicenseCode string `json:"licenseCode,omitempty"`
	Network
}
type CachedQuestion struct {
	Question catalog.Question `json:"question"`
	Revision int64            `json:"revision"`
	Epoch    string           `json:"epoch"`
}
type localState struct {
	Update               updateState        `json:"update"`
	LicenseCode          string             `json:"licenseCode,omitempty"`
	TimeOffset           int64              `json:"timeOffset"`
	CalibratedAt         time.Time          `json:"calibratedAt"`
	LocalPolicy          *quiz.Policy       `json:"localPolicy,omitempty"`
	AppliedSource        string             `json:"appliedSource"`
	LockOnly             bool               `json:"lockOnly"`
	Mode                 string             `json:"mode"`
	SuspensionID         string             `json:"suspensionId"`
	ControlRevision      int64              `json:"controlRevision"`
	Policy               quiz.Policy        `json:"policy"`
	PendingPolicy        quiz.Policy        `json:"pendingPolicy"`
	Phase                string             `json:"phase"`
	CycleID              string             `json:"cycleId"`
	Token                string             `json:"token"`
	Index                int                `json:"index"`
	AssignmentID         string             `json:"assignmentId"`
	Reason               string             `json:"reason"`
	Elapsed              int64              `json:"elapsed"`
	RestElapsed          int64              `json:"restElapsed"`
	HoldElapsed          int64              `json:"holdElapsed"`
	HoldStarted          bool               `json:"holdStarted"`
	AnsweredCorrect      bool               `json:"answeredCorrect"`
	QuizBonus            int                `json:"quizBonusSeconds"`
	NextQuizBonus        int                `json:"nextQuizBonusSeconds"`
	RestBonus            int                `json:"restBonusSeconds"`
	Boot                 string             `json:"boot"`
	Tick                 int64              `json:"tick"`
	CleanStop            bool               `json:"cleanStop"`
	AttemptSequence      int64              `json:"attemptSequence"`
	EventSequence        int64              `json:"eventSequence"`
	Events               []device.Event     `json:"events"`
	Receipts             []device.Receipt   `json:"receipts"`
	Reminders            []reminder.Message `json:"reminders"`
	ReminderReceipts     []reminder.Receipt `json:"reminderReceipts"`
	DeviceID             string             `json:"deviceId"`
	DeviceToken          string             `json:"deviceToken"`
	LastHeartbeat        time.Time          `json:"lastHeartbeat"`
	ConnectionError      string             `json:"connectionError"`
	CatalogError         string             `json:"catalogError"`
	UploadError          string             `json:"uploadError"`
	RuntimeError         string             `json:"runtimeError"`
	PasswordFailures     int                `json:"passwordFailures"`
	PasswordBlockedUntil time.Time          `json:"passwordBlockedUntil"`
}
type Engine struct {
	directory       string
	version         string
	updateWake      chan struct{}
	networkWake     chan struct{}
	LicenseVerifier license.Verifier
	machineID       string
	mu              sync.Mutex
	DB              *sql.DB
	Clock           Clock
	state           localState
	passwordHash    []byte
	network         Network
	address         string
	lastSaved       int64
}

func defaultPolicy() quiz.Policy {
	return quiz.Policy{IntervalSeconds: 300, QuestionScopes: []quiz.Scope{{}}}
}

func Open(directory string, clock Clock) (*Engine, error) {
	machineID, _ := license.MachineID()
	return openEngine(directory, clock, machineID)
}

// OpenWithIdentity 由移动平台提供按应用签名隔离的机器码，业务引擎不读取手机硬件标识。
func OpenWithIdentity(directory string, clock Clock, machineID string) (*Engine, error) {
	normalized, err := license.NormalizeMachineID(machineID)
	if err != nil {
		return nil, err
	}
	return openEngine(directory, clock, normalized)
}

func openEngine(directory string, clock Clock, machineID string) (*Engine, error) {
	db, err := storage.OpenSQLite(filepath.Join(directory, "client.sqlite3"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	e := &Engine{DB: db, Clock: clock, LicenseVerifier: license.DefaultVerifier(), machineID: machineID, directory: directory, version: "dev", updateWake: make(chan struct{}, 1), networkWake: make(chan struct{}, 1)}
	var raw string
	err = db.QueryRow("SELECT json FROM state WHERE id=1").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		e.state = localState{Mode: "enabled", Policy: defaultPolicy(), PendingPolicy: defaultPolicy(), Phase: "NotReady", Index: -1}
		items, err := starter.Questions()
		if err != nil {
			db.Close()
			return nil, err
		}
		tx, err := db.Begin()
		if err != nil {
			db.Close()
			return nil, err
		}
		for _, q := range items {
			raw, _ := json.Marshal(q)
			if _, err := tx.Exec("INSERT INTO cache(id,json,revision) VALUES(?,?,0)", q.ID, string(raw)); err != nil {
				tx.Rollback()
				db.Close()
				return nil, err
			}
		}
		if _, err := tx.Exec("INSERT INTO cache_meta(id,cursor) VALUES(1,?)", `{"epoch":"builtin","revision":0,"digest":""}`); err != nil {
			tx.Rollback()
			db.Close()
			return nil, err
		}
		if err := saveState(context.Background(), tx, e.state); err != nil {
			tx.Rollback()
			db.Close()
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			db.Close()
			return nil, err
		}
	} else if err != nil {
		db.Close()
		return nil, err
	} else if err := json.Unmarshal([]byte(raw), &e.state); err != nil {
		db.Close()
		return nil, err
	}
	if err := db.QueryRow("SELECT value FROM settings WHERE key='password_hash'").Scan(&raw); err == nil {
		e.passwordHash = []byte(raw)
	} else if !errors.Is(err, sql.ErrNoRows) {
		db.Close()
		return nil, err
	}
	if err := db.QueryRow("SELECT value FROM settings WHERE key='network'").Scan(&raw); err == nil {
		if err := json.Unmarshal([]byte(raw), &e.network); err != nil {
			db.Close()
			return nil, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		db.Close()
		return nil, err
	}
	return e, nil
}
func saveState(ctx context.Context, tx *sql.Tx, s localState) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO state(id,json) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET json=excluded.json", string(raw))
	return err
}
func (e *Engine) persist(ctx context.Context, fn func(*sql.Tx, *localState) error) error {
	raw, _ := json.Marshal(e.state)
	var next localState
	json.Unmarshal(raw, &next)
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx, &next); err != nil {
		return err
	}
	if err := saveState(ctx, tx, next); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	e.state = next
	e.lastSaved = next.Tick
	return nil
}
func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	err := e.persist(context.Background(), func(_ *sql.Tx, s *localState) error { s.CleanStop = true; return nil })
	closeErr := e.DB.Close()
	if err != nil {
		return err
	}
	return closeErr
}
func (e *Engine) Configure(ctx context.Context, c Configuration) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c.ServerURL == "" {
		c.ServerURL = e.network.ServerURL
	}
	if c.RegistrationCode == "" {
		c.RegistrationCode = e.network.RegistrationCode
	}
	if c.ServerURL != "" {
		u, err := url.Parse(c.ServerURL)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && (u.Scheme != "http" || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback()))) {
			return errors.New("服务器必须使用 HTTPS，本机回环调试可使用 HTTP")
		}
	}
	if e.state.DeviceToken != "" && c.ServerURL != e.network.ServerURL {
		return errors.New("已有设备身份不能直接改绑其他服务器，请保留原数据目录并重新登记新实例")
	}
	hash := e.passwordHash
	if c.Password != "" {
		if len(c.Password) < 6 || len(c.Password) > 72 {
			return errors.New("本地管理密码需为 6～72 个 UTF-8 字节")
		}
		var err error
		hash, err = bcrypt.GenerateFromPassword([]byte(c.Password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
	}
	network := c.Network
	code := e.state.LicenseCode
	if c.LicenseCode != "" {
		var err error
		code, err = e.validateActivationLocked(c.LicenseCode)
		if err != nil {
			return err
		}
	}
	if err := e.persist(ctx, func(tx *sql.Tx, s *localState) error {
		s.LicenseCode = code
		if len(hash) > 0 {
			if _, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES('password_hash',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(hash)); err != nil {
				return err
			}
		}
		raw, _ := json.Marshal(network)
		_, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES('network',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(raw))
		return err
	}); err != nil {
		return err
	}
	e.passwordHash, e.network = hash, network
	return nil
}
