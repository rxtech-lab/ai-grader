package storage

import (
	"context"
	"slices"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
)

func TestReopenCanvasBatchArchivesOnlyTheLegacyAssessment(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ada := grader.Student{ID: "0007", Name: "Ada"}
	blair := grader.Student{ID: "0042", Name: "Blair"}
	chen := grader.Student{ID: "0088", Name: "Chen"}
	legacy := grader.Student{ID: "LATE", Name: "Raw name from another homework"}
	class, err := db.CreateClass(ctx, "Class", []grader.Student{ada, blair, chen})
	if err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "hw2", Title: "HW2", TotalPoints: 10, Questions: []grader.Question{{Title: "Q1", TotalPoints: 10}}}
	old := Batch{Homework: hw, ClassID: class.ID, Submissions: []grader.Submission{{Student: legacy}, {Student: chen}},
		Matches: map[string]int{legacy.ID: 0, chen.ID: 2}}
	if err := db.PrepareBatch(ctx, old); err != nil {
		t.Fatal(err)
	}
	original := grader.Result{Grades: []grader.Grade{{Index: 0, Score: 6, Feedback: "old mark"}}, Feedback: "old assessment", Usage: grader.Usage{InputTokens: 91}}
	if err := db.Save(ctx, hw, legacy, original); err != nil {
		t.Fatal(err)
	}
	if err := db.Save(ctx, hw, chen, grader.Result{Grades: []grader.Grade{{Index: 0, Score: 0}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`INSERT INTO contracts(graded_question_id,address,abi) SELECT id,'0x01','[]' FROM graded_questions WHERE student_id='LATE'`); err != nil {
		t.Fatal(err)
	}
	batch := Batch{Homework: hw, ClassID: class.ID, Submissions: []grader.Submission{
		{Student: ada, CanvasLate: true}, {Student: blair, CanvasLate: true}, {Student: chen},
	}}
	previous, err := db.BatchSubmissionStudents(ctx, batch)
	if err != nil || !slices.Equal(previous, []grader.Student{chen}) {
		t.Fatalf("previous students for matching: %+v, %v", previous, err)
	}
	batch.Matches = map[string]int{ada.ID: 0, blair.ID: 1, chen.ID: 0} // Conflicts with Chen's existing match.
	if err := db.PrepareBatch(ctx, batch); err == nil {
		t.Fatal("expected the stale roster match to roll back preparation")
	}
	batch.Matches[chen.ID] = 2
	for range 2 {
		if err := db.PrepareBatch(ctx, batch); err != nil {
			t.Fatal(err)
		}
		book, err := db.Gradebook(ctx, hw.ID)
		if err != nil || len(book.Records) != 3 || len(book.Class.Matches) != 3 {
			t.Fatalf("reopened gradebook: %+v, %v", book, err)
		}
		for _, record := range book.Records {
			switch record.Student.ID {
			case ada.ID, blair.ID:
				if record.Complete || len(record.Grades) != 0 || record.HasUsage || record.Feedback != "" {
					t.Fatalf("legacy marks assigned to %s", record.Student.ID)
				}
			case chen.ID:
				if !record.Complete || len(record.Grades) != 1 || record.Grades[0].Score != 0 {
					t.Fatal("lost a completed zero grade")
				}
			default:
				t.Fatalf("unexpected active record %+v", record)
			}
		}
	}
	var archives, intact int
	if err := db.db.QueryRow(`SELECT count(*) FROM homeworks WHERE is_deleted=1`).Scan(&archives); err != nil {
		t.Fatal(err)
	}
	err = db.db.QueryRow(`SELECT count(*) FROM homeworks h JOIN questions q ON q.homework_id=h.id
		JOIN graded_questions g ON g.question_id=q.id JOIN contracts c ON c.graded_question_id=g.id
		JOIN homework_feedback f ON f.homework_id=h.id AND f.student_id=g.student_id
		JOIN usage u ON u.homework_id=h.id AND u.student_id=g.student_id
		JOIN homework_roster_matches m ON m.homework_id=h.id AND m.student_id=g.student_id
		WHERE h.is_deleted=1 AND g.student_id='LATE' AND g.score=6 AND g.feedback='old mark' AND g.graded_at IS NOT NULL
		AND f.feedback='old assessment' AND u.input_tokens=91 AND m.position=0`).Scan(&intact)
	if err != nil || archives != 1 || intact != 1 {
		t.Fatalf("archives=%d, intact assessments=%d, error=%v", archives, intact, err)
	}
	if err := db.Save(ctx, hw, legacy, original); err == nil {
		t.Fatal("an in-flight turn rewrote the archived assessment")
	}
}

func TestCanvasRecoveryRequiresACorroboratedUpload(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hw := grader.Homework{ID: "hw", Title: "Homework", Questions: []grader.Question{{Title: "Q"}}}
	legacy := grader.Submission{Student: grader.Student{ID: "LATE", Name: "Ada"}}
	ada := grader.Submission{Student: grader.Student{ID: "0007", Name: "Ada"}, CanvasLate: true}
	other := grader.Submission{Student: grader.Student{ID: "0008", Name: "Other"}, CanvasLate: true}
	if err := db.Prepare(ctx, hw, []grader.Submission{legacy}); err != nil {
		t.Fatal(err)
	}
	class, err := db.CreateClass(ctx, "Literal ID", []grader.Student{legacy.Student})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		subs    []grader.Submission
		classID int64
		want    bool
	}{
		{"raw name corroborates a classless record", []grader.Submission{ada}, 0, true},
		{"different owner", []grader.Submission{other}, 0, false},
		{"ordinary upload", []grader.Submission{{Student: ada.Student}}, 0, false},
		{"literal ID in batch", []grader.Submission{ada, legacy}, 0, false},
		{"literal ID on roster", []grader.Submission{ada}, class.ID, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := hasLegacyCanvasLate(ctx, db.queries(), hw, tc.classID, tc.subs)
			if err != nil || got != tc.want {
				t.Fatalf("archive=%t, error=%v", got, err)
			}
		})
	}
}
