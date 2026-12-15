---
slug: api/mcp-tools
title: Gradebook MCP and Codex Tools
description: Reference for the local gradebook MCP server and Codex grading tools
---

# Gradebook MCP and Codex Tools

## Gradebook MCP

Open **Admin → Grading and MCP settings** to enable the server, set the port, and copy the connection URL. The server is disabled by default. Grader stores the enabled setting and port in `.grader-mcp.json` in the launch directory. If a new port is in use, the current listener stays active.

Use a local MCP client with the Streamable HTTP URL shown on screen. This `mcpServers` configuration uses the default port.

```json
{
  "mcpServers": {
    "grader": {
      "type": "http",
      "url": "http://127.0.0.1:8765/mcp"
    }
  }
}
```

The listener accepts connections on `127.0.0.1` while Grader runs. It gives local clients access to the currently open gradebook, including student grades and feedback. Use it with clients you trust.

| Tools | Behavior |
| --- | --- |
| `list_classes`, `get_class` | List offerings and read a class roster by `classId`. |
| `create_class`, `update_class`, `import_class_roster` | Manage offering details and add or refresh roster entries. Student IDs are strings. |
| `delete_class` | Move a class and its homework to the Recycle Bin. |
| `list_homeworks`, `get_homework` | Find homework by class and read its full rubric, including the answer key. |
| `create_homework`, `update_homework` | Save a complete rubric using the [homework spec format](../guides/homework-spec.md). Updates follow the grader's rules for protecting saved marks. |
| `rename_homework`, `delete_homework` | Change the gradebook display name or move a homework to the Recycle Bin. |
| `list_recycle_bin`, `restore_recycled_item` | List deleted items and restore by kind and ID. |
| `get_homework_grades` | Read scores, completion, overall feedback, question feedback, and submission annotation notes for an assignment. |
| `add_submission_file` | Append a file to one student's individual homework submission. Send `classId`, `homeworkId`, `studentId`, `filename`, and `data` containing the original bytes as standard base64 (up to 4 MiB decoded). Call once per file. An identical retry returns `added: false`. Saved grades stay linked to the files originally graded. |

Use `list_homeworks` to find the `classId` and `homeworkId` pair. A portable homework ID can appear in multiple offerings. Use `classId: 0` for homework in the legacy workspace. This example requests one student's grade.

```json
{"classId": 3, "homeworkId": "hw2", "studentId": "0017"}
```

Omit `studentId` to retrieve the assignment's saved grades, including partial records. The `score` includes the signed `adjustment` after scaling to the homework's `totalPoints`. An optional `adjustmentReason` explains the change. Individual question scores are returned in the rubric's original points. The tool returns 50 students per call by default. To continue, send the returned `nextOffset` as `offset` with the same filters. You can set `limit` up to 100.

## Tools available during grading

AI Grader registers dynamic tools with Codex app-server for the current grading
turn. The tools let Codex inspect public GitHub submissions and run optional
code checks. Codex returns question scores and feedback as structured JSON.
The grader validates the result and saves it with the turn's usage.

For either deletion tool, ask the user to confirm and call the tool without a token. Ask the user to confirm again, then repeat the call with the returned `confirmation` token. The second call moves the item to the Recycle Bin.

## `read_submission_repository`

This tool is available when the submission contains a GitHub repository link.
It lists directories and reads text files from the public repositories linked
in that submission.

| Argument | Value |
| --- | --- |
| `repository` | Linked GitHub repository in `owner/name` form. |
| `path` | Path relative to the repository root. An empty string lists the root directory. |
| `ref` | Optional branch, tag, or commit. GitHub uses the default branch when omitted. |

Include private repository source in the submission archive.

To use the higher authenticated API quota, open **Settings → GitHub → Connect
GitHub** in the Mac app or browser. Open GitHub, enter the displayed code, and
authorize AI Grader. Both clients of the same local grading service use the
connection saved in the encrypted connections vault.

AI Grader uses its registered GitHub OAuth app by default. To use a different
OAuth app, enable Device Flow on that app and set its public Client ID as
`GRADER_GITHUB_CLIENT_ID` in the grader's build or launch environment. The
service requests public-repository access and refreshes expiring credentials
locally. It gives the offline grader the Git pack for the selected commit.
An optional `GRADER_GITHUB_TOKEN` in the launch
environment remains available for unattended use with a dedicated fine-grained
token restricted to **Public Repositories**.

When GitHub's quota is exhausted, the grader reports the retry time and pauses
GitHub API reads until then. Retry affected grades after that time if they need
repository evidence.

## Attempt tools

Enable execution under **Admin → Containers** and select the grading image. The scheduler gives each attempt its own non-root, offline container. Both the private grading MCP server and the Codex turn bind their tools to that attempt. The workspace stays available across its tool calls and expires when grading finishes or is canceled.

| Tool | Inputs and behavior |
| --- | --- |
| `run_grading_code` | Supply `language`, `code` (up to 256 KiB), and optional `cwd`. Languages are `python`, `javascript`, `typescript`, `bun`, `go`, `c`, `cpp`, and `solidity`. Solidity checks use JavaScript with solc, ethers, and Ganache. Compile for the Shanghai EVM when using Ganache's Shanghai chain. |
| `clone_submission_repository` | Supply a linked public GitHub `repository`, selected `ref`, and new relative `path`. Use `HEAD` for the default branch. The service allows up to five minutes to download a shallow Git pack of up to 256 MiB, within a seven-minute window for the full operation. For larger packs, use `read_submission_repository` to inspect individual files. |
| `list_grading_files` | List a directory by `path`. Continue with `after` when the response has another page. |
| `read_grading_file` | Read text at `path`. Pass `nextOffset` as `offset` to continue. |
| `write_grading_file` | Create or replace `path` with `content`. |
| `edit_grading_file` | Replace one exact occurrence of `old` with `new` at `path`. |
| `delete_grading_file` | Delete a file or directory at a relative workspace `path`. |
| `install_grading_dependencies` | Supply the relative project `cwd` and `manager`. For `npm` (the default), Grader verifies package-lock v2/v3 tarballs by SHA-512 and runs `npm ci` offline with scripts disabled. For `pip`, pin the dependencies and their transitive dependencies in requirements.txt. Grader selects compatible PyPI wheels, checks SHA-256 and installs offline. For `go`, Grader stages public Go proxy artifacts from go.sum, then runs `go mod download` and `go mod verify` offline. |
| `execute_grading_command` | Supply an `argv` array and optional relative `cwd`. Output and exit status appear in the attempt log. |

A retry or another student receives a fresh container. Teachers can replay retained attempt logs after restarting the app or switching gradebooks.
