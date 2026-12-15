package export

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// Row groupings for a worksheet.
const (
	RowsEntries  = "entries"
	RowsStudents = "students"
)

// Layout chooses the rows, columns and order of a worksheet. The zero value
// is the standard layout: one row per student per homework with every column.
type Layout struct {
	Rows    string    `json:"rows,omitempty" jsonschema:"entries (default): one row per student per homework. students: one row per student, with a column per homework, totals and an overall percent."`
	Columns []Column  `json:"columns,omitempty" jsonschema:"Columns in display order. Empty uses the standard columns for the row grouping."`
	Sort    []SortKey `json:"sort,omitempty" jsonschema:"Row order, by the first key and then the next. Empty keeps class and roster order. Blank values sort last."`
	Limit   int       `json:"limit,omitempty" jsonschema:"Keep only the first N rows after sorting, such as the top 10. 0 keeps every row."`
}

// Column is one worksheet column.
type Column struct {
	Field string `json:"field" jsonschema:"Any row grouping: classNumber, className, class, term, year, studentId, firstName, lastName, name, email. entries rows also: homeworkId, homework, score, max, percent, status, scoreType. students rows also: scores (one column per homework), percents (one percent column per homework), score:<homeworkId>, percent:<homeworkId>, total, max, percent, graded."`
	Label string `json:"label,omitempty" jsonschema:"Header text. Defaults to a standard name for the field."`
}

// SortKey orders rows by one field.
type SortKey struct {
	Field string `json:"field" jsonschema:"A column field, except the scores and percents expansions"`
	Desc  bool   `json:"desc,omitempty" jsonschema:"Sort from highest to lowest or Z to A"`
}

const maxColumns = 200

var fieldLabels = map[string]string{
	"classNumber": "Class Number", "className": "Class Name", "class": "Class", "term": "Term", "year": "Year",
	"studentId": "Student ID", "firstName": "First Name", "lastName": "Last Name", "name": "Student Name", "email": "Email",
	"homeworkId": "Homework ID", "homework": "Homework", "score": "Score", "max": "Max Score", "percent": "Percent",
	"status": "Status", "scoreType": "Score Type", "total": "Total Score", "graded": "Graded Homework",
}

var (
	rosterFields  = []string{"classNumber", "className", "class", "term", "year", "studentId", "firstName", "lastName", "name", "email"}
	entryFields   = []string{"homeworkId", "homework", "score", "max", "percent", "status", "scoreType"}
	studentFields = []string{"total", "max", "percent", "graded"}
)

func (l Layout) students() bool { return l.Rows == RowsStudents }

// columns returns the columns to write, expanding the defaults.
func (p Sheet) columns() []Column {
	if len(p.Columns) > 0 {
		return p.Columns
	}
	fields := []string{"classNumber", "className", "term", "year", "studentId", "firstName", "lastName", "name", "email"}
	switch {
	case p.RosterOnly:
	case p.students():
		fields = []string{"classNumber", "studentId", "name", "email", "scores", "total", "max", "percent"}
	default:
		fields = append(fields, "homeworkId", "homework", "score", "max", "status", "scoreType")
	}
	columns := make([]Column, len(fields))
	for i, field := range fields {
		columns[i] = Column{Field: field}
	}
	return columns
}

// validField reports whether a field fits the sheet. Homework-specific fields
// must name an assignment selected by the sheet.
func (p Sheet) validField(field string, homeworks map[string]Assignment, expand bool) error {
	if slices.Contains(rosterFields, field) {
		return nil
	}
	if p.RosterOnly {
		return fmt.Errorf("column %q requires a grade export", field)
	}
	if !p.students() {
		if slices.Contains(entryFields, field) {
			return nil
		}
		return fmt.Errorf("column %q is unavailable for entries rows", field)
	}
	if slices.Contains(studentFields, field) || expand && (field == "scores" || field == "percents") {
		return nil
	}
	for _, prefix := range []string{"score:", "percent:"} {
		if id, ok := strings.CutPrefix(field, prefix); ok {
			if _, ok := homeworks[id]; !ok {
				return fmt.Errorf("homework %q in column %q is outside the sheet", id, field)
			}
			return nil
		}
	}
	return fmt.Errorf("column %q is unavailable for students rows", field)
}

