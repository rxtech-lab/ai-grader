package web

import (
	"net/http/httptest"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestClassStudentEdit(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	original := grader.Student{ID: "0007", Name: "Ada Chan", FirstName: "Ada", LastName: "Chan", Email: "a@example.test"}
	for _, term := range []roster.Term{roster.Fall, roster.Spring} {
		if _, err := db.NewCourseClass(ctx, roster.Summary{CourseNumber: "CS101", Term: term, Year: 2026}, original); err != nil {
			t.Fatal(err)
		}
	}
	hw, err := db.HomeworkForClass(ctx, grader.Homework{ID: "quiz", Title: "Quiz", TotalPoints: 5,
		Questions: []grader.Question{{Title: "Explain", TotalPoints: 5}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	raw := grader.Student{ID: "submission-7", Name: "Ada"}
	if err := db.PrepareBatch(ctx, storage.Batch{Homework: hw, ClassID: 1, Submissions: []grader.Submission{{Student: raw}}, Matches: map[string]int{raw.ID: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Save(ctx, hw, raw, grader.Result{Grades: []grader.Grade{{Score: 4}}}); err != nil {
		t.Fatal(err)
	}
	app := New(ctx, Options{DB: db, Workspace: t.TempDir(), Provider: &fakeProvider{}})
	defer app.Close()
	server := httptest.NewServer(app.Handler())
	defer server.Close()
	c := client{t, server.URL}
	checkSession := func(want grader.Student) {
		t.Helper()
		var snap struct{ Rows []row }
		if c.do("GET", "/api/classes/1/homeworks/quiz", nil, &snap) != 200 || len(snap.Rows) != 1 {
			t.Fatalf("unexpected snapshot %+v", snap)
		}
		r := snap.Rows[0]
		if r.ID != raw.ID || r.Name != want.Name || r.RosterStudent == nil || r.RosterStudent.Student != want {
			t.Fatalf("lost match %+v", r)
		}
	}
	checkSession(original)
	revised := original
	revised.Name, revised.Email = "Ada C.", ""
	const path = "/api/classes/1/students/0007"
	put := func(route string, student grader.Student) int {
		return c.do("PUT", route, map[string]any{"original": studentOf(original), "student": student}, nil)
	}
	invalid := revised
	invalid.ID = "7"
	if put(path, invalid) == 200 || put("/api/classes/3/students/0007", revised) == 200 || put("/api/classes/1/students/7", revised) == 200 {
		t.Fatal("accepted mismatched student or class")
	}
	invalid = revised
	invalid.Email = "bad"
	if put(path, invalid) == 200 || put(path, revised) != 200 || put(path, original) == 200 {
		t.Fatal("invalid email, valid edit or stale draft handled incorrectly")
	}
	checkSession(revised)
	for route, want := range map[string]grader.Student{"/api/classes/1/students": revised, "/api/classes/2/students": original, "/api/students": original} {
		var students []grader.Student
		if c.do("GET", route, nil, &students) != 200 || len(students) != 1 || students[0] != want {
			t.Fatalf("%s returned %+v", route, students)
		}
	}
	var report reportDTO
	if c.do("GET", "/api/classes/1/report", nil, &report) != 200 || len(report.Rows) != 1 || report.Rows[0].Student.Student != revised || report.Rows[0].Score == nil || *report.Rows[0].Score != 4 {
		t.Fatalf("report lost class profile or score: %+v", report)
	}
	records, err := db.StudentRecords(ctx, hw.GradebookID(), original.ID)
	if err != nil || len(records) != 1 || records[0].Student.ID != raw.ID || records[0].Student.Name != revised.Name || records[0].Student.Email != "" {
		t.Fatalf("history lost raw key or class details: %+v, %v", records, err)
	}

	if err := db.RemoveClassStudent(ctx, 1, original.ID, revised.Name); err != nil {
		t.Fatal(err)
	}
	book, err := db.Gradebook(ctx, hw.GradebookID())
	if err != nil || len(book.Records) != 0 || len(book.Class.Members) != 0 || !book.HiddenStudents[raw.ID] {
		t.Fatalf("enrollment removal did not hide the matched submission: %+v %v", book, err)
	}
	if _, err := db.UpdateClassStudent(ctx, 1, revised, original); err == nil {
		t.Fatal("edited a removed enrollment")
	}
	for _, route := range []string{"/api/classes/2/students", "/api/students"} {
		var students []grader.Student
		if c.do("GET", route, nil, &students) != 200 || len(students) != 1 || students[0] != original {
			t.Fatalf("class removal changed %s: %+v", route, students)
		}
	}
	items, err := db.RecycleBin(ctx)
	if err != nil || len(items) != 1 || items[0].Name != revised.Name {
		t.Fatalf("missing enrollment: %+v %v", items, err)
	}
	if err := db.Restore(ctx, "enrollment", items[0].ID); err != nil {
		t.Fatal(err)
	}
	checkSession(revised)
}
