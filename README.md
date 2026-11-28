# AI Grader

AI Grader is a Go terminal application for grading homework with Codex, reviewing individual scores, exporting gradebooks, and inspecting model usage. Bubble Tea handles navigation and keyboard input.

## Run

Install Go 1.25 or later and run the following from the repository root.

```sh
go build -o grader .
./grader
```

For grading and export chat, install the Codex CLI and sign in with `codex login`. The grader uses `codex app-server` over stdio. For PDFs, install Poppler so `pdftoppm` is on your path. Grade review, manual exports, and usage work independently of Codex. The former `bun start` and `bun run index.ts` commands also launch the Go app.

If Poppler cannot read a PDF's page catalog, the grader can use a local Node.js or Bun installation to recover a temporary copy for grading and browser review.

| Option | Behavior |
| --- | --- |
| `--list-models` | Print the models reported by the installed Codex app-server and exit. |
| `--model ID`, `-m ID` | Skip the model picker. `--model codex` selects the configured Codex default. |
| `--codex PATH` | Select a specific Codex CLI executable. |
| `--db PATH_OR_URL` | Open a local SQLite file or a Turso database. Defaults to `TURSO_DATABASE_URL`, then `grader.db`. |
| `--run-code` | Give the grading agent access to the Docker code runner. |

The app reads `.env` in the launch directory. Command-line options override the environment, including `GRADING_MODEL`. When migrating a Claude or OpenRouter model alias, replace it with a Codex model ID or remove it to use the picker. Supply a Turso token through `TURSO_AUTH_TOKEN`. Existing SQLite and Turso gradebooks use the same tables and can be opened in place.

## Grade an assignment

The grader opens at **Classes**. Select a class by course number, term, and year, then press **Enter**. In its homework list, press **N** to start a rubric or **I** to import one from YAML or JSON. The rubric inherits the class offering. Select a homework and press **Enter** to choose **Grade submissions**, **View grades**, **Export grades**, or **Edit homework**.

Path fields show matching filenames and folders as you type. Use **↑/↓** to highlight a match and **Tab** to fill it. **Enter** opens a selected file or submits the path you typed.

Each top-level question receives one score. The final score is the sum of awarded points divided by the sum of possible points, scaled to the homework's `totalPoints`. The rubric also supports answer keys, options, and nested questions. [Rubric schema](homework_schema.json)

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

Enter a submissions directory to find hand-ins recursively, a glob such as `./submissions/**/*.zip`, or a single file. Name each upload `Name_StudentID.ext` or `Name_StudentID_suffix.ext`. Files with the same student ID appear together in the grading queue. For example, `Lee_0017_proposal.pdf` and `Lee_0017_homework.pdf` go into one grading turn and produce one gradebook row. PDFs retain their page order and diagrams. Text, source files, PNG, JPEG, WebP, ZIP, and tar archives are also supported.

Canvas late uploads such as `Lee_LATE_0017_42_homework.pdf` also belong to student `0017`. If an earlier run saved a grade under `LATE`, reopening the batch archives that grade when its roster match or recorded uploader name identifies a corrected late upload. Each student’s files can then be graded individually.

Press **Y** to grade, **N** to skip, or **Shift+Tab** to toggle automatic grading. Auto mode skips completed students, including those awarded zero. During grading, the activity pane follows new output. Use **↑/↓** or **PgUp/PgDn** to review earlier lines, **End** to resume following, or **Esc** to cancel. Individual question grades are saved as they arrive. Group grades are saved together after membership is resolved.

If grading fails, press **N** in the error dialog to skip that submission. Skipping resumes automatic grading if it was on. Press **Enter** to stay on the submission in manual mode.

Use **← / →** on the terminal’s grading prompt or saved result to move to the previous or next submission. Press **O** from the grading queue, live grading screen, or saved result to open the batch in your browser. The page follows the terminal’s current submission and streams question scores, feedback, and activity. Use the browser’s student picker or **← / →** to browse independently. **Follow TUI** returns to the active student and question.

The grader highlights each question and subpart it can locate in a PDF as it grades. Text highlights snap to the quoted words. For handwriting, calculations, and diagrams, the grader draws a box around the answer. Hover over or focus a mark to see its feedback, or tap it on a touchscreen. Both the terminal and web page show how many points a question lost and why. Use **Annotate PDF** or **Edit annotations** to adjust the marks. **Download annotated PDF** saves a copy with native highlights and comments.

