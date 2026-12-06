package autoconfig

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func parseFile(t *testing.T, name, email string) (Server, error) {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return ParseClientConfig(f, email)
}

// web.de's ISPDB entry uses %EMAILLOCALPART% as the username.
func TestParseClientConfigWebDE(t *testing.T) {
	got, err := parseFile(t, "web.de.xml", "a@web.de")
	want := Server{Host: "imap.web.de", Port: 993, Security: SecurityTLS, Username: "a"}
	if err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}

func TestParseClientConfigGMXAndTOnline(t *testing.T) {
	got, err := parseFile(t, "gmx.de.xml", "a@gmx.de")
	if want := (Server{"imap.gmx.net", 993, SecurityTLS, "a@gmx.de"}); err != nil || got != want {
		t.Errorf("gmx: got %+v, %v", got, err)
	}
	got, err = parseFile(t, "t-online.de.xml", "a@t-online.de")
	if want := (Server{"secureimap.t-online.de", 993, SecurityTLS, "a@t-online.de"}); err != nil || got != want {
		t.Errorf("t-online: got %+v, %v", got, err)
	}
}

func xmlWith(servers string) string {
	return `<clientConfig version="1.1"><emailProvider id="x"><domain>x.de</domain>` + servers + `</emailProvider></clientConfig>`
}

func srv(typ, host, port, sock string) string {
	return `<incomingServer type="` + typ + `"><hostname>` + host + `</hostname><port>` + port +
		`</port><socketType>` + sock + `</socketType><username>%EMAILADDRESS%</username></incomingServer>`
}

func TestParseClientConfigPrefersTLS(t *testing.T) {
	x := xmlWith(srv("imap", "imap.x.de", "143", "STARTTLS") + srv("imap", "imap.x.de", "993", "SSL"))
	got, err := ParseClientConfig(strings.NewReader(x), "a@x.de")
	want := Server{"imap.x.de", 993, SecurityTLS, "a@x.de"}
	if err != nil || got != want {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestParseClientConfigStartTLSFallback(t *testing.T) {
	x := xmlWith(srv("imap", "imap.x.de", "143", "plain") + srv("imap", "imap.x.de", "143", "STARTTLS"))
	got, err := ParseClientConfig(strings.NewReader(x), "a@x.de")
	want := Server{"imap.x.de", 143, SecurityStartTLS, "a@x.de"}
	if err != nil || got != want {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestParseClientConfigSkipsPlain(t *testing.T) {
	x := xmlWith(srv("imap", "imap.x.de", "143", "plain"))
	if _, err := ParseClientConfig(strings.NewReader(x), "a@x.de"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestParseClientConfigPOPOnly(t *testing.T) {
	x := xmlWith(srv("pop3", "pop.x.de", "995", "SSL"))
	if _, err := ParseClientConfig(strings.NewReader(x), "a@x.de"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestParseClientConfigBadXML(t *testing.T) {
	if _, err := ParseClientConfig(strings.NewReader("<nope"), "a@x.de"); err == nil {
		t.Error("expected error")
	}
}

func TestPlaceholders(t *testing.T) {
	if got := ExpandPlaceholders("%EMAILLOCALPART%", "jo@x.de"); got != "jo" {
		t.Errorf("got %q", got)
	}
	if got := ExpandPlaceholders("imap.%EMAILDOMAIN%", "jo@x.de"); got != "imap.x.de" {
		t.Errorf("got %q", got)
	}
	if got := ExpandPlaceholders("%EMAILADDRESS%", "jo@x.de"); got != "jo@x.de" {
		t.Errorf("got %q", got)
	}
	got, err := parseFile(t, "placeholders.xml", "jo@x.de")
	want := Server{"imap.x.de", 993, SecurityTLS, "jo"}
	if err != nil || got != want {
		t.Errorf("got %+v, %v", got, err)
	}
}
