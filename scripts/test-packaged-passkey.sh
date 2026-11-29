#!/bin/bash
# Run the packaged native interface with an isolated vault and a Chromium CTAP2 authenticator.
set -euo pipefail
cd "$(dirname "$0")/.."
app=${1:-"$PWD/dist/AI Grader.app"}
work=$(mktemp -d "${TMPDIR:-/tmp}/grader-native-proof.XXXXXX")
trap 'rm -rf "$work"' EXIT
mkdir "$work/support"
chmod 700 "$work/support"
ditto "$app" "$work/Grader Proof.app"
mac="$work/Grader Proof.app/Contents/MacOS"
plutil -replace CFBundleIdentifier -string "io.rxlab.ai-grader.proof.${work##*.}" "$work/Grader Proof.app/Contents/Info.plist"
go build -tags grader_fault_test -o "$work/probe" ./internal/passkey/testdata/probe
mv -f "$work/probe" "$mac/grader-service"
codesign --force -s - "$mac/grader-service"
codesign --force -s - "$work/Grader Proof.app"
if [[ -n ${ESBUILD:-} ]]; then
    "$ESBUILD" web/src/api/passkeys.ts --bundle --format=esm --outfile="$work/client.js"
else
    bun --no-env-file build web/src/api/passkeys.ts --target=browser --outfile="$work/client.js"
fi
swiftc internal/passkey/testdata/accessibility.swift -o "$work/accessibility"
node internal/passkey/testdata/packaged.cjs "$work" "$mac/AI Grader" "$app/Contents/MacOS/grader-service"
