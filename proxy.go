package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/id070/haikuclient/internal/autoconfig"
	"github.com/id070/haikuclient/internal/errtext"
	"github.com/id070/haikuclient/internal/imapclient"
	"github.com/id070/haikuclient/internal/netproxy"
)

// ProxySettings is the proxy as shown in and sent from the settings dialog.
// Type is "none", "http" or "socks5". The stored password is never sent to
// the frontend: HasPassword says one is saved, and SetProxy keeps it when
// Password is empty and HasPassword is true.
type ProxySettings struct {
	Type        string
	Host        string
	Port        int
	Username    string
	Password    string
	HasPassword bool
	// Broken is set by GetProxy when a proxy is saved but cannot be read
	// (e.g. the password cannot be decrypted); all connections are then
	// refused until the proxy is set again.
	Broken bool
}

const (
	proxySettingKey  = "proxy"
	proxyTestTimeout = 15 * time.Second
	imageTimeout     = 30 * time.Second
	maxImageSize     = 5 << 20
	msgProxyBadHost  = "Укажите адрес прокси"
	msgProxyBadPort  = "Порт прокси — число от 1 до 65535"
	msgProxyBadAuth  = "Проверьте логин и пароль прокси"
	msgProxyNoNet    = "Через прокси нет доступа в интернет"
)

// proxyTestAddr is where SetProxy checks that the proxy works: the host the
// autoconfig lookup talks to first anyway.
var proxyTestAddr = "autoconfig.thunderbird.net:443"

// proxyRecord is the stored form; the password is sealed with the secret box.
type proxyRecord struct {
	Type     netproxy.Type
	Host     string
	Port     int
	Username string
	Password []byte `json:",omitempty"`
}

// newHTTPTransport returns the transport for every HTTP request the app
// makes. While a proxy is set every request goes through it (plain http is
// forwarded, https tunnelled; host names are resolved by the proxy); a
// blocked switch fails every request; without a proxy the system's proxy
// variables are honoured like the default transport does.
func newHTTPTransport(sw *netproxy.Switch) *http.Transport {
	return &http.Transport{
		Proxy: func(r *http.Request) (*url.URL, error) {
			if sw.Direct() {
				return http.ProxyFromEnvironment(r)
			}
			cfg := sw.Get()
			if !cfg.Enabled() {
				return nil, &netproxy.Error{Reason: netproxy.ReasonConfig, Err: errors.New("proxy settings unreadable")}
			}
			u := &url.URL{Scheme: string(cfg.Type), Host: cfg.Addr()}
			if cfg.Username != "" {
				u.User = url.UserPassword(cfg.Username, cfg.Password)
			}
			return u, nil
		},
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

// switchResolver answers DNS lookups through DNS-over-HTTPS (and so through
// the proxy) while a proxy is set, and with the system resolver otherwise.
type switchResolver struct {
	sw  *netproxy.Switch
	doh autoconfig.Resolver
}

func (r switchResolver) pick() autoconfig.Resolver {
	if r.sw.Direct() {
		return net.DefaultResolver
	}
	return r.doh
}

func (r switchResolver) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	return r.pick().LookupMX(ctx, name)
}

func (r switchResolver) LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error) {
	return r.pick().LookupSRV(ctx, service, proto, name)
}

// newDetector is autoconfig.NewDetector with every request routed through sw.
func newDetector(c autoconfig.Cache, sw *netproxy.Switch, tr http.RoundTripper) *autoconfig.Detector {
	d := autoconfig.NewDetector(c)
	d.HTTP.Transport = tr // keeps its https-only redirect policy
	d.Dial = sw.DialContext
	d.Resolver = switchResolver{sw: sw, doh: &autoconfig.DoHResolver{HTTP: &http.Client{Transport: tr}}}
	return d
}

// imapDial dials with the app's dial function, routed through the proxy.
func (a *App) imapDial(ctx context.Context, cfg imapclient.Config) (*imapclient.Conn, error) {
	cfg.Dial = a.proxy.DialContext
	return a.dial(ctx, cfg)
}

// loadProxy applies the saved proxy. A proxy that is saved but cannot be read
// blocks all connections instead of silently going direct.
func (a *App) loadProxy() {
	raw, ok, err := a.st.GetSetting(proxySettingKey)
	if err != nil {
		slog.Error("load proxy", "err", err)
		a.proxy.Block(err)
		return
	}
	if !ok {
		a.proxy.Set(netproxy.Config{})
		return
	}
	cfg, err := a.decodeProxy(raw)
	if err != nil {
		slog.Error("load proxy", "err", err)
		a.proxy.Block(err)
		return
	}
	a.proxy.Set(cfg)
	slog.Info("proxy", "type", cfg.Type, "addr", cfg.Addr())
}

func (a *App) decodeProxy(raw []byte) (netproxy.Config, error) {
	var rec proxyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return netproxy.Config{}, err
	}
	cfg := netproxy.Config{Type: rec.Type, Host: rec.Host, Port: rec.Port, Username: rec.Username}
	if len(rec.Password) > 0 {
		pw, err := a.box.Open(rec.Password)
		if err != nil {
			return netproxy.Config{}, fmt.Errorf("open proxy password: %w", err)
		}
		cfg.Password = string(pw)
	}
	if err := cfg.Validate(); err != nil {
		return netproxy.Config{}, err
	}
	return cfg, nil
}

