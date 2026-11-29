#!/usr/bin/env python3
"""Generate metadata for an offline local build. CI supplies a published-notes record."""
import json
import subprocess
import sys

def git(*args):
    return subprocess.check_output(["git", *args], text=True).strip()

commit = git("rev-parse", "HEAD")
json.dump({
    "version": "0.0.0-dev." + commit[:12],
    "commit": commit,
    "channel": "development",
    "build": 2 * int(git("rev-list", "--count", "HEAD")),
    "notesVersion": "",
    "notes": "",
}, sys.stdout)
