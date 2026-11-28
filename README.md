# AI Grader

AI Grader is a local desktop web app for grading homework with Codex. Grade many submissions in parallel, review scores beside each PDF, adjust marks and deductions, chat with a local agent, and export gradebooks. A single Go binary serves the API and the bundled React interface on `127.0.0.1`.

## Run

Install Go 1.25 or later and Node.js 20 or later, then run the following from the repository root.

```sh
make build      # builds the Vite UI and embeds it in ./grader
./grader        # opens http://127.0.0.1:7420 in your browser
```

For grading, install the Codex CLI and sign in with `codex login`. The grader uses `codex app-server` over stdio. The assistant and export chat can also use the signed-in Claude Code CLI. For PDFs, install Poppler so `pdftoppm` and `pdfinfo` are on your path. Grade review, manual exports, and usage work without Codex. If Poppler cannot read a PDF's page catalog, the grader can use a local Node.js or Bun installation to recover a temporary copy for grading and review.

| Option | Behavior |
| --- | --- |
| `--addr HOST:PORT` | Loopback address for the web interface. Defaults to `127.0.0.1:7420`. |
| `--no-open` | Do not open the browser on startup. |
| `--concurrency N` | Submissions graded in parallel. Defaults to the saved setting, or 3. |
| `--model ID`, `-m ID` | Grading model. Defaults to the saved setting or the Codex default. |
| `--list-models` | Print the models reported by the installed Codex app-server and exit. |
| `--codex PATH` | Select a specific Codex CLI executable. |
| `--db PATH_OR_URL` | Open a local SQLite file or a Turso database. Defaults to `TURSO_DATABASE_URL`, then `grader.db`. |
| `--run-code` | Give the grading agent access to the Docker code runner. |

The app reads `.env` in the launch directory. Command-line options override the environment, including `GRADING_MODEL`. Supply a Turso token through `TURSO_AUTH_TOKEN`. Existing SQLite and Turso gradebooks open in place. Settings chosen in the app (model, parallel grading, and the submissions folder for each homework) are saved to `.grader-web.json` in the launch directory.

### Choosing local files

Browsers cannot reveal real file paths, so every **Choose…** button opens the grader's own file browser, served by the local Go process. Type a path, jump to the workspace or home folder, or browse. Rosters, rubrics, submissions, group references, and export destinations all use it.

## Grade an assignment

1. On **Classes**, choose **New class**, enter the name, course number, term, and year, and optionally import a roster CSV.
2. Open the class and choose **New homework** to write a rubric, or **Import rubric** to load YAML or JSON. [Rubric schema](homework_schema.json)
3. Open the homework and select **Choose submissions**. Pick a folder (searched recursively), an archive, or a single file. Name each upload `Name_StudentID.ext` or `Name_StudentID_suffix.ext`; files with the same student ID are graded together. Canvas late uploads such as `Lee_LATE_0017_42_homework.pdf` belong to student `0017`.
4. If a hand-in could belong to more than one roster student, a dialog asks you to choose the official student or keep the recorded name.
5. Choose **Grade ungraded**. Submissions run in parallel, up to the number shown on the **parallel** button. Select students with the checkboxes to regrade just those, use the play button on a row to grade one, or **Stop all** to cancel. Individual question grades are saved as they arrive.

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

The homework workspace has three panes: the student list with live status, the submission viewer, and the **Grades** and **Activity** tabs. The activity tab streams the agent's reasoning summaries, comments, marks, and scores for the selected hand-in. Use **↑/↓** to move between students.

Each top-level question receives one score. The final score is the sum of awarded points divided by the sum of possible points, scaled to the homework's `totalPoints`.

### Review scores and PDF marks

