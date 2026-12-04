//go:build integration

package hostup

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/libdns/libdns"
)

func getTestToken(t *testing.T) string {
	t.Helper()
	token := os.Getenv("HOSTUP_API_TOKEN")
	if token == "" {
		t.Skip("HOSTUP_API_TOKEN not set, skipping integration test")
	}
	return token
}

func getTestDomain(t *testing.T) string {
	t.Helper()
	domain := os.Getenv("HOSTUP_TEST_DOMAIN")
	if domain == "" {
		domain = "peach-hat.se"
	}
	return domain
}

func uniqueName(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
}

// cleanupRecords registers a t.Cleanup hook that deletes every record in
// the zone whose name contains the (unique) test name, so a mid-test
// failure leaves nothing behind. On the success path the test's own
// deletes already ran and the sweep is a no-op. Transient API errors
// (the zone rate-limits under burst load) are retried, and a zone that
// is not provably clean after all attempts fails the test.
func cleanupRecords(t *testing.T, client *APIClient, ctx context.Context, zoneID, name string) {
	t.Helper()
	t.Cleanup(func() {
		var left int
		for attempt := range 3 {
			if attempt > 0 {
				time.Sleep(500 * time.Millisecond)
			}
			records, err := client.getRecords(ctx, zoneID)
			if err != nil {
				t.Logf("cleanup attempt %d: getRecords: %v", attempt+1, err)
				continue
			}
			left = 0
			for i := range records {
				if !strings.Contains(records[i].Name, name) {
					continue
				}
				left++
				if err := client.deleteRecord(ctx, zoneID, records[i].ID); err != nil {
					t.Logf("cleanup attempt %d: delete %s: %v", attempt+1, records[i].ID, err)
				}
			}
			if left == 0 {
				return
			}
		}
		if left > 0 {
			t.Errorf("cleanup: %d record(s) matching %q still present after 3 attempts", left, name)
		} else {
			t.Errorf("cleanup: could not verify the zone is clean (getRecords failed on every attempt)")
		}
	})
}

func TestIntegration_ZoneResolution(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	ctx := context.Background()
	zoneID, err := client.getZoneID(ctx, getTestDomain(t))
	if err != nil {
		t.Fatalf("getZoneID(%q) error: %v", getTestDomain(t), err)
	}
	if zoneID == "" {
		t.Fatalf("getZoneID(%q) returned empty zone ID", getTestDomain(t))
	}
	t.Logf("Zone %q resolved to ID %q", getTestDomain(t), zoneID)
}

func TestIntegration_GetRecords(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	ctx := context.Background()
	zoneID, err := client.getZoneID(ctx, getTestDomain(t))
	if err != nil {
		t.Fatalf("getZoneID error: %v", err)
	}

	records, err := client.getRecords(ctx, zoneID)
	if err != nil {
		t.Fatalf("getRecords error: %v", err)
	}

	t.Logf("Zone %q has %d records", getTestDomain(t), len(records))
	for _, r := range records {
		t.Logf("  %s %s %s (TTL: %d)", r.Type, r.Name, r.Value, r.TTL)
	}
}

