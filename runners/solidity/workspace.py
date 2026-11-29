"""Trusted, non-root entry point executed inside one offline grading container."""
import contextlib
import heapq
import json
import os
import shutil
import stat
import subprocess
import sys
import tempfile
import urllib.parse

ROOT = "/workspace"
DIRECTORY = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
MAX_FILE = 256 * 1024


def components(path):
    if path in ("", "."):
        return []
    parts = path.split("/")
    if len(path) > 4096 or any(p in ("", ".", "..") or "\\" in p for p in parts):
        raise ValueError("expected a relative workspace path")
    return parts


@contextlib.contextmanager
def directory(parts):
    fd = os.open(ROOT, DIRECTORY)
    try:
        for name in parts:
            child = os.open(name, DIRECTORY, dir_fd=fd)
            os.close(fd)
            fd = child
        yield fd
    finally:
        os.close(fd)


def file_bytes(fd, name, limit=MAX_FILE):
    raw = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
    with os.fdopen(raw, "rb") as f:
        info = os.fstat(f.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_size > limit:
            raise ValueError("expected a regular file within the size limit")
        data = f.read(limit + 1)
        if len(data) > limit:
            raise ValueError("file exceeds the size limit")
        return data


def put(fd, name, data):
    if len(data) > MAX_FILE:
        raise ValueError("file exceeds 256 KiB")
    # Create a fresh inode. An existing symlink, FIFO or hard link is never opened.
    tmp = ".grader-" + os.urandom(16).hex()
    try:
        handle = os.open(tmp, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644, dir_fd=fd)
        with os.fdopen(handle, "wb") as f:
            try:
                previous = os.stat(name, dir_fd=fd, follow_symlinks=False)
                if stat.S_ISREG(previous.st_mode):
                    os.fchmod(f.fileno(), stat.S_IMODE(previous.st_mode) & 0o777)
            except FileNotFoundError:
                pass
            f.write(data)
        os.replace(tmp, name, src_dir_fd=fd, dst_dir_fd=fd)
    finally:
        try:
            os.unlink(tmp, dir_fd=fd)
        except FileNotFoundError:
            pass


def file_operation(action, req):
    path = components(req.get("path", "."))
    if action == "list":
        with directory(path) as fd, os.scandir(fd) as entries:
            # Include a cursor for large directories and keep protocol responses bounded.
            after = req.get("after", "")
            names = heapq.nsmallest(17, (e.name for e in entries if e.name > after))
            print(json.dumps({"names": names[:16], "more": len(names) > 16}))
        return
    if not path:
        raise ValueError("select a file inside the workspace")
    with directory(path[:-1]) as fd:
        name = path[-1]
        if action == "read":
            data = file_bytes(fd, name).decode()
            start = req.get("offset", 0)
            if not isinstance(start, int) or start < 0:
                raise ValueError("offset must be a nonnegative character position")
            print(json.dumps({"text": data[start:start + 2048], "nextOffset":
                              start + 2048 if len(data) > start + 2048 else None}, ensure_ascii=False))
        elif action == "write":
            put(fd, name, req["content"].encode())
        elif action == "edit":
            data = file_bytes(fd, name).decode()
            old = req["old"]
            if not old or data.count(old) != 1:
                raise ValueError("old text must match exactly once")
            put(fd, name, data.replace(old, req["new"], 1).encode())
        elif action == "delete":
            if stat.S_ISDIR(os.stat(name, dir_fd=fd, follow_symlinks=False).st_mode):
                # Debian's fd-relative rmtree does not descend through symlinks.
                if not shutil.rmtree.avoids_symlink_attacks:
                    raise RuntimeError("fd-relative directory cleanup unavailable")
                shutil.rmtree(name, dir_fd=fd)
            else:
                os.unlink(name, dir_fd=fd)
        else:
            raise ValueError("unknown file operation")


def snippet(lang, code):
    if not code or len(code.encode()) > MAX_FILE:
        raise ValueError("expected 1 to 262144 bytes of source")
    commands = {
        "python": ["python3", "-u", "-"],
        "javascript": ["node", "-"],
        "typescript": ["node", "--input-type=module-typescript", "-"],
        "bun": ["bun", "run", "-"],
        "solidity": ["node", "-"],
    }
    if lang in commands:
        subprocess.run(commands[lang], input=code.encode(), check=True)
        return
    suffix = {"go": ".go", "c": ".c", "cpp": ".cc"}[lang]
    with tempfile.TemporaryDirectory() as d:
        src = d + "/check" + suffix
        with open(src, "w") as out:
            out.write(code)
        if lang == "go":
            subprocess.run(["go", "run", src], check=True)
        else:
            exe = d + "/check"
            subprocess.run(["cc" if lang == "c" else "c++", src, "-o", exe], check=True)
            subprocess.run([exe], check=True)


def checkout(folder, sha):
    parts = components(folder)
    if not parts:
        raise ValueError("select a new checkout directory")
    with directory(parts[:-1]) as fd:
        # Refuse a pre-existing checkout. Publish only after identity and checkout succeed.
        os.fchdir(fd)
        stage = tempfile.mkdtemp(prefix=".clone-", dir=".")
        try:
            subprocess.run(["git", "-c", "init.defaultBranch=grading", "init", "--quiet", "--template=", stage], check=True)
            git = ["git", "-C", stage, "-c", "core.hooksPath=/dev/null", "-c", "submodule.recurse=false"]
            with open(stage + "/.git/shallow", "x") as boundary:
                boundary.write(sha + "\n")
            subprocess.run(git + ["index-pack", "--stdin", "--fix-thin"], stdin=sys.stdin.buffer, check=True)
            subprocess.run(git + ["checkout", "--quiet", "--detach", sha], check=True)
            actual = subprocess.check_output(git + ["rev-parse", "HEAD"], text=True).strip()
            if actual != sha:
                raise ValueError("checkout did not match the selected commit")
            # Reserve destination without replacing an existing directory or link.
            os.mkdir(parts[-1], mode=0o700, dir_fd=fd)
            os.rename(stage, parts[-1], dst_dir_fd=fd)
            print("Checked out", actual)
        finally:
            if os.path.lexists(stage):
                shutil.rmtree(stage)


def lock_artifacts(offset):
    fd = os.open(".", DIRECTORY)
    try:
        data = file_bytes(fd, "package-lock.json", limit=2 << 20)
    finally:
        os.close(fd)
    lock = json.loads(data)
    if lock.get("lockfileVersion") not in (2, 3):
        raise ValueError("use a version 2 or 3 npm package-lock.json")
    unique = {}
    for path, package in lock["packages"].items():
        if not path or package.get("inBundle") or package.get("link"):
            continue
        url, integrity = package.get("resolved"), package.get("integrity")
        if not isinstance(url, str) or not isinstance(integrity, str) or len(url) > 500 or len(integrity) > 100:
            raise ValueError("every downloaded dependency needs a public tarball URL and integrity")
        address = urllib.parse.urlsplit(url)
        if address.scheme != "https" or address.netloc != "registry.npmjs.org" or address.query or address.fragment:
            raise ValueError("use public npm registry tarballs without credentials")
        unique[url] = integrity
    if len(unique) > 256:
        raise ValueError("package-lock.json exceeds the 256 download limit")
    items = sorted(unique.items())
    print(json.dumps({"items": items[offset:offset + 12], "count": len(items)}))


def main():
    action = sys.argv[1]
    if action == "checkout":
        checkout(sys.argv[2], sys.argv[3])
        return
    req = json.load(sys.stdin)
    if action in ("list", "read", "write", "edit", "delete"):
        file_operation(action, req)
        return
    with directory(components(req.get("cwd", "."))) as fd:
        os.fchdir(fd)
        if action == "run":
            snippet(req["language"], req["code"])
        elif action == "exec":
            argv = req["argv"]
            if not argv or len(argv) > 128 or not all(isinstance(a, str) for a in argv):
                raise ValueError("expected a command and its arguments")
            import site
            os.environ["PATH"] += os.pathsep + os.path.join(site.getusersitepackages(), "bin")
            os.execvp(argv[0], argv)
        elif action == "npm-plan":
            lock_artifacts(req["offset"])
        elif action == "npm-install":
            os.execvp("npm", ["npm", "ci", "--offline", "--ignore-scripts", "--no-audit", "--no-fund",
                              "--cache=/tmp/grader-npm-cache"])
        else:
            raise ValueError("unknown grading operation")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, KeyError, subprocess.CalledProcessError) as e:
        sys.exit(str(e))
