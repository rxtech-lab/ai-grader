#!/bin/bash
# Assess only anonymously downloaded assets. Compare to independently fetched source metadata.
set -euo pipefail
: "${OUTPUT:?}" "${BUILD_RECORD:?}" "${APPLE_TEAM_ID:?}" "${GITHUB_REPOSITORY:?}"
python3 scripts/release/release.py download --record "$BUILD_RECORD" --folder "$OUTPUT"
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
ditto -x -k "$OUTPUT/AI-Grader-macOS-universal.zip" "$scratch"
app="$scratch/AI Grader.app"
plist="$app/Contents/Info.plist"
service="$app/Contents/MacOS/grader-service"
desktop="$app/Contents/MacOS/AI Grader"
team_requirement="anchor apple generic and certificate leaf[subject.OU] = \"$APPLE_TEAM_ID\" and certificate leaf[field.1.2.840.113635.100.6.1.13] exists"
verify_code() {
  codesign --verify --strict --verbose=2 -R="$team_requirement" "$1"
  codesign --verify --check-notarization "$1"
}
verify_code "$app"
codesign --verify --deep --strict "$app"
xcrun stapler validate "$app"
spctl --assess --type execute --verbose=4 "$app"
for executable in "$service" "$desktop"; do
  python3 -c 'import subprocess,sys; sys.exit(set(subprocess.check_output(["lipo","-archs",sys.argv[1]],text=True).split()) != {"arm64","x86_64"})' "$executable"
done
for pair in arm64:arm64 amd64:x86_64; do
  cli="$OUTPUT/grader-darwin-${pair%:*}"
  chmod 755 "$cli"
  test "$(lipo -archs "$cli")" = "${pair#*:}"
  verify_code "$cli"
done
python3 - "$plist" "$BUILD_RECORD" "$GITHUB_REPOSITORY" <<'PY'
import json,plistlib,sys
from pathlib import Path
p = plistlib.load(open(sys.argv[1], "rb"))
r = json.loads(Path(sys.argv[2]).read_text())
expected = {"CFBundleVersion":str(r["build"]), "CFBundleShortVersionString":r["version"][1:],
            "CFBundleIdentifier":"io.rxlab.ai-grader", "GraderVersion":r["version"],
            "SURequireSignedFeed":True, "SUVerifyUpdateBeforeExtraction":True,
            "SUPublicEDKey":Path("desktop/SparklePublicKey.txt").read_text().strip(),
            "SUFeedURL":f"https://{sys.argv[3].split('/')[0].lower()}.github.io/{sys.argv[3].split('/')[1]}/appcast.xml"}
for key, value in expected.items():
    if p.get(key) != value:
        sys.exit(f"downloaded bundle has unexpected {key}")
PY
arch=$(uname -m)
case "$arch" in arm64) cli=arm64;; x86_64) cli=amd64;; *) exit 1;; esac
for program in "$OUTPUT/grader-darwin-$cli" "$service" "$desktop"; do
  "$program" --build-info > "$scratch/actual.json"
  python3 scripts/release/release.py compare --record "$BUILD_RECORD" --actual "$scratch/actual.json"
done
