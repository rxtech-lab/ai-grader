// Package agent defines the grading backend contract and a Codex app-server implementation.
package agent

import (
	"context"
	"errors"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/runner"
)

// InstructorQuestion accepts a written answer even when options are offered.
type InstructorQuestion struct {
	Unresolved  string
	Options     []string
	MultiSelect bool
}

// Request carries everything a provider needs for one grading turn.
// An empty Model selects the provider's configured default.
type Request struct {
	Sandbox            *runner.Handle // Nil when execution is disabled.
	Homework           grader.Homework
	Submission         grader.Submission
	Model              string
	ClassMembers       []grader.Student // Official identities, never a list of people to credit.
	Clarification      string           // Instructor answers to questions about this hand-in.
	GroupReference     string           // Optional instructor-selected file or HTTPS URL.
	GroupMembers       []grader.Student // Previously identified members of this hand-in, if known.
	IdentifyOnly       bool             // Identify members without assessing work or recording scores.
	RoleInstructions   string
	ReviewContext      string
	PeerReview         bool
	ReconcileReviews   bool
	RegradeInstruction string // Optional instructor guidance for this run.
	// AskInstructor waits for a reply while this grading conversation stays open.
	AskInstructor func(context.Context, InstructorQuestion) (string, error)
	// Events optionally receives streamed agent output and per-question grades
	// while the turn runs. It is called synchronously from the grading goroutine.
	// An error for an EventGrade is reported back to the agent as a failed tool call.
	Events func(Event) error
}

func (r Request) validate() error {
	if r.IdentifyOnly && !r.Homework.GroupWork {
		return errors.New("identifying members requires a group homework")
	}
	return r.Homework.Validate()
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
	ToolError  string
	Grade      grader.Grade
}

// Provider returns an assessment or, for IdentifyOnly, evidenced group membership.
// Implementations honor the context and may report progress synchronously.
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
