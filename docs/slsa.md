# SLSA posture

This module targets **SLSA Build Level 3 compatibility**: it does not produce a
build artifact of its own, but it is set up so that a SLSA Build L3-compliant
build *consuming* it can confidently establish a chain of trust back to this
source. This document records what that means, what the repo already does, and
what a downstream build would need.

## Position

`github.com/libdns/hostup` is a **source-only Go library**. The release workflow
produces an SPDX SBOM and a GitHub Release; it compiles no binary and builds no
package. SLSA Build levels attest the provenance of a *build that produces an
artifact*, so this module **does not claim a SLSA Build level for itself** —
there is no built artifact to attest. What it does claim is that its own release
workflow meets the Build L3 properties that apply to the one artifact it does
produce (the SBOM), and that it gives consumers a strong basis to trust the
source they pull in.

## The key fact for consumers

**SLSA Build Level 3 is a property of the build that produces the consumer's
artifact — supplied by the consumer's build platform and process. It places no
requirements on the dependencies that build consumes.**

So **nothing in this library needs to change for a downstream build to be SLSA
Build L3-compliant.** A consumer running an L3-capable platform (GitHub Actions
hosted runners with `actions/attest-build-provenance`, parameterless
version-controlled build instructions) can be L3-compliant while depending on
this module. SLSA treats dependency integrity as a complementary concern (SBOMs,
checksums), not a Build-level requirement.

## What this library provides to make such a build *confident*

- **Source integrity via the Go ecosystem** — the module version a consumer pins
  is recorded by hash in their `go.sum` and verified against `sum.golang.org` on
  every build. This is the primary guarantee and it is strong; it does not depend
  on anything this repo does at release time.
- **A signed SBOM of the module's dependencies** — each release attaches an SPDX
  SBOM (`sbom.spdx.json`), signs it with a platform (OIDC/Fulcio) attestation via
  `actions/attest`, and **self-verifies** the published attestation after publish
  (`gh attestation verify`, pinned to the release workflow), so a broken chain
  fails the release rather than being discovered downstream.
- **Release hygiene backing the provenance** — tagged releases; SHA-pinned,
  least-privilege CI (`permissions: {}` + per-job grants); `go mod verify` before
  tests and the SBOM scan (catches module-cache tampering, so the scanned
  dependency bytes match `go.sum`); Dependabot keeping pins fresh with a cooldown.

## SLSA Build L3 requirements mapped to this repo

SLSA v1.2 splits Build L3 between the **producer** (this repo) and the **build
platform** (GitHub Actions). The rows below describe the release workflow and the
SBOM it attests — the only artifact produced here.

| Requirement | Degree | Who | This repo |
|---|---|---|---|
| Choose an appropriate (L3-capable) build platform | producer | repo | ✅ GitHub Actions hosted runners |
| Follow a consistent build process | producer | repo | ✅ workflows versioned in git, tagged releases |
| Distribute provenance | producer | repo | ✅ SBOM attestation in GitHub's store + release asset |
| Provenance exists (output identified by digest) | platform | GitHub | ✅ binds `sbom.spdx.json` by digest |
| Provenance is authentic (platform-signed) | platform | GitHub | ✅ `actions/attest` signs via OIDC |
| Provenance is unforgeable (platform-generated, not injectable by build steps) | platform | GitHub | ✅ generated in the control plane; build steps cannot forge it |
| Isolation: isolated / ephemeral build environment | platform | GitHub | ✅ hosted runners are provisioned per build |

The one property a source-only library cannot satisfy is the implicit premise of
a Build level: **a built artifact to attest.** That is inherent to a library, not
a gap to close.

## Optional strengthenings (not required for a consumer's L3 build)

- **Signed release tags** — would let a consumer cryptographically verify that a
  given source release came from the maintainer. Deepens the provenance chain but
  is not part of SLSA Build L3. (Backlog item; needs a signing key.)
- **A literal SLSA build-provenance statement about this library** — the release
  workflow already publishes a source archive of the tagged commit and attests it
  (with the SBOM as predicate, via `actions/attest`); extending that to a full
  `attest-build-provenance` statement would add little, because Go consumers fetch
  source from the module proxy, not such an archive.
- **Branch protection + signed commits** — SLSA *Source Track* concerns; they
  strengthen source-control integrity. Platform settings, not workflow changes.

## What this does NOT claim

- That this module *is* a SLSA Build L3 artifact — it builds nothing to attest.
- That it audits or certifies a consumer's build — the consumer's platform and
  process carry that. This repo only guarantees the integrity and provenance of
  *its own* source and dependency metadata.
