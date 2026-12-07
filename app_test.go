package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/id070/haikuclient/internal/autoconfig"
	"github.com/id070/haikuclient/internal/imapclient"
	"github.com/id070/haikuclient/internal/secret"
	"github.com/id070/haikuclient/internal/store"
	mailsync "github.com/id070/haikuclient/internal/sync"
)

func TestInitials(t *testing.T) {
	for in, want := range map[string]string{
		"anna.becker@web.de": "AB",
		"m.wolf@gmx.de":      "MW",
		"kontakt@posteo.de":  "KO",
		"j_s-x@a.de":         "JS",
		"x@a.de":             "X",
		"ölaf+news@a.de":     "ÖN",
	} {
		if got := Initials(in); got != want {
			t.Errorf("Initials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestColorHex(t *testing.T) {
	for i, want := range map[int]string{0: "#7FA2FF", 7: "#F2A07B", 9: "#F0B357", -1: "#F2A07B"} {
		if got := ColorHex(i); got != want {
			t.Errorf("ColorHex(%d) = %q, want %q", i, got, want)
		}
	}
}

func TestOpenURLRejects(t *testing.T) {
	for _, u := range []string{"javascript:alert(1)", "file:///C:/x", "JavaScript:x", "", "http:///nohost", "data:text/html,x", "ms-settings:"} {
		if allowedURL(u) {
			t.Errorf("allowedURL(%q) = true, want false", u)
		}
	}
	for _, u := range []string{"https://example.org/a?b=c", "http://x.de", "mailto:a@b.de", "HTTPS://x.de"} {
		if !allowedURL(u) {
			t.Errorf("allowedURL(%q) = false, want true", u)
		}
	}
	a := newApp(nil, nil, nil, nil)
	if err := a.OpenURL("javascript:alert(1)"); err == nil {
		t.Error("OpenURL(javascript:) = nil, want error")
	}
}

func TestCheckAndAddFlow(t *testing.T) {
	ts := newTestServer(t)
	ts.appendMsg(t, "INBOX", rawMsg("Hallo"))
	ts.appendMsg(t, "INBOX", rawMsg("Zweite"))
	env := newEnv(t, ts)

	rows, err := env.app.CheckBatch(testUser + ":" + testPass + "\nbad")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	ok, bad := rows[0], rows[1]
	if ok.Status != "ok" || ok.Line != 1 || ok.Email != testUser || ok.Count != 2 || ok.Token == "" ||
		ok.Message != "Подключён · 2 писем" || ok.Server != ts.Addr {
		t.Errorf("ok row = %+v", ok)
	}
	if bad.Status != "error" || bad.Line != 2 || bad.Message != "Не похоже на адрес:пароль" || bad.Token != "" {
		t.Errorf("bad row = %+v", bad)
	}
	// batch:row events: checking + final for line 1, final for line 2.
	evs := env.events("batch:row")
	if len(evs) != 3 {
		t.Errorf("batch:row events = %d, want 3", len(evs))
	}

	n, err := env.app.AddChecked([]string{ok.Token, "unknown", ok.Token})
	if err != nil || n != 1 {
		t.Fatalf("AddChecked = %d, %v; want 1", n, err)
	}
	accts, err := env.app.ListAccounts()
	if err != nil || len(accts) != 1 {
		t.Fatalf("ListAccounts = %+v, %v", accts, err)
	}
	a := accts[0]
	if a.Email != testUser || a.Initials != "U" || a.Color != "#7FA2FF" || a.Paused {
		t.Errorf("account = %+v", a)
	}
	if got := env.mgr.calls(); got != "add:"+strconv.FormatInt(a.ID, 10) {
		t.Errorf("manager calls = %q", got)
	}
	if len(env.events("accounts:changed")) != 1 {
		t.Errorf("accounts:changed not emitted once")
	}
	full, err := env.st.GetAccount(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(full.PasswordSealed, []byte("no-such")) || full.Server.Host != ts.Host || full.Server.Port != ts.Port {
		t.Errorf("stored account = %+v", full)
	}
	if pw, err := env.box.Open(full.PasswordSealed); err != nil || string(pw) != testPass {
		t.Errorf("sealed password does not open to the checked one: %q %v", pw, err)
	}

	// Re-checking an existing address is a duplicate.
	rows, _ = env.app.CheckBatch(testUser + ":" + testPass)
	if rows[0].Status != "error" || rows[0].Message != "Уже добавлен" {
		t.Errorf("dup row = %+v", rows[0])
	}
}

func TestCheckOneWrongPasswordAndManual(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)

	row, err := env.app.CheckOne(testUser, "wrong", nil)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != "error" || row.Token != "" || row.Message != "Неверный пароль" {
		t.Errorf("wrong password row = %+v", row)
	}

	detCalls := env.det.n
	// web.de auth failure is a warning with the IMAP hint (manual server, provider from Lookup).
	ms := &ManualServer{Host: ts.Host, Port: ts.Port, Security: "tls", Username: testUser}
	row, _ = env.app.CheckOne("someone@web.de", "wrong", ms)
	if row.Status != "warn" || !strings.Contains(row.Message, "IMAP") {
		t.Errorf("web.de row = %+v", row)
	}
	if env.det.n != detCalls {
		t.Errorf("manual check called the detector")
	}

	row, _ = env.app.CheckOne(testUser, testPass, ms)
	if row.Status != "ok" || row.Token == "" || row.Count != 0 {
		t.Errorf("manual ok row = %+v", row)
	}
	env.det.err = autoconfig.ErrOAuthOnly
	row, _ = env.app.CheckOne("x@outlook.com", "pw", nil)
	if row.Status != "error" || !strings.Contains(row.Message, "OAuth") {
		t.Errorf("oauth row = %+v", row)
	}
}

func TestTokenExpires(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)
	now := time.Now()
	env.app.now = func() time.Time { return now }
	row, _ := env.app.CheckOne(testUser, testPass, nil)
	if row.Token == "" {
		t.Fatalf("row = %+v", row)
	}
	now = now.Add(11 * time.Minute)
	n, err := env.app.AddChecked([]string{row.Token})
	if err != nil || n != 0 {
		t.Fatalf("AddChecked expired = %d, %v", n, err)
	}
}

func TestOpenMessageFetchesBodyAndMarksRead(t *testing.T) {
	ts := newTestServer(t)
	ts.appendMsg(t, "INBOX", rawMsg("Bericht"))
	env := newEnv(t, ts)
	id := env.addAccount(t)
	msgID := env.sync(t, id)

	v, err := env.app.OpenMessage(msgID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Subject != "Bericht" || v.FromAddr != "sender@example.org" || v.AccountEmail != testUser ||
		!strings.Contains(v.Doc, "Hallo Welt") || v.ImagesShown || len(v.Attachments) != 0 {
		t.Errorf("view = %+v", v)
	}
	m, _ := env.st.GetMessage(msgID)
	if !m.Read {
		t.Error("message not marked read")
	}
	if _, ok, _ := env.st.GetBody(msgID); !ok {
		t.Error("body not cached")
	}
	list, err := env.app.ListMessages(0)
	if err != nil || len(list) != 1 || !list[0].Read || list[0].Date != "2026-12-01T09:30:00Z" ||
		list[0].Color != "#7FA2FF" || list[0].Initials != "U" {
		t.Errorf("ListMessages = %+v, %v", list, err)
	}

	v, err = env.app.ShowImages(msgID, true)
	if err != nil || !v.ImagesShown {
		t.Errorf("ShowImages = %+v, %v", v, err)
	}
	if ok, _ := env.st.ImagesAllowed("sender@example.org"); !ok {
		t.Error("sender not remembered")
	}
}

func TestOpenMessageGoneOnServer(t *testing.T) {
	ts := newTestServer(t)
	ts.appendMsg(t, "INBOX", rawMsg("Weg"))
	env := newEnv(t, ts)
	id := env.addAccount(t)
	msgID := env.sync(t, id)
	// Recreate INBOX: the stored UID no longer exists (and UIDVALIDITY may differ).
	if err := ts.User.Delete("INBOX"); err != nil {
		t.Fatal(err)
	}
	if err := ts.User.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := env.app.OpenMessage(msgID); err == nil || err.Error() != "Не удалось загрузить письмо" {
		t.Errorf("err = %v", err)
	}
}

func TestUpdatePassword(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)
	id := env.addAccount(t)
	if err := env.st.SetAccountError(id, 3, "пароль", "Неверный пароль"); err != nil {
		t.Fatal(err)
	}
	accts, _ := env.app.ListAccounts()
	if !accts[0].Paused || accts[0].ErrShort != "пароль" {
		t.Errorf("account = %+v", accts[0])
	}
	row, _ := env.app.UpdatePassword(id, "wrong")
	if row.Status != "error" {
		t.Errorf("row = %+v", row)
	}
	row, err := env.app.UpdatePassword(id, testPass)
	if err != nil || row.Status != "ok" {
		t.Fatalf("row = %+v, %v", row, err)
	}
	accts, _ = env.app.ListAccounts()
	if accts[0].Paused || accts[0].ErrShort != "" {
		t.Errorf("account after update = %+v", accts[0])
	}
	if !strings.Contains(env.mgr.calls(), "retry:"+strconv.FormatInt(id, 10)) {
		t.Errorf("manager calls = %q", env.mgr.calls())
	}
}

func TestRemoveAccount(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)
	id := env.addAccount(t)
	if err := env.app.RemoveAccount(id); err != nil {
		t.Fatal(err)
	}
	if accts, _ := env.app.ListAccounts(); len(accts) != 0 {
		t.Errorf("accounts = %+v", accts)
	}
	if !strings.Contains(env.mgr.calls(), "remove:") {
		t.Errorf("manager calls = %q", env.mgr.calls())
	}
}

func TestSyncEventsEmitted(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)
	id := env.addAccount(t)
	ev := syncEvents{env.app}
	ev.MessagesAdded(id, []store.Message{{ID: 5, AccountID: id, FromName: "A", FromAddr: "a@b", Subject: "S",
		Date: time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600)), Junk: true}}, false)
	evs := env.events("messages:added")
	if len(evs) != 1 {
		t.Fatalf("messages:added events = %v", evs)
	}
	dtos := evs[0][0].([]MessageDTO)
	if len(dtos) != 1 || dtos[0].AccountEmail != testUser || dtos[0].Date != "2026-01-02T02:04:05Z" || !dtos[0].Junk {
		t.Errorf("dtos = %+v", dtos)
	}
	ev.MessagesRemoved(id)
	ev.AccountChanged(id)
	if len(env.events("messages:removed")) != 1 || len(env.events("accounts:changed")) == 0 {
		t.Error("events missing")
	}
	// Before startup, emitting is a no-op and must not panic.
	syncEvents{&App{}}.AccountChanged(1)
}

