package autoconfig

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type failTransport struct{ calls atomic.Int32 }

func (f *failTransport) RoundTrip(*http.Request) (*http.Response, error) {
	f.calls.Add(1)
	return nil, errors.New("network disabled")
}

func failingHTTP() (*http.Client, *failTransport) {
	ft := &failTransport{}
	return &http.Client{Transport: ft}, ft
}

type fakeResolver struct {
	mx  map[string][]*net.MX
	srv map[string][]*net.SRV // key: service
}

func (f fakeResolver) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if v, ok := f.mx[name]; ok {
		return v, nil
	}
	return nil, errors.New("no mx")
}

func (f fakeResolver) LookupSRV(_ context.Context, service, _, name string) (string, []*net.SRV, error) {
	if v, ok := f.srv[service]; ok {
		return "", v, nil
	}
	return "", nil, errors.New("no srv")
}

func noProbe(context.Context, Server) error { return errors.New("probe fails") }

type memCache struct {
	m map[string]Result
}

func (c *memCache) GetAutoconfig(d string) (Result, bool, error) {
	r, ok := c.m[d]
	return r, ok, nil
}
func (c *memCache) PutAutoconfig(d string, r Result) error {
	if c.m == nil {
		c.m = map[string]Result{}
	}
	c.m[d] = r
	return nil
}

const fooXML = `<clientConfig><emailProvider id="foo.example">
<incomingServer type="imap"><hostname>imap.foo.example</hostname><port>993</port>
<socketType>SSL</socketType><username>%EMAILADDRESS%</username></incomingServer>
</emailProvider></clientConfig>`

func newDet(h *http.Client, r Resolver, p ProbeFunc) *Detector {
	d := NewDetector(nil)
	d.HTTP = h
	d.Resolver = r
	d.Probe = p
	d.ProviderURLs = func(string) []string { return nil }
	d.ISPDBBase = "http://invalid.invalid/"
	d.StepTimeout = time.Second
	return d
}

func TestDetectBuiltinNoNetwork(t *testing.T) {
	h, ft := failingHTTP()
	d := newDet(h, fakeResolver{}, noProbe)
	r, err := d.Detect(context.Background(), "a@web.de")
	if err != nil || r.Source != "builtin" || r.ProviderID == "" || r.Server.Username != "a@web.de" {
		t.Fatalf("got %+v %v", r, err)
	}
	if ft.calls.Load() != 0 {
		t.Fatal("network used")
	}
}

