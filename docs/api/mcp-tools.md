---
slug: api/mcp-tools
title: Codex Grading Tools
description: Reference for reading submitted repositories and running optional code checks
---

# Codex Grading Tools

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
