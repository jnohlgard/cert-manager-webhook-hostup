# CI and Release

This document covers the repo's CI gate and release process, including
the conventions baked into `.github/workflows/ci.yaml` and
`.github/workflows/release.yaml`.

## CI gate (ci.yaml)

Every push to `main` runs two jobs: `test` (the Go test suite) and
`lint` (golangci-lint, configured in `.golangci.yml`). The release
workflow runs the same two jobs before building a tagged release, so a
commit that passes on main passes in the release build.

## Release process (release.yaml)

Pushing a `v*.*.*` tag runs, in order: the same test and lint jobs as
CI, then the `image` job, then the `release` job.

- **image** builds the webhook for linux/amd64 and linux/arm64 (a
  multi-arch manifest list), pushes it to ghcr.io, and packages and
  pushes the Helm chart to `ghcr.io/<owner>/charts`.
- **release** publishes the GitHub Release from the annotated tag's
  message (the curated release notes). The release asset is the
  workspace-scan SBOM (see below) — no binary artifacts. The image
  and the Helm chart are the distribution.

### Build metadata

The image is stamped with build metadata — version from the tag (the
leading `v` stripped, matching the chart version), revision from the
pushed commit, created from the commit's committer time — that the
Dockerfile bakes into the binary via `-ldflags -X`. The binary reports
it in its startup log line. The created timestamp is the committer
time, not the wall clock: a re-run of the workflow for the same tag
stamps the same value, keeping the build reproducible.

### Signing

After the push, the image job signs the manifest list — and each
per-platform child manifest, via cosign `--recursive`, because an
umbrella-only signature would not match a per-arch verify — with
Sigstore keyless, then verifies the signature against the workflow's
GitHub Actions OIDC identity: the workflow *file path* at the pushed
ref (`release.yaml`, not the workflow's name — `GITHUB_WORKFLOW` is
the display name and never matches the certificate's `sub` claim), the
sub claim of the OIDC token. A release whose signature does not verify
under this identity fails the run; consumers verify against the same
identity.

### SBOM

The release job generates a workspace-scan SBOM via
`anchore/sbom-action`, which runs syft on the checked-out source tree.
For a Go project this produces an SPDX JSON document listing every
module in `go.mod`/`go.sum` (path, version, and content hash) along
with any other recognized package files. The file is uploaded as a
`sbom.spdx.json` asset on the GitHub Release.

The workspace-scan SBOM documents *build* dependencies (what the
source tree requires to compile). It is complementary to a runtime
SBOM that would come from scanning the compiled image; the latter
would require per-platform syft + `cosign attest` (see
[cosign attest](https://github.com/sigstore/cosign/blob/main/commands/attest.md))
since `sbom-action` has no OCI-attachment capability.

### SBOM attestation

After the SBOM is generated, the release job runs the
[`actions/attest`](https://github.com/actions/attest) action in SBOM
mode, which creates a Sigstore-signed in-toto attestation binding the
SBOM file (by digest) to the workflow's GitHub Actions OIDC identity.
The attestation is uploaded to GitHub's attestations API and appears
as a "Release attestation" row on the release page — a separate store
from the release assets, not a file download.

Because the attestation is signed with the same Sigstore keyless
identity that signs the image (the workflow's OIDC token), a verifier
can confirm both the image signature and the SBOM attestation come
from the same trusted workflow. Consumers can verify the attestation
with `gh attestation verify sbom.spdx.json --owner <org> --repo <repo>`.

The release job needs three permissions for this: `id-token: write`
(to mint the OIDC token for the Sigstore signing certificate),
`attestations: write` (to persist the attestation), and
`artifact-metadata: write` (for the artifact storage record).

## Workflow conventions

- **Pinned runners.** Both workflows run on `ubuntu-26.04`, not
  `ubuntu-latest`, so the gate and every release build stay on a
  deliberate, stable OS/kernel toolchain.
- **SHA-pinned actions.** Actions are pinned to commit SHAs with the
  corresponding tag in a trailing comment: a mutable tag on a
  third-party repo is a supply-chain hole, and the SHAs make each run
  auditable down to the exact action code that ran. Re-pinning is a
  deliberate, reviewed change.
- **No credential persistence.** Checkouts use `persist-credentials:
  false` because nothing in these workflows pushes to the git remote,
  so the GITHUB_TOKEN never sits in `.git/config` inside a workspace.
  (The release job's tag fetch is read-only and unauthenticated — the
  repo is public.)