func TestRotatingLog(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	w, err := openRotating(p, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	line := []byte(strings.Repeat("a", 39) + "\n")
	for i := 0; i < 3; i++ {
		w.Write(line)
	}
	if _, err := os.Stat(p + ".1"); err != nil {
		t.Fatalf("no rotation: %v", err)
	}
	st, _ := os.Stat(p)
	if st.Size() != 40 {
		t.Errorf("current log size = %d, want 40", st.Size())
	}
}

// --- helpers ---

const (
	testUser = "u@test.local"
	testPass = "pw"
)

func rawMsg(subject string) string {
	return "From: Sender <sender@example.org>\r\nTo: " + testUser + "\r\nSubject: " + subject +
		"\r\nDate: Tue, 01 Dec 2026 10:30:00 +0100\r\nMessage-ID: <" + subject + "@x>\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n\r\nHallo Welt\r\n"
}

type fakeDetector struct {
	srv autoconfig.Server
	err error
	n   int
}

func (d *fakeDetector) Detect(ctx context.Context, email string) (autoconfig.Result, error) {
	d.n++
	if d.err != nil {
		return autoconfig.Result{}, d.err
	}
	s := d.srv
	s.Username = email
	return autoconfig.Result{Server: s, Source: "guess"}, nil
}

type fakeManager struct {
	mu  sync.Mutex
	log []string
}

func (m *fakeManager) rec(s string, id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.log = append(m.log, s+":"+strconv.FormatInt(id, 10))
}
func (m *fakeManager) Add(id int64)            { m.rec("add", id) }
func (m *fakeManager) Remove(id int64)         { m.rec("remove", id) }
func (m *fakeManager) Retry(id int64)          { m.rec("retry", id) }
func (m *fakeManager) Refresh()                { m.rec("refresh", 0) }
func (m *fakeManager) Reconnect()              { m.rec("reconnect", 0) }
func (m *fakeManager) RefreshAccount(id int64) { m.rec("refresh", id) }
func (m *fakeManager) calls() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.log, ",")
}

