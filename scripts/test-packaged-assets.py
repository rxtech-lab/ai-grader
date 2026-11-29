"""Launch the packaged executable with disposable data and verify its embedded Vite app."""
import argparse
from html.parser import HTMLParser
import pathlib
import plistlib
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request


class Entry(HTMLParser):
    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if tag == "script" and attrs.get("type") == "module":
            self.asset = attrs.get("src", "")


def check(executable, key, app_id=None):
    if executable.suffix == ".app":
        contents = executable / "Contents"
        plist = plistlib.loads((contents / "Info.plist").read_bytes())
        assert plist["CFBundleIdentifier"] == "io.rxlab.ai-grader"
        assert plist["SUPublicEDKey"] == key.read_text().strip()
        assert (contents / "Resources/Grader.icns").stat().st_size > 1000
        assert "<html" in (contents / "Resources/Credits.html").read_text().lower()
        assert (contents / "Frameworks/Sparkle.framework/Sparkle").is_file()
        executable = contents / "MacOS/AI Grader"
    with tempfile.TemporaryDirectory(prefix="Grader QA ") as scratch:
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        origin = f"http://localhost:{port}"
        options = ["--addr", f"127.0.0.1:{port}", "--data-dir", str(pathlib.Path(scratch) / "support")]
        if app_id:
            from windows_activation import InstalledApp
            diagnostic = pathlib.Path(scratch) / "startup.log"
            options += ["--startup-log", str(diagnostic)]
            child = InstalledApp(app_id, options)
        else:
            child = subprocess.Popen([executable, *options], cwd=scratch)
        try:
            deadline = time.monotonic() + 30
            while True:
                if child.poll() is not None:
                    if app_id and diagnostic.exists():
                        print(diagnostic.read_text(encoding="utf-8", errors="replace"), flush=True)
                    raise RuntimeError(f"Packaged app exited with status {child.returncode}")
                try:
                    with urllib.request.urlopen(origin, timeout=2) as response:
                        entry = Entry()
                        entry.feed(response.read().decode())
                    break
                except urllib.error.URLError:
                    if time.monotonic() >= deadline:
                        raise
                    time.sleep(0.2)
            assert entry.asset.startswith("/assets/") and entry.asset.endswith(".js")
            with urllib.request.urlopen(origin + entry.asset, timeout=5) as response:
                assert "javascript" in response.headers["Content-Type"] and len(response.read()) > 1000
            print("Packaged app served its browser entry and", entry.asset)
        finally:
            child.kill()
            child.wait(timeout=15)
        deadline = time.monotonic() + 12
        while True:
            try:
                with socket.create_connection(("127.0.0.1", port), timeout=0.3):
                    pass
            except OSError:
                break
            if time.monotonic() >= deadline:
                raise RuntimeError("Grading service still accepts connections after its host was killed")
            time.sleep(0.15)
        print("Force-closing the desktop host stopped its service.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("executable", type=pathlib.Path)
    parser.add_argument("--app-id")
    args = parser.parse_args()
    check(args.executable.resolve(), pathlib.Path(__file__).resolve().parents[1] / "macos/SparklePublicKey.txt", args.app_id)
