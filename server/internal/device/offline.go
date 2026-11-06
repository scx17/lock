package device

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/clientupdate"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/starter"
)

type ClientTelemetry struct {
	Update          *clientupdate.Progress `json:"update,omitempty"`
	SettingsSource  string                 `json:"settingsSource"`
	LockOnly        bool                   `json:"lockOnly"`
	Version         string                 `json:"version"`
	QuestionCount   int                    `json:"questionCount"`
	Catalog         catalog.Cursor         `json:"catalog"`
	SyncState       string                 `json:"syncState"`
	PendingAnswers  int                    `json:"pendingAnswers"`
	IntervalSeconds int                    `json:"intervalSeconds"`
	LastError       string                 `json:"lastError"`
}
type OfflineAttempt struct {
	EventID        string           `json:"eventId"`
	Sequence       int64            `json:"sequence"`
	CycleID        string           `json:"cycleId"`
	QuestionID     string           `json:"questionId"`
	Epoch          string           `json:"epoch"`
	Revision       int64            `json:"revision"`
	QuestionDigest string           `json:"questionDigest"`
	Input          quiz.AnswerInput `json:"input"`
	AnsweredAt     time.Time        `json:"answeredAt"`
}
type AttemptReceipt struct {
	EventID string `json:"eventId"`
	Correct bool   `json:"correct"`
}

func (s *Service) decorate(ctx context.Context, d *Device) error {
	licenseInfo, err := license.DeviceInfo(ctx, s.Store.DB, d.ID, time.Now())
	if err != nil {
		return err
	}
	d.License = licenseInfo
	last, err := time.Parse(time.RFC3339Nano, d.LastSeen)
	d.Online = err == nil && time.Since(last) >= 0 && time.Since(last) < 15*time.Second
	var raw string
	err = s.Store.DB.QueryRowContext(ctx, "SELECT payload_json FROM client_telemetry WHERE device_id=?", d.ID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var info ClientTelemetry
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		return err
	}
	d.Client = &info
	return nil
}

// UploadAttempts 对离线提交重新判题，并按设备顺序幂等更新同一份错题统计。
func (s *Service) UploadAttempts(ctx context.Context, id string, items []OfflineAttempt) ([]AttemptReceipt, error) {
	if len(items) > 50 {
		return nil, errors.New("每次最多补报 50 次作答")
	}
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var last int64
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(sequence),0) FROM client_attempts WHERE device_id=?", id).Scan(&last); err != nil {
		return nil, err
	}
	var epoch string
	if err := tx.QueryRowContext(ctx, "SELECT epoch FROM client_catalog_state WHERE id=1").Scan(&epoch); err != nil {
		return nil, err
	}
	result := []AttemptReceipt{}
	for _, item := range items {
		if item.EventID == "" || len(item.EventID) > 128 || item.Sequence < 1 || item.CycleID == "" || len(item.CycleID) > 128 || item.QuestionID == "" || len(item.QuestionID) > 128 || item.AnsweredAt.IsZero() || item.Input.RequestID == "" || len(item.Input.RequestID) > 128 || item.Input.AssignmentID == "" || len(item.Input.ChoiceIDs) > 12 || len(item.Input.Blanks) > 20 {
			return nil, errors.New("离线作答格式无效")
		}
		for _, blank := range item.Input.Blanks {
			if len(blank) > 2000 {
				return nil, errors.New("输入答案过长")
			}
		}
		raw, _ := json.Marshal(item)
		var previous string
		var correct bool
		err := tx.QueryRowContext(ctx, "SELECT request_json,correct FROM client_attempts WHERE device_id=? AND (event_id=? OR sequence=?)", id, item.EventID, item.Sequence).Scan(&previous, &correct)
		if err == nil {
			if previous != string(raw) {
				return nil, quiz.ErrConflict
			}
			result = append(result, AttemptReceipt{item.EventID, correct})
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if item.Sequence != last+1 {
			return nil, quiz.ErrConflict
		}
		var q catalog.Core
		found := false
		if item.Revision == 0 {
			seed, err := starter.Questions()
			if err != nil {
				return nil, err
			}
			for _, candidate := range seed {
				if candidate.ID == item.QuestionID && candidate.Core.Digest() == item.QuestionDigest {
					q = candidate.Core
					found = true
					break
				}
			}
		} else if item.Revision > 0 && item.Epoch == epoch {
			var payload, questionID string
			var deleted bool
			err := tx.QueryRowContext(ctx, "SELECT question_id,deleted,payload_json FROM client_catalog_changes WHERE revision=?", item.Revision).Scan(&questionID, &deleted, &payload)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			if err == nil && !deleted && questionID == item.QuestionID {
				var candidate catalog.Question
				if err := json.Unmarshal([]byte(payload), &candidate); err != nil {
					return nil, err
				}
				if candidate.Core.Digest() == item.QuestionDigest {
					q = candidate.Core
					found = true
				}
			}
		}
		if !found {
			return nil, quiz.ErrConflict
		}
		correct = quiz.Judge(q.Model(), item.Input)
		at := item.AnsweredAt
		if at.After(time.Now()) {
			at = time.Now()
		}
		if err := quiz.RecordAttemptInTransaction(ctx, tx, id, item.QuestionID, correct, at); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO client_attempts(device_id,event_id,sequence,request_json,correct,received_at) VALUES(?,?,?,?,?,?)", id, item.EventID, item.Sequence, string(raw), correct, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return nil, err
		}
		last = item.Sequence
		result = append(result, AttemptReceipt{item.EventID, correct})
	}
	return result, tx.Commit()
}
