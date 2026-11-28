---
slug: guides/models
title: Grading Models & CLI
description: Selecting a Codex grading model in Settings, with CLI flags, or through the environment
---

# Grading Models & CLI

Install the Codex CLI and sign in with `codex login` before grading. The
grader uses the model catalog returned by the installed Codex app-server.

## Available models

From the repository root, run `go run . --list-models` to print the available
model IDs and names. Use `--codex PATH` to select a specific Codex executable
instead of the default `codex` on your path.

## Selecting a model

Open **Settings** (gear icon) and choose a model, or **Codex default** to let
Codex select it. The choice is saved in `.grader-web.json` and serves as the
default Codex model for grading and chat. Pass `--model` (or `-m`) or set
`GRADING_MODEL` to choose the model at launch. Settings also controls how many
submissions are graded in parallel (`--concurrency` at launch).

```sh
# Replace MODEL_ID with an ID printed by --list-models.
go run . --model MODEL_ID
GRADING_MODEL=MODEL_ID go run .

# Use the default model from Codex configuration.
go run . --model codex
```

Replace any legacy Claude or OpenRouter alias with a Codex model ID or remove
the setting to use the saved choice.

## Choosing an agent and model in chat

In **Assistant** or **Export**, open the agent and model menu beside the send
button. Choose a model under **Codex** or **Claude Code** for your next message.
Each chat remembers its selection for the browser tab. **Default** uses the
grading model for Codex or the CLI’s configured model for Claude Code.
Claude Code uses your local CLI sign-in. Use `--claude PATH` if its executable
is outside your path.

The floating **Open assistant** button opens chat on the current page. In a class
or homework, the conversation includes that offering as context. Drag the
upper-left resize handle, or focus it and use the arrow keys, to adjust the window.
The chat size is saved for the browser tab.

## Relevant environment variables

| Variable | Used for |
| --- | --- |
| `GRADING_MODEL` | Preset model ID or `codex` for the configured default. The `--model` flag takes precedence. |
| `TURSO_DATABASE_URL`, `TURSO_AUTH_TOKEN` | Database connection (see [Database Schema](../architecture/database.md)) |

The app loads `.env` from the launch directory. Exported environment variables
take precedence over values in that file.