type env struct {
	app *App
	st  *store.Store
	box secret.Box
	det *fakeDetector
	mgr *fakeManager
	ts  *testServer

	mu  sync.Mutex
	evs map[string][][]any
}

func newEnv(t *testing.T, ts *testServer) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &env{st: st, box: secret.New(), ts: ts, mgr: &fakeManager{}, evs: map[string][][]any{},
		det: &fakeDetector{srv: autoconfig.Server{Host: ts.Host, Port: ts.Port, Security: autoconfig.SecurityTLS}}}
	e.app = newApp(st, e.box, e.det, e.mgr)
	e.app.dial = testDial
	e.app.emit = func(name string, data ...any) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.evs[name] = append(e.evs[name], data)
	}
	return e
}

func testDial(ctx context.Context, cfg imapclient.Config) (*imapclient.Conn, error) {
	cfg.TLSConfig = &tls.Config{InsecureSkipVerify: true}
	cfg.Timeout = 3 * time.Second
	return imapclient.Dial(ctx, cfg)
}

func (e *env) events(name string) [][]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.evs[name]
}

func (e *env) addAccount(t *testing.T) int64 {
	t.Helper()
	sealed, _ := e.box.Seal([]byte(testPass))
	id, err := e.st.AddAccount(store.Account{Email: testUser, PasswordSealed: sealed,
		Server: autoconfig.Server{Host: e.ts.Host, Port: e.ts.Port, Security: autoconfig.SecurityTLS, Username: testUser}})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// sync stores the INBOX headers through mailsync and returns the first message id.
func (e *env) sync(t *testing.T, accountID int64) int64 {
	t.Helper()
	ctx := context.Background()
	f, err := e.st.EnsureFolder(accountID, "inbox", "INBOX")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := e.st.GetAccount(accountID)
	c, err := testDial(ctx, imapclient.Config{Server: a.Server, Password: testPass})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	added, _, err := mailsync.SyncFolder(ctx, c, e.st, f, 200)
	if err != nil || len(added) == 0 {
		t.Fatalf("SyncFolder = %v, %v", added, err)
	}
	return added[0].ID
}

// In-process IMAP server (implicit TLS, user testUser/testPass, INBOX exists).
type testServer struct {
	Addr string
	Host string
	Port int
	User *imapmemserver.User
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	user := imapmemserver.NewUser(testUser, testPass)
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	ts := &testServer{User: user}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return &testSession{ts: ts}, nil, nil
		},
		Caps:   imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapSpecialUse: {}, imap.CapListExtended: {}},
		Logger: log.New(io.Discard, "", 0),
	})
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln := tls.NewListener(inner, &tls.Config{Certificates: []tls.Certificate{selfSignedCert(t)}})
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	ts.Addr = ln.Addr().String()
	host, port, _ := net.SplitHostPort(ts.Addr)
	ts.Host = host
	ts.Port, _ = strconv.Atoi(port)
	return ts
}

