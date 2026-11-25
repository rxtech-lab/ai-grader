---
slug: architecture/grading-pipeline
title: Grading Pipeline
description: How the grader prepares submissions, runs Codex turns, and saves scores
---

# Grading Pipeline

The Bubble Tea grading screen calls the `agent.Provider` interface in
`internal/agent/provider.go`. A provider receives the homework rubric, one
submission, and the model ID. It reports progress through a callback and
returns a complete grading result or an error.

```go
type Provider interface {
    Grade(context.Context, Request, func(string)) (grader.Result, error)
}
```

## Preparing a submission

The app reads the YAML or JSON rubric, finds submissions, and registers
students and their top-level question rows in the database. Before starting a
turn, the Codex adapter in `internal/agent/codex.go` prepares the selected
submission in a temporary directory. Text and source become inline inputs.
Images and ordered PDF page renders become image inputs. Supported archive
formats supply their readable members as evidence.

## Codex turn

The adapter starts the local `codex app-server` over standard input and
output and opens a fresh read-only, ephemeral thread for each submission.
The instructor's rubric and submission evidence are sent in one turn with a
JSON output schema. When the submission links to a supported public GitHub
repository, Codex can read relevant files through a tool provided by the
grader. Running checks against submitted code requires `--run-code` and the
appropriate Docker images. [Grading Tools](../api/mcp-tools.md)

## How scores are recorded

Codex returns one grade per top-level question, identified by its zero-based
rubric index, plus overall feedback. The adapter validates that each index
appears once and every score falls within its question's point range.
Subquestion scores contribute to the parent score. The store saves question
scores, feedback, and usage in one transaction after a successful turn.

The final score scales the sum of the question scores to the homework's point
total. If the sum of the question maxima is zero, the final score is zero.

```text
finalScore = (sumOfQuestionScores / sumOfPossibleScores) * homework.totalPoints
```

## Progress and usage

The status line shows stages such as reading the submission, starting Codex,
and grading. Completed commentary messages and tool activities can also
update the status. The adapter collects token counts from the app-server and
saves them with the model ID.

## Resumability

Automatic grading skips students with a recorded grade for every top-level
question, including students who received zero. Reopen the same rubric and
submission set to continue. Press **Esc** to cancel a grade in progress.
A failed or canceled regrade preserves the previously saved result.

## Testing

`internal/agent/codex_test.go` uses a fixture app-server to exercise the
protocol without a live model. `internal/tui/model_test.go` injects a fixture
provider to exercise model selection, automatic grading, review, and export.
