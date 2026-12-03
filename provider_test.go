package hostup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/libdns/libdns"
)

func TestProviderGetRecords(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns-zones":
			_ = json.NewEncoder(w).Encode(hostupZonesResponse{
				Data: []hostupZone{{ID: "zone_123", Name: "example.com"}},
			})
		case "/dns-zones/zone_123/records":
			_ = json.NewEncoder(w).Encode(hostupRecordsResponse{
				Zone: hostupZone{ID: "zone_123", Name: "example.com"},
				Records: []hostupRecord{
					{ID: "rec_1", Type: "A", Name: "example.com", Value: "1.2.3.4", TTL: 3600},
					{ID: "rec_2", Type: "TXT", Name: "_acme-challenge.example.com", Value: "token123", TTL: 120},
				},
			})
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	p := &Provider{APIToken: "test-token"}
	p.client = NewAPIClient("test-token")
	p.client.baseURL = server.URL

	records, err := p.GetRecords(context.Background(), "example.com")
	if err != nil {
		t.Fatalf("GetRecords() error = %v", err)
	}

	if len(records) != 2 {
		t.Fatalf("got %d records, want 2", len(records))
	}

	rr0 := records[0].RR()
	if rr0.Type != "A" || rr0.Data != "1.2.3.4" {
		t.Errorf("first record = %+v, want A record", rr0)
	}
}

func TestAppendRecords(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns-zones":
			_ = json.NewEncoder(w).Encode(hostupZonesResponse{
				Data: []hostupZone{{ID: "zone_123", Name: "example.com"}},
			})
		case "/dns-zones/zone_123/records":
			var rec hostupRecord
			_ = json.NewDecoder(r.Body).Decode(&rec)
			rec.ID = "rec_new"
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(rec)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	p := &Provider{APIToken: "test-token"}
	p.client = NewAPIClient("test-token")
	p.client.baseURL = server.URL

	records := []libdns.Record{
		libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "token123", TTL: 120 * time.Second},
	}

	created, err := p.AppendRecords(context.Background(), "example.com", records)
	if err != nil {
		t.Fatalf("AppendRecords() error = %v", err)
	}

	if len(created) != 1 {
		t.Fatalf("got %d created records, want 1", len(created))
	}
}

func TestSetRecords_Create(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns-zones":
			_ = json.NewEncoder(w).Encode(hostupZonesResponse{
				Data: []hostupZone{{ID: "zone_123", Name: "example.com"}},
			})
		case "/dns-zones/zone_123/records":
			switch r.Method {
			case http.MethodGet:
				_ = json.NewEncoder(w).Encode(hostupRecordsResponse{
					Zone:    hostupZone{ID: "zone_123", Name: "example.com"},
					Records: []hostupRecord{},
				})
			case http.MethodPost:
				var rec hostupRecord
				_ = json.NewDecoder(r.Body).Decode(&rec)
				rec.ID = "rec_new"
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(rec)
			}
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	p := &Provider{APIToken: "test-token"}
	p.client = NewAPIClient("test-token")
	p.client.baseURL = server.URL

	records := []libdns.Record{
		libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "token123", TTL: 120 * time.Second},
	}

	set, err := p.SetRecords(context.Background(), "example.com", records)
	if err != nil {
		t.Fatalf("SetRecords() error = %v", err)
	}

	if len(set) != 1 {
		t.Fatalf("got %d set records, want 1", len(set))
	}
}

