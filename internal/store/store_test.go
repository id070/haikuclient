package store

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/id070/haikuclient/internal/autoconfig"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func acct(email string) Account {
	return Account{Email: email, ProviderID: "p", PasswordSealed: []byte("x"),
		Server: autoconfig.Server{Host: "imap.x", Port: 993, Security: autoconfig.SecurityTLS, Username: email}}
}

func mustAdd(t *testing.T, s *Store, email string) int64 {
	t.Helper()
	id, err := s.AddAccount(acct(email))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func msgs(from, to uint32, base time.Time) []Message {
	var ms []Message
	for u := from; u <= to; u++ {
		ms = append(ms, Message{UID: u, FromName: "n", FromAddr: "a@b", Subject: "s", Date: base.Add(time.Duration(u) * time.Minute)})
	}
	return ms
}

func TestAccountsCRUD(t *testing.T) {
	s := newStore(t)
	a := mustAdd(t, s, "a@x.de")
	b := mustAdd(t, s, "b@x.de")
	if _, err := s.AddAccount(acct("a@x.de")); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("want ErrDuplicate, got %v", err)
	}
	if _, err := s.AddAccount(acct("A@X.de")); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("case-insensitive: want ErrDuplicate, got %v", err)
	}
	l, err := s.ListAccounts()
	if err != nil || len(l) != 2 || l[0].ID != a || l[1].ID != b {
		t.Fatalf("list %v %v", l, err)
	}
	g, err := s.GetAccount(a)
	if err != nil || g.Email != "a@x.de" || g.Server.Host != "imap.x" || g.Server.Security != autoconfig.SecurityTLS || g.ProviderID != "p" || string(g.PasswordSealed) != "x" || g.CreatedAt.IsZero() {
		t.Fatalf("get %+v %v", g, err)
	}
	if err := s.DeleteAccount(a); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetAccount(a); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := s.DeleteAccount(a); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestColorIndexReuse(t *testing.T) {
	s := newStore(t)
	ids := []int64{mustAdd(t, s, "a@x"), mustAdd(t, s, "b@x"), mustAdd(t, s, "c@x")}
	for i, id := range ids {
		g, _ := s.GetAccount(id)
		if g.ColorIndex != i {
			t.Fatalf("color %d = %d", i, g.ColorIndex)
		}
	}
	s.DeleteAccount(ids[1])
	d := mustAdd(t, s, "d@x")
	if g, _ := s.GetAccount(d); g.ColorIndex != 1 {
		t.Fatalf("got %d", g.ColorIndex)
	}
	// all 8 used -> id%8
	for i := 0; i < 5; i++ {
		mustAdd(t, s, string(rune('e'+i))+"@x")
	}
	id := mustAdd(t, s, "z@x")
	if g, _ := s.GetAccount(id); g.ColorIndex != int(id%8) {
		t.Fatalf("got %d want %d", g.ColorIndex, id%8)
	}
}

