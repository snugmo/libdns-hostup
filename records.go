package hostup

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/libdns/libdns"
)

// hostupRecord represents a DNS record in HostUp API format.
type hostupRecord struct {
	ID       string `json:"id,omitempty"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Value    string `json:"value"`
	TTL      int    `json:"ttl,omitempty"`
	Priority *int   `json:"priority,omitempty"`
	Weight   *int   `json:"weight,omitempty"`
	Port     *int   `json:"port,omitempty"`
}

// hostupRecordsResponse represents the response from GET /dns-zones/{id}/records.
type hostupRecordsResponse struct {
	Zone    hostupZone     `json:"zone"`
	Records []hostupRecord `json:"records"`
}

// hostupZone represents a DNS zone in HostUp API format.
type hostupZone struct {
	ID                     string `json:"id"`
	Name                   string `json:"name"`
	Status                 string `json:"status"`
	RecordCount            int    `json:"recordCount"`
	TotalRecordCount       int    `json:"totalRecordCount"`
	ExceedsLiveRecordLimit bool   `json:"exceedsLiveRecordLimit"`
}

// hostupZonesResponse represents the response from GET /dns-zones.
type hostupZonesResponse struct {
	Data       []hostupZone `json:"data"`
	HasMore    bool         `json:"hasMore"`
	NextCursor *string      `json:"nextCursor"`
}

// toLibdnsRecord converts a HostUp record to a libdns Record.
// zoneName is the zone this record belongs to (e.g., "example.com").
func toLibdnsRecord(r hostupRecord, zoneName string) libdns.Record {
	name := libdns.RelativeName(r.Name, zoneName)
	ttl := time.Duration(r.TTL) * time.Second

	switch r.Type {
	case "A", "AAAA":
		if ip, ok := parseIP(r.Value); ok {
			return libdns.Address{Name: name, TTL: ttl, IP: ip}
		}
	case "TXT":
		return libdns.TXT{Name: name, TTL: ttl, Text: r.Value}
	case "CNAME":
		return libdns.CNAME{Name: name, TTL: ttl, Target: r.Value}
	case "MX":
		if r.Priority != nil {
			return libdns.MX{Name: name, TTL: ttl, Preference: uint16(*r.Priority), Target: r.Value}
		}
		return libdns.MX{Name: name, TTL: ttl, Target: r.Value}
	case "NS":
		return libdns.NS{Name: name, TTL: ttl, Target: r.Value}
	case "SRV":
		if srv := parseSRV(r, zoneName, ttl); srv != nil {
			return *srv
		}
	case "CAA":
		if caa := parseCAA(r.Value); caa != nil {
			return libdns.CAA{Name: name, TTL: ttl, Flags: caa.Flags, Tag: caa.Tag, Value: caa.Value}
		}
	}

	// Fallback for unsupported types (PTR, SOA, SPF, etc.)
	return libdns.RR{
		Type: r.Type,
		Name: name,
		Data: r.Value,
		TTL:  ttl,
	}
}

// toHostupRecord converts a libdns Record to a HostUp record request body.
// zoneName is the zone this record belongs to (e.g., "example.com").
func toHostupRecord(r libdns.Record, zoneName string) hostupRecord {
	name := libdns.AbsoluteName(r.RR().Name, zoneName)

	// Handle type-specific record structs
	switch rec := r.(type) {
	case libdns.Address:
		return hostupRecord{
			Type:  rec.RR().Type,
			Name:  name,
			Value: rec.IP.String(),
			TTL:   int(rec.TTL.Seconds()),
		}
	case libdns.TXT:
		return hostupRecord{
			Type:  "TXT",
			Name:  name,
			Value: rec.Text,
			TTL:   int(rec.TTL.Seconds()),
		}
	case libdns.CNAME:
		return hostupRecord{
			Type:  "CNAME",
			Name:  name,
			Value: rec.Target,
			TTL:   int(rec.TTL.Seconds()),
		}
	case libdns.MX:
		p := int(rec.Preference)
		return hostupRecord{
			Type:     "MX",
			Name:     name,
			Value:    rec.Target,
			Priority: &p,
			TTL:      int(rec.TTL.Seconds()),
		}
	case libdns.NS:
		return hostupRecord{
			Type:  "NS",
			Name:  name,
			Value: rec.Target,
			TTL:   int(rec.TTL.Seconds()),
		}
	case libdns.SRV:
		p := uint16(rec.Priority)
		w := uint16(rec.Weight)
		port := uint16(rec.Port)
		pInt := int(p)
		wInt := int(w)
		portInt := int(port)
		return hostupRecord{
			Type:     "SRV",
			Name:     name,
			Value:    rec.Target,
			Priority: &pInt,
			Weight:   &wInt,
			Port:     &portInt,
			TTL:      int(rec.TTL.Seconds()),
		}
	case libdns.CAA:
		value := fmt.Sprintf("%d %s %s", rec.Flags, rec.Tag, strconv.Quote(rec.Value))
		return hostupRecord{
			Type:  "CAA",
			Name:  name,
			Value: value,
			TTL:   int(rec.TTL.Seconds()),
		}
	}

	// Fallback for generic RR types
	rr := r.RR()
	hrec := hostupRecord{
		Type:  rr.Type,
		Name:  name,
		Value: rr.Data,
	}
	if rr.TTL > 0 {
		hrec.TTL = int(rr.TTL.Seconds())
	}

	// Parse MX priority from Data for generic RR records
	if rr.Type == "MX" {
		if priority, target, ok := parseMXValue(rr.Data); ok {
			hrec.Value = target
			p := priority
			hrec.Priority = &p
		}
	}

	return hrec
}

// parseMXValue tries to parse "priority target" from MX value.
func parseMXValue(value string) (int, string, bool) {
	for i, c := range value {
		if c == ' ' || c == '\t' {
			var priority int
			if _, err := fmt.Sscanf(value[:i], "%d", &priority); err == nil {
				return priority, value[i+1:], true
			}
		}
	}
	return 0, value, false
}

// parseIP parses an IP address from a string.
func parseIP(s string) (netip.Addr, bool) {
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return ip, true
}

// parseSRV parses an SRV record from a HostUp record. HostUp stores SRV
// names as the full FQDN including the "_service._proto" prefixes
// (e.g. "_sip._tcp.example.com"); libdns.SRV wants those split into
// Service and Transport with the bare owner name, and rebuilds the
// FQDN itself in RR(). If the leading labels are not underscored, the
// full name is kept as-is (libdns uses it verbatim when Service and
// Transport are empty).
func parseSRV(r hostupRecord, zoneName string, ttl time.Duration) *libdns.SRV {
	if r.Priority == nil || r.Weight == nil || r.Port == nil {
		return nil
	}
	service, transport, owner, ok := splitSRVName(r.Name, zoneName)
	if !ok {
		// Keep the full name (minus a trailing dot) with empty
		// Service/Transport so SRV.RR() returns it verbatim. Note
		// libdns.RelativeName cannot be used here: it strips a zone
		// suffix without checking label boundaries, mangling e.g. an
		// apex "_sip._tcp.example.com" into "_sip._tcp".
		service, transport = "", ""
		owner = strings.TrimSuffix(r.Name, ".")
	}
	return &libdns.SRV{
		Service:   service,
		Transport: transport,
		Name:      owner,
		TTL:       ttl,
		Priority:  uint16(*r.Priority),
		Weight:    uint16(*r.Weight),
		Port:      uint16(*r.Port),
		Target:    r.Value,
	}
}

// splitSRVName splits a stored SRV FQDN into its service, transport and
// owner-name parts, relative to zoneName. It reports false if the name
// does not start with the expected "_service._proto." labels or cannot
// be expressed relative to the zone.
func splitSRVName(name, zoneName string) (service, transport, owner string, ok bool) {
	name = strings.TrimSuffix(name, ".")
	labels := strings.Split(name, ".")
	if len(labels) < 3 || !strings.HasPrefix(labels[0], "_") || !strings.HasPrefix(labels[1], "_") {
		return "", "", "", false
	}
	service = strings.TrimPrefix(labels[0], "_")
	transport = strings.TrimPrefix(labels[1], "_")
	owner = strings.Join(labels[2:], ".")
	rel := libdns.RelativeName(owner, zoneName)
	if rel == "" || rel == "@" {
		// Zone apex: "@" is fine, but an empty owner would make the
		// FQDN rebuild in SRV.RR() lose the zone. Treat as unparseable
		// so the caller keeps the full name.
		return "", "", "", false
	}
	return service, transport, rel, true
}

// caaRecord holds parsed CAA fields.
type caaRecord struct {
	Flags uint8
	Tag   string
	Value string
}

// parseCAA parses a CAA record value in "flags tag \"value\"" format.
func parseCAA(value string) *caaRecord {
	parts := strings.SplitN(value, " ", 3)
	if len(parts) < 2 {
		return nil
	}
	flags, err := strconv.ParseUint(parts[0], 10, 8)
	if err != nil {
		return nil
	}
	caa := &caaRecord{Flags: uint8(flags), Tag: parts[1]}
	if len(parts) == 3 {
		// Remove surrounding quotes if present
		caa.Value = strings.Trim(parts[2], "\"")
	}
	return caa
}
