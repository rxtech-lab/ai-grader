package storage

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
)

func TestLegacyHomeworkRenameAndSoftDelete(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile(filepath.Join("testdata", "legacy.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(string(schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO homeworks(id,title,description,total_points,spec) VALUES
		('quiz','Quiz','',5,'{"id":"quiz","title":"Quiz","description":"","totalPoints":5,"questions":[{"title":"Q","description":"","totalPoints":5}]}')`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	s, err := Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	list, err := s.Homeworks(ctx)
	if err != nil || len(list) != 1 || list[0].GradebookTitle() != "Quiz" {
		t.Fatalf("migrated homework %v, %v", list, err)
	}
	hw := list[0]
	student := grader.Student{ID: "01", Name: "Ada"}
	subs := []grader.Submission{{Student: student}}
	result := grader.Result{Grades: []grader.Grade{{Index: 0, Score: 4, Feedback: "Good"}}, Feedback: "Reviewed", Usage: grader.Usage{InputTokens: 12}}
	if err := s.Prepare(ctx, hw, subs); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, hw, student, result); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameHomework(ctx, hw, "  "); err == nil {
		t.Fatal("accepted an empty gradebook name")
	}
	if err := s.RenameHomework(ctx, hw, "  Fall quiz  "); err != nil {
		t.Fatal(err)
	}
	if err := s.SoftDeleteHomework(ctx, hw); err == nil {
		t.Fatal("accepted confirmation from before the rename")
	}
	if err := s.Prepare(ctx, hw, subs); err != nil {
		t.Fatal(err)
	}
	list, err = s.Homeworks(ctx)
	if err != nil || len(list) != 1 || list[0].GradebookTitle() != "Fall quiz" || list[0].Title != "Quiz" {
		t.Fatalf("reopened source reset gradebook name or changed rubric: %v, %v", list, err)
	}
	if err := s.SoftDeleteHomework(ctx, list[0]); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	list, err = s.Homeworks(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("deleted record is active: %v, %v", list, err)
	}
	if err := s.Prepare(ctx, hw, subs); err == nil {
		t.Fatal("file import reused a deleted record")
	}
	if err := s.Save(ctx, hw, student, result); err == nil {
		t.Fatal("in-flight grade updated a deleted record")
	}
	if err := s.UpdateScore(ctx, hw.ID, student.ID, 0, 0); err == nil {
		t.Fatal("score edit updated a deleted record")
	}
	var deleted bool
	var score float64
	var name, comment string
	var tokens int
	err = s.db.QueryRow(`SELECT h.is_deleted,h.display_title,g.score,f.feedback,u.input_tokens FROM homeworks h
		JOIN questions q ON q.homework_id=h.id JOIN graded_questions g ON g.question_id=q.id
		JOIN homework_feedback f ON f.homework_id=h.id AND f.student_id=g.student_id
		JOIN usage u ON u.homework_id=h.id AND u.student_id=g.student_id WHERE h.id=?`, hw.ID).Scan(&deleted, &name, &score, &comment, &tokens)
	if err != nil || !deleted || name != "Fall quiz" || score != 4 || comment != "Reviewed" || tokens != 12 {
		t.Fatalf("deleted=%t name=%q score=%g feedback=%q tokens=%d err=%v", deleted, name, score, comment, tokens, err)
	}
}
