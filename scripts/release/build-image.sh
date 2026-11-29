#!/bin/bash
set -euo pipefail
: "${RUNNER_IMAGE:?}" "${TAG:?}" "${SOURCE_COMMIT:?}" "${BUILD_NUMBER:?}" "${GITHUB_REPOSITORY:?}"
docker buildx build --platform linux/amd64,linux/arm64 --push \
  --tag "$RUNNER_IMAGE:$TAG" --label "org.opencontainers.image.revision=$SOURCE_COMMIT" \
  --label "org.opencontainers.image.version=$TAG" --label "io.rxlab.grader.build=$BUILD_NUMBER" \
  --label "org.opencontainers.image.source=https://github.com/$GITHUB_REPOSITORY" runners/solidity
