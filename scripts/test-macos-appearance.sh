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
reader_state() { "$temp/accessibility" --voiceover; }
voiceover_switch() {
    open 'x-apple.systempreferences:com.apple.Accessibility-Settings.extension?VoiceOver'
    osascript <<'APPLE'
with timeout of 15 seconds
    tell application "System Events" to tell application process "System Settings"
        repeat 12 times
            if (count of windows) > 0 then
                repeat with itemRef in entire contents of window 1
                    try
                        if role of itemRef is in {"AXCheckBox", "AXSwitch"} and ((name of itemRef as text) contains "VoiceOver" or (description of itemRef as text) contains "VoiceOver") then
                            perform action "AXPress" of itemRef
                            return true
                        end if
                    end try
                end repeat
            end if
            delay 0.4
        end repeat
    end tell
end timeout
return false
APPLE
}
welcome() {
    osascript <<'APPLE'
with timeout of 5 seconds
    tell application "System Events"
        repeat with appName in {"VoiceOver", "VoiceOver Quick Start", "System Settings", "AccessibilityUIServer"}
            if exists application process (contents of appName) then
                tell application process (contents of appName)
                    repeat with w in windows
                        repeat with b in (buttons of w whose name is in {"Use VoiceOver", "Turn On VoiceOver", "Enable VoiceOver"})
                            click b
                            return
                        end repeat
                    end repeat
                end tell
            end if
        end repeat
    end tell
end timeout
APPLE
}
restore() {
    if [[ $changed_reader == true && $(reader_state) == true ]]; then
        osascript -e 'tell application "System Events" to key code 96 using command down'
        sleep 1
        if [[ $(reader_state) == true ]]; then voiceover_switch >/dev/null || true; fi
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
    if [[ $appearance == true && $(reader_state) == false ]]; then
        osascript -e 'tell application "System Events" to key code 96 using command down'
        changed_reader=true
        sleep 2
        welcome || true
        if [[ $(reader_state) == false ]]; then
            voiceover_switch || true
            sleep 2
            welcome || true
        fi
        osascript -e 'tell application "System Settings" to quit' || true
    fi
    if [[ $appearance == false ]]; then
        GRADER_TEST_SPARKLE=1 scripts/test-packaged-passkey.sh "$app"
    else
        scripts/test-packaged-passkey.sh "$app"
    fi
    if [[ $(reader_state) == true ]]; then echo "Verified keyboard grading with VoiceOver enabled (dark appearance: $active)."
    else echo "Verified native keyboard grading (dark appearance: $active). VoiceOver was unavailable."; fi
done
