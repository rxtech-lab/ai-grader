# AI Grader

AI Grader has a React browser interface, a SwiftUI app for macOS, and a WinUI 3 app for Windows. Each desktop app starts a private loopback Go service. All three clients use that service to grade submissions, save marks and deductions, and export gradebooks.

## Run

Install Go 1.26 or later and Node.js 24 or later, then run the following from the repository root.

```sh
make build      # builds the Vite UI and embeds it in ./grader
./grader        # opens http://localhost:7420 in your browser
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
| `--db PATH` | Use a local SQLite file for this CLI session. |
| `--build-info` | Print version, commit, channel, build number and bundled release notes. |
| `--data-dir PATH` | Use a separate private application-support directory. |
| `--run-code` | Give the grading agent access to the container code runner (Docker or Apple container). |

Choose **Local SQLite**, **Turso**, or **PostgreSQL** in the first-launch dialog. **Test connection** inspects the destination. **Save and use** requests a PRF-capable passkey and verifies that it can reopen the encrypted vault. Confirm creation if the destination is empty. Use **Admin → Database** to switch gradebooks or replace credentials. Each connection opens its own classes, homework and grades.

On macOS the vault lives in `~/Library/Application Support/AI Grader`. The desktop app completes passkey verification through your system browser. Browser clients use `localhost` on the service’s actual port. If you lose the passkey, **Reset saved connections** deletes the vault. Enter the original connection details to reopen your existing grades. **Import legacy connection** reads recognized database fields on request. After a verified save, remove those fields from the plaintext file shown in the dialog.

With Xcode installed, run `make run-desktop` from the repository root to build and open `dist/AI Grader.app`. If AI Grader is already open, quit it before running the command to load the new build. The desktop app and `./grader` share the default data directory, so quit the CLI service first if it is running. Use `make desktop` to build the app on its own.

Local macOS builds automatically record inspector scrolling. Open the app normally, scroll in **Grades** or **Activity**, then pause briefly. You can watch the summaries in Terminal with `tail`.

```sh
tail -f "$HOME/Library/Logs/AI Grader/inspector-scroll.log"
```

Each timestamped `[inspector-scroll] end` line summarizes a burst of scrolling. `maxInputDelayMs` measures the oldest wheel event at delivery. `maxMainGapMs` measures the longest interval between main-thread timer callbacks sampled at 60 Hz. The body counts show how often SwiftUI evaluated the inspector, questions, marks, and activity rows. `gradeLookup`, `reviewEvent`, and `pdfMarks` report call count and maximum duration in milliseconds for each operation.

The app keeps one previous 1 MiB log. Using `--data-dir PATH` puts the trace in `PATH/Logs/inspector-scroll.log`. On a release build, add `--debug-inspector-scroll` to enable the same capture.

On macOS, **Admin → Release Notes** opens the bundled notes offline. **AI Grader → About AI Grader** shows the application credits. **AI Grader → Check for Updates…** checks the signed Sparkle feed. Sparkle waits for active grading to finish before relaunching.

### Native desktop builds

| Platform | Build and test | Installation and data |
| --- | --- | --- |
| macOS 14 or later | Install Xcode, Go, Node.js and npm. Run `swift test --package-path macos` and `make desktop ARCHS='arm64 x86_64'`. | Open `dist/AI Grader.app`. The bundle ID, Sparkle trust key and application-support location are shared with the previous Mac app. |
| Windows x64 | Install Git for Windows, Go, Node.js, Python 3, PowerShell 7, .NET 8 SDK and Visual Studio 2022 with MSBuild and the Windows SDK. Run `dotnet test windows/AiGrader.Tests` and `./scripts/build-windows.ps1` from a Developer PowerShell prompt. | The script writes an MSIX and the test signer's public certificate to `dist/windows`. Trust that certificate in **Local Machine → Trusted People** on the test machine, then open the MSIX in App Installer. The app stores its private data in `%LOCALAPPDATA%\RxLab\AI Grader`. |

The desktop apps use system file pickers. Windows keeps the student queue in an overlay below 1,200 effective pixels and the Grades inspector in a right overlay below 840. On Mac, use **Option–Command–↓/↑** to move students from a score field and **Option–Command–I** to toggle Grades. On Windows use **Ctrl–Alt–↓/↑**, **Ctrl–G** for Grades and **Ctrl–F** to search. Return saves a score and keeps focus in its field.

Install LibreOffice for formatted Office previews, Poppler for page inspection and grading, and Node.js or Bun for annotated PDF export. Make Codex or Claude available to the graphical app's user account and sign in to the selected provider. The Windows package includes the .NET and Windows App SDK runtimes.

The vault remembers each saved gradebook’s submission folders. Grading model and concurrency settings use the workspace preferences file. Explicit `--db` sessions also use that file for submission folders.

### Choosing local files

Browsers cannot reveal real file paths, so every **Choose…** button opens the grader's own file browser, served by the local Go process. Type a path, jump to the workspace or home folder, or browse. Rosters, rubrics, submissions, group references, and export destinations all use it.

## Grade an assignment

1. On **Classes**, choose **New class**, enter the name, course number, term, and year, and optionally import a roster CSV.
2. Open the class and choose **New homework** to write a rubric, or **Import rubric** to load YAML or JSON. [Rubric schema](homework_schema.json)
3. Open the homework and select **Choose submissions**. Pick a folder (searched recursively), an archive, or a single file. Name each upload `Name_StudentID.ext` or `Name_StudentID_suffix.ext`. Files for a student are grouped together by attempt. Canvas uploads such as `Lee_LATE_0017_42_homework.pdf` belong to student `0017` and display a **Late** badge.
4. If a hand-in could belong to more than one roster student, a dialog asks you to choose the official student or keep the recorded name.
5. Choose **Grade ungraded**. Submissions run in parallel, up to the number shown on the **parallel** button. Select students with the checkboxes to regrade just those, use the play button on a row to grade one, or **Stop all** to cancel. Individual question grades are saved as they arrive.

To review multiple attempts for an individual assignment, put each attempt’s files in a numbered folder such as `attempt-1` or `attempt-2` inside the submissions folder. Grader opens and grades the highest-numbered attempt for each student. Use **Latest submission** above the preview to open the attempt picker. Earlier attempts are available for review. The picker shows local file modification times when available. Canvas bulk downloads include only the latest attempt, so earlier files must be downloaded separately. [Canvas instructor guide](https://community.instructure.com/en/instructure/kb/articles/660850-how-do-i-download-all-student-submissions-for-an-assignment-in-the-gradebook)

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

Each top-level question receives one score. Grader scales the sum of question scores to the homework's `totalPoints`, then applies any adjustment.

In **Grades → Adjust Points**, select one or more students with submissions, choose **Deduct** or **Bonus**, enter points and an optional reason, then apply. Each student has one adjustment per homework. Applying a new value replaces the old one. **Clear** removes it. Bonuses can exceed full marks and deductions stop at zero. Adjustments leave the rubric, question grades and completion status unchanged.

The assistant can also use `update_question_grade` to set a question score and `set_grade_adjustment` to set or clear adjustments. Try “Set Q2 to 7.5 for student 001” or “Deduct 2 final points from students 001 and 003 for late submission.”

### Review scores and PDF marks

The submission viewer has zoom controls for PDFs, Office documents, Markdown, and plain text. Install [LibreOffice](https://www.libreoffice.org/download/download-libreoffice/) alongside Poppler to preview Office pages with their layout, images, and tables. Markdown previews render headings, lists, tables, and code blocks. Use **Open original** to open the source file.

The grader highlights each question and subpart it can locate in a PDF. Hover over a mark to see its comment; select it, or the pencil beside it in **Grades**, to edit it.

- **Edit score** changes a question's score. PDF mark deductions stay as they are.
- **Edit PDF mark** changes a mark's page, part, comment, and **points deducted**. By default the deduction changes on its own and the question keeps its score. Turn on **Also apply the change to the question score** to move the score by the difference.
- **Mark** in the viewer toolbar lets you drag a box on a page to add a mark to a graded question. **Add mark** in a question card adds a page-level mark.
- **Download annotated PDF** saves a copy with native highlights and comments.

The agent can inspect public GitHub repositories linked in a submission. Enable execution under **Admin → Containers** to give each grading attempt a new offline workspace. Choose the runtime under **Settings → Container**: Docker, or [Apple container](https://github.com/apple/container) on Macs with Apple silicon. That pane shows the runtime version, can install Apple container in one click (it downloads Apple's latest signed, notarized installer from GitHub, checks it was signed by Apple's Developer ID team `UPBK2H6LZM`, and asks for your administrator password), can start the Apple container service, and lists the runtime's local images so you can pull, update, or remove them. Saving with execution enabled pulls the image if it is missing. A fresh release installation selects the matching release image by default. You can also pull it from a terminal with `docker pull ghcr.io/rxtech-lab/ai-grader/runner:<release-tag>`, using the tag shown in About. For local development, build an image with the following command.

```sh
docker build -t ai-grader-runner:local runners/solidity
# or, with Apple container:
container build -t ai-grader-runner:local runners/solidity
```

The image includes Git, Python, Go, Node.js, TypeScript, Bun, C, C++, solc, ethers, and Ganache. Open **Container log** beside the student to view command output and status. [Grading tools](docs/api/mcp-tools.md#attempt-tools)

## Group homework

Turn on **Group work** in the rubric editor, or set `groupWork: true` in YAML. In **Choose submissions** on the web or **Submission Files** on Mac, select the reports. You can add a team roster such as a CSV or spreadsheet, or a direct HTTPS download. Keep it separate from the class roster, which the agent uses to match identities.

Grader counts identical uploads once, even if teammates used different filenames. When several reports are queued for grading, it checks membership before combining distinct files. Only an exact team match joins the uploads. The agent reads the contribution evidence and returns separate scores and feedback for each student.

The database class roster supplies official names and IDs. A report may use a campus ID while the roster uses a Canvas ID. A unique full name can resolve an unfamiliar ID. Conflicting known IDs, ambiguous names and overlapping teams require review. A missing team number alone does not block grading.

**Grading Questions** opens when the agent needs help. Select the report, add roster names or explain the contribution evidence, then choose **Send and Retry**. To return later, use **Homework → Grading Questions** on Mac or the question count on the web. An identification question pauses scoring for its batch until the teams are resolved. Questions and answers belong to the current session.

To check a report before grading, select it and click **Identify Group Members** in the Grades panel. Use the same action in the **Homework** menu to check all reports that still need members. The agent checks each report against the optional team roster without assigning scores. Reports with known members or jobs already in progress are skipped.

You can also turn on **Identify groups with agent** when loading the reports. This can refresh an existing team if nobody has been scored. It skips hand-ins with any saved marks, including partial and zero scores.

Expand a group to select a student, view the shared report, and enter or edit individual question scores. This includes teammates who did not upload. Search by group, filename, student name or ID. **Unassigned** holds roster entries and records without a team. Grading pending work fills only missing scores. Explicitly regrading the shared hand-in replaces scores and feedback for the whole team. Exports still contain a row for each student.

## Classes and students

Open a class and use the menu to **Edit class**, **Import roster CSV**, or **Delete class**. A roster CSV can contain **Student ID**, **First Name**, **Last Name**, and **Email**. Student IDs are read as text, so `0017` stays `0017`. The **Students** tab lists the class roster; the **Students** destination lists every student. Open a student for their grade history across offerings, edit their profile, or delete them after reviewing the affected classes and grades.

## Export, usage, and chat

- **Export** in a homework writes one row per student with a column for each question, as CSV or Excel. **Export grades** in a class writes its full grade report. The **Grades** tab previews it.
- **Export** in the navigation rail opens export chat. Ask for, say, the `2027 Fall MSBD5016` grades with `HW2` normalized to a maximum of `10`, refine the draft, preview every row, then export or save the recipe. The agent only sees class and homework metadata. [Exporting grades](docs/guides/exporting-grades.md)
- The floating **Open assistant** button in the lower-right corner opens chat over the current page. In a class or homework, the assistant uses that offering as context for gradebook lookups. Drag the resize handle in the chat’s upper-left corner to adjust the window. Choose the agent and model inside the message field in Assistant or Export.
- Ask the assistant to update an existing rubric to save changes, or ask for a draft to review first. The assistant can revise grading criteria without changing recorded marks. It cannot edit the rubric while grading is queued or running, or save changes that would invalidate existing grades.
- For group homework, select a report and ask the Assistant to create or update its team. For example, “Use Teams.csv to add the missing students to Group 7.” The Assistant checks identities against the class roster and leaves scores intact. It cannot remove a student with saved marks or move someone from another group.
- To add a file to one student's submission, attach it in Assistant and ask to add it to the student's homework. Specify the class, homework and student when they are outside the current selection. The file is stored on this computer and can be used for grading, including ZIP and tar hand-ins within the Assistant attachment limit. Saved grades stay linked to their original files, and you can switch to the latest files in the submission viewer.
- Use the paperclip in Assistant or paste a full local file path at the start of a line to attach a CSV, Excel workbook, document, PDF or image. You can follow the path with instructions on the same line. Use quotes around the path if the filename is ambiguous. You can attach up to 10 files totaling 4 MiB per message. The selected agent receives the files for that turn. Chat history keeps filenames and replies. Attach the file again if a later request needs the original content.
- **Model usage** in a homework's menu shows token counts and cost per student.
- Homework recorded before classes existed appears under **Legacy homework** on **Classes**.

## Gradebook MCP

Open **Admin → Grading and MCP settings** (gear icon) to enable the Gradebook MCP server, change its port, and copy the URL. The default port is `8765`. Connect a local MCP client using Streamable HTTP at `http://127.0.0.1:8765/mcp`. [Gradebook MCP tools](docs/api/mcp-tools.md#gradebook-mcp)

