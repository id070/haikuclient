package render

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

var gif = []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")

func TestInlineRemoteImages(t *testing.T) {
	raw := `<p><img src="https://a.example/x.gif?a=1&b=2" alt="x"></p>` +
		`<img src="//b.example/y.gif">` +
		`<img src="https://a.example/x.gif?a=1&b=2">` +
		`<img src="https://bad.example/z.gif">` +
		`<img src="https://html.example/page">` +
		`<div style="background:url('https://c.example/bg.gif')">t</div>` +
		`<style>td{background-image:url("https://c.example/bg.gif")}</style>`
	body := sanitizeHTML(raw)

	var mu sync.Mutex
	calls := map[string]int{}
	fetch := func(_ context.Context, u string) ([]byte, string, error) {
		mu.Lock()
		calls[u]++
		mu.Unlock()
		switch {
		case strings.Contains(u, "bad.example"):
			return nil, "", errors.New("boom")
		case strings.Contains(u, "html.example"):
			return []byte("<html>hi</html>"), "text/html", nil
		case strings.Contains(u, "b.example"):
			return gif, "application/octet-stream", nil // sniffed
		}
		return gif, "image/gif", nil
	}
	out := InlineRemoteImages(context.Background(), body, fetch)

	for _, u := range []string{"https://a.example/x.gif?a=1&b=2", "https://b.example/y.gif", "https://c.example/bg.gif"} {
		if calls[u] != 1 {
			t.Errorf("%s fetched %d times", u, calls[u])
		}
	}
	if strings.Contains(out, "a.example") || strings.Contains(out, "b.example") || strings.Contains(out, "c.example") {
		t.Errorf("remote URL left in output:\n%s", out)
	}
	if !strings.Contains(out, "bad.example") || !strings.Contains(out, "html.example") {
		t.Errorf("unfetchable images should keep their URL:\n%s", out)
	}
	if n := strings.Count(out, "data:image/gif;base64,"); n != 5 {
		t.Errorf("%d data URIs, want 5:\n%s", n, out)
	}
}

func TestInlineNoRemote(t *testing.T) {
	body := `<p>no images</p>`
	out := InlineRemoteImages(context.Background(), body, func(context.Context, string) ([]byte, string, error) {
		t.Fatal("fetch called")
		return nil, "", nil
	})
	if out != body {
		t.Fatal(out)
	}
}
