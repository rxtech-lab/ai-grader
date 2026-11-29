#!/bin/bash
# Run in a disposable logged-in macOS account. Restore the original system appearance and VoiceOver state.
set -euo pipefail
app=${1:?Mac app bundle required}
: "${BROWSER_TOOLS:?directory containing the Playwright and esbuild test installation}"
temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
swiftc internal/passkey/testdata/accessibility.swift -o "$temp/accessibility"
if [[ $("$temp/accessibility" --trusted) != true ]]; then
    echo "This hosted account has not granted Accessibility to the test runner. VoiceOver and appearance interaction checks require an interactive test account."
    exit 0
fi
initial=$(osascript -e 'with timeout of 5 seconds' -e 'tell application "System Events" to tell appearance preferences to get dark mode' -e 'end timeout') || { echo "The hosted account cannot control system appearance."; exit 0; }
changed_reader=false
restore() {
    if [[ $changed_reader == true ]] && pgrep -x VoiceOver >/dev/null; then
        osascript -e 'tell application "System Events" to key code 96 using command down'
    fi
    osascript -e "tell application \"System Events\" to tell appearance preferences to set dark mode to $initial"
    rm -rf "$temp"
}
trap restore EXIT
export ESBUILD="$BROWSER_TOOLS/node_modules/.bin/esbuild"
export PLAYWRIGHT_MODULE="$BROWSER_TOOLS/node_modules/playwright"
for appearance in false true; do
    osascript -e "tell application \"System Events\" to tell appearance preferences to set dark mode to $appearance"
    active=$(osascript -e 'tell application "System Events" to tell appearance preferences to get dark mode')
    [[ $active == "$appearance" ]]
    if [[ $appearance == true ]] && ! pgrep -x VoiceOver >/dev/null; then
        osascript -e 'tell application "System Events" to key code 96 using command down'
        changed_reader=true
        sleep 2
        # A fresh account can show the VoiceOver welcome dialog before navigation starts.
        osascript -e 'tell application "System Events" to tell application process "VoiceOver" to if frontmost then key code 36' 2>/dev/null || true
    fi
    scripts/test-packaged-passkey.sh "$app"
    if pgrep -x VoiceOver >/dev/null; then echo "Verified keyboard grading with VoiceOver running (dark appearance: $active)."
    else echo "Verified native keyboard grading (dark appearance: $active). VoiceOver was unavailable."; fi
done
