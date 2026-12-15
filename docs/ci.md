# CI

`.github/workflows/ci.yaml` runs on every push to `main` and is the standing gate for the branch; `.github/workflows/release.yaml` runs on every tag push and publishes a GitHub Release for it. This document holds the rationale for both; keep it in sync when either workflow changes.

## ci.yaml

### Jobs

| Job | What it runs | When |
|---|---|---|
| `test` | `go test ./...` (unit tests, httptest-mocked, no network) | always |
| `lint` | golangci-lint v2.15.0 with the repo's `.golangci.yml` | always |
| `integration-tests` | `go test -tags=integration ./...` against the live HostUp API | after `test`; the suite self-skips when `HOSTUP_API_TOKEN` is not set |

The integration job is not gated, because the `secrets` context cannot be referenced in job-level or step-level `if` expressions (job-level: "Unrecognized named-value: 'secrets'"). The token reaches the suite only through the step's `env:` block, and every tagged test calls `t.Skip()` when it is empty — so without the secret the job is green, with all 14 tests skipped, and it gates nothing.

### Configuration choices

- **Runner pinned to `ubuntu-26.04`** — `ubuntu-latest` is a moving target (migrated to 26.04 in stages from 2026-10-19; github.com/actions/runner-images#14748). The gate ran on `ubuntu-24.04` and was deliberately moved to 26.04 on 2026-12-03: any change to the OS/kernel/toolchain under the tests should be a reviewed, dated change rather than a silent one.
- **Actions pinned to commit SHAs** — a mutable tag on a third-party repo is a supply-chain hole; the SHA makes each run auditable down to the exact action code that ran. The tag each SHA came from is kept in the trailing `# vN` comment next to it in the workflow. Re-pinning is a deliberate, reviewed change.
- **`persist-credentials: false`** on checkouts — nothing in the workflow pushes to the git remote, so the `GITHUB_TOKEN` never sits in `.git/config` inside a workspace.
- **`permissions: contents: read`** — least privilege; the workflow only reads source.
- **`go-version-file: go.mod`** — the toolchain follows the module's `go` directive instead of a version hardcoded in the workflow.
- **No secrets in any `if` expression** — the `secrets` context is unavailable there, so the integration job cannot be gated on the token's presence. The job runs unconditionally and relies on the suite's self-skip instead (see the table above).

## release.yaml

`.github/workflows/release.yaml` is triggered by a tag push matching `v*` (e.g. `v0.3.0`) and publishes a GitHub Release for the tag. The release body is the tag's message — the curated release notes. The annotated tag's message is the only reliable source for that: a lightweight tag carries no message of its own, and for those the workflow falls back to GitHub's auto-generated notes (a changelog link and a commit list) — a fallback, not a substitute.

### Jobs

| Job | What it runs | When |
|---|---|---|
| `test` | `go test ./...` | always |
| `lint` | golangci-lint v2.15.0 with the repo's `.golangci.yml` | always |
| `integration` | `go test -tags=integration ./...` | after `test`; self-skips like ci.yaml's |
| `release` | publishes the release (softprops/action-gh-release) | after `test` only |

`lint` is the only job with no dependencies; `integration` and `release` both list `needs: [test]`, mirroring ci.yaml where the integration job also waits on `test`. What matters is the gate: the unit tests must pass before a tagged commit becomes a release. The integration job mirrors ci.yaml but does not block the publish, so a tag push gets the same full picture as a push to `main`. (Flue's release job instead waits on its build job, because the release's assets come from that build; this module publishes no assets, so the only dependency is the test gate.)

### Configuration choices

- **The release body comes from the tag, not from the repo** — a step first fetches the tag object itself (`git fetch origin refs/tags/…`, because checkout brings the tag's commit but not the annotated tag object), then, if the tag is annotated, writes everything after the object header's blank line to `release-notes.md`. softprops publishes that file as the body with auto-notes off; for a lightweight tag no file is written and auto-notes stay on. The action is idempotent: re-pushing a corrected annotated tag (a typo in the notes) updates the existing release's body in place. Consequence: **cut annotated tags with the notes as the message** — `git tag -a vX.Y.Z -F notes.md --cleanup=verbatim` (without `--cleanup=verbatim`, `git tag -F` strips lines starting with `#` as comments, so Markdown section headers silently disappear from the release body); a lightweight tag gets auto-generated notes only.
- **Runner `ubuntu-26.04`, the same pin as ci.yaml** — unlike flue's release workflow (which pins `ubuntu-24.04` because it builds, signs, and attests there, and the OS under a signed build must not be a moving target), this workflow builds and signs nothing: the module is consumed through the Go module proxy and the release carries no assets. The release therefore runs on the exact toolchain the standing gate tested on.
- **`release` job `permissions: contents: write`** — the job-level block replaces the top-level `contents: read` and must list everything the job needs. The write publishes the release and subsumes the checkout's read. No `actions` (no artifacts) and no `id-token` (no signing) — the minimum the workflow needs.
- **`softprops/action-gh-release` pinned to `v3.0.6`** (`ceb6a26`, released 2026-12-13): an earlier pin (`efb3536`, v3.0.3) was carried over from flue's release workflow as a stopgap while github.com was unreachable; re-verified against the GitHub API on 2026-12-15 and updated. The other actions reuse ci.yaml's pins verbatim (checkout, setup-go, golangci-lint).
- **Shared choices** — SHA-pinned actions, `persist-credentials: false` on every checkout (nothing pushes to the git remote; the release job's tag fetch works unauthenticated because the repo is public), `go-version-file: go.mod` — same rationale as ci.yaml's, above.
