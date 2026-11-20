// Package agent defines the grading backend contract and a Codex app-server implementation.
package agent

import (
	"context"

	"github.com/sirily11/ai-grader/internal/grader"
)

// Request carries everything a provider needs for one grading turn.
// An empty Model selects the provider's configured default.
type Request struct {
	Homework   grader.Homework
	Submission grader.Submission
	Model      string
}

// Provider returns a complete grade or an error. Implementations honor the
// context and may report progress synchronously while grading.
type Provider interface {
	Grade(context.Context, Request, func(string)) (grader.Result, error)
}

type Model struct {
	ID, Name string
}

// ModelCatalog is optional. Providers with a single model only need Grade.
type ModelCatalog interface {
	Models(context.Context) ([]Model, error)
}