func TestDeleteCascades(t *testing.T) {
	s := newStore(t)
	a := mustAdd(t, s, "a@x")
	f, err := s.EnsureFolder(a, "inbox", "INBOX")
	if err != nil {
		t.Fatal(err)
	}
	ins, err := s.InsertMessages(f.ID, msgs(1, 2, time.Now()))
	if err != nil || len(ins) != 2 {
		t.Fatal(err, ins)
	}
	if err := s.PutBody(ins[0].ID, []byte("raw")); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAccount(a); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListMessages(0, 0)
	if err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	if _, ok, err := s.GetBody(ins[0].ID); ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestInsertIdempotent(t *testing.T) {
	s := newStore(t)
	a := mustAdd(t, s, "a@x")
	f, _ := s.EnsureFolder(a, "inbox", "INBOX")
	base := time.Now()
	if _, err := s.InsertMessages(f.ID, msgs(1, 2, base)); err != nil {
		t.Fatal(err)
	}
	got, err := s.InsertMessages(f.ID, msgs(2, 3, base))
	if err != nil || len(got) != 1 || got[0].UID != 3 || got[0].ID == 0 || got[0].AccountID != a || got[0].FolderID != f.ID {
		t.Fatalf("%+v %v", got, err)
	}
	uids, _ := s.FolderUIDs(f.ID)
	if !reflect.DeepEqual(uids, []uint32{1, 2, 3}) {
		t.Fatal(uids)
	}
}

func TestResetFolder(t *testing.T) {
	s := newStore(t)
	a := mustAdd(t, s, "a@x")
	f, _ := s.EnsureFolder(a, "inbox", "INBOX")
	s.InsertMessages(f.ID, msgs(1, 3, time.Now()))
	if err := s.SetBootstrapped(f.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.ResetFolder(f.ID, 77); err != nil {
		t.Fatal(err)
	}
	uids, _ := s.FolderUIDs(f.ID)
	if len(uids) != 0 {
		t.Fatal(uids)
	}
	f2, _ := s.EnsureFolder(a, "inbox", "INBOX")
	if f2.ID != f.ID || f2.UIDValidity != 77 || f2.Bootstrapped {
		t.Fatalf("%+v", f2)
	}
}

func TestTrimFolder(t *testing.T) {
	s := newStore(t)
	a := mustAdd(t, s, "a@x")
	f, _ := s.EnsureFolder(a, "inbox", "INBOX")
	s.InsertMessages(f.ID, msgs(1, 250, time.Now()))
	if err := s.TrimFolder(f.ID, 200); err != nil {
		t.Fatal(err)
	}
	uids, _ := s.FolderUIDs(f.ID)
	if len(uids) != 200 || uids[0] != 51 || uids[199] != 250 {
		t.Fatal(len(uids), uids[0])
	}
}

func TestListAndUnread(t *testing.T) {
	s := newStore(t)
	a := mustAdd(t, s, "a@x")
	b := mustAdd(t, s, "b@x")
	fa, _ := s.EnsureFolder(a, "inbox", "INBOX")
	fb, _ := s.EnsureFolder(b, "inbox", "INBOX")
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ia, _ := s.InsertMessages(fa.ID, []Message{{UID: 1, Date: base.Add(1 * time.Hour)}, {UID: 2, Date: base.Add(3 * time.Hour)}})
	s.InsertMessages(fb.ID, []Message{{UID: 1, Date: base.Add(2 * time.Hour), Read: true}, {UID: 2, Date: base.Add(4 * time.Hour)}})
	all, err := s.ListMessages(0, 0)
	if err != nil || len(all) != 4 {
		t.Fatal(all, err)
	}
	for i := 1; i < len(all); i++ {
		if all[i].Date.After(all[i-1].Date) {
			t.Fatal("order")
		}
	}
	if all[0].AccountEmail != "b@x" || !all[0].Date.Equal(base.Add(4*time.Hour)) {
		t.Fatalf("%+v", all[0])
	}
	if l, _ := s.ListMessages(0, 2); len(l) != 2 {
		t.Fatal(len(l))
	}
	la, _ := s.ListMessages(a, 0)
	if len(la) != 2 || la[0].AccountID != a {
		t.Fatal(la)
	}
	u, _ := s.UnreadCounts()
	if u[a] != 2 || u[b] != 1 {
		t.Fatal(u)
	}
	if err := s.MarkRead(ia[0].ID); err != nil {
		t.Fatal(err)
	}
	u, _ = s.UnreadCounts()
	if u[a] != 1 {
		t.Fatal(u)
	}
	if err := s.MarkRead(99999); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	g, err := s.GetMessage(ia[0].ID)
	if err != nil || !g.Read || g.AccountEmail != "a@x" {
		t.Fatal(g, err)
	}
	if _, err := s.GetMessage(99999); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestUpdatePasswordResetsErrors(t *testing.T) {
	s := newStore(t)
	a := mustAdd(t, s, "a@x")
	if err := s.SetAccountError(a, 3, "short", "full"); err != nil {
		t.Fatal(err)
	}
	g, _ := s.GetAccount(a)
	if g.AuthFailures != 3 || g.LastErrorShort != "short" || g.LastErrorFull != "full" {
		t.Fatalf("%+v", g)
	}
	if err := s.UpdatePassword(a, []byte("new")); err != nil {
		t.Fatal(err)
	}
	g, _ = s.GetAccount(a)
	if g.AuthFailures != 0 || g.LastErrorShort != "" || g.LastErrorFull != "" || string(g.PasswordSealed) != "new" {
		t.Fatalf("%+v", g)
	}
	if err := s.UpdatePassword(999, nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAutoconfigCache(t *testing.T) {
	s := newStore(t)
	if _, ok, err := s.GetAutoconfig("x.de"); ok || err != nil {
		t.Fatal(ok, err)
	}
	r := autoconfig.Result{Server: autoconfig.Server{Host: "imap.x.de", Port: 143, Security: autoconfig.SecurityStartTLS, Username: "%EMAILADDRESS%"}, Source: "ispdb", ProviderID: "pp"}
	if err := s.PutAutoconfig("x.de", r); err != nil {
		t.Fatal(err)
	}
	if err := s.PutAutoconfig("x.de", r); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.GetAutoconfig("x.de")
	if err != nil || !ok || got != r {
		t.Fatal(got, ok, err)
	}
}

func TestAllowImagesCaseInsensitive(t *testing.T) {
	s := newStore(t)
	if ok, _ := s.ImagesAllowed("shop@x.de"); ok {
		t.Fatal("early")
	}
	if err := s.AllowImages("Shop@X.de"); err != nil {
		t.Fatal(err)
	}
	if err := s.AllowImages("Shop@X.de"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"shop@x.de", "SHOP@X.DE"} {
		if ok, err := s.ImagesAllowed(q); !ok || err != nil {
			t.Fatal(q, ok, err)
		}
	}
}

func TestEnsureFolderRenameResets(t *testing.T) {
	s := newStore(t)
	a := mustAdd(t, s, "a@x")
	f, _ := s.EnsureFolder(a, "junk", "Unbekannt")
	s.InsertMessages(f.ID, msgs(1, 2, time.Now()))
	s.ResetFolder(f.ID, 5)
	s.InsertMessages(f.ID, msgs(1, 2, time.Now()))
	s.SetBootstrapped(f.ID)
	same, _ := s.EnsureFolder(a, "junk", "Unbekannt")
	if same.UIDValidity != 5 || !same.Bootstrapped {
		t.Fatalf("same name must be unchanged: %+v", same)
	}
	if u, _ := s.FolderUIDs(f.ID); len(u) != 2 {
		t.Fatal(u)
	}
	g, err := s.EnsureFolder(a, "junk", "Spam")
	if err != nil || g.ID != f.ID || g.Name != "Spam" || g.UIDValidity != 0 || g.Bootstrapped {
		t.Fatalf("%+v %v", g, err)
	}
	if u, _ := s.FolderUIDs(f.ID); len(u) != 0 {
		t.Fatal(u)
	}
}

func TestGetFolder(t *testing.T) {
	s := newStore(t)
	a := mustAdd(t, s, "f@x.de")
	f, err := s.EnsureFolder(a, "junk", "Spam")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetFolder(f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != f {
		t.Fatalf("GetFolder = %+v, want %+v", got, f)
	}
	if _, err := s.GetFolder(f.ID + 100); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing folder: err = %v, want ErrNotFound", err)
	}
}

func TestSettings(t *testing.T) {
	s := newStore(t)
	if _, ok, err := s.GetSetting("k"); err != nil || ok {
		t.Fatalf("unset: ok=%v err=%v", ok, err)
	}
	for _, v := range []string{"one", "two"} {
		if err := s.PutSetting("k", []byte(v)); err != nil {
			t.Fatal(err)
		}
		got, ok, err := s.GetSetting("k")
		if err != nil || !ok || string(got) != v {
			t.Fatalf("got %q ok=%v err=%v, want %q", got, ok, err, v)
		}
	}
	if err := s.PutSetting("k", nil); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.GetSetting("k"); ok {
		t.Fatal("still set after delete")
	}
}
