package storage

import (
	"reflect"
	"testing"

	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

func TestEditingStudentIDPreservesRawGradeKeysAcrossClasses(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	student := grader.Student{ID: "007", Name: "Ada Lee", FirstName: "Ada", LastName: "Lee", Email: "ada@example.test"}
	spec := grader.Homework{ID: "hw", Title: "Homework", TotalPoints: 5, Questions: []grader.Question{{Title: "Question", TotalPoints: 5}}}
	var classIDs []int64
	for _, term := range []roster.Term{roster.Fall, roster.Winter} {
		class, err := db.CreateCourseClass(ctx, roster.Summary{CourseNumber: "MSBD5017", Term: term, Year: 2027}, []grader.Student{student})
		if err != nil {
			t.Fatal(err)
		}
		classIDs = append(classIDs, class.ID)
		hw, err := db.HomeworkForClass(ctx, spec, class.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.PrepareBatch(ctx, Batch{Homework: hw, ClassID: class.ID, Submissions: []grader.Submission{{Student: student}}, Matches: map[string]int{student.ID: 0}}); err != nil {
			t.Fatal(err)
		}
		if err := db.Save(ctx, hw, student, grader.Result{Grades: []grader.Grade{{Index: 0, Score: 4}}}); err != nil {
			t.Fatal(err)
		}
	}
	legacy := spec
	legacy.ID = "legacy"
	if err := db.Prepare(ctx, legacy, []grader.Submission{{Student: student}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Save(ctx, legacy, student, grader.Result{Grades: []grader.Grade{{Index: 0, Score: 4}}}); err != nil {
		t.Fatal(err)
	}
	corrected := student
	corrected.ID, corrected.LastName, corrected.Email = "0007", "Lim", "ada.lim@example.test"
	corrected, err = db.UpdateStudent(ctx, student, corrected)
	if err != nil {
		t.Fatal(err)
	}
	revised := corrected
	revised.ID = "00007"
	revised, err = db.UpdateStudent(ctx, corrected, revised)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := db.StudentProfiles(ctx)
	if err != nil || !reflect.DeepEqual(profiles, []grader.Student{revised}) {
		t.Fatalf("directory exposed outdated IDs: %+v, %v", profiles, err)
	}
	for _, id := range classIDs {
		class, err := db.Class(ctx, id, "")
		if err != nil || !reflect.DeepEqual(class.Members, []grader.Student{revised}) || len(class.Aliases) != 2 {
			t.Fatalf("corrected roster or prior aliases missing: %+v, %v", class, err)
		}
	}
	assignments, err := db.StudentHomeworks(ctx, revised.ID)
	if err != nil || len(assignments) != 3 {
		t.Fatalf("history lost: %+v, %v", assignments, err)
	}
	for _, hw := range assignments {
		rows, err := db.StudentRecords(ctx, hw.GradebookID(), revised.ID)
		if err != nil || len(rows) != 1 || rows[0].Student.ID != student.ID || rows[0].Student.Name != "Ada Lim" ||
			rows[0].Student.Email != revised.Email || len(rows[0].Grades) != 1 || rows[0].Grades[0].Score != 4 {
			t.Fatalf("raw grade key changed for %q: %+v, %v", hw.GradebookID(), rows, err)
		}
	}
}

func TestDeletingStudentKeepsOtherMembersAndSharedUsage(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	student, peer := grader.Student{ID: "001", Name: "Ada"}, grader.Student{ID: "002", Name: "Blair"}
	class, err := db.CreateCourseClass(ctx, roster.Summary{CourseNumber: "MSBD5017", Year: 2027, Term: roster.Fall}, []grader.Student{student, peer})
	if err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "group", Title: "Team project", GroupWork: true, TotalPoints: 5, Questions: []grader.Question{{Title: "Report", TotalPoints: 5}}}
	hw, err = db.HomeworkForClass(ctx, hw, class.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Prepare(ctx, hw, nil); err != nil {
		t.Fatal(err)
	}
	sub := grader.Submission{Student: student, Path: "Team.pdf"}
	result := grader.Result{Members: []grader.MemberResult{
		{Student: student, Evidence: "page 1", Grades: []grader.Grade{{Index: 0, Score: 0}}},
		{Student: peer, Evidence: "page 1", Grades: []grader.Grade{{Index: 0, Score: 3}}},
	}, Usage: grader.Usage{Model: "fixture", InputTokens: 52}}
	if _, err := db.SaveGroup(ctx, hw, sub, class.ID, result); err != nil {
		t.Fatal(err)
	}
	// The same raw account is explicitly matched to a different official
	// student in another class. Removing Ada must preserve that grade.
	other, err := db.CreateCourseClass(ctx, roster.Summary{CourseNumber: "MSBD5018", Year: 2027, Term: roster.Fall}, []grader.Student{peer})
	if err != nil {
		t.Fatal(err)
	}
	individual := hw
	individual.GroupWork = false
	individual.CourseNumber, individual.Term, individual.Year, individual.ClassID = "", "", 0, 0
	individual, err = db.HomeworkForClass(ctx, individual, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.PrepareBatch(ctx, Batch{Homework: individual, ClassID: other.ID, Submissions: []grader.Submission{{Student: student}}, Matches: map[string]int{student.ID: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Save(ctx, individual, student, grader.Result{Grades: []grader.Grade{{Index: 0, Score: 2}}}); err != nil {
		t.Fatal(err)
	}
	plan := export.Plan{Sheet: export.Sheet{ClassIDs: []int64{class.ID}}}
	saved, err := db.SaveExport(ctx, "Saved report", plan)
	if err != nil {
		t.Fatal(err)
	}
	impact, err := db.StudentImpact(ctx, student.ID)
	if err != nil || impact != (StudentImpact{Classes: 1, Grades: 1}) {
		t.Fatalf("delete impact included someone else's grade: %+v, %v", impact, err)
	}
	if err := db.DeleteStudent(ctx, student.ID, StudentImpact{}); err == nil {
		t.Fatal("delete accepted outdated confirmation counts")
	}
	if err := db.DeleteStudent(ctx, student.ID, impact); err != nil {
		t.Fatal(err)
	}
	book, err := db.Gradebook(ctx, hw.GradebookID())
	if err != nil || len(book.Records) != 1 || book.Records[0].Student.ID != peer.ID || book.Records[0].Grades[0].Score != 3 ||
		book.Records[0].GroupKey != sub.GroupKey() || !book.Records[0].HasUsage || book.Records[0].Usage.InputTokens != 52 ||
		len(book.Class.Members) != 1 || len(book.Class.Matches) != 1 || book.Class.Matches[peer.ID] != 0 {
		t.Fatalf("remaining shared grade or roster position changed: %+v, %v", book, err)
	}
	rows, err := db.StudentRecords(ctx, individual.GradebookID(), peer.ID)
	if err != nil || len(rows) != 1 || rows[0].Grades[0].Score != 2 {
		t.Fatalf("other student's alias grade removed: %+v, %v", rows, err)
	}
	if err := db.Restore(ctx, "student", student.ID); err != nil {
		t.Fatal(err)
	}
	book, err = db.Gradebook(ctx, hw.GradebookID())
	if err != nil || len(book.Class.Members) != 2 || len(book.Class.Matches) != 2 ||
		book.Class.Matches[student.ID] != 0 || book.Class.Matches[peer.ID] != 1 ||
		len(book.Records) != 2 || len(book.Records[0].Grades) != 1 || book.Records[0].Grades[0].Score != 0 ||
		!book.Records[0].HasUsage || book.Records[0].Usage.InputTokens != 52 || book.Records[1].HasUsage {
		t.Fatalf("student restore lost a roster position, grade, or usage: %+v, %v", book, err)
	}
	savedExports, err := db.SavedExports(ctx)
	if err != nil || !reflect.DeepEqual(savedExports, []export.Saved{saved}) {
		t.Fatalf("saved export plan changed: %+v, %v", savedExports, err)
	}
}
