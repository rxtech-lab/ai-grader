---
slug: architecture/database
title: Database Schema
description: SQLite, Turso and PostgreSQL data model for homework, grades, feedback, and usage
---

# Database Schema

The loopback service starts with a setup or unlock screen. **Admin → Database** probes a local SQLite filename, a Turso URL and token, or a PostgreSQL connection string with TLS options. Testing uses a disposable connection and leaves missing SQLite files uncreated. Saving a connection classifies the schema, applies recorded migrations under a database lock, and activates the corresponding gradebook. The original Bun schema can be upgraded in place.

The passkey vault encrypts all profiles, the active selection, and each gradebook’s submission folder choices in the user's application-support directory. A WebAuthn assertion supplies the PRF result for key derivation. Enrollment requires a second assertion to decrypt the staged vault. **Reset saved connections** removes the encrypted vault and its managed temporary copies. The databases remain at their existing locations.

An explicit `--db PATH` opens a local SQLite file for a CLI session. Tests can use a private temporary file or an in-memory store.

## Tables

| Table | Key columns | Purpose |
| --- | --- | --- |
| `students` | `student_id`, `name` | Original submission identities used by grade records |
| `student_profiles` | Student ID, first and last name, display name, email | Imported profile shared across class memberships |
| `homeworks` | `id`, `title`, `display_title`, `description`, `total_points`, `spec`, `is_deleted` | Full rubric, optional gradebook display name, and soft-delete flag. Existing gradebooks gain these columns on open with all records active. |
| `workspace_specs` | Workspace directory, homework ID | Associates a rubric created in the app with its launch folder for the spec picker |
| `questions` | `id`, `homework_id`, `index`, `title`, `possible_score` | Top-level questions, unique by homework and zero-based rubric position |
| `graded_questions` | `id`, `student_id`, `question_id`, `score`, `feedback`, `graded_at` | One score and feedback entry per student and question |
| `homework_feedback` | `id`, `homework_id`, `student_id`, `feedback` | Overall feedback, unique per student and homework |
| `contracts` | `id`, `graded_question_id`, `address`, `abi` | Contract records retained for compatibility with existing gradebooks |
| `usage` | `id`, `homework_id`, `student_id`, token counts, `total_cost_usd`, `model` | Usage for the saved run, unique per student and homework |
| `group_submission_members` | Homework ID, student ID, submission key, filename, group name, evidence | Links each member to the shared hand-in before or after grading and records how the agent identified them. One credited member holds usage for the shared turn. |
| `classes`, `class_members` | Class ID, member position, official name and optional student ID | Reusable CSV rosters in import order |
| `class_student_overrides` | Class ID, member position, optional name and email fields | Class-specific edits, with unset fields inherited from the directory |
| `deleted_enrollments` | Class ID, member position, removal time | Restorable class removals that preserve the shared student and saved grades |
| `group_display_names` | Homework ID, submission key, display name | Instructor names that survive member identification and regrading |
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
