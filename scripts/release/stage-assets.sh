#!/bin/bash
set -euo pipefail
: "${TAG:?}" "${OUTPUT:?}" "${GITHUB_REPOSITORY:?}" "${GH_TOKEN:?}"
# Semantic-release owns the release and its notes. Reruns can replace staged
# assets on the same tag until the stable promotion gate has accepted them.
gh release upload "$TAG" --repo "$GITHUB_REPOSITORY" --clobber \
  "$OUTPUT"/grader-darwin-{arm64,amd64} \
  "$OUTPUT"/{AI-Grader-macOS-universal.zip,SHA256SUMS,SHA256SUMS.sig,appcast.xml}
