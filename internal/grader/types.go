// Package grader contains the shared assignment and grading data model.
package grader

import (
	"fmt"
	"math"
	"strings"
)

type Homework struct {
	ID          string     `json:"id" yaml:"id"`
	Title       string     `json:"title" yaml:"title"`
	Description string     `json:"description" yaml:"description"`
	Questions   []Question `json:"questions" yaml:"questions"`
	TotalPoints float64    `json:"totalPoints" yaml:"totalPoints"`
}

type Question struct {
	Title       string     `json:"title" yaml:"title"`
	Description string     `json:"description" yaml:"description"`
	Options     []string   `json:"options,omitempty" yaml:"options,omitempty"`
	Answer      string     `json:"answer,omitempty" yaml:"answer,omitempty"`
	Questions   []Question `json:"questions,omitempty" yaml:"questions,omitempty"`
	TotalPoints float64    `json:"totalPoints" yaml:"totalPoints"`
}

type Student struct {
	ID   string `json:"studentId"`
	Name string `json:"name"`
}

type Submission struct {
	Student Student
	Path    string
}

type Grade struct {
	Index    int     `json:"index"`
	Score    float64 `json:"score"`
	Feedback string  `json:"feedback"`
}

type Usage struct {
	Model               string  `json:"model"`
	InputTokens         int     `json:"inputTokens"`
	OutputTokens        int     `json:"outputTokens"`
	CacheReadTokens     int     `json:"cacheReadTokens"`
	CacheCreationTokens int     `json:"cacheCreationTokens"`
	TotalCostUSD        float64 `json:"totalCostUsd"`
}

type Result struct {
	Grades   []Grade `json:"grades"`
	Feedback string  `json:"feedback"`
	Usage    Usage   `json:"usage"`
}

type Record struct {
	Student  Student
	Grades   []Grade // Stored scores and feedback, in rubric order. Empty ungraded placeholders are omitted.
	Feedback string
	Usage    Usage
	HasUsage bool
	Complete bool
}

func validPoints(points float64) bool {
	return !math.IsNaN(points) && !math.IsInf(points, 0) && points >= 0
}

func (h Homework) Validate() error {
	if strings.TrimSpace(h.ID) == "" || strings.TrimSpace(h.Title) == "" {
		return fmt.Errorf("homework needs an ID and title")
	}
	if !validPoints(h.TotalPoints) || len(h.Questions) == 0 {
		return fmt.Errorf("homework needs a nonnegative point total and at least one question")
	}
	return validateQuestions(h.Questions)
}

func validateQuestions(questions []Question) error {
	for i, q := range questions {
		if strings.TrimSpace(q.Title) == "" || !validPoints(q.TotalPoints) {
			return fmt.Errorf("question %d needs a title and nonnegative points", i+1)
		}
		if err := validateQuestions(q.Questions); err != nil {
			return fmt.Errorf("question %d: %w", i+1, err)
		}
	}
	return nil
}

func (r Result) Validate(hw Homework) error {
	if len(r.Grades) != len(hw.Questions) {
		return fmt.Errorf("expected %d grades, got %d", len(hw.Questions), len(r.Grades))
	}
	seen := make(map[int]bool, len(r.Grades))
	for _, g := range r.Grades {
		if g.Index < 0 || g.Index >= len(hw.Questions) || seen[g.Index] {
			return fmt.Errorf("invalid or repeated question index %d", g.Index)
		}
		if !validPoints(g.Score) || g.Score > hw.Questions[g.Index].TotalPoints {
			return fmt.Errorf("question %d score must be between 0 and %g", g.Index+1, hw.Questions[g.Index].TotalPoints)
		}
		seen[g.Index] = true
	}
	return nil
}
