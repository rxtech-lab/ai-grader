#!/usr/bin/env python3
"""Build records and checks shared by CI, notarization and stable promotion."""
import argparse
import base64
import hashlib
import html
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET

STABLE = re.compile(r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)")
REPO = re.compile(r"[A-Za-z0-9-]+/[A-Za-z0-9_.-]+")
SPARKLE = "http://www.andymatuschak.org/xml-namespaces/sparkle"
NS = "{" + SPARKLE + "}"
ET.register_namespace("sparkle", SPARKLE)
ARCHIVE = "AI-Grader-macOS-universal.zip"
BINARIES = ["grader-darwin-arm64", "grader-darwin-amd64"]
PAYLOAD = [ARCHIVE, *BINARIES, "appcast.xml"]
ASSETS = [*PAYLOAD, "SHA256SUMS", "SHA256SUMS.sig"]
TRUST = Path(__file__).resolve().parents[2] / "macos/SparklePublicKey.txt"


def expect(value, message):
    if not value:
        raise ValueError(message)


def run(*args, **kwargs):
    return subprocess.check_output(args, **kwargs).decode().strip()


def semver(tag):
    m = STABLE.fullmatch(tag)
    expect(m, "expected stable release tag vMAJOR.MINOR.PATCH")
    return tuple(map(int, m.groups()))


def normalized(notes):
    return (notes or "").replace("\r\n", "\n").replace("\r", "\n").rstrip("\n")


def repo_name(value):
    expect(REPO.fullmatch(value or "") and not value.endswith(("/.", "/..")), "GITHUB_REPOSITORY must identify the current owner/name")
    return value


def pages_url(repo):
    owner, project = repo_name(repo).split("/")
    return f"https://{owner.lower()}.github.io/{project}"


def feed_url(repo):
    return pages_url(repo) + "/appcast.xml"


def asset_url(repo, tag, name):
    return f"{pages_url(repo)}/releases/{tag}/{name}"


def gh_api(path, *, method=None, data=None, optional=False):
    cmd = ["gh", "api", path]
    if method:
        cmd += ["--method", method, "--input", "-"]
    result = subprocess.run(cmd, input=json.dumps(data).encode() if method else None, capture_output=True)
    if optional and result.returncode and b"(HTTP 404)" in result.stderr:
        return None
    if result.returncode:
        raise RuntimeError(result.stderr.decode().strip())
    return json.loads(result.stdout) if result.stdout else None


def verify_pages_config(repo):
    site = gh_api(f"repos/{repo}/pages")
    expect(site["public"] and site["build_type"] == "workflow", "enable public GitHub Pages with GitHub Actions")
    expect(site["html_url"].rstrip("/") == pages_url(repo), "configured Pages address differs from the bundled update URL")


def published_releases(repo):
    pages = json.loads(run("gh", "api", "--paginate", "--slurp", f"repos/{repo}/releases?per_page=100"))
    return [r for page in pages for r in page if not r["draft"] and r["published_at"]]


def record(channel, tag=None):
    repo = repo_name(os.environ.get("GITHUB_REPOSITORY"))
    commit = run("git", "rev-parse", "HEAD")
    count = int(run("git", "rev-list", "--count", commit))
    expect(run("git", "rev-parse", "--is-shallow-repository") == "false", "fetch full Git history for build numbers")
    if channel == "release":
        semver(tag)
        expect(run("git", "rev-parse", f"refs/tags/{tag}^{{commit}}") == commit, "checkout does not match release tag")
        subprocess.run(["git", "merge-base", "--is-ancestor", commit, "origin/main"], check=True)
        rel = gh_api(f"repos/{repo}/releases/tags/{tag}")
        expect(not rel["draft"] and not rel["prerelease"] and rel["tag_name"] == tag, "expected a published stable source release")
        return dict(version=tag, commit=commit, channel=channel, build=count * 2 + 1, notesVersion=tag, notes=rel["body"] or "")
    latest = max(published_releases(repo), key=lambda r: r["published_at"], default={})
    return dict(version="0.0.0-dev." + commit[:12], commit=commit, channel="development", build=count * 2,
                notesVersion=latest.get("tag_name", ""), notes=latest.get("body") or "")


def compare_records(actual, expected):
    for key in ("version", "commit", "channel", "build", "notesVersion"):
        expect(actual.get(key) == expected[key], f"embedded {key} differs from the source build record")
    expect(isinstance(actual.get("notes"), str) and normalized(actual["notes"]) == normalized(expected["notes"]),
           "embedded release notes differ from the published body")


def read_key(file=TRUST):
    data = file.read_text().strip()
    expect(len(base64.b64decode(data, validate=True)) == 32, "expected a grader Ed25519 public key")
    return data


