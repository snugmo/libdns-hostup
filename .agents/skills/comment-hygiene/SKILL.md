---
name: comment-hygiene
description: Audit and clean over-commented code — remove bug narratives, line-narration, and duplicated architecture docs while keeping API documentation and non-obvious constraints. Use when a codebase feels chatty, or after large agent-generated contributions.
---

# Comment Hygiene Sweep

Comments should carry only what the code cannot: API documentation, contract
warnings, and non-obvious "why"s. Everything else is noise that rots.

## When to use

- After large agent-generated or bulk contributions
- When comments paraphrase code, tell bug stories, or duplicate `docs/`

## Process

1. **Baseline**: run the project's standard checks (build, test, lint, format)
   and confirm they are green. A hygiene sweep must not change behavior.
2. **Inventory** comments per file: source, tests, and config/workflow headers.
3. **Classify and edit** using the remove/keep lists below.
4. **Verify**: re-run the baseline checks; confirm the diff touches comment
   lines only (for compiled languages, formatter-clean is a good proxy).
5. **Commit separately** as a docs/chore change so the sweep is easy to review
   and revert as one unit.

## Remove

- **Bug narratives** — "before the fix, X used to Y and panicked". That story
  belongs in the commit message and git history, not the source. For regression
  tests, one line suffices: `TestX is a regression test: <what it must now do>`.
- **Line-narration** — comments restating the next line of code
  (`# Handle rate limiting` above an `if resp.StatusCode == 429`).
- **Duplicated architecture docs** — long file or workflow headers re-explaining
  rationale that lives in `docs/`. Replace with a short summary plus a pointer
  ("Rationale: docs/ci.md").
- **Verbose doc comments** — keep the substance, cut the wordage. A
  multi-paragraph explanation of a five-line function is a smell.

## Keep

- **Doc comments** on functions and types — especially exported API; that is
  documentation for users.
- **Contract warnings** — concurrency safety, idempotency, rate limits,
  required call ordering.
- **Non-obvious "why"s** — library quirks and workarounds, platform gotchas
  (e.g. CLI tools needing an explicit token in CI), cryptic pipelines.
- **Pointers** to where the full rationale lives (docs/, ADRs, issues).

## Litmus tests

- Would a future reader be surprised if this comment were gone? No → remove.
- Does it tell a story that belongs in git history? Yes → remove.
- Does it explain *why*, not *what*? Keep.

## Origin

Distilled from the v0.3.1-era sweep of `github.com/libdns/hostup` (commit
`edb5671`): 218 comment lines removed across Go source, tests, and GitHub
workflow headers, with zero behavior changes.