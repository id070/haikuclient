package autoconfig

import (
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
)

//go:embed providers.json
var providersJSON []byte

var providers []Provider

func init() {
	if err := json.Unmarshal(providersJSON, &providers); err != nil {
		panic("autoconfig: bad providers.json: " + err.Error())
	}
}

// SplitEmail trims the address and lower-cases the domain part.
func SplitEmail(email string) (local, domain string, err error) {
	email = strings.TrimSpace(email)
	i := strings.LastIndex(email, "@")
	if i <= 0 || i == len(email)-1 {
		return "", "", errors.New("autoconfig: invalid e-mail address")
	}
	return email[:i], strings.ToLower(email[i+1:]), nil
}

// Lookup finds a built-in provider by mail domain (case-insensitive).
func Lookup(domain string) (Provider, bool) {
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	for _, p := range providers {
		for _, d := range p.Domains {
			if d == domain {
				return p, true
			}
		}
	}
	return Provider{}, false
}

// LookupMX finds a provider whose MX suffix matches mxHost on a label boundary.
func LookupMX(mxHost string) (Provider, bool) {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(mxHost), "."))
	for _, p := range providers {
		for _, s := range p.MXSuffixes {
			if h == s || strings.HasSuffix(h, "."+s) {
				return p, true
			}
		}
	}
	return Provider{}, false
}

func (p Provider) ServerFor(email string) Server {
	return Server{
		Host:     p.Host,
		Port:     p.Port,
		Security: p.Security,
		Username: ExpandPlaceholders(p.Username, email),
	}
}
