package autoconfig

import (
	"encoding/xml"
	"io"
	"strings"
)

type clientConfig struct {
	Servers []struct {
		Type       string `xml:"type,attr"`
		Hostname   string `xml:"hostname"`
		Port       int    `xml:"port"`
		SocketType string `xml:"socketType"`
		Username   string `xml:"username"`
	} `xml:"emailProvider>incomingServer"`
}

// ParseClientConfig reads a Mozilla autoconfig document and returns the best
// IMAP server: first TLS entry, else first STARTTLS entry. Plain is skipped.
func ParseClientConfig(r io.Reader, email string) (Server, error) {
	var cc clientConfig
	if err := xml.NewDecoder(r).Decode(&cc); err != nil {
		return Server{}, err
	}
	var starttls *Server
	for _, s := range cc.Servers {
		if !strings.EqualFold(strings.TrimSpace(s.Type), "imap") {
			continue
		}
		var sec Security
		switch strings.ToUpper(strings.TrimSpace(s.SocketType)) {
		case "SSL":
			sec = SecurityTLS
		case "STARTTLS":
			sec = SecurityStartTLS
		default:
			continue
		}
		srv := Server{
			Host:     strings.TrimSpace(ExpandPlaceholders(s.Hostname, email)),
			Port:     s.Port,
			Security: sec,
			Username: strings.TrimSpace(ExpandPlaceholders(s.Username, email)),
		}
		if srv.Host == "" || srv.Port <= 0 {
			continue
		}
		if sec == SecurityTLS {
			return srv, nil
		}
		if starttls == nil {
			c := srv
			starttls = &c
		}
	}
	if starttls != nil {
		return *starttls, nil
	}
	return Server{}, ErrNotFound
}

// ExpandPlaceholders substitutes %EMAILADDRESS%, %EMAILLOCALPART%, %EMAILDOMAIN%.
func ExpandPlaceholders(s, email string) string {
	local, domain, err := SplitEmail(email)
	if err != nil {
		return s
	}
	return strings.NewReplacer(
		"%EMAILADDRESS%", local+"@"+domain,
		"%EMAILLOCALPART%", local,
		"%EMAILDOMAIN%", domain,
	).Replace(s)
}
