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
| `students` | `student_id`, `name` | Original submission identities used by grade records |
| `student_profiles` | Student ID, first and last name, display name, email | Imported profile shared across class memberships |
| `homeworks` | `id`, `title`, `display_title`, `description`, `total_points`, `spec`, `is_deleted` | Full rubric, optional gradebook display name, and soft-delete flag. Existing gradebooks gain these columns on open with all records active. |
| `workspace_specs` | Workspace directory, homework ID | Associates a rubric created in the terminal with its launch folder for the spec picker |
| `questions` | `id`, `homework_id`, `index`, `title`, `possible_score` | Top-level questions, unique by homework and zero-based rubric position |
| `graded_questions` | `id`, `student_id`, `question_id`, `score`, `feedback`, `graded_at` | One score and feedback entry per student and question |
| `homework_feedback` | `id`, `homework_id`, `student_id`, `feedback` | Overall feedback, unique per student and homework |
| `contracts` | `id`, `graded_question_id`, `address`, `abi` | Contract records retained for compatibility with existing gradebooks |
| `usage` | `id`, `homework_id`, `student_id`, token counts, `total_cost_usd`, `model` | Usage for the saved run, unique per student and homework |
| `group_submission_members` | Homework ID, student ID, submission key, filename, evidence | Links each individual grade to its shared hand-in and records how the agent identified the member. One credited member holds usage for the shared turn. |
| `classes`, `class_members` | Class ID, member position, official name and optional student ID | Reusable CSV rosters in import order |
| `class_offerings` | Class ID, course number, term, year | One roster per course number, term, and year |
| `homework_classes`, `homework_roster_matches` | Homework ID, class ID, submission student ID, member position | Class selection and one-to-one matches for a homework. Grades keep their original student keys. |
| `saved_exports` | ID, name, plan | Named export recipes containing the selected offerings, homework filters, and normalization rules |

New grade placeholders start with a null `graded_at`. Each saved grade receives
a timestamp, so a score of zero still counts toward completion. A student is
complete when all the homework's question rows have timestamps. Foreign keys
use cascading deletes for dependent rows.

## Query layer

The store exposes homework, grading, and review methods using the domain
types in `internal/grader/types.go`.

- **`Prepare`** upserts the rubric and roster and seeds question rows while
  preserving existing scores and feedback. It accepts answer-key edits. If a
  revision otherwise changes or removes a question with saved grading data,
  preparation rejects the revision.
- **`ReplaceHomework`** updates a saved rubric after the user confirms the
  replacement. It clears grading data at changed question positions and
  reconciles questions in the same transaction. When the grading mode stays the
  same, it preserves grades at positions with no changes beyond the answer key.
- **`Save`** validates a complete result, checks that the saved rubric still
  matches the grading request, and writes question grades, overall feedback,
  and usage in one transaction.
- **`Homeworks` and `Records`** provide the data used by the review, export,
  and usage screens. `Records` also reports completion for automatic grading.
- **`BuildExport`** reads a snapshot of the selected class gradebooks and
  calculates virtual scores in the returned report. It leaves saved scores intact.
- **`UpdateScore`** applies a manual edit within the question's point limit
  and records the grading timestamp.
