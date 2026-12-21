# Private binary releases and container packaging

The `Vikunja integration releases` workflow (`container-image.yml`) has three explicit
operations. All run exclusively on GitHub-hosted runners. Workflow and helper
sources are maintained in `SCRIPTS/githubactions/vikunja-safrano9999`.

## 1. Publish binaries

Select `operation=binaries` and an unused `binary_version`, for example
`2026.11.4`, on the intended source branch. The workflow:

- Runs the source regression tests.
- Uses the upstream Dockerfile's frontend/API builders to compile static
  `linux/amd64` and `linux/arm64` binaries with the embedded frontend.
- Checks ELF architecture and executes `version` for both binaries; arm64 uses
  QEMU on the hosted runner.
- Publishes a GitHub release tagged `v2.9.1-safrano.2026.11.4` at the
  exact source commit. Each architecture gets a `.tar.gz` containing `vikunja`,
  `LICENSE` and the builder's CA certificates. `manifest.json` records source,
  version and archive/binary hashes; `SHA256SUMS` lists archive checksums.

Assets are attached while the release is a draft. It is published only after
all assets are uploaded. Existing releases and tags are never overwritten.
The binary operation does not publish a container image.

## 2. Package an existing release

Select `operation=image`, the existing `binary_version`, and optionally an
unused `image_tag`. The image tag defaults to the binary version.

This job downloads the amd64 release asset, checks its source commit against
the release tag, checks its version/architecture/checksums, and packages it with
`.github/scripts/Dockerfile.prebuilt`. It does not install Go, build the frontend,
or compile Vikunja. Missing or invalid releases fail explicitly; there is no
fallback compilation. The image remains amd64-only.

The existing isolated PostgreSQL upgrade, MCP and restart tests run before
publishing `ghcr.io/safrano9999/vikunja-safrano9999:<image_tag>` and `:latest`.
The API version must match the selected binary release. Repository and package
visibility remain private.

To repackage the same binaries after an image-only change, reuse `binary_version`
and choose a new `image_tag`. The image version describes that packaging release;
the API continues reporting its original binary version. OCI labels record both
the binary source commit and the packaging workflow commit.

Code, frontend or embedded-version changes require a new binary release. Release
assets are the reusable source; the verification operation keeps its candidate in short-lived Actions artifacts. This workflow performs no infrastructure update. Local
image adoption remains a separately requested Smart1 operation.

## Verify a candidate

Select `operation=verify` to build both binaries and the amd64 image on the hosted runners. The workflow upgrades a disposable copy of the previous release, checks the API, and restarts the candidate. Download the tested binaries and image from the workflow artifacts.
