// Package netproxy opens TCP connections either directly or through an HTTP
// (CONNECT) or SOCKS5 proxy.
//
// Host names are always handed to the proxy unresolved, so a proxied
// connection makes no local DNS lookup for its target.
package netproxy

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Type string

const (
	None   Type = ""
	HTTP   Type = "http"
	SOCKS5 Type = "socks5"
)

// Config is one proxy. The zero value means "connect directly".
type Config struct {
	Type     Type
	Host     string
	Port     int
	Username string
	Password string
}

func (c Config) Enabled() bool { return c.Type != None }

// Addr is the proxy's host:port.
func (c Config) Addr() string { return net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) }

// Validate checks an enabled Config; a disabled one is always valid.
func (c Config) Validate() error {
	switch c.Type {
	case None:
		return nil
	case HTTP, SOCKS5:
	default:
		return fmt.Errorf("unknown proxy type %q", c.Type)
	}
	if c.Host == "" || strings.ContainsAny(c.Host, " \t\r\n/@") {
		return errors.New("bad proxy host")
	}
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("bad proxy port")
	}
	if c.Password != "" && c.Username == "" {
		return errors.New("proxy password without username")
	}
	if c.Type == HTTP && strings.Contains(c.Username, ":") {
		return errors.New("http proxy username must not contain ':'")
	}
	if c.Type == SOCKS5 && (len(c.Username) > 255 || len(c.Password) > 255) {
		return errors.New("socks5 username or password longer than 255 bytes")
	}
	if strings.ContainsAny(c.Username+c.Password, "\r\n") {
		return errors.New("line break in proxy credentials")
	}
	return nil
}

// Reason says what went wrong with a proxied connection.
type Reason string

const (
	ReasonConfig      Reason = "config"      // settings invalid or unreadable
	ReasonUnreachable Reason = "unreachable" // cannot connect to the proxy itself
	ReasonAuth        Reason = "auth"        // proxy rejected the credentials
	ReasonRefused     Reason = "refused"     // proxy could not reach the target
	ReasonProtocol    Reason = "protocol"    // proxy answered something unexpected
)

// Error is returned for every failure that happens because of the proxy.
type Error struct {
	Reason Reason
	Err    error
}

func (e *Error) Error() string { return "proxy " + string(e.Reason) + ": " + e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// Timeout reports whether the underlying error was a timeout, so that callers
// checking net.Error still see it.
func (e *Error) Timeout() bool {
	var ne net.Error
	return errors.As(e.Err, &ne) && ne.Timeout()
}

// DialContext connects to addr ("host:port") through c, or directly when c is
// disabled. Only "tcp" networks are supported through a proxy.
func (c Config) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if !c.Enabled() {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
	if err := c.Validate(); err != nil {
		return nil, &Error{ReasonConfig, err}
	}
	switch network {
	case "tcp", "tcp4", "tcp6":
	default:
		return nil, &Error{ReasonConfig, fmt.Errorf("network %q cannot go through a proxy", network)}
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("netproxy: bad port in %q", addr)
	}

	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", c.Addr())
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Error{ReasonUnreachable, err}
	}
	// The handshake honours ctx: its deadline via SetDeadline, cancellation
	// by closing the socket.
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	var out net.Conn
	if c.Type == HTTP {
		out, err = c.connectHTTP(conn, host, port)
	} else {
		out, err = c.connectSOCKS5(conn, host, port)
	}
	if !stop() {
		conn.Close()
		return nil, ctx.Err()
	}
	if err != nil {
		conn.Close()
		var pe *Error
		if errors.As(err, &pe) {
			return nil, err
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return nil, &Error{ReasonUnreachable, err}
		}
		return nil, &Error{ReasonProtocol, err}
	}
	_ = conn.SetDeadline(time.Time{})
	return out, nil
}

func (c Config) connectHTTP(conn net.Conn, host string, port int) (net.Conn, error) {
	target := net.JoinHostPort(host, strconv.Itoa(port))
	var b strings.Builder
	b.WriteString("CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\n")
	if c.Username != "" {
		cred := base64.StdEncoding.EncodeToString([]byte(c.Username + ":" + c.Password))
		b.WriteString("Proxy-Authorization: Basic " + cred + "\r\n")
	}
	b.WriteString("\r\n")
	if _, err := io.WriteString(conn, b.String()); err != nil {
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		return nil, err
	}
	resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusProxyAuthRequired:
		return nil, &Error{ReasonAuth, errors.New(resp.Status)}
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, &Error{ReasonRefused, errors.New(resp.Status)}
	}
	// The target may have spoken already (an IMAP greeting): keep those bytes.
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

