// Package autoconfig finds IMAP server settings for an e-mail address.
package autoconfig

import "errors"

type Security string

const (
	SecurityTLS      Security = "tls"
	SecurityStartTLS Security = "starttls"
)

type Server struct {
	Host     string
	Port     int
	Security Security
	Username string
}

// Result.Source is one of: builtin, ispdb, provider, mx, srv, guess, cache, manual.
type Result struct {
	Server     Server
	Source     string
	ProviderID string
}

type Provider struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Domains    []string `json:"domains"`
	MXSuffixes []string `json:"mxSuffixes"`
	Host       string   `json:"host"`
	Port       int      `json:"port"`
	Security   Security `json:"security"`
	// Username is a template: "%EMAILADDRESS%" or "%EMAILLOCALPART%".
	Username  string `json:"username"`
	OAuthOnly bool   `json:"oauthOnly"`
	Source    string `json:"source"`
}

var (
	ErrNotFound  = errors.New("autoconfig: server not found")
	ErrOAuthOnly = errors.New("autoconfig: provider requires OAuth")
)
