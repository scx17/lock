package quiz

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/text/width"
	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/storage"
)

type Service struct{ Store *storage.Store }

type PublicQuestion struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	Prompt     string         `json:"prompt"`
	Options    []model.Option `json:"options,omitempty"`
	BlankCount int            `json:"blankCount"`
}

type View struct {
	LockOnly             bool            `json:"lockOnly,omitempty"`
	Message              string          `json:"message,omitempty"`
	SessionID            string          `json:"sessionId"`
	AssignmentID         string          `json:"assignmentId,omitempty"`
	Question             *PublicQuestion `json:"question,omitempty"`
	Passed               bool            `json:"passed"`
	Correct              bool            `json:"correct,omitempty"`
	HoldSeconds          *int            `json:"holdSeconds,omitempty"`
	ContinueReady        bool            `json:"continueReady,omitempty"`
	IntervalBonusSeconds int             `json:"intervalBonusSeconds,omitempty"`
}

type Session struct {
	ID            string `json:"id"`
	CycleID       string `json:"cycleId"`
	PolicyVersion int64  `json:"policyVersion"`
	State         string `json:"state"`
	Passed        bool   `json:"passed"`
	PlayURL       string `json:"playUrl,omitempty"`
}

type AnswerInput struct {
	RequestID    string   `json:"requestId"`
	AssignmentID string   `json:"assignmentId"`
	ChoiceIDs    []string `json:"choiceIds,omitempty"`
	Blanks       []string `json:"blanks,omitempty"`
}

type snapshot struct {
	Question model.Question `json:"question"`
	Answer   model.Answer   `json:"answer"`
}

func Project(q model.Question) PublicQuestion {
	return PublicQuestion{ID: q.ID, Kind: q.Kind, Prompt: q.Prompt, Options: q.Options, BlankCount: len(q.Answer.Blanks)}
}

