package imapclient

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/id070/haikuclient/internal/autoconfig"
	"github.com/id070/haikuclient/internal/netproxy"
)

func dial(t *testing.T, ts *testServer) *Conn {
	t.Helper()
	c, err := Dial(context.Background(), ts.config())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func wantKind(t *testing.T, err error, kind Kind) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want *Error", err, err)
	}
	if e.Kind != kind {
		t.Fatalf("kind = %q, want %q (err: %v)", e.Kind, kind, err)
	}
	if e.IMAPKind() != string(kind) {
		t.Fatalf("IMAPKind = %q", e.IMAPKind())
	}
}

func msg(subject, from string) string {
	return "From: " + from + "\r\n" +
		"To: user@example.org\r\n" +
		"Subject: " + subject + "\r\n" +
		"Date: Sat, 05 Dec 2026 10:00:00 +0100\r\n" +
		"Message-Id: <" + strconv.FormatInt(time.Now().UnixNano(), 10) + "@b.de>\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"Hallo\r\n"
}

func TestDialOK(t *testing.T) {
	ts := newTestServer(t)
	c := dial(t, ts)
	if !c.SupportsIdle() {
		t.Error("SupportsIdle = false, want true")
	}
	if err := c.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestDialStartTLS(t *testing.T) {
	ts := newTestServerMode(t, modeStartTLS)
	c := dial(t, ts)
	if _, err := c.Select(context.Background(), "INBOX"); err != nil {
		t.Fatal(err)
	}
}

func TestDialBadPassword(t *testing.T) {
	ts := newTestServer(t)
	cfg := ts.config()
	cfg.Password = "wrong"
	c, err := Dial(context.Background(), cfg)
	if c != nil {
		t.Fatal("conn != nil on error")
	}
	wantKind(t, err, KindAuth)
}

func TestDialRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	ln.Close()
	cfg := Config{Server: autoconfig.Server{
		Host: "127.0.0.1", Port: addr.Port, Security: autoconfig.SecurityTLS, Username: "u",
	}, Password: "p", Timeout: time.Second}
	_, err = Dial(context.Background(), cfg)
	wantKind(t, err, KindNetwork)
}

func TestDialTLSMismatch(t *testing.T) {
	ts := newTestServerMode(t, modePlain)
	cfg := ts.config()
	cfg.Server.Security = autoconfig.SecurityTLS
	_, err := Dial(context.Background(), cfg)
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if e.Kind != KindTLS && e.Kind != KindNetwork {
		t.Fatalf("kind = %q, want tls or network (err: %v)", e.Kind, err)
	}
}

func TestDialStartTLSUnsupported(t *testing.T) {
	ts := newTestServerMode(t, modePlain) // no STARTTLS offered
	cfg := ts.config()
	cfg.Server.Security = autoconfig.SecurityStartTLS
	_, err := Dial(context.Background(), cfg)
	wantKind(t, err, KindTLS)
}

func TestDialRejectsPlainSecurity(t *testing.T) {
	ts := newTestServerMode(t, modePlain)
	cfg := ts.config()
	cfg.Server.Security = "plain"
	_, err := Dial(context.Background(), cfg)
	wantKind(t, err, KindProtocol)
}

func TestDialTimeout(t *testing.T) {
	// A listener that accepts but never speaks: TLS handshake stalls.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	cfg := Config{Server: autoconfig.Server{
		Host: "127.0.0.1", Port: addr.Port, Security: autoconfig.SecurityTLS, Username: "u",
	}, Password: "p", Timeout: 300 * time.Millisecond}
	start := time.Now()
	_, err = Dial(context.Background(), cfg)
	wantKind(t, err, KindTimeout)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Dial took %v", d)
	}
}

