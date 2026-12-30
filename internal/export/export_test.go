package export

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/xuri/excelize/v2"
)

func TestCSVKeepsStudentTextLiteral(t *testing.T) {
	var data bytes.Buffer
	if err := writeCSV(&data, [][]any{{"\t=1+2", "Sam", 4}}); err != nil {
		t.Fatal(err)
	}
	row, err := csv.NewReader(&data).Read()
	if err != nil || !reflect.DeepEqual(row, []string{"'\t=1+2", "Sam", "4"}) {
		t.Fatalf("%v, %v", row, err)
	}
}

func TestExportScopeAndScores(t *testing.T) {
	hw := grader.Homework{TotalPoints: 100, Questions: []grader.Question{{TotalPoints: 10}, {TotalPoints: 5}}}
	records := []grader.Record{
		{Student: grader.Student{ID: "012", Name: "Sam, Lee"}, Complete: true, Grades: []grader.Grade{{Index: 1, Score: 5}, {Index: 0, Score: 9}}},
		{Student: grader.Student{ID: "019", Name: "Tina"}},
	}
	path := filepath.Join(t.TempDir(), "report.csv")
	if err := Write(path, hw, records, true); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	want := []string{"012", "Sam, Lee", "9", "10", "5", "5", "14", "15", "93.33"}
	if err != nil || len(rows) != 2 || !reflect.DeepEqual(rows[1], want) {
		t.Fatalf("%v, %v", rows, err)
	}
	path = filepath.Join(t.TempDir(), "report.xlsx")
	if err := Write(path, hw, records, false); err != nil {
		t.Fatal(err)
	}
	w, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	rows, err = w.GetRows("Grades")
	if err != nil || len(rows) != 3 || !reflect.DeepEqual(rows[1], want) || rows[2][8] != "0" {
		t.Fatalf("%v, %v", rows, err)
	}
}

func TestAdjustedHomeworkColumns(t *testing.T) {
	hw := grader.Homework{TotalPoints: 100, Questions: []grader.Question{{TotalPoints: 10}}}
	records := []grader.Record{{Student: grader.Student{ID: "001", Name: "Ada"}, Grades: []grader.Grade{{Score: 8}}, Complete: true, Adjustment: -1.5, AdjustmentReason: "Late"}}
	table := makeTable(hw, records, true)
	if !reflect.DeepEqual(table[1], []any{"001", "Ada", 8.0, 10.0, -1.5, "Late", 8.0, 10.0, 78.5}) {
		t.Fatalf("adjustment or raw score lost: %+v", table)
	}
}