func TestDetectInvalidEmail(t *testing.T) {
	d := newDet(nil, fakeResolver{}, noProbe)
	if _, err := d.Detect(context.Background(), "nope"); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestDetectISPDB(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/foo.example" {
			io.WriteString(w, fooXML)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	d := newDet(srv.Client(), fakeResolver{}, noProbe)
	d.ISPDBBase = srv.URL + "/"
	r, err := d.Detect(context.Background(), "a@foo.example")
	if err != nil || r.Source != "ispdb" || r.Server.Host != "imap.foo.example" || r.Server.Username != "a@foo.example" {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestDetectEmptyUsernameDefaultsToEmail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Replace(fooXML, "<username>%EMAILADDRESS%</username>", "", 1))
	}))
	defer srv.Close()
	d := newDet(srv.Client(), fakeResolver{}, noProbe)
	d.ISPDBBase = srv.URL + "/"
	r, err := d.Detect(context.Background(), "a@foo.example")
	if err != nil || r.Server.Username != "a@foo.example" {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestDetectProviderURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mail/config-v1.1.xml" {
			io.WriteString(w, fooXML)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	d := newDet(srv.Client(), fakeResolver{}, noProbe)
	d.ISPDBBase = srv.URL + "/ispdb/"
	d.ProviderURLs = func(domain string) []string { return []string{srv.URL + "/mail/config-v1.1.xml"} }
	r, err := d.Detect(context.Background(), "a@foo.example")
	if err != nil || r.Source != "provider" || r.Server.Host != "imap.foo.example" {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestDetectViaMXBuiltin(t *testing.T) {
	h, _ := failingHTTP()
	res := fakeResolver{mx: map[string][]*net.MX{"foo.example": {{Host: "mx00.ionos.de.", Pref: 10}}}}
	d := newDet(h, res, noProbe)
	r, err := d.Detect(context.Background(), "a@foo.example")
	if err != nil || r.Source != "mx" || r.Server.Host != "imap.ionos.de" || r.Server.Username != "a@foo.example" || r.ProviderID != "ionos" {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestDetectViaMXRegistrableISPDB(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hoster.example" {
			io.WriteString(w, fooXML)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	res := fakeResolver{mx: map[string][]*net.MX{"foo.example": {{Host: "in.mx.hoster.example.", Pref: 10}}}}
	d := newDet(srv.Client(), res, noProbe)
	d.ISPDBBase = srv.URL + "/"
	r, err := d.Detect(context.Background(), "a@foo.example")
	if err != nil || r.Source != "mx" || r.Server.Host != "imap.foo.example" {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestDetectSRV(t *testing.T) {
	h, _ := failingHTTP()
	res := fakeResolver{srv: map[string][]*net.SRV{"imaps": {{Target: "mail.foo.example.", Port: 993}}}}
	d := newDet(h, res, noProbe)
	r, err := d.Detect(context.Background(), "a@foo.example")
	if err != nil || r.Source != "srv" || r.Server.Host != "mail.foo.example" || r.Server.Port != 993 || r.Server.Security != SecurityTLS {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestDetectSRVStartTLS(t *testing.T) {
	h, _ := failingHTTP()
	res := fakeResolver{srv: map[string][]*net.SRV{"imap": {{Target: "mail.foo.example.", Port: 143}}}}
	d := newDet(h, res, noProbe)
	r, err := d.Detect(context.Background(), "a@foo.example")
	if err != nil || r.Source != "srv" || r.Server.Security != SecurityStartTLS || r.Server.Port != 143 {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestDetectGuess(t *testing.T) {
	h, _ := failingHTTP()
	probe := func(_ context.Context, s Server) error {
		if s.Host == "mail.foo.example" && s.Port == 993 && s.Security == SecurityTLS {
			return nil
		}
		return errors.New("no")
	}
	d := newDet(h, fakeResolver{}, probe)
	r, err := d.Detect(context.Background(), "a@foo.example")
	if err != nil || r.Source != "guess" || r.Server.Host != "mail.foo.example" || r.Server.Username != "a@foo.example" {
		t.Fatalf("got %+v %v", r, err)
	}
}

func TestDetectNotFound(t *testing.T) {
	h, _ := failingHTTP()
	d := newDet(h, fakeResolver{}, noProbe)
	if _, err := d.Detect(context.Background(), "a@foo.example"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestDetectOAuthOnly(t *testing.T) {
	h, _ := failingHTTP()
	d := newDet(h, fakeResolver{mx: map[string][]*net.MX{
		"foo.example": {{Host: "x.mail.protection.outlook.com.", Pref: 0}},
	}}, noProbe)
	if _, err := d.Detect(context.Background(), "a@outlook.de"); !errors.Is(err, ErrOAuthOnly) {
		t.Fatalf("builtin: %v", err)
	}
	if _, err := d.Detect(context.Background(), "a@foo.example"); !errors.Is(err, ErrOAuthOnly) {
		t.Fatalf("mx: %v", err)
	}
}

func TestDetectUsesAndFillsCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, fooXML)
	}))
	defer srv.Close()
	c := &memCache{}
	d := newDet(srv.Client(), fakeResolver{}, noProbe)
	d.Cache = c
	d.ISPDBBase = srv.URL + "/"
	if _, err := d.Detect(context.Background(), "a@foo.example"); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.m["foo.example"]; !ok {
		t.Fatal("cache not filled")
	}
	h, ft := failingHTTP()
	d.HTTP = h
	r, err := d.Detect(context.Background(), "b@foo.example")
	if err != nil || r.Source != "cache" || r.Server.Host != "imap.foo.example" || r.Server.Username != "b@foo.example" {
		t.Fatalf("got %+v %v", r, err)
	}
	if ft.calls.Load() != 0 {
		t.Fatal("network used on cache hit")
	}
}

func TestDetectBuiltinNotCached(t *testing.T) {
	c := &memCache{}
	d := newDet(nil, fakeResolver{}, noProbe)
	d.Cache = c
	if _, err := d.Detect(context.Background(), "a@web.de"); err != nil {
		t.Fatal(err)
	}
	if len(c.m) != 0 {
		t.Fatal("builtin result cached")
	}
}

func TestDetectStepTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	res := fakeResolver{srv: map[string][]*net.SRV{"imaps": {{Target: "mail.foo.example.", Port: 993}}}}
	d := newDet(srv.Client(), res, noProbe)
	d.ISPDBBase = srv.URL + "/"
	d.StepTimeout = 100 * time.Millisecond
	start := time.Now()
	r, err := d.Detect(context.Background(), "a@foo.example")
	if err != nil || r.Source != "srv" {
		t.Fatalf("got %+v %v", r, err)
	}
	if el := time.Since(start); el > time.Second {
		t.Fatalf("took %v", el)
	}
}

func TestDefaultProviderURLsCarryEmail(t *testing.T) {
	u := defaultProviderURLs("foo.example", "a@foo.example")
	if u[0] != "https://autoconfig.foo.example/mail/config-v1.1.xml?emailaddress=a%40foo.example" {
		t.Fatal(u[0])
	}
}

func TestDetectDefaultProviderURLsUsed(t *testing.T) {
	var got []string
	h := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		got = append(got, r.URL.String())
		return nil, errors.New("x")
	})}
	d := newDet(h, fakeResolver{}, noProbe)
	d.ProviderURLs = nil
	d.Detect(context.Background(), "a@foo.example")
	found := false
	for _, u := range got {
		if strings.Contains(u, "autoconfig.foo.example") && strings.Contains(u, "emailaddress=a%40foo.example") {
			found = true
		}
	}
	if !found {
		t.Fatal(got)
	}
}

func TestDetectCancelledReturnsCtxErr(t *testing.T) {
	h, _ := failingHTTP()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	d := newDet(h, fakeResolver{}, noProbe)
	if _, err := d.Detect(ctx, "a@foo.example"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
