#!/bin/bash
# Opens a disposable macOS proof window and one local tab in the default browser.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d "${TMPDIR:-/tmp}/grader-passkey.XXXXXX")
trap 'rm -rf "$work"' EXIT
app="$work/Grader Passkey Proof.app"
mac="$app/Contents/MacOS"
mkdir -p "$mac"
cp desktop/Info.plist "$app/Contents/Info.plist"
plutil -replace CFBundleIdentifier -string io.rxlab.ai-grader.passkey-proof "$app/Contents/Info.plist"
go build -buildvcs=false -o "$mac/grader-service" ./internal/passkey/testdata/probe
xcrun swiftc -module-cache-path "$work/swift-modules" -o "$mac/AI Grader" desktop/UpdateLaunch.swift desktop/main.swift
bun --no-env-file build ui/src/api/passkeys.ts --target=browser --outfile="$work/client.js"
codesign --force -s - "$mac/grader-service"
codesign --force -s - "$app"
node internal/passkey/testdata/packaged.cjs "$work" "$mac/AI Grader"
