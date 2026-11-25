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
