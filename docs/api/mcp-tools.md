---
slug: api/mcp-tools
title: Gradebook MCP and Codex Tools
description: Reference for the local gradebook MCP server and Codex grading tools
---

# Gradebook MCP and Codex Tools

## Gradebook MCP

Open **Settings** (gear icon) to enable the server, set the port, and copy the connection URL. The server is disabled by default. Grader stores the enabled setting and port in `.grader-mcp.json` in the launch directory. If a new port is in use, the current listener stays active.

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

Use `list_homeworks` to find the `classId` and `homeworkId` pair. A portable homework ID can appear in multiple offerings. Use `classId: 0` for homework in the legacy workspace. This example requests one student's grade.

```json
{"classId": 3, "homeworkId": "hw2", "studentId": "0017"}
```

Omit `studentId` to retrieve the assignment's saved grades, including partial records. The `score` is scaled to the homework's `totalPoints`. Individual question scores are returned in the rubric's original points. The tool returns 50 students per call by default. To continue, send the returned `nextOffset` as `offset` with the same filters. You can set `limit` up to 100.

## Tools available during grading

AI Grader registers dynamic tools with Codex app-server for the current grading
turn. The tools let Codex inspect public GitHub submissions and run optional
code checks. Codex returns question scores and feedback as structured JSON.
The grader validates the result and saves it with the turn's usage.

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

## `run_grading_code`

Start the grader with `--run-code` to enable this tool. Each call runs a
self-contained snippet containing the relevant student code and a small check.
The tool returns captured output and whether the process succeeded.

| Argument | Value |
| --- | --- |
| `language` | `python`, `javascript`, `typescript`, or `solidity`. |
| `code` | Source and check to run, up to 256 KiB. |

Python uses `python:3.13-slim`. JavaScript and TypeScript use `node:24-slim`.
Solidity uses a JavaScript check with solc, ethers, and an in-memory Ganache node
from the local `ai-grader-solidity:local` image. Compile for the Shanghai EVM to
match the chain.

Prepare the runtime images before grading. Calls run for up to 45 seconds in
disposable Docker containers with a read-only root filesystem and networking
disabled.

```sh
docker pull python:3.13-slim
docker pull node:24-slim
docker build -t ai-grader-solidity:local runners/solidity
```

For either deletion tool, ask the user to confirm and call the tool without a token. Ask the user to confirm again, then repeat the call with the returned `confirmation` token. The second call moves the item to the Recycle Bin.