def signed(key, signature, path):
    expect(len(base64.b64decode(signature, validate=True)) == 64, "invalid Ed25519 signature length")
    result = subprocess.run(["node", str(Path(__file__).with_name("verify-signature.mjs")), key, signature, str(path)], capture_output=True)
    expect(result.returncode == 0, "asset or appcast signature did not verify against the trusted grader key")


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def make_feed(rec, repo, archive, signature):
    rss = ET.Element("rss", version="2.0")
    channel = ET.SubElement(rss, "channel")
    ET.SubElement(channel, "title").text = "AI Grader"
    item = ET.SubElement(channel, "item")
    ET.SubElement(item, "title").text = "AI Grader " + rec["version"]
    ET.SubElement(item, NS + "version").text = str(rec["build"])
    ET.SubElement(item, NS + "shortVersionString").text = rec["version"][1:]
    ET.SubElement(item, NS + "minimumSystemVersion").text = "14.0"
    ET.SubElement(item, "description", {NS + "format": "markdown"}).text = rec["notes"]
    ET.SubElement(item, "enclosure", {"url": asset_url(repo, rec["version"], ARCHIVE), "length": str(archive.stat().st_size),
                                      "type": "application/octet-stream", NS + "edSignature": signature})
    return ET.tostring(rss, encoding="utf-8", xml_declaration=True) + b"\n"


def feed_entry(raw, key):
    # Sparkle signs the exact bytes before its final signature comment.
    body, marker, sig = raw.rpartition(b"<!-- sparkle-signatures:\n")
    expect(marker, "appcast is unsigned")
    block = re.fullmatch(rb"edSignature: *([A-Za-z0-9+/=]+)\s*\nlength: *([0-9]+)\s*\n-->\s*", sig)
    expect(block and int(block[2]) == len(body), "invalid signed appcast length or signature block")
    with tempfile.NamedTemporaryFile() as fp:
        fp.write(body)
        fp.flush()
        signed(key, block[1].decode(), fp.name)
    items = ET.fromstring(body).findall("./channel/item")
    expect(len(items) == 1, "expected one stable appcast entry")
    item = items[0]
    tag = "v" + (item.findtext(NS + "shortVersionString") or "")
    semver(tag)
    number = int(item.findtext(NS + "version") or "0")
    expect(number > 0, "invalid appcast build number")
    enc = item.find("enclosure")
    expect(enc is not None, "missing appcast enclosure")
    return tag, number, enc.attrib


def ordering(previous, rec):
    if previous is None:
        return "stage"
    tag, build, _ = previous
    old, new = semver(tag), semver(rec["version"])
    if new == old and rec["build"] == build:
        return "published"
    expect(new > old and rec["build"] > build, "delayed or conflicting release cannot replace the stable feed")
    return "stage"


def check_latest_image(configs, rec):
    if configs is None:
        return
    for platform in ("linux/arm64", "linux/amd64"):
        labels = configs[platform]["config"]["Labels"]
        previous = labels["org.opencontainers.image.version"]
        build = int(labels["io.rxlab.grader.build"])
        mode = ordering((previous, build, {}), rec)
        if mode == "published":
            expect(labels["org.opencontainers.image.revision"] == rec["commit"],
                   "the latest image for this version records a different source commit")


def current_image(image):
    result = subprocess.run(["docker", "buildx", "imagetools", "inspect", "--format", "{{json .Image}}", image + ":latest"],
                            capture_output=True, text=True)
    if result.returncode:
        detail = result.stderr.lower()
        if "manifest unknown" in detail or ("not found" in detail and image + ":latest" in detail):
            return None
        raise ValueError("could not inspect the current stable image: " + result.stderr.strip())
    return json.loads(result.stdout)


def current(repo, key):
    ref = gh_api(f"repos/{repo}/git/ref/heads/updates", optional=True)
    if ref is None:
        return None, None, None
    head = ref["object"]["sha"]
    blob = gh_api(f"repos/{repo}/contents/appcast.xml?ref={head}")
    raw = base64.b64decode(blob["content"])
    return head, feed_entry(raw, key), raw


def fetch_assets(repo, rec, target):
    tag = rec["version"]
    rel = gh_api(f"repos/{repo}/releases/tags/{tag}")
    expect(rel["tag_name"] == tag and not rel["draft"] and not rel["prerelease"], "source release must be published")
    expect(normalized(rel["body"]) == normalized(rec["notes"]), "release notes changed since the build")
    assets = {a["name"]: a for a in rel["assets"]}
    for name in ASSETS:
        asset = assets[name]
        url = asset_url(repo, tag, name)
        expect(asset["state"] == "uploaded", "GitHub Release asset is incomplete")
        # The Pages request is anonymous. GitHub credentials only go to gh.
        with urllib.request.urlopen(url, timeout=120) as reply, (target / name).open("wb") as f:
            shutil.copyfileobj(reply, f)
        file = target / name
        expect(file.stat().st_size == asset["size"] and asset["size"] > 0, f"{name} length differs from GitHub Release metadata")
        if asset.get("digest"):
            expect("sha256:" + sha(file) == asset["digest"], f"{name} differs from GitHub's digest")


