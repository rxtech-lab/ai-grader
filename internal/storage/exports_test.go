package storage

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

func TestVirtualClassExportLeavesGradesUntouched(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "grades.db")
	db, err := Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ada := grader.Student{ID: "0042", Name: "Ada Chan", FirstName: "Ada", LastName: "Chan", Email: "ada@example.test"}
	blair := grader.Student{ID: "0043", Name: "Blair Liu", FirstName: "Blair", LastName: "Liu", Email: "blair@example.test"}
	fall, err := db.CreateCourseClass(ctx, roster.Summary{CourseNumber: "MSBD5016", Term: roster.Fall, Year: 2027}, []grader.Student{ada, blair})
	if err != nil {
		t.Fatal(err)
	}
	spring, err := db.CreateCourseClass(ctx, roster.Summary{CourseNumber: "MSBD5016", Term: roster.Spring, Year: 2027}, []grader.Student{ada})
	if err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "HW2", Title: "Homework 2", TotalPoints: 100, Questions: []grader.Question{{Title: "Q1", TotalPoints: 20}}}
	addGrade := func(classID int64, score float64) grader.Homework {
		t.Helper()
		assigned, err := db.HomeworkForClass(ctx, hw, classID)
		if err != nil {
			t.Fatalf("assign homework: %v", err)
		}
		if err := db.PrepareBatch(ctx, Batch{Homework: assigned, Submissions: []grader.Submission{{Student: ada}}, ClassID: classID}); err != nil {
			t.Fatalf("prepare batch: %v", err)
		}
		if err := db.Save(ctx, assigned, ada, grader.Result{Grades: []grader.Grade{{Index: 0, Score: score}}}); err != nil {
			t.Fatalf("save grade: %v", err)
		}
		return assigned
	}
	fallHW := addGrade(fall.ID, 12)
	springHW := addGrade(spring.ID, 0)
	plan := export.Plan{Sheet: export.Sheet{ClassIDs: []int64{fall.ID, spring.ID}, Normalize: []export.Normalization{{HomeworkID: fallHW.GradebookID(), Max: 10}}}}
	book, err := db.BuildExport(ctx, plan)
	if err != nil || len(book) != 1 || len(book[0].Rows) != 3 {
		t.Fatalf("reports: %+v, %v", book, err)
	}
	report := book[0]
	fallGrade, absent, springGrade := report.Rows[0], report.Rows[1], report.Rows[2]
	if fallGrade.Class.Term != roster.Fall || fallGrade.Student != ada || fallGrade.Score == nil || *fallGrade.Score != 6 || fallGrade.Max != 10 || !fallGrade.Virtual {
		t.Fatalf("incorrect normalized row: %+v", fallGrade)
	}
	if absent.Student != blair || absent.Score != nil || absent.Complete {
		t.Fatalf("incorrect ungraded row: %+v", absent)
	}
	if springGrade.Class.Term != roster.Spring || springGrade.Score == nil || *springGrade.Score != 0 || springGrade.Max != 100 || springGrade.Virtual || !springGrade.Complete {
		t.Fatalf("incorrect recorded zero row: %+v", springGrade)
	}
	for _, tc := range []struct {
		name    string
		filters []export.Condition
		any     bool
		want    int
	}{
		{"strict boundary", []export.Condition{{Field: "score", Op: "gt", Value: "6"}}, false, 0},
		{"ungraded is not zero", []export.Condition{{Field: "score", Op: "gte", Value: "0"}}, false, 2},
		{"combined", []export.Condition{{Field: "percent", Op: "gte", Value: "60"}, {Field: "name", Op: "contains", Value: "ADA"}}, false, 1},
		{"either", []export.Condition{{Field: "status", Op: "eq", Value: "ungraded"}, {Field: "score", Op: "gt", Value: "5"}}, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filtered := plan
			filtered.Filters = tc.filters
			filtered.MatchAny = tc.any
			result, err := db.BuildExport(ctx, filtered)
			if err != nil || len(result[0].Rows) != tc.want {
				t.Fatalf("rows=%v, err=%v", result, err)
			}
		})
	}
	saved, err := db.SaveExport(ctx, "Fall normalized", plan)
	if err != nil || saved.ID == 0 {
		t.Fatalf("save export: %+v, %v", saved, err)
	}
	if _, err := db.SaveExport(ctx, "fall normalized", plan); err == nil {
		t.Fatal("saving a duplicate name replaced an existing export")
	}
	reopened, err := Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	savedPlans, err := reopened.SavedExports(ctx)
	if err != nil || len(savedPlans) != 1 || !reflect.DeepEqual(savedPlans[0], saved) {
		t.Fatalf("reopen export: %+v, %v", savedPlans, err)
	}
	for _, pair := range []struct {
		hw    grader.Homework
		score float64
	}{{fallHW, 12}, {springHW, 0}} {
		records, err := reopened.Records(ctx, pair.hw.GradebookID())
		if err != nil || len(records) != 1 || len(records[0].Grades) != 1 || records[0].Grades[0].Score != pair.score {
			t.Fatalf("raw grade changed: %+v, %v", records, err)
		}
	}
	file := filepath.Join(dir, "export.csv")
	if err := export.WriteReport(file, book); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 4 || rows[1][4] != "0042" || rows[1][11] != "6" || rows[2][11] != "" || rows[3][11] != "0" {
		t.Fatalf("CSV: %q, %v", rows, err)
	}
	rosterBook, err := reopened.BuildExport(ctx, export.Plan{Sheet: export.Sheet{ClassIDs: []int64{fall.ID}, RosterOnly: true}})
	if err != nil {
		t.Fatal(err)
	}
	rosterReport := rosterBook[0]
	if err != nil || !rosterReport.RosterOnly || len(rosterReport.Rows) != 2 || rosterReport.Rows[0].Homework != nil || rosterReport.Rows[0].Student != ada {
		t.Fatalf("roster: %+v, %v", rosterReport, err)
	}
}
