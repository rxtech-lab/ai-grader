---
slug: architecture/grading-pipeline
title: Grading Pipeline
description: How the grader prepares submissions, runs Codex turns, and saves scores
---

# Grading Pipeline

The web server's grading queue (`internal/web/session.go`) calls the `agent.Provider` interface in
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
students and their top-level question rows in the database. For individual
homework, uploads with the same student ID form one submission. For group
homework, team-named files are independent hand-ins. Multiple files from
the same recognized class account and filename prefix travel together. Group
members enter the gradebook when the shared turn identifies them. A group
session returns one entry per submission key, each with the IDs of its
selectable rows. An unresolved report has one placeholder until the agent
identifies its members. Team names and filename labels are for display only.

The homework endpoint `POST /identify-groups` accepts `homeworkGeneration`
and a nonempty list of placeholder `rowIds`. It queues only unresolved
reports without an active job and leaves the source and grading queue intact.
Setting `identifyGroups: true` on import can also refresh ungraded teams.
Both actions run a membership-only turn using the report and optional
team reference, without grading tools or an execution container. The store
creates ungraded question rows for the identified members. Both scheduling
and saving check for existing marks so a membership refresh cannot remove
a student's score. Later grading checks the saved team against the evidence.

The Codex adapter prepares every file
in that submission in a temporary directory before starting the grading turn.
Each upload is labeled and the input limits apply across the group. Text and source become inline inputs.
Images and ordered PDF page renders become image inputs. Supported archive
formats supply their readable members as evidence.

## Codex turn

The adapter starts the local `codex app-server` over standard input and
output and opens a fresh read-only, ephemeral thread for each submission.
The instructor's rubric and submission evidence are sent in one turn with a
JSON output schema. When the submission links to a supported public GitHub
repository, Codex can read relevant files through a tool provided by the
grader. When execution is enabled in **Admin → Containers**, the scheduler assigns one isolated workspace to each attempt. Recovery captures runtime logs and removes abandoned resources before grading resumes. [Grading Tools](../api/mcp-tools.md)

## How scores are recorded

Codex returns one grade per top-level question, identified by its zero-based
rubric index, plus overall feedback. The adapter validates that each index
appears once and every score falls within its question's point range.
Subquestion scores contribute to the parent score. The store saves question
scores, feedback, and usage in one transaction after a successful turn.

With `groupWork: true`, the agent receives the optional class roster for
identity matching and any instructor-supplied team reference. It assesses
the shared submission once and returns membership evidence, question scores,
and feedback for each member. The store verifies the identities against the
selected class, saves every member together, and records usage for the turn
once. An unresolved identity or a conflict with another saved group's grades
leaves the previous results available. Regrading the same hand-in replaces
its membership and scores, including withdrawing credit for removed members.

The final score scales the sum of the question scores to the homework's point
total. If the sum of the question maxima is zero, the final score is zero.

```text
finalScore = (sumOfQuestionScores / sumOfPossibleScores) * homework.totalPoints
```

## Progress and usage

The grading dialog follows new activity as the provider reports it, including
stage updates, tool activity, and completed commentary messages. The adapter
collects token counts from the app-server and saves them with the model ID.

## Resumability

Automatic grading skips students with a recorded grade for every top-level
question, including students who received zero. Reopen the same rubric and
submission set to continue. Choose **Stop all**, or the stop button on a row, to cancel grading in progress.
A failed or canceled regrade preserves the previously saved result.

## Testing

`internal/agent/codex_test.go` uses a fixture app-server to exercise the
protocol without a live model. `internal/web/web_test.go` injects a fixture
provider to exercise parallel grading, score and mark edits, and export.