func (ts *testServer) appendMsg(t *testing.T, mailbox, raw string) uint32 {
	t.Helper()
	data, err := ts.User.Append(mailbox, bytes.NewReader([]byte(raw)), &imap.AppendOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return uint32(data.UID)
}

// testSession accepts testPass for any user name, so manual checks with
// other addresses log in too unless the password is wrong.
type testSession struct {
	*imapmemserver.UserSession
	ts *testServer
}

func (s *testSession) Login(username, password string) error {
	if password != testPass {
		return imapserver.ErrAuthFailed
	}
	s.UserSession = imapmemserver.NewUserSession(s.ts.User)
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
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestCheckBatchNeverEchoesPasswords(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)
	rows, err := env.app.CheckBatch("foo bar@web.de:Secret123\nnot-an-email;Secret123\nplain\tSecret123")
	if err != nil {
		t.Fatal(err)
	}
	all := append([]CheckRow(nil), rows...)
	for _, ev := range env.events("batch:row") {
		all = append(all, ev[0].(CheckRow))
	}
	for _, r := range all {
		if strings.Contains(fmt.Sprintf("%+v", r), "Secret123") {
			t.Errorf("row leaks password: %+v", r)
		}
	}
	if rows[1].Email != "not-an-email" || rows[2].Email != "plain" {
		t.Errorf("emails = %q, %q", rows[1].Email, rows[2].Email)
	}
}

func TestStoreFailureIsFixedText(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)
	id := env.addAccount(t)
	env.st.Close()
	const want = "Внутренняя ошибка. Подробности в журнале"
	if _, err := env.app.ListAccounts(); err == nil || err.Error() != want {
		t.Errorf("ListAccounts err = %v", err)
	}
	if _, err := env.app.ListMessages(0); err == nil || err.Error() != want {
		t.Errorf("ListMessages err = %v", err)
	}
	if _, err := env.app.CheckBatch("a@b.de:x"); err == nil || err.Error() != want {
		t.Errorf("CheckBatch err = %v", err)
	}
	if err := env.app.RemoveAccount(id); err == nil || err.Error() != want {
		t.Errorf("RemoveAccount err = %v", err)
	}
	if _, err := env.app.UpdatePassword(id, "pw"); err == nil || err.Error() != want {
		t.Errorf("UpdatePassword err = %v", err)
	}
}

