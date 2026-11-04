package collector

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"

	"quizlock.local/server/internal/questions"
)

type Scope struct {
	Key        string `json:"key"`
	Group      string `json:"group"`
	Label      string `json:"label"`
	Grade      int    `json:"grade"`
	SubjectID  int    `json:"subjectId"`
	GradeID    int    `json:"gradeId"`
	EditionID  int64  `json:"editionId"`
	ChapterID  int64  `json:"chapterId"`
	LessonID   int64  `json:"lessonId"`
	Priority   int    `json:"priority"`
	Wanted     int    `json:"wanted"`
	Received   int    `json:"received"`
	Offset     int    `json:"offset"`
	BaseBudget int    `json:"baseBudget"`
}

func (s Scope) Parameters(limit int) url.Values {
	values := url.Values{"subject_id": {strconv.Itoa(s.SubjectID)}, "grade_id": {strconv.Itoa(s.GradeID)}, "offset": {strconv.Itoa(s.Offset)}, "limit": {strconv.Itoa(limit)}, "random_order": {"false"}}
	if s.EditionID > 0 {
		values.Set("edition_id", strconv.FormatInt(s.EditionID, 10))
	}
	if s.ChapterID > 0 {
		values.Set("chapter_id", strconv.FormatInt(s.ChapterID, 10))
	}
	return values
}

func (c *Collector) scopes(ctx context.Context, date string, subjects []int) ([]Scope, error) {
	service := questions.Service{Store: c.Store}
	books, err := service.Books(ctx)
	if err != nil {
		return nil, err
	}
	lessons, err := service.Lessons(ctx, 0)
	if err != nil {
		return nil, err
	}
	quota, err := service.Quota(ctx)
	if err != nil {
		return nil, err
	}
	progress := map[string]int{}
	rows, err := c.Store.DB.QueryContext(ctx, "SELECT group_key,sum(returned) FROM collection_requests WHERE quota_date=? AND state='imported' GROUP BY group_key", date)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var key string
		var value int
		if err := rows.Scan(&key, &value); err != nil {
			rows.Close()
			return nil, err
		}
		progress[key] = value
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	type cursor struct {
		offset    int
		exhausted string
	}
	cursors := map[string]cursor{}
	rows, err = c.Store.DB.QueryContext(ctx, "SELECT scope_key,offset,exhausted_day FROM collection_cursors")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var key string
		var cur cursor
		if err := rows.Scan(&key, &cur.offset, &cur.exhausted); err != nil {
			rows.Close()
			return nil, err
		}
		cursors[key] = cur
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	result := []Scope{}
	baseBudget := 200 / (10 * len(subjects))
	add := func(s Scope) {
		cur := cursors[s.Key]
		if cur.exhausted == date {
			return
		}
		if cur.exhausted != "" {
			s.Offset = 0
		} else {
			s.Offset = cur.offset
		}
		s.Received = progress[s.Group]
		s.BaseBudget = baseBudget
		if s.Received < baseBudget {
			s.Wanted = min(s.Wanted, baseBudget-s.Received)
		}
		result = append(result, s)
	}
	for grade := 2; grade <= 6; grade++ {
		for semIndex, semester := range []string{"upper", "lower"} {
			for _, subject := range subjects {
				group := fmt.Sprintf("g%d-s%d-%s", grade, subject, semester)
				base := Scope{Group: group, Grade: grade, SubjectID: subject, GradeID: (grade+10)*10 + semIndex + 1, Wanted: 10}
				for _, book := range books {
					if !book.Verified || book.Grade != grade || book.SubjectID != subject || book.Semester != semester || book.ProviderEditionID <= 0 {
						continue
					}
					if book.OccupiedCount < quota.BookCap {
						for _, lesson := range lessons {
							if lesson.BookID != book.ID || !lesson.IsCourse || !lesson.Verified || lesson.ProviderChapterID <= 0 || lesson.OccupiedCount >= quota.LessonCap {
								continue
							}
							s := base
							s.EditionID = book.ProviderEditionID
							s.ChapterID = lesson.ProviderChapterID
							s.LessonID = lesson.ID
							s.Key = fmt.Sprintf("%s-b%d-l%d-v%d-%d-%d", group, book.ID, lesson.ID, book.Revision, s.EditionID, s.ChapterID)
							s.Label = fmt.Sprintf("%d 年级 · %s · %s · %s", grade, semester, book.Edition, lesson.Name)
							s.Priority = 1
							s.Wanted = min(s.Wanted, quota.LessonCap-lesson.OccupiedCount, quota.BookCap-book.OccupiedCount)
							if lesson.OccupiedCount < quota.Baseline {
								s.Priority = 0
								s.Wanted = min(s.Wanted, quota.Baseline-lesson.OccupiedCount)
							}
							add(s)
						}
					}
					s := base
					s.Key = fmt.Sprintf("%s-b%d-e%d", group, book.ID, book.ProviderEditionID)
					s.EditionID = book.ProviderEditionID
					s.Priority = 2
					s.Label = fmt.Sprintf("%d 年级 · %s · %s（课次待归类）", grade, semester, book.Edition)
					add(s)
				}
				s := base
				s.Key = group
				s.Priority = 3
				s.Label = fmt.Sprintf("%d 年级 · %s（教材与课次待归类）", grade, semester)
				add(s)
				// 全年级范围只保留一个分页游标，避免上下册回退时重复取同一页。
				s = base
				s.GradeID = (grade + 10) * 10
				s.Key = fmt.Sprintf("g%d-s%d-year", grade, subject)
				s.Priority = 4
				s.Label = fmt.Sprintf("%d 年级全年（册次、教材与课次待归类）", grade)
				add(s)
			}
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if (a.Received < a.BaseBudget) != (b.Received < b.BaseBudget) {
			return a.Received < a.BaseBudget
		}
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		if a.Received != b.Received {
			return a.Received < b.Received
		}
		return false
	})
	// 科目经过校验，未知科目不会被当成不限制。
	for _, s := range result {
		if !slices.Contains(subjects, s.SubjectID) {
			return nil, fmt.Errorf("采集范围科目无效")
		}
	}
	return result, nil
}
