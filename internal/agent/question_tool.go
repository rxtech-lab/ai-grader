package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

// QuestionGradeTool lets the agent record each question's grade as soon as it
// is decided, so the grader can show and persist progress during the turn.
const QuestionGradeTool = "record_question_grade"
const beginQuestionTool = "begin_question"

func beginQuestionSpec(n int) map[string]any {
	return map[string]any{"type": "function", "name": beginQuestionTool,
		"description": "Indicate which top-level question you are starting so the live views can follow.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"index"}, "additionalProperties": false,
			"properties": map[string]any{"index": map[string]any{"type": "integer", "minimum": 0, "maximum": n - 1}}}}
}

func beginQuestion(req Request) func(context.Context, json.RawMessage) (string, error) {
	return func(_ context.Context, raw json.RawMessage) (string, error) {
		var args struct{ Index *int }
		if json.Unmarshal(raw, &args) != nil || args.Index == nil || *args.Index < 0 || *args.Index >= len(req.Homework.Questions) {
			return "", errors.New("choose a top-level question index from the rubric")
		}
		return fmt.Sprintf("Assessing Q%d", *args.Index+1), req.Events(Event{Kind: EventQuestion, Grade: grader.Grade{Index: *args.Index}})
	}
}

func questionGradeSpec(hw grader.Homework) map[string]any {
	return map[string]any{
		"type": "function", "name": QuestionGradeTool,
		"description": fmt.Sprintf("Record the grade for one top-level rubric question (zero-based index 0 to %d) as soon as you have finished assessing it. Call it once per question; call again with the same index to revise a grade. Scores must be between 0 and the question's totalPoints.", len(hw.Questions)-1),
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"index":       map[string]any{"type": "integer", "minimum": 0, "maximum": len(hw.Questions) - 1},
			"score":       map[string]any{"type": "number", "minimum": 0},
			"feedback":    map[string]any{"type": "string", "description": "One short line per deduction naming the subpart and concrete reason. For full credit use 'Full credit.'"},
			"annotations": json.RawMessage(annotationsSchema),
		}, "required": []string{"index", "score", "feedback"}, "additionalProperties": false},
	}
}

func recordQuestionGrade(hw grader.Homework, sources annotationSources, drawn drawings, events func(Event) error) func(context.Context, json.RawMessage) (string, error) {
	return func(ctx context.Context, raw json.RawMessage) (string, error) {
		var args struct {
			Index       *int
			Score       *float64
			Feedback    *string
			Annotations grader.PDFAnnotations
		}
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
		if args.Index == nil || args.Score == nil || args.Feedback == nil {
			return "", errors.New("index, score, and feedback are required")
		}
		i, score := *args.Index, *args.Score
		if i < 0 || i >= len(hw.Questions) {
			return "", fmt.Errorf("index must be between 0 and %d", len(hw.Questions)-1)
		}
		q := hw.Questions[i]
		if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > q.TotalPoints {
			return "", fmt.Errorf("question %d score must be between 0 and %g", i+1, q.TotalPoints)
		}
		grade := grader.Grade{Index: i, Score: score, Feedback: strings.TrimSpace(*args.Feedback), Annotations: args.Annotations}
		if len(grade.Annotations) == 0 {
			grade.Annotations = drawn[i]
		}
		if err := sources.resolve(ctx, &grade, q.TotalPoints, true); err != nil {
			return "", err
		}
		if err := events(Event{Kind: EventGrade, Grade: grade}); err != nil {
			return "", err
		}
		return fmt.Sprintf("Recorded Q%d %s: %g/%g", i+1, q.Title, score, q.TotalPoints), nil
	}
}