func (p Sheet) validateLayout(homeworks map[string]Assignment) error {
	if p.Rows != "" && p.Rows != RowsEntries && p.Rows != RowsStudents {
		return fmt.Errorf("unknown row grouping %q; use entries or students", p.Rows)
	}
	if len(p.Columns) > maxColumns {
		return fmt.Errorf("a sheet can have at most %d columns", maxColumns)
	}
	for _, column := range p.Columns {
		if err := p.validField(column.Field, homeworks, true); err != nil {
			return err
		}
		if utf8.RuneCountInString(column.Label) > 255 {
			return errors.New("column labels can have at most 255 characters")
		}
	}
	for _, key := range p.Sort {
		if err := p.validField(key.Field, homeworks, false); err != nil {
			return fmt.Errorf("sort: %w", err)
		}
	}
	if p.Limit < 0 {
		return errors.New("the row limit cannot be negative")
	}
	return nil
}

// SheetNames returns valid, distinct Excel worksheet names for the sheets.
func SheetNames(sheets []Sheet) []string {
	names := make([]string, len(sheets))
	for i, sheet := range sheets {
		names[i] = sheet.Name
	}
	return uniqueSheetNames(names)
}

// uniqueSheetNames removes characters Excel forbids, limits names to 31
// characters, and numbers repeats. Blank names become Grades or Sheet N.
func uniqueSheetNames(names []string) []string {
	out := make([]string, len(names))
	seen := make(map[string]bool, len(names))
	for i, name := range names {
		name = strings.Map(func(r rune) rune {
			if strings.ContainsRune(`:\/?*[]`, r) || r < ' ' {
				return '-'
			}
			return r
		}, name)
		name = strings.Trim(strings.TrimSpace(name), "'")
		if name == "" || strings.EqualFold(name, "History") {
			name = "Grades"
			if i > 0 {
				name = fmt.Sprintf("Sheet %d", i+1)
			}
		}
		base := truncate(name, 31)
		name = base
		for n := 2; seen[strings.ToLower(name)]; n++ {
			suffix := fmt.Sprintf(" (%d)", n)
			name = truncate(base, 31-len(suffix)) + suffix
		}
		seen[strings.ToLower(name)] = true
		out[i] = name
	}
	return out
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n]))
}

// line is one worksheet row: a homework entry, or a student's entries combined.
type line struct {
	row     Row
	entries []Row
}

func (l line) entry(id string) *Row {
	for i := range l.entries {
		if l.entries[i].Homework != nil && l.entries[i].Homework.ID == id {
			return &l.entries[i]
		}
	}
	return nil
}

func percent(score *float64, max float64) any {
	if score == nil || max <= 0 {
		return nil
	}
	return math.Round(*score*10000/max) / 100
}

// value returns a cell: a string, a float64, or nil for a blank.
func (l line) value(field string, students bool) any {
	row := l.row
	switch field {
	case "classNumber":
		return row.Class.CourseNumber
	case "className":
		return row.Class.Name
	case "class":
		return row.Class.Label()
	case "term":
		return string(row.Class.Term)
	case "year":
		if row.Class.Year == 0 {
			return nil
		}
		return float64(row.Class.Year)
	case "studentId":
		return row.Student.DisplayID()
	case "firstName":
		return row.Student.FirstName
	case "lastName":
		return row.Student.LastName
	case "name":
		return row.Student.Name
	case "email":
		return row.Student.Email
	}
	if !students {
		if row.Homework == nil {
			return nil
		}
		switch field {
		case "homeworkId":
			return row.Homework.RubricID
		case "homework":
			return row.Homework.Title
		case "score":
			if row.Score == nil {
				return nil
			}
			return *row.Score
		case "max":
			return row.Max
		case "percent":
			return percent(row.Score, row.Max)
		case "status":
			return row.status()
		case "scoreType":
			if row.Virtual {
				return "Normalized"
			}
			return "Recorded"
		}
		return nil
	}
	if id, ok := strings.CutPrefix(field, "score:"); ok {
		if e := l.entry(id); e != nil && e.Score != nil {
			return *e.Score
		}
		return nil
	}
	if id, ok := strings.CutPrefix(field, "percent:"); ok {
		if e := l.entry(id); e != nil {
			return percent(e.Score, e.Max)
		}
		return nil
	}
	var total, max float64
	var graded int
	for _, e := range l.entries {
		max += e.Max
		if e.Score != nil {
			total += *e.Score
			graded++
		}
	}
	switch field {
	case "total":
		if graded == 0 {
			return nil
		}
		return total
	case "max":
		return max
	case "percent":
		if graded == 0 {
			return nil
		}
		return percent(&total, max)
	case "graded":
		return float64(graded)
	}
	return nil
}

