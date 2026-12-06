package autoconfig

import "testing"

func TestLookupBuiltin(t *testing.T) {
	cases := map[string]struct {
		host string
		port int
		id   string
	}{
		"web.de":      {"imap.web.de", 993, "webde"},
		"gmx.de":      {"imap.gmx.net", 993, "gmx"},
		"gmx.net":     {"imap.gmx.net", 993, "gmx"},
		"t-online.de": {"secureimap.t-online.de", 993, "tonline"},
		"magenta.de":  {"secureimap.t-online.de", 993, "tonline"},
		"posteo.de":   {"posteo.de", 993, "posteo"},
		"freenet.de":  {"mx.freenet.de", 993, "freenet"},
		"mailbox.org": {"imap.mailbox.org", 993, "mailboxorg"},
	}
	for domain, c := range cases {
		p, ok := Lookup(domain)
		if !ok {
			t.Fatalf("Lookup(%q) not found", domain)
		}
		if p.ID != c.id {
			t.Errorf("%s: ID = %q, want %q", domain, p.ID, c.id)
		}
		email := "x@" + domain
		want := Server{Host: c.host, Port: c.port, Security: SecurityTLS, Username: email}
		if got := p.ServerFor(email); got != want {
			t.Errorf("%s: ServerFor = %+v, want %+v", domain, got, want)
		}
	}
	if _, ok := Lookup("WEB.DE"); !ok {
		t.Error("Lookup must be case-insensitive")
	}
}

func TestAllProviderIDsPresent(t *testing.T) {
	ids := []string{"webde", "gmx", "tonline", "freenet", "posteo", "mailboxorg", "ionos", "strato", "arcor", "mailde", "vodafone", "google", "yahoo", "microsoft"}
	have := map[string]bool{}
	for _, p := range providers {
		have[p.ID] = true
		if p.Security != SecurityTLS && p.Security != SecurityStartTLS {
			t.Errorf("%s: bad security %q", p.ID, p.Security)
		}
		if p.Source == "" {
			t.Errorf("%s: missing source", p.ID)
		}
	}
	for _, id := range ids {
		if !have[id] {
			t.Errorf("missing provider %s", id)
		}
	}
}

func TestLookupOAuthOnly(t *testing.T) {
	for _, d := range []string{"outlook.de", "hotmail.de", "outlook.com"} {
		p, ok := Lookup(d)
		if !ok || !p.OAuthOnly || p.ID != "microsoft" {
			t.Errorf("%s: got %+v ok=%v", d, p, ok)
		}
	}
}

func TestLookupMX(t *testing.T) {
	if p, ok := LookupMX("mx00.ionos.de."); !ok || p.ID != "ionos" {
		t.Errorf("ionos MX: %+v %v", p, ok)
	}
	if p, ok := LookupMX("mx01.emig.gmx.net"); !ok || p.ID != "gmx" {
		t.Errorf("gmx MX: %+v %v", p, ok)
	}
	if p, ok := LookupMX("MX.RZONE.DE"); !ok || p.ID != "strato" {
		t.Errorf("strato MX: %+v %v", p, ok)
	}
	if _, ok := LookupMX("mx.example.org"); ok {
		t.Error("example.org must not match")
	}
	if _, ok := LookupMX("mx.notgmx.net"); ok {
		t.Error("suffix must match on label boundary")
	}
}

func TestSplitEmail(t *testing.T) {
	l, d, err := SplitEmail(" Anna.B@WEB.DE ")
	if err != nil || l != "Anna.B" || d != "web.de" {
		t.Errorf("got %q %q %v", l, d, err)
	}
	for _, bad := range []string{"nope", "a@", "@b.de", ""} {
		if _, _, err := SplitEmail(bad); err == nil {
			t.Errorf("SplitEmail(%q) should fail", bad)
		}
	}
}