def verify_files(repo, rec, folder, key):
    manifest = folder / "SHA256SUMS"
    signed(key, (folder / "SHA256SUMS.sig").read_text().strip(), manifest)
    expected = [sha(folder / n) + "  " + n for n in PAYLOAD]
    expect(manifest.read_text().splitlines() == expected, "signed checksums do not match downloaded files")
    feed = (folder / "appcast.xml").read_bytes()
    tag, number, enc = feed_entry(feed, key)
    expect(tag == rec["version"] and number == rec["build"], "appcast version differs from release")
    description = ET.fromstring(feed).find("./channel/item/description")
    expect(description is not None, "missing signed appcast notes")
    expect(len(description) == 0, "unexpected XML inside signed appcast notes")
    notes = description.text or ""
    if description.get(NS + "format") != "markdown":
        # Already published versions used an escaped HTML preformatted block.
        expect(description.get(NS + "format") is None and notes.startswith("<pre>") and notes.endswith("</pre>"),
               "unexpected signed appcast notes format")
        notes = html.unescape(notes[5:-6])
    expect(normalized(notes) == normalized(rec["notes"]), "signed appcast notes differ from the GitHub Release")
    archive = folder / ARCHIVE
    expect(enc["url"] == asset_url(repo, tag, ARCHIVE) and int(enc["length"]) == archive.stat().st_size,
           "appcast URL or byte length differs from public archive")
    signed(key, enc[NS + "edSignature"], archive)


def assemble_pages(repo, rec, folder, key):
    """Build a fresh public site from signed, allowlisted GitHub Release assets."""
    folder.mkdir(exist_ok=False)
    _, stable, stable_bytes = current(repo, key)
    ordering(stable, rec)
    required = {rec["version"]}
    if stable:
        required.add(stable[0])
    for rel in published_releases(repo):
        tag = rel["tag_name"]
        if rel["draft"] or rel["prerelease"] or not STABLE.fullmatch(tag):
            continue
        names = {asset["name"] for asset in rel["assets"] if asset["state"] == "uploaded"}
        if not names.issuperset(ASSETS):
            continue
        dest = folder / "releases" / tag
        dest.mkdir(parents=True)
        # No checkout, arbitrary release attachments, or repository metadata enter
        # the Pages artifact. Each allowed file must match Grader's signed manifest.
        download_release_assets(repo, tag, dest)
        _, build, _ = feed_entry((dest / "appcast.xml").read_bytes(), key)
        expected = rec if tag == rec["version"] else {"version": tag, "build": build, "notes": rel["body"] or ""}
        expect(normalized(expected["notes"]) == normalized(rel["body"]), "release notes changed during staging")
        verify_files(repo, expected, dest, key)
        required.discard(tag)
    expect(not required, "missing signed GitHub Release assets for " + ", ".join(sorted(required)))
    page = "<!doctype html><html lang=en><meta charset=utf-8><title>AI Grader releases</title><main><h1>AI Grader releases</h1>"
    if stable:
        tag = stable[0]
        expect((folder / "releases" / tag / "appcast.xml").read_bytes() == stable_bytes,
               "the previous stable release changed during staging")
        (folder / "appcast.xml").write_bytes(stable_bytes)
        page += f'<p><a href="releases/{tag}/{ARCHIVE}">Download AI Grader {tag} for macOS</a></p>'
    else:
        page += "<p>The first signed release is being verified.</p>"
    (folder / "index.html").write_text(page + "</main></html>\n")


def download_release_assets(repo, tag, dest):
    args = ["gh", "release", "download", tag, "--repo", repo, "--dir", str(dest)]
    for name in ASSETS:
        args.extend(["--pattern", name])
    subprocess.run(args, check=True)


def promote_feed(repo, head, data, tag):
    prefix = "repos/" + repo + "/git/"
    tree = {"tree": [{"path": "appcast.xml", "mode": "100644", "type": "blob", "content": data.decode()}]}
    if head:
        tree["base_tree"] = gh_api(prefix + "commits/" + head)["tree"]["sha"]
    tree_id = gh_api(prefix + "trees", method="POST", data=tree)["sha"]
    commit = gh_api(prefix + "commits", method="POST", data={"message": f"Publish signed appcast {tag}", "tree": tree_id,
                                                             "parents": [head] if head else []})["sha"]
    if head:
        gh_api(prefix + "refs/heads/updates", method="PATCH", data={"sha": commit, "force": False})
    else:
        gh_api(prefix + "refs", method="POST", data={"ref": "refs/heads/updates", "sha": commit})


