# Native grading workflows

Both desktop clients launch the bundled service. The browser, SwiftUI and WinUI clients use the same HTTP contract. A gradebook generation guards requests across database changes. A homework generation identifies the current submission queue.

| Workflow | Service operations | Observable result |
| --- | --- | --- |
| Setup, switch and recover | passkey/session, handoff, complete, cancel; database, probe, activate, import, reset | The browser verifies the passkey. A tested connection activates only after confirmation. A failed switch preserves the previous gradebook. |
| Classes and roster | classes, classes/{id}/roster, students, history, impact | IDs retain leading zeroes. Import updates membership and a saved edit appears in the directory. |
| Homework and rubric | homeworks/import, rubric, name, source, source/confirm | The class owns the rubric. Imported files appear against their matched student or group. Earlier attempts open read-only. |
| Grade and regrade | grade, cancel, events, score | Active turn grades supplement saved grades. Only a group row receives live group grades. A fresh subscription replaces its queue from the snapshot. |
| Review | homework rows, records, files, annotation | Preserve service order. To grade requires a queue and incomplete record. Issues includes failed jobs and partially graded records. Selected rows stay pinned while editing. |
| Document review | files/{id}, text, pdf, annotation | A passage uses its UTF-16 offset and quote. A page mark uses top-left bounds on the displayed crop box. Saved marks and comments appear in the annotated PDF. |
| Exports | homework/export, export/report, export/chat, export/saved, export/write, export/downloads | CSV and XLSX contain the saved scores. A chat plan previews the roster or grade rows before writing a report. |
| Assistant and administration | chat, settings, mcp, containers and attempt logs, recycle-bin | Stream the response, inspect job logs, change settings and restore archived records. |
| Release and restart | build, grading-active, desktop/prepare-relaunch | Release notes are available offline. The service fences new work before Sparkle relaunches. |

The disposable browser fixture in `scripts/test-review.cjs` creates class 1 and homework `proof` under a path containing spaces and Chinese characters. Ada (001) and Cam (003) await grading. Bo (002) receives 10/10 and a two-point deduction on the first “answer” after an emoji and newline. The comment is “Explain this step.” The graded-only CSV must contain `002,Bo Beta,8,10,8,10,8`.


## Installed acceptance checks

On macOS, run `scripts/test-packaged-assets.py` with Python 3 and the app bundle path. Run `scripts/test-packaged-passkey.sh "dist/AI Grader.app"` from an account with Accessibility and Automation access for the test runner. The integration test needs Bun, a Playwright installation, and Chrome with virtual CTAP2 support. Set `PLAYWRIGHT_MODULE` when Playwright is installed outside the checkout. Set `GRADER_PREVIOUS_APP` to the previous bundle to populate a gradebook through that installation before opening the new app.

On Windows, install the test-signed MSIX and run `./scripts/test-packaged-passkey.ps1` in a Developer PowerShell session. The test builds a second package with the same prototype signing certificate, seeds the installed app, and upgrades that installation. Use a disposable Windows account for this check. The verification package contains a service that can simulate process loss at a transaction boundary.

The Windows suite sends keyboard and mouse input through the OS. The verification package reads the focused WinUI text box’s selection, the window’s effective scale, theme, and high-contrast state after each relevant interaction.

Set `GRADER_TEST_NATIVE_FILES=1` to export through the system Save dialog. With `GRADER_TEST_DISCOVERY=1`, it also imports the illustrated DOCX and rotated PDF through the native submission dialog using a path with spaces and Chinese characters.

Both suites open a browser handoff, use a virtual passkey with PRF, and send actual desktop accessibility and keyboard input. A local grading provider controls when each job supplies its score. Set `GRADER_TEST_HANDOFF_EXPIRY=1` to wait through the handoff lifetime and `GRADER_TEST_DISCOVERY=1` to exercise installed grading tools, Office conversion and annotated PDF downloads. On a disposable Windows desktop, `GRADER_TEST_WINDOWS_DISPLAY=1` also exercises system scaling and appearance settings. The test records the display scale Windows actually applied.

On macOS, `GRADER_TEST_SPARKLE=1` serves an update for the disposable app from a loopback feed signed with a temporary key. It checks that Sparkle defers installation during an active job, replaces the app after the score is saved, and reopens the same gradebook. The hosted appearance check runs this update in light appearance and repeats keyboard grading in dark appearance.
