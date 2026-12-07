package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/id070/haikuclient/internal/netproxy"
)

// httpProxy is a minimal forward proxy: CONNECT tunnels and absolute-URI GETs.
// It records what it was asked for.
type httpProxy struct {
	Host string
	Port int

	mu  sync.Mutex
	log []string
}

func (p *httpProxy) asked() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.log, "\n")
}

func newHTTPProxy(t *testing.T) *httpProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	p := &httpProxy{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go p.handle(c)
		}
	}()
	return p
}

func (p *httpProxy) handle(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	p.mu.Lock()
	p.log = append(p.log, req.Method+" "+req.RequestURI)
	p.mu.Unlock()
	if req.Method == http.MethodConnect {
		up, err := net.Dial("tcp", req.Host)
		if err != nil {
			io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
			return
		}
		defer up.Close()
		io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
		go io.Copy(up, br)
		io.Copy(c, up)
		return
	}
	req.RequestURI = ""
	resp, err := (&http.Transport{}).RoundTrip(req)
	if err != nil {
		io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
		return
	}
	defer resp.Body.Close()
	resp.Close = true
	resp.Write(c)
}

func (p *httpProxy) settings() ProxySettings {
	return ProxySettings{Type: "http", Host: p.Host, Port: p.Port}
}

// testProxyVia makes SetProxy's check open a tunnel to addr instead of the
// public test host.
func testProxyVia(addr string) func(context.Context, netproxy.Config) error {
	return func(ctx context.Context, cfg netproxy.Config) error {
		c, err := cfg.DialContext(ctx, "tcp", addr)
		if err != nil {
			return err
		}
		return c.Close()
	}
}

func TestProxySetGetAndRoute(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)
	px := newHTTPProxy(t)
	env.app.testProxy = testProxyVia(ts.Addr)

	got, err := env.app.GetProxy()
	if err != nil || got.Type != "none" {
		t.Fatalf("GetProxy before = %+v, %v", got, err)
	}

	in := px.settings()
	in.Username, in.Password = "user", "s3cret"
	if err := env.app.SetProxy(in); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(env.mgr.calls(), "reconnect") {
		// Reconnect runs in a goroutine; give it a moment.
		waitFor(t, func() bool { return strings.Contains(env.mgr.calls(), "reconnect") })
	}
	got, err = env.app.GetProxy()
	if err != nil || got.Type != "http" || got.Host != px.Host || got.Port != px.Port ||
		got.Username != "user" || got.Password != "" || !got.HasPassword || got.Broken {
		t.Fatalf("GetProxy = %+v, %v", got, err)
	}
	raw, _, _ := env.st.GetSetting(proxySettingKey)
	if strings.Contains(string(raw), "s3cret") {
		t.Error("proxy password stored in clear")
	}

	// Mailbox checks now go through the proxy.
	row, err := env.app.CheckOne(testUser, testPass, nil)
	if err != nil || row.Status != "ok" {
		t.Fatalf("CheckOne = %+v, %v", row, err)
	}
	if !strings.Contains(px.asked(), "CONNECT "+ts.Addr) {
		t.Errorf("proxy log:\n%s", px.asked())
	}

	// Saving again with an empty password keeps the stored one.
	in.Password = ""
	in.HasPassword = true
	if err := env.app.SetProxy(in); err != nil {
		t.Fatal(err)
	}
	if env.app.proxy.Get().Password != "s3cret" {
		t.Error("saved password not kept")
	}

	// A fresh app loads the saved proxy.
	b := newApp(env.st, env.box, env.det, env.mgr)
	b.loadProxy()
	if c := b.proxy.Get(); c.Type != netproxy.HTTP || c.Password != "s3cret" {
		t.Errorf("loaded proxy = %+v", c)
	}

	// Switching off.
	if err := env.app.SetProxy(ProxySettings{Type: "none"}); err != nil {
		t.Fatal(err)
	}
	if !env.app.proxy.Direct() {
		t.Error("proxy still on")
	}
	if _, ok, _ := env.st.GetSetting(proxySettingKey); ok {
		t.Error("proxy setting not deleted")
	}
}

