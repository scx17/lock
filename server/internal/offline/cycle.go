package offline

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/quiz"
)

func (e *Engine) beginCycle(ctx context.Context, tx *sql.Tx, s *localState) error {
	policy := s.PendingPolicy
	s.AppliedSource = "server"
	s.LockOnly = !e.licenseInfoLocked(*s).Authorized
	if s.LocalPolicy != nil {
		policy = *s.LocalPolicy
		s.AppliedSource = "local"
		if !s.LockOnly {
			var err error
			policy, err = resolveLocalPolicy(ctx, tx, policy)
			if err != nil {
				return err
			}
		}
	}
	pool := []CachedQuestion{}
	if !s.LockOnly {
		var err error
		pool, err = cachedPool(ctx, tx, policy)
		if err != nil {
			return err
		}
		if len(pool) < 2 {
			return quiz.ErrPool
		}
	}
	s.Policy = policy
	s.CycleID = uuid.NewString()
	s.Token = rand.Text() + rand.Text()
	s.Elapsed = 0
	s.Index = -1
	s.AssignmentID = ""
	s.Reason = ""
	s.Phase = "Counting"
	raw, _ := json.Marshal(pool)
	_, err := tx.ExecContext(ctx, "INSERT INTO cycles(id,token,pool) VALUES(?,?,?)", s.CycleID, s.Token, string(raw))
	return err
}

func (e *Engine) Tick(ctx context.Context) error {
	boot, tick, err := e.Clock.Reading()
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	wasInstalling := e.state.Update.State == "installing"
	if err := e.reconcileUpdateLocked(ctx); err != nil {
		return err
	}
	if wasInstalling {
		e.state.Boot, e.state.Tick = boot, tick
	}
	if e.state.Update.State == "installing" {
		return nil
	}
	before := e.state.Phase
	clean := e.state.CleanStop
	if !clean && e.state.Phase == "Counting" && e.state.Boot == boot && tick >= e.state.Tick {
		e.state.Elapsed += tick - e.state.Tick
	}
	e.state.Boot, e.state.Tick = boot, tick
	e.state.CleanStop = false
	if e.state.Mode == "enabled" && len(e.passwordHash) > 0 && (e.state.Phase == "NotReady" || e.state.CycleID == "") {
		err = e.persist(ctx, func(tx *sql.Tx, s *localState) error { return e.beginCycle(ctx, tx, s) })
		if err != nil {
			return err
		}
	}
	if e.state.Mode == "enabled" && e.state.Phase == "Counting" && e.state.Elapsed >= int64(time.Duration(e.state.Policy.IntervalSeconds)*time.Second) {
		return e.persist(ctx, func(tx *sql.Tx, s *localState) error {
			if s.LockOnly {
				s.Phase = "StartingQuiz"
				return nil
			}
			pool, err := readPool(ctx, tx, s.CycleID)
			if err != nil {
				return err
			}
			index, err := pick(ctx, tx, pool, -1)
			if err != nil {
				return err
			}
			s.Index, s.AssignmentID, s.Phase = index, uuid.NewString(), "StartingQuiz"
			return nil
		})
	}
	if clean || before != e.state.Phase || tick < e.lastSaved || tick-e.lastSaved >= int64(5*time.Second) {
		return e.persist(ctx, func(*sql.Tx, *localState) error { return nil })
	}
	return nil
}

func currentView(s localState, pool []CachedQuestion) (quiz.View, error) {
	result := quiz.View{SessionID: s.CycleID, AssignmentID: s.AssignmentID}
	if s.LockOnly && (s.Phase == "StartingQuiz" || s.Phase == "Locked") {
		result.LockOnly = true
		result.Message = "本轮为无题锁屏。请使用 Ctrl+Q 输入管理密码，或由后台解锁。"
		return result, nil
	}
	if s.Phase == "Restoring" && s.Reason == "passed" {
		result.Passed = true
		result.AssignmentID = ""
		return result, nil
	}
	if (s.Phase != "StartingQuiz" && s.Phase != "Locked") || s.Index < 0 || s.Index >= len(pool) {
		return result, quiz.ErrConflict
	}
	q := quiz.Project(pool[s.Index].Question.Core.Model())
	result.Question = &q
	return result, nil
}
func (e *Engine) Current(ctx context.Context, token string) (quiz.View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if token == "" || token != e.state.Token {
		return quiz.View{}, quiz.ErrNotFound
	}
	pool, err := readPool(ctx, e.DB, e.state.CycleID)
	if err != nil {
		return quiz.View{}, err
	}
	return currentView(e.state, pool)
}

