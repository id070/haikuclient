package netproxy

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// greeter accepts connections, writes "HELLO\r\n" at once and echoes lines.
func greeter(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				io.WriteString(c, "HELLO\r\n")
				io.Copy(c, c)
			}()
		}
	}()
	return ln.Addr().String()
}

// fakeProxy records the targets it was asked for and resolves "target.test"
// to realTarget, proving the name reached the proxy unresolved.
type fakeProxy struct {
	user, pass string
	realTarget string
	deny       bool

	mu      sync.Mutex
	targets []string
}

func (p *fakeProxy) record(t string) {
	p.mu.Lock()
	p.targets = append(p.targets, t)
	p.mu.Unlock()
}

func (p *fakeProxy) resolve(target string) string {
	host, port, _ := net.SplitHostPort(target)
	if host == "target.test" {
		_, rp, _ := net.SplitHostPort(p.realTarget)
		if port == rp {
			return p.realTarget
		}
	}
	return target
}

func serve(t *testing.T, handle func(net.Conn)) Config {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handle(c)
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	n, _ := strconv.Atoi(port)
	return Config{Host: host, Port: n}
}

func pipe(a, b net.Conn) {
	go func() { io.Copy(a, b); a.Close() }()
	io.Copy(b, a)
	b.Close()
}

func (p *fakeProxy) httpHandler(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil || req.Method != http.MethodConnect {
		io.WriteString(c, "HTTP/1.1 400 Bad Request\r\n\r\n")
		return
	}
	p.record(req.Host)
	if p.user != "" {
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte(p.user+":"+p.pass))
		if req.Header.Get("Proxy-Authorization") != want {
			io.WriteString(c, "HTTP/1.1 407 Proxy Authentication Required\r\n\r\n")
			return
		}
	}
	if p.deny {
		io.WriteString(c, "HTTP/1.1 403 Forbidden\r\n\r\n")
		return
	}
	up, err := net.Dial("tcp", p.resolve(req.Host))
	if err != nil {
		io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
		return
	}
	io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
	pipe(c, up)
}

