package export

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Condition selects report rows by a displayed score or roster attribute.
type Condition struct {
	Field string `json:"field" jsonschema:"score, percent, max, studentId, name, email, homework, class, or status (Graded, Partial, Ungraded)"`
	Op    string `json:"op" jsonschema:"eq, ne, gt, gte, lt, lte for numbers; eq, ne, contains for text"`
	Value string `json:"value" jsonschema:"Number as a string or case-insensitive text"`
}

func (p Sheet) validateFilters() error {
	for _, c := range p.Filters {
		switch c.Field {
		case "score", "percent", "max":
			n, err := strconv.ParseFloat(c.Value, 64)
			if err != nil || math.IsInf(n, 0) || math.IsNaN(n) || !slices.Contains([]string{"eq", "ne", "lt", "lte", "gt", "gte"}, c.Op) {
				return fmt.Errorf("invalid numeric condition for %s", c.Field)
			}
		case "name", "studentId", "email", "class", "homework", "status":
			if !slices.Contains([]string{"eq", "ne", "contains"}, c.Op) {
				return fmt.Errorf("invalid text condition for %s", c.Field)
			}
		default:
			return fmt.Errorf("unknown filter field %q", c.Field)
		}
		if p.RosterOnly && !slices.Contains([]string{"name", "studentId", "email", "class"}, c.Field) {
			return fmt.Errorf("field %s requires a grade export", c.Field)
		}
	}
	return nil
}

func (c Condition) matches(row Row) bool {
	var value string
	switch c.Field {
	case "score", "percent", "max":
		n := row.Max
		if c.Field != "max" {
			if row.Score == nil {
				return false
			}
			n = *row.Score
			if c.Field == "percent" {
				if row.Max <= 0 {
					return false
				}
				n = n * 100 / row.Max
			}
		}
		target, _ := strconv.ParseFloat(c.Value, 64)
		switch c.Op {
		case "eq":
			return n == target
		case "ne":
			return n != target
		case "gt":
			return n > target
		case "gte":
			return n >= target
		case "lt":
			return n < target
		case "lte":
			return n <= target
		}
	case "class":
		value = row.Class.Name
	case "studentId":
		value = row.Student.DisplayID()
	case "name":
		value = row.Student.Name
	case "email":
		value = row.Student.Email
	case "homework":
		if row.Homework == nil {
			return false
		}
		value = row.Homework.Title
	case "status":
		value = row.status()
	}
	if c.Op == "contains" {
		return strings.Contains(strings.ToLower(value), strings.ToLower(c.Value))
	}
	return strings.EqualFold(value, c.Value) == (c.Op == "eq")
}

func (row Row) status() string {
	if row.Score == nil {
		return "Ungraded"
	}
	if row.Complete {
		return "Graded"
	}
	return "Partial"
}

// FilterRows retains rows matching the conditions of a validated sheet.
func (p Sheet) FilterRows(rows []Row) []Row {
	if len(p.Filters) == 0 {
		return rows
	}
	return slices.DeleteFunc(rows, func(row Row) bool {
		for _, condition := range p.Filters {
			if condition.matches(row) == p.MatchAny {
				return !p.MatchAny
			}
		}
		return p.MatchAny
	})
}
