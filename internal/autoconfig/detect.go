package autoconfig

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultISPDBBase   = "https://autoconfig.thunderbird.net/v1.1/"
	defaultStepTimeout = 5 * time.Second
	maxConfigBody      = 1 << 20 // 1 MiB
)

type Resolver interface {
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)
}

type Cache interface {
	GetAutoconfig(domain string) (Result, bool, error)
	PutAutoconfig(domain string, r Result) error
}

// ProbeFunc performs a TLS/STARTTLS handshake and reads the IMAP greeting.
// It must never send credentials.
type ProbeFunc func(ctx context.Context, s Server) error

type Detector struct {
	HTTP         *http.Client
	Resolver     Resolver
	Probe        ProbeFunc
	Cache        Cache // may be nil
	ISPDBBase    string
	ProviderURLs func(domain string) []string
	StepTimeout  time.Duration
	// Dial opens the TCP connections of the default probe; nil means a
	// direct net.Dialer.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

func NewDetector(c Cache) *Detector {
	d := &Detector{
		HTTP: &http.Client{CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			if req.URL.Scheme != "https" {
				return errors.New("autoconfig: refusing non-https redirect")
			}
			return nil
		}},
		Resolver:    net.DefaultResolver,
		Cache:       c,
		ISPDBBase:   defaultISPDBBase,
		StepTimeout: defaultStepTimeout,
	}
	d.Probe = d.defaultProbe
	return d
}

func (d *Detector) timeout() time.Duration {
	if d.StepTimeout > 0 {
		return d.StepTimeout
	}
	return defaultStepTimeout
}

// Detect finds IMAP settings for email: cache, builtin, ISPDB, provider URLs,
// MX, SRV, then guessed host names verified with Probe.
func (d *Detector) Detect(ctx context.Context, email string) (Result, error) {
	local, domain, err := SplitEmail(email)
	if err != nil {
		return Result{}, err
	}
	email = local + "@" + domain

	if d.Cache != nil {
		if r, ok, err := d.Cache.GetAutoconfig(domain); err == nil && ok {
			r.Server.Username = expandUser(r.Server.Username, email)
			r.Source = "cache"
			return r, nil
		}
	}

	if p, ok := Lookup(domain); ok {
		if p.OAuthOnly {
			return Result{}, ErrOAuthOnly
		}
		return Result{Server: p.ServerFor(email), Source: "builtin", ProviderID: p.ID}, nil
	}

	r, err := d.network(ctx, email, domain)
	if err != nil {
		return Result{}, err
	}
	if d.Cache != nil {
		c := r
		c.Server.Username = templateUser(c.Server.Username, email)
		_ = d.Cache.PutAutoconfig(domain, c)
	}
	return r, nil
}

