---
slug: guides/models
title: Grading Models & CLI
description: Selecting a Codex grading model in the terminal, with CLI flags, or through the environment
---

# Grading Models & CLI

Install the Codex CLI and sign in with `codex login` before grading. The
grader uses the model catalog returned by the installed Codex app-server.

## Available models

From the repository root, run `go run . --list-models` to print the available
model IDs and names. Use `--codex PATH` to select a specific Codex executable
instead of the default `codex` on your path.

## Selecting a model

Open a class and homework, then choose **Grade submissions** to open the
interactive model picker. Select a model or choose **Use configured default**
to let Codex select the model. Pass
`--model` (or `-m`) or set `GRADING_MODEL` to skip the picker.

```sh
# Replace MODEL_ID with an ID printed by --list-models.
go run . --model MODEL_ID
GRADING_MODEL=MODEL_ID go run .

# Use the default model from Codex configuration.
go run . --model codex
```

Replace any legacy Claude or OpenRouter alias with a Codex model ID or remove
the setting to restore the picker.

## Relevant environment variables

| Variable | Used for |
| --- | --- |
| `GRADING_MODEL` | Preset model ID or `codex` for the configured default. The `--model` flag takes precedence. |
| `TURSO_DATABASE_URL`, `TURSO_AUTH_TOKEN` | Database connection (see [Database Schema](../architecture/database.md)) |

The app loads `.env` from the launch directory. Exported environment variables
take precedence over values in that file.