func TestCheckOneInvalidInput(t *testing.T) {
	ts := newTestServer(t)
	env := newEnv(t, ts)
	row, err := env.app.CheckOne("nope", "pw", nil)
	if err != nil || row.Status != "error" || row.Message != "Введите адрес и пароль" {
		t.Errorf("row = %+v, %v", row, err)
	}
	if err := env.app.OpenURL("javascript:x"); err == nil || err.Error() != "Ссылка не поддерживается" {
		t.Errorf("OpenURL err = %v", err)
	}
	var opened string
	env.app.openURL = func(u string) { opened = u }
	if err := env.app.OpenURL("  https://x.de/a  "); err != nil || opened != "https://x.de/a" {
		t.Errorf("opened %q, %v", opened, err)
	}
}

func TestSaveAttachmentCancelAndWriteFailure(t *testing.T) {
	ts := newTestServer(t)
	ts.appendMsg(t, "INBOX", "From: a@b.de\r\nTo: "+testUser+"\r\nSubject: Anh\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: multipart/mixed; boundary=XX\r\n\r\n--XX\r\nContent-Type: text/plain\r\n\r\nhi\r\n"+
		"--XX\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=\"a.bin\"\r\n\r\ndata\r\n--XX--\r\n")
	env := newEnv(t, ts)
	id := env.addAccount(t)
	msgID := env.sync(t, id)
	env.app.saveDialog = func(string) (string, error) { return "", nil }
	if err := env.app.SaveAttachment(msgID, 0); err != nil {
		t.Errorf("cancel: err = %v", err)
	}
	env.app.saveDialog = func(string) (string, error) { return filepath.Join(t.TempDir(), "no", "dir", "a.bin"), nil }
	if err := env.app.SaveAttachment(msgID, 0); err == nil || err.Error() != "Не удалось сохранить файл" {
		t.Errorf("write failure: err = %v", err)
	}
	p := filepath.Join(t.TempDir(), "a.bin")
	env.app.saveDialog = func(string) (string, error) { return p, nil }
	if err := env.app.SaveAttachment(msgID, 0); err != nil {
		t.Errorf("save: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "data" {
		t.Errorf("saved %q", b)
	}
}
