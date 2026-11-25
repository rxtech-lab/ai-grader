---
slug: architecture/overview
title: Architecture Overview
description: High-level design of ai-grader, an AI-powered homework grading TUI
---

# Architecture Overview

`ai-grader` is a Go terminal application for grading homework with Codex. An
instructor supplies a YAML or JSON rubric and selects submissions. The app
presents each submission as evidence to Codex and saves scores, feedback, and
usage. Instructors can review scores, edit them, and export gradebooks.

Bubble Tea handles terminal navigation and input. The grading adapter talks to
the local Codex app-server over standard input and output. Grades are stored
in a local SQLite file or a Turso database.

## Major subsystems

| Area | Location | Responsibility |
| --- | --- | --- |
| CLI | `main.go` | Reads flags and environment variables, opens the grade database, and starts the TUI |
| TUI | `internal/tui/` | Runs model selection, grading, score review, export, and usage screens |
| Input | `internal/input/`, `internal/agent/input.go` | Reads rubrics, finds submissions, and prepares text and image inputs for Codex |
| Grading | `internal/agent/` | Defines the provider interface, queries models, manages Codex turns, and validates structured grades |
| Repository reader | `internal/repository/` | Lists directories and reads files from public GitHub repositories linked in a submission |
| Code checks | `internal/runner/`, `runners/solidity/` | Runs optional checks in Docker for Python, JavaScript, TypeScript, and Solidity |
| Persistence | `internal/storage/` | Prepares a homework and its roster, saves results, and reads grade records from SQLite or Turso |
| Domain types | `internal/grader/types.go` | Defines homework, questions, submissions, grades, and token usage |
| Export | `internal/export/` | Writes CSV and Excel gradebooks |

## High-level flow

1. The instructor opens a class by course number, term, and year, selects
   a homework, and chooses **Grade submissions**. They select a Codex model
   or supply one through a flag or `GRADING_MODEL`.
2. The app reads the class rubric and discovers uploads from a directory,
   a glob, or a single file. It groups uploads by student ID and
   prepares rows for top-level questions.
3. For each selected submission, Codex receives the rubric and submission
   evidence. Depending on the inputs and configuration, it can inspect
   linked public repositories or run code checks in Docker.
4. The TUI shows progress during the turn. The app validates the complete
   result and saves all question grades, overall feedback, and usage together.
5. The instructor can resume grading, view class and student grade history,
   and export a CSV or Excel gradebook. Export chat can save report rules,
   including score normalization, for reuse with the gradebook.

See [Grading Pipeline](grading-pipeline.md) for the Codex turn and scoring
flow, [Database Schema](database.md) for the data model, and
[Homework Specification](../guides/homework-spec.md) for the rubric format.
