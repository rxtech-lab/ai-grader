package storage

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/vault"
)

func TestResumeRegradeAndLegacyRecords(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "grades.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	data, err := os.ReadFile(filepath.Join("testdata", "legacy.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, string(data)); err != nil {
		t.Fatal(err)
	}
	// These rows represent the old app, including a completed zero and a
	// placeholder with no grading timestamp.
	_, err = legacy.ExecContext(ctx, `
INSERT INTO homeworks(id,title,description,total_points,spec) VALUES('hw','HW','',100,'{"id":"hw","title":"HW","description":"","totalPoints":100,"questions":[{"title":"A","description":"","totalPoints":3},{"title":"B","description":"","totalPoints":7}]}');
INSERT INTO students(student_id,name) VALUES('007','Sam');
INSERT INTO questions(id,homework_id,"index",title,possible_score) VALUES(11,'hw',0,'A',3),(12,'hw',1,'B',7);
INSERT INTO graded_questions(student_id,question_id,score,feedback,graded_at) VALUES('007',11,0,'Attempted',12),('007',12,0,'',NULL);
INSERT INTO contracts(graded_question_id,address,abi) SELECT id,'fixture-contract','[]' FROM graded_questions WHERE question_id=11;
INSERT INTO homework_feedback(homework_id,student_id,feedback) VALUES('hw','007','Legacy overall');
INSERT INTO usage(homework_id,student_id,model,input_tokens,total_cost_usd) VALUES('hw','007','legacy',23,0.42);`)
	if err != nil {
		t.Fatal(err)
	}
	if err = legacy.Close(); err != nil {
		t.Fatal(err)
	}
	p := vault.Profile{Kind: "sqlite", Location: path}
	before, err := Probe(ctx, p)
	if err != nil || before.Kind != "recognized" || before.Version != 0 || before.Grades != 1 || before.Students != 1 || before.Homeworks != 1 {
		t.Fatalf("legacy probe %+v, %v", before, err)
	}
	store, versions, err := Activate(ctx, p, false)
	if err != nil || len(versions) != currentVersion {
		t.Fatalf("legacy activation %v, %v", versions, err)
	}
	defer store.Close()
	var contracts int
	if err = store.db.QueryRowContext(ctx, "SELECT count(*) FROM contracts WHERE address='fixture-contract' AND abi='[]'").Scan(&contracts); err != nil || contracts != 1 {
		t.Fatal("legacy contract", contracts, err)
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
	if all[0].Complete || len(all[0].Grades) != 1 || all[0].Grades[0].Feedback != "Attempted" || all[0].Grades[0].Score != 0 ||
		all[0].Feedback != "Legacy overall" || !all[0].HasUsage || all[0].Usage.TotalCostUSD != 0.42 || all[1].HasUsage {
		t.Fatalf("legacy data %v", all)
	}
	result := grader.Result{Grades: []grader.Grade{{Index: 0, Score: 0, Feedback: "Attempted"}, {Index: 1, Score: 6, Feedback: "Good"}}, Feedback: "Overall",
		Usage: grader.Usage{Model: "codex", InputTokens: 20, OutputTokens: 10, CacheReadTokens: 5}}
	result.Grades[0].Annotations = grader.PDFAnnotations{{File: "answer.pdf", Page: 2}}
	paths := []string{"original/answer.pdf", "original/code.txt"}
	if err := store.Save(ctx, hw, stu, result, paths...); err != nil {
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
	if a := all[0].Grades[0].Annotations; len(a) != 1 || a[0] != result.Grades[0].Annotations[0] {
		t.Fatalf("lost PDF citation in migrated gradebook: %+v", a)
	}
	note := grader.PDFAnnotation{File: "answer.pdf", Page: 3, Note: "Show your reasoning here."}
	if err := store.UpdateAnnotations(ctx, hw.ID, stu.ID, 0, grader.PDFAnnotations{note}); err != nil {
		t.Fatal(err)
	}
	studentRows, err := store.StudentRecords(ctx, hw.ID, stu.ID)
	if err != nil || len(studentRows[0].Grades[0].Annotations) != 1 || studentRows[0].Grades[0].Annotations[0] != note {
		t.Fatalf("manual annotation not saved: %+v, %v", studentRows, err)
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
	if err := store.Save(ctx, hw, stu, result, "replacement.pdf"); err == nil {
		t.Fatal("expected failed save")
	}
	all, err = store.Records(ctx, "hw")
	if err != nil || !reflect.DeepEqual(all[0].SubmissionPaths, paths) || all[0].Grades[1].Score != 7 || all[0].Feedback != "Overall" {
		t.Fatalf("partial write %v %v", all, err)
	}
	class, err := store.CreateClass(ctx, "Class A", []grader.Student{{ID: "007", Name: "Sam Lee"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.LinkClass(ctx, hw.ID, class.ID, map[string]int{"007": 0}); err != nil {
		t.Fatal(err)
	}
	book, err := store.Gradebook(ctx, hw.ID)
	if err != nil || book.Records[0].Student.Name != "Sam Lee" || book.Records[0].Grades[1].Score != 7 || book.Records[0].Feedback != "Overall" || book.Class.Matches["007"] != 0 {
		t.Fatalf("legacy roster association: %+v, %v", book, err)
	}
}

func TestFailedBatchPreservesRubricRosterAndGrades(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	hw := grader.Homework{ID: "quiz", Title: "Quiz", Questions: []grader.Question{{Title: "Q", TotalPoints: 1}}}
	member := grader.Student{ID: "001", Name: "Lee"}
	class, err := s.CreateClass(ctx, "West", []grader.Student{member})
	if err != nil {
		t.Fatal(err)
	}
	batch := Batch{Homework: hw, ClassID: class.ID, Submissions: []grader.Submission{{Student: member}}, Matches: map[string]int{"001": 0}}
	if err := s.PrepareBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateScore(ctx, hw.ID, "001", 0, 1); err != nil {
		t.Fatal(err)
	}
	revised := hw
	revised.Title = "Edited"
	if err := s.UpdateHomework(ctx, hw, revised); err != nil {
		t.Fatal(err)
	}
	batch.UseSavedSpec = true
	if err := s.PrepareBatch(ctx, batch); err == nil {
		t.Fatal("stale gradebook selection overwrote the edited rubric")
	}
	batch.Homework = revised
	batch.Submissions = []grader.Submission{{Student: grader.Student{ID: "002", Name: "Same login"}}}
	batch.Matches = map[string]int{"002": 0}
	if err := s.PrepareBatch(ctx, batch); err == nil {
		t.Fatal("two submissions claimed the same class member")
	}
	book, err := s.Gradebook(ctx, hw.ID)
	if err != nil || len(book.Records) != 1 || book.Records[0].Grades[0].Score != 1 || book.Class.ID != class.ID || len(book.Class.Matches) != 1 {
		t.Fatalf("partial batch persisted: %+v, %v", book, err)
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
	if err != nil || len(records) != 1 || len(records[0].Grades) != 1 || !reflect.DeepEqual(records[0].Grades[0], g) {
		t.Fatalf("grade changed %v, %v", records, err)
	}
}

func TestReplaceHomeworkResetsOnlyChangedGrades(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	student := grader.Student{ID: "1", Name: "Sam"}
	hw := grader.Homework{ID: "quiz", Title: "Quiz", TotalPoints: 3, Questions: []grader.Question{
		{Title: "A", TotalPoints: 1},
		{Title: "B", TotalPoints: 1, Questions: []grader.Question{{Title: "Part 1", TotalPoints: 1, Answer: "Old key"}}},
		{Title: "C", TotalPoints: 1},
	}}
	if err := s.Prepare(ctx, hw, []grader.Submission{{Student: student}}); err != nil {
		t.Fatal(err)
	}
	result := grader.Result{Grades: []grader.Grade{
		{Index: 0, Score: 0, Feedback: "Old answer", Annotations: grader.PDFAnnotations{{File: "answer.pdf", Page: 1}}},
		{Index: 1, Score: 1, Feedback: "Keep this mark"},
		{Index: 2, Score: 1, Feedback: "Removed question"},
	}, Feedback: "Overall feedback", Usage: grader.Usage{Model: "test", InputTokens: 8}}
	if err := s.Save(ctx, hw, student, result); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO contracts(graded_question_id,address,abi) SELECT id,'address','[]' FROM graded_questions`); err != nil {
		t.Fatal(err)
	}
	invalid := hw
	invalid.Questions = nil
	if err := s.ReplaceHomework(ctx, hw, invalid); err == nil {
		t.Fatal("replaced a homework with an invalid rubric")
	}
	records, err := s.Records(ctx, hw.ID)
	if err != nil || len(records) != 1 || !records[0].Complete || len(records[0].Grades) != 3 || records[0].Feedback != result.Feedback {
		t.Fatalf("invalid replacement changed grades: %+v, %v", records, err)
	}

	corrected := hw
	corrected.Questions = append([]grader.Question(nil), hw.Questions...)
	corrected.Questions[0].Answer = "First answer"
	corrected.Questions[1].Questions = []grader.Question{{Title: "Part 1", TotalPoints: 1, Answer: "Corrected key"}}
	if err := s.UpdateHomework(ctx, hw, corrected); err != nil {
		t.Fatalf("answer key edit could not be saved in place: %v", err)
	}
	updated, err := s.Homeworks(ctx)
	if err != nil || len(updated) != 1 || !reflect.DeepEqual(updated[0].Questions, corrected.Questions) {
		t.Fatalf("corrected answer keys were not saved: %+v, %v", updated, err)
	}
	after, err := s.Records(ctx, hw.ID)
	if err != nil || !reflect.DeepEqual(records, after) {
		t.Fatalf("answer key edits changed grading data: %+v, %v", after, err)
	}
	hw = corrected

	revised := hw
	revised.Questions = []grader.Question{{Title: "A", Description: "New answer", TotalPoints: 1}, hw.Questions[1]}
	if err := s.ReplaceHomework(ctx, hw, revised); err != nil {
		t.Fatal(err)
	}
	records, err = s.Records(ctx, hw.ID)
	if err != nil || len(records) != 1 || records[0].Complete || records[0].Feedback != "" ||
		!records[0].HasUsage || records[0].Usage != result.Usage || !reflect.DeepEqual(records[0].Grades, result.Grades[1:2]) {
		t.Fatalf("replacement reset the wrong record data: %+v, %v", records, err)
	}
	var contractIndex int
	if err := s.db.QueryRow(`SELECT q."index" FROM contracts c JOIN graded_questions g ON g.id=c.graded_question_id
		JOIN questions q ON q.id=g.question_id WHERE (SELECT count(*) FROM contracts)=1`).Scan(&contractIndex); err != nil || contractIndex != 1 {
		t.Fatalf("unexpected retained contracts at question index %d: %v", contractIndex, err)
	}
	if err := s.ReplaceHomework(ctx, hw, revised); err == nil {
		t.Fatal("accepted a stale replacement")
	}
	if err := s.UpdateScoreForHomework(ctx, hw, student.ID, 1, 0); err == nil {
		t.Fatal("accepted a score edit from an older rubric")
	}
	if err := s.UpdateAnnotationsForHomework(ctx, hw, student.ID, 1, nil); err == nil {
		t.Fatal("accepted an annotation edit from an older rubric")
	}
	if err := s.SaveQuestionGrade(ctx, revised, student, grader.Grade{Index: 0, Score: 1}); err != nil {
		t.Fatalf("changed question is unavailable for regrading: %v", err)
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
	if _, err := s.db.Exec(`UPDATE graded_questions SET score=2, feedback='partial', graded_at=NULL,
		pdf_annotation='{"file":"answers.pdf","page":2,"note":"Missing units."}'`); err != nil {
		t.Fatal(err)
	}
	r, err := s.Records(ctx, hw.ID)
	if err != nil || len(r) != 1 || len(r[0].Grades) != 1 || r[0].Grades[0].Score != 2 || r[0].Complete {
		t.Fatalf("unexpected partial score %v %v", r, err)
	}
	marks := r[0].Grades[0].Annotations
	if len(marks) != 1 || marks[0].Page != 2 || marks[0].Note != "Missing units." || marks[0].Bounds != nil {
		t.Fatalf("legacy page comment changed: %+v", marks)
	}
}

func TestSaveQuestionGradeKeepsLiveProgress(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	hw := grader.Homework{ID: "live", Title: "HW", TotalPoints: 10, Questions: []grader.Question{{Title: "A", TotalPoints: 4}, {Title: "B", TotalPoints: 6}}}
	student := grader.Student{ID: "1", Name: "D"}
	if err := s.CreateHomework(ctx, hw, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(ctx, hw, []grader.Submission{{Student: student}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveQuestionGrade(ctx, hw, student, grader.Grade{Index: 1, Score: 7}); err == nil {
		t.Fatal("accepted a score above the question maximum")
	}
	if err := s.SaveQuestionGrade(ctx, hw, student, grader.Grade{Index: 1, Score: 5, Feedback: "Mostly right"}); err != nil {
		t.Fatal(err)
	}
	r, err := s.Records(ctx, hw.ID)
	if err != nil || len(r) != 1 || r[0].Complete || len(r[0].Grades) != 1 || !reflect.DeepEqual(r[0].Grades[0], grader.Grade{Index: 1, Score: 5, Feedback: "Mostly right"}) {
		t.Fatalf("partial record %+v %v", r, err)
	}
	if err := s.SaveQuestionGrade(ctx, hw, student, grader.Grade{Index: 0, Score: 0, Feedback: "Missing"}); err != nil {
		t.Fatal(err)
	}
	if r, err = s.Records(ctx, hw.ID); err != nil || !r[0].Complete {
		t.Fatalf("all questions recorded but not complete %+v %v", r, err)
	}
}
