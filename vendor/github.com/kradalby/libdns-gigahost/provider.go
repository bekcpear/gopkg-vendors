// Package gigahost implements a [libdns] provider for Gigahost DNS
// (https://gigahost.no).
//
// Gigahost keeps one TTL per RRset: every append rewrites the TTL of all
// records sharing its name and type, and a zero TTL resets it to 3600s.
//
// The API accepts records for zones whose nameservers are not Gigahost's
// and reports success; such records are stored but not served publicly.
package gigahost

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kradalby/gigahost-go/client"
	"github.com/libdns/libdns"
)

// Provider manages records in Gigahost DNS zones. Zone names are
// fully qualified; record names are relative to the zone.
type Provider struct {
	// APIKey is a Gigahost API key with DNS permission.
	APIKey string `json:"api_key,omitempty"`

	baseURL string // tests only

	// mu serialises every call. Gigahost drops some of several concurrent
	// writes to one RRset while reporting success for all of them.
	mu     sync.Mutex
	client *client.Client
}

var (
	_ libdns.RecordGetter   = (*Provider)(nil)
	_ libdns.RecordAppender = (*Provider)(nil)
	_ libdns.RecordDeleter  = (*Provider)(nil)
)

// GetRecords returns all records in the zone.
func (p *Provider) GetRecords(ctx context.Context, zone string) ([]libdns.Record, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	c, zoneID, err := p.zone(ctx, zone)
	if err != nil {
		return nil, err
	}

	existing, err := c.DNS.ListRecords(ctx, zoneID)
	if err != nil {
		return nil, err
	}

	recs := make([]libdns.Record, 0, len(existing))
	for _, r := range existing {
		recs = append(recs, parse(toRR(r)))
	}

	return recs, nil
}

// AppendRecords adds recs to the zone next to any existing records.
// Appending a record that already exists succeeds without change.
func (p *Provider) AppendRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	c, zoneID, err := p.zone(ctx, zone)
	if err != nil {
		return nil, err
	}

	var added []libdns.Record

	for _, rec := range recs {
		rr := rec.RR()

		err := c.DNS.CreateRecord(ctx, zoneID, client.CreateRecordRequest{
			Name:  rr.Name,
			Type:  client.RecordType(rr.Type),
			Value: rr.Data,
			TTL:   int(rr.TTL.Seconds()),
		})
		if err != nil && !alreadyExists(err) {
			return added, err
		}

		added = append(added, parse(rr))
	}

	return added, nil
}

// DeleteRecords removes the records matching recs by name, type and
// value, and returns those it removed. Records that do not exist are
// ignored. TTL is not compared, as Gigahost rewrites it per RRset. Unlike
// the libdns convention, an empty value is an error rather than a
// wildcard: deleting every value at a name is never what an ACME client
// wants.
func (p *Provider) DeleteRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	c, zoneID, err := p.zone(ctx, zone)
	if err != nil {
		return nil, err
	}

	existing, err := c.DNS.ListRecords(ctx, zoneID)
	if err != nil {
		return nil, err
	}

	var deleted []libdns.Record

	for _, rec := range recs {
		want := rec.RR()
		if want.Data == "" {
			return deleted, fmt.Errorf("gigahost: refusing to delete %q without a value", want.Name)
		}

		for _, r := range existing {
			got := toRR(r)
			if !strings.EqualFold(got.Name, want.Name) || got.Data != want.Data ||
				(want.Type != "" && got.Type != want.Type) {
				continue
			}

			// The client always sends the value, so this removes one
			// record, not the whole RRset.
			err := c.DNS.DeleteRecord(ctx, zoneID, r.ID, client.DeleteRecordRequest{
				Name:     r.Name,
				Type:     r.Type,
				Value:    r.Value,
				Priority: r.Priority,
			})
			if client.IsNotFound(err) {
				continue
			}

			if err != nil {
				return deleted, err
			}

			deleted = append(deleted, parse(got))
		}
	}

	return deleted, nil
}

// zone returns the API client and the ID of the named zone.
func (p *Provider) zone(ctx context.Context, name string) (*client.Client, string, error) {
	if p.client == nil {
		if p.APIKey == "" {
			return nil, "", errors.New("gigahost: api_key is not set")
		}

		opts := []client.Option{client.WithToken(p.APIKey)}
		if p.baseURL != "" {
			opts = append(opts, client.WithBaseURL(p.baseURL))
		}

		c, err := client.NewClient(opts...)
		if err != nil {
			return nil, "", err
		}

		p.client = c
	}

	zones, err := p.client.DNS.ListZones(ctx)
	if err != nil {
		return nil, "", err
	}

	name = strings.TrimSuffix(name, ".")
	for _, z := range zones {
		if strings.EqualFold(z.Name, name) {
			return p.client, z.ID, nil
		}
	}

	return nil, "", fmt.Errorf("gigahost: zone %q not found in account", name)
}

// alreadyExists reports whether err is Gigahost rejecting an exact
// duplicate of an existing record.
func alreadyExists(err error) bool {
	var apiErr *client.APIError

	return errors.As(err, &apiErr) &&
		apiErr.StatusCode == http.StatusBadRequest &&
		strings.Contains(apiErr.Message, "already exists")
}

func toRR(r client.DNSRecord) libdns.RR {
	data := r.Value
	// Gigahost returns MX and SRV priority apart from the value.
	if r.Priority != nil {
		data = fmt.Sprintf("%d %s", *r.Priority, r.Value)
	}

	return libdns.RR{
		Name: r.Name,
		Type: string(r.Type),
		TTL:  time.Duration(r.TTL) * time.Second,
		Data: data,
	}
}

// parse returns the typed libdns record for rr, or rr itself when its
// data does not parse.
func parse(rr libdns.RR) libdns.Record {
	rec, err := rr.Parse()
	if err != nil {
		return rr
	}

	return rec
}
