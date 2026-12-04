# HostUp Provider for libdns

[![Go Reference](https://pkg.go.dev/badge/github.com/libdns/hostup.svg)](https://pkg.go.dev/github.com/libdns/hostup)

This package implements the [libdns interfaces](https://github.com/libdns/libdns) for [HostUp](https://hostup.se), allowing you to manage DNS records programmatically.

## Supported Interfaces

- `RecordGetter` — list all records in a zone
- `RecordAppender` — add new records
- `RecordSetter` — set records: for each (name, type) pair, the provided records become the sole members of that RRset (RFC 9499); surplus stored records of the pair are deleted
- `RecordDeleter` — delete records

## Usage

```go
package main

import (
    "context"
    "fmt"
    "time"

    "github.com/libdns/hostup"
    "github.com/libdns/libdns"
)

func main() {
    provider := &hostup.Provider{
        APIToken: "your-api-token",
    }

    // List records
    records, err := provider.GetRecords(context.Background(), "example.com")
    if err != nil {
        panic(err)
    }
    for _, r := range records {
        rr := r.RR()
        // RR.Data is only populated for the generic fallback types;
        // typed records carry their value in fields like IP, Text, Target.
        fmt.Printf("%s %s %s\n", rr.Type, rr.Name, rr.Data)
    }

    // Create a TXT record
    created, err := provider.AppendRecords(context.Background(), "example.com", []libdns.Record{
        libdns.TXT{
            TTL:  3600 * time.Second,
            Name: "_acme-challenge",
            Text: "verification-token",
        },
    })
    if err != nil {
        panic(err)
    }
    fmt.Printf("created %s %s %q\n", created[0].RR().Type, created[0].RR().Name, created[0].(libdns.TXT).Text)
}
```

## Supported Record Types

| Type | Read | Write |
|------|------|-------|
| A    | ✅   | ✅    |
| AAAA | ✅   | ✅    |
| CNAME| ✅   | ✅    |
| MX   | ✅   | ✅    |
| NS   | ✅   | ✅    |
| PTR  | ✅   | ⚠️    |
| SOA  | ✅   | ⚠️    |
| SPF  | ✅   | ⚠️    |
| SRV  | ✅   | ✅    |
| TXT  | ✅   | ✅    |
| CAA  | ✅   | ✅    |

> ⚠️ PTR, SOA, and SPF records are read and written using generic `libdns.RR`
> fallback — values are passed through as opaque strings without type-specific parsing.

## Features

- **Zone resolution** — automatic zone name → ID resolution with in-memory caching; zones are normalized (trailing dot trimmed, lowercased) to match how HostUp stores them
- **Retry logic** — automatic retry on 429 (honoring the server's Retry-After) and on 5xx errors (linear backoff)
- **RFC 7807 errors** — structured error responses from HostUp API

## API Token

Obtain your API token from the [HostUp dashboard](https://hostup.se). Set it via the `APIToken` field on the `Provider` struct.

## License

MIT
