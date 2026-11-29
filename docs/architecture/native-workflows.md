# Native grading workflows

Both desktop clients launch the bundled service. The browser, SwiftUI and WinUI clients use the same HTTP contract. A gradebook generation guards requests across database changes. A homework generation identifies the current submission queue.

| Workflow | Service operations | Observable result |
| --- | --- | --- |
| Setup, switch and recover | passkey/session, handoff, complete, cancel; database, probe, activate, import, reset | The browser verifies the passkey. A tested connection activates only after confirmation. A failed switch preserves the previous gradebook. |
| Classes and roster | classes, classes/{id}/roster, students, history, impact | IDs retain leading zeroes. Import updates membership and a saved edit appears in the directory. |
| Homework and rubric | homeworks/import, rubric, name, source, source/confirm | The class owns the rubric. Imported files appear against their matched student or group. |
| Grade and regrade | grade, cancel, events, score | Active turn grades supplement saved grades. Only a group row receives live group grades. A fresh subscription replaces its queue from the snapshot. |
| Review | homework rows, records, files, annotation | Preserve service order. To grade requires a queue and incomplete record. Issues includes failed jobs and partially graded records. Selected rows stay pinned while editing. |
| Document review | files/{id}, text, pdf, annotation | A passage uses its UTF-16 offset and quote. A page mark uses top-left bounds on the displayed crop box. Saved marks and comments appear in the annotated PDF. |
| Exports | homework/export, export/report, export/chat, export/saved, export/downloads | CSV and XLSX contain the saved scores. A chat plan can be reviewed before writing a report. |
| Assistant and administration | chat, settings, mcp, containers and attempt logs, recycle-bin | Stream the response, inspect job logs, change settings and restore archived records. |
| Release and restart | build, grading-active, desktop/prepare-relaunch | Release notes are available offline. The service fences new work before Sparkle relaunches. |

The disposable browser fixture in `scripts/test-review.cjs` creates class 1 and homework `proof` under a path containing spaces and Chinese characters. Ada (001) and Cam (003) await grading. Bo (002) receives 10/10 and a two-point deduction on the first “answer” after an emoji and newline. The comment is “Explain this step.” The graded-only CSV must contain `002,Bo Beta,8,10,8,10,8`.
