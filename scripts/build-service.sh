#!/bin/bash
set -euo pipefail
arch=${1:?architecture required}
out=${2:?output path required}
record=${3:-}
if [[ -z "$record" ]]; then
    record=$(mktemp)
    trap 'rm -f "$record"' EXIT
    python3 scripts/local-build-record.py > "$record"
fi
target=darwin
if [[ "$arch" == native ]]; then
    target=$(go env GOOS)
    arch=$(go env GOARCH)
fi
case "$arch" in arm64) goarch=arm64 ;; x86_64|amd64) goarch=amd64 ;; *) exit 2 ;; esac
encoded=$(python3 -c 'import base64,json,sys; d=json.load(open(sys.argv[1])); assert all(k in d for k in ("version","commit","channel","build","notesVersion","notes")); print(base64.b64encode(json.dumps(d,ensure_ascii=False).encode()).decode())' "$record")
CGO_ENABLED=0 GOOS="$target" GOARCH="$goarch" go build -trimpath -ldflags "-s -w -X github.com/sirily11/ai-grader/internal/buildinfo.encoded=$encoded" -o "$out" .
