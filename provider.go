package hostup

import (
	"context"
	"fmt"
	"strings"

	"github.com/libdns/libdns"
)

// Provider facilitates DNS record manipulation with HostUp.
type Provider struct {
	// APIToken is the HostUp API token for authenticating requests.
	APIToken string `json:"api_token,omitempty"`

	client *APIClient
}

// GetRecords lists all the records in the zone.
func (p *Provider) GetRecords(ctx context.Context, zone string) ([]libdns.Record, error) {
	zone = normalizeZone(zone)

	if err := p.ensureClient(); err != nil {
		return nil, err
	}

	zoneID, err := p.client.getZoneID(ctx, zone)
	if err != nil {
		return nil, fmt.Errorf("resolve zone: %w", err)
	}

	records, err := p.client.getRecords(ctx, zoneID)
	if err != nil {
		return nil, fmt.Errorf("get records: %w", err)
	}

	var result []libdns.Record
	for _, r := range records {
		result = append(result, toLibdnsRecord(r, zone))
	}

	return result, nil
}

// AppendRecords adds records to the zone. It returns the records that were added.
func (p *Provider) AppendRecords(ctx context.Context, zone string, records []libdns.Record) ([]libdns.Record, error) {
	zone = normalizeZone(zone)

	if err := p.ensureClient(); err != nil {
		return nil, err
	}

	zoneID, err := p.client.getZoneID(ctx, zone)
	if err != nil {
		return nil, fmt.Errorf("resolve zone: %w", err)
	}

	var created []libdns.Record
	for _, r := range records {
		hrec := toHostupRecord(r, zone)
		result, err := p.client.createRecord(ctx, zoneID, hrec)
		if err != nil {
			rr := r.RR()
			return created, fmt.Errorf("create record %s %s: %w", rr.Type, rr.Name, err)
		}
		created = append(created, toLibdnsRecord(result, zone))
	}

	return created, nil
}

// SetRecords sets the records in the zone, either by updating existing records or creating new ones.
// It returns the updated records.
func (p *Provider) SetRecords(ctx context.Context, zone string, records []libdns.Record) ([]libdns.Record, error) {
	zone = normalizeZone(zone)

	if err := p.ensureClient(); err != nil {
		return nil, err
	}

	zoneID, err := p.client.getZoneID(ctx, zone)
	if err != nil {
		return nil, fmt.Errorf("resolve zone: %w", err)
	}

	// Fetch existing records to determine create vs update
	existing, err := p.client.getRecords(ctx, zoneID)
	if err != nil {
		return nil, fmt.Errorf("get existing records: %w", err)
	}

	var set []libdns.Record
	for _, r := range records {
		hrec := toHostupRecord(r, zone)

		// Find matching record by name+type+value
		match := findMatchingRecord(existing, r, zone)
		if match != nil {
			result, err := p.client.updateRecord(ctx, zoneID, match.ID, hrec)
			if err != nil {
				rr := r.RR()
				return set, fmt.Errorf("update record %s %s: %w", rr.Type, rr.Name, err)
			}
			set = append(set, toLibdnsRecord(result, zone))
		} else {
			result, err := p.client.createRecord(ctx, zoneID, hrec)
			if err != nil {
				rr := r.RR()
				return set, fmt.Errorf("create record %s %s: %w", rr.Type, rr.Name, err)
			}
			set = append(set, toLibdnsRecord(result, zone))
		}
	}

	return set, nil
}

// DeleteRecords deletes the records from the zone. It returns the records that were deleted.
func (p *Provider) DeleteRecords(ctx context.Context, zone string, records []libdns.Record) ([]libdns.Record, error) {
	zone = normalizeZone(zone)

	if err := p.ensureClient(); err != nil {
		return nil, err
	}

	zoneID, err := p.client.getZoneID(ctx, zone)
	if err != nil {
		return nil, fmt.Errorf("resolve zone: %w", err)
	}

	// Fetch existing records to find matches
	existing, err := p.client.getRecords(ctx, zoneID)
	if err != nil {
		return nil, fmt.Errorf("get existing records: %w", err)
	}

	var deleted []libdns.Record
	for _, r := range records {
		// Find and delete matching records
		matches := findMatchingRecords(existing, r, zone)
		for _, match := range matches {
			err := p.client.deleteRecord(ctx, zoneID, match.ID)
			if err != nil {
				rr := r.RR()
				return deleted, fmt.Errorf("delete record %s %s: %w", rr.Type, rr.Name, err)
			}
			deleted = append(deleted, toLibdnsRecord(match, zone))
		}
	}

	return deleted, nil
}

// ensureClient lazily initializes the APIClient on first use.
//
// It is not safe for concurrent use: the nil check and assignment are not
// synchronized, so callers must not invoke Provider methods concurrently
// before the first call completes.
func (p *Provider) ensureClient() error {
	if p.client != nil {
		return nil
	}
	if p.APIToken == "" {
		return fmt.Errorf("missing API token")
	}
	p.client = NewAPIClient(p.APIToken)
	return nil
}

// normalizeName trims a single trailing dot from an FQDN so that names that
// differ only by the terminating dot compare equal.
func normalizeName(name string) string {
	return strings.TrimSuffix(name, ".")
}

// matchesStoredRecord reports whether a stored record matches the target:
// same type, name (ignoring a single trailing dot), and value. MX values
// are compared target-to-target, because stored values hold the bare
// target while RR().Data holds "priority target".
func matchesStoredRecord(stored *hostupRecord, rr libdns.RR, targetName string) bool {
	if stored.Type != rr.Type || normalizeName(stored.Name) != normalizeName(targetName) {
		return false
	}
	if rr.Type == "MX" {
		if _, target, ok := parseMXValue(rr.Data); ok {
			return stored.Value == target
		}
	}
	return stored.Value == rr.Data
}

// findMatchingRecord finds the first record matching name, type, and value.
func findMatchingRecord(existing []hostupRecord, target libdns.Record, zone string) *hostupRecord {
	rr := target.RR()
	targetName := libdns.AbsoluteName(rr.Name, zone)
	for i := range existing {
		if matchesStoredRecord(&existing[i], rr, targetName) {
			return &existing[i]
		}
	}
	return nil
}

// findMatchingRecords finds all records matching name, type, and value.
func findMatchingRecords(existing []hostupRecord, target libdns.Record, zone string) []hostupRecord {
	rr := target.RR()
	targetName := libdns.AbsoluteName(rr.Name, zone)
	var matches []hostupRecord
	for i := range existing {
		if matchesStoredRecord(&existing[i], rr, targetName) {
			matches = append(matches, existing[i])
		}
	}
	return matches
}

// Interface guards.
var (
	_ libdns.RecordGetter   = (*Provider)(nil)
	_ libdns.RecordAppender = (*Provider)(nil)
	_ libdns.RecordSetter   = (*Provider)(nil)
	_ libdns.RecordDeleter  = (*Provider)(nil)
)
