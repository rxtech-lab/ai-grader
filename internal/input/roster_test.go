package input

import (
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

func TestReadRosterProfilesAndOfferingHints(t *testing.T) {
	dir := t.TempDir()
	header := "First Name,Last Name,Email Address,Student ID,Course Name,Course Number,Term,Year\n"
	path := writeFile(t, dir, "roster.csv", header+
		"Ada,Chan,ada@example.test,0007,Algebra,MSBD5017,Fall,2027\n"+
		"明,李,m@example.test,0008,Algebra,MSBD5017,fall,2027\n")
	imported, err := ReadRoster(path)
	if err != nil {
		t.Fatal(err)
	}
	if imported.ClassHint != "Algebra" || imported.CourseNumber != "MSBD5017" || imported.Term != roster.Fall || imported.Year != 2027 {
		t.Fatalf("offering hints %+v", imported)
	}
	expected := grader.Student{ID: "0007", Name: "Ada Chan", FirstName: "Ada", LastName: "Chan", Email: "ada@example.test"}
	if len(imported.Members) != 2 || imported.Members[0] != expected || imported.Members[1].LastName != "李" {
		t.Fatalf("student profiles %+v", imported.Members)
	}
	path = writeFile(t, dir, "mixed.csv", header+
		"Ada,Chan,ada@example.test,0007,Algebra,MSBD5017,Fall,2027\n"+
		"明,李,m@example.test,0008,Algebra,MSBD5017,Spring,2028\n")
	mixed, err := ReadRoster(path)
	if err != nil || mixed.Term != "" || mixed.Year != 0 || mixed.CourseNumber != "MSBD5017" {
		t.Fatalf("mixed offering hints %+v, %v", mixed, err)
	}
}
