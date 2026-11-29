#!/bin/bash
set -euo pipefail
umask 077
: "${BUILD_CERTIFICATE_BASE64:?}" "${P12_PASSWORD:?}" "${SIGNING_CERTIFICATE_NAME:?}" "${APPLE_ID:?}" "${APPLE_ID_PWD:?}" "${APPLE_TEAM_ID:?}" "${SPARKLE_KEY:?}"
: "${BUILD_RECORD:?}" "${SPARKLE_DIR:?}" "${GITHUB_REPOSITORY:?}" "${OUTPUT:?}"
scratch=$(mktemp -d)
keychain="$scratch/grader.keychain-db"
pass=$(openssl rand -hex 32)
original_keychains=()
while IFS= read -r path; do original_keychains+=("$path"); done < <(security list-keychains -d user | sed -E 's/^[[:space:]]*"(.*)"[[:space:]]*$/\1/')
cleanup() {
  if (( ${#original_keychains[@]} )); then security list-keychains -d user -s "${original_keychains[@]}"; fi
  security delete-keychain "$keychain" 2>/dev/null || true
  rm -rf -- "$scratch"
}
trap cleanup EXIT
security create-keychain -p "$pass" "$keychain"
security set-keychain-settings -lut 21600 "$keychain"
security unlock-keychain -p "$pass" "$keychain"
security list-keychains -d user -s "$keychain" ${original_keychains[@]+"${original_keychains[@]}"}
python3 -c 'import base64,os,sys; open(sys.argv[1],"wb").write(base64.b64decode("".join(os.environ["BUILD_CERTIFICATE_BASE64"].split()),validate=True))' "$scratch/cert.p12"
security import "$scratch/cert.p12" -k "$keychain" -P "$P12_PASSWORD" -T /usr/bin/codesign
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$pass" "$keychain" >/dev/null
security find-identity -v -p codesigning "$keychain" | grep -F -- "$SIGNING_CERTIFICATE_NAME" >/dev/null
xcrun notarytool store-credentials grader-ci --keychain "$keychain" --apple-id "$APPLE_ID" --password "$APPLE_ID_PWD" --team-id "$APPLE_TEAM_ID"

sign() {
  codesign --force --sign "$SIGNING_CERTIFICATE_NAME" --keychain "$keychain" --options runtime --timestamp "$@"
}
notarize() {
  xcrun notarytool submit "$1" --keychain "$keychain" --keychain-profile grader-ci --wait --timeout 40m --output-format json > "$scratch/notary.json"
  python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print("Notary submission",d["id"],d["status"]); sys.exit(d["status"]!="Accepted")' "$scratch/notary.json"
}
sparkle_sign() { printf '%s\n' "$SPARKLE_KEY" | "$SPARKLE_DIR/bin/sign_update" --ed-key-file - "$@"; }

# The credential directory remains owner-only. The distributed app must also
# be executable by other local users when installed in /Applications.
umask 022
mkdir -p "$OUTPUT" "$scratch/cli"
app="$scratch/AI Grader.app"
make desktop APP_OUT="$app" ARCHS="arm64 x86_64"
for arch in arm64 amd64; do
  binary="$scratch/cli/grader-darwin-$arch"
  scripts/build-service.sh "$arch" "$binary" "$BUILD_RECORD"
  sign "$binary"
  cp "$binary" "$OUTPUT/"
done
ditto -c -k --keepParent "$scratch/cli" "$scratch/cli.zip"
notarize "$scratch/cli.zip"

framework="$app/Contents/Frameworks/Sparkle.framework"
version="$framework/Versions/Current"
for xpc in "$version"/XPCServices/*.xpc; do sign --preserve-metadata=entitlements "$xpc"; done
sign --preserve-metadata=entitlements "$version/Updater.app"
sign "$version/Autoupdate"
sign "$framework"
sign "$app/Contents/MacOS/grader-service"
sign "$app"
codesign --verify --strict --deep --verbose=2 "$app"
ditto -c -k --sequesterRsrc --keepParent "$app" "$scratch/notarize-app.zip"
notarize "$scratch/notarize-app.zip"
xcrun stapler staple "$app"
xcrun stapler validate "$app"
archive="$OUTPUT/AI-Grader-macOS-universal.zip"
ditto -c -k --sequesterRsrc --keepParent "$app" "$archive"
sig=$(sparkle_sign -p "$archive")
python3 scripts/release/release.py feed --record "$BUILD_RECORD" --folder "$OUTPUT" --signature "$sig"
sparkle_sign --disable-signing-warning "$OUTPUT/appcast.xml"
python3 scripts/release/release.py checksums --record "$BUILD_RECORD" --folder "$OUTPUT"
sparkle_sign -p "$OUTPUT/SHA256SUMS" > "$OUTPUT/SHA256SUMS.sig"
