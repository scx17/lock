package importer

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/storage"
)

type RawQuestion struct {
	ID           int64             `json:"id"`
	SubjectID    int               `json:"subject_id"`
	GradeID      int               `json:"grade_id"`
	Title        string            `json:"title"`
	TitleHTML    string            `json:"title_html"`
	Options      map[string]string `json:"options"`
	OptionsHTML  map[string]string `json:"options_html"`
	Answer       string            `json:"answer"`
	AnswerHTML   string            `json:"answer_html"`
	Analysis     string            `json:"analysis"`
	Kind         string            `json:"question_type"`
	AutoGrade    bool              `json:"is_auto_gradable"`
	HasImages    bool              `json:"has_images"`
	ImageURLs    []string          `json:"image_urls"`
	Subquestions []any             `json:"subquestions"`
	Raw          json.RawMessage   `json:"-"`
}

type Result struct {
	Records           int  `json:"records"`
	Inserted          int  `json:"inserted"`
	IDDuplicates      int  `json:"idDuplicates"`
	ContentDuplicates int  `json:"contentDuplicates"`
	Conflicts         int  `json:"conflicts"`
	AlreadyImported   bool `json:"alreadyImported"`
}

func DecodeQuestion(raw []byte) (RawQuestion, error) {
	var question RawQuestion
	if err := json.Unmarshal(raw, &question); err != nil {
		return question, err
	}
	if question.ID <= 0 || question.SubjectID <= 0 {
		return question, errors.New("来源题目缺少有效 ID 或科目")
	}
	question.Raw = append([]byte(nil), raw...)
	return question, nil
}

func (q RawQuestion) prompt() string {
	if q.TitleHTML != "" {
		return q.TitleHTML
	}
	return q.Title
}