func TestIntegration_CreateAndDeleteTXT(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	ctx := context.Background()
	zoneID, err := client.getZoneID(ctx, getTestDomain(t))
	if err != nil {
		t.Fatalf("getZoneID error: %v", err)
	}

	name := uniqueName("_integration")
	cleanupRecords(t, client, ctx, zoneID, name)
	testValue := fmt.Sprintf("test-%d", time.Now().Unix())

	// Create TXT record
	rec := hostupRecord{
		Type:  "TXT",
		Name:  name,
		Value: testValue,
		TTL:   60,
	}

	created, err := client.createRecord(ctx, zoneID, rec)
	if err != nil {
		t.Fatalf("createRecord error: %v", err)
	}
	t.Logf("Created record %s (ID: %s)", created.ID, created.ID)

	// Verify the record exists
	if created.Type != "TXT" {
		t.Errorf("created.Type = %q, want %q", created.Type, "TXT")
	}
	// API returns full name (name + domain), so check it contains our prefix
	fullName := fmt.Sprintf("%s.%s", name, getTestDomain(t))
	if created.Name != fullName && created.Name != name {
		t.Errorf("created.Name = %q, want %q or %q", created.Name, fullName, name)
	}
	if created.Value != testValue {
		t.Errorf("created.Value = %q, want %q", created.Value, testValue)
	}

	// Cleanup: delete the record
	err = client.deleteRecord(ctx, zoneID, created.ID)
	if err != nil {
		t.Fatalf("deleteRecord error: %v", err)
	}
	t.Logf("Deleted record %s", created.ID)

	// Verify deletion by listing records and checking it's gone
	records, err := client.getRecords(ctx, zoneID)
	if err != nil {
		t.Fatalf("getRecords after delete error: %v", err)
	}
	for _, r := range records {
		if r.ID == created.ID {
			t.Errorf("Record %s still exists after deletion", created.ID)
		}
	}
}

func TestIntegration_CreateUpdateDeleteTXT(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	ctx := context.Background()
	zoneID, err := client.getZoneID(ctx, getTestDomain(t))
	if err != nil {
		t.Fatalf("getZoneID error: %v", err)
	}

	name := uniqueName("_integration")
	cleanupRecords(t, client, ctx, zoneID, name)
	originalValue := fmt.Sprintf("original-%d", time.Now().Unix())
	updatedValue := fmt.Sprintf("updated-%d", time.Now().Unix())

	// Create
	rec := hostupRecord{
		Type:  "TXT",
		Name:  name,
		Value: originalValue,
		TTL:   60,
	}

	created, err := client.createRecord(ctx, zoneID, rec)
	if err != nil {
		t.Fatalf("createRecord error: %v", err)
	}
	t.Logf("Created record %s", created.ID)

	// Update
	updatedRec := hostupRecord{
		Type:  "TXT",
		Name:  name,
		Value: updatedValue,
		TTL:   120,
	}

	updated, err := client.updateRecord(ctx, zoneID, created.ID, updatedRec)
	if err != nil {
		t.Fatalf("updateRecord error: %v", err)
	}
	t.Logf("Updated record %s", updated.ID)

	if updated.Value != updatedValue {
		t.Errorf("updated.Value = %q, want %q", updated.Value, updatedValue)
	}
	if updated.TTL != 120 {
		t.Errorf("updated.TTL = %d, want %d", updated.TTL, 120)
	}

	// Cleanup
	err = client.deleteRecord(ctx, zoneID, created.ID)
	if err != nil {
		t.Fatalf("deleteRecord error: %v", err)
	}
	t.Logf("Deleted record %s", created.ID)
}

func TestIntegration_CreateDeleteA(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	ctx := context.Background()
	zoneID, err := client.getZoneID(ctx, getTestDomain(t))
	if err != nil {
		t.Fatalf("getZoneID error: %v", err)
	}

	name := uniqueName("a-integration")
	cleanupRecords(t, client, ctx, zoneID, name)
	ip := "203.0.113.42" // TEST-NET-3

	rec := hostupRecord{
		Type:  "A",
		Name:  name,
		Value: ip,
		TTL:   60,
	}

	created, err := client.createRecord(ctx, zoneID, rec)
	if err != nil {
		t.Fatalf("createRecord error: %v", err)
	}
	t.Logf("Created A record %s -> %s (ID: %s)", name, ip, created.ID)

	if created.Value != ip {
		t.Errorf("created.Value = %q, want %q", created.Value, ip)
	}

	err = client.deleteRecord(ctx, zoneID, created.ID)
	if err != nil {
		t.Fatalf("deleteRecord error: %v", err)
	}
	t.Logf("Deleted A record %s", created.ID)
}

