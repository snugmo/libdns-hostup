# AGENTS.md

## Project Overview

Standalone libdns DNS provider for **HostUp** (hostup.se). Implements all four libdns interfaces (`RecordGetter`, `RecordAppender`, `RecordSetter`, `RecordDeleter`) via the HostUp API. Used by `github.com/caddy-dns/hostup` as the underlying DNS provider.

**Status**: Complete. 62 unit tests, 14 integration tests against real HostUp API via `-tags=integration`.

## Commands

| Task | Command |
|------|---------|
| Build | `go build ./...` |
| Vet | `go vet ./...` |
| Format | `gofmt -w .` |
| Tidy deps | `go mod tidy` |
| Test | `go test -v ./...` (62 tests, ~0.8s) |
| Integration | `HOSTUP_API_TOKEN=xxx go test -v -tags=integration ./...` (14 tests, ~60s) |
| Lint | `/go/bin/golangci-lint run` (v2.15.0, go1.27.4) |

## Architecture

Go module (~2676 lines total, ~1821 lines of tests):

| File | Lines | Purpose |
|------|-------|---------|
| `provider.go` | 223 | Standalone `Provider` struct with `APIToken`/`*APIClient` fields; `ensureClient()` for lazy init; all 4 libdns interface methods; `findMatchingRecord()`/`findMatchingRecords()` share the MX-aware `matchesStoredRecord()` predicate (dot-insensitive name match); interface guards |
| `client.go` | 225 | `APIClient` — HTTP client with Bearer auth, JSON handling, retry logic (429/5xx, body rebuilt per attempt via `resetBody()`), RFC 7807 `ProblemDetails` errors |
| `records.go` | 241 | Record type mapping: `toLibdnsRecord()` returns type-specific structs (Address, TXT, CNAME, MX, etc.); `toHostupRecord()` with type-switch; `parseIP()`, `parseSRV()`, `parseCAA()`, `parseMXValue()` helpers; `hostupRecord` API struct |
| `zone.go` | 166 | `normalizeZone()` canonicalization; zone resolution (`getZoneID()` with in-memory cache, URL-encoded query), CRUD: `getRecords()`, `createRecord()`, `updateRecord()`, `deleteRecord()` |
| `*_test.go` | 1303 | Unit tests with `httptest.Server` mocks (62 tests total) |
| `integration_test.go` | 518 | Integration tests against real HostUp API (14 tests, `-tags=integration`) |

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
- `SRV` → `libdns.SRV` (with `Priority`, `Weight`, `Port` fields)
- `CAA` → `libdns.CAA` (parsed from `"flags tag \"value\"" ` format)
- Fallback: `libdns.RR` for unsupported types (PTR, SOA, SPF, etc.)

## Conventions & Gotchas

- **Go 1.27.4** — module requires Go 1.27+.
- **`libdns` at `v1.1.1`** — `Record` is an interface with `RR() RR` method. `RR` struct has `Name`, `TTL`, `Type`, `Data` fields (no `ID`, no `Value`).
- **HostUp uses zone IDs, not names** — every operation requires resolving zone name → ID first.
- **Zone cache is in-memory only** — no TTL or eviction; safe for single-process usage.
- **Zone normalization** — `normalizeZone()` trims a trailing dot and lowercases at every libdns entry point and in `getZoneID()`. Callers such as certmagic pass SOA-derived zones with a trailing dot, but HostUp stores bare, dot-less names, so name matching uses `normalizeName()` (trailing-dot-insensitive). Without this, DNS-01 cleanup silently matched nothing and left `_acme-challenge` records behind.
- **`ensureClient()` lazy init** — `APIClient` is created on first call, not at construction time.
- **Tests inject mock clients** — set `p.client` directly in tests (unexported field, same-package access).
- **Interface guards at bottom of `provider.go`** — verify `Provider` implements `RecordGetter`, `RecordAppender`, `RecordSetter`, `RecordDeleter`.
- **`toHostupRecord` handles generic RR fallback** — for types not covered by type-specific structs (PTR, SOA, SPF), uses `r.RR()` fields directly.
- **MX priority parsing** — `parseMXValue()` splits `"priority target"` format for generic RR MX records.
- **Integration tests** — require `HOSTUP_API_TOKEN` env var and `-tags=integration` build tag. Test domain read from `HOSTUP_TEST_DOMAIN` env var (default: `peach-hat.se`). Tests clean up after themselves (unique record names with nanosecond timestamps).
- **LICENSE** — MIT, Copyright (c) 2026 Joakim Nohlgård.

## Cross-repo context

This repo lives under the `libdns` GitHub organization, which defines standard DNS provider interfaces. The `github.com/caddy-dns/hostup` module depends on this package as its underlying DNS provider.
