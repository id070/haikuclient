package autoconfig

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDoHResolver(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/dns-json" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		name, typ := r.URL.Query().Get("name"), r.URL.Query().Get("type")
		switch {
		case name == "example.org" && typ == "MX":
			w.Write([]byte(`{"Status":0,"Answer":[{"type":5,"data":"alias."},{"type":15,"data":"20 mx2.example.org."},{"type":15,"data":"10 mx1.example.org."}]}`))
		case name == "_imaps._tcp.example.org" && typ == "SRV":
			w.Write([]byte(`{"Status":0,"Answer":[{"type":33,"data":"0 1 993 imap.example.org."}]}`))
		case name == "nx.example":
			w.Write([]byte(`{"Status":3}`))
		default:
			w.Write([]byte(`{"Status":0}`))
		}
	}))
	defer srv.Close()
	r := &DoHResolver{HTTP: srv.Client(), URL: srv.URL}
	ctx := context.Background()

	mxs, err := r.LookupMX(ctx, "example.org")
	if err != nil || len(mxs) != 2 || mxs[1].Host != "mx1.example.org." || mxs[1].Pref != 10 {
		t.Fatalf("MX = %v, %v", mxs, err)
	}
	_, srvs, err := r.LookupSRV(ctx, "imaps", "tcp", "example.org")
	if err != nil || len(srvs) != 1 || srvs[0].Port != 993 || srvs[0].Target != "imap.example.org." {
		t.Fatalf("SRV = %v, %v", srvs, err)
	}
	_, err = r.LookupMX(ctx, "nx.example")
	if de, ok := err.(*net.DNSError); !ok || !de.IsNotFound {
		t.Fatalf("NXDOMAIN: %v", err)
	}
	if _, _, err := r.LookupSRV(ctx, "imap", "tcp", "example.org"); err == nil {
		t.Fatal("empty answer: no error")
	}
}
