package mailsync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"

	"github.com/id070/haikuclient/internal/imapclient"
	"github.com/id070/haikuclient/internal/secret"
	"github.com/id070/haikuclient/internal/store"
)

// ---- helpers ----

func rawMsg(subject string) string {
	return "From: Sender <sender@example.org>\r\n" +
		"To: user@example.org\r\n" +
		"Subject: " + subject + "\r\n" +
		"Date: Mon, 02 Jan 2006 15:04:05 +0000\r\n" +
		"Message-ID: <" + subject + "@example.org>\r\n" +
		"\r\n" +
		"body of " + subject + "\r\n"
}

func newStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, path
}

func addAccount(t *testing.T, st *store.Store, ts *testServer, password string) int64 {
	t.Helper()
	sealed, err := secret.New().Seal([]byte(password))
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.AddAccount(store.Account{
		Email: testUser, Server: ts.config().Server, ProviderID: "test", PasswordSealed: sealed,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func dialTS(t *testing.T, ts *testServer) *imapclient.Conn {
	t.Helper()
	c, err := imapclient.Dial(context.Background(), ts.config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func folder(t *testing.T, st *store.Store, id int64, kind, name string) store.Folder {
	t.Helper()
	f, err := st.EnsureFolder(id, kind, name)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func uids(t *testing.T, st *store.Store, folderID int64) []uint32 {
	t.Helper()
	u, err := st.FolderUIDs(folderID)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// waitFor polls cond until it holds or d elapses.
func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout after %v waiting for %s", d, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type addedCall struct {
	account int64
	msgs    []store.Message
	initial bool
}

type recorder struct {
	mu      sync.Mutex
	added   []addedCall
	removed int
	changed int
	checked int
}

func (r *recorder) MessagesAdded(id int64, msgs []store.Message, initial bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.added = append(r.added, addedCall{id, append([]store.Message(nil), msgs...), initial})
}

func (r *recorder) MessagesRemoved(int64) {
	r.mu.Lock()
	r.removed++
	r.mu.Unlock()
}

func (r *recorder) AccountChanged(int64) {
	r.mu.Lock()
	r.changed++
	r.mu.Unlock()
}

func (r *recorder) Checked(int64) {
	r.mu.Lock()
	r.checked++
	r.mu.Unlock()
}

func (r *recorder) checkedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.checked
}

// find reports whether a MessagesAdded call matches.
func (r *recorder) find(match func(addedCall, store.Message) bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.added {
		for _, m := range c.msgs {
			if match(c, m) {
				return true
			}
		}
	}
	return false
}

func (r *recorder) initialCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.added {
		if c.initial {
			n++
		}
	}
	return n
}

// testOptions uses the brief's small timings and a Dial that trusts the test
// server's certificate, counts dials and fails the first failFirst with a
// network error.
func testOptions(ts *testServer, dials *atomic.Int32, failFirst int32) Options {
	opt := DefaultOptions()
	opt.PollInbox = 100 * time.Millisecond
	opt.PollJunk = 100 * time.Millisecond
	opt.IdleRestart = 500 * time.Millisecond
	opt.BackoffMin = 50 * time.Millisecond
	opt.BackoffMax = 200 * time.Millisecond
	opt.Dial = func(ctx context.Context, cfg imapclient.Config) (*imapclient.Conn, error) {
		n := dials.Add(1)
		if n <= failFirst {
			return nil, &imapclient.Error{Kind: imapclient.KindNetwork, Err: errors.New("simulated network failure")}
		}
		tc := ts.config()
		cfg.TLSConfig = tc.TLSConfig
		cfg.Timeout = tc.Timeout
		return imapclient.Dial(ctx, cfg)
	}
	return opt
}

func startManager(t *testing.T, st *store.Store, ev Events, opt Options) *Manager {
	t.Helper()
	m := NewManager(st, secret.New(), ev, opt)
	m.Start(context.Background())
	t.Cleanup(m.Stop)
	return m
}

func countRows(t *testing.T, st *store.Store, accountID int64) int {
	t.Helper()
	l, err := st.ListMessages(accountID, 10000)
	if err != nil {
		t.Fatal(err)
	}
	return len(l)
}

// ---- SyncFolder ----

func TestSyncFolderInitial(t *testing.T) {
	ts := newTestServer(t)
	st, _ := newStore(t)
	id := addAccount(t, st, ts, testPass)
	ts.appendMsg(t, "INBOX", rawMsg("one"))
	ts.appendMsg(t, "INBOX", rawMsg("two"), imap.FlagSeen)
	ts.appendMsg(t, "INBOX", rawMsg("three"))

	c := dialTS(t, ts)
	f := folder(t, st, id, "inbox", "INBOX")
	added, removed, err := SyncFolder(context.Background(), c, st, f, 200)
	if err != nil {
		t.Fatal(err)
	}
	if removed {
		t.Error("removed = true on initial sync")
	}
	if len(added) != 3 {
		t.Fatalf("added %d, want 3", len(added))
	}
	for _, m := range added {
		wantRead := m.Subject == "two"
		if m.Read != wantRead {
			t.Errorf("%q: Read=%v, want %v", m.Subject, m.Read, wantRead)
		}
		if m.Junk {
			t.Errorf("%q: Junk=true in inbox", m.Subject)
		}
		if m.ID == 0 || m.FromAddr != "sender@example.org" {
			t.Errorf("bad row %+v", m)
		}
	}
	f2 := folder(t, st, id, "inbox", "INBOX")
	if !f2.Bootstrapped || f2.UIDValidity == 0 {
		t.Errorf("folder after sync: %+v", f2)
	}
	// A second pass adds nothing.
	added, removed, err = SyncFolder(context.Background(), c, st, f2, 200)
	if err != nil || len(added) != 0 || removed {
		t.Errorf("second pass: added=%d removed=%v err=%v", len(added), removed, err)
	}
}

func TestSyncFolderKeepLimit(t *testing.T) {
	ts := newTestServer(t)
	st, _ := newStore(t)
	id := addAccount(t, st, ts, testPass)
	for i := 1; i <= 250; i++ {
		ts.appendMsg(t, "INBOX", rawMsg(fmt.Sprintf("m%d", i)))
	}
	c := dialTS(t, ts)
	f := folder(t, st, id, "inbox", "INBOX")
	added, _, err := SyncFolder(context.Background(), c, st, f, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 200 {
		t.Errorf("added %d, want 200", len(added))
	}
	u := uids(t, st, f.ID)
	if len(u) != 200 {
		t.Fatalf("rows %d, want 200", len(u))
	}
	if u[0] != 51 {
		t.Errorf("lowest UID %d, want 51", u[0])
	}
}

func TestSyncFolderRemoved(t *testing.T) {
	ts := newTestServer(t)
	st, _ := newStore(t)
	id := addAccount(t, st, ts, testPass)
	ts.appendMsg(t, "INBOX", rawMsg("a"))
	gone := ts.appendMsg(t, "INBOX", rawMsg("b"))
	ts.appendMsg(t, "INBOX", rawMsg("c"))

	c := dialTS(t, ts)
	f := folder(t, st, id, "inbox", "INBOX")
	if _, _, err := SyncFolder(context.Background(), c, st, f, 200); err != nil {
		t.Fatal(err)
	}
	ts.expunge(t, "INBOX", gone)
	f = folder(t, st, id, "inbox", "INBOX")
	added, removed, err := SyncFolder(context.Background(), c, st, f, 200)
	if err != nil {
		t.Fatal(err)
	}
	if !removed || len(added) != 0 {
		t.Errorf("removed=%v added=%d, want true/0", removed, len(added))
	}
	for _, u := range uids(t, st, f.ID) {
		if u == gone {
			t.Errorf("uid %d still stored", gone)
		}
	}
	if n := len(uids(t, st, f.ID)); n != 2 {
		t.Errorf("rows %d, want 2", n)
	}
}

func TestSyncFolderUIDValidityChange(t *testing.T) {
	ts := newTestServer(t)
	st, _ := newStore(t)
	id := addAccount(t, st, ts, testPass)
	ts.createMailbox(t, "Box")
	ts.appendMsg(t, "Box", rawMsg("old1"))
	ts.appendMsg(t, "Box", rawMsg("old2"))

	c := dialTS(t, ts)
	f := folder(t, st, id, "inbox", "Box")
	if _, _, err := SyncFolder(context.Background(), c, st, f, 200); err != nil {
		t.Fatal(err)
	}
	f = folder(t, st, id, "inbox", "Box")
	oldValidity := f.UIDValidity

	if err := ts.User.Delete("Box"); err != nil {
		t.Fatal(err)
	}
	ts.createMailbox(t, "Box")
	ts.appendMsg(t, "Box", rawMsg("new1"))

	added, removed, err := SyncFolder(context.Background(), c, st, f, 200)
	if err != nil {
		t.Fatal(err)
	}
	if !removed {
		t.Error("removed = false after a UIDVALIDITY reset dropped rows")
	}
	if len(added) != 1 || added[0].Subject != "new1" {
		t.Fatalf("added %+v, want only new1", added)
	}
	l, err := st.ListMessages(id, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 1 || l[0].Subject != "new1" {
		t.Errorf("stored %d rows, want only new1: %+v", len(l), l)
	}
	f2 := folder(t, st, id, "inbox", "Box")
	if f2.UIDValidity == oldValidity || !f2.Bootstrapped {
		t.Errorf("folder after reset: %+v (old validity %d)", f2, oldValidity)
	}
}

func TestSyncFolderEmptyAndNoJunk(t *testing.T) {
	ts := newTestServer(t)
	st, path := newStore(t)
	id := addAccount(t, st, ts, testPass)

	c := dialTS(t, ts)
	f := folder(t, st, id, "inbox", "INBOX")
	added, removed, err := SyncFolder(context.Background(), c, st, f, 200)
	if err != nil || len(added) != 0 || removed {
		t.Fatalf("empty inbox: added=%d removed=%v err=%v", len(added), removed, err)
	}
	if f2 := folder(t, st, id, "inbox", "INBOX"); !f2.Bootstrapped {
		t.Error("empty folder not bootstrapped")
	}
	c.Close()

	// The manager (on a fresh store) must not create a junk folder when the
	// server has none.
	st, path = newStore(t)
	id = addAccount(t, st, ts, testPass)
	ev := &recorder{}
	var dials atomic.Int32
	startManager(t, st, ev, testOptions(ts, &dials, 0))
	waitFor(t, 2*time.Second, "initial inbox event", func() bool { return ev.initialCount() >= 1 })

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM folders WHERE account_id=? AND kind='junk'`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d junk folder rows, want 0", n)
	}
	a, err := st.GetAccount(id)
	if err != nil {
		t.Fatal(err)
	}
	if a.LastErrorShort != "" {
		t.Errorf("account error %q", a.LastErrorShort)
	}
}

// ---- Manager ----

func TestManagerNewMailViaIdle(t *testing.T) {
	ts := newTestServer(t)
	st, _ := newStore(t)
	id := addAccount(t, st, ts, testPass)
	ts.appendMsg(t, "INBOX", rawMsg("existing"))
	ev := &recorder{}
	var dials atomic.Int32
	opt := testOptions(ts, &dials, 0)
	opt.IdleRestart = time.Minute // prove IDLE, not the restart timer, delivers it
	opt.PollJunk = time.Minute
	startManager(t, st, ev, opt)

	waitFor(t, 2*time.Second, "initial sync", func() bool {
		return ev.find(func(c addedCall, m store.Message) bool { return c.initial && m.Subject == "existing" })
	})
	time.Sleep(100 * time.Millisecond) // let the syncer enter IDLE
	ts.appendMsg(t, "INBOX", rawMsg("fresh"))
	waitFor(t, 2*time.Second, "fresh mail via IDLE", func() bool {
		return ev.find(func(c addedCall, m store.Message) bool {
			return !c.initial && c.account == id && m.Subject == "fresh"
		})
	})
}

func TestManagerJunkPolled(t *testing.T) {
	ts := newTestServer(t)
	ts.createMailbox(t, "Spam")
	st, _ := newStore(t)
	id := addAccount(t, st, ts, testPass)
	ev := &recorder{}
	var dials atomic.Int32
	startManager(t, st, ev, testOptions(ts, &dials, 0))

	waitFor(t, 2*time.Second, "initial passes", func() bool { return ev.initialCount() >= 2 })
	ts.appendMsg(t, "Spam", rawMsg("spammy"))
	waitFor(t, 2*time.Second, "junk message", func() bool {
		return ev.find(func(c addedCall, m store.Message) bool {
			return c.account == id && m.Junk && m.Subject == "spammy" && !c.initial
		})
	})
}

func TestManagerRefreshAccount(t *testing.T) {
	ts := newTestServer(t)
	ts.createMailbox(t, "Spam")
	st, _ := newStore(t)
	id := addAccount(t, st, ts, testPass)
	ev := &recorder{}
	var dials atomic.Int32
	opt := testOptions(ts, &dials, 0)
	opt.PollJunk = time.Hour // only a refresh checks spam
	opt.IdleRestart = time.Hour
	m := startManager(t, st, ev, opt)

	waitFor(t, 2*time.Second, "first check", func() bool { return ev.checkedCount() >= 1 })
	before := ev.checkedCount()
	ts.appendMsg(t, "Spam", rawMsg("spammy"))
	m.RefreshAccount(id + 1) // another account: no effect, no panic
	m.RefreshAccount(id)
	waitFor(t, 2*time.Second, "refreshed spam", func() bool {
		return ev.find(func(c addedCall, m store.Message) bool {
			return c.account == id && m.Junk && m.Subject == "spammy"
		})
	})
	waitFor(t, 2*time.Second, "checked after refresh", func() bool { return ev.checkedCount() > before })
}

func TestManagerReconnectNoDuplicates(t *testing.T) {
	ts := newTestServer(t)
	st, _ := newStore(t)
	id := addAccount(t, st, ts, testPass)
	ts.appendMsg(t, "INBOX", rawMsg("a"))
	ts.appendMsg(t, "INBOX", rawMsg("b"))
	ev := &recorder{}
	var dials atomic.Int32
	opt := testOptions(ts, &dials, 2)
	opt.IdleRestart = time.Minute
	startManager(t, st, ev, opt)

	waitFor(t, 2*time.Second, "2 rows", func() bool { return countRows(t, st, id) == 2 })
	if d := dials.Load(); d < 3 {
		t.Errorf("dials = %d, want >= 3", d)
	}
	a, _ := st.GetAccount(id)
	if a.LastErrorShort != "" || a.AuthFailures != 0 {
		t.Errorf("error not cleared after success: %+v", a)
	}

	ts.killConns()
	ts.appendMsg(t, "INBOX", rawMsg("c"))
	waitFor(t, 3*time.Second, "3 rows", func() bool { return countRows(t, st, id) == 3 })
	time.Sleep(200 * time.Millisecond)
	if n := countRows(t, st, id); n != 3 {
		t.Errorf("rows = %d, want 3", n)
	}
}

func TestManagerAuthPauseAfter3(t *testing.T) {
	ts := newTestServer(t)
	st, _ := newStore(t)
	id := addAccount(t, st, ts, "wrong")
	ts.appendMsg(t, "INBOX", rawMsg("hello"))
	ev := &recorder{}
	var dials atomic.Int32
	m := startManager(t, st, ev, testOptions(ts, &dials, 0))

	waitFor(t, 3*time.Second, "3 auth failures", func() bool {
		a, err := st.GetAccount(id)
		return err == nil && a.AuthFailures == 3
	})
	a, _ := st.GetAccount(id)
	if a.LastErrorShort == "" {
		t.Error("no error text recorded")
	}
	if d := dials.Load(); d != 3 {
		t.Errorf("dials = %d, want 3", d)
	}
	time.Sleep(500 * time.Millisecond)
	if d := dials.Load(); d != 3 {
		t.Fatalf("dials after pause = %d, want 3", d)
	}
	m.Refresh() // must not resume a paused syncer
	time.Sleep(100 * time.Millisecond)
	if d := dials.Load(); d != 3 {
		t.Fatalf("dials after Refresh = %d, want 3", d)
	}

	sealed, _ := secret.New().Seal([]byte(testPass))
	if err := st.UpdatePassword(id, sealed); err != nil {
		t.Fatal(err)
	}
	m.Retry(id)
	waitFor(t, 2*time.Second, "connect after Retry", func() bool {
		return ev.find(func(c addedCall, m store.Message) bool { return c.initial && m.Subject == "hello" })
	})
	a, _ = st.GetAccount(id)
	if a.AuthFailures != 0 || a.LastErrorShort != "" {
		t.Errorf("account after retry: %+v", a)
	}
}

func TestManagerRemoveStops(t *testing.T) {
	ts := newTestServer(t)
	st, _ := newStore(t)
	id := addAccount(t, st, ts, testPass)
	ts.createMailbox(t, "Spam")
	ev := &recorder{}
	var dials atomic.Int32
	m := startManager(t, st, ev, testOptions(ts, &dials, 0))
	waitFor(t, 2*time.Second, "initial passes", func() bool { return ev.initialCount() >= 2 })

	done := make(chan struct{})
	go func() { m.Remove(id); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Remove did not return")
	}
	before := dials.Load()
	m.Refresh()
	time.Sleep(300 * time.Millisecond)
	if after := dials.Load(); after != before {
		t.Errorf("dials after Remove: %d -> %d", before, after)
	}
	a, _ := st.GetAccount(id)
	if a.LastErrorShort != "" {
		t.Errorf("cancellation recorded as error: %q", a.LastErrorShort)
	}
}

func TestManagerJunkFailureKeepsIdle(t *testing.T) {
	ts := newTestServer(t)
	ts.createMailbox(t, "Spam")
	st, _ := newStore(t)
	id := addAccount(t, st, ts, testPass)
	ev := &recorder{}
	var dials atomic.Int32
	opt := testOptions(ts, &dials, 0)
	opt.IdleRestart = time.Minute
	inner := opt.Dial
	opt.Dial = func(ctx context.Context, cfg imapclient.Config) (*imapclient.Conn, error) {
		if dials.Load() >= 1 { // only the first (IDLE) connection succeeds
			dials.Add(1)
			return nil, &imapclient.Error{Kind: imapclient.KindNetwork, Err: errors.New("too many connections")}
		}
		return inner(ctx, cfg)
	}
	startManager(t, st, ev, opt)

	waitFor(t, 2*time.Second, "initial passes", func() bool { return ev.initialCount() >= 2 })
	waitFor(t, 2*time.Second, "failed junk polls", func() bool { return dials.Load() >= 3 })
	a, _ := st.GetAccount(id)
	if a.LastErrorShort == "" {
		t.Error("junk failure not recorded")
	}
	ts.appendMsg(t, "INBOX", rawMsg("still-idle"))
	waitFor(t, 2*time.Second, "inbox mail despite junk failures", func() bool {
		return ev.find(func(c addedCall, m store.Message) bool { return !c.initial && m.Subject == "still-idle" })
	})
	// Every dial after the first was a junk poll: the IDLE connection was
	// never re-dialed, otherwise the inbox mail could not have arrived.
	a, _ = st.GetAccount(id)
	if a.AuthFailures != 0 {
		t.Errorf("network junk failures counted as auth: %d", a.AuthFailures)
	}
}

func TestManagerReconnectRedials(t *testing.T) {
	ts := newTestServer(t)
	st, _ := newStore(t)
	addAccount(t, st, ts, testPass)
	ts.createMailbox(t, "Spam")
	ev := &recorder{}
	var dials atomic.Int32
	m := startManager(t, st, ev, testOptions(ts, &dials, 0))
	waitFor(t, 2*time.Second, "initial passes", func() bool { return ev.initialCount() >= 2 })

	before := dials.Load()
	done := make(chan struct{})
	go func() { m.Reconnect(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Reconnect did not return")
	}
	waitFor(t, 2*time.Second, "redial", func() bool { return dials.Load() > before })
}
