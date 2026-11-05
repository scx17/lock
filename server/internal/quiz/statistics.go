package quiz

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"math/big"
	"time"
)

const statisticsPageSize = 30
const maxReviewLevel = 4

type AnswerSummary struct {
	Attempts        int     `json:"attempts"`
	WrongAnswers    int     `json:"wrongAnswers"`
	WrongRate       float64 `json:"wrongRate"`
	WrongQuestions  int     `json:"wrongQuestions"`
	ReviewQuestions int     `json:"reviewQuestions"`
}

type Mistake struct {
	DeviceID       string  `json:"deviceId"`
	DeviceName     string  `json:"deviceName"`
	QuestionID     string  `json:"questionId"`
	Prompt         string  `json:"prompt"`
	SubjectID      int     `json:"subjectId"`
	Kind           string  `json:"kind"`
	Status         string  `json:"status"`
	Attempts       int     `json:"attempts"`
	WrongAnswers   int     `json:"wrongAnswers"`
	WrongRate      float64 `json:"wrongRate"`
	Weight         int     `json:"weight"`
	LastAnsweredAt string  `json:"lastAnsweredAt"`
	LastWrongAt    string  `json:"lastWrongAt"`
}

type Statistics struct {
	DeviceID string        `json:"deviceId"`
	Summary  AnswerSummary `json:"summary"`
	Items    []Mistake     `json:"items"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize"`
}

func errorRate(wrong, attempts int) float64 {
	if attempts == 0 {
		return 0
	}
	return float64(wrong) * 100 / float64(attempts)
}

func ReviewWeight(level int) int { return 1 + 2*min(maxReviewLevel, max(0, level)) }

// RecordAttemptInTransaction 与判题结果、换题和幂等记录共用事务；重复请求不会进入此处。
func RecordAttemptInTransaction(ctx context.Context, tx *sql.Tx, deviceID, questionID string, correct bool, now time.Time) error {
	wrong, lastWrong := 0, ""
	answeredAt := now.UTC().Format("2006-01-02T15:04:05.000000000Z")
	if !correct {
		wrong, lastWrong = 1, answeredAt
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO quiz_question_stats(device_id,question_id,attempts,wrong_answers,review_level,last_answered_at,last_wrong_at)
 VALUES(?,?,1,?,?,?,?)
 ON CONFLICT(device_id,question_id) DO UPDATE SET
 attempts=quiz_question_stats.attempts+1,
 wrong_answers=quiz_question_stats.wrong_answers+excluded.wrong_answers,
 review_level=CASE WHEN excluded.wrong_answers=1 THEN min(quiz_question_stats.review_level+1,?) ELSE max(quiz_question_stats.review_level-1,0) END,
 last_answered_at=excluded.last_answered_at,
 last_wrong_at=CASE WHEN excluded.wrong_answers=1 THEN excluded.last_wrong_at ELSE quiz_question_stats.last_wrong_at END`, deviceID, questionID, wrong, wrong, answeredAt, lastWrong, maxReviewLevel)
	return err
}

// selectionWeights 只使用本设备的错题记录，当前策略题池之外的错题不会被加入。
func selectionWeights(ctx context.Context, db Reader, deviceID string, pool []snapshot, exclude int) ([]int, error) {
	rows, err := db.QueryContext(ctx, "SELECT question_id,review_level FROM quiz_question_stats WHERE device_id=? AND review_level>0", deviceID)
	if err != nil {
		return nil, err
	}
	levels := map[string]int{}
	for rows.Next() {
		var id string
		var level int
		if err := rows.Scan(&id, &level); err != nil {
			rows.Close()
			return nil, err
		}
		levels[id] = level
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	weights := make([]int, len(pool))
	for i, item := range pool {
		if i != exclude {
			weights[i] = ReviewWeight(levels[item.Question.ID])
		}
	}
	return weights, nil
}

func indexForTicket(weights []int, ticket int) int {
	for index, weight := range weights {
		if ticket < weight {
			return index
		}
		ticket -= weight
	}
	return -1
}

func weightedIndex(ctx context.Context, db Reader, deviceID string, pool []snapshot, exclude int) (int, error) {
	weights, err := selectionWeights(ctx, db, deviceID, pool, exclude)
	if err != nil {
		return 0, err
	}
	return DrawWeightedIndex(weights)
}

func DrawWeightedIndex(weights []int) (int, error) {
	total := 0
	for _, weight := range weights {
		total += weight
	}
	if total == 0 {
		return 0, ErrPool
	}
	ticket, err := rand.Int(rand.Reader, big.NewInt(int64(total)))
	if err != nil {
		return 0, err
	}
	return indexForTicket(weights, int(ticket.Int64())), nil
}

func (s *Service) Statistics(ctx context.Context, deviceID string, page int) (Statistics, error) {
	result := Statistics{DeviceID: deviceID, Page: page, PageSize: statisticsPageSize, Items: []Mistake{}}
	if page < 1 || page > 1000000 {
		return result, errors.New("页码无效")
	}
	tx, err := s.Store.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if deviceID != "" {
		var id string
		err := tx.QueryRowContext(ctx, "SELECT id FROM devices WHERE id=?", deviceID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return result, ErrNotFound
		}
		if err != nil {
			return result, err
		}
	}
	err = tx.QueryRowContext(ctx, `SELECT coalesce(sum(attempts),0),coalesce(sum(wrong_answers),0),count(DISTINCT CASE WHEN wrong_answers>0 THEN question_id END),count(DISTINCT CASE WHEN review_level>0 THEN question_id END) FROM quiz_question_stats WHERE (?='' OR device_id=?)`, deviceID, deviceID).Scan(&result.Summary.Attempts, &result.Summary.WrongAnswers, &result.Summary.WrongQuestions, &result.Summary.ReviewQuestions)
	if err != nil {
		return result, err
	}
	result.Summary.WrongRate = errorRate(result.Summary.WrongAnswers, result.Summary.Attempts)
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM quiz_question_stats WHERE wrong_answers>0 AND (?='' OR device_id=?)", deviceID, deviceID).Scan(&result.Total); err != nil {
		return result, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT d.id,d.name,q.id,q.prompt,q.subject_id,q.kind,q.status,s.attempts,s.wrong_answers,s.review_level,s.last_answered_at,s.last_wrong_at
 FROM quiz_question_stats s JOIN devices d ON d.id=s.device_id JOIN questions q ON q.id=s.question_id
 WHERE s.wrong_answers>0 AND (?='' OR s.device_id=?)
 ORDER BY s.review_level DESC,s.wrong_answers DESC,s.last_wrong_at DESC,d.id,q.id LIMIT ? OFFSET ?`, deviceID, deviceID, statisticsPageSize, (page-1)*statisticsPageSize)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var item Mistake
		var level int
		if err := rows.Scan(&item.DeviceID, &item.DeviceName, &item.QuestionID, &item.Prompt, &item.SubjectID, &item.Kind, &item.Status, &item.Attempts, &item.WrongAnswers, &level, &item.LastAnsweredAt, &item.LastWrongAt); err != nil {
			return result, err
		}
		item.Weight, item.WrongRate = ReviewWeight(level), errorRate(item.WrongAnswers, item.Attempts)
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}