// TestSetRecords_Update is the regression test for the
// duplicate-record-creation defect: setting a changed value for an
// existing (name, type) pair must update the stored record in place
// (PUT), never create a new one (POST).
func TestSetRecords_Update(t *testing.T) {
	var putCalls, postCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns-zones":
			_ = json.NewEncoder(w).Encode(hostupZonesResponse{
				Data: []hostupZone{{ID: "zone_123", Name: "example.com"}},
			})
		case "/dns-zones/zone_123/records":
			switch r.Method {
			case http.MethodGet:
				_ = json.NewEncoder(w).Encode(hostupRecordsResponse{
					Zone: hostupZone{ID: "zone_123", Name: "example.com"},
					Records: []hostupRecord{
						{ID: "rec_1", Type: "TXT", Name: "_acme-challenge.example.com", Value: "old-token", TTL: 120},
					},
				})
			case http.MethodPost:
				postCalls++
				var rec hostupRecord
				_ = json.NewDecoder(r.Body).Decode(&rec)
				rec.ID = "rec_new"
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(rec)
			}
		case "/dns-zones/zone_123/records/rec_1":
			if r.Method == http.MethodPut {
				putCalls++
				var rec hostupRecord
				_ = json.NewDecoder(r.Body).Decode(&rec)
				rec.ID = "rec_1"
				_ = json.NewEncoder(w).Encode(rec)
			}
		default:
			t.Errorf("unexpected path: %s method: %s", r.URL.Path, r.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	p := &Provider{APIToken: "test-token"}
	p.client = NewAPIClient("test-token")
	p.client.baseURL = server.URL

	records := []libdns.Record{
		libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "new-token", TTL: 120 * time.Second},
	}

	set, err := p.SetRecords(context.Background(), "example.com", records)
	if err != nil {
		t.Fatalf("SetRecords() error = %v", err)
	}

	if len(set) != 1 {
		t.Fatalf("got %d set records, want 1", len(set))
	}
	if putCalls != 1 || postCalls != 0 {
		t.Errorf("putCalls = %d, postCalls = %d; want the existing record updated in place (1 PUT, 0 POST)", putCalls, postCalls)
	}
	if got := set[0].RR().Data; got != "new-token" {
		t.Errorf("set[0].Data = %q, want %q", got, "new-token")
	}
}

// TestSetRecords_UpdateRemovesStale covers the libdns parity rule: when
// the zone holds more records of a pair than the input provides, the
// surplus is deleted so the RRset contains exactly the input records.
func TestSetRecords_UpdateRemovesStale(t *testing.T) {
	var putCalls, postCalls, deleteCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns-zones":
			_ = json.NewEncoder(w).Encode(hostupZonesResponse{
				Data: []hostupZone{{ID: "zone_123", Name: "example.com"}},
			})
		case "/dns-zones/zone_123/records":
			switch r.Method {
			case http.MethodGet:
				_ = json.NewEncoder(w).Encode(hostupRecordsResponse{
					Zone: hostupZone{ID: "zone_123", Name: "example.com"},
					Records: []hostupRecord{
						{ID: "rec_1", Type: "TXT", Name: "_acme-challenge.example.com", Value: "stale-a", TTL: 120},
						{ID: "rec_2", Type: "TXT", Name: "_acme-challenge.example.com", Value: "stale-b", TTL: 120},
					},
				})
			case http.MethodPost:
				postCalls++
				var rec hostupRecord
				_ = json.NewDecoder(r.Body).Decode(&rec)
				rec.ID = "rec_new"
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(rec)
			}
		case "/dns-zones/zone_123/records/rec_1":
			if r.Method == http.MethodPut {
				putCalls++
				var rec hostupRecord
				_ = json.NewDecoder(r.Body).Decode(&rec)
				rec.ID = "rec_1"
				_ = json.NewEncoder(w).Encode(rec)
			}
		case "/dns-zones/zone_123/records/rec_2":
			if r.Method == http.MethodDelete {
				deleteCalls++
				w.WriteHeader(http.StatusNoContent)
			}
		default:
			t.Errorf("unexpected path: %s method: %s", r.URL.Path, r.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	p := &Provider{APIToken: "test-token"}
	p.client = NewAPIClient("test-token")
	p.client.baseURL = server.URL

	records := []libdns.Record{
		libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "new-token", TTL: 120 * time.Second},
	}

	set, err := p.SetRecords(context.Background(), "example.com", records)
	if err != nil {
		t.Fatalf("SetRecords() error = %v", err)
	}

	if len(set) != 1 {
		t.Fatalf("got %d set records, want 1", len(set))
	}
	if putCalls != 1 || postCalls != 0 || deleteCalls != 1 {
		t.Errorf("putCalls = %d, postCalls = %d, deleteCalls = %d; want 1 PUT, 0 POST, 1 DELETE", putCalls, postCalls, deleteCalls)
	}
}