For repository submissions, the agent can list directories and read source from public GitHub repositories linked in the hand-in. Include private source in a submission archive. To enable execution checks, prepare the images for the languages you grade, then launch with `--run-code`.

```sh
docker pull python:3.13-slim                 # Python
docker pull node:24-slim                    # JavaScript and TypeScript
docker build -t ai-grader-solidity:local runners/solidity
./grader --run-code
```

Checks run in disposable containers with resource limits, a read-only root filesystem, and networking disabled. The Solidity image includes solc, ethers, and an in-memory Ganache chain. The default mode reviews code statically.

## Group homework

In the homework spec editor, select **Group work** to turn it on and save, or set `groupWork: true` in the YAML rubric. Choose the class if you have a roster. At **Group membership reference**, press **Enter** to use the hand-in alone, or supply a separate file or direct HTTPS download such as a team CSV. A reference can cover several teams. Include a team name, upload filename, or submitter ID so the agent can match each hand-in to its members.

Select a shared PDF or ZIP, such as `Team Indigo.zip`, or a folder of hand-ins. Codex reads PDF pages, files inside the ZIP, and the optional reference in one grading turn. Each identified member receives their own scores and feedback, including members who never uploaded. The shared work earns the same credit unless the rubric and contribution evidence justify a difference. **View → Overall feedback** shows the membership evidence, and CSV and Excel include one row per graded member.

If the group is unclear, the grader shows what needs clarification before saving. Press **G** at the hand-in to change the reference and **Y** to retry.

## Class rosters

Press **N** on **Classes** and enter the class name, course number, term, and year. Choose **Create empty class** or **Import roster CSV**. In an existing class, press **E** to edit the class, **R** to import a roster, or **S** to open its students. A roster CSV can contain **Student ID**, **First Name**, **Last Name**, and **Email**. Student IDs are read as text, so `0017` stays `0017`. When the same ID is imported into multiple classes, the student has one profile and a membership in each class.

```csv
Student ID,First Name,Last Name,Email,Course Number,Term,Year
0017,Ada,Wong,ada@example.edu,MSBD5017,Fall,2027
0042,Sam,Chan,sam@example.edu,MSBD5017,Fall,2027
```

Choose Fall, Spring, Summer, or Winter when creating the class. The grader matches hand-ins by student ID and reuses confirmed matches within the same offering. When a match needs review, select the official name or keep the recorded name.

In the student directory, press **E** to edit the selected student’s profile or **D** to review a deletion. The confirmation shows the affected classes and graded homework records. Confirming deletes the student and their grades across classes.

## Review, export, and usage

- From **Classes**, press **S** to see a student’s grade history across offerings. In an open class, press **S** for its students, **V** for all its grades, or **X** to export its grade report as CSV or Excel.
- From a homework’s **View grades** action, press **O** to open the selected student’s saved grades in the browser. Use **Display total** to scale the summary for the current tab. In the terminal, press **/** to search by name or ID, or open a question and press **E** to edit its score. The **Export grades** action exports that homework with one row per student and columns for each question.
- From **Classes**, press **A** for export chat. For example, ask for the `2027 Fall MSBD5016` grades with `HW2` normalized to a maximum of `10`. Refine the draft in chat and save the export recipe for reuse. The normalization applies to the report. [Exporting grades](docs/guides/exporting-grades.md)
- If the gradebook contains homework without a class, press **L** on **Classes** to open the legacy workspace with its homework tools and **Usage** reports.

## Gradebook MCP

On the **Classes** screen, press **M** to open **MCP Settings**. Press **Enter** to enable or disable the server, **P** to edit the port, and **C** to copy the URL while the server is running. The default port is `8765`. Grader saves the settings in the launch directory and runs the server on `127.0.0.1` while the app is open.

Connect a local MCP client using Streamable HTTP at `http://127.0.0.1:8765/mcp`, or use the URL shown in settings. The tools manage classes, rosters, and homework rubrics, and read grades with overall feedback, question comments, and PDF annotation notes. [Gradebook MCP tools](docs/api/mcp-tools.md#gradebook-mcp)

## Development

```sh
go test ./...
go vet ./...
```

With the three runner images installed, `GRADER_TEST_DOCKER=1 go test -count=1 ./internal/runner` also exercises all four languages.

The Bubble Tea screens depend on `agent.Provider`, which accepts a context, grading request, and progress callback and returns a validated grading result. To add a backend, implement this interface and supply it in `main.go`. Implement the optional `agent.ModelCatalog` interface to populate the model picker. Codex protocol messages and subprocess management stay inside the adapter.
