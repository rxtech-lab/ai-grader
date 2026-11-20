# AI Grader

AI Grader is a Go terminal application for grading homework with Codex, reviewing individual scores, exporting gradebooks, and inspecting model usage. Bubble Tea handles navigation and keyboard input.

## Run

Install Go 1.25 or later and run the following from the repository root.

```sh
go build -o grader .
./grader
```

For grading, install the Codex CLI and sign in with `codex login`. The grader starts `codex app-server` over stdio when you choose a model or grade a submission. For PDFs, install Poppler so `pdftoppm` is on your path. View, Export, and Usage work independently of Codex. The former `bun start` and `bun run index.ts` commands also launch the Go app.

| Option | Behavior |
| --- | --- |
| `--list-models` | Print the models reported by the installed Codex app-server and exit. |
| `--model ID`, `-m ID` | Skip the model picker. `--model codex` selects the configured Codex default. |
| `--codex PATH` | Select a specific Codex CLI executable. |
| `--db PATH_OR_URL` | Open a local SQLite file or a Turso database. Defaults to `TURSO_DATABASE_URL`, then `grader.db`. |
| `--run-code` | Give the grading agent access to the Docker code runner. |

The app reads `.env` in the launch directory. Command-line options override the environment, including `GRADING_MODEL`. When migrating a Claude or OpenRouter model alias, replace it with a Codex model ID or remove it to use the picker. Supply a Turso token through `TURSO_AUTH_TOKEN`. Existing SQLite and Turso gradebooks use the same tables and can be opened in place.

## Grade an assignment

Choose **Grade**, select a model, then enter a YAML or JSON rubric. Each top-level question receives one score. The final score is the sum of awarded points divided by the sum of possible points, scaled to the homework's `totalPoints`. The rubric also supports answer keys, options, and nested questions. [Rubric schema](homework_schema.json)

```yaml
id: arithmetic
title: Arithmetic quiz
description: Grade each response against the answer key.
totalPoints: 10
questions:
  - title: Addition
    description: What is 2 plus 2?
    answer: "4"
    totalPoints: 1
```

Enter a submissions directory to find PDFs recursively, a glob such as `./submissions/**/*.zip`, or a single file. Name each hand-in `Name_StudentID.ext`. An optional underscore suffix after the ID is accepted. PDFs retain their page order and diagrams. Text, source files, PNG, JPEG, WebP, ZIP, and tar archives are also supported.

Press **Y** to grade, **N** to skip, or **Shift+Tab** to toggle automatic grading. Auto mode skips completed students, including those awarded zero. **Esc** cancels a grade in progress. Each successful turn saves the question scores, feedback, and usage together. A failed or canceled regrade preserves the previous result.

For repository submissions, the agent can list directories and read source from public GitHub repositories linked in the hand-in. Include private source in a submission archive. To enable execution checks, prepare the images for the languages you grade, then launch with `--run-code`.

```sh
docker pull python:3.13-slim                 # Python
docker pull node:24-slim                    # JavaScript and TypeScript
docker build -t ai-grader-solidity:local runners/solidity
./grader --run-code
```

Checks run in disposable containers with resource limits, a read-only root filesystem, and networking disabled. The Solidity image includes solc, ethers, and an in-memory Ganache chain. The default mode reviews code statically.

## Review, export, and usage

- **View** opens a homework and its students. Press **/** to search by name or ID. Open a question and press **E** to edit its score, then confirm the change.
- **Export** previews completed students or the full roster and writes CSV or Excel. Both formats include question scores, maximums, totals, and the scaled final score.
- **Usage** shows token counts by homework and student. Codex reports tokens. Cost figures come from providers that supplied a dollar amount.

## Development

```sh
go test ./...
go vet ./...
```

With the three runner images installed, `GRADER_TEST_DOCKER=1 go test -count=1 ./internal/runner` also exercises all four languages.

The Bubble Tea screens depend on `agent.Provider`, which accepts a context, grading request, and progress callback and returns a validated grading result. To add a backend, implement this interface and supply it in `main.go`. Implement the optional `agent.ModelCatalog` interface to populate the model picker. Codex protocol messages and subprocess management stay inside the adapter.