def wait_for_pages(url, expected):
    # A deployment can complete before the Pages CDN serves the new bytes.
    deadline = time.monotonic() + 360
    while True:
        try:
            request = urllib.request.Request(url, headers={"Cache-Control":"no-cache"})
            with urllib.request.urlopen(request, timeout=15) as response:
                if response.read(len(expected) + 1) == expected:
                    return
        except (OSError, urllib.error.URLError):
            pass
        if time.monotonic() >= deadline:
            raise ValueError("GitHub Pages is not serving the expected signed bytes; retry this tag")
        time.sleep(5)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("command", choices=["record", "compare", "preflight", "feed", "checksums", "download", "promote", "pages", "wait-staged", "wait-live"])
    parser.add_argument("--record", type=Path, required=True)
    parser.add_argument("--tag")
    parser.add_argument("--folder", type=Path)
    parser.add_argument("--actual", type=Path)
    parser.add_argument("--signature")
    parser.add_argument("--trust-key", type=Path, default=TRUST, help="source checkout's Sparkle public key for preflight")
    opts = parser.parse_args()
    if opts.command == "record":
        rec = record("release" if opts.tag else "development", opts.tag)
        opts.record.write_text(json.dumps(rec, ensure_ascii=False) + "\n")
        return
    rec = json.loads(opts.record.read_text())
    if opts.command == "compare":
        compare_records(json.loads(opts.actual.read_text()), rec)
        return
    if opts.command == "checksums":
        (opts.folder / "SHA256SUMS").write_text("".join(sha(opts.folder / n) + "  " + n + "\n" for n in PAYLOAD))
        return
    repo = repo_name(os.environ.get("GITHUB_REPOSITORY"))
    tag = rec["version"]
    semver(tag)
    if opts.command == "feed":
        (opts.folder / "appcast.xml").write_bytes(make_feed(rec, repo, opts.folder / ARCHIVE, opts.signature))
    elif opts.command == "pages":
        assemble_pages(repo, rec, opts.folder, read_key())
    elif opts.command in ("wait-staged", "wait-live"):
        url = feed_url(repo) if opts.command == "wait-live" else asset_url(repo, tag, "appcast.xml")
        wait_for_pages(url, (opts.folder / "releases" / tag / "appcast.xml").read_bytes())
    elif opts.command == "download":
        opts.folder.mkdir(parents=True, exist_ok=True)
        fetch_assets(repo, rec, opts.folder)
        verify_files(repo, rec, opts.folder, read_key())
    elif opts.command == "preflight":
        verify_pages_config(repo)
        _, previous, _ = current(repo, read_key(opts.trust_key))
        print(ordering(previous, rec))
    else:
        key = read_key()
        _, previous, _ = current(repo, key)
        ordering(previous, rec)
        # Refresh asset metadata and signatures inside the serialized promotion job.
        fetch_assets(repo, rec, opts.folder)
        verify_files(repo, rec, opts.folder, key)
        checked = Path(os.environ["NATIVE_CHECKS"])
        actual = sha(opts.folder / "SHA256SUMS")
        for arch in ("arm64", "x86_64"):
            expect((checked / f"verified-{arch}.sha256").read_text().strip() == actual,
                   "public assets changed after native Gatekeeper and build-info checks")
        # The final read immediately precedes changes to the two stable pointers.
        head, previous, prior_bytes = current(repo, key)
        mode = ordering(previous, rec)
        image, digest = os.environ["RUNNER_IMAGE"], os.environ["VERIFIED_DIGEST"]
        expect(re.fullmatch(r"ghcr\.io/[a-z0-9._/-]+", image) and re.fullmatch(r"sha256:[0-9a-f]{64}", digest),
               "invalid verified image identity")
        def remote_digest(ref):
            manifest = json.loads(run("docker", "buildx", "imagetools", "inspect", "--format", "{{json .Manifest}}", ref))
            return manifest["digest"]
        expect(remote_digest(image + ":" + tag) == digest, "versioned image changed after verification")
        check_latest_image(current_image(image), rec)
        if mode == "published":
            expect(prior_bytes == (opts.folder / "appcast.xml").read_bytes(), "already promoted tag has different signed assets")
        subprocess.run(["docker", "buildx", "imagetools", "create", "--tag", image + ":latest", image + "@" + digest], check=True)
        expect(remote_digest(image + ":latest") == digest, "latest manifest differs from the verified image")
        candidate = (opts.folder / "appcast.xml").read_bytes()
        if mode != "published":
            promote_feed(repo, head, candidate, tag)


if __name__ == "__main__":
    main()