func TestIntegration_CreateDeleteCNAME(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	ctx := context.Background()
	zoneID, err := client.getZoneID(ctx, getTestDomain(t))
	if err != nil {
		t.Fatalf("getZoneID error: %v", err)
	}

	name := uniqueName("cname-integration")
	cleanupRecords(t, client, ctx, zoneID, name)
	target := "example.com"

	rec := hostupRecord{
		Type:  "CNAME",
		Name:  name,
		Value: target,
		TTL:   60,
	}

	created, err := client.createRecord(ctx, zoneID, rec)
	if err != nil {
		t.Fatalf("createRecord error: %v", err)
	}
	t.Logf("Created CNAME record %s -> %s (ID: %s)", name, target, created.ID)

	err = client.deleteRecord(ctx, zoneID, created.ID)
	if err != nil {
		t.Fatalf("deleteRecord error: %v", err)
	}
	t.Logf("Deleted CNAME record %s", created.ID)
}

func TestIntegration_CreateDeleteMX(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	ctx := context.Background()
	zoneID, err := client.getZoneID(ctx, getTestDomain(t))
	if err != nil {
		t.Fatalf("getZoneID error: %v", err)
	}

	name := uniqueName("mx-integration")
	cleanupRecords(t, client, ctx, zoneID, name)
	// HostUp rejects MX records whose target has no A/AAAA address
	// (400 invalid_request), so use a known-resolvable external target.
	target := "aspmx.l.google.com"
	priority := 10

	rec := hostupRecord{
		Type:     "MX",
		Name:     name,
		Value:    target,
		Priority: &priority,
		TTL:      60,
	}

	created, err := client.createRecord(ctx, zoneID, rec)
	if err != nil {
		t.Fatalf("createRecord error: %v", err)
	}
	t.Logf("Created MX record %s -> %s priority=%d (ID: %s)", name, target, priority, created.ID)

	if created.Priority == nil || *created.Priority != priority {
		t.Errorf("created.Priority = %v, want %d", created.Priority, priority)
	}

	err = client.deleteRecord(ctx, zoneID, created.ID)
	if err != nil {
		t.Fatalf("deleteRecord error: %v", err)
	}
	t.Logf("Deleted MX record %s", created.ID)
}

func TestIntegration_ProviderGetRecords(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	provider := &Provider{client: client}

	ctx := context.Background()
	records, err := provider.GetRecords(ctx, getTestDomain(t))
	if err != nil {
		t.Fatalf("GetRecords error: %v", err)
	}

	t.Logf("Provider.GetRecords returned %d records", len(records))
	for _, r := range records {
		rr := r.RR()
		t.Logf("  %s %s %s (TTL: %v)", rr.Type, rr.Name, rr.Data, rr.TTL)
	}
}

func TestIntegration_ProviderAppendDeleteTXT(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	provider := &Provider{client: client}

	ctx := context.Background()
	name := uniqueName("_prov")
	zoneID, err := client.getZoneID(ctx, getTestDomain(t))
	if err != nil {
		t.Fatalf("getZoneID error: %v", err)
	}
	cleanupRecords(t, client, ctx, zoneID, name)
	testValue := fmt.Sprintf("prov-%d", time.Now().Unix())

	// Append
	newRecords := []libdns.Record{
		libdns.RR{
			Type: "TXT",
			Name: name,
			Data: testValue,
			TTL:  60 * time.Second,
		},
	}

	created, err := provider.AppendRecords(ctx, getTestDomain(t), newRecords)
	if err != nil {
		t.Fatalf("AppendRecords error: %v", err)
	}
	if len(created) != 1 {
		t.Fatalf("AppendRecords returned %d records, want 1", len(created))
	}
	t.Logf("Appended record: %s %s %s", created[0].RR().Type, created[0].RR().Name, created[0].RR().Data)

	// Delete
	deleted, err := provider.DeleteRecords(ctx, getTestDomain(t), created)
	if err != nil {
		t.Fatalf("DeleteRecords error: %v", err)
	}
	if len(deleted) != 1 {
		t.Fatalf("DeleteRecords returned %d records, want 1", len(deleted))
	}
	t.Logf("Deleted record: %s %s %s", deleted[0].RR().Type, deleted[0].RR().Name, deleted[0].RR().Data)
}

