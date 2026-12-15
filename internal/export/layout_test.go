package export

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/xuri/excelize/v2"
)

func layoutFixture() (Catalog, []Row) {
	class := roster.Summary{ID: 1, Name: "Data", CourseNumber: "MSBD5016", Term: roster.Fall, Year: 2027}
	hw1 := Assignment{ID: "g1", RubricID: "hw1", Title: "HW1", Max: 10}
	hw2 := Assignment{ID: "g2", RubricID: "hw2", Title: "HW2", Max: 20}
	ada := grader.Student{ID: "01", Name: "Ada"}
	bo := grader.Student{ID: "02", Name: "Bo"}
	score := func(v float64) *float64 { return &v }
	rows := []Row{
		{Class: class, Student: ada, Homework: &hw1, Score: score(8), Max: 10, Complete: true},
		{Class: class, Student: bo, Homework: &hw1, Score: score(10), Max: 10, Complete: true},
		{Class: class, Student: ada, Homework: &hw2, Score: score(20), Max: 20, Complete: true},
		{Class: class, Student: bo, Homework: &hw2, Max: 20},
	}
	return Catalog{{Class: class, Homeworks: []Assignment{hw1, hw2}}}, rows
}

func TestStudentRowsPivotHomework(t *testing.T) {
	_, rows := layoutFixture()
	report := Report{Rows: rows, Layout: Layout{Rows: RowsStudents, Sort: []SortKey{{Field: "percent", Desc: true}}}}
	got := report.Table()
	want := [][]any{
		{"Class Number", "Student ID", "Student Name", "Email", "HW1", "HW2", "Total Score", "Total Possible", "Total Percent"},
		{"MSBD5016", "01", "Ada", "", 8.0, 20.0, 28.0, 30.0, 93.33},
		{"MSBD5016", "02", "Bo", "", 10.0, "", 10.0, 30.0, 33.33},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestCustomColumnsSortAndLimit(t *testing.T) {
	_, rows := layoutFixture()
	report := Report{Rows: rows, Layout: Layout{
		Columns: []Column{{Field: "name", Label: "Who"}, {Field: "homework"}, {Field: "percent"}},
		Sort:    []SortKey{{Field: "score", Desc: true}}, Limit: 3,
	}}
	report.Arrange()
	got := report.Table()
	want := [][]any{{"Who", "Homework", "Percent"}, {"Ada", "HW2", 100.0}, {"Bo", "HW1", 100.0}, {"Ada", "HW1", 80.0}}
	if !reflect.DeepEqual(got, want) || len(report.Rows) != 3 {
		t.Fatalf("got %v", got)
	}
}

func TestPlanValidatesLayoutPerSheet(t *testing.T) {
	catalog, _ := layoutFixture()
	sheet := func(layout Layout) Sheet { return Sheet{ClassIDs: []int64{1}, Layout: layout} }
	for _, tc := range []struct {
		name string
		plan Plan
		err  string
	}{
		{"students columns", Plan{Sheet: sheet(Layout{Rows: RowsStudents, Columns: []Column{{Field: "name"}, {Field: "score:g2"}, {Field: "total"}}})}, ""},
		{"extra sheet", Plan{Sheet: sheet(Layout{}), Sheets: []Sheet{{Name: "Roster", ClassIDs: []int64{1}, RosterOnly: true}}}, ""},
		{"unknown grouping", Plan{Sheet: sheet(Layout{Rows: "weeks"})}, "row grouping"},
		{"entry field in students", Plan{Sheet: sheet(Layout{Rows: RowsStudents, Columns: []Column{{Field: "homework"}}})}, "students rows"},
		{"unknown homework", Plan{Sheet: sheet(Layout{Rows: RowsStudents, Columns: []Column{{Field: "score:g9"}}})}, "outside the sheet"},
		{"roster score", Plan{Sheet: Sheet{ClassIDs: []int64{1}, RosterOnly: true, Layout: Layout{Columns: []Column{{Field: "score"}}}}}, "grade export"},
		{"bad extra sheet", Plan{Sheet: sheet(Layout{}), Sheets: []Sheet{{Name: "Empty"}}}, `sheet "Empty"`},
		{"expansion sort", Plan{Sheet: sheet(Layout{Rows: RowsStudents, Sort: []SortKey{{Field: "scores"}}})}, "sort"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.plan.Validate(catalog)
			if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
				t.Fatalf("err = %v, want %q", err, tc.err)
			}
		})
	}
}

func TestWorkbookWritesEverySheet(t *testing.T) {
	_, rows := layoutFixture()
	book := Workbook{
		{Name: "Grades", Rows: rows},
		{Name: "Summary", Rows: rows, Layout: Layout{Rows: RowsStudents}},
	}
	var file bytes.Buffer
	if err := StreamReport(&file, "xlsx", book); err != nil {
		t.Fatal(err)
	}
	w, err := excelize.OpenReader(&file)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if got := w.GetSheetList(); !reflect.DeepEqual(got, []string{"Grades", "Summary"}) {
		t.Fatalf("sheets %v", got)
	}
	summary, err := w.GetRows("Summary")
	if err != nil || len(summary) != 3 || summary[0][4] != "HW1" {
		t.Fatalf("%v %v", summary, err)
	}
	if err := StreamReport(&bytes.Buffer{}, "csv", book); err == nil {
		t.Fatal("CSV accepted two sheets")
	}
}

func TestSheetNamesAreValidAndDistinct(t *testing.T) {
	got := uniqueSheetNames([]string{"", "HW1: Part [A]", "hw1- part -a-", "", strings.Repeat("x", 40), strings.Repeat("x", 40)})
	want := []string{"Grades", "HW1- Part -A-", "hw1- part -a- (2)", "Sheet 4", strings.Repeat("x", 31), strings.Repeat("x", 27) + " (2)"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}