var socksReplies = map[byte]string{
	1: "general failure",
	2: "connection not allowed by ruleset",
	3: "network unreachable",
	4: "host unreachable",
	5: "connection refused",
	6: "TTL expired",
	7: "command not supported",
	8: "address type not supported",
}

func (c Config) connectSOCKS5(conn net.Conn, host string, port int) (net.Conn, error) {
	methods := []byte{0x00}
	if c.Username != "" {
		methods = []byte{0x02}
	}
	if _, err := conn.Write(append([]byte{5, byte(len(methods))}, methods...)); err != nil {
		return nil, err
	}
	var rep [2]byte
	if _, err := io.ReadFull(conn, rep[:]); err != nil {
		return nil, err
	}
	if rep[0] != 5 {
		return nil, fmt.Errorf("not a SOCKS5 proxy (version %d)", rep[0])
	}
	switch rep[1] {
	case 0x00:
	case 0x02:
		if c.Username == "" {
			return nil, &Error{ReasonAuth, errors.New("socks5 proxy requires a username and password")}
		}
		msg := []byte{1, byte(len(c.Username))}
		msg = append(msg, c.Username...)
		msg = append(msg, byte(len(c.Password)))
		msg = append(msg, c.Password...)
		if _, err := conn.Write(msg); err != nil {
			return nil, err
		}
		if _, err := io.ReadFull(conn, rep[:]); err != nil {
			return nil, err
		}
		if rep[1] != 0 {
			return nil, &Error{ReasonAuth, errors.New("socks5 username/password rejected")}
		}
	default:
		if c.Username == "" {
			return nil, &Error{ReasonAuth, errors.New("socks5 proxy requires a username and password")}
		}
		return nil, &Error{ReasonAuth, errors.New("socks5 proxy accepts no offered auth method")}
	}

	req := []byte{5, 1, 0}
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append(append(req, 1), ip4...)
		} else {
			req = append(append(req, 4), ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return nil, &Error{ReasonConfig, errors.New("host name too long")}
		}
		req = append(append(req, 3, byte(len(host))), host...)
	}
	req = append(req, byte(port>>8), byte(port))
	if _, err := conn.Write(req); err != nil {
		return nil, err
	}
	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return nil, err
	}
	if hdr[0] != 5 {
		return nil, fmt.Errorf("bad SOCKS5 reply version %d", hdr[0])
	}
	if hdr[1] != 0 {
		msg, ok := socksReplies[hdr[1]]
		if !ok {
			msg = fmt.Sprintf("reply code %d", hdr[1])
		}
		return nil, &Error{ReasonRefused, errors.New("socks5: " + msg)}
	}
	var skip int
	switch hdr[3] {
	case 1:
		skip = 4
	case 4:
		skip = 16
	case 3:
		var n [1]byte
		if _, err := io.ReadFull(conn, n[:]); err != nil {
			return nil, err
		}
		skip = int(n[0])
	default:
		return nil, fmt.Errorf("bad SOCKS5 address type %d", hdr[3])
	}
	if _, err := io.CopyN(io.Discard, conn, int64(skip+2)); err != nil {
		return nil, err
	}
	return conn, nil
}

// Switch holds the proxy every connection of the app goes through. It can be
// changed at run time; connections already open keep their route.
//
// A Switch can also be blocked: then every dial fails. That is used when a
// proxy is configured but its settings cannot be read, so that the app never
// falls back to direct connections.
type Switch struct {
	mu      sync.RWMutex
	cfg     Config
	blocked error
}

func (s *Switch) Set(c Config) {
	s.mu.Lock()
	s.cfg, s.blocked = c, nil
	s.mu.Unlock()
}

// Block makes every dial fail with err (wrapped as a ReasonConfig *Error).
func (s *Switch) Block(err error) {
	s.mu.Lock()
	s.cfg, s.blocked = Config{}, err
	s.mu.Unlock()
}

func (s *Switch) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// Direct reports whether connections currently go out without a proxy.
func (s *Switch) Direct() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.blocked == nil && !s.cfg.Enabled()
}

func (s *Switch) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	s.mu.RLock()
	cfg, blocked := s.cfg, s.blocked
	s.mu.RUnlock()
	if blocked != nil {
		return nil, &Error{ReasonConfig, blocked}
	}
	return cfg.DialContext(ctx, network, addr)
}
