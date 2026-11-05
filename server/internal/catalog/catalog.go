package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/storage"
)

type Core struct {
	ID        string         `json:"id"`
	SubjectID int            `json:"subjectId"`
	Kind      string         `json:"kind"`
	Prompt    string         `json:"prompt"`
	Options   []model.Option `json:"options,omitempty"`
	Answer    model.Answer   `json:"answer"`
}

func (c Core) Model() model.Question {
	return model.Question{ID: c.ID, SubjectID: c.SubjectID, Kind: c.Kind, Prompt: c.Prompt, Options: c.Options, Answer: c.Answer}
}
func (c Core) Digest() string  { raw, _ := json.Marshal(c); return Digest(raw) }
func Digest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

type Association struct {
	TextbookName string `json:"textbookName"`
	LessonName   string `json:"lessonName"`
	Position     int    `json:"position"`
	TextbookID   int64  `json:"textbookId"`
	LessonID     int64  `json:"lessonId"`
	Grade        int    `json:"grade"`
	SubjectID    int    `json:"subjectId"`
	Semester     string `json:"semester"`
	Revision     int    `json:"revision"`
}
type Question struct {
	Core
	Associations []Association `json:"associations"`
	Revision     int64         `json:"-"`
}
type Change struct {
	Revision      int64     `json:"revision"`
	QuestionID    string    `json:"questionId"`
	Deleted       bool      `json:"deleted"`
	Question      *Question `json:"question,omitempty"`
	ContentDigest string    `json:"contentDigest"`
	ChainDigest   string    `json:"chainDigest"`
}
type Cursor struct {
	Epoch    string `json:"epoch"`
	Revision int64  `json:"revision"`
	Digest   string `json:"digest"`
}
type Delta struct {
	Cursor
	Requested Cursor   `json:"requested"`
	Through   int64    `json:"through"`
	Reset     bool     `json:"reset"`
	Complete  bool     `json:"complete"`
	Items     []Change `json:"items"`
}

func Chain(previous string, c Change) string {
	return Digest([]byte(fmt.Sprintf("%s\n%d\n%s\n%t\n%s", previous, c.Revision, c.QuestionID, c.Deleted, c.ContentDigest)))
}

