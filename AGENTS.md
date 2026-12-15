# AGENTS.md

## Project Overview

Standalone libdns DNS provider for **HostUp** (hostup.se). Implements all four libdns interfaces (`RecordGetter`, `RecordAppender`, `RecordSetter`, `RecordDeleter`) via the HostUp API. Used by `github.com/caddy-dns/hostup` as the underlying DNS provider.

**Status**: Complete. 68 unit tests, 14 integration tests against real HostUp API via `-tags=integration`.

## Commands

| Task | Command |
|------|---------|
| Build | `go build ./...` |
| Vet | `go vet ./...` |
| Format | `gofmt -w .` |
| Tidy deps | `go mod tidy` |
| Test | `go test -v ./...` (68 tests, ~1.1s) |
| Integration | `HOSTUP_API_TOKEN=xxx go test -v -tags=integration ./...` (14 tests, ~15s) |
| Lint | `/go/bin/golangci-lint run` (v2.15.0, go1.27.4) |

## Architecture

Go module (~3170 lines total, ~2203 lines of tests):

| File | Lines | Purpose |
|------|-------|---------|
| `provider.go` | 284 | Standalone `Provider` struct with `APIToken`/`*APIClient` fields; `ensureClient()` for lazy init; all 4 libdns interface methods; `SetRecords` follows the libdns RRset contract (name+type matching via `pairKeyInput`/`pairKeyStored`, in-place update via `applySetRecord`, parity deletion via `deleteStaleRecords`); `DeleteRecords` matches name+type+value via the MX-aware `matchesStoredRecord()` predicate (dot-insensitive name match); interface guards |
| `client.go` | 231 | `APIClient` — HTTP client with Bearer auth, JSON handling, retry logic (429/5xx, body rebuilt per attempt via `resetBody()`), RFC 7807 `ProblemDetails` errors |
| `records.go` | 283 | Record type mapping: `toLibdnsRecord()` returns type-specific structs (Address, TXT, CNAME, MX, etc.); `toHostupRecord()` with type-switch; `parseIP()`, `parseSRV()`/`splitSRVName()`, `parseCAA()`, `parseMXValue()` helpers; `hostupRecord` API struct |
| `zone.go` | 169 | `normalizeZone()` canonicalization; zone resolution (`getZoneID()` with in-memory cache, URL-encoded query), CRUD: `getRecords()`, `createRecord()`, `updateRecord()`, `deleteRecord()` |
| `*_test.go` | 1560 | Unit tests with `httptest.Server` mocks (68 tests total) |
| `integration_test.go` | 643 | Integration tests against real HostUp API (14 tests, `-tags=integration`); every record-creating test registers a `t.Cleanup` name-sweep, and the ACME test covers the certmagic renewal path (new token via `SetRecords`) |

### Dependency chain

```
libdns (core)  ←  this module (github.com/libdns/hostup)
```

This module implements the libdns interfaces directly. No template or adapter layer — `Provider` is self-contained with lazy `ensureClient()` initialization.

### Key types

- **`Provider`** — standalone struct with `APIToken` and `*APIClient` fields, implements all 4 libdns interfaces
- **`APIClient`** — HTTP client with retry logic, zone cache, JSON request/response handling
- **`hostupRecord`** — API record struct matching HostUp JSON format
- **`zoneCache`** — thread-safe in-memory cache for zone name → ID mappings
- **`ProblemDetails`** — RFC 7807 error response struct

### Record conversion

`toLibdnsRecord()` returns type-specific structs per libdns spec:
- `A`/`AAAA` → `libdns.Address` (using `netip.Addr`)
- `TXT` → `libdns.TXT`
- `CNAME` → `libdns.CNAME`
- `MX` → `libdns.MX` (with `Preference` field)
- `NS` → `libdns.NS`
- `SRV` → `libdns.SRV` (with `Service`, `Transport`, `Priority`, `Weight`, `Port` fields; `splitSRVName()` strips the `_service._proto` labels from the stored FQDN)
- `CAA` → `libdns.CAA` (parsed from `"flags tag \"value\"" ` format)
- Fallback: `libdns.RR` for unsupported types (PTR, SOA, SPF, etc.)

## Conventions & Gotchas

- **Go 1.27.4** — module requires Go 1.27+.
- **`libdns` at `v1.1.1`** — `Record` is an interface with `RR() RR` method. `RR` struct has `Name`, `TTL`, `Type`, `Data` fields (no `ID`, no `Value`).
- **HostUp uses zone IDs, not names** — every operation requires resolving zone name → ID first.
- **Zone cache is in-memory only** — no TTL or eviction; safe for single-process usage.
- **Zone normalization** — `normalizeZone()` trims a trailing dot and lowercases at every libdns entry point and in `getZoneID()`. Callers such as certmagic pass SOA-derived zones with a trailing dot, but HostUp stores bare, dot-less names, so name matching uses `normalizeName()` (trailing-dot-insensitive). Without this, DNS-01 cleanup silently matched nothing and left `_acme-challenge` records behind.
- **`SetRecords` matches on (name, type), not value** — per the libdns `RecordSetter` contract (RFC 9499), for each (name, type) pair in the input, the input records become the sole members of that RRset in the zone: a stored record of the same pair is updated in place (PUT), and any remaining stored records of the pair are deleted. The value is what is being set, not part of the match key — matching on value created a duplicate for every changed value and left stale `_acme-challenge` TXT records behind on every certmagic renewal. Input names are zone-relative (or dot-terminated FQDNs) and are absolutized against the zone (`pairKeyInput`); stored names are bare FQDNs and used as-is (`pairKeyStored`), since `AbsoluteName` would double-append the zone to an already-bare FQDN. `DeleteRecords` still matches name+type+value, where the value identifies which record to remove.
- **`ensureClient()` lazy init** — `APIClient` is created on first call, not at construction time.
- **Tests inject mock clients** — set `p.client` directly in tests (unexported field, same-package access).
- **Interface guards at bottom of `provider.go`** — verify `Provider` implements `RecordGetter`, `RecordAppender`, `RecordSetter`, `RecordDeleter`.
- **`toHostupRecord` handles generic RR fallback** — for types not covered by type-specific structs (PTR, SOA, SPF), uses `r.RR()` fields directly.
- **MX priority parsing** — `parseMXValue()` splits `"priority target"` format for generic RR MX records.
- **Integration tests** — require `HOSTUP_API_TOKEN` env var and `-tags=integration` build tag. Test domain read from `HOSTUP_TEST_DOMAIN` env var (default: `peach-hat.se`). Tests clean up after themselves: unique record names with nanosecond timestamps, explicit deletes in the test bodies, plus a per-test `t.Cleanup` name-sweep that retries transient API errors and fails the test if the zone is not provably clean afterwards.
- **LICENSE** — MIT, Copyright (c) 2026 Joakim Nohlgård.

## Cross-repo context

The Go module path is `github.com/libdns/hostup`, matching the `libdns` GitHub organization that defines the standard DNS provider interfaces this package implements. Note: the current checkout's git remote is `snugmo/libdns-hostup` (a personal fork); if the module is ever published from a different repo, the module path and remote must agree for `go get` to resolve. The `github.com/caddy-dns/hostup` module depends on this package as its underlying DNS provider.