func (q RawQuestion) options() []model.Option {
	values := q.OptionsHTML
	if len(values) == 0 {
		values = q.Options
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	options := make([]model.Option, 0, len(keys))
	for _, key := range keys {
		options = append(options, model.Option{ID: key, Text: values[key]})
	}
	return options
}

func classify(q RawQuestion) (string, []string) {
	reasons := []string{}
	if !q.AutoGrade {
		reasons = append(reasons, "来源未标记为可自动判分")
	}
	if len(q.Subquestions) > 0 {
		reasons = append(reasons, "合题需要拆分")
	}
	complex := hasComplexHTML(q.prompt())
	for _, option := range q.options() {
		complex = complex || hasComplexHTML(option.Text)
	}
	if q.HasImages || len(q.ImageURLs) > 0 || complex {
		reasons = append(reasons, "媒体或复杂结构需要审核")
	}
	answer := PlainHTML(q.Answer)
	switch q.Kind {
	case "单选题":
		valid := false
		texts := map[string]bool{}
		for _, option := range q.options() {
			if option.ID == answer {
				valid = true
			}
			value := PlainHTML(option.Text)
			if value == "" || texts[value] {
				valid = false
				reasons = append(reasons, "选项为空或内容重复")
			}
			texts[value] = true
		}
		if !valid || len(q.options()) < 2 {
			reasons = append(reasons, "单选答案与独立选项不一致")
		}
	case "判断题":
		if answer != "√" && answer != "×" && answer != "正确" && answer != "错误" && answer != "对" && answer != "错" {
			reasons = append(reasons, "判断答案无法确定")
		}
	default:
		reasons = append(reasons, "需要编辑规范化题型和独立答案")
	}
	if answer == "" && PlainHTML(q.AnswerHTML) == "" {
		reasons = append(reasons, "缺少参考答案")
	}
	if len(reasons) > 0 {
		return "needs_review", reasons
	}
	return "machine_checkable", reasons
}

func ImportQuestions(ctx context.Context, store *storage.Store, questions []RawQuestion) (Result, error) {
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback()
	result, err := ImportInTransaction(ctx, tx, questions)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

// ImportInTransaction 将来源、请求日志及采集游标纳入调用方的同一事务。
func ImportInTransaction(ctx context.Context, tx *sql.Tx, questions []RawQuestion) (Result, error) {
	result := Result{Records: len(questions)}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, question := range questions {
		if question.ID <= 0 || question.SubjectID <= 0 {
			return result, errors.New("无效来源身份")
		}
		raw := question.Raw
		if len(raw) == 0 {
			var err error
			raw, err = json.Marshal(question)
			if err != nil {
				return result, err
			}
		}
		fingerprint := Fingerprint(question.SubjectID, question.Kind, question.prompt(), question.options(), question.Subquestions, question.ImageURLs)
		answer := PlainHTML(question.Answer)
		reference := PlainHTML(question.AnswerHTML)
		var sourceID int64
		var storedFingerprint, storedAnswer, storedReference string
		err := tx.QueryRowContext(ctx, `SELECT s.id,s.fingerprint,s.answer_text,s.reference_text FROM source_identities i JOIN source_questions s ON s.id=i.source_id WHERE i.provider='tizhuang' AND i.provider_id=?`, question.ID).Scan(&sourceID, &storedFingerprint, &storedAnswer, &storedReference)
		if err == nil {
			result.IDDuplicates++
			if fingerprint != storedFingerprint || answer != storedAnswer || reference != storedReference {
				if err := saveConflict(ctx, tx, sourceID, question.ID, "同一来源 ID 的题面或答案变化", raw, now); err != nil {
					return result, err
				}
				result.Conflicts++
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
		err = tx.QueryRowContext(ctx, "SELECT id,answer_text,reference_text FROM source_questions WHERE fingerprint=?", fingerprint).Scan(&sourceID, &storedAnswer, &storedReference)
		if err == nil {
			result.ContentDuplicates++
			if _, err := tx.ExecContext(ctx, "UPDATE source_questions SET primary_provider_id=min(primary_provider_id,?) WHERE id=?", question.ID, sourceID); err != nil {
				return result, err
			}
			if answer != storedAnswer || reference != storedReference {
				if err := saveConflict(ctx, tx, sourceID, question.ID, "同题面来源的参考答案不一致", raw, now); err != nil {
					return result, err
				}
				result.Conflicts++
			}
		} else if errors.Is(err, sql.ErrNoRows) {
			options := question.options()
			for i := range options {
				options[i].Text = PlainHTML(options[i].Text)
			}
			optionJSON, _ := json.Marshal(options)
			structure, reasons := classify(question)
			reasonJSON, _ := json.Marshal(reasons)
			grade, semester := GradeAndSemester(question.GradeID)
			inserted, err := tx.ExecContext(ctx, `INSERT INTO source_questions(primary_provider_id,subject_id,grade,semester,source_type,prompt,options_json,answer_text,reference_text,fingerprint,structure_status,review_reasons_json,raw_json,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, question.ID, question.SubjectID, grade, semester, question.Kind, PlainHTML(question.prompt()), string(optionJSON), answer, reference, fingerprint, structure, string(reasonJSON), string(raw), now)
			if err != nil {
				return result, err
			}
			sourceID, err = inserted.LastInsertId()
			if err != nil {
				return result, err
			}
			result.Inserted++
		} else {
			return result, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO source_identities(provider,provider_id,source_id,raw_json,first_seen_at) VALUES('tizhuang',?,?,?,?)", question.ID, sourceID, string(raw), now); err != nil {
			return result, err
		}
	}
	result.AlreadyImported = result.Records > 0 && result.IDDuplicates == result.Records && result.Conflicts == 0
	return result, nil
}

func saveConflict(ctx context.Context, tx *sql.Tx, sourceID, providerID int64, reason string, raw []byte, now string) error {
	result, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO source_conflicts(source_id,provider_id,reason,incoming_hash,raw_json,created_at) VALUES(?,?,?,?,?,?)", sourceID, providerID, reason, Digest(raw), string(raw), now)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count > 0 {
		_, err = tx.ExecContext(ctx, "UPDATE questions SET status='withdrawn',active=0 WHERE source_id=? AND status='published'", sourceID)
	}
	return err
}

func GradeAndSemester(id int) (int, string) {
	grade := id/10 - 10
	if grade < 1 || grade > 6 {
		return 0, ""
	}
	switch id % 10 {
	case 1:
		return grade, "upper"
	case 2:
		return grade, "lower"
	default:
		return grade, ""
	}
}

func ImportBatch(ctx context.Context, store *storage.Store, directory string) (Result, error) {
	file, err := os.Open(filepath.Join(directory, "source-questions.jsonl"))
	if err != nil {
		return Result{}, err
	}
	defer file.Close()
	hash := sha256.New()
	scanner := bufio.NewScanner(io.TeeReader(file, hash))
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	questions := []RawQuestion{}
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var record struct {
			Question json.RawMessage `json:"question"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			return Result{}, err
		}
		question, err := DecodeQuestion(record.Question)
		if err != nil {
			return Result{}, err
		}
		questions = append(questions, question)
	}
	if err := scanner.Err(); err != nil {
		return Result{}, err
	}
	if len(questions) == 0 {
		return Result{}, errors.New("来源文件没有题目")
	}
	result, err := ImportQuestions(ctx, store, questions)
	if err != nil {
		return result, err
	}
	if err := ImportCatalog(ctx, store, filepath.Join(directory, "catalog.json")); err != nil {
		return result, fmt.Errorf("题目已入库，教材目录导入失败，可安全重放: %w", err)
	}
	if _, err := store.DB.ExecContext(ctx, "INSERT OR IGNORE INTO import_batches(id,kind,record_count,source_count,id_duplicates,content_duplicates,conflicts,created_at) VALUES(?,'seed',?,?,?,?,?,?)", fmt.Sprintf("seed:%x", hash.Sum(nil)), result.Records, result.Inserted, result.IDDuplicates, result.ContentDuplicates, result.Conflicts, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return result, err
	}
	return result, nil
}

func ImportCatalog(ctx context.Context, store *storage.Store, filename string) error {
	content, err := os.ReadFile(filename)
	if err != nil {
		return err
	}
	var catalog struct {
		Subjects []struct {
			SubjectID int    `json:"subject_id"`
			EditionID int64  `json:"edition_id"`
			Edition   string `json:"edition_name"`
			Chapters  []struct {
				ID       int64  `json:"id"`
				ParentID int64  `json:"parent_id"`
				Name     string `json:"name"`
				GradeID  int    `json:"grade_id"`
			} `json:"chapters"`
		} `json:"subjects"`
	}
	if err := json.Unmarshal(content, &catalog); err != nil {
		return err
	}
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, subject := range catalog.Subjects {
		for position, chapter := range subject.Chapters {
			grade, semester := GradeAndSemester(chapter.GradeID)
			if grade < 2 || semester == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO textbooks(grade,subject_id,semester,edition,provider_edition_id) VALUES(?,?,?,?,?)", grade, subject.SubjectID, semester, subject.Edition, subject.EditionID); err != nil {
				return err
			}
			var bookID int64
			if err := tx.QueryRowContext(ctx, "SELECT id FROM textbooks WHERE grade=? AND subject_id=? AND semester=? AND edition=?", grade, subject.SubjectID, semester, subject.Edition).Scan(&bookID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO lessons(textbook_id,provider_chapter_id,provider_parent_id,name,position) VALUES(?,?,?,?,?)", bookID, chapter.ID, chapter.ParentID, chapter.Name, (position+1)*10); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
