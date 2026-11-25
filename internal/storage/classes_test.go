package storage

import (
	"context"
	"slices"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

func TestCourseRosterReimportPreservesEnrollmentPositions(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	a := grader.Student{ID: "0007", Name: "Ada Chan", FirstName: "Ada", LastName: "Chan", Email: "ada@example.test"}
	b := grader.Student{ID: "0011", Name: "Blair Lee"}
	c := grader.Student{ID: "0020", Name: "Cameron Lee"}
	offering := roster.Summary{CourseNumber: " msbd 5017 ", Term: "fall", Year: 2027, Name: "Algebra"}
	fall, err := s.CreateCourseClass(ctx, offering, []grader.Student{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if fall.CourseNumber != "MSBD5017" || fall.Term != roster.Fall || fall.Name != "Algebra" || fall.Size != 2 {
		t.Fatalf("fall offering %+v", fall)
	}
	offering.Term = roster.Spring
	spring, err := s.CreateCourseClass(ctx, offering, []grader.Student{a})
	if err != nil || fall.ID == spring.ID {
		t.Fatalf("spring offering %+v, %v", spring, err)
	}
	offering.Term = roster.Fall
	reimport, err := s.CreateCourseClass(ctx, offering, []grader.Student{c, {ID: a.ID, Name: "Ada L. Chan"}})
	if err != nil || reimport.ID != fall.ID || reimport.Size != 3 {
		t.Fatalf("reimport %+v, %v", reimport, err)
	}
	fallRoster, err := s.Class(ctx, fall.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []grader.Student{{ID: a.ID, Name: "Ada L. Chan", FirstName: a.FirstName, LastName: a.LastName, Email: a.Email}, b, c}
	if !slices.Equal(fallRoster.Members, want) {
		t.Fatalf("existing positions or profile information changed: %+v", fallRoster.Members)
	}
	springRoster, err := s.Class(ctx, spring.ID, "")
	if err != nil || len(springRoster.Members) != 1 || springRoster.Members[0] != want[0] {
		t.Fatalf("spring roster %+v, %v", springRoster, err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO students(student_id,name) VALUES(?,?),(?,?),(?,?)`,
		a.ID, "Submission Name", "0113", "Legacy Student", grader.NameOnlyID("hw", "name only"), "Name Only"); err != nil {
		t.Fatal(err)
	}
	profiles, err := s.StudentProfiles(ctx)
	if err != nil || len(profiles) != 4 || profiles[0] != want[0] || profiles[3].ID != "0113" {
		t.Fatalf("global profiles %+v, %v", profiles, err)
	}
	var rawName string
	if err := s.db.QueryRowContext(ctx, "SELECT name FROM students WHERE student_id=?", a.ID).Scan(&rawName); err != nil || rawName != "Submission Name" {
		t.Fatalf("raw submission identity changed to %q, %v", rawName, err)
	}
}

func TestStudentProfilesKeepOfficialIdentityAndUnmatchedRecords(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	official := grader.Student{ID: "0007", Name: "Ada Chan"}
	alias := grader.Student{ID: "account", Name: "Ada"}
	class, err := s.CreateClass(ctx, "Legacy Class", []grader.Student{official})
	if err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "hw1", Title: "HW1", Questions: []grader.Question{{Title: "Q", TotalPoints: 1}}}
	submissions := []grader.Submission{{Student: alias}}
	if err := s.PrepareBatch(ctx, Batch{Homework: hw, ClassID: class.ID, Submissions: submissions, Matches: map[string]int{alias.ID: 0}}); err != nil {
		t.Fatal(err)
	}
	profiles, err := s.StudentProfiles(ctx)
	if err != nil || !slices.Equal(profiles, []grader.Student{official}) {
		t.Fatalf("an alias-only record created a duplicate profile: %+v, %v", profiles, err)
	}
	hw.ID = "hw2"
	if err := s.Prepare(ctx, hw, submissions); err != nil {
		t.Fatal(err)
	}
	profiles, err = s.StudentProfiles(ctx)
	if err != nil || !slices.Equal(profiles, []grader.Student{alias, official}) {
		t.Fatalf("an alias hid an unmatched legacy record: %+v, %v", profiles, err)
	}
}
