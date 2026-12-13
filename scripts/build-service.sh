#!/bin/bash
set -euo pipefail
# New callers supply OS ARCH OUT [RECORD]. Preserve ARCH OUT [RECORD].
target=
case "${1:-}" in darwin|windows|linux) target=$1; shift ;; esac
arch=${1:?architecture required}
out=${2:?output path required}
record=${3:-}
if [[ -z "$record" ]]; then
    record=$(mktemp)
    trap 'rm -f "$record"' EXIT
    python3 scripts/local-build-record.py > "$record"
fi
if [[ "$arch" == native ]]; then
    target=${target:-$(go env GOOS)}
    arch=$(go env GOARCH)
fi
case "$arch" in arm64) goarch=arm64 ;; x86_64|amd64) goarch=amd64 ;; *) exit 2 ;; esac
target=${target:-darwin}
if [[ ${GRADER_WEB_BUILT:-} != 1 || ! -s web/dist/index.html ]]; then
    make ui
fi
encoded=$(python3 -c 'import base64,json,sys; d=json.load(open(sys.argv[1])); assert all(k in d for k in ("version","commit","channel","build","notesVersion","notes")); print(base64.b64encode(json.dumps(d,ensure_ascii=False).encode()).decode())' "$record")
github_client_id=${GRADER_GITHUB_CLIENT_ID:-}
ldflags="-s -w -X github.com/sirily11/ai-grader/internal/buildinfo.encoded=$encoded"
if [[ -n "$github_client_id" ]]; then
    if [[ ! "$github_client_id" =~ ^[A-Za-z0-9._-]+$ ]]; then
        echo "GRADER_GITHUB_CLIENT_ID must be a GitHub OAuth Client ID." >&2
        exit 2
    fi
    ldflags+=" -X main.githubClientID=$github_client_id"
fi
CGO_ENABLED=0 GOOS="$target" GOARCH="$goarch" go build -trimpath -ldflags "$ldflags" -o "$out" .
