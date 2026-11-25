package storage

import (
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

func TestHomeworkOfferingScopesMarksAndStudentHistory(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	student := grader.Student{ID: "0042", Name: "Ada Example", FirstName: "Ada", LastName: "Example", Email: "ada@example.test"}
	rosterMembers := []grader.Student{student}
	first, err := s.CreateCourseClass(ctx, roster.Summary{CourseNumber: "MSBD5017", Year: 2027, Term: roster.Fall}, rosterMembers)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateCourseClass(ctx, roster.Summary{CourseNumber: "MSBD5017", Year: 2028, Term: roster.Spring}, rosterMembers)
	if err != nil {
		t.Fatal(err)
	}
	template := grader.Homework{ID: "HW2", Title: "HW2", TotalPoints: 20, Questions: []grader.Question{{Title: "Proof", TotalPoints: 20}}}
	portable := template
	portable.CourseNumber, portable.Term, portable.Year = "msbd 5017", "fall", 2027
	fhw, err := s.ResolveHomeworkClass(ctx, portable)
	if err != nil || fhw.ClassID != first.ID || fhw.CourseNumber != first.CourseNumber || fhw.ID != template.ID {
		t.Fatalf("resolve portable homework: %+v, %v", fhw, err)
	}
	shw, err := s.HomeworkForClass(ctx, template, second.ID)
	if err != nil || shw.GradebookID() == fhw.GradebookID() || shw.ID != template.ID {
		t.Fatalf("scope second homework: %+v, %v", shw, err)
	}
	if err := s.CreateHomework(ctx, fhw, "/workspace"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateHomework(ctx, shw, "/workspace"); err != nil {
		t.Fatal(err)
	}
	alias := grader.Student{ID: "different-lms-login", Name: "Ada"}
	for _, test := range []struct {
		homework  grader.Homework
		submitter grader.Student
		score     float64
	}{{fhw, alias, 8}, {shw, student, 18}} {
		b := Batch{Homework: test.homework, UseSavedSpec: true, ClassID: test.homework.ClassID,
			Submissions: []grader.Submission{{Student: test.submitter}}, Matches: map[string]int{test.submitter.ID: 0}}
		if err := s.PrepareBatch(ctx, b); err != nil {
			t.Fatal(err)
		}
		if err := s.Save(ctx, test.homework, test.submitter, grader.Result{Grades: []grader.Grade{{Index: 0, Score: test.score}}}); err != nil {
			t.Fatal(err)
		}
		records, err := s.StudentRecords(ctx, test.homework.GradebookID(), student.ID)
		if err != nil || len(records) != 1 || len(records[0].Grades) != 1 || records[0].Grades[0].Score != test.score ||
			records[0].Student.ID != test.submitter.ID || records[0].Student.Email != student.Email {
			t.Fatalf("grade lookup for %s %d: %+v, %v", test.homework.Term, test.homework.Year, records, err)
		}
	}
	work, err := s.ClassHomeworks(ctx, first.ID)
	if err != nil || len(work) != 1 || work[0].GradebookID() != fhw.GradebookID() || work[0].Year != first.Year {
		t.Fatalf("class homework: %+v, %v", work, err)
	}
	work, err = s.StudentHomeworks(ctx, student.ID)
	if err != nil || len(work) != 2 || work[0].ClassID != second.ID || work[1].ClassID != first.ID {
		t.Fatalf("student history: %+v, %v", work, err)
	}
	if err := s.LinkClass(ctx, fhw.GradebookID(), second.ID, nil); err == nil {
		t.Fatal("moving a scoped rubric would mix term grades")
	}
}

func TestAttachingLegacyHomeworkKeepsStoredKeyAndGrades(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	student := grader.Student{ID: "0042", Name: "Ada Example"}
	rubric := grader.Homework{ID: "HW2", Title: "HW2", TotalPoints: 20, Questions: []grader.Question{{Title: "Proof", TotalPoints: 20}}}
	if err := s.CreateHomework(ctx, rubric, "/workspace"); err != nil {
		t.Fatal(err)
	}
	subs := []grader.Submission{{Student: student}}
	if err := s.Prepare(ctx, rubric, subs); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, rubric, student, grader.Result{Grades: []grader.Grade{{Index: 0, Score: 8}}}); err != nil {
		t.Fatal(err)
	}
	work, err := s.WorkspaceSpecs(ctx, "/workspace")
	if err != nil || len(work) != 1 {
		t.Fatalf("legacy rubric: %+v, %v", work, err)
	}
	offering, err := s.CreateCourseClass(ctx, roster.Summary{CourseNumber: "MSBD5017", Year: 2027, Term: roster.Fall}, []grader.Student{student})
	if err != nil {
		t.Fatal(err)
	}
	scoped, err := s.HomeworkForClass(ctx, work[0], offering.ID)
	if err != nil || scoped.GradebookID() != rubric.ID {
		t.Fatalf("legacy homework key: %+v, %v", scoped, err)
	}
	if err := s.PrepareBatch(ctx, Batch{Homework: scoped, UseSavedSpec: true, ClassID: offering.ID, Submissions: subs, Matches: map[string]int{student.ID: 0}}); err != nil {
		t.Fatal(err)
	}
	book, err := s.Gradebook(ctx, rubric.ID)
	if err != nil || book.Class.ID != offering.ID || len(book.Records) != 1 || len(book.Records[0].Grades) != 1 || book.Records[0].Grades[0].Score != 8 {
		t.Fatalf("legacy marks changed: %+v, %v", book, err)
	}
	resolved, err := s.HomeworkForClass(ctx, rubric, offering.ID)
	if err != nil || resolved.GradebookID() != rubric.ID {
		t.Fatalf("file template did not find already attached gradebook key: %+v, %v", resolved, err)
	}
}
