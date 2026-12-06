package render

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func load(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func parse(t *testing.T, name string) Rendered {
	t.Helper()
	r, err := Parse(load(t, name))
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	return r
}

func TestParseNewsletterHTML(t *testing.T) {
	r := parse(t, "newsletter.eml")
	if !strings.Contains(r.Body, "<table") || !strings.Contains(r.Body, "Größe M") {
		t.Errorf("body lacks table: %q", r.Body)
	}
	if strings.Contains(r.Body, "PLAINTEXT-ALTERNATIVE") {
		t.Errorf("plain alternative leaked: %q", r.Body)
	}
	if r.FromName != "Müller & Söhne" || r.FromAddr != "news@example.de" {
		t.Errorf("from = %q %q", r.FromName, r.FromAddr)
	}
	if r.Subject != "Ihr Angebot für Größe M" {
		t.Errorf("subject = %q", r.Subject)
	}
	if r.Date.IsZero() || !strings.Contains(r.To, "anna@example.org") {
		t.Errorf("date/to: %v %q", r.Date, r.To)
	}
}

func TestParseLatin1Plain(t *testing.T) {
	// latin1-plain.eml is windows-1252 (needed for the euro sign).
	r := parse(t, "latin1-plain.eml")
	for _, want := range []string{"Grüße", "€", `<a href="https://example.de/x"`} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("body lacks %q: %q", want, r.Body)
		}
	}
	if !strings.Contains(r.Body, "white-space:pre-wrap") {
		t.Errorf("no pre-wrap wrapper: %q", r.Body)
	}
}

func TestParseCIDImage(t *testing.T) {
	r := parse(t, "cid-image.eml")
	if !strings.Contains(r.Body, `src="data:image/png;base64,`) {
		t.Errorf("cid not replaced: %q", r.Body)
	}
	if len(r.Attachments) != 0 {
		t.Errorf("attachments = %+v", r.Attachments)
	}
	if r.HasRemoteImages {
		t.Error("data image flagged remote")
	}
}

func TestSanitizeEvil(t *testing.T) {
	r := parse(t, "evil.eml")
	low := strings.ToLower(r.Body)
	for _, bad := range []string{"<script", "alert(", "onload", "onclick", "onerror", "<iframe", "javascript:", "<form", "<input", "<object", "<embed", "evil.example"} {
		if strings.Contains(low, bad) {
			t.Errorf("body contains %q: %q", bad, r.Body)
		}
	}
	if !strings.Contains(r.Body, "https://ok.example/") || !strings.Contains(r.Body, "<b>there</b>") {
		t.Errorf("benign content lost: %q", r.Body)
	}
	if !r.HasRemoteImages {
		t.Error("remote css url not detected")
	}
}

func TestRemoteImagesDetected(t *testing.T) {
	mk := func(body string) []byte {
		return []byte("Subject: x\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" + body)
	}
	cases := map[string]bool{
		`<img src="https://t.example/p.gif">`:            true,
		`<img src="http://t.example/p.gif">`:             true,
		`<img src="data:image/png;base64,iVBORw0KGgo=">`: false,
		`<p>hi</p>`: false,
		`<div style="background:url('https://t.example/a.png')">x</div>`: true,
		`<style>p{background:url(//t.example/a.png)}</style><p>x</p>`:    true,
		`<img srcset="https://t.example/a.png 1x" src="x">`:              true,
	}
	for body, want := range cases {
		r, err := Parse(mk(body))
		if err != nil {
			t.Fatal(err)
		}
		if r.HasRemoteImages != want {
			t.Errorf("%s: HasRemoteImages=%v want %v (body %q)", body, r.HasRemoteImages, want, r.Body)
		}
	}
}

func TestDocumentCSP(t *testing.T) {
	r := Rendered{Body: "<p>x</p>"}
	if d := Document(r, false); !strings.Contains(d, "img-src data:;") || strings.Contains(d, "https:") {
		t.Errorf("no-remote doc: %s", d)
	}
	d := Document(r, true)
	if !strings.Contains(d, "img-src data: https: http:;") || !strings.Contains(d, "<body><p>x</p></body>") {
		t.Errorf("remote doc: %s", d)
	}
}

func TestAttachments(t *testing.T) {
	raw := load(t, "attachment.eml")
	r := parse(t, "attachment.eml")
	if len(r.Attachments) != 1 {
		t.Fatalf("attachments = %+v", r.Attachments)
	}
	a := r.Attachments[0]
	if a.Index != 0 || a.Filename != "Rechnung.pdf" || a.ContentType != "application/pdf" || a.Size <= 0 {
		t.Errorf("attachment = %+v", a)
	}
	if !strings.Contains(r.Body, "Anbei die Rechnung") {
		t.Errorf("body = %q", r.Body)
	}
	name, data, err := ExtractAttachment(raw, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte("%PDF-1.4 fake pdf content für Test\n")
	if name != "Rechnung.pdf" || !bytes.Equal(data, want) {
		t.Errorf("extract = %q %q", name, data)
	}
	if int64(len(data)) != a.Size {
		t.Errorf("size %d != %d", a.Size, len(data))
	}
	if _, _, err := ExtractAttachment(raw, 5); err == nil {
		t.Error("expected error for bad index")
	}
}

func TestEncodedSubject(t *testing.T) {
	r, err := Parse([]byte("Subject: =?UTF-8?Q?Bestellbest=C3=A4tigung?=\r\n\r\nhi"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Subject != "Bestellbestätigung" {
		t.Errorf("subject = %q", r.Subject)
	}
}

func TestMalformedStillRenders(t *testing.T) {
	r, err := Parse([]byte("Subject: kaputt\n\njust text https://a.example/b"))
	if err != nil || !strings.Contains(r.Body, "just text") {
		t.Fatalf("r=%+v err=%v", r, err)
	}
	r, err = Parse([]byte("garbage without headers"))
	if err != nil {
		t.Fatal(err)
	}
	_ = r
	// broken multipart: missing boundary body, unknown charset
	r, err = Parse([]byte("Subject: x\r\nContent-Type: text/plain; charset=x-unknown\r\n\r\nHallo"))
	if err != nil || !strings.Contains(r.Body, "Hallo") {
		t.Fatalf("unknown charset: %+v %v", r, err)
	}
}