func (e *Engine) Answer(ctx context.Context, token string, input quiz.AnswerInput) (quiz.View, error) {
	if input.RequestID == "" || len(input.RequestID) > 128 || input.AssignmentID == "" || len(input.Blanks) > 20 || len(input.ChoiceIDs) > 12 {
		return quiz.View{}, errors.New("答题请求格式无效")
	}
	for _, blank := range input.Blanks {
		if len(blank) > 2000 {
			return quiz.View{}, errors.New("输入答案过长")
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if token == "" || token != e.state.Token {
		return quiz.View{}, quiz.ErrNotFound
	}
	var result quiz.View
	if e.state.LockOnly {
		return result, license.ErrRequired
	}
	err := e.persist(ctx, func(tx *sql.Tx, s *localState) error {
		request, _ := json.Marshal(input)
		var previous, response string
		err := tx.QueryRowContext(ctx, "SELECT request,response FROM answers WHERE cycle_id=? AND request_id=?", s.CycleID, input.RequestID).Scan(&previous, &response)
		if err == nil {
			if previous != string(request) {
				return quiz.ErrConflict
			}
			return json.Unmarshal([]byte(response), &result)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		pool, err := readPool(ctx, tx, s.CycleID)
		if err != nil {
			return err
		}
		view, err := currentView(*s, pool)
		if err != nil {
			return err
		}
		if view.Passed || input.AssignmentID != s.AssignmentID {
			return quiz.ErrConflict
		}
		q := pool[s.Index]
		correct := quiz.Judge(q.Question.Core.Model(), input)
		wrong := 0
		if !correct {
			wrong = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO stats(question_id,attempts,wrong,level) VALUES(?,1,?,?) ON CONFLICT(question_id) DO UPDATE SET attempts=stats.attempts+1,wrong=stats.wrong+excluded.wrong,level=CASE WHEN excluded.wrong=1 THEN min(stats.level+1,4) ELSE max(stats.level-1,0) END`, q.Question.ID, wrong, wrong); err != nil {
			return err
		}
		s.AttemptSequence++
		event := device.OfflineAttempt{EventID: uuid.NewString(), Sequence: s.AttemptSequence, CycleID: s.CycleID, QuestionID: q.Question.ID, Epoch: q.Epoch, Revision: q.Revision, QuestionDigest: q.Question.Core.Digest(), Input: input, AnsweredAt: e.Clock.Now().UTC()}
		raw, _ := json.Marshal(event)
		if _, err := tx.ExecContext(ctx, "INSERT INTO pending_answers(sequence,event_id,json) VALUES(?,?,?)", event.Sequence, event.EventID, string(raw)); err != nil {
			return err
		}
		if correct {
			s.Phase, s.Reason = "Restoring", "passed"
		} else {
			index, err := pick(ctx, tx, pool, s.Index)
			if err != nil {
				return err
			}
			s.Index, s.AssignmentID = index, uuid.NewString()
		}
		result, err = currentView(*s, pool)
		if err != nil {
			return err
		}
		raw, _ = json.Marshal(result)
		_, err = tx.ExecContext(ctx, "INSERT INTO answers(cycle_id,request_id,request,response) VALUES(?,?,?,?)", s.CycleID, input.RequestID, string(request), string(raw))
		return err
	})
	return result, err
}

func suspend(s *localState, id string) {
	s.Mode, s.SuspensionID = "suspended", id
	if s.CycleID != "" {
		s.Phase, s.Reason = "Restoring", "suspended"
	} else {
		s.Phase = "Exempt"
	}
}
func (e *Engine) Password(ctx context.Context, password string) (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	correct, err := e.checkPasswordLocked(ctx, password)
	if err != nil || !correct {
		return false, err
	}
	err = e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		suspend(s, uuid.NewString())
		s.EventSequence++
		s.Events = append(s.Events, device.Event{EventID: uuid.NewString(), Sequence: s.EventSequence, Kind: "password_suspend", SuspensionID: s.SuspensionID, ControlRevision: s.ControlRevision})
		return nil
	})
	return correct, err
}
func (e *Engine) Authorized(token string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return token != "" && token == e.state.Token && e.state.Phase == "Restoring" && (e.state.Reason == "passed" || e.state.Reason == "suspended")
}
func (e *Engine) Started(ctx context.Context, cycle string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if cycle != e.state.CycleID {
		return quiz.ErrConflict
	}
	if e.state.Phase == "Locked" {
		return nil
	}
	if e.state.Phase != "StartingQuiz" {
		return quiz.ErrConflict
	}
	return e.persist(ctx, func(_ *sql.Tx, s *localState) error { s.Phase = "Locked"; return nil })
}
func (e *Engine) Restored(ctx context.Context, cycle string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if cycle != e.state.CycleID || e.state.Phase != "Restoring" {
		return quiz.ErrConflict
	}
	return e.persist(ctx, func(tx *sql.Tx, s *localState) error {
		s.CycleID, s.Token, s.AssignmentID, s.Reason = "", "", "", ""
		s.Elapsed = 0
		s.Index = -1
		if s.Mode == "suspended" {
			s.Phase = "Exempt"
			return nil
		}
		s.Phase = "NotReady"
		return nil
	})
}
