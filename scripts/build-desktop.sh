#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ ${GRADER_WEB_BUILT:-} != 1 || ! -s web/dist/index.html ]]; then make ui; fi
export GRADER_WEB_BUILT=1
out=${APP_OUT:-"$PWD/dist/AI Grader.app"}
mkdir -p "$(dirname "$out")"
work=$(mktemp -d "$(dirname "$out")/.grader-build.XXXXXX")
trap 'rm -rf "$work"' EXIT
app="$work/AI Grader.app"
mac="$app/Contents/MacOS"
mkdir -p "$mac" "$app/Contents/Resources" "$app/Contents/Frameworks"
cp macos/Info.plist "$app/Contents/Info.plist"
record=${BUILD_RECORD:-}
if [[ -z "$record" ]]; then
    record="$work/build.json"
    python3 scripts/local-build-record.py > "$record"
fi
node web/scripts/render-native-release-notes.mjs "$record" "$app/Contents/Resources/Credits.html"
sparkle=${SPARKLE_DIR:-}
if [[ -z "$sparkle" ]]; then
    sparkle="$work/sparkle"
    scripts/release/fetch-sparkle.sh "$sparkle"
fi
framework="$(cd "$sparkle/Sparkle.xcframework/macos-arm64_x86_64" && pwd)"
ditto "$framework/Sparkle.framework" "$app/Contents/Frameworks/Sparkle.framework"
repository=${GITHUB_REPOSITORY:-rxtech-lab/ai-grader}
owner=${repository%/*}
feed=${FEED_URL:-"https://$owner.github.io/${repository#*/}/appcast.xml"}
python3 - "$record" "$app/Contents/Info.plist" "$feed" <<'PY'
import base64,json,pathlib,plistlib,re,sys
record=json.load(open(sys.argv[1]))
p=pathlib.Path(sys.argv[2])
plist=plistlib.loads(p.read_bytes())
version=record["version"]
short=version.removeprefix("v") if record["channel"]=="release" else "0.0.0"
if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+",short): raise SystemExit("invalid stable release version")
key=pathlib.Path("macos/SparklePublicKey.txt").read_text().strip()
if len(base64.b64decode(key,validate=True))!=32: raise SystemExit("invalid Grader signing key")
if record["channel"]=="release" and not sys.argv[3].startswith("https://"): raise SystemExit("release requires a stable HTTPS feed")
plist.update(GraderVersion=version,GraderBuildChannel=record["channel"],CFBundleShortVersionString=short,CFBundleVersion=str(record["build"]),CFBundleIconFile="Grader.icns",
    SUPublicEDKey=key,SURequireSignedFeed=True,SUVerifyUpdateBeforeExtraction=True,SUEnableAutomaticChecks=False,SUAllowsAutomaticUpdates=False)
if sys.argv[3]: plist["SUFeedURL"]=sys.argv[3]
p.write_bytes(plistlib.dumps(plist))
PY
icons="$work/Grader.iconset"
mkdir "$icons"
for size in 16 32 128 256 512; do
    sips -z "$size" "$size" web/src/assets/grader-icon.png --out "$icons/icon_${size}x$size.png" >/dev/null
    pixels=$((2*size))
    sips -z "$pixels" "$pixels" web/src/assets/grader-icon.png --out "$icons/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$icons" -o "$app/Contents/Resources/Grader.icns"
arches=${ARCHS:-$(uname -m)}
services=()
launchers=()
for arch in $arches; do
    scripts/build-service.sh "$arch" "$work/grader-$arch" "$record"
    swift_flags=(--package-path macos --scratch-path "$work/swift-$arch" -c release --arch "$arch" --product AIGrader
        -Xswiftc -F -Xswiftc "$framework" -Xlinker -F -Xlinker "$framework"
        -Xlinker -rpath -Xlinker @executable_path/../Frameworks)
    swift build "${swift_flags[@]}"
    bin=$(swift build "${swift_flags[@]}" --show-bin-path)
    # SwiftPM stamps the deployment target as the SDK version. macOS then runs the app with the
    # legacy design, so record the real SDK to opt into Liquid Glass while keeping macOS 14 support.
    vtool -set-build-version macos 14.0 "$(xcrun --sdk macosx --show-sdk-version)" -replace \
        -output "$work/desktop-$arch" "$bin/AIGrader"
    services+=("$work/grader-$arch")
    launchers+=("$work/desktop-$arch")
done
lipo -create "${services[@]}" -output "$mac/grader-service"
lipo -create "${launchers[@]}" -output "$mac/AI Grader"
codesign --force --sign - "$mac/grader-service"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"
if [[ -e "$out" ]]; then
    if [[ -L "$out" || "$(plutil -extract CFBundleIdentifier raw -o - "$out/Contents/Info.plist" || true)" != "io.rxlab.ai-grader" ]]; then
        echo "Choose an empty output path or an existing Grader build." >&2
        exit 1
    fi
    mv "$out" "$work/previous.app"
fi
if ! mv "$app" "$out"; then
    if [[ -d "$work/previous.app" ]]; then mv "$work/previous.app" "$out"; fi
    exit 1
fi
echo "Built $out"