func published(ctx context.Context, tx *sql.Tx) ([]Question, error) {
	rows, err := tx.QueryContext(ctx, `SELECT q.id,q.subject_id,q.kind,q.prompt,q.options_json,q.answer_json,b.id,l.id,b.grade,b.subject_id,b.semester,b.revision,b.edition,l.name,l.position FROM questions q JOIN question_lessons ql ON ql.question_id=q.id JOIN lessons l ON l.id=ql.lesson_id JOIN textbooks b ON b.id=l.textbook_id WHERE q.status='published' AND q.active=1 AND q.reviewed=1 AND ql.verified=1 AND l.verified=1 AND l.is_course=1 AND b.verified=1 AND b.grade BETWEEN 2 AND 6 AND q.subject_id=b.subject_id ORDER BY q.id,b.id,l.position,l.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Question{}
	indices := map[string]int{}
	for rows.Next() {
		var q Question
		var a Association
		var options, answer string
		if err := rows.Scan(&q.ID, &q.SubjectID, &q.Kind, &q.Prompt, &options, &answer, &a.TextbookID, &a.LessonID, &a.Grade, &a.SubjectID, &a.Semester, &a.Revision, &a.TextbookName, &a.LessonName, &a.Position); err != nil {
			return nil, err
		}
		if i, ok := indices[q.ID]; ok {
			result[i].Associations = append(result[i].Associations, a)
			continue
		}
		if err := json.Unmarshal([]byte(options), &q.Options); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(answer), &q.Answer); err != nil {
			return nil, err
		}
		q.Associations = []Association{a}
		indices[q.ID] = len(result)
		result = append(result, q)
	}
	return result, rows.Err()
}

// Materialize 只在已发布题或目录改变后生成不可变增量，分页期间不读取变化中的题面。
func Materialize(ctx context.Context, tx *sql.Tx) error {
	var format string
	err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='client_catalog_payload_format'").Scan(&format)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var generation, materialized int64
	if err := tx.QueryRowContext(ctx, "SELECT generation,materialized FROM client_catalog_state WHERE id=1").Scan(&generation, &materialized); err != nil {
		return err
	}
	if generation == materialized && format == "2" {
		return nil
	}
	questions, err := published(ctx, tx)
	if err != nil {
		return err
	}
	previous := map[string]string{}
	rows, err := tx.QueryContext(ctx, "SELECT question_id,content_digest FROM client_catalog_current")
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, digest string
		if err := rows.Scan(&id, &digest); err != nil {
			rows.Close()
			return err
		}
		previous[id] = digest
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var chain string
	err = tx.QueryRowContext(ctx, "SELECT chain_digest FROM client_catalog_changes ORDER BY revision DESC LIMIT 1").Scan(&chain)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	appendChange := func(id string, deleted bool, raw []byte) error {
		c := Change{QuestionID: id, Deleted: deleted, ContentDigest: Digest(raw)}
		res, err := tx.ExecContext(ctx, "INSERT INTO client_catalog_changes(question_id,deleted,payload_json,content_digest,chain_digest) VALUES(?,?,?,?, '')", id, deleted, string(raw), c.ContentDigest)
		if err != nil {
			return err
		}
		c.Revision, err = res.LastInsertId()
		if err != nil {
			return err
		}
		c.ChainDigest = Chain(chain, c)
		chain = c.ChainDigest
		_, err = tx.ExecContext(ctx, "UPDATE client_catalog_changes SET chain_digest=? WHERE revision=?", chain, c.Revision)
		return err
	}
	for _, q := range questions {
		raw, err := json.Marshal(q)
		if err != nil {
			return err
		}
		digest := Digest(raw)
		old, exists := previous[q.ID]
		delete(previous, q.ID)
		if exists && old == digest {
			continue
		}
		if err := appendChange(q.ID, false, raw); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO client_catalog_current(question_id,payload_json,content_digest) VALUES(?,?,?) ON CONFLICT(question_id) DO UPDATE SET payload_json=excluded.payload_json,content_digest=excluded.content_digest", q.ID, string(raw), digest); err != nil {
			return err
		}
	}
	ids := make([]string, 0, len(previous))
	for id := range previous {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if err := appendChange(id, true, []byte("null")); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM client_catalog_current WHERE question_id=?", id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE client_catalog_state SET materialized=? WHERE id=1", generation); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES('client_catalog_payload_format','2') ON CONFLICT(key) DO UPDATE SET value='2'")
	return err
}

func Changes(ctx context.Context, store *storage.Store, cursor Cursor, through int64) (Delta, error) {
	requested := cursor
	if cursor.Revision < 0 || through < 0 {
		return Delta{}, errors.New("题库游标无效")
	}
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		return Delta{}, err
	}
	defer tx.Rollback()
	if err := Materialize(ctx, tx); err != nil {
		return Delta{}, err
	}
	var epoch string
	var head int64
	if err := tx.QueryRowContext(ctx, "SELECT epoch FROM client_catalog_state WHERE id=1").Scan(&epoch); err != nil {
		return Delta{}, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(revision),0) FROM client_catalog_changes").Scan(&head); err != nil {
		return Delta{}, err
	}
	reset := cursor.Epoch != epoch || cursor.Revision > head
	if !reset && cursor.Revision > 0 {
		var expected string
		err := tx.QueryRowContext(ctx, "SELECT chain_digest FROM client_catalog_changes WHERE revision=?", cursor.Revision).Scan(&expected)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Delta{}, err
		}
		reset = expected != cursor.Digest || err != nil
	}
	if cursor.Revision == 0 && cursor.Digest != "" {
		reset = true
	}
	if reset {
		cursor = Cursor{Epoch: epoch}
		through = head
	}
	if through == 0 {
		through = head
	}
	if through < cursor.Revision || through > head {
		return Delta{}, quiz.ErrConflict
	}
	result := Delta{Cursor: cursor, Requested: requested, Through: through, Reset: reset, Items: []Change{}}
	rows, err := tx.QueryContext(ctx, "SELECT revision,question_id,deleted,payload_json,content_digest,chain_digest FROM client_catalog_changes WHERE revision>? AND revision<=? ORDER BY revision LIMIT 100", cursor.Revision, through)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var c Change
		var raw string
		if err := rows.Scan(&c.Revision, &c.QuestionID, &c.Deleted, &raw, &c.ContentDigest, &c.ChainDigest); err != nil {
			rows.Close()
			return result, err
		}
		if !c.Deleted {
			var q Question
			if err := json.Unmarshal([]byte(raw), &q); err != nil {
				rows.Close()
				return result, err
			}
			q.Revision = c.Revision
			c.Question = &q
		}
		result.Items = append(result.Items, c)
		result.Revision, result.Digest = c.Revision, c.ChainDigest
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	result.Epoch = epoch
	result.Complete = result.Revision == through
	return result, tx.Commit()
}

func Matches(q Question, p quiz.Policy) (bool, error) {
	if len(p.QuestionScopes) == 0 {
		return true, nil
	}
	for _, s := range p.QuestionScopes {
		if s.LessonRange != nil && (len(s.LessonIDs) == 0 || len(s.CatalogVersions) == 0) {
			return false, quiz.ErrConflict
		}
		for _, a := range q.Associations {
			if revision, ok := s.CatalogVersions[strconv.FormatInt(a.TextbookID, 10)]; ok && revision != a.Revision {
				return false, quiz.ErrConflict
			}
			if (len(s.Grades) == 0 || slices.Contains(s.Grades, a.Grade)) && (len(s.SubjectIDs) == 0 || slices.Contains(s.SubjectIDs, a.SubjectID)) && (len(s.TextbookIDs) == 0 || slices.Contains(s.TextbookIDs, a.TextbookID)) && (len(s.Semesters) == 0 || slices.Contains(s.Semesters, a.Semester)) && (len(s.Kinds) == 0 || slices.Contains(s.Kinds, q.Kind)) && (len(s.LessonIDs) == 0 || slices.Contains(s.LessonIDs, a.LessonID)) {
				return true, nil
			}
		}
	}
	return false, nil
}
