package roster

import (
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
)

func TestMatchReservesIDsAndLeavesAmbiguitiesForReview(t *testing.T) {
	c := Class{Members: []grader.Student{
		{ID: "001", Name: "Lee"}, {ID: "002", Name: "Lee"}, {Name: "Chen, Ming"}, {Name: "Taylor"},
	}, Aliases: map[string]int{"user-a": 3, "user-b": 3}}
	students := []grader.Student{
		{ID: "wrong", Name: "Lee"}, {ID: "001", Name: "login"}, {ID: "003", Name: "ming CHEN"},
		{ID: "user-a", Name: "A"}, {ID: "user-b", Name: "B"},
	}
	got, pending := c.Match(students)
	if len(got) != 2 || got["001"] != 0 || got["003"] != 2 || len(pending) != 3 || pending[0].ID != "wrong" {
		t.Fatalf("matches %v, pending %v", got, pending)
	}
}

func TestGroupCampusIDNeedsUniqueNameAndNoContradiction(t *testing.T) {
	c := Class{Summary: Summary{ID: 1}, Members: []grader.Student{
		{ID: "001", Name: "Lee, Ada"}, {ID: "002", Name: "Bo Wu"}, {ID: "003", Name: "Wu, Bo"},
	}, Aliases: map[string]int{"old": 1}}
	for _, student := range []grader.Student{
		{ID: "21327035", Name: "Wu Bo"}, {ID: "002", Name: "Ada Lee"}, {ID: "old", Name: "Ada Lee"}, {ID: "21327035"},
	} {
		if _, err := c.groupPosition(student); err == nil {
			t.Errorf("unexpected automatic match for %+v", student)
		}
	}
	if pos, err := c.groupPosition(grader.Student{ID: "21327035", Name: "Ada Lee"}); err != nil || pos != 0 {
		t.Fatalf("unique official name: %d %v", pos, err)
	}
}
