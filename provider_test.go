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

func TestSetRecords_Update(t *testing.T) {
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
				var rec hostupRecord
				_ = json.NewDecoder(r.Body).Decode(&rec)
				rec.ID = "rec_new"
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(rec)
			}
		case "/dns-zones/zone_123/records/rec_1":
			if r.Method == http.MethodPut {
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

func TestFindMatchingRecord(t *testing.T) {
	existing := []hostupRecord{
		{ID: "rec_1", Type: "A", Name: "www.example.com", Value: "1.2.3.4"},
		{ID: "rec_2", Type: "TXT", Name: "_acme-challenge.example.com", Value: "token123"},
	}

	target := libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "token123"}
	match := findMatchingRecord(existing, target, "example.com")
	if match == nil {
		t.Fatal("expected match, got nil")
	}
	if match.ID != "rec_2" {
		t.Errorf("match ID = %q, want %q", match.ID, "rec_2")
	}

	// No match
	target2 := libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "different"}
	match2 := findMatchingRecord(existing, target2, "example.com")
	if match2 != nil {
		t.Errorf("expected no match, got %+v", match2)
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

// TestFindMatchingRecord_TrailingDotZone verifies the dot-insensitive name
// comparison: a dotted target name must still match a dot-less stored name.
func TestFindMatchingRecord_TrailingDotZone(t *testing.T) {
	existing := []hostupRecord{
		{ID: "rec_2", Type: "TXT", Name: "_acme-challenge.example.com", Value: "token123"},
	}

	target := libdns.RR{Type: "TXT", Name: "_acme-challenge", Data: "token123"}
	match := findMatchingRecord(existing, target, "example.com.")
	if match == nil {
		t.Fatal("expected match for trailing-dot zone, got nil")
	}
	if match.ID != "rec_2" {
		t.Errorf("match ID = %q, want %q", match.ID, "rec_2")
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
