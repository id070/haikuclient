package imapclient

// In-process IMAP test server built on imapserver + imapmemserver.
//
// Copy-friendly for other packages (e.g. internal/sync):
//
//	ts := newTestServer(t)                  // implicit TLS, user testUser/testPass, INBOX exists
//	cfg := ts.config()                      // imapclient.Config ready for Dial (InsecureSkipVerify)
//	ts.appendMsg(t, "INBOX", raw, imap.FlagSeen)
//	ts.createMailbox(t, "Spam")
//	ts.addJunk("Werbung")                   // LIST reports "Werbung" with \Junk
//
// Everything is torn down through t.Cleanup.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"math/big"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/id070/haikuclient/internal/autoconfig"
)

const (
	testUser = "user@example.org"
	testPass = "secret"
)

// serverMode selects how the test server listens.
type serverMode int

const (
	modeTLS      serverMode = iota // implicit TLS
	modeStartTLS                   // plain listener offering STARTTLS
	modePlain                      // plain listener, no TLS at all
)

type testServer struct {
	Addr string
	Host string
	Port int
	User *imapmemserver.User
	mode serverMode

	mu   sync.Mutex
	junk []string // extra LIST entries carrying \Junk
}

func newTestServer(t *testing.T) *testServer { return newTestServerMode(t, modeTLS) }

func newTestServerMode(t *testing.T, mode serverMode) *testServer {
	t.Helper()
	user := imapmemserver.NewUser(testUser, testPass)
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	ts := &testServer{User: user, mode: mode}

	tlsCfg := &tls.Config{Certificates: []tls.Certificate{selfSignedCert(t)}}
	opts := &imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return &testSession{ts: ts}, nil, nil
		},
		Caps: imap.CapSet{
			imap.CapIMAP4rev1:    {},
			imap.CapSpecialUse:   {},
			imap.CapListExtended: {},
		},
		Logger: log.New(io.Discard, "", 0),
	}
	var ln net.Listener
	var err error
	switch mode {
	case modeTLS:
		ln, err = tls.Listen("tcp", "127.0.0.1:0", tlsCfg)
	case modeStartTLS:
		opts.TLSConfig = tlsCfg
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	case modePlain:
		opts.InsecureAuth = true
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	srv := imapserver.New(opts)
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	ts.Addr = ln.Addr().String()
	host, port, _ := net.SplitHostPort(ts.Addr)
	ts.Host = host
	ts.Port, _ = strconv.Atoi(port)
	return ts
}

// config returns a Dial config for testUser/testPass. The TLS config skips
// verification of the self-signed certificate (tests only).
func (ts *testServer) config() Config {
	sec := autoconfig.SecurityTLS
	if ts.mode != modeTLS {
		sec = autoconfig.SecurityStartTLS
	}
	return Config{
		Server: autoconfig.Server{
			Host: ts.Host, Port: ts.Port, Security: sec, Username: testUser,
		},
		Password:  testPass,
		Timeout:   3 * time.Second,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
}

// appendMsg stores raw in mailbox directly on the server and returns its UID.
// Unsolicited EXISTS is delivered to clients that have the mailbox selected.
func (ts *testServer) appendMsg(t *testing.T, mailbox, raw string, flags ...imap.Flag) uint32 {
	t.Helper()
	data, err := ts.User.Append(mailbox, bytes.NewReader([]byte(raw)), &imap.AppendOptions{Flags: flags})
	if err != nil {
		t.Fatal(err)
	}
	return uint32(data.UID)
}

func (ts *testServer) createMailbox(t *testing.T, name string) {
	t.Helper()
	if err := ts.User.Create(name, nil); err != nil {
		t.Fatal(err)
	}
}

// addJunk makes LIST report an (unselectable in the mem store) mailbox name
// with the \Junk special-use attribute.
func (ts *testServer) addJunk(name string) {
	ts.mu.Lock()
	ts.junk = append(ts.junk, name)
	ts.mu.Unlock()
}

// testSession wraps the mem session to override LOGIN and add \Junk entries.
type testSession struct {
	*imapmemserver.UserSession
	ts *testServer
}

func (s *testSession) Login(username, password string) error {
	if err := s.ts.User.Login(username, password); err != nil {
		return err
	}
	s.UserSession = imapmemserver.NewUserSession(s.ts.User)
	return nil
}

func (s *testSession) List(w *imapserver.ListWriter, ref string, patterns []string, options *imap.ListOptions) error {
	if err := s.UserSession.List(w, ref, patterns, options); err != nil {
		return err
	}
	s.ts.mu.Lock()
	junk := append([]string(nil), s.ts.junk...)
	s.ts.mu.Unlock()
	for _, name := range junk {
		if err := w.WriteList(&imap.ListData{
			Mailbox: name, Delim: '/', Attrs: []imap.MailboxAttr{imap.MailboxAttrJunk},
		}); err != nil {
			return err
		}
	}
	return nil
}

func selfSignedCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
