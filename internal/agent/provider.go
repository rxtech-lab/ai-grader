// Package agent defines the grading backend contract and a Codex app-server implementation.
package agent

import (
	"context"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/runner"
)

// Request carries everything a provider needs for one grading turn.
// An empty Model selects the provider's configured default.
type Request struct {
	Sandbox            *runner.Handle // Nil when execution is disabled.
	Homework           grader.Homework
	Submission         grader.Submission
	Model              string
	ClassMembers       []grader.Student // Official identities, never a list of people to credit.
	GroupReference     string           // Optional instructor-selected file or HTTPS URL.
	RegradeInstruction string           // Optional instructor guidance for this run.
	// Events optionally receives streamed agent output and per-question grades
	// while the turn runs. It is called synchronously from the grading goroutine.
	// An error for an EventGrade is reported back to the agent as a failed tool call.
	Events func(Event) error
}

// EventKind identifies the type of update emitted during grading.
type EventKind int

const (
	// EventReasoning carries a fragment of the agent's reasoning summary.
	EventReasoning EventKind = iota + 1
	// EventMessage carries a fragment of the agent's progress commentary.
	EventMessage
	// EventGrade reports a question grade the agent recorded with its tool.
	EventGrade
	// EventAnnotation replaces the live submission marks for Grade.Index before a score is decided.
	EventAnnotation
	// EventQuestion identifies the question being assessed before it has a score.
	EventQuestion
	// EventTool reports that a chat agent called one of its tools.
	EventTool
	// EventCommentary carries chat progress text outside the final answer.
	EventCommentary
)

// Event is one live update from a grading turn. Text fragments that share an
// ItemID belong to the same streamed block.
type Event struct {
	Kind       EventKind
	ItemID     string
	Text       string
	ToolStatus string
	Grade      grader.Grade
}

// Provider returns a complete grade or an error. Implementations honor the
// context and may report progress synchronously while grading.
type Provider interface {
	Grade(context.Context, Request, func(string)) (grader.Result, error)
}

// Model describes a model offered by a grading provider.
type Model struct {
	ID, Name string
}

// ModelCatalog is optional. Providers with a single model only need Grade.
type ModelCatalog interface {
	Models(context.Context) ([]Model, error)
}

// ClassNameRequest carries the roster context for a suggested class name.
type ClassNameRequest struct {
	Model, Filename, ClassHint string
}

// ClassNamer suggests an editable label from the CSV's filename and class
// metadata. Roster members are not needed for this operation.
type ClassNamer interface {
	SuggestClassName(context.Context, ClassNameRequest) (string, error)
}