func (p *fakeProxy) socksHandler(c net.Conn) {
	defer c.Close()
	var h [2]byte
	if _, err := io.ReadFull(c, h[:]); err != nil || h[0] != 5 {
		return
	}
	methods := make([]byte, h[1])
	io.ReadFull(c, methods)
	want := byte(0)
	if p.user != "" {
		want = 2
	}
	if !strings.ContainsRune(string(methods), rune(want)) {
		c.Write([]byte{5, 0xff})
		return
	}
	c.Write([]byte{5, want})
	if want == 2 {
		var v [2]byte
		io.ReadFull(c, v[:])
		u := make([]byte, v[1])
		io.ReadFull(c, u)
		var pl [1]byte
		io.ReadFull(c, pl[:])
		pw := make([]byte, pl[0])
		io.ReadFull(c, pw)
		if string(u) != p.user || string(pw) != p.pass {
			c.Write([]byte{1, 1})
			return
		}
		c.Write([]byte{1, 0})
	}
	var r [4]byte
	io.ReadFull(c, r[:])
	var host string
	switch r[3] {
	case 1:
		b := make([]byte, 4)
		io.ReadFull(c, b)
		host = net.IP(b).String()
	case 3:
		var n [1]byte
		io.ReadFull(c, n[:])
		b := make([]byte, n[0])
		io.ReadFull(c, b)
		host = string(b)
	}
	var pb [2]byte
	io.ReadFull(c, pb[:])
	target := net.JoinHostPort(host, strconv.Itoa(int(pb[0])<<8|int(pb[1])))
	p.record(target)
	if p.deny {
		c.Write([]byte{5, 2, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	up, err := net.Dial("tcp", p.resolve(target))
	if err != nil {
		c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	// Reply with a domain-typed bound address to exercise that branch.
	c.Write([]byte{5, 0, 0, 3, 3, 'a', 'b', 'c', 0, 1})
	pipe(c, up)
}

func targetAddr(real string) string {
	_, port, _ := net.SplitHostPort(real)
	return net.JoinHostPort("target.test", port)
}

func expectGreeting(t *testing.T, c net.Conn) {
	t.Helper()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n')
	if err != nil || line != "HELLO\r\n" {
		t.Fatalf("greeting = %q, %v", line, err)
	}
	io.WriteString(c, "ping\n")
	line, err = br.ReadString('\n')
	if err != nil || line != "ping\n" {
		t.Fatalf("echo = %q, %v", line, err)
	}
}

func TestProxies(t *testing.T) {
	for _, typ := range []Type{HTTP, SOCKS5} {
		for _, auth := range []bool{false, true} {
			name := string(typ)
			if auth {
				name += "/auth"
			}
			t.Run(name, func(t *testing.T) {
				real := greeter(t)
				p := &fakeProxy{realTarget: real}
				if auth {
					p.user, p.pass = "u", "p:w"
				}
				h := p.httpHandler
				if typ == SOCKS5 {
					h = p.socksHandler
				}
				cfg := serve(t, h)
				cfg.Type, cfg.Username, cfg.Password = typ, p.user, p.pass
				c, err := cfg.DialContext(context.Background(), "tcp", targetAddr(real))
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				expectGreeting(t, c)
				p.mu.Lock()
				defer p.mu.Unlock()
				if len(p.targets) != 1 || !strings.HasPrefix(p.targets[0], "target.test:") {
					t.Fatalf("proxy saw %v, want the unresolved name", p.targets)
				}
			})
		}
	}
}

func reason(err error) Reason {
	var pe *Error
	if errors.As(err, &pe) {
		return pe.Reason
	}
	return "none"
}

func TestErrors(t *testing.T) {
	real := greeter(t)
	for _, typ := range []Type{HTTP, SOCKS5} {
		t.Run(string(typ), func(t *testing.T) {
			p := &fakeProxy{realTarget: real, user: "u", pass: "p"}
			h := p.httpHandler
			if typ == SOCKS5 {
				h = p.socksHandler
			}
			cfg := serve(t, h)
			cfg.Type = typ
			ctx := context.Background()

			_, err := cfg.DialContext(ctx, "tcp", targetAddr(real))
			if reason(err) != ReasonAuth {
				t.Errorf("no credentials: %v", err)
			}
			bad := cfg
			bad.Username, bad.Password = "u", "wrong"
			_, err = bad.DialContext(ctx, "tcp", targetAddr(real))
			if reason(err) != ReasonAuth {
				t.Errorf("wrong password: %v", err)
			}
			good := cfg
			good.Username, good.Password = "u", "p"
			_, err = good.DialContext(ctx, "tcp", "127.0.0.1:1")
			if reason(err) != ReasonRefused {
				t.Errorf("unreachable target: %v", err)
			}
			p.deny = true
			_, err = good.DialContext(ctx, "tcp", targetAddr(real))
			if reason(err) != ReasonRefused {
				t.Errorf("denied: %v", err)
			}
		})
	}

	// Nothing listens on the proxy port.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().(*net.TCPAddr)
	ln.Close()
	cfg := Config{Type: SOCKS5, Host: "127.0.0.1", Port: addr.Port}
	if _, err := cfg.DialContext(context.Background(), "tcp", real); reason(err) != ReasonUnreachable {
		t.Errorf("dead proxy: %v", err)
	}

	// A proxy that never answers is cut off by the ctx deadline.
	silent := serve(t, func(c net.Conn) { time.Sleep(5 * time.Second); c.Close() })
	silent.Type = HTTP
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := silent.DialContext(ctx, "tcp", real); err == nil {
		t.Error("silent proxy: no error")
	}
	if time.Since(start) > 2*time.Second {
		t.Error("silent proxy: ctx deadline ignored")
	}
}

func TestSwitch(t *testing.T) {
	real := greeter(t)
	var s Switch
	if !s.Direct() {
		t.Fatal("zero Switch is not direct")
	}
	c, err := s.DialContext(context.Background(), "tcp", real)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()

	s.Block(errors.New("unreadable"))
	if s.Direct() {
		t.Error("blocked Switch reports direct")
	}
	if _, err := s.DialContext(context.Background(), "tcp", real); reason(err) != ReasonConfig {
		t.Errorf("blocked: %v", err)
	}

	p := &fakeProxy{realTarget: real}
	cfg := serve(t, p.socksHandler)
	cfg.Type = SOCKS5
	s.Set(cfg)
	c, err = s.DialContext(context.Background(), "tcp", targetAddr(real))
	if err != nil {
		t.Fatal(err)
	}
	expectGreeting(t, c)
	c.Close()
}

func TestValidate(t *testing.T) {
	ok := []Config{
		{},
		{Type: HTTP, Host: "proxy.example", Port: 3128},
		{Type: SOCKS5, Host: "10.0.0.1", Port: 1080, Username: "a", Password: "b"},
		{Type: SOCKS5, Host: "::1", Port: 1080, Username: "a:b"},
	}
	for _, c := range ok {
		if err := c.Validate(); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
	bad := []Config{
		{Type: "socks4", Host: "h", Port: 1},
		{Type: HTTP, Port: 1},
		{Type: HTTP, Host: "http://h", Port: 1},
		{Type: HTTP, Host: "h", Port: 0},
		{Type: HTTP, Host: "h", Port: 70000},
		{Type: HTTP, Host: "h", Port: 1, Password: "x"},
		{Type: HTTP, Host: "h", Port: 1, Username: "a:b"},
		{Type: SOCKS5, Host: "h", Port: 1, Username: strings.Repeat("x", 256)},
	}
	for _, c := range bad {
		if err := c.Validate(); err == nil {
			t.Errorf("%+v: no error", c)
		}
	}
}