// GetProxy returns the saved proxy (Type "none" if there is none).
func (a *App) GetProxy() (ProxySettings, error) {
	if err := a.ready(); err != nil {
		return ProxySettings{}, err
	}
	raw, ok, err := a.st.GetSetting(proxySettingKey)
	if err != nil {
		return ProxySettings{}, internalErr("get proxy", err)
	}
	if !ok {
		return ProxySettings{Type: "none"}, nil
	}
	var rec proxyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		slog.Error("get proxy", "err", err)
		return ProxySettings{Type: "none", Broken: true}, nil
	}
	out := ProxySettings{Type: string(rec.Type), Host: rec.Host, Port: rec.Port,
		Username: rec.Username, HasPassword: len(rec.Password) > 0}
	if _, err := a.decodeProxy(raw); err != nil {
		out.Broken = true
	}
	return out, nil
}

// SetProxy checks the proxy and, if it works, saves it and reconnects every
// mailbox through it. Type "none" switches the proxy off.
func (a *App) SetProxy(in ProxySettings) error {
	if err := a.ready(); err != nil {
		return err
	}
	cfg, err := a.proxyFromInput(in)
	if err != nil {
		return err
	}
	var raw []byte
	if cfg.Enabled() {
		ctx, cancel := context.WithTimeout(a.baseCtx(), proxyTestTimeout)
		defer cancel()
		if err := a.testProxy(ctx, cfg); err != nil {
			slog.Info("proxy check failed", "type", cfg.Type, "addr", cfg.Addr(), "err", err)
			return errors.New(proxyErrText(err))
		}
		rec := proxyRecord{Type: cfg.Type, Host: cfg.Host, Port: cfg.Port, Username: cfg.Username}
		if cfg.Password != "" {
			if rec.Password, err = a.box.Seal([]byte(cfg.Password)); err != nil {
				return internalErr("seal proxy password", err)
			}
		}
		if raw, err = json.Marshal(rec); err != nil {
			return internalErr("encode proxy", err)
		}
	}
	if err := a.st.PutSetting(proxySettingKey, raw); err != nil {
		return internalErr("save proxy", err)
	}
	a.proxy.Set(cfg)
	a.http.CloseIdleConnections()
	slog.Info("proxy set", "type", cfg.Type, "addr", cfg.Addr())
	if a.mgr != nil {
		go a.mgr.Reconnect()
	}
	return nil
}

func (a *App) proxyFromInput(in ProxySettings) (netproxy.Config, error) {
	var cfg netproxy.Config
	switch strings.ToLower(strings.TrimSpace(in.Type)) {
	case "", "none":
		return cfg, nil
	case "http", "https":
		cfg.Type = netproxy.HTTP
	case "socks5", "socks", "socks5h":
		cfg.Type = netproxy.SOCKS5
	default:
		return cfg, errors.New(msgInternal)
	}
	cfg.Host = strings.Trim(strings.TrimSpace(in.Host), "[]")
	cfg.Port = in.Port
	cfg.Username = strings.TrimSpace(in.Username)
	cfg.Password = in.Password
	if cfg.Username != "" && cfg.Password == "" && in.HasPassword {
		cur := a.proxy.Get()
		if cur.Enabled() && cur.Username != "" {
			cfg.Password = cur.Password
		}
	}
	if cfg.Username == "" {
		cfg.Password = ""
	}
	if cfg.Host == "" || strings.ContainsAny(cfg.Host, " \t/@") {
		return cfg, errors.New(msgProxyBadHost)
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return cfg, errors.New(msgProxyBadPort)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, errors.New(msgProxyBadAuth)
	}
	return cfg, nil
}

// defaultTestProxy opens a TLS connection to proxyTestAddr through cfg.
func defaultTestProxy(ctx context.Context, cfg netproxy.Config) error {
	conn, err := cfg.DialContext(ctx, "tcp", proxyTestAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	host, _, _ := net.SplitHostPort(proxyTestAddr)
	tc := tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	return tc.HandshakeContext(ctx)
}

func proxyErrText(err error) string {
	var pe *netproxy.Error
	if errors.As(err, &pe) {
		return errtext.Describe(err, "").Full
	}
	return msgProxyNoNet
}

// fetchImage downloads one remote image for inlining (through the proxy).
func (a *App) fetchImage(ctx context.Context, u string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("image: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageSize+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxImageSize {
		return nil, "", errors.New("image too large")
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// proxyDown explains a failed server lookup: if a proxy is set and does not
// work, that is the error to show rather than "server not found".
func (a *App) proxyDown() error {
	if a.proxy.Direct() {
		return nil
	}
	cfg := a.proxy.Get()
	if !cfg.Enabled() { // blocked: settings unreadable
		return &netproxy.Error{Reason: netproxy.ReasonConfig, Err: errors.New("proxy settings unreadable")}
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), proxyTestTimeout)
	defer cancel()
	return a.testProxy(ctx, cfg)
}