func TestFindFoldersSpecialUse(t *testing.T) {
	ctx := context.Background()

	t.Run("none", func(t *testing.T) {
		ts := newTestServer(t)
		ts.createMailbox(t, "Sent")
		f, err := dial(t, ts).FindFolders(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if f.Inbox != "INBOX" || f.Junk != "" {
			t.Fatalf("got %+v", f)
		}
	})

	t.Run("name fallback", func(t *testing.T) {
		ts := newTestServer(t)
		ts.createMailbox(t, "Archiv")
		ts.createMailbox(t, "spamverdacht")
		f, err := dial(t, ts).FindFolders(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if f.Junk != "spamverdacht" {
			t.Fatalf("Junk = %q", f.Junk)
		}
	})

	t.Run("name priority", func(t *testing.T) {
		ts := newTestServer(t)
		ts.createMailbox(t, "Junk")
		ts.createMailbox(t, "Spam")
		f, err := dial(t, ts).FindFolders(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if f.Junk != "Spam" {
			t.Fatalf("Junk = %q, want Spam (listed first in the priority)", f.Junk)
		}
	})

	t.Run("special-use attribute wins", func(t *testing.T) {
		ts := newTestServer(t)
		ts.createMailbox(t, "Spam")
		ts.addJunk("Werbung")
		f, err := dial(t, ts).FindFolders(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if f.Junk != "Werbung" {
			t.Fatalf("Junk = %q, want Werbung", f.Junk)
		}
	})
}

func TestSelectAndUIDs(t *testing.T) {
	ts := newTestServer(t)
	for i := 0; i < 3; i++ {
		ts.appendMsg(t, "INBOX", msg("m"+strconv.Itoa(i), "a@b.de"))
	}
	c := dial(t, ts)
	ctx := context.Background()
	st, err := c.Select(ctx, "INBOX")
	if err != nil {
		t.Fatal(err)
	}
	if st.Messages != 3 || st.UIDNext != 4 || st.UIDValidity == 0 {
		t.Fatalf("state = %+v", st)
	}
	uids, err := c.AllUIDs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(uids) != 3 || uids[0] != 1 || uids[2] != 3 {
		t.Fatalf("uids = %v", uids)
	}
}

func TestSelectMissing(t *testing.T) {
	ts := newTestServer(t)
	c := dial(t, ts)
	_, err := c.Select(context.Background(), "Nope")
	wantKind(t, err, KindProtocol)
}

func TestFetchHeadersDecoding(t *testing.T) {
	ts := newTestServer(t)
	// "Jürgen Müller" in UTF-8 base64.
	uid := ts.appendMsg(t, "INBOX", msg("=?ISO-8859-1?Q?Gr=FC=DFe?=", "=?utf-8?B?SsO8cmdlbiBNw7xsbGVy?= <a@b.de>"))
	c := dial(t, ts)
	ctx := context.Background()
	if _, err := c.Select(ctx, "INBOX"); err != nil {
		t.Fatal(err)
	}
	hs, err := c.FetchHeaders(ctx, []uint32{uid})
	if err != nil {
		t.Fatal(err)
	}
	if len(hs) != 1 {
		t.Fatalf("len = %d", len(hs))
	}
	h := hs[0]
	if h.UID != uid || h.Subject != "Grüße" || h.FromName != "Jürgen Müller" || h.FromAddr != "a@b.de" {
		t.Fatalf("header = %+v", h)
	}
	want := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	if !h.Date.Equal(want) {
		t.Fatalf("Date = %v, want %v", h.Date, want)
	}
	if h.Seen {
		t.Fatal("Seen = true")
	}
}

func TestWordDecoderCharsets(t *testing.T) {
	cases := map[string]string{
		"=?ISO-8859-1?Q?Gr=FC=DFe?=":       "Grüße",
		"=?windows-1252?Q?=80_f=FCr_Sie?=": "€ für Sie",
		"=?ISO-8859-15?Q?=A4?=":            "€",
		"=?utf-8?B?SsO8cmdlbiBNw7xsbGVy?=": "Jürgen Müller",
		"plain":                            "plain",
		"=?koi8-r?B?8NLJ18XU?=":            "Привет",
	}
	for in, want := range cases {
		got, err := wordDecoder.DecodeHeader(in)
		if err != nil || got != want {
			t.Errorf("DecodeHeader(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestFetchHeadersSeen(t *testing.T) {
	ts := newTestServer(t)
	u1 := ts.appendMsg(t, "INBOX", msg("read", "a@b.de"), imap.FlagSeen)
	u2 := ts.appendMsg(t, "INBOX", msg("unread", "a@b.de"))
	c := dial(t, ts)
	ctx := context.Background()
	if _, err := c.Select(ctx, "INBOX"); err != nil {
		t.Fatal(err)
	}
	hs, err := c.FetchHeaders(ctx, []uint32{u2, u1})
	if err != nil {
		t.Fatal(err)
	}
	if len(hs) != 2 {
		t.Fatalf("len = %d", len(hs))
	}
	seen := map[uint32]bool{}
	for _, h := range hs {
		seen[h.UID] = h.Seen
	}
	if !seen[u1] || seen[u2] {
		t.Fatalf("seen = %v", seen)
	}
}

func TestFetchHeadersEmpty(t *testing.T) {
	ts := newTestServer(t)
	c := dial(t, ts)
	// No mailbox selected: any round trip would fail, so nil,nil proves none happened.
	hs, err := c.FetchHeaders(context.Background(), nil)
	if hs != nil || err != nil {
		t.Fatalf("got %v, %v", hs, err)
	}
}

func TestFetchRawDoesNotSetSeen(t *testing.T) {
	ts := newTestServer(t)
	raw := msg("raw", "a@b.de")
	uid := ts.appendMsg(t, "INBOX", raw)
	c := dial(t, ts)
	ctx := context.Background()
	if _, err := c.Select(ctx, "INBOX"); err != nil {
		t.Fatal(err)
	}
	got, err := c.FetchRaw(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, []byte(raw)) {
		t.Fatalf("raw = %q", got)
	}
	hs, err := c.FetchHeaders(ctx, []uint32{uid})
	if err != nil {
		t.Fatal(err)
	}
	if len(hs) != 1 || hs[0].Seen {
		t.Fatalf("after FetchRaw: %+v", hs)
	}
}

func TestFetchRawMissing(t *testing.T) {
	ts := newTestServer(t)
	c := dial(t, ts)
	ctx := context.Background()
	if _, err := c.Select(ctx, "INBOX"); err != nil {
		t.Fatal(err)
	}
	_, err := c.FetchRaw(ctx, 42)
	if !errors.Is(err, ErrNoMessage) {
		t.Fatalf("err = %v, want ErrNoMessage", err)
	}
}

func TestIdleWakesOnAppend(t *testing.T) {
	ts := newTestServer(t)
	c := dial(t, ts)
	ctx := context.Background()
	if _, err := c.Select(ctx, "INBOX"); err != nil {
		t.Fatal(err)
	}
	type result struct {
		changed bool
		err     error
	}
	done := make(chan result, 1)
	go func() {
		changed, err := c.Idle(ctx, 10*time.Second)
		done <- result{changed, err}
	}()
	time.Sleep(100 * time.Millisecond)
	ts.appendMsg(t, "INBOX", msg("new", "a@b.de"))
	select {
	case r := <-done:
		if r.err != nil || !r.changed {
			t.Fatalf("Idle = %v, %v", r.changed, r.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Idle did not wake within 2s")
	}
	// The connection must still be usable after DONE.
	uids, err := c.AllUIDs(ctx)
	if err != nil || len(uids) != 1 {
		t.Fatalf("AllUIDs after Idle = %v, %v", uids, err)
	}
}

func TestIdleTimeout(t *testing.T) {
	ts := newTestServer(t)
	c := dial(t, ts)
	ctx := context.Background()
	if _, err := c.Select(ctx, "INBOX"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	changed, err := c.Idle(ctx, 200*time.Millisecond)
	if err != nil || changed {
		t.Fatalf("Idle = %v, %v", changed, err)
	}
	if d := time.Since(start); d < 150*time.Millisecond || d > 2*time.Second {
		t.Fatalf("Idle took %v", d)
	}
	if _, err := c.AllUIDs(ctx); err != nil {
		t.Fatalf("AllUIDs after Idle: %v", err)
	}
}

func TestIdleContextCancel(t *testing.T) {
	ts := newTestServer(t)
	c := dial(t, ts)
	if _, err := c.Select(context.Background(), "INBOX"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	changed, err := c.Idle(ctx, 10*time.Second)
	if changed || !errors.Is(err, context.Canceled) {
		t.Fatalf("Idle = %v, %v", changed, err)
	}
	if _, err := c.AllUIDs(context.Background()); err != nil {
		t.Fatalf("AllUIDs after cancelled Idle: %v", err)
	}
}

// A ctx that ends while IDLE is still being started (before the server's
// continuation) must not break the connection either.
func TestIdleContextCancelDuringStart(t *testing.T) {
	ts := newTestServer(t)
	c := dial(t, ts)
	if _, err := c.Select(context.Background(), "INBOX"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		go cancel()
		if _, err := c.Idle(ctx, 10*time.Second); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("round %d: Idle = %v", i, err)
		}
		if _, err := c.AllUIDs(context.Background()); err != nil {
			t.Fatalf("round %d: AllUIDs after cancelled Idle: %v", i, err)
		}
	}
}

func TestCommandContextCancelled(t *testing.T) {
	ts := newTestServer(t)
	c := dial(t, ts)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.Select(ctx, "INBOX")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestHeadersFromFiltersUnrequested(t *testing.T) {
	env := &imap.Envelope{Subject: "s"}
	msgs := []*imapclient.FetchMessageBuffer{
		{SeqNum: 3, UID: 7, Envelope: env},
		{SeqNum: 1, UID: 2, Flags: []imap.Flag{imap.FlagSeen}}, // unsolicited flag update
		{SeqNum: 2, UID: 5, Envelope: env},
		{SeqNum: 4, Flags: []imap.Flag{imap.FlagSeen}},         // no UID at all
		{SeqNum: 3, UID: 7, Flags: []imap.Flag{imap.FlagSeen}}, // duplicate, flags only
	}
	hs := headersFrom(msgs, []uint32{5, 7})
	if len(hs) != 2 || hs[0].UID != 5 || hs[1].UID != 7 || hs[0].Subject != "s" {
		t.Fatalf("headers = %+v", hs)
	}
}

// TestDialThroughProxy runs a STARTTLS login through an HTTP CONNECT proxy:
// the server greets right after the tunnel opens, so the greeting can arrive
// in the same read as the proxy's 200 response.
func TestDialThroughProxy(t *testing.T) {
	ts := newTestServerMode(t, modeStartTLS)
	cfg := ts.config()
	target := net.JoinHostPort(cfg.Server.Host, strconv.Itoa(cfg.Server.Port))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var asked string
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 4096)
		n, _ := c.Read(buf)
		asked = string(buf[:n])
		up, err := net.Dial("tcp", target)
		if err != nil {
			return
		}
		defer up.Close()
		// Wait for the greeting, then send it together with the 200.
		g := make([]byte, 4096)
		gn, _ := up.Read(g)
		c.Write(append([]byte("HTTP/1.1 200 OK\r\n\r\n"), g[:gn]...))
		go io.Copy(up, c)
		io.Copy(c, up)
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	px := netproxy.Config{Type: netproxy.HTTP, Host: "127.0.0.1", Port: port}
	cfg.Dial = px.DialContext
	c, err := Dial(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()
	if _, err := c.Select(context.Background(), "INBOX"); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix([]byte(asked), []byte("CONNECT "+target+" ")) {
		t.Fatalf("proxy got %q", asked)
	}
}

func TestDialProxyDown(t *testing.T) {
	ts := newTestServer(t)
	cfg := ts.config()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	px := netproxy.Config{Type: netproxy.SOCKS5, Host: "127.0.0.1", Port: port}
	cfg.Dial = px.DialContext
	_, err := Dial(context.Background(), cfg)
	wantKind(t, err, KindNetwork)
	var pe *netproxy.Error
	if !errors.As(err, &pe) || pe.Reason != netproxy.ReasonUnreachable {
		t.Fatalf("err = %v, want proxy unreachable", err)
	}
}
