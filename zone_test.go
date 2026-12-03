package hostup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestZoneCache(t *testing.T) {
	cache := &zoneCache{m: make(map[string]string)}

	// Test empty cache
	if id, ok := cache.Get("example.com"); ok {
		t.Errorf("expected miss, got id = %q", id)
	}

	// Test set and get
	cache.Set("example.com", "zone_123")
	if id, ok := cache.Get("example.com"); !ok {
		t.Error("expected hit after set")
	} else if id != "zone_123" {
		t.Errorf("id = %q, want %q", id, "zone_123")
	}
}

func TestGetZoneID(t *testing.T) {
	tests := []struct {
		name      string
		zoneName  string
		response  hostupZonesResponse
		wantID    string
		wantError bool
	}{
		{
			name:     "found zone",
			zoneName: "example.com",
			response: hostupZonesResponse{
				Data: []hostupZone{
					{ID: "zone_123", Name: "example.com"},
				},
			},
			wantID: "zone_123",
		},
		{
			name:     "zone not found",
			zoneName: "unknown.com",
			response: hostupZonesResponse{
				Data: []hostupZone{},
			},
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("name") != tt.zoneName {
					t.Errorf("query name = %q, want %q", r.URL.Query().Get("name"), tt.zoneName)
				}
				_ = json.NewEncoder(w).Encode(tt.response)
			}))
			defer server.Close()

			client := NewAPIClient("test-token")
			client.baseURL = server.URL

			id, err := client.getZoneID(context.Background(), tt.zoneName)
			if (err != nil) != tt.wantError {
				t.Errorf("getZoneID() error = %v, wantError %v", err, tt.wantError)
			}
			if !tt.wantError && id != tt.wantID {
				t.Errorf("getZoneID() = %q, want %q", id, tt.wantID)
			}
		})
	}
}

func TestGetZoneID_Cache(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		_ = json.NewEncoder(w).Encode(hostupZonesResponse{
			Data: []hostupZone{{ID: "zone_123", Name: "example.com"}},
		})
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	// First call should hit API
	id1, err := client.getZoneID(context.Background(), "example.com")
	if err != nil {
		t.Fatalf("first getZoneID() error = %v", err)
	}
	if id1 != "zone_123" {
		t.Errorf("first getZoneID() = %q, want %q", id1, "zone_123")
	}

	// Second call should use cache
	id2, err := client.getZoneID(context.Background(), "example.com")
	if err != nil {
		t.Fatalf("second getZoneID() error = %v", err)
	}
	if id2 != "zone_123" {
		t.Errorf("second getZoneID() = %q, want %q", id2, "zone_123")
	}

	// Should only have called API once
	if callCount != 1 {
		t.Errorf("API call count = %d, want 1 (cached on second call)", callCount)
	}
}

// TestGetZoneID_IDNZone asserts the zone name is sent URL-encoded: the
// request target of the old string-concatenated query carried raw
// non-ASCII, which is not a valid URI and which non-Go servers and
// proxies may reject.
func TestGetZoneID_IDNZone(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dns-zones" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if got := r.URL.Query().Get("name"); got != "münchen.se" {
			t.Errorf("name query = %q, want %q", got, "münchen.se")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if got, want := r.URL.RawQuery, "name=m%C3%BCnchen.se"; got != want {
			t.Errorf("RawQuery = %q, want %q (percent-encoded)", got, want)
		}
		_ = json.NewEncoder(w).Encode(hostupZonesResponse{
			Data: []hostupZone{{ID: "zone_idn", Name: "münchen.se"}},
		})
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	id, err := client.getZoneID(context.Background(), "münchen.se")
	if err != nil {
		t.Fatalf("getZoneID() error = %v", err)
	}
	if id != "zone_idn" {
		t.Errorf("getZoneID() = %q, want %q", id, "zone_idn")
	}
}

func TestGetRecords(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(hostupRecordsResponse{
			Zone: hostupZone{ID: "zone_123", Name: "example.com"},
			Records: []hostupRecord{
				{ID: "rec_1", Type: "A", Name: "example.com", Value: "1.2.3.4", TTL: 3600},
				{ID: "rec_2", Type: "TXT", Name: "_acme-challenge.example.com", Value: "token123", TTL: 120},
			},
		})
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	records, err := client.getRecords(context.Background(), "zone_123")
	if err != nil {
		t.Fatalf("getRecords() error = %v", err)
	}

	if len(records) != 2 {
		t.Fatalf("got %d records, want 2", len(records))
	}

	if records[0].Type != "A" || records[0].Value != "1.2.3.4" {
		t.Errorf("first record = %+v, want A record with 1.2.3.4", records[0])
	}
}

func TestCreateRecord(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}

		var rec hostupRecord
		_ = json.NewDecoder(r.Body).Decode(&rec)

		// Echo back with ID
		rec.ID = "rec_new_123"
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(rec)
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	input := hostupRecord{Type: "TXT", Name: "_acme-challenge", Value: "token123", TTL: 120}
	result, err := client.createRecord(context.Background(), "zone_123", input)
	if err != nil {
		t.Fatalf("createRecord() error = %v", err)
	}

	if result.ID != "rec_new_123" {
		t.Errorf("created record ID = %q, want %q", result.ID, "rec_new_123")
	}
}

func TestUpdateRecord(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method = %s, want PUT", r.Method)
		}

		var rec hostupRecord
		_ = json.NewDecoder(r.Body).Decode(&rec)
		rec.ID = "rec_123"
		_ = json.NewEncoder(w).Encode(rec)
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	input := hostupRecord{Type: "A", Name: "www", Value: "5.6.7.8", TTL: 3600}
	result, err := client.updateRecord(context.Background(), "zone_123", "rec_123", input)
	if err != nil {
		t.Fatalf("updateRecord() error = %v", err)
	}

	if result.ID != "rec_123" {
		t.Errorf("updated record ID = %q, want %q", result.ID, "rec_123")
	}
}

func TestDeleteRecord(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("method = %s, want DELETE", r.Method)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := NewAPIClient("test-token")
	client.baseURL = server.URL

	err := client.deleteRecord(context.Background(), "zone_123", "rec_123")
	if err != nil {
		t.Fatalf("deleteRecord() error = %v", err)
	}
}

func TestNormalizeZone(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "bare zone unchanged", input: "example.com", want: "example.com"},
		{name: "trailing dot trimmed", input: "example.com.", want: "example.com"},
		{name: "uppercase lowercased", input: "EXAMPLE.COM", want: "example.com"},
		{name: "mixed case and dot", input: "Example.Com.", want: "example.com"},
		{name: "multi-label dot", input: "sub.example.com.", want: "sub.example.com"},
		{name: "empty unchanged", input: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeZone(tt.input); got != tt.want {
				t.Errorf("normalizeZone(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