// Judge 不猜测同义答案或单位；允许的变体必须由审核者逐空明确配置。
func Judge(q model.Question, input AnswerInput) bool {
	switch q.Kind {
	case "single_choice", "multiple_choice", "true_false":
		if len(input.Blanks) != 0 || len(input.ChoiceIDs) == 0 {
			return false
		}
		actual := slices.Clone(input.ChoiceIDs)
		slices.Sort(actual)
		if len(slices.Compact(slices.Clone(actual))) != len(actual) {
			return false
		}
		expected := slices.Clone(q.Answer.ChoiceIDs)
		slices.Sort(expected)
		return slices.Equal(actual, expected)
	case "short_text":
		if len(input.ChoiceIDs) != 0 || len(input.Blanks) != len(q.Answer.Blanks) {
			return false
		}
		normalize := func(value string) string {
			value = strings.TrimSpace(value)
			if q.Answer.NormalizeWidth {
				value = width.Narrow.String(value)
			}
			if q.Answer.IgnoreCase {
				value = strings.ToLower(value)
			}
			return value
		}
		for i, accepted := range q.Answer.Blanks {
			matched := false
			for _, answer := range accepted {
				if normalize(input.Blanks[i]) == normalize(answer) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func readSession(ctx context.Context, db Reader, deviceID, id string) (Session, error) {
	var result Session
	err := db.QueryRowContext(ctx, "SELECT id,cycle_id,policy_version,state FROM quiz_sessions WHERE device_id=? AND id=?", deviceID, id).Scan(&result.ID, &result.CycleID, &result.PolicyVersion, &result.State)
	if errors.Is(err, sql.ErrNoRows) {
		return result, ErrNotFound
	}
	result.Passed = result.State == "passed" || result.State == "complete"
	return result, err
}

func (s *Service) Get(ctx context.Context, deviceID, id string) (Session, error) {
	return readSession(ctx, s.Store.DB, deviceID, id)
}

func (s *Service) Create(ctx context.Context, deviceID, cycleID string, version int64) (Session, error) {
	if strings.TrimSpace(cycleID) == "" || len(cycleID) > 128 {
		return Session{}, errors.New("周期 ID 无效")
	}
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	var id, token string
	err = tx.QueryRowContext(ctx, "SELECT id,token FROM quiz_sessions WHERE device_id=? AND cycle_id=?", deviceID, cycleID).Scan(&id, &token)
	if err == nil {
		result, err := readSession(ctx, tx, deviceID, id)
		if err != nil {
			return result, err
		}
		if result.State == "active" {
			result.PlayURL = "/play/" + token
		}
		return result, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Session{}, err
	}
	var actual, desired string
	var passwordReady bool
	var received, applied int64
	if err := tx.QueryRowContext(ctx, "SELECT actual_mode,desired_mode,password_ready,received_version,applied_version FROM devices WHERE id=?", deviceID).Scan(&actual, &desired, &passwordReady, &received, &applied); err != nil {
		return Session{}, err
	}
	if actual != "enabled" || desired != "enabled" || !passwordReady || version < 1 || version > received || version < applied {
		return Session{}, ErrConflict
	}
	var active int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM quiz_sessions WHERE device_id=? AND state IN ('active','passed')", deviceID).Scan(&active); err != nil {
		return Session{}, err
	}
	if active != 0 {
		return Session{}, ErrConflict
	}
	policy, err := PolicyAt(ctx, tx, deviceID, version)
	if err != nil {
		return Session{}, err
	}
	pool, err := Pool(ctx, tx, policy)
	if err != nil {
		return Session{}, err
	}
	if len(pool) < 2 {
		return Session{}, ErrPool
	}
	snapshots := make([]snapshot, len(pool))
	for i, q := range pool {
		snapshots[i] = snapshot{Question: q, Answer: q.Answer}
	}
	raw, err := json.Marshal(snapshots)
	if err != nil {
		return Session{}, err
	}
	index, err := weightedIndex(ctx, tx, deviceID, snapshots, -1)
	if err != nil {
		return Session{}, err
	}
	id, token = uuid.NewString(), rand.Text()+rand.Text()
	_, err = tx.ExecContext(ctx, `INSERT INTO quiz_sessions(id,device_id,cycle_id,policy_version,token,pool_json,assignment_id,question_index,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, id, deviceID, cycleID, version, token, string(raw), uuid.NewString(), index, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return Session{}, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE devices SET cycle_id=?,phase='Locked',applied_version=max(applied_version,?) WHERE id=?", cycleID, version, deviceID)
	if err != nil {
		return Session{}, err
	}
	return Session{ID: id, CycleID: cycleID, PolicyVersion: version, State: "active", PlayURL: "/play/" + token}, tx.Commit()
}

func current(ctx context.Context, db Reader, token string) (View, []snapshot, int, string, error) {
	var view View
	var raw, state string
	var index int
	err := db.QueryRowContext(ctx, "SELECT id,pool_json,assignment_id,question_index,state FROM quiz_sessions WHERE token=?", token).Scan(&view.SessionID, &raw, &view.AssignmentID, &index, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return view, nil, 0, "", ErrNotFound
	}
	if err != nil {
		return view, nil, 0, "", err
	}
	if state != "active" && state != "passed" {
		return view, nil, 0, state, ErrConflict
	}
	var pool []snapshot
	if err := json.Unmarshal([]byte(raw), &pool); err != nil {
		return view, nil, 0, state, err
	}
	if index < 0 || index >= len(pool) {
		return view, nil, 0, state, ErrPool
	}
	for i := range pool {
		pool[i].Question.Answer = pool[i].Answer
	}
	view.Passed = state == "passed"
	if !view.Passed {
		q := Project(pool[index].Question)
		view.Question = &q
	} else {
		view.AssignmentID = ""
	}
	return view, pool, index, state, nil
}

func (s *Service) Current(ctx context.Context, token string) (View, error) {
	view, _, _, _, err := current(ctx, s.Store.DB, token)
	return view, err
}

func (s *Service) Answer(ctx context.Context, token string, input AnswerInput) (View, error) {
	if input.RequestID == "" || len(input.RequestID) > 128 || input.AssignmentID == "" || len(input.ChoiceIDs) > 12 || len(input.Blanks) > 20 {
		return View{}, errors.New("答题请求格式无效")
	}
	for _, value := range input.Blanks {
		if len(value) > 2000 {
			return View{}, errors.New("输入答案过长")
		}
	}
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return View{}, err
	}
	defer tx.Rollback()
	view, pool, index, state, err := current(ctx, tx, token)
	if err != nil {
		return View{}, err
	}
	request, _ := json.Marshal(input)
	var previous, response string
	err = tx.QueryRowContext(ctx, "SELECT request_json,response_json FROM quiz_answers WHERE session_id=? AND request_id=?", view.SessionID, input.RequestID).Scan(&previous, &response)
	if err == nil {
		if previous != string(request) {
			return View{}, ErrConflict
		}
		err = json.Unmarshal([]byte(response), &view)
		return view, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return View{}, err
	}
	if state != "active" || input.AssignmentID != view.AssignmentID {
		return View{}, ErrConflict
	}
	var deviceID string
	if err := tx.QueryRowContext(ctx, "SELECT device_id FROM quiz_sessions WHERE id=?", view.SessionID).Scan(&deviceID); err != nil {
		return View{}, err
	}
	correct := Judge(pool[index].Question, input)
	if err := RecordAttemptInTransaction(ctx, tx, deviceID, pool[index].Question.ID, correct, time.Now()); err != nil {
		return View{}, err
	}
	if correct {
		if _, err = tx.ExecContext(ctx, "UPDATE quiz_sessions SET state='passed' WHERE id=?", view.SessionID); err != nil {
			return View{}, err
		}
		view.Question, view.AssignmentID, view.Passed = nil, "", true
	} else {
		next, err := weightedIndex(ctx, tx, deviceID, pool, index)
		if err != nil {
			return View{}, err
		}
		view.AssignmentID = uuid.NewString()
		question := Project(pool[next].Question)
		view.Question = &question
		if _, err = tx.ExecContext(ctx, "UPDATE quiz_sessions SET assignment_id=?,question_index=? WHERE id=?", view.AssignmentID, next, view.SessionID); err != nil {
			return View{}, err
		}
	}
	raw, _ := json.Marshal(view)
	if _, err = tx.ExecContext(ctx, "INSERT INTO quiz_answers(session_id,request_id,request_json,response_json) VALUES(?,?,?,?)", view.SessionID, input.RequestID, string(request), string(raw)); err != nil {
		return View{}, err
	}
	return view, tx.Commit()
}

func (s *Service) Complete(ctx context.Context, deviceID, id string) (Session, error) {
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	result, err := readSession(ctx, tx, deviceID, id)
	if err != nil {
		return result, err
	}
	if result.State != "passed" && result.State != "complete" && result.State != "cancelled" {
		return result, ErrConflict
	}
	if result.State == "passed" {
		if _, err = tx.ExecContext(ctx, "UPDATE quiz_sessions SET state='complete' WHERE id=?", id); err != nil {
			return result, err
		}
		result.State = "complete"
	}
	return result, tx.Commit()
}