func (d *Detector) network(ctx context.Context, email, domain string) (Result, error) {
	// ISPDB by domain.
	if s, ok := d.fetchConfig(ctx, d.ISPDBBase+domain, email); ok {
		return Result{Server: s, Source: "ispdb"}, nil
	}
	// Provider-hosted autoconfig.
	{
		var urls []string
		if d.ProviderURLs != nil {
			urls = d.ProviderURLs(domain)
		} else {
			urls = defaultProviderURLs(domain, email)
		}
		for _, u := range urls {
			if s, ok := d.fetchConfig(ctx, u, email); ok {
				return Result{Server: s, Source: "provider"}, nil
			}
		}
	}
	// MX.
	if r, ok, err := d.viaMX(ctx, email, domain); err != nil {
		return Result{}, err
	} else if ok {
		return r, nil
	}
	// SRV.
	for _, c := range []struct {
		svc string
		sec Security
	}{{"imaps", SecurityTLS}, {"imap", SecurityStartTLS}} {
		sctx, cancel := context.WithTimeout(ctx, d.timeout())
		_, recs, err := d.Resolver.LookupSRV(sctx, c.svc, "tcp", domain)
		cancel()
		if err != nil {
			continue
		}
		for _, rec := range recs {
			host := strings.TrimSuffix(rec.Target, ".")
			if host == "" || rec.Port == 0 {
				continue
			}
			return Result{
				Server: Server{Host: host, Port: int(rec.Port), Security: c.sec, Username: email},
				Source: "srv",
			}, nil
		}
	}
	// Guess.
	if d.Probe != nil {
		for _, host := range []string{"imap." + domain, "mail." + domain, domain} {
			for _, c := range []struct {
				port int
				sec  Security
			}{{993, SecurityTLS}, {143, SecurityStartTLS}} {
				s := Server{Host: host, Port: c.port, Security: c.sec, Username: email}
				pctx, cancel := context.WithTimeout(ctx, d.timeout())
				err := d.Probe(pctx, s)
				cancel()
				if err == nil {
					return Result{Server: s, Source: "guess"}, nil
				}
				if ctx.Err() != nil {
					return Result{}, ctx.Err()
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return Result{}, ErrNotFound
}

// defaultProviderURLs lists the provider-hosted autoconfig locations.
func defaultProviderURLs(domain, email string) []string {
	return []string{
		"https://autoconfig." + domain + "/mail/config-v1.1.xml?emailaddress=" + url.QueryEscape(email),
		"https://" + domain + "/.well-known/autoconfig/mail/config-v1.1.xml",
	}
}

func (d *Detector) viaMX(ctx context.Context, email, domain string) (Result, bool, error) {
	mctx, cancel := context.WithTimeout(ctx, d.timeout())
	mxs, err := d.Resolver.LookupMX(mctx, domain)
	cancel()
	if err != nil || len(mxs) == 0 {
		return Result{}, false, nil
	}
	// Prefer the lowest preference value.
	best := mxs[0]
	for _, m := range mxs[1:] {
		if m.Pref < best.Pref {
			best = m
		}
	}
	host := strings.ToLower(strings.TrimSuffix(best.Host, "."))
	if p, ok := LookupMX(host); ok {
		if p.OAuthOnly {
			return Result{}, false, ErrOAuthOnly
		}
		return Result{Server: p.ServerFor(email), Source: "mx", ProviderID: p.ID}, true, nil
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return Result{}, false, nil
	}
	reg := strings.Join(labels[len(labels)-2:], ".")
	if reg == domain {
		return Result{}, false, nil
	}
	if p, ok := Lookup(reg); ok {
		if p.OAuthOnly {
			return Result{}, false, ErrOAuthOnly
		}
		return Result{Server: p.ServerFor(email), Source: "mx", ProviderID: p.ID}, true, nil
	}
	if s, ok := d.fetchConfig(ctx, d.ISPDBBase+reg, email); ok {
		return Result{Server: s, Source: "mx"}, true, nil
	}
	return Result{}, false, nil
}

// fetchConfig GETs an autoconfig document; any failure is a miss.
func (d *Detector) fetchConfig(ctx context.Context, u, email string) (Server, bool) {
	cctx, cancel := context.WithTimeout(ctx, d.timeout())
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, u, nil)
	if err != nil {
		return Server{}, false
	}
	client := d.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Server{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Server{}, false
	}
	s, err := ParseClientConfig(io.LimitReader(resp.Body, maxConfigBody), email)
	if err != nil {
		return Server{}, false
	}
	if s.Username == "" {
		s.Username = email
	}
	return s, true
}

func templateUser(user, email string) string {
	local, _, _ := SplitEmail(email)
	switch user {
	case email:
		return "%EMAILADDRESS%"
	case local:
		return "%EMAILLOCALPART%"
	}
	return user
}

func expandUser(user, email string) string {
	if user == "" {
		return email
	}
	return ExpandPlaceholders(user, email)
}

// defaultProbe dials, completes the TLS or STARTTLS handshake and checks the
// IMAP greeting. It never sends credentials.
func (d *Detector) defaultProbe(ctx context.Context, s Server) error {
	dial := d.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: d.timeout()}).DialContext
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	dctx, cancel := context.WithTimeout(ctx, d.timeout())
	conn, err := dial(dctx, "tcp", addr)
	cancel()
	if err != nil {
		return err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(d.timeout()))
	}
	cfg := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	switch s.Security {
	case SecurityTLS:
		tc := tls.Client(conn, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			return err
		}
		return expectGreeting(bufio.NewReader(tc))
	case SecurityStartTLS:
		br := bufio.NewReader(conn)
		if err := expectGreeting(br); err != nil {
			return err
		}
		if _, err := io.WriteString(conn, "a STARTTLS\r\n"); err != nil {
			return err
		}
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return err
			}
			if strings.HasPrefix(line, "a ") {
				if !strings.HasPrefix(line, "a OK") {
					return fmt.Errorf("starttls refused: %s", strings.TrimSpace(line))
				}
				break
			}
		}
		tc := tls.Client(conn, cfg)
		return tc.HandshakeContext(ctx)
	}
	return errors.New("autoconfig: unsupported security " + string(s.Security))
}

func expectGreeting(br *bufio.Reader) error {
	line, err := br.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.HasPrefix(line, "* OK") {
		return fmt.Errorf("unexpected greeting: %q", strings.TrimSpace(line))
	}
	return nil
}
