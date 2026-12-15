package export

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"path/filepath"
	"strings"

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

// Sheet selects the rows of one worksheet and how they are laid out. Empty
// HomeworkIDs selects every assignment in scope. IDs are supplied by Catalog
// and are stable per offering.
type Sheet struct {
	Name        string          `json:"name,omitempty" jsonschema:"Worksheet name, at most 31 characters. Defaults to Grades for the first sheet."`
	ClassIDs    []int64         `json:"classIds"`
	RosterOnly  bool            `json:"rosterOnly"`
	HomeworkIDs []string        `json:"homeworkIds"`
	Normalize   []Normalization `json:"normalize"`
	Filters     []Condition     `json:"filters,omitempty"`
	MatchAny    bool            `json:"matchAny,omitempty"`
	Layout
}

// Plan is a reproducible export recipe. It describes the first worksheet and
// any additional worksheets of an Excel workbook.
type Plan struct {
	Sheet
	Sheets []Sheet `json:"sheets,omitempty" jsonschema:"Additional worksheets in the same Excel file, each with its own selection and layout. Leave empty for one sheet."`
}

// maxSheets keeps a workbook within what a person can review.
const maxSheets = 30

// All returns every worksheet in workbook order.
func (p Plan) All() []Sheet {
	return append([]Sheet{p.Sheet}, p.Sheets...)
}

// ClassScope returns every class offering any worksheet selects.
func (p Plan) ClassScope() []int64 {
	var ids []int64
	seen := make(map[int64]bool)
	for _, sheet := range p.All() {
		for _, id := range sheet.ClassIDs {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// Validate checks every worksheet against the classes and assignments in the catalog.
func (p Plan) Validate(catalog Catalog) error {
	if len(p.Sheets)+1 > maxSheets {
		return fmt.Errorf("an export can have at most %d sheets", maxSheets)
	}
	sheets := p.All()
	names := SheetNames(sheets)
	for i, sheet := range sheets {
		if err := sheet.Validate(catalog); err != nil {
			if len(sheets) > 1 {
				return fmt.Errorf("sheet %q: %w", names[i], err)
			}
			return err
		}
	}
	return nil
}

// Validate checks one worksheet against the classes and assignments in the catalog.
func (p Sheet) Validate(catalog Catalog) error {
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
	inScope := maps.Clone(selected)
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
	if err := p.validateFilters(); err != nil {
		return err
	}
	return p.validateLayout(inScope)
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

// Report contains the rows and layout of one worksheet.
type Report struct {
	Name       string
	RosterOnly bool
	Rows       []Row
	Layout     Layout
}

// Workbook holds one report per worksheet, in plan order.
type Workbook []Report

// WriteReport writes the workbook to a path whose extension selects the output format.
func WriteReport(path string, book Workbook) error {
	sheets, err := book.tables(strings.ToLower(filepath.Ext(path)) == ".csv")
	if err != nil {
		return err
	}
	return writeTables(path, sheets)
}

// StreamReport writes a workbook in the same layout used for file exports.
// CSV holds a single worksheet.
func StreamReport(w io.Writer, format string, book Workbook) error {
	switch format {
	case "csv":
		sheets, err := book.tables(true)
		if err != nil {
			return err
		}
		return writeCSV(w, sheets[0].cells)
	case "xlsx":
		sheets, _ := book.tables(false)
		return writeWorkbook(w, sheets)
	default:
		return fmt.Errorf("unknown report format %q", format)
	}
}

// StreamCSV writes one worksheet as CSV.
func StreamCSV(w io.Writer, report Report) error {
	return writeCSV(w, report.Table())
}

func (book Workbook) tables(single bool) ([]namedTable, error) {
	if len(book) == 0 {
		return nil, errors.New("the export has no sheets")
	}
	if single && len(book) > 1 {
		return nil, errors.New("CSV holds one sheet; export this workbook as Excel or choose a single sheet")
	}
	sheets := make([]namedTable, len(book))
	for i, report := range book {
		sheets[i] = namedTable{report.Name, report.Table()}
	}
	return sheets, nil
}
