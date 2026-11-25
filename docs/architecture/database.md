---
slug: architecture/database
title: Database Schema
description: SQLite and Turso data model for homework, grades, feedback, and usage
---

# Database Schema

Persistence uses Go's `database/sql` package. `internal/storage/store.go`
opens a local SQLite file or a Turso database and applies the embedded
`internal/storage/schema.sql` on startup. The schema uses the same tables
as existing gradebooks, so those files and databases can be opened in place.

- **Local SQLite** opens the file supplied with `--db` and defaults to
  `./grader.db` when neither a flag nor a database URL is supplied.
- **Turso** uses a URL supplied with `--db` or `TURSO_DATABASE_URL`.
  Supply the token separately with `TURSO_AUTH_TOKEN`.
- **Tests** can open an SQLite database with `:memory:` through the same
  store and schema.

## Tables

| Table | Key columns | Purpose |
| --- | --- | --- |
| `students` | `student_id`, `name` | Roster of students |
| `homeworks` | `id`, `title`, `description`, `total_points`, `spec` | One row per homework with the full rubric stored as JSON |
| `questions` | `id`, `homework_id`, `index`, `title`, `possible_score` | Top-level questions, unique by homework and zero-based rubric position |
| `graded_questions` | `id`, `student_id`, `question_id`, `score`, `feedback`, `graded_at` | One score and feedback entry per student and question |
| `homework_feedback` | `id`, `homework_id`, `student_id`, `feedback` | Overall feedback, unique per student and homework |
| `contracts` | `id`, `graded_question_id`, `address`, `abi` | Contract records retained for compatibility with existing gradebooks |
| `usage` | `id`, `homework_id`, `student_id`, token counts, `total_cost_usd`, `model` | Usage for the saved run, unique per student and homework |

New grade placeholders start with a null `graded_at`. Each saved grade receives
a timestamp, so a score of zero still counts toward completion. A student is
complete when all the homework's question rows have timestamps. Foreign keys
use cascading deletes for dependent rows.

## Query layer

The store exposes homework, grading, and review methods using the domain
types in `internal/grader/types.go`.

- **`Prepare`** upserts the rubric and roster and seeds question rows while
  preserving existing scores and feedback. If a revision changes or removes
  a question with saved grading data, the app requires a new homework ID.
- **`Save`** validates a complete result, checks that the saved rubric still
  matches the grading request, and writes question grades, overall feedback,
  and usage in one transaction.
- **`Homeworks` and `Records`** provide the data used by the review, export,
  and usage screens. `Records` also reports completion for automatic grading.
- **`UpdateScore`** applies a manual edit within the question's point limit
  and records the grading timestamp.
