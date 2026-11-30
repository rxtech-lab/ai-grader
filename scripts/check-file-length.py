#!/usr/bin/env python3
import argparse
import os
from pathlib import Path
import subprocess


MAX_LINES = 800


def main():
    parser = argparse.ArgumentParser(description=f"Check the {MAX_LINES}-line source file limit.")
    parser.add_argument("patterns", nargs="+", help="Git pathspecs for the source files to check")
    args = parser.parse_args()
    paths = subprocess.check_output(
        ["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", *args.patterns]
    )
    failed = False
    for name in sorted(set(paths.split(b"\0")) - {b""}):
        path = Path(os.fsdecode(name))
        if not path.is_file():
            continue
        with path.open("rb") as source:
            line_count = sum(1 for _ in source)
        if line_count > MAX_LINES:
            print(f"{path.as_posix()}:{MAX_LINES + 1}: file has {line_count} lines (maximum {MAX_LINES})")
            failed = True
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
