# CI

`.github/workflows/ci.yaml` runs on every push to `main` and is the standing gate for the branch. This document holds the rationale for its configuration; keep it in sync when the workflow changes.

## Jobs

| Job | What it runs | When |
|---|---|---|
| `test` | `go test ./...` (unit tests, httptest-mocked, no network) | always |
| `lint` | golangci-lint v2.15.0 with the repo's `.golangci.yml` | always |
| `integration-tests` | `go test -tags=integration ./...` against the live HostUp API | after `test`; the suite self-skips when `HOSTUP_API_TOKEN` is not set |

The integration job is not gated, because the `secrets` context cannot be referenced in job-level or step-level `if` expressions (job-level: "Unrecognized named-value: 'secrets'"). The token reaches the suite only through the step's `env:` block, and every tagged test calls `t.Skip()` when it is empty — so without the secret the job is green, with all 14 tests skipped, and it gates nothing.

## Configuration choices

- **Runner pinned to `ubuntu-26.04`** — `ubuntu-latest` is a moving target (migrated to 26.04 in stages from 2026-10-19; github.com/actions/runner-images#14748). The gate ran on `ubuntu-24.04` and was deliberately moved to 26.04 on 2026-12-03: any change to the OS/kernel/toolchain under the tests should be a reviewed, dated change rather than a silent one.
- **Actions pinned to commit SHAs** — a mutable tag on a third-party repo is a supply-chain hole; the SHA makes each run auditable down to the exact action code that ran. The tag each SHA came from is kept in the trailing `# vN` comment next to it in the workflow. Re-pinning is a deliberate, reviewed change.
- **`persist-credentials: false`** on checkouts — nothing in the workflow pushes to the git remote, so the `GITHUB_TOKEN` never sits in `.git/config` inside a workspace.
- **`permissions: contents: read`** — least privilege; the workflow only reads source.
- **`go-version-file: go.mod`** — the toolchain follows the module's `go` directive instead of a version hardcoded in the workflow.
- **No secrets in any `if` expression** — the `secrets` context is unavailable there, so the integration job cannot be gated on the token's presence. The job runs unconditionally and relies on the suite's self-skip instead (see the table above).
