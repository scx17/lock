package questions

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"quizlock.local/server/internal/importer"
	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/storage"
)

func fixtureService(t *testing.T) (*Service, model.Book, []model.Lesson, []int64) {
	t.Helper()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	service := &Service{Store: store}
	ctx := context.Background()
	book := model.Book{Grade: 2, SubjectID: 2, Semester: "upper", Edition: "测试教材", Verified: true}
	book.ID, err = service.SaveBook(ctx, book)
	if err != nil {
		t.Fatal(err)
	}
	lessons := []model.Lesson{}
	for index := 1; index <= 2; index++ {
		lesson := model.Lesson{BookID: book.ID, Name: fmt.Sprintf("测试课%d", index), Position: index * 10, IsCourse: true, Verified: true}
		lesson.ID, err = service.SaveLesson(ctx, lesson)
		if err != nil {
			t.Fatal(err)
		}
		lessons = append(lessons, lesson)
	}
	raw := []importer.RawQuestion{}
	for index := 1; index <= 6; index++ {
		raw = append(raw, importer.RawQuestion{ID: int64(index), SubjectID: 2, GradeID: 120, TitleHTML: fmt.Sprintf("测试题%d", index), Kind: "单选题", AutoGrade: true, Options: map[string]string{"A": "1", "B": "2"}, Answer: "A", AnswerHTML: "1"})
	}
	if _, err := importer.ImportQuestions(ctx, store, raw); err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for index := 1; index <= 6; index++ {
		var id int64
		if err := store.DB.QueryRow("SELECT source_id FROM source_identities WHERE provider_id=?", index).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return service, book, lessons, ids
}

func questionFixture(sourceID int64, lessonIDs ...int64) model.Question {
	return model.Question{SourceID: sourceID, SubjectID: 2, Kind: "single_choice", Prompt: fmt.Sprintf("规范测试题%d", sourceID), Options: []model.Option{{ID: "A", Text: "1"}, {ID: "B", Text: "2"}}, Answer: model.Answer{ChoiceIDs: []string{"A"}}, LessonIDs: lessonIDs, Reviewed: true}
}

func TestCapacityReserveWithdrawAndCoverage(t *testing.T) {
	service, _, lessons, sources := fixtureService(t)
	ctx := context.Background()
	if err := service.SaveQuota(ctx, model.Quota{Baseline: 2, LessonCap: 3, BookCap: 4}); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for index := 0; index < 3; index++ {
		id, err := service.SaveQuestion(ctx, questionFixture(sources[index], lessons[0].ID), true)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if _, err := service.SaveQuestion(ctx, questionFixture(sources[3], lessons[0].ID), true); !errors.Is(err, ErrCapacity) {
		t.Fatalf("课上限未生效: %v", err)
	}
	if _, err := service.SaveQuestion(ctx, questionFixture(sources[3], lessons[1].ID), true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveQuestion(ctx, questionFixture(sources[4], lessons[1].ID), true); !errors.Is(err, ErrCapacity) {
		t.Fatalf("册上限未生效: %v", err)
	}
	id, err := service.SaveQuestion(ctx, questionFixture(sources[4], lessons[1].ID), false)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := service.Question(ctx, id)
	if err != nil || draft.Active {
		t.Fatalf("满额草稿未进入储备: %+v %v", draft, err)
	}
	if err := service.Withdraw(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	reserved, err := service.ReserveSource(ctx, sources[5], lessons[1].ID)
	if err != nil || !reserved {
		t.Fatalf("来源占位失败: %v", err)
	}
	if _, err := service.SaveQuestion(ctx, draft, true); !errors.Is(err, ErrCapacity) {
		t.Fatalf("未计入待审核占位: %v", err)
	}
	if err := service.ReleaseSource(ctx, sources[5]); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveQuestion(ctx, draft, true); err != nil {
		t.Fatal(err)
	}
	stats, err := service.Stats(ctx)
	if err != nil || stats.Published != 4 || stats.Covered != 2 {
		t.Fatalf("覆盖统计错误: %+v %v", stats, err)
	}
	if err := service.SaveQuota(ctx, model.Quota{Baseline: 2, LessonCap: 3, BookCap: 3}); err == nil {
		t.Fatal("允许把容量降至已有占位以下")
	}
}

func TestPublishingAndCatalogIntegrity(t *testing.T) {
	service, book, lessons, sources := fixtureService(t)
	ctx := context.Background()
	question := questionFixture(sources[0], lessons[0].ID)
	question.Reviewed = false
	if _, err := service.SaveQuestion(ctx, question, true); err == nil {
		t.Fatal("未经审核仍可发布")
	}
	question.Reviewed = true
	question.LessonIDs = nil
	if _, err := service.SaveQuestion(ctx, question, true); err == nil {
		t.Fatal("没有课次仍可发布")
	}
	question.LessonIDs = []int64{lessons[0].ID, lessons[0].ID, lessons[1].ID}
	id, err := service.SaveQuestion(ctx, question, true)
	if err != nil {
		t.Fatal(err)
	}
	books, err := service.Books(ctx)
	if err != nil || books[0].PublishedCount != 1 || books[0].OccupiedCount != 1 {
		t.Fatalf("跨课关联重复增加册库存: %+v %v", books, err)
	}
	book.Verified = false
	if _, err := service.SaveBook(ctx, book); err == nil {
		t.Fatal("有占位时取消教材核准成功")
	}
	lesson := lessons[0]
	lesson.Verified = false
	if _, err := service.SaveLesson(ctx, lesson); err == nil {
		t.Fatal("有占位时取消课程核准成功")
	}
	if err := service.Withdraw(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveLesson(ctx, lesson); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveQuestion(ctx, question, true); err == nil {
		t.Fatal("未核准课次仍可发布")
	}
	if _, err := service.SaveLesson(ctx, model.Lesson{BookID: book.ID, Name: "重复顺序", Position: lessons[1].Position, IsCourse: true, Verified: true}); err == nil {
		t.Fatal("允许重复核准顺序")
	}
}