The submission viewer has zoom controls for PDFs, Office documents, Markdown, and plain text. Install [LibreOffice](https://www.libreoffice.org/download/download-libreoffice/) alongside Poppler to preview Office pages with their layout, images, and tables. Markdown previews render headings, lists, tables, and code blocks. Use **Open original** to open the source file.

The grader highlights each question and subpart it can locate in a PDF. Hover over a mark to see its comment; select it, or the pencil beside it in **Grades**, to edit it.

- **Edit score** changes a question's score. PDF mark deductions stay as they are.
- **Edit PDF mark** changes a mark's page, part, comment, and **points deducted**. By default the deduction changes on its own and the question keeps its score. Turn on **Also apply the change to the question score** to move the score by the difference.
- **Mark** in the viewer toolbar lets you drag a box on a page to add a mark to a graded question. **Add mark** in a question card adds a page-level mark.
- **Download annotated PDF** saves a copy with native highlights and comments.

For repository submissions, the agent can list directories and read source from public GitHub repositories linked in the hand-in. To enable execution checks, prepare the images for the languages you grade, then launch with `--run-code`.

```sh
docker pull python:3.13-slim                 # Python
docker pull node:24-slim                    # JavaScript and TypeScript
docker build -t ai-grader-solidity:local runners/solidity
./grader --run-code
```

Checks run in disposable containers with resource limits, a read-only root filesystem, and networking disabled.

## Group homework

Turn on **Group work** in the rubric editor, or set `groupWork: true` in YAML. In **Choose submissions**, optionally add a group membership reference: a file or HTTPS download such as a team CSV. Codex reads the shared hand-in and reference in one turn, and each identified member receives their own scores and feedback, including members who never uploaded. The grade panel shows the membership evidence. If the group is unclear, the error explains what needs clarification; change the reference and grade again.

## Classes and students

Open a class and use the menu to **Edit class**, **Import roster CSV**, or **Delete class**. A roster CSV can contain **Student ID**, **First Name**, **Last Name**, and **Email**. Student IDs are read as text, so `0017` stays `0017`. The **Students** tab lists the class roster; the **Students** destination lists every student. Open a student for their grade history across offerings, edit their profile, or delete them after reviewing the affected classes and grades.

## Export, usage, and chat

- **Export** in a homework writes one row per student with a column for each question, as CSV or Excel. **Export grades** in a class writes its full grade report. The **Grades** tab previews it.
- **Export** in the navigation rail opens export chat. Ask for, say, the `2027 Fall MSBD5016` grades with `HW2` normalized to a maximum of `10`, refine the draft, preview every row, then export or save the recipe. The agent only sees class and homework metadata. [Exporting grades](docs/guides/exporting-grades.md)
- The floating **Open assistant** button in the lower-right corner opens chat over the current page. In a class or homework, the assistant uses that offering as context for gradebook lookups. Drag the resize handle in the chat’s upper-left corner to adjust the window. Choose the agent and model inside the message field in Assistant or Export.
- **Model usage** in a homework's menu shows token counts and cost per student.
- Homework recorded before classes existed appears under **Legacy homework** on **Classes**.

## Gradebook MCP

Open **Settings** (gear icon) to enable the Gradebook MCP server, change its port, and copy the URL. The default port is `8765`. Connect a local MCP client using Streamable HTTP at `http://127.0.0.1:8765/mcp`. [Gradebook MCP tools](docs/api/mcp-tools.md#gradebook-mcp)

## Development

```sh
make dev        # Go API on :7420 and the Vite dev server with hot reload on :5173
go test ./...
go vet ./...
```

The UI lives in `ui/` (Vite, React, Material UI, Motion) and is embedded from `ui/dist` by `ui/embed.go`. Without a build, the binary serves a placeholder page. The HTTP API is in `internal/web`; it accepts only loopback hosts and same-origin requests.

The web server depends on `agent.Provider`, which accepts a context, grading request, and progress callback and returns a validated grading result. Optional interfaces add the model catalog (`agent.ModelCatalog`), export chat (`agent.ExportPlanner`), and the assistant (`agent.Chatter`). Codex protocol messages and subprocess management stay inside `internal/agent`.

With the three runner images installed, `GRADER_TEST_DOCKER=1 go test -count=1 ./internal/runner` also exercises all four languages.