func TestIntegration_ProviderSetRecords(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	provider := &Provider{client: client}

	ctx := context.Background()
	name := uniqueName("_set")
	zoneID, err := client.getZoneID(ctx, getTestDomain(t))
	if err != nil {
		t.Fatalf("getZoneID error: %v", err)
	}
	cleanupRecords(t, client, ctx, zoneID, name)
	value1 := fmt.Sprintf("set1-%d", time.Now().Unix())
	value2 := fmt.Sprintf("set2-%d", time.Now().Unix())

	// Create via SetRecords
	records1 := []libdns.Record{
		libdns.RR{
			Type: "TXT",
			Name: name,
			Data: value1,
			TTL:  60 * time.Second,
		},
	}

	set1, err := provider.SetRecords(ctx, getTestDomain(t), records1)
	if err != nil {
		t.Fatalf("SetRecords (create) error: %v", err)
	}
	t.Logf("SetRecords created: %d records", len(set1))

	// Update via SetRecords (should find existing and update)
	records2 := []libdns.Record{
		libdns.RR{
			Type: "TXT",
			Name: name,
			Data: value2,
			TTL:  120 * time.Second,
		},
	}

	set2, err := provider.SetRecords(ctx, getTestDomain(t), records2)
	if err != nil {
		t.Fatalf("SetRecords (update) error: %v", err)
	}
	if len(set2) != 1 {
		t.Fatalf("SetRecords returned %d records, want 1", len(set2))
	}
	if set2[0].RR().Data != value2 {
		t.Errorf("set2[0].Data = %q, want %q", set2[0].RR().Data, value2)
	}
	t.Logf("SetRecords updated: %s %s", set2[0].RR().Name, set2[0].RR().Data)

	// The update must have happened in place: exactly one record for this
	// name, carrying the new value. An implementation that matches on the
	// value would have created a second record and left the old value
	// behind.
	after, err := client.getRecords(ctx, zoneID)
	if err != nil {
		t.Fatalf("getRecords after update error: %v", err)
	}
	var forName []hostupRecord
	for _, r := range after {
		if strings.Contains(r.Name, name) {
			forName = append(forName, r)
		}
	}
	if len(forName) != 1 {
		t.Fatalf("expected exactly 1 record for %s, got %d", name, len(forName))
	}
	if forName[0].Value != value2 {
		t.Errorf("record value = %q, want %q", forName[0].Value, value2)
	}

	// Cleanup
	deleted, err := provider.DeleteRecords(ctx, getTestDomain(t), set2)
	if err != nil {
		t.Fatalf("DeleteRecords error: %v", err)
	}
	if len(deleted) != 1 {
		t.Fatalf("DeleteRecords deleted %d records, want 1", len(deleted))
	}
	t.Logf("Cleaned up SetRecords test records")
}

func TestIntegration_BadToken(t *testing.T) {
	client := NewAPIClient("invalid-token-12345")

	ctx := context.Background()
	_, err := client.getZoneID(ctx, getTestDomain(t))
	if err == nil {
		t.Fatal("Expected error with invalid token, got nil")
	}
	t.Logf("Bad token error (expected): %v", err)
}

func TestIntegration_NonexistentZone(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	ctx := context.Background()
	_, err := client.getZoneID(ctx, "this-domain-does-not-exist-12345.com")
	if err == nil {
		t.Fatal("Expected error for nonexistent zone, got nil")
	}
	t.Logf("Nonexistent zone error (expected): %v", err)
}

