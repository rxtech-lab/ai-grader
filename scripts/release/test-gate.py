"""Exercise the promotion gates with disposable release metadata and signing keys."""
import base64
import html
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
import xml.etree.ElementTree as ET
from unittest.mock import patch
import release


class PromotionGate(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.dir = Path(scratch.name)
        self.record = dict(version="v1.0.1", commit="a" * 40, build=51, channel="release", notesVersion="v1.0.1", notes="Changes\r\nLine two.")
        self.key = subprocess.check_output(["node", "-e", """
const {generateKeyPairSync} = require('node:crypto');
const {privateKey, publicKey} = generateKeyPairSync('ed25519');
require('node:fs').writeFileSync(process.argv[1], privateKey.export({format:'pem',type:'pkcs8'}), {mode:0o600});
console.log(Buffer.from(publicKey.export({format:'jwk'}).x,'base64url').toString('base64'));""",
            str(self.dir / "test.pem")], text=True).strip()

    def signature(self, data):
        return subprocess.check_output(["node", "-e", """
const fs=require('node:fs'), {sign}=require('node:crypto');
console.log(sign(null,fs.readFileSync(0),fs.readFileSync(process.argv[1])).toString('base64'));""",
            str(self.dir / "test.pem")], input=data).decode().strip()

    def test_public_pages_configuration(self):
        for repo in ("previous-owner/ai-grader", "rxtech-lab/ai-grader"):
            base = "https://" + repo.split("/")[0] + ".github.io/ai-grader"
            with self.subTest(repo=repo):
                site = {"html_url": base + "/", "public": True, "build_type": "workflow"}
                with patch.object(release, "gh_api", return_value=site) as api:
                    release.verify_pages_config(repo)
                api.assert_called_once_with(f"repos/{repo}/pages")
                self.assertEqual(release.feed_url(repo), base + "/appcast.xml")
                self.assertEqual(release.asset_url(repo, "v1.0.1", release.ARCHIVE),
                                 base + "/releases/v1.0.1/" + release.ARCHIVE)
                for overrides, message in (
                    ({"public": False}, "enable public GitHub Pages"),
                    ({"build_type": "legacy"}, "enable public GitHub Pages"),
                    ({"html_url": "https://wrong.example/"}, "configured Pages address differs"),
                ):
                    with patch.object(release, "gh_api", return_value={**site, **overrides}):
                        with self.assertRaisesRegex(ValueError, message):
                            release.verify_pages_config(repo)

    def test_pages_stages_versioned_assets_and_preserves_the_installed_feed(self):
        repo = "rxtech-lab/ai-grader"
        private = self.dir / "private"
        old = dict(self.record, version="v1.0.0", build=49)
        self.record["notes"] = "## Changes\n\n- Updated **grading** and `code`\n- [Guide](https://example.org/?a=1&b=2)\n"
        releases = []
        for record in (old, self.record):
            tag = record["version"]
            dest = private / tag
            dest.mkdir(parents=True)
            for name in [release.ARCHIVE, *release.BINARIES, "private-source.zip"]:
                (dest / name).write_text(tag + name)
            archive = dest / release.ARCHIVE
            raw = release.make_feed(record, repo, archive, self.signature(archive.read_bytes()))
            tree = ET.fromstring(raw)
            description = tree.find("./channel/item/description")
            self.assertEqual(description.get(release.NS + "format"), "markdown")
            self.assertEqual(release.normalized(description.text), release.normalized(record["notes"]))
            if tag == old["version"]:
                description.attrib.clear()
                description.text = "<pre>" + html.escape(record["notes"]) + "</pre>"
                raw = ET.tostring(tree, encoding="utf-8", xml_declaration=True) + b"\n"
            (dest / "appcast.xml").write_bytes(raw + f"<!-- sparkle-signatures:\nedSignature: {self.signature(raw)}\nlength: {len(raw)}\n-->\n".encode())
            sums = dest / "SHA256SUMS"
            sums.write_text("".join(release.sha(dest / name) + "  " + name + "\n" for name in release.PAYLOAD))
            (dest / "SHA256SUMS.sig").write_text(self.signature(sums.read_bytes()))
            releases.append({"tag_name": tag, "draft": False, "prerelease": False, "body": record["notes"],
                             "assets": [{"name": f.name, "state": "uploaded"} for f in dest.iterdir()]})

        real_run = subprocess.run
        def subprocess_fixture(args, **kwargs):
            if args[:3] != ["gh", "release", "download"]:
                return real_run(args, **kwargs)
            dest = Path(args[args.index("--dir") + 1])
            for i, arg in enumerate(args):
                if arg == "--pattern":
                    for path in (private / args[3]).glob(args[i + 1]):
                        shutil.copyfile(path, dest / path.name)
            return subprocess.CompletedProcess(args, 0)

        with patch.object(release, "published_releases", return_value=releases), patch.object(subprocess, "run", side_effect=subprocess_fixture):
            for name, selected in (("first-stage", None), ("stage", old), ("stable", self.record)):
                site = self.dir / name
                raw = (private / selected["version"] / "appcast.xml").read_bytes() if selected else None
                state = ("ref", release.feed_entry(raw, self.key), raw) if raw else (None, None, None)
                with patch.object(release, "current", return_value=state):
                    release.assemble_pages(repo, self.record, site, self.key)
                self.assertEqual((site / "appcast.xml").read_bytes() if raw else (site / "appcast.xml").exists(), raw or False)
                self.assertEqual(set(p.name for p in (site / "releases" / self.record["version"]).iterdir()), set(release.ASSETS))
                self.assertFalse(any(site.rglob("private-source.zip")))

    def test_verified_release_and_invalid_signature(self):
        repo = "fixture/grader"
        for name in [release.ARCHIVE, *release.BINARIES]:
            (self.dir / name).write_bytes(name.encode())
        archive = self.dir / release.ARCHIVE
        raw = release.make_feed(self.record, repo, archive, self.signature(archive.read_bytes()))
        feed = self.dir / "appcast.xml"
        block = f"<!-- sparkle-signatures:\nedSignature: {self.signature(raw)}\nlength: {len(raw)}\n-->\n"
        feed.write_bytes(raw + block.encode())
        sums = self.dir / "SHA256SUMS"
        sums.write_text("".join(release.sha(self.dir / n) + "  " + n + "\n" for n in release.PAYLOAD))
        sig = self.dir / "SHA256SUMS.sig"
        sig.write_text(self.signature(sums.read_bytes()))
        release.verify_files(repo, self.record, self.dir, self.key)
        archive.write_bytes(b"damaged archive")
        with self.assertRaisesRegex(ValueError, "checksums"):
            release.verify_files(repo, self.record, self.dir, self.key)
        sig.write_text(base64.b64encode(bytes(64)).decode())
        with self.assertRaisesRegex(ValueError, "signature"):
            release.verify_files(repo, self.record, self.dir, self.key)
        with self.assertRaisesRegex(ValueError, "signature"):
            release.feed_entry(feed.read_bytes().replace(b"v1.0.1", b"v1.0.2", 1), self.key)

    def test_trusted_feed_cannot_authorize_a_damaged_enclosure_signature(self):
        repo = "fixture/grader"
        for name in [release.ARCHIVE, *release.BINARIES]:
            (self.dir / name).write_bytes(name.encode())
        archive = self.dir / release.ARCHIVE
        invalid = base64.b64encode(bytes(64)).decode()
        raw = release.make_feed(self.record, repo, archive, invalid)
        block = f"<!-- sparkle-signatures:\nedSignature: {self.signature(raw)}\nlength: {len(raw)}\n-->\n"
        (self.dir / "appcast.xml").write_bytes(raw + block.encode())
        sums = self.dir / "SHA256SUMS"
        sums.write_text("".join(release.sha(self.dir / n) + "  " + n + "\n" for n in release.PAYLOAD))
        (self.dir / "SHA256SUMS.sig").write_text(self.signature(sums.read_bytes()))
        with self.assertRaisesRegex(ValueError, "signature"):
            release.verify_files(repo, self.record, self.dir, self.key)

    @unittest.skipUnless(os.environ.get("SPARKLE_DIR"), "requires the Sparkle distribution")
    def test_sparkle_signed_feed(self):
        # The private key here is freshly generated test material in a temporary directory.
        seed = subprocess.check_output(["node", "-e", """
const k=require('node:crypto').createPrivateKey(require('node:fs').readFileSync(process.argv[1]));
process.stdout.write(Buffer.from(k.export({format:'jwk'}).d,'base64url').toString('base64'));""", self.dir / "test.pem"])
        archive = self.dir / release.ARCHIVE
        archive.write_bytes(b"signed update")
        feed = self.dir / "appcast.xml"
        feed.write_bytes(release.make_feed(self.record, "fixture/grader", archive, self.signature(archive.read_bytes())))
        signer = Path(os.environ["SPARKLE_DIR"]) / "bin/sign_update"
        subprocess.run([signer, "--ed-key-file", "-", "--disable-signing-warning", feed], input=seed, check=True)
        tag, number, _ = release.feed_entry(feed.read_bytes(), self.key)
        self.assertEqual((tag, number), ("v1.0.1", 51))

    def test_notes_mismatch(self):
        release.compare_records(dict(self.record, notes="Changes\nLine two.\n"), self.record)
        with self.assertRaisesRegex(ValueError, "notes"):
            release.compare_records(dict(self.record, notes="Wrong staging notes"), self.record)

    def test_delayed_job_and_retry(self):
        self.assertEqual(release.ordering(None, self.record), "stage")
        self.assertEqual(release.ordering(("v1.0.1", 51, {}), self.record), "published")
        newer = {"org.opencontainers.image.version":"v1.0.2","io.rxlab.grader.build":"53",
                 "org.opencontainers.image.revision":"b" * 40}
        partial = {platform: {"config": {"Labels":newer}} for platform in ("linux/arm64","linux/amd64")}
        with self.assertRaisesRegex(ValueError, "delayed"):
            release.check_latest_image(partial, self.record)
        for old in [("v1.1.0", 53, {}), ("v1.0.0", 53, {}), ("v1.0.1", 49, {})]:
            with self.assertRaisesRegex(ValueError, "delayed|conflicting"):
                release.ordering(old, self.record)


if __name__ == "__main__":
    unittest.main()
