# libdns-gigahost

[libdns](https://github.com/libdns/libdns) provider for [Gigahost](https://gigahost.no) DNS.

It implements `RecordGetter`, `RecordAppender` and `RecordDeleter`, which
is what ACME DNS-01 clients such as [certmagic](https://github.com/caddyserver/certmagic)
need. `SetRecords` and `ListZones` are not implemented.

## Configuration

| Field    | JSON      | Meaning                                       |
| -------- | --------- | --------------------------------------------- |
| `APIKey` | `api_key` | Gigahost API key with permission to edit DNS. |

```go
p := &gigahost.Provider{APIKey: os.Getenv("GIGAHOST_TOKEN")}
recs, err := p.AppendRecords(ctx, "example.com.", []libdns.Record{
	libdns.TXT{Name: "_acme-challenge", TTL: time.Minute, Text: "token"},
})
```

The zone must exist in the Gigahost account. Gigahost accepts and stores
records for zones whose nameservers point elsewhere, but they are only
served once the zone is delegated to `ns1`–`ns3.gigahost.no`.

## Behaviour

- Appending a record that already exists succeeds and changes nothing, so
  two values on one name (a wildcard certificate) coexist.
- Deleting removes only records whose name, type and value match; missing
  records are ignored. An empty value is an error, not a wildcard.
- Gigahost keeps one TTL per name and type, so each append sets the TTL of
  every record in that set. A zero TTL means Gigahost's default, 3600s.
- Calls on one `Provider` run one at a time: Gigahost silently drops writes
  that race on the same name. Separate `Provider` values or processes
  writing to the same name are not protected.
- Built and tested for TXT. `AppendRecords` does not support MX or SRV:
  Gigahost takes their priority as a separate field, which is not sent.

## Testing

`go test ./...` runs against an in-memory fake of the API. To run against
the live API, which creates and removes `_acme-challenge` TXT records:

```sh
GIGAHOST_TOKEN=... GIGAHOST_TEST_ZONE=example.com. go test -run Live -v ./...
```
