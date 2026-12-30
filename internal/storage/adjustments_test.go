package storage

import (
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
)

func TestAdjustmentsAtomicAndIndependentOfRegrading(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hw := grader.Homework{ID: "quiz", Title: "Quiz", TotalPoints: 50, Questions: []grader.Question{{Title: "Answer", TotalPoints: 10}}}
	student := grader.Student{ID: "001", Name: "Ada"}
	if err = db.Prepare(ctx, hw, []grader.Submission{{Student: student}}); err != nil {
		t.Fatal(err)
	}
	set := func(points float64, ids ...string) error { return db.SetAdjustments(ctx, hw, ids, points, " Bonus ") }
	read := func() grader.Record {
		rows, err := db.Records(ctx, hw.ID)
		if err != nil || len(rows) != 1 {
			t.Fatalf("%+v %v", rows, err)
		}
		return rows[0]
	}
	if err = set(2, "001"); err != nil {
		t.Fatal(err)
	}
	if rec := read(); rec.Complete || len(rec.Grades) != 0 {
		t.Fatalf("adjustment counted as a grade: %+v", rec)
	}
	for _, ids := range [][]string{{"001", "unknown"}, {"001", "001"}, nil} {
		if err = set(-5, ids...); err == nil {
			t.Fatalf("accepted %v", ids)
		}
	}
	if err = db.SaveQuestionGrade(ctx, hw, student, grader.Grade{Score: 10}); err != nil {
		t.Fatal(err)
	}
	rec := read()
	if rec.Adjustment != 2 || rec.AdjustmentReason != "Bonus" || *reportScore(rec, 10, 50, 100) != 104 {
		t.Fatalf("normalized bonus: %+v", rec)
	}
	if err = set(-60, "001"); err != nil || *reportScore(read(), 10, 50, 50) != 0 {
		t.Fatalf("floor: %v", err)
	}
	if err = set(0, "001"); err != nil {
		t.Fatal(err)
	}
	if rec = read(); rec.Adjustment != 0 || rec.AdjustmentReason != "" || *reportScore(rec, 10, 50, 50) != 50 {
		t.Fatalf("clear: %+v", rec)
	}
}
