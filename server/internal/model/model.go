package model

import "encoding/json"

type Option struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type Answer struct {
	ChoiceIDs      []string   `json:"choiceIds,omitempty"`
	Blanks         [][]string `json:"blanks,omitempty"`
	IgnoreCase     bool       `json:"ignoreCase"`
	NormalizeWidth bool       `json:"normalizeWidth"`
}

type Source struct {
	ID            int64
	ProviderID    int64
	SubjectID     int
	Grade         int
	Semester      string
	Kind          string
	Prompt        string
	Options       []Option
	AnswerText    string
	Reference     string
	Structure     string
	Reasons       []string
	IdentityCount int
	Reserved      bool
	Fingerprint   string
	CreatedAt     string
	Raw           json.RawMessage
}

type Book struct {
	ID                int64  `json:"id"`
	Grade             int    `json:"grade"`
	SubjectID         int    `json:"subjectId"`
	Semester          string `json:"semester"`
	Edition           string `json:"edition"`
	ProviderEditionID int64  `json:"providerEditionId"`
	Verified          bool   `json:"verified"`
	Revision          int    `json:"revision"`
	LessonCount       int    `json:"lessonCount"`
	PublishedCount    int    `json:"publishedCount"`
	OccupiedCount     int    `json:"occupiedCount"`
}

type Lesson struct {
	ID                int64  `json:"id"`
	BookID            int64  `json:"textbookId"`
	ProviderChapterID int64  `json:"providerChapterId"`
	ProviderParentID  int64  `json:"providerParentId"`
	Name              string `json:"name"`
	Position          int    `json:"position"`
	IsCourse          bool   `json:"isCourse"`
	Verified          bool   `json:"verified"`
	PublishedCount    int    `json:"publishedCount"`
	OccupiedCount     int    `json:"occupiedCount"`
}

type Question struct {
	ID          string   `json:"id"`
	SourceID    int64    `json:"-"`
	SubjectID   int      `json:"subjectId"`
	Kind        string   `json:"kind"`
	Prompt      string   `json:"prompt"`
	Options     []Option `json:"options,omitempty"`
	Answer      Answer   `json:"-"`
	Status      string   `json:"-"`
	Active      bool     `json:"-"`
	Reviewed    bool     `json:"-"`
	LessonIDs   []int64  `json:"-"`
	Fingerprint string   `json:"-"`
	UpdatedAt   string   `json:"-"`
}

type Stats struct {
	Sources   int
	SourceIDs int
	Questions int
	Published int
	Active    int
	Reserve   int
	Books     int
	Courses   int
	Covered   int
}

type Quota struct {
	Baseline  int `json:"baseline"`
	LessonCap int `json:"lessonCap"`
	BookCap   int `json:"bookCap"`
}

func SubjectName(id int) string {
	switch id {
	case 1:
		return "语文"
	case 2:
		return "数学"
	case 3:
		return "英语"
	case 10:
		return "科学"
	case 11:
		return "道德与法治"
	default:
		return "其他科目"
	}
}

func KindName(kind string) string {
	switch kind {
	case "single_choice":
		return "单选题"
	case "multiple_choice":
		return "多选题"
	case "true_false":
		return "判断题"
	case "short_text":
		return "输入题"
	default:
		return kind
	}
}