## Development

```sh
make dev        # Go API and Vite hot reload at localhost:7420
go test ./...
go vet ./...
```

Run `make lint` to check Go, TypeScript, Windows, and Swift source against the 800-line file limit and each language's lint rules. You can also run `make lint-go`, `make lint-ts`, `make lint-win`, or `make lint-swift` individually. For TypeScript, install the root dependencies with `bun install --frozen-lockfile`. For Windows, run `dotnet tool restore` with the .NET 8 SDK. On Windows, use Git Bash and run `make lint-win PYTHON=python SHELL=bash`. Swift lint requires `swiftlint` on your `PATH`.

The browser UI lives in `web/` and is embedded from `web/dist` by `web/embed.go`. The native clients live in `macos/` and `windows/`. The HTTP API in `internal/web` accepts loopback hosts and same-origin requests. [Native workflow and grading fixtures](docs/architecture/native-workflows.md)

The web server depends on `agent.Provider`, which accepts a context, grading request, and progress callback and returns a validated grading result. Optional interfaces add the model catalog (`agent.ModelCatalog`), export chat (`agent.ExportPlanner`), and the assistant (`agent.Chatter`). Codex protocol messages and subprocess management stay inside `internal/agent`.

With the grading image built, `GRADER_TEST_DOCKER=1 go test -count=1 ./internal/runner` exercises the Docker lifecycle. Set `GRADER_TEST_PUBLIC_FETCH=1` to include public repository and package fetching.
