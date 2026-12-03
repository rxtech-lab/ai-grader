package export

import (
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

// Assignment identifies a gradebook assignment available for export.
type Assignment struct {
	ID       string  `json:"id"`
	RubricID string  `json:"rubricId"`
	Title    string  `json:"title"`
	Max      float64 `json:"max"`
}

// Offering groups a class with its exportable assignments.
type Offering struct {
	Class     roster.Summary `json:"class"`
	Homeworks []Assignment   `json:"homeworks"`
}

// Catalog supplies class and rubric metadata without identifying any student.
type Catalog []Offering

// Normalization specifies how to calculate a virtual score across assignments.
type Normalization struct {
	HomeworkID string  `json:"homeworkId"`
	Max        float64 `json:"max"`
}

// Plan is a reproducible export recipe. Empty HomeworkIDs selects every
// assignment in scope. IDs are supplied by Catalog and are stable per offering.
type Plan struct {
	ClassIDs    []int64         `json:"classIds"`
	RosterOnly  bool            `json:"rosterOnly"`
	HomeworkIDs []string        `json:"homeworkIds"`
	Normalize   []Normalization `json:"normalize"`
	Filters     []Condition     `json:"filters,omitempty"`
	MatchAny    bool            `json:"matchAny,omitempty"`
}

// Validate checks the plan against the classes and assignments in the catalog.
func (p Plan) Validate(catalog Catalog) error {
	if len(p.ClassIDs) == 0 {
		return errors.New("choose at least one class offering")
	}
	if p.RosterOnly && (len(p.HomeworkIDs) != 0 || len(p.Normalize) != 0) {
		return errors.New("a roster export cannot select or normalize homework")
	}
	classes := make(map[int64]Offering, len(catalog))
	for _, offering := range catalog {
		classes[offering.Class.ID] = offering
	}
	selected := make(map[string]Assignment)
	for _, id := range p.ClassIDs {
		offering, ok := classes[id]
		if !ok {
			return fmt.Errorf("class offering %d is unavailable or repeated", id)
		}
		delete(classes, id)
		for _, hw := range offering.Homeworks {
			selected[hw.ID] = hw
		}
	}
	if len(p.HomeworkIDs) > 0 {
		homeworks := make(map[string]Assignment, len(p.HomeworkIDs))
		for _, id := range p.HomeworkIDs {
			hw, ok := selected[id]
			if !ok {
				return fmt.Errorf("homework %q is unavailable, repeated, or outside the selected classes", id)
			}
			delete(selected, id)
			homeworks[id] = hw
		}
		selected = homeworks
	}
	for _, change := range p.Normalize {
		hw, ok := selected[change.HomeworkID]
		if !ok {
			return fmt.Errorf("homework %q is unavailable or repeated in normalization", change.HomeworkID)
		}
		delete(selected, change.HomeworkID)
		if hw.Max <= 0 {
			return fmt.Errorf("homework %q needs a positive original maximum to normalize it", hw.Title)
		}
		if change.Max <= 0 || math.IsInf(change.Max, 0) || math.IsNaN(change.Max) {
			return fmt.Errorf("enter a positive finite maximum for homework %q", hw.Title)
		}
	}
	return p.validateFilters()
}

// Saved is a named export plan stored in the gradebook.
type Saved struct {
	ID   int64
	Name string
	Plan Plan
}

// Row contains a student's roster information and any assignment score for export.
type Row struct {
	Class    roster.Summary
	Student  grader.Student
	Homework *Assignment
	Score    *float64
	Max      float64
	Complete bool
	Virtual  bool
}

// Report contains the rows and layout choice for a gradebook export.
type Report struct {
	RosterOnly bool
	Rows       []Row
}

// WriteReport writes the report to a path whose extension selects the output format.
func WriteReport(path string, report Report) error {
	return writeTable(path, report.Table())
}

// StreamReport writes a report in the same layout used for file exports.
func StreamReport(w io.Writer, format string, report Report) error {
	switch format {
	case "csv":
		return writeCSV(w, report.Table())
	case "xlsx":
		return writeWorkbook(w, report.Table())
	default:
		return fmt.Errorf("unknown report format %q", format)
	}
}

// Table returns the headers and cells shared by the preview and file writers.
func (report Report) Table() [][]any {
	header := []any{"Class Number", "Class Name", "Term", "Year", "Student ID", "First Name", "Last Name", "Student Name", "Email"}
	if !report.RosterOnly {
		header = append(header, "Homework ID", "Homework", "Score", "Max Score", "Status", "Score Type")
	}
	table := make([][]any, 0, len(report.Rows)+1)
	table = append(table, header)
	for _, row := range report.Rows {
		class, student := row.Class, row.Student
		var year any = ""
		if class.Year != 0 {
			year = class.Year
		}
		cells := []any{class.CourseNumber, class.Name, string(class.Term), year, student.DisplayID(), student.FirstName, student.LastName, student.Name, student.Email}
		if !report.RosterOnly && row.Homework != nil {
			var score any = ""
			status := row.status()
			if row.Score != nil {
				score = *row.Score
			}
			kind := "Recorded"
			if row.Virtual {
				kind = "Normalized"
			}
			cells = append(cells, row.Homework.RubricID, row.Homework.Title, score, row.Max, status, kind)
		}
		table = append(table, cells)
	}
	return table
}
