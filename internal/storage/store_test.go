package storage

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
)

func TestResumeRegradeAndLegacyRecords(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "grades.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	for _, migration := range []string{"0000_oval_goblin_queen.sql", "0001_worthless_weapon_omega.sql"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "drizzle", migration))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := legacy.ExecContext(ctx, string(data)); err != nil {
			t.Fatal(err)
		}
	}
	store, err := Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	// These rows represent the old app, including a completed zero and a
	// placeholder with no grading timestamp.
	_, err = store.db.ExecContext(ctx, `
INSERT INTO homeworks(id,title,description,total_points,spec) VALUES('hw','HW','',100,'{"id":"hw","title":"HW","description":"","totalPoints":100,"questions":[{"title":"A","description":"","totalPoints":3},{"title":"B","description":"","totalPoints":7}]}');
INSERT INTO students(student_id,name) VALUES('007','Sam');
INSERT INTO questions(id,homework_id,"index",title,possible_score) VALUES(11,'hw',0,'A',3),(12,'hw',1,'B',7);
INSERT INTO graded_questions(student_id,question_id,score,feedback,graded_at) VALUES('007',11,0,'Attempted',12),('007',12,0,'',NULL);
INSERT INTO usage(homework_id,student_id,model,input_tokens,total_cost_usd) VALUES('hw','007','legacy',23,0.42);`)
	if err != nil {
		t.Fatal(err)
	}
	work, err := store.Homeworks(ctx)
	if err != nil || len(work) != 1 {
		t.Fatalf("homeworks %v, %v", work, err)
	}
	hw := work[0]
	stu := grader.Student{ID: "007", Name: "Sam"}
	subs := []grader.Submission{{Student: stu}, {Student: grader.Student{ID: "008", Name: "Zoe"}}}
	if err := store.Prepare(ctx, hw, subs); err != nil {
		t.Fatal(err)
	}
	all, err := store.Records(ctx, "hw")
	if err != nil || len(all) != 2 {
		t.Fatalf("records %v, %v", all, err)
	}
	if all[0].Complete || len(all[0].Grades) != 1 || all[0].Grades[0].Feedback != "Attempted" || !all[0].HasUsage || all[0].Usage.TotalCostUSD != 0.42 || all[1].HasUsage {
		t.Fatalf("legacy data %v", all)
	}
	result := grader.Result{Grades: []grader.Grade{{Index: 0, Score: 0, Feedback: "Attempted"}, {Index: 1, Score: 6, Feedback: "Good"}}, Feedback: "Overall",
		Usage: grader.Usage{Model: "codex", InputTokens: 20, OutputTokens: 10, CacheReadTokens: 5}}
	if err := store.Save(ctx, hw, stu, result); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateScore(ctx, "hw", "007", 1, 7); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateScore(ctx, "hw", "007", 0, 4); err == nil {
		t.Fatal("edited beyond rubric max")
	}
	if err := store.Prepare(ctx, hw, subs); err != nil {
		t.Fatal(err)
	}
	all, err = store.Records(ctx, "hw")
	if err != nil || len(all) != 2 {
		t.Fatalf("resume %v, %v", all, err)
	}
	if !all[0].Complete || all[0].Grades[1].Score != 7 || all[0].Grades[1].Feedback != "Good" || all[0].Feedback != "Overall" || all[0].Usage != result.Usage || all[1].Complete {
		t.Fatalf("resume %v", all)
	}
	stale := hw
	stale.Title = "Old title"
	if err := store.Save(ctx, stale, stu, result); err == nil {
		t.Fatal("accepted stale result")
	}
	// A failure late in Save should roll back all earlier grades and feedback.
	_, err = store.db.ExecContext(ctx, `CREATE TRIGGER fail_usage BEFORE UPDATE ON usage BEGIN SELECT RAISE(ABORT,'forced'); END`)
	if err != nil {
		t.Fatal(err)
	}
	result.Feedback = "replacement"
	if err := store.Save(ctx, hw, stu, result); err == nil {
		t.Fatal("expected failed save")
	}
	all, err = store.Records(ctx, "hw")
	if err != nil || all[0].Grades[1].Score != 7 || all[0].Feedback != "Overall" {
		t.Fatalf("partial write %v %v", all, err)
	}
}

func TestOpenMemory(t *testing.T) {
	store, err := Open(context.Background(), ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var enabled int
	if err := store.db.QueryRow("PRAGMA foreign_keys").Scan(&enabled); err != nil || enabled != 1 {
		t.Fatalf("foreign keys %d %v", enabled, err)
	}
}

func TestRevisedRubricPreservesGradedPositions(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	student := grader.Student{ID: "1", Name: "Sam"}
	batch := []grader.Submission{{Student: student}}
	hw := grader.Homework{ID: "one", Title: "Test", TotalPoints: 2, Questions: []grader.Question{{Title: "A", TotalPoints: 1}, {Title: "B", TotalPoints: 1}}}
	if err := s.Prepare(ctx, hw, batch); err != nil {
		t.Fatal(err)
	}
	g := grader.Grade{Index: 1, Score: 0}
	if err := s.UpdateScore(ctx, hw.ID, student.ID, g.Index, g.Score); err != nil {
		t.Fatal(err)
	}
	revised := hw
	revised.Questions = hw.Questions[:1]
	if err := s.Prepare(ctx, revised, batch); err == nil {
		t.Fatal("removed a completed zero grade")
	}
	revised.Questions = []grader.Question{hw.Questions[0], {Title: "Different", TotalPoints: 1}}
	if err := s.Prepare(ctx, revised, batch); err == nil {
		t.Fatal("reused graded position for new question")
	}
	revised.Questions = []grader.Question{{Title: "Updated", TotalPoints: 2}, hw.Questions[1], {Title: "Added", TotalPoints: 3}}
	if err := s.Prepare(ctx, revised, batch); err != nil {
		t.Fatal(err)
	}
	records, err := s.Records(ctx, hw.ID)
	if err != nil || len(records) != 1 || len(records[0].Grades) != 1 || records[0].Grades[0] != g {
		t.Fatalf("grade changed %v, %v", records, err)
	}
}

func TestCredentialsDoNotAppearInURLErrors(t *testing.T) {
	for _, path := range []string{"libsql://mal%formed.example?jwt=secret", "https://alice:secret@db.example", "https://db.example/?jwt=secret"} {
		_, err := Open(context.Background(), path, "secret")
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unexpected error %v", err)
		}
	}
}

func TestTursoErrorRedaction(t *testing.T) {
	// The HTTP driver can include a service's plain text response in its error.
	const token = "example-sensitive-token"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "reflected "+r.Header.Get("Authorization"), http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := Open(context.Background(), srv.URL, token)
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("failed to redact error %v", err)
	}
}

func TestLegacyPartialScoreIsVisibleButNotComplete(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	hw := grader.Homework{ID: "1", Title: "HW", Questions: []grader.Question{{Title: "Q", TotalPoints: 4}}}
	if err := s.Prepare(ctx, hw, []grader.Submission{{Student: grader.Student{ID: "1", Name: "D"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE graded_questions SET score=2, feedback='partial',graded_at=NULL"); err != nil {
		t.Fatal(err)
	}
	r, err := s.Records(ctx, hw.ID)
	if err != nil || len(r) != 1 || len(r[0].Grades) != 1 || r[0].Grades[0].Score != 2 || r[0].Complete {
		t.Fatalf("unexpected partial score %v %v", r, err)
	}
}