func TestIntegration_APIResponseStructure(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	ctx := context.Background()

	// Test zones response structure
	resp, err := client.get(ctx, "/dns-zones?name="+getTestDomain(t), nil)
	if err != nil {
		t.Fatalf("get zones error: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if err := checkResponse(resp); err != nil {
		t.Fatalf("checkResponse error: %v", err)
	}

	var result hostupZonesResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode zones error: %v", err)
	}

	if len(result.Data) == 0 {
		t.Fatalf("Expected at least one zone for %q", getTestDomain(t))
	}

	zone := result.Data[0]
	t.Logf("Zone: ID=%s, Name=%s, Status=%s, RecordCount=%d",
		zone.ID, zone.Name, zone.Status, zone.RecordCount)

	if zone.Name != getTestDomain(t) {
		t.Errorf("zone.Name = %q, want %q", zone.Name, getTestDomain(t))
	}
}

// TestIntegration_ProviderACMETrailingDotZone mirrors certmagic's exact
// DNS-01 path, including renewal: the zone is passed with the trailing
// dot that a public SOA lookup produces. The first validation is appended;
// a renewal must update the existing record in place via SetRecords (the
// value changes, so a value-matching implementation would create a
// duplicate and leave the old token behind); cleanup deletes it. Before
// the trailing-dot name-matching fix, the delete silently matched
// nothing, leaving the record behind.
func TestIntegration_ProviderACMETrailingDotZone(t *testing.T) {
	token := getTestToken(t)
	client := NewAPIClient(token)

	provider := &Provider{client: client}

	ctx := context.Background()
	// Public SOA lookups always return the zone with a trailing dot.
	zone := getTestDomain(t) + "."

	name := uniqueName("_acme-challenge")
	zoneID, err := client.getZoneID(ctx, zone)
	if err != nil {
		t.Fatalf("getZoneID error: %v", err)
	}
	cleanupRecords(t, client, ctx, zoneID, name)

	keyAuth := fmt.Sprintf("keyauth-%d", time.Now().UnixNano())

	challenge := []libdns.Record{
		libdns.RR{
			Type: "TXT",
			Name: name,
			Data: keyAuth,
			TTL:  120 * time.Second,
		},
	}

	created, err := provider.AppendRecords(ctx, zone, challenge)
	if err != nil {
		t.Fatalf("AppendRecords (SOA zone %q) error: %v", zone, err)
	}
	if len(created) != 1 {
		t.Fatalf("AppendRecords returned %d records, want 1", len(created))
	}
	t.Logf("Appended via SOA zone %q: %s %s %s", zone,
		created[0].RR().Type, created[0].RR().Name, created[0].RR().Data)

	// Renewal: a new key auth token for the same name must replace the
	// existing record in place.
	newKeyAuth := fmt.Sprintf("keyauth-%d", time.Now().UnixNano())
	renewed := []libdns.Record{
		libdns.RR{
			Type: "TXT",
			Name: name,
			Data: newKeyAuth,
			TTL:  120 * time.Second,
		},
	}
	set, err := provider.SetRecords(ctx, zone, renewed)
	if err != nil {
		t.Fatalf("SetRecords (SOA zone %q) error: %v", zone, err)
	}
	if len(set) != 1 || set[0].RR().Data != newKeyAuth {
		t.Fatalf("SetRecords returned %+v, want 1 record with the new token", set)
	}

	after, err := client.getRecords(ctx, zoneID)
	if err != nil {
		t.Fatalf("getRecords after update error: %v", err)
	}
	var forName []hostupRecord
	for _, r := range after {
		if strings.Contains(r.Name, name) {
			forName = append(forName, r)
		}
	}
	if len(forName) != 1 || forName[0].Value != newKeyAuth {
		t.Fatalf("expected exactly 1 record for %s with the new token, got %+v", name, forName)
	}

	deleted, err := provider.DeleteRecords(ctx, zone, set)
	if err != nil {
		t.Fatalf("DeleteRecords (SOA zone %q) error: %v", zone, err)
	}
	if len(deleted) != 1 {
		t.Fatalf("DeleteRecords returned %d records, want 1", len(deleted))
	}
	t.Logf("Deleted via SOA zone %q: %s %s", zone, deleted[0].RR().Name, deleted[0].RR().Data)
}
