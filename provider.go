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

// SetRecords sets the records in the zone, per the libdns RecordSetter
// contract: for each (name, type) pair in the input, the zone ends up
// containing exactly the provided records for that pair, and no other
// records are affected. Existing records are matched by name and type —
// not by value, which is what is being set — and updated in place; stored
// records of a pair beyond the input are deleted. It returns the records
// that were set.
func (p *Provider) SetRecords(ctx context.Context, zone string, records []libdns.Record) ([]libdns.Record, error) {
	zone = normalizeZone(zone)

	if err := p.ensureClient(); err != nil {
		return nil, err
	}

	zoneID, err := p.client.getZoneID(ctx, zone)
	if err != nil {
		return nil, fmt.Errorf("resolve zone: %w", err)
	}

	existing, err := p.client.getRecords(ctx, zoneID)
	if err != nil {
		return nil, fmt.Errorf("get existing records: %w", err)
	}

	inputPairs := make(map[string]bool, len(records))
	for _, r := range records {
		inputPairs[pairKeyInput(r.RR(), zone)] = true
	}

	// IDs of existing records already updated by an earlier input record,
	// so that two input records of the same pair never update the same
	// stored record.
	consumed := make(map[string]bool)

	var set []libdns.Record
	for _, r := range records {
		rec, consumedID, err := p.applySetRecord(ctx, zoneID, existing, consumed, r, zone)
		if err != nil {
			return set, err
		}
		if consumedID != "" {
			consumed[consumedID] = true
		}
		set = append(set, rec)
	}

	// Parity: for each pair in the input, any stored record of that pair
	// that was not updated in place must not remain in the zone.
	if err := p.deleteStaleRecords(ctx, zoneID, existing, consumed, inputPairs); err != nil {
		return set, err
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

// applySetRecord applies one input record to the zone: it updates the
// first stored record of the (name, type) pair not yet consumed in place,
// or creates a new record if none exists. It returns the set record and
// the ID of the stored record consumed, or an empty ID if a new record
// was created.
func (p *Provider) applySetRecord(ctx context.Context, zoneID string, existing []hostupRecord, consumed map[string]bool, r libdns.Record, zone string) (libdns.Record, string, error) {
	rr := r.RR()
	hrec := toHostupRecord(r, zone)

	var match *hostupRecord
	for i := range existing {
		e := &existing[i]
		if consumed[e.ID] || e.Type != rr.Type || pairKeyStored(e) != pairKeyInput(rr, zone) {
			continue
		}
		match = e
		break
	}

	if match != nil {
		updated, err := p.client.updateRecord(ctx, zoneID, match.ID, hrec)
		if err != nil {
			return nil, "", fmt.Errorf("update record %s %s: %w", rr.Type, rr.Name, err)
		}
		return toLibdnsRecord(updated, zone), match.ID, nil
	}

	created, err := p.client.createRecord(ctx, zoneID, hrec)
	if err != nil {
		return nil, "", fmt.Errorf("create record %s %s: %w", rr.Type, rr.Name, err)
	}
	return toLibdnsRecord(created, zone), "", nil
}

// deleteStaleRecords removes every stored record of a (name, type) pair
// present in the input that was not updated in place, so the zone's RRset
// contains exactly the input records for that pair.
func (p *Provider) deleteStaleRecords(ctx context.Context, zoneID string, existing []hostupRecord, consumed map[string]bool, inputPairs map[string]bool) error {
	for i := range existing {
		e := &existing[i]
		if consumed[e.ID] || !inputPairs[pairKeyStored(e)] {
			continue
		}
		if err := p.client.deleteRecord(ctx, zoneID, e.ID); err != nil {
			return fmt.Errorf("delete record %s %s: %w", e.Type, e.Name, err)
		}
	}
	return nil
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

// pairKeyInput renders the (name, type) pair of an input record as a
// string key: the type plus the normalized bare FQDN the record refers
// to. An input name is zone-relative (or a dot-terminated FQDN) and is
// absolutized against the zone.
func pairKeyInput(rr libdns.RR, zone string) string {
	return rr.Type + "\x00" + normalizeName(libdns.AbsoluteName(rr.Name, zone))
}

// pairKeyStored renders the (name, type) pair of a stored record as a
// string key; stored names are already the bare FQDN the API returns.
func pairKeyStored(r *hostupRecord) string {
	return r.Type + "\x00" + normalizeName(r.Name)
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