// TestSetRecords_GrowsRRset covers the other direction: the input carries
// more records of a pair than the zone holds, so the existing record is
// updated in place and the remainder is created, with nothing deleted.
func TestSetRecords_GrowsRRset(t *testing.T) {
	var putCalls, postCalls, deleteCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns-zones":
			_ = json.NewEncoder(w).Encode(hostupZonesResponse{
				Data: []hostupZone{{ID: "zone_123", Name: "example.com"}},
			})
		case "/dns-zones/zone_123/records":
			switch r.Method {
			case http.MethodGet:
				_ = json.NewEncoder(w).Encode(hostupRecordsResponse{
					Zone: hostupZone{ID: "zone_123", Name: "example.com"},
					Records: []hostupRecord{
						{ID: "rec_1", Type: "TXT", Name: "_acme-challenge.example.com", Value: "v1", TTL: 120},
					},
				})
			case http.MethodPost:
				postCalls++
				var rec hostupRecord
				_ = json.NewDecoder(r.Body).Decode(&rec)
				rec.ID = "rec_new"
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(rec)
			}
		case "/dns-zones/zone_123/records/rec_1":
			switch r.Method {
			case http.MethodPut:
				putCalls++
				var rec hostupRecord
				_ = json.NewDecoder(r.Body).Decode(&rec)
				rec.ID = "rec_1"
				_ = json.NewEncoder(w).Encode(rec)
			case http.MethodDelete:
				deleteCalls++
				w.WriteHeader(http.StatusNoContent)
			}
		default:
			t.Errorf("unexpected path: %s method: %s", r.URL.Path, r.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	p := &Provider{APIToken: "test-token"}
	p.client = NewAPIClient("test-token")
	p.client.baseURL = server.URL

	records := []libdns.Record{
		libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "v1", TTL: 120 * time.Second},
		libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "v2", TTL: 120 * time.Second},
	}

	set, err := p.SetRecords(context.Background(), "example.com", records)
	if err != nil {
		t.Fatalf("SetRecords() error = %v", err)
	}

	if len(set) != 2 {
		t.Fatalf("got %d set records, want 2", len(set))
	}
	if putCalls != 1 || postCalls != 1 || deleteCalls != 0 {
		t.Errorf("putCalls = %d, postCalls = %d, deleteCalls = %d; want 1 PUT, 1 POST, 0 DELETE", putCalls, postCalls, deleteCalls)
	}
}

func TestDeleteRecords(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns-zones":
			_ = json.NewEncoder(w).Encode(hostupZonesResponse{
				Data: []hostupZone{{ID: "zone_123", Name: "example.com"}},
			})
		case "/dns-zones/zone_123/records":
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(hostupRecordsResponse{
					Zone: hostupZone{ID: "zone_123", Name: "example.com"},
					Records: []hostupRecord{
						{ID: "rec_1", Type: "TXT", Name: "_acme-challenge.example.com", Value: "token123", TTL: 120},
					},
				})
			}
		case "/dns-zones/zone_123/records/rec_1":
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
			}
		default:
			t.Errorf("unexpected path: %s method: %s", r.URL.Path, r.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	p := &Provider{APIToken: "test-token"}
	p.client = NewAPIClient("test-token")
	p.client.baseURL = server.URL

	records := []libdns.Record{
		libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "token123"},
	}

	deleted, err := p.DeleteRecords(context.Background(), "example.com", records)
	if err != nil {
		t.Fatalf("DeleteRecords() error = %v", err)
	}

	if len(deleted) != 1 {
		t.Fatalf("got %d deleted records, want 1", len(deleted))
	}
}

// TestFindMatchingRecords_Value pins the delete-path predicate: name,
// type, and value must all match (MX values compare target-to-target, see
// TestFindMatchingRecords_MX).
func TestFindMatchingRecords_Value(t *testing.T) {
	existing := []hostupRecord{
		{ID: "rec_1", Type: "A", Name: "www.example.com", Value: "1.2.3.4"},
		{ID: "rec_2", Type: "TXT", Name: "_acme-challenge.example.com", Value: "token123"},
	}

	target := libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "token123"}
	matches := findMatchingRecords(existing, target, "example.com")
	if len(matches) != 1 || matches[0].ID != "rec_2" {
		t.Fatalf("matches = %+v, want exactly rec_2", matches)
	}

	// A different value must not match, even with the same name.
	target2 := libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "different"}
	if got := findMatchingRecords(existing, target2, "example.com"); len(got) != 0 {
		t.Errorf("expected no match, got %+v", got)
	}
}

