"""Offline installers and opaque package staging for the trusted fetch broker."""
import json
import os
import re
import runpy
import shutil
import subprocess
import sys
import tempfile

# Trusted image helpers only. Isolated mode excludes the cwd and user site.
sys.path.insert(0, "/opt/grader")
from workspace import DIRECTORY, components, directory, file_bytes


def read_lock(cwd, name):
    with directory(components(cwd)) as fd:
        return file_bytes(fd, name, limit=1 << 20).decode()


def lock_entries(manager, cwd):
    if manager == "go":
        modules = {}
        for line in read_lock(cwd, "go.sum").splitlines():
            name, version, integrity = line.split()
            version, _, suffix = version.partition("/")
            if suffix not in ("", "go.mod") or not re.fullmatch(r"h1:[A-Za-z0-9+/]{43}=", integrity):
                raise ValueError("invalid go.sum entry")
            entry = modules.setdefault((name, version), {"name": name, "version": version})
            entry["mod" if suffix else "zip"] = integrity
        return list(modules.values())
    text = read_lock(cwd, "requirements.txt").replace("\\\n", " ")
    pins = []
    for line in text.splitlines():
        line = line.split("#", 1)[0].strip()
        if not line:
            continue
        parts = line.split()
        m = re.fullmatch(r"([A-Za-z0-9][A-Za-z0-9._-]{0,200})==([A-Za-z0-9][A-Za-z0-9.!+_-]{0,100})", parts[0])
        if not m:
            raise ValueError("pin each public wheel dependency with name==version in requirements.txt")
        hashes = []
        for item in parts[1:]:
            h = re.fullmatch(r"--hash=sha256:([a-fA-F0-9]{64})", item)
            if not h:
                raise ValueError("expected a SHA-256 requirement hash")
            hashes.append(h[1].lower())
        pins.append({"name": m[1], "version": m[2], "hashes": hashes})
    return pins


def cache_dir(name):
    if not re.fullmatch(r"grader-packages-[a-z0-9_]{8}", name):
        raise ValueError("invalid package stage")
    return "/tmp/" + name


def store(stage, relative):
    parts = components(relative)
    if not parts:
        raise ValueError("expected a staged package path")
    fd = os.open(stage, DIRECTORY)
    try:
        for p in parts[:-1]:
            try:
                os.mkdir(p, dir_fd=fd)
            except FileExistsError:
                pass
            child = os.open(p, DIRECTORY, dir_fd=fd)
            os.close(fd)
            fd = child
        out = os.open(parts[-1], os.O_CREAT | os.O_EXCL | os.O_WRONLY | os.O_NOFOLLOW, 0o600, dir_fd=fd)
        with os.fdopen(out, "wb") as f:
            shutil.copyfileobj(sys.stdin.buffer, f)
    finally:
        os.close(fd)


def pick_wheel(names):
    sys.path.insert(0, "/opt/grader/pip.whl")
    from pip._vendor.packaging.tags import sys_tags
    from pip._vendor.packaging.utils import parse_wheel_filename
    ranks = {tag: i for i, tag in enumerate(sys_tags())}
    compatible = []
    for filename in names:
        _, _, _, tags = parse_wheel_filename(filename)
        matches = [ranks[tag] for tag in tags if tag in ranks]
        if matches:
            compatible.append((min(matches), filename))
    if not compatible:
        raise ValueError("no compatible binary wheel for this pinned package and architecture")
    print(min(compatible)[1])


def install(req):
    stage = cache_dir(req["stage"])
    with directory(components(req["cwd"])) as fd:
        os.fchdir(fd)
        if req["manager"] == "pip":
            sys.path.insert(0, "/opt/grader/pip.whl")
            import sysconfig
            dest = sysconfig.get_path("purelib", scheme="posix_user", vars={"userbase": "/tmp/.local"})
            with tempfile.NamedTemporaryFile(mode="w") as lock:
                for p in req["wheels"]:
                    lock.write(f'{p["name"]}=={p["version"]} --hash=sha256:{p["hash"]}\n')
                lock.flush()
                sys.argv = ["pip", "--isolated", "--disable-pip-version-check", "install", "--no-input", "--no-cache-dir",
                            "--only-binary=:all:", "--target", dest, "--upgrade", "--no-index",
                            "--require-hashes", "--find-links", stage, "-r", lock.name]
                runpy.run_module("pip", run_name="__main__")
        else:
            env = dict(os.environ, GOPROXY="file://" + stage, GOSUMDB="off", GOWORK="off", GONOPROXY="none", GOVCS="*:off")
            subprocess.run(["/usr/local/go/bin/go", "mod", "download"], env=env, check=True)
            subprocess.run(["/usr/local/go/bin/go", "mod", "verify"], env=env, check=True)


def main():
    action = sys.argv[1]
    if action == "stage":
        print(os.path.basename(tempfile.mkdtemp(prefix="grader-packages-", dir="/tmp")))
    elif action == "store":
        store(cache_dir(sys.argv[2]), sys.argv[3])
    elif action == "clean":
        shutil.rmtree(cache_dir(sys.argv[2]))
    else:
        req = json.load(sys.stdin)
        if action == "plan":
            items = lock_entries(req["manager"], req["cwd"])
            if len(items) > 256:
                raise ValueError("dependency manifest exceeds the 256 package limit")
            offset = req["offset"]
            print(json.dumps({"count": len(items), "items": items[offset:offset + 4]}))
        elif action == "wheel":
            pick_wheel(req["names"])
        elif action == "install":
            install(req)
        else:
            raise ValueError("unknown package operation")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, KeyError, OSError, subprocess.CalledProcessError) as e:
        sys.exit(str(e))
