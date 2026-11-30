package web

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestReviewUsesHomeworkAndGradedUploadPaths(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root := t.TempDir()
	student := grader.Student{Name: "Ada", ID: "001"}
	hw := grader.Homework{ID: "second", Title: "Homework 2", TotalPoints: 2, Questions: []grader.Question{{Title: "Answer", TotalPoints: 2}}}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"first", hw.ID} {
		rubric := hw
		rubric.ID = id
		raw, err := json.Marshal(rubric)
		if err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(root, id+".json"), string(raw))
		if err := os.Mkdir(filepath.Join(root, id), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "first", "Ada_LATE_001_old.txt"), "old")
	paths := []string{filepath.Join(root, hw.ID, "Ada_001_a.txt"), filepath.Join(root, hw.ID, "Ada_001_b.txt")}
	for _, path := range paths {
		write(path, "graded")
	}
	if err := db.Prepare(ctx, hw, []grader.Submission{{Student: student}}); err != nil {
		t.Fatal(err)
	}

	review := func(want []string) {
		t.Helper()
		app := New(ctx, Options{DB: db, Workspace: root})
		defer app.Close()
		app.prefs.SetSource(hw.GradebookID(), root, "")
		req := httptest.NewRequest("GET", "/", nil)
		req.SetPathValue("cid", "0")
		req.SetPathValue("hid", hw.ID)
		sess, err := app.session(req)
		if err != nil {
			t.Fatal(err)
		}
		if len(sess.rows) != 1 || sess.rows[0].Late || sess.source != filepath.Join(root, hw.ID) {
			t.Fatalf("source %q, rows %+v", sess.source, sess.rows)
		}
		var files []string
		for _, file := range sess.files.List() {
			if file.Submission == sess.rows[0].Submission {
				files = append(files, file.Name)
			}
		}
		if !slices.Equal(files, want) {
			t.Fatalf("files %v, want %v", files, want)
		}
	}
	names := []string{filepath.Base(paths[0]), filepath.Base(paths[1])}
	review(names) // Existing grades have no path metadata.
	if err := db.SaveQuestionGrade(ctx, hw, student, grader.Grade{Index: 0, Score: 1}, paths...); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(root, hw.ID, "Ada_001_later.txt"), "later")
	review(names) // A restart must not attach later uploads to the recorded grade.
}
