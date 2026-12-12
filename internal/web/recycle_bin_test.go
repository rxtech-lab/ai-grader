package web

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestRecycleBinLifecycle(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	student := grader.Student{ID: "0042", Name: "Ada"}
	class, err := db.NewCourseClass(ctx, roster.Summary{Name: "Methods", CourseNumber: "CS101", Term: roster.Fall, Year: 2026}, student)
	if err != nil || class.ID != 1 {
		t.Fatalf("create class: %+v, %v", class, err)
	}
	hw, err := db.HomeworkForClass(ctx, grader.Homework{ID: "quiz", Title: "Quiz", TotalPoints: 5,
		Questions: []grader.Question{{Title: "Explain", TotalPoints: 5}}}, class.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.PrepareBatch(ctx, storage.Batch{Homework: hw, ClassID: class.ID,
		Submissions: []grader.Submission{{Student: student}}, Matches: map[string]int{student.ID: 0}}); err != nil {
		t.Fatal(err)
	}
	deduction := 1.0
	mark := grader.PDFAnnotation{File: "submission.pdf", Page: 1, Note: "Explain this step", Deducted: &deduction}
	if err := db.Save(ctx, hw, student, grader.Result{Grades: []grader.Grade{{Score: 4, Annotations: grader.PDFAnnotations{mark}}}}); err != nil {
		t.Fatal(err)
	}

	app := New(ctx, Options{DB: db, Workspace: t.TempDir(), Provider: &fakeProvider{}})
	defer app.Close()
	handler := app.Handler()
	call := func(method, path, token string, body, out any, want int) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(data))
		req.Header.Set("X-Grader-Delete-Token", token)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: status %d, want %d, %s", method, path, res.Code, want, res.Body)
		}
		if out != nil {
			if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	begin := func(path string) string {
		t.Helper()
		var challenge map[string]string
		call("POST", "/api/recycle-bin/confirm-delete", "", map[string]string{"path": path}, &challenge, 200)
		return challenge["confirmation"]
	}
	bin := func() []storage.RecycledItem {
		t.Helper()
		var items []storage.RecycledItem
		call("GET", "/api/recycle-bin", "", nil, &items, 200)
		return items
	}
	restore := func(kind, id string, want int) {
		t.Helper()
		call("POST", "/api/recycle-bin/restore", "", map[string]string{"kind": kind, "id": id}, nil, want)
	}
	base := "/api/classes/1/homeworks/quiz"
	const classPath = "/api/classes/1"
	const studentDelete = "/api/students/0042/delete"
	call("DELETE", classPath, "", nil, nil, 428)
	hwToken := begin(base)
	call("DELETE", classPath, hwToken, nil, nil, 428)
	call("GET", base, "", nil, nil, 200)

	markPath := base + "/annotation"
	markDelete := map[string]any{"index": 0, "position": 0, "studentId": student.ID, "expected": mark, "adjustScore": true}
	call("POST", markPath, "", markDelete, nil, 428)
	call("POST", markPath, begin(markPath), markDelete, nil, 200)
	items := bin()
	if len(items) != 1 || items[0].Kind != "annotation" || items[0].Name != mark.Note {
		t.Fatalf("unexpected recycled annotation: %+v", items)
	}
	readGrade := func() grader.Grade {
		t.Helper()
		records, err := db.Records(ctx, hw.GradebookID())
		if err != nil || len(records) != 1 || len(records[0].Grades) != 1 {
			t.Fatalf("read grade: %+v, %v", records, err)
		}
		return records[0].Grades[0]
	}
	if g := readGrade(); g.Score != 5 || len(g.Annotations) != 0 {
		t.Fatalf("delete should hide the mark and return its deduction: %+v", g)
	}
	restore("annotation", items[0].ID, 200)
	if g := readGrade(); g.Score != 5 || len(g.Annotations) != 1 || g.Annotations[0].Note != mark.Note {
		t.Fatalf("restore should recover the mark and preserve the edited score: %+v", g)
	}

	// Removing a submission must not remove its owner from the directory or class.
	submissionDelete := base + "/submissions/0042/delete"
	request := map[string]int{"homeworkGeneration": 0}
	call("POST", submissionDelete, "", request, nil, 428)
	call("POST", submissionDelete, begin(submissionDelete), map[string]int{"homeworkGeneration": 99}, nil, 409)
	call("POST", submissionDelete, begin(submissionDelete), request, nil, 200)
	var after struct {
		Rows    []row
		Records []json.RawMessage
	}
	call("GET", base, "", nil, &after, 200)
	if len(after.Rows) != 0 || len(after.Records) != 0 {
		t.Fatalf("removed submission reappeared in the homework: %+v", after)
	}
	for _, path := range []string{"/api/students", classPath + "/students"} {
		var visible []json.RawMessage
		call("GET", path, "", nil, &visible, 200)
		if len(visible) != 1 {
			t.Fatalf("missing student through %s: %s", path, visible)
		}
	}
	items = bin()
	if len(items) != 1 || items[0].Kind != "submission" || items[0].Name != student.Name {
		t.Fatalf("unexpected recycled submission: %+v", items)
	}
	restore("submission", items[0].ID, 200)
	if g := readGrade(); g.Score != 5 || len(g.Annotations) != 1 {
		t.Fatalf("submission restore lost grade data: %+v", g)
	}

	enrollment := classPath + "/students/0042/delete"
	call("POST", enrollment, "", student, nil, 428)
	call("POST", enrollment, begin(studentDelete), student, nil, 428)
	call("POST", enrollment, begin(enrollment), map[string]string{"name": "Old Name"}, nil, 400)
	call("POST", enrollment, begin(enrollment), student, nil, 200)
	call("GET", base, "", nil, &after, 200)
	if len(after.Rows) != 0 || len(after.Records) != 0 {
		t.Fatalf("removed enrollment visible: %+v", after)
	}
	items = bin()
	if len(items) != 1 || items[0].Kind != "enrollment" || items[0].Name != student.Name {
		t.Fatalf("recycled enrollment: %+v", items)
	}
	restore("enrollment", items[0].ID, 200)
	if g := readGrade(); g.Score != 5 || len(g.Annotations) != 1 {
		t.Fatalf("restoring enrollment lost grade data: %+v", g)
	}

	call("POST", studentDelete, begin(studentDelete), map[string]int{"classes": 1, "grades": 1}, nil, 200)
	for _, path := range []string{"/api/students", classPath + "/students", "/api/students/0042/history"} {
		var visible []json.RawMessage
		call("GET", path, "", nil, &visible, 200)
		if len(visible) != 0 {
			t.Fatalf("deleted student still visible through %s: %s", path, visible)
		}
	}
	restore("student", student.ID, 200)
	if g := readGrade(); g.Score != 5 || len(g.Annotations) != 1 {
		t.Fatalf("student restore lost grade data: %+v", g)
	}

	call("DELETE", base, hwToken, nil, nil, 200)
	call("DELETE", base, hwToken, nil, nil, 428)
	call("DELETE", classPath, begin(classPath), nil, nil, 200)
	call("GET", base, "", nil, nil, 404)
	restore("homework", hw.GradebookID(), 400)
	restore("class", "1", 200)
	call("GET", base, "", nil, nil, 404)
	restore("homework", hw.GradebookID(), 200)
	if g := readGrade(); g.Score != 5 || len(g.Annotations) != 1 {
		t.Fatalf("homework restore lost grade data: %+v", g)
	}
	if items := bin(); len(items) != 0 {
		t.Fatalf("restored items still in bin: %+v", items)
	}
}
