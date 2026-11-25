#!/usr/bin/env python3
"""Upload markdown docs under docs/ to the autopilot docs service.

Stdlib-only (no pip installs). Walks ``docs/``, parses YAML-ish frontmatter,
keeps files that declare a ``slug``, errors on duplicate slugs, and POSTs the
documents in batches to:

    {DOCS_ENDPOINT}/api/v1/docs/repositories/{url-encoded repo}/documents

with ``Authorization: Bearer $DOCS_UPLOAD_TOKEN`` and a body shaped like:

    {"documents": [{"docId": <slug>, "content": <body>}, ...]}

Configuration (environment variables):
    DOCS_ENDPOINT        default https://autopilot.rxlab.app
    DOCS_REPOSITORY_ID   e.g. "owner/repo" (required unless --dry-run)
    DOCS_UPLOAD_TOKEN    bearer token   (required unless --dry-run)

Usage:
    python scripts/upload_docs.py [--dry-run]
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

DEFAULT_ENDPOINT = "https://autopilot.rxlab.app"
BATCH_SIZE = 50
DOCS_DIR = Path(__file__).resolve().parent.parent / "docs"


def parse_frontmatter(text: str):
    """Return (metadata dict, body) for a markdown file.

    Frontmatter is the block delimited by leading and trailing ``---`` lines.
    Only simple ``key: value`` pairs are parsed (sufficient for slug/title/
    description). Files without frontmatter yield ({}, full text).
    """
    if not text.startswith("---"):
        return {}, text

    lines = text.splitlines()
    # lines[0] == "---"; find the closing delimiter.
    end = None
    for i in range(1, len(lines)):
        if lines[i].strip() == "---":
            end = i
            break
    if end is None:
        return {}, text

    meta = {}
    for line in lines[1:end]:
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        if ":" not in line:
            continue
        key, _, value = line.partition(":")
        value = value.strip()
        # Strip matching surrounding quotes.
        if len(value) >= 2 and value[0] == value[-1] and value[0] in "\"'":
            value = value[1:-1]
        meta[key.strip()] = value

    body = "\n".join(lines[end + 1:]).lstrip("\n")
    return meta, body


def collect_documents(docs_dir: Path):
    """Walk docs_dir and return a list of {"docId": slug, "content": body}."""
    if not docs_dir.is_dir():
        raise SystemExit(f"docs directory not found: {docs_dir}")

    documents = []
    slug_to_path = {}
    for path in sorted(docs_dir.rglob("*.md")):
        text = path.read_text(encoding="utf-8")
        meta, body = parse_frontmatter(text)
        slug = meta.get("slug")
        if not slug:
            print(f"skip (no slug): {path.relative_to(docs_dir.parent)}")
            continue
        if slug in slug_to_path:
            raise SystemExit(
                f"duplicate slug {slug!r} in "
                f"{path.relative_to(docs_dir.parent)} and "
                f"{slug_to_path[slug].relative_to(docs_dir.parent)}"
            )
        slug_to_path[slug] = path
        documents.append({"docId": slug, "content": body})
        print(f"found: {slug}  ({path.relative_to(docs_dir.parent)})")
    return documents


def batched(items, size):
    for i in range(0, len(items), size):
        yield items[i:i + size]


def post_batch(endpoint, repo_id, token, documents):
    repo_encoded = urllib.parse.quote(repo_id, safe="")
    url = f"{endpoint.rstrip('/')}/api/v1/docs/repositories/{repo_encoded}/documents"
    payload = json.dumps({"documents": documents}).encode("utf-8")
    request = urllib.request.Request(url, data=payload, method="POST")
    request.add_header("Authorization", f"Bearer {token}")
    request.add_header("Content-Type", "application/json")
    with urllib.request.urlopen(request) as resp:
        status = resp.status
        body = resp.read().decode("utf-8", errors="replace")
    return status, body


def main():
    parser = argparse.ArgumentParser(description="Upload docs to autopilot")
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="parse and batch without making any network call",
    )
    args = parser.parse_args()

    endpoint = os.environ.get("DOCS_ENDPOINT", DEFAULT_ENDPOINT)
    repo_id = os.environ.get("DOCS_REPOSITORY_ID")
    token = os.environ.get("DOCS_UPLOAD_TOKEN")

    documents = collect_documents(DOCS_DIR)
    if not documents:
        print("no documents with a slug found; nothing to upload")
        return

    batches = list(batched(documents, BATCH_SIZE))
    print(f"\n{len(documents)} document(s) in {len(batches)} batch(es)")

    if args.dry_run:
        print("dry-run: no network calls made")
        return

    if not repo_id:
        raise SystemExit("DOCS_REPOSITORY_ID is required")
    if not token:
        raise SystemExit("DOCS_UPLOAD_TOKEN is required")

    print(f"endpoint: {endpoint}")
    print(f"repository: {repo_id}")
    for index, batch in enumerate(batches, start=1):
        try:
            status, body = post_batch(endpoint, repo_id, token, batch)
        except urllib.error.HTTPError as err:
            detail = err.read().decode("utf-8", errors="replace")
            raise SystemExit(
                f"batch {index} failed: HTTP {err.code} {err.reason}\n{detail}"
            )
        except urllib.error.URLError as err:
            raise SystemExit(f"batch {index} failed: {err.reason}")
        print(f"batch {index}/{len(batches)}: HTTP {status} {body}")

    print("done")


if __name__ == "__main__":
    main()