// TestDeleteRecords_TrailingDotZone is a regression test for the DNS-01
// leftover bug: certmagic passes the SOA-derived zone with a trailing dot.
// The mock mimics HostUp, which only recognises the bare zone name and
// stores records with dot-less FQDNs. Before the fix, the dotted zone made
// the name match fail silently and the record was never deleted.
func TestDeleteRecords_TrailingDotZone(t *testing.T) {
	var zoneQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns-zones":
			// Capture the zone name the provider queried, for assertions.
			zoneQuery = r.URL.Query().Get("name")
			_ = json.NewEncoder(w).Encode(hostupZonesResponse{
				Data: []hostupZone{{ID: "zone_123", Name: "example.com"}},
			})
		case "/dns-zones/zone_123/records":
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(hostupRecordsResponse{
					Zone: hostupZone{ID: "zone_123", Name: "example.com"},
					Records: []hostupRecord{
						{ID: "rec_1", Type: "TXT", Name: "_acme-challenge.example.com", Value: "token123", TTL: 120},
					},
				})
			}
		case "/dns-zones/zone_123/records/rec_1":
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
			}
		default:
			t.Errorf("unexpected path: %s method: %s", r.URL.Path, r.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	p := &Provider{APIToken: "test-token"}
	p.client = NewAPIClient("test-token")
	p.client.baseURL = server.URL

	records := []libdns.Record{
		libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "token123"},
	}

	// certmagic passes the SOA-derived zone with a trailing dot.
	deleted, err := p.DeleteRecords(context.Background(), "example.com.", records)
	if err != nil {
		t.Fatalf("DeleteRecords() error = %v", err)
	}
	if zoneQuery != "example.com" {
		t.Errorf("zone query = %q, want %q (trailing dot should be stripped)", zoneQuery, "example.com")
	}
	if len(deleted) != 1 {
		t.Fatalf("got %d deleted records, want 1", len(deleted))
	}
}

// TestFindMatchingRecords_TrailingDotZone verifies the dot-insensitive
// name comparison: a dotted target name must still match a dot-less
// stored name.
func TestFindMatchingRecords_TrailingDotZone(t *testing.T) {
	existing := []hostupRecord{
		{ID: "rec_2", Type: "TXT", Name: "_acme-challenge.example.com", Value: "token123"},
	}

	target := libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "token123"}
	matches := findMatchingRecords(existing, target, "example.com.")
	if len(matches) != 1 || matches[0].ID != "rec_2" {
		t.Fatalf("matches = %+v, want exactly rec_2 for trailing-dot zone", matches)
	}
}

// TestFindMatchingRecords_MX is a regression test: DeleteRecords matches
// through findMatchingRecords, which compared the stored MX value (bare
// target) against RR().Data ("priority target") and never matched, so MX
// records could be set but never deleted. Stored and target now compare
// target-to-target.
func TestFindMatchingRecords_MX(t *testing.T) {
	p := 10
	existing := []hostupRecord{
		{ID: "rec_mx", Type: "MX", Name: "example.com", Value: "mail.example.com", Priority: &p, TTL: 300},
	}

	// Apex record: empty name resolves to the zone itself.
	target := libdns.MX{Preference: 10, Target: "mail.example.com"}
	matches := findMatchingRecords(existing, target, "example.com")
	if len(matches) != 1 {
		t.Fatalf("got %d matches, want 1", len(matches))
	}
	if matches[0].ID != "rec_mx" {
		t.Errorf("match ID = %q, want %q", matches[0].ID, "rec_mx")
	}

	// A different target must not match, even with the same name.
	target2 := libdns.MX{Preference: 10, Target: "other.example.com"}
	if got := findMatchingRecords(existing, target2, "example.com"); len(got) != 0 {
		t.Errorf("expected no match for different target, got %+v", got)
	}
}

// TestDeleteRecords_MX is the end-to-end regression test for the same bug:
// an MX record stored with a bare target and a separate priority field must
// be found and deleted when the caller passes a libdns.MX.
func TestDeleteRecords_MX(t *testing.T) {
	p := 10
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns-zones":
			_ = json.NewEncoder(w).Encode(hostupZonesResponse{
				Data: []hostupZone{{ID: "zone_123", Name: "example.com"}},
			})
		case "/dns-zones/zone_123/records":
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(hostupRecordsResponse{
					Zone: hostupZone{ID: "zone_123", Name: "example.com"},
					Records: []hostupRecord{
						{ID: "rec_mx", Type: "MX", Name: "example.com", Value: "mail.example.com", Priority: &p, TTL: 300},
					},
				})
			}
		case "/dns-zones/zone_123/records/rec_mx":
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
			}
		default:
			t.Errorf("unexpected path: %s method: %s", r.URL.Path, r.Method)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	prov := &Provider{APIToken: "test-token"}
	prov.client = NewAPIClient("test-token")
	prov.client.baseURL = server.URL

	records := []libdns.Record{
		libdns.MX{Preference: 10, Target: "mail.example.com"},
	}

	deleted, err := prov.DeleteRecords(context.Background(), "example.com", records)
	if err != nil {
		t.Fatalf("DeleteRecords() error = %v", err)
	}
	if len(deleted) != 1 {
		t.Fatalf("got %d deleted records, want 1", len(deleted))
	}
}
