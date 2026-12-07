package autoconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// DefaultDoHURL is a DNS-over-HTTPS endpoint speaking the JSON API.
const DefaultDoHURL = "https://cloudflare-dns.com/dns-query"

// DoHResolver answers MX and SRV lookups over DNS-over-HTTPS (JSON API), so
// that they travel through HTTP's own route, e.g. a proxy, instead of the
// system resolver.
type DoHResolver struct {
	HTTP *http.Client
	URL  string // DefaultDoHURL when empty
}

var _ Resolver = (*DoHResolver)(nil)

type dohAnswer struct {
	Type int    `json:"type"`
	Data string `json:"data"`
}

func (r *DoHResolver) query(ctx context.Context, name string, typ string, want int) ([]string, error) {
	base := r.URL
	if base == "" {
		base = DefaultDoHURL
	}
	u := base + "?name=" + url.QueryEscape(name) + "&type=" + typ
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-json")
	client := r.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, &net.DNSError{Err: err.Error(), Name: name}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &net.DNSError{Err: "doh: " + resp.Status, Name: name}
	}
	var body struct {
		Status int         `json:"Status"`
		Answer []dohAnswer `json:"Answer"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return nil, &net.DNSError{Err: "doh: " + err.Error(), Name: name}
	}
	switch body.Status {
	case 0:
	case 3: // NXDOMAIN
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	default:
		return nil, &net.DNSError{Err: fmt.Sprintf("doh: rcode %d", body.Status), Name: name}
	}
	var out []string
	for _, a := range body.Answer {
		if a.Type == want {
			out = append(out, a.Data)
		}
	}
	if len(out) == 0 {
		return nil, &net.DNSError{Err: "no " + typ + " record", Name: name, IsNotFound: true}
	}
	return out, nil
}

// LookupMX parses "pref host." answers.
func (r *DoHResolver) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	data, err := r.query(ctx, name, "MX", 15)
	if err != nil {
		return nil, err
	}
	var mxs []*net.MX
	for _, d := range data {
		f := strings.Fields(d)
		if len(f) != 2 {
			continue
		}
		pref, err := strconv.ParseUint(f[0], 10, 16)
		if err != nil {
			continue
		}
		mxs = append(mxs, &net.MX{Host: f[1], Pref: uint16(pref)})
	}
	if len(mxs) == 0 {
		return nil, &net.DNSError{Err: "no usable MX record", Name: name, IsNotFound: true}
	}
	return mxs, nil
}

// LookupSRV parses "prio weight port target." answers for _service._proto.name.
func (r *DoHResolver) LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error) {
	if service == "" || proto == "" {
		return "", nil, errors.New("doh: service and proto are required")
	}
	cname := "_" + service + "._" + proto + "." + name
	data, err := r.query(ctx, cname, "SRV", 33)
	if err != nil {
		return "", nil, err
	}
	var srvs []*net.SRV
	for _, d := range data {
		f := strings.Fields(d)
		if len(f) != 4 {
			continue
		}
		var n [3]uint64
		ok := true
		for i := range n {
			if n[i], err = strconv.ParseUint(f[i], 10, 16); err != nil {
				ok = false
			}
		}
		if !ok {
			continue
		}
		srvs = append(srvs, &net.SRV{Priority: uint16(n[0]), Weight: uint16(n[1]), Port: uint16(n[2]), Target: f[3]})
	}
	if len(srvs) == 0 {
		return "", nil, &net.DNSError{Err: "no usable SRV record", Name: cname, IsNotFound: true}
	}
	return cname, srvs, nil
}
