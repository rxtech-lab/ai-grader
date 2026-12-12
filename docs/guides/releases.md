---
slug: guides/releases
title: macOS releases and updates
description: Build, sign, stage, verify and promote AI Grader releases
---

# macOS releases and updates

**Check** builds the UI, exercises the setup dialog, tests and vets the Go service, and builds the desktop app on each push. Separate jobs build and smoke-test the Linux arm64 and amd64 grading images on their native architectures.

The embedded build record contains the version, full source commit, channel, build number, notes version and bundled notes. Push builds identify their commit and include the most recently published source release notes. An empty notes version means the repository has no published release. Release builds embed the exact source tag and its body. The build number is twice the full commit count, plus one for a release. Run `grader --build-info` or the desktop bundle executable with `--build-info` to inspect the installed record offline.

## Configure distribution

The x64 Windows prototype has a separate local test-signing build. From a Visual Studio Developer PowerShell prompt, run `./scripts/build-windows.ps1`. Supply `-BuildRecord` to package a particular build and `-CertificateThumbprint` to select an existing prototype signing certificate. The package maps the build counter to the last three components of its four-part version. For an upgrade test, install two ascending builds signed by the same certificate. The Windows CI artifact contains the MSIX and the public test certificate.

The `rxtech-lab/ai-grader` repository holds the tagged source and GitHub Releases. Its public GitHub Pages site serves the signed update feed and downloads. The desktop app fetches them without GitHub credentials. The stable feed is [AI Grader’s appcast](https://rxtech-lab.github.io/ai-grader/appcast.xml).

The repository’s Pages publishing source is **GitHub Actions**. Before staging, the publication workflow verifies that Pages is public and matches the app’s update URL. The workflow uploads a freshly assembled site containing the signed release files. The versioned download path is `/ai-grader/releases/<tag>/` on `rxtech-lab.github.io`.

Configure these Actions secrets on the source repository.

| Secret | Purpose |
| --- | --- |
| `RELEASE_TOKEN` | Allow semantic-release to create a tag and a published release in this repository and trigger its publication workflow. Authorize the credential for the organization that owns the repository. |
| `BUILD_CERTIFICATE_BASE64`, `P12_PASSWORD`, `SIGNING_CERTIFICATE_NAME` | Import the Developer ID Application identity into the temporary CI keychain. |
| `APPLE_ID`, `APPLE_ID_PWD`, `APPLE_TEAM_ID` | Submit builds to Apple's notary service and verify the expected Developer ID team. |
| `SPARKLE_KEY` | Grader's private Ed25519 update signing key. Commit the corresponding public key in `macos/SparklePublicKey.txt`. Verification reads this trusted checkout key independently of the downloaded app. |

The publication workflow uses its built-in token to attach assets to the same release, update the `updates` branch and push the image to GHCR. The runner image is `ghcr.io/rxtech-lab/ai-grader/runner`. On first publication, an organization administrator selects **Public** in its package settings. The source repository’s Actions jobs need write access to the package. Anonymous pulls for both architectures must pass before promotion. [GitHub package visibility](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility)

**Publish grading runner preview** builds both architectures and publishes a `preview-<toolchain-hash>` tag. Maintainers can dispatch it or push a `runner-preview-*` Git tag. Stable promotion manages `latest`.

## Publish and verify

Dispatch **Create Release** on `main`. Semantic-release determines the next stable tag from conventional commits. **Publish verified distributions** checks out the tagged source and stages the signed standalone Intel and Apple Silicon binaries, a notarized and stapled universal app archive, signed checksums and a signed candidate appcast. These six files are copied to that tag’s Pages directory. Existing signed versions and the previous stable feed are included in the deployment. The runner image is published under the same version tag.

Separate Intel and Apple Silicon jobs anonymously download the exact public assets. They check byte lengths, SHA-256, the trusted Ed25519 key, the Developer ID team, notarization, the app's stapled ticket and Gatekeeper acceptance. They compare the native CLI, service, and app build records to the source release and check the bundle feed URL and public key. Native Linux jobs pull the versioned image anonymously by digest and execute the toolchain fixtures.

After all checks succeed, the serialized workflow updates the image's `latest` tag and records the signed appcast in the `updates` branch. It deploys that feed to the root of GitHub Pages and reads the published bytes back from the URL embedded in the app. [Sparkle publishing](https://sparkle-project.org/documentation/publishing/)

If staging or promotion is interrupted, retry **Publish verified distributions** for the same published source tag. To pick up a preflight fix, dispatch it from `main` with the existing tag. Preflight uses the dispatched workflow revision and verifies the current signed feed with the public key from that tag. The final job rechecks the source notes, the byte-identical artifacts approved on both Macs, the image digest, the current feed version and its build number. An already promoted tag reuses its public artifacts. A delayed older publication cannot advance either stable pointer.

To exercise the release checks locally, run `python3 -B scripts/release/test-gate.py`. Setting `SPARKLE_DIR` to the extracted pinned distribution also exercises Sparkle's feed signer with a disposable test key.
