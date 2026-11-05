package starter

import (
	"context"
	_ "embed"
	"encoding/json"
	"time"

	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/importer"
	"quizlock.local/server/internal/storage"
)

//go:embed questions.json
var bank []byte

func Questions() ([]catalog.Question, error) {
	var cores []catalog.Core
	if err := json.Unmarshal(bank, &cores); err != nil {
		return nil, err
	}
	result := make([]catalog.Question, len(cores))
	for i, c := range cores {
		result[i] = catalog.Question{Core: c, Associations: []catalog.Association{{Grade: 2, SubjectID: 2, Semester: "upper", Revision: 1}}}
	}
	return result, nil
}

// Import 只创建起步题库，不覆盖家长对既有条目的编辑、撤回或目录调整。
func Import(ctx context.Context, store *storage.Store) error {
	items, err := Questions()
	if err != nil {
		return err
	}
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var done int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM settings WHERE key='starter_bank_v1'").Scan(&done); err != nil {
		return err
	}
	if done > 0 {
		return nil
	}
	_, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO textbooks(grade,subject_id,semester,edition,verified) VALUES(2,2,'upper','通用基础算术起步包（非学校教材）',1)")
	if err != nil {
		return err
	}
	var bookID, lessonID int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM textbooks WHERE grade=2 AND subject_id=2 AND semester='upper' AND edition='通用基础算术起步包（非学校教材）'").Scan(&bookID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO lessons(textbook_id,name,position,is_course,verified) VALUES(?,'基础四则运算',1,1,1)", bookID)
	if err != nil {
		return err
	}
	lessonID, err = res.LastInsertId()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for i, q := range items {
		opts, _ := json.Marshal(q.Options)
		answer, _ := json.Marshal(q.Answer)
		raw, _ := json.Marshal(q.Core)
		fingerprint := importer.Fingerprint(2, q.Kind, q.Prompt, q.Options, nil, nil)
		res, err := tx.ExecContext(ctx, `INSERT INTO source_questions(primary_provider_id,subject_id,grade,semester,source_type,prompt,options_json,answer_text,reference_text,fingerprint,structure_status,review_reasons_json,raw_json,created_at) VALUES(?,2,2,'upper',?,?,?,?,?,?,'reviewed','[]',?,?)`, i+1, q.Kind, q.Prompt, string(opts), string(answer), "自编通用基础题；答案已逐题核对。", fingerprint, string(raw), now)
		if err != nil {
			return err
		}
		sourceID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO source_identities(provider,provider_id,source_id,raw_json,first_seen_at) VALUES('quizlock_builtin',?,?,?,?)", i+1, sourceID, string(raw), now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO questions(id,source_id,subject_id,kind,prompt,options_json,answer_json,fingerprint,status,active,reviewed,updated_at) VALUES(?,?,2,?,?,?,?,?,'published',1,1,?)", q.ID, sourceID, q.Kind, q.Prompt, string(opts), string(answer), fingerprint, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO question_lessons(question_id,lesson_id,verified) VALUES(?,?,1)", q.ID, lessonID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES('starter_bank_v1','1')"); err != nil {
		return err
	}
	return tx.Commit()
}
