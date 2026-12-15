package web

import (
	"fmt"

	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

type classDTO struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Size         int    `json:"size"`
	CourseNumber string `json:"courseNumber"`
	Term         string `json:"term"`
	Year         int    `json:"year"`
	Label        string `json:"label"`
}

func classOf(c roster.Summary) classDTO {
	return classDTO{c.ID, c.Name, c.Size, c.CourseNumber, string(c.Term), c.Year, c.Label()}
}

func classesOf(list []roster.Summary) []classDTO {
	out := make([]classDTO, 0, len(list))
	for _, c := range list {
		out = append(out, classOf(c))
	}
	return out
}

type homeworkDTO struct {
	grader.Homework
	Name         string `json:"name"`
	DisplayTitle string `json:"displayTitle,omitempty"`
	ClassID      int64  `json:"classId"`
}

func homeworkOf(hw grader.Homework) homeworkDTO {
	if hw.Questions == nil {
		hw.Questions = []grader.Question{}
	}
	return homeworkDTO{hw, hw.GradebookTitle(), hw.DisplayTitle, hw.ClassID}
}

type studentDTO struct {
	grader.Student
	DisplayID string `json:"displayId"`
}

func studentOf(s grader.Student) studentDTO { return studentDTO{s, s.DisplayID()} }

func studentsOf(list []grader.Student) []studentDTO {
	out := make([]studentDTO, 0, len(list))
	for _, s := range list {
		out = append(out, studentOf(s))
	}
	return out
}

type recordDTO struct {
	Adjustment       float64        `json:"adjustment"`
	AdjustmentReason string         `json:"adjustmentReason,omitempty"`
	Student          studentDTO     `json:"student"`
	Grades           []grader.Grade `json:"grades"`
	Feedback         string         `json:"feedback"`
	Usage            grader.Usage   `json:"usage"`
	HasUsage         bool           `json:"hasUsage"`
	Complete         bool           `json:"complete"`
	GroupKey         string         `json:"groupKey,omitempty"`
	GroupFile        string         `json:"groupFile,omitempty"`
	MemberEvidence   string         `json:"memberEvidence,omitempty"`
	Raw              float64        `json:"raw"`
	Possible         float64        `json:"possible"`
	Final            float64        `json:"final"`
}

func totals(hw grader.Homework, grades []grader.Grade, adjustment float64) (raw, possible, final float64) {
	for _, g := range grades {
		raw += g.Score
	}
	for _, q := range hw.Questions {
		possible += q.TotalPoints
	}
	return raw, possible, grader.AdjustedScore(raw, possible, hw.TotalPoints, adjustment)
}

func recordOf(hw grader.Homework, r grader.Record) recordDTO {
	grades := r.Grades
	if grades == nil {
		grades = []grader.Grade{}
	}
	raw, possible, final := totals(hw, grades, r.Adjustment)
	return recordDTO{r.Adjustment, r.AdjustmentReason, studentOf(r.Student), grades, r.Feedback, r.Usage, r.HasUsage, r.Complete, r.GroupKey, r.GroupFile, r.MemberEvidence, raw, possible, final}
}

func recordsOf(hw grader.Homework, list []grader.Record) []recordDTO {
	out := make([]recordDTO, 0, len(list))
	for _, r := range list {
		out = append(out, recordOf(hw, r))
	}
	return out
}

type reportRowDTO struct {
	Class    classDTO           `json:"class"`
	Student  studentDTO         `json:"student"`
	Homework *export.Assignment `json:"homework,omitempty"`
	Score    *float64           `json:"score"`
	Max      float64            `json:"max"`
	Complete bool               `json:"complete"`
	Virtual  bool               `json:"virtual"`
}

// sheetDTO is one worksheet: the raw rows for statistics and the laid-out
// cells written to files. Custom marks a layout other than the standard columns.
type sheetDTO struct {
	Name       string         `json:"name"`
	RosterOnly bool           `json:"rosterOnly"`
	Custom     bool           `json:"custom"`
	Columns    []string       `json:"columns"`
	Cells      [][]any        `json:"cells"`
	Rows       []reportRowDTO `json:"rows"`
	CSV        []byte         `json:"csv,omitempty"`
}

// reportDTO mirrors the first sheet at the top level for older clients.
type reportDTO struct {
	RosterOnly bool           `json:"rosterOnly"`
	Rows       []reportRowDTO `json:"rows"`
	Sheets     []sheetDTO     `json:"sheets"`
}

func reportOf(book export.Workbook) reportDTO {
	out := reportDTO{Rows: []reportRowDTO{}, Sheets: make([]sheetDTO, 0, len(book))}
	for i, r := range book {
		table := r.Table()
		sheet := sheetDTO{Name: r.Name, RosterOnly: r.RosterOnly, Custom: r.Custom(), Columns: make([]string, len(table[0])),
			Cells: table[1:], Rows: make([]reportRowDTO, 0, len(r.Rows))}
		for j, label := range table[0] {
			sheet.Columns[j] = fmt.Sprint(label)
		}
		for _, row := range r.Rows {
			sheet.Rows = append(sheet.Rows, reportRowDTO{classOf(row.Class), studentOf(row.Student), row.Homework, row.Score, row.Max, row.Complete, row.Virtual})
		}
		if i == 0 {
			out.RosterOnly, out.Rows = sheet.RosterOnly, sheet.Rows
		}
		out.Sheets = append(out.Sheets, sheet)
	}
	return out
}

type savedExportDTO struct {
	ID   int64       `json:"id"`
	Name string      `json:"name"`
	Plan export.Plan `json:"plan"`
}
