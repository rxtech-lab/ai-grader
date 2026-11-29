#!/bin/bash
set -euo pipefail
dest=${1:?Sparkle destination required}
mkdir -p "$dest"
url=https://github.com/sparkle-project/Sparkle/releases/download/2.10.1/Sparkle-for-Swift-Package-Manager.zip
curl -fsSL --retry 3 "$url" -o "$dest/framework.zip"
(cd "$dest" && echo '4c2e48a3e50ebcc2c88a58a4c7264a1a99c3c31857ce754357afb9cdb323022a  framework.zip' | shasum -a 256 -c -)
ditto -x -k "$dest/framework.zip" "$dest"
test -x "$dest/bin/sign_update"
test -d "$dest/Sparkle.xcframework"
