package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

func TestEditCourseOfferingRetainsRosterAndGrades(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	draft := roster.Summary{CourseNumber: "MSBD5017", Term: roster.Fall, Year: 2027, Name: "Algebra"}
	offering, err := db.NewCourseClass(ctx, draft)
	if err != nil || offering.ID == 0 || offering.Size != 0 {
		t.Fatalf("create empty class %+v, %v", offering, err)
	}
	if _, err := db.NewCourseClass(ctx, draft); !errors.Is(err, errDuplicateClassOffering) {
		t.Fatalf("expected a duplicate-class error, got %v", err)
	}
	student := grader.Student{ID: "0007", Name: "Ada Chan"}
	withRoster, err := db.ImportClassRoster(ctx, offering.ID, []grader.Student{student})
	if err != nil || withRoster.ID != offering.ID || withRoster.Size != 1 {
		t.Fatalf("import roster %+v, %v", withRoster, err)
	}
	hw := grader.Homework{
		ID: "hw2", Title: "HW2", TotalPoints: 10, Questions: []grader.Question{{Title: "Q", TotalPoints: 10}},
	}
	hw, err = db.HomeworkForClass(ctx, hw, offering.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.PrepareBatch(ctx, Batch{Homework: hw, ClassID: offering.ID,
		Submissions: []grader.Submission{{Student: student}}, Matches: map[string]int{student.ID: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Save(ctx, hw, student, grader.Result{Grades: []grader.Grade{{Index: 0, Score: 8, Feedback: "Recorded"}}}); err != nil {
		t.Fatal(err)
	}
	revised := roster.Summary{ID: offering.ID, CourseNumber: "MSBD5018", Term: roster.Summer, Year: 2028, Name: "Applied algebra"}
	edited, err := db.UpdateCourseClass(ctx, revised)
	if err != nil || edited.ID != offering.ID || edited.Size != 1 || edited.CourseNumber != revised.CourseNumber ||
		edited.Term != revised.Term || edited.Year != revised.Year || edited.Name != revised.Name {
		t.Fatalf("edit class %+v, %v", edited, err)
	}
	saved, err := db.ClassHomeworks(ctx, offering.ID)
	if err != nil || len(saved) != 1 || saved[0].GradebookID() != hw.GradebookID() || saved[0].CourseNumber != edited.CourseNumber ||
		saved[0].Term != string(edited.Term) || saved[0].Year != edited.Year {
		t.Fatalf("homework ownership %+v, %v", saved, err)
	}
	book, err := db.Gradebook(ctx, hw.GradebookID())
	if err != nil || len(book.Class.Members) != 1 || book.Class.Matches[student.ID] != 0 || len(book.Records) != 1 ||
		len(book.Records[0].Grades) != 1 || book.Records[0].Grades[0].Score != 8 {
		t.Fatalf("grading or roster data changed: %+v, %v", book, err)
	}
	recreated, err := db.CreateCourseClass(ctx, draft, []grader.Student{student})
	if err != nil || recreated.ID == offering.ID {
		t.Fatalf("old offering key was not reusable: %+v, %v", recreated, err)
	}
	revised.ID = recreated.ID
	if _, err := db.UpdateCourseClass(ctx, revised); !errors.Is(err, errDuplicateClassOffering) {
		t.Fatalf("editing to a conflicting class returned %v", err)
	}
	classes, err := db.Classes(ctx)
	if err != nil || len(classes) != 2 {
		t.Fatalf("duplicate create or edit leaked a class: %+v, %v", classes, err)
	}
}

func TestSetOfferingMetadataOnLegacyClass(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	student := grader.Student{ID: "0012", Name: "Lee"}
	legacy, err := db.CreateClass(ctx, "Algebra", []grader.Student{student})
	if err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "quiz", Title: "Quiz", TotalPoints: 5, Questions: []grader.Question{{Title: "Q", TotalPoints: 5}}}
	if err := db.PrepareBatch(ctx, Batch{Homework: hw, ClassID: legacy.ID,
		Submissions: []grader.Submission{{Student: student}}, Matches: map[string]int{student.ID: 0}}); err != nil {
		t.Fatal(err)
	}
	legacy.CourseNumber, legacy.Term, legacy.Year = "MSBD5017", roster.Winter, 2027
	actual, err := db.UpdateCourseClass(ctx, legacy)
	if err != nil || actual != legacy {
		t.Fatalf("set offering metadata %+v, %v", actual, err)
	}
	homework, err := db.ClassHomeworks(ctx, legacy.ID)
	if err != nil || len(homework) != 1 || homework[0].GradebookID() != hw.ID || homework[0].CourseNumber != legacy.CourseNumber {
		t.Fatalf("legacy links changed: %+v, %v", homework, err)
	}
}