// lines groups, sorts and limits the rows for the worksheet.
func (report Report) lines() []line {
	var lines []line
	if report.Layout.students() && !report.RosterOnly {
		index := make(map[string]int)
		for _, row := range report.Rows {
			key := fmt.Sprintf("%d\x00%s\x00%s", row.Class.ID, row.Student.ID, row.Student.Name)
			i, ok := index[key]
			if !ok {
				i = len(lines)
				index[key] = i
				lines = append(lines, line{row: row})
			}
			lines[i].entries = append(lines[i].entries, row)
		}
	} else {
		lines = make([]line, len(report.Rows))
		for i, row := range report.Rows {
			lines[i] = line{row: row, entries: []Row{row}}
		}
	}
	students := report.Layout.students() && !report.RosterOnly
	if len(report.Layout.Sort) > 0 {
		slices.SortStableFunc(lines, func(a, b line) int {
			for _, key := range report.Layout.Sort {
				if c := compareCells(a.value(key.Field, students), b.value(key.Field, students), key.Desc); c != 0 {
					return c
				}
			}
			return 0
		})
	}
	if limit := report.Layout.Limit; limit > 0 && limit < len(lines) {
		lines = lines[:limit]
	}
	return lines
}

// compareCells orders numbers numerically and text case-insensitively, with blanks last.
func compareCells(a, b any, desc bool) int {
	blank := func(v any) bool { return v == nil || v == "" }
	switch {
	case blank(a) && blank(b):
		return 0
	case blank(a):
		return 1
	case blank(b):
		return -1
	}
	var c int
	x, xNum := a.(float64)
	y, yNum := b.(float64)
	switch {
	case xNum && yNum:
		c = cmp.Compare(x, y)
	case xNum:
		c = -1
	case yNum:
		c = 1
	default:
		c = cmp.Compare(strings.ToLower(fmt.Sprint(a)), strings.ToLower(fmt.Sprint(b)))
	}
	if desc {
		return -c
	}
	return c
}

// Arrange applies the sheet's sort and limit to entry rows so that Rows
// matches the written table. Rows grouped by student are arranged when written.
func (report *Report) Arrange() {
	if report.Layout.students() && !report.RosterOnly {
		return
	}
	lines := report.lines()
	rows := make([]Row, len(lines))
	for i, l := range lines {
		rows[i] = l.row
	}
	report.Rows = rows
	report.Layout.Sort, report.Layout.Limit = nil, 0
}

// Custom reports whether the sheet differs from the standard columns and rows.
func (report Report) Custom() bool {
	return len(report.Layout.Columns) > 0 || report.Layout.students() && !report.RosterOnly
}

// Table returns the headers and cells shared by the preview and file writers.
// Cells keep numeric types for spreadsheet sorting and calculations.
func (report Report) Table() [][]any {
	sheet := Sheet{RosterOnly: report.RosterOnly, Layout: report.Layout}
	students := report.Layout.students() && !report.RosterOnly
	// Expand per-homework columns in the order homework first appears.
	var homeworks []Assignment
	seen := make(map[string]bool)
	titles := make(map[string]int)
	classOf := make(map[string]string)
	for _, row := range report.Rows {
		if row.Homework != nil && !seen[row.Homework.ID] {
			seen[row.Homework.ID] = true
			homeworks = append(homeworks, *row.Homework)
			titles[row.Homework.Title]++
			classOf[row.Homework.ID] = row.Class.Label()
		}
	}
	title := func(id string) string {
		for _, hw := range homeworks {
			if hw.ID == id {
				if titles[hw.Title] > 1 {
					return fmt.Sprintf("%s (%s)", hw.Title, classOf[id])
				}
				return hw.Title
			}
		}
		return id
	}
	var fields, header []any
	for _, column := range sheet.columns() {
		if students && (column.Field == "scores" || column.Field == "percents") {
			for _, hw := range homeworks {
				if column.Field == "scores" {
					fields, header = append(fields, "score:"+hw.ID), append(header, title(hw.ID))
				} else {
					fields, header = append(fields, "percent:"+hw.ID), append(header, title(hw.ID)+" %")
				}
			}
			continue
		}
		label := column.Label
		if label == "" {
			label = fieldLabels[column.Field]
			if id, ok := strings.CutPrefix(column.Field, "score:"); ok {
				label = title(id)
			} else if id, ok := strings.CutPrefix(column.Field, "percent:"); ok {
				label = title(id) + " %"
			} else if students && column.Field == "percent" {
				label = "Total Percent"
			} else if students && column.Field == "max" {
				label = "Total Possible"
			}
		}
		fields, header = append(fields, column.Field), append(header, label)
	}
	lines := report.lines()
	table := make([][]any, 0, len(lines)+1)
	table = append(table, header)
	for _, l := range lines {
		cells := make([]any, len(fields))
		for i, field := range fields {
			value := l.value(field.(string), students)
			if value == nil {
				value = ""
			}
			if f, ok := value.(float64); ok && field == "year" {
				value = int(f)
			}
			cells[i] = value
		}
		table = append(table, cells)
	}
	return table
}
