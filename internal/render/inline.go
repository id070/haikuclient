package render

import (
	"context"
	"encoding/base64"
	"html"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"sync"
)

// Fetcher downloads one remote image.
type Fetcher func(ctx context.Context, url string) (data []byte, contentType string, err error)

const (
	maxInlineImages = 60
	maxInlineTotal  = 20 << 20
	inlineWorkers   = 6
)

var (
	inlineImgRe = regexp.MustCompile(`(?i)(<img\b[^>]*?\ssrc=")\s*((?:https?:)?//[^"]*)"`)
	inlineURLRe = regexp.MustCompile(`(?i)url\(\s*(?:&#39;|&#34;|&quot;|['"])?\s*((?:https?:)?//[^)'"\s]*?)\s*(?:&#39;|&#34;|&quot;|['"])?\s*\)`)
)

// absURL turns an attribute/CSS value (HTML-escaped) into a fetchable URL.
func absURL(v string) string {
	u := strings.TrimSpace(html.UnescapeString(v))
	if strings.HasPrefix(u, "//") {
		u = "https:" + u
	}
	return u
}

// InlineRemoteImages downloads the remote images a sanitized body refers to
// (<img src> and CSS url()) with fetch and replaces them by data: URIs.
// Images that cannot be fetched, are not images or exceed the limits keep
// their remote URL; with a CSP that allows only data: images they then simply
// do not load.
func InlineRemoteImages(ctx context.Context, body string, fetch Fetcher) string {
	var urls []string
	seen := map[string]bool{}
	add := func(v string) {
		u := absURL(v)
		if !seen[u] && len(urls) < maxInlineImages {
			seen[u] = true
			urls = append(urls, u)
		}
	}
	for _, m := range inlineImgRe.FindAllStringSubmatch(body, -1) {
		add(m[2])
	}
	for _, m := range inlineURLRe.FindAllStringSubmatch(body, -1) {
		add(m[1])
	}
	if len(urls) == 0 {
		return body
	}

	var (
		mu    sync.Mutex
		total int
		got   = map[string]string{}
		wg    sync.WaitGroup
		jobs  = make(chan string)
	)
	for range min(inlineWorkers, len(urls)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for u := range jobs {
				data, ctype, err := fetch(ctx, u)
				if err != nil || len(data) == 0 {
					continue
				}
				ctype = imageType(ctype, data)
				if ctype == "" {
					continue
				}
				mu.Lock()
				if total+len(data) <= maxInlineTotal {
					total += len(data)
					got[u] = "data:" + ctype + ";base64," + base64.StdEncoding.EncodeToString(data)
				}
				mu.Unlock()
			}
		}()
	}
	for _, u := range urls {
		jobs <- u
	}
	close(jobs)
	wg.Wait()

	body = inlineImgRe.ReplaceAllStringFunc(body, func(s string) string {
		m := inlineImgRe.FindStringSubmatch(s)
		if d, ok := got[absURL(m[2])]; ok {
			return m[1] + d + `"`
		}
		return s
	})
	return inlineURLRe.ReplaceAllStringFunc(body, func(s string) string {
		m := inlineURLRe.FindStringSubmatch(s)
		if d, ok := got[absURL(m[1])]; ok {
			return "url(" + d + ")"
		}
		return s
	})
}

// imageType returns a safe image media type for data, or "" if it is not an
// image.
func imageType(declared string, data []byte) string {
	mt, _, _ := mime.ParseMediaType(declared)
	mt = strings.ToLower(mt)
	if !strings.HasPrefix(mt, "image/") || strings.ContainsAny(mt, ";,\"' ") {
		mt = http.DetectContentType(data)
		if i := strings.IndexByte(mt, ';'); i >= 0 {
			mt = mt[:i]
		}
	}
	if !strings.HasPrefix(mt, "image/") {
		return ""
	}
	return mt
}