func TestSetProxyRejectsBroken(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)
	env.app.testProxy = testProxyVia(ts.Addr)

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	err := env.app.SetProxy(ProxySettings{Type: "socks5", Host: "127.0.0.1", Port: port})
	if err == nil || err.Error() != "Прокси недоступен" {
		t.Fatalf("dead proxy: %v", err)
	}
	if _, ok, _ := env.st.GetSetting(proxySettingKey); ok {
		t.Error("a failing proxy was saved")
	}
	for _, in := range []ProxySettings{
		{Type: "http", Host: "", Port: 1},
		{Type: "http", Host: "h", Port: 0},
		{Type: "http", Host: "h", Port: 1, Username: "a:b"},
	} {
		if err := env.app.SetProxy(in); err == nil {
			t.Errorf("%+v accepted", in)
		}
	}
}

// A saved proxy that cannot be read must not make the app go direct.
func TestUnreadableProxyBlocks(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)
	env.app.testProxy = func(context.Context, netproxy.Config) error { return errors.New("unused") }
	if err := env.st.PutSetting(proxySettingKey, []byte(`{"Type":"socks5","Host":"h","Port":1,"Username":"u","Password":"AAAA"}`)); err != nil {
		t.Fatal(err)
	}
	env.app.box = failingBox{env.box}
	env.app.loadProxy()
	if env.app.proxy.Direct() {
		t.Fatal("unreadable proxy left the app direct")
	}
	got, err := env.app.GetProxy()
	if err != nil || !got.Broken {
		t.Errorf("GetProxy = %+v, %v", got, err)
	}
	row, err := env.app.CheckOne(testUser, testPass, nil)
	if err != nil || row.Status != "error" || !strings.Contains(row.Message, "прокси") {
		t.Errorf("CheckOne = %+v, %v", row, err)
	}
}

type failingBox struct {
	inner interface{ Seal([]byte) ([]byte, error) }
}

func (b failingBox) Seal(p []byte) ([]byte, error) { return b.inner.Seal(p) }
func (failingBox) Open([]byte) ([]byte, error)     { return nil, errors.New("cannot decrypt") }

func TestRemoteImagesGoThroughProxy(t *testing.T) {
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/gif")
		w.Write([]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"))
	}))
	defer img.Close()

	ts := newTestServer(t)
	ts.appendMsg(t, "INBOX", "From: Sender <sender@example.org>\r\nTo: "+testUser+
		"\r\nSubject: Bild\r\nDate: Tue, 01 Dec 2026 10:30:00 +0100\r\nMessage-ID: <bild@x>\r\n"+
		"Content-Type: text/html; charset=utf-8\r\n\r\n<p>Hi</p><img src=\""+img.URL+"/p.gif\">\r\n")
	env := newEnv(t, ts)
	id := env.addAccount(t)
	msgID := env.sync(t, id)

	px := newHTTPProxy(t)
	env.app.testProxy = testProxyVia(ts.Addr)
	if err := env.app.SetProxy(px.settings()); err != nil {
		t.Fatal(err)
	}
	v, err := env.app.ShowImages(msgID, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(v.Doc, `src="data:image/gif;base64,`) || strings.Contains(v.Doc, img.URL) {
		t.Errorf("image not inlined:\n%s", v.Doc)
	}
	if strings.Contains(v.Doc, "https: http:") {
		t.Error("CSP still allows remote images")
	}
	if !v.ImagesShown {
		t.Error("ImagesShown = false")
	}
	if !strings.Contains(px.asked(), "GET "+img.URL+"/p.gif") {
		t.Errorf("image not fetched through the proxy; proxy log:\n%s", px.asked())
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
