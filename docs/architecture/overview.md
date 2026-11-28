---
slug: architecture/overview
title: Architecture Overview
description: High-level design of ai-grader, an AI-powered homework grading web app
---

# Architecture Overview

`ai-grader` is a local web application for grading homework with Codex. An
instructor supplies a YAML or JSON rubric and selects submissions. The app
presents each submission as evidence to Codex and saves scores, feedback, and
usage. Instructors can review scores, edit them, and export gradebooks.

A Go binary serves a JSON API and an embedded React interface on loopback.
Submissions are graded in parallel. The grading adapter talks to
the local Codex app-server over standard input and output. Grades are stored
in a local SQLite file or a Turso database.

## Major subsystems

| Area | Location | Responsibility |
| --- | --- | --- |
| CLI | `main.go` | Reads flags and environment variables, opens the grade database, and starts the web server |
| Web API | `internal/web/` | Serves the UI and JSON API, runs the parallel grading queue, streams live progress over server-sent events, and provides the local file picker |
| UI | `ui/` | Vite, React, and Material UI interface embedded in the binary |
| Submission files | `internal/viewer/` | Lists hand-in files and archive members and renders PDF pages for review |
| Input | `internal/input/`, `internal/agent/input.go` | Reads rubrics, finds submissions, and prepares text and image inputs for Codex |
| Grading | `internal/agent/` | Defines the provider interface, queries models, manages Codex turns, and validates structured grades |
| Repository reader | `internal/repository/` | Lists directories and reads files from public GitHub repositories linked in a submission |
| Code checks | `internal/runner/`, `runners/solidity/` | Runs optional checks in Docker for Python, JavaScript, TypeScript, and Solidity |
| Persistence | `internal/storage/` | Prepares a homework and its roster, saves results, and reads grade records from SQLite or Turso |
| Domain types | `internal/grader/types.go` | Defines homework, questions, submissions, grades, and token usage |
| Export | `internal/export/` | Writes CSV and Excel gradebooks |

## High-level flow

1. The instructor opens a class by course number, term, and year, opens
   a homework, and chooses its submissions. The Codex model comes from
   Settings, a flag, or `GRADING_MODEL`.
2. The app reads the class rubric and discovers uploads from a directory,
   a glob, or a single file. It groups uploads by student ID and
   prepares rows for top-level questions.
3. Up to the configured number of submissions run at once. For each, Codex receives the rubric and submission
   evidence. Depending on the inputs and configuration, it can inspect
   linked public repositories or run code checks in Docker.
4. The browser shows each turn's progress live. The app validates the complete
   result and saves all question grades, overall feedback, and usage together.
5. The instructor can resume grading, view class and student grade history,
   and export a CSV or Excel gradebook. Export chat can save report rules,
   including score normalization, for reuse with the gradebook.

See [Grading Pipeline](grading-pipeline.md) for the Codex turn and scoring
flow, [Database Schema](database.md) for the data model, and
[Homework Specification](../guides/homework-spec.md) for the rubric format.
