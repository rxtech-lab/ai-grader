// Package roster matches submission identities to the official names for a class.
package roster

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/sirily11/ai-grader/internal/grader"
)

// Term is the academic term associated with a course.
type Term string

// Academic terms recognized by roster imports and class settings.
const (
	Fall   Term = "Fall"
	Spring Term = "Spring"
	Summer Term = "Summer"
	Winter Term = "Winter"
)

// ParseTerm parses a supported academic term.
func ParseTerm(value string) (Term, error) {
	for _, term := range []Term{Fall, Spring, Summer, Winter} {
		if strings.EqualFold(strings.TrimSpace(value), string(term)) {
			return term, nil
		}
	}
	return "", fmt.Errorf("choose Fall, Spring, Summer, or Winter")
}

// Summary describes a class without its student roster.
type Summary struct {
	ID           int64
	Name         string
	Size         int
	CourseNumber string
	Term         Term
	Year         int
}

// Label formats a class name with its available course details.
func (c Summary) Label() string {
	if c.CourseNumber == "" {
		return c.Name
	}
	label := fmt.Sprintf("%d %s %s", c.Year, c.Term, c.CourseNumber)
	if c.Name != "" && !strings.EqualFold(c.Name, c.CourseNumber) {
		label += " · " + c.Name
	}
	return label
}

// Class includes a class summary and its student roster.
type Class struct {
	Summary
	Members []grader.Student // CSV order. A names-only member has an empty ID.
	Matches map[string]int   // Submission ID to member index for this homework.
	Aliases map[string]int   // Unambiguous matches previously saved in this class.
}

func nameKey(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	slices.Sort(words)
	return strings.Join(words, " ")
}

// Match reserves saved matches and exact student IDs before considering names.
// A name with two plausible owners always goes to the instructor for review.
func (c Class) Match(students []grader.Student) (map[string]int, []grader.Student) {
	byID, byName := map[string]int{}, map[string]int{}
	for i, member := range c.Members {
		if member.ID != "" {
			byID[member.ID] = i
		}
		key := nameKey(member.Name)
		if _, exists := byName[key]; exists {
			byName[key] = -1
		} else {
			byName[key] = i
		}
	}
	matches, taken := map[string]int{}, map[int]bool{}
	for _, lookup := range []map[string]int{c.Matches, byID, c.Aliases} {
		claimants := map[int]int{}
		for _, s := range students {
			if _, matched := matches[s.ID]; !matched {
				if i, ok := lookup[s.ID]; ok {
					claimants[i]++
				}
			}
		}
		for _, s := range students {
			i, found := lookup[s.ID]
			if _, matched := matches[s.ID]; found && !matched && !taken[i] && claimants[i] == 1 {
				matches[s.ID], taken[i] = i, true
			}
		}
	}
	counts := map[string]int{}
	for _, s := range students {
		if _, ok := matches[s.ID]; !ok {
			counts[nameKey(s.Name)]++
		}
	}
	var unresolved []grader.Student
	for _, s := range students {
		if _, ok := matches[s.ID]; ok {
			continue
		}
		key := nameKey(s.Name)
		i, ok := byName[key]
		if ok && key != "" && counts[key] == 1 && i >= 0 && !taken[i] && (c.Members[i].ID == "" || s.DisplayID() == "") {
			matches[s.ID], taken[i] = i, true
		} else {
			unresolved = append(unresolved, s)
		}
	}
	return matches, unresolved
}

// ExportRows retains CSV order, includes absent members in the all-students
// scope, and keeps any explicitly unmatched records after the class members.
func (c Class) ExportRows(records []grader.Record, gradedOnly bool) []grader.Record {
	byMember := make(map[int]grader.Record, len(c.Matches))
	var extra []grader.Record
	for _, r := range records {
		if i, ok := c.Matches[r.Student.ID]; ok {
			byMember[i] = r
		} else if !gradedOnly || r.Complete {
			extra = append(extra, r)
		}
	}
	rows := make([]grader.Record, 0, len(c.Members)+len(extra))
	for i, member := range c.Members {
		r := byMember[i]
		if gradedOnly && !r.Complete {
			continue
		}
		r.Student.Name = member.Name
		r.Student.FirstName = member.FirstName
		r.Student.LastName = member.LastName
		r.Student.Email = member.Email
		if member.ID != "" {
			r.Student.ID = member.ID
		}
		rows = append(rows, r)
	}
	return append(rows, extra...)
}
