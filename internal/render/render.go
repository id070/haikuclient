// Package render parses raw RFC 5322 messages into a sanitized HTML body and
// an attachment list, and wraps the body for display in a sandboxed iframe.
package render

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-message"
	"github.com/emersion/go-message/charset"
	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-message/textproto"
	"golang.org/x/text/encoding/charmap"
)

type Attachment struct {
	Index       int
	Filename    string
	ContentType string
	Size        int64
}

type Rendered struct {
	Subject, FromName, FromAddr, To string
	Date                            time.Time
	Body                            string // sanitized HTML fragment
	HasRemoteImages                 bool
	Attachments                     []Attachment
}

// leaf is one non-multipart part with its decoded content.
type leaf struct {
	ctype    string // lower-case media type
	filename string
	charset  string
	cid      string
	attach   bool // Content-Disposition: attachment
	data     []byte
}

const maxDepth = 16

// Parse renders raw. It only fails when raw is empty; broken parts are skipped.
func Parse(raw []byte) (Rendered, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return Rendered{}, errors.New("render: empty message")
	}
	var r Rendered
	h, body, ok := readTop(raw)
	if !ok {
		// Not even parseable headers: show the raw text.
		r.Body = plainToHTML(toUTF8NoCharset(raw))
		return r, nil
	}
	fillHeaders(&r, h)
	leaves := walk(h, body, 0)
	bodies, atts := classify(leaves)
	var frags []string
	anyRemote := false
	for _, l := range bodies {
		text := decodeText(l)
		if l.ctype == "text/html" {
			text = substituteCID(text, leaves)
			s := sanitizeHTML(text)
			if hasRemote(s) {
				anyRemote = true
			}
			frags = append(frags, s)
		} else {
			frags = append(frags, plainToHTML(text))
		}
	}
	r.Body = strings.Join(frags, "\n")
	r.HasRemoteImages = anyRemote
	for i, l := range atts {
		r.Attachments = append(r.Attachments, Attachment{
			Index: i, Filename: attName(l, i), ContentType: l.ctype, Size: int64(len(l.data)),
		})
	}
	return r, nil
}

// ExtractAttachment returns the index-th attachment as listed by Parse.
func ExtractAttachment(raw []byte, index int) (string, []byte, error) {
	h, body, ok := readTop(raw)
	if !ok {
		return "", nil, errors.New("render: unparseable message")
	}
	_, atts := classify(walk(h, body, 0))
	if index < 0 || index >= len(atts) {
		return "", nil, fmt.Errorf("render: attachment %d not found", index)
	}
	l := atts[index]
	return attName(l, index), l.data, nil
}

func attName(l leaf, i int) string {
	if l.filename != "" {
		return l.filename
	}
	return fmt.Sprintf("attachment-%d", i+1)
}

func fillHeaders(r *Rendered, mh message.Header) {
	h := mail.Header{Header: mh}
	if s, err := h.Subject(); err == nil {
		r.Subject = s
	} else {
		r.Subject = mh.Get("Subject")
	}
	if d, err := h.Date(); err == nil {
		r.Date = d
	}
	if from, err := h.AddressList("From"); err == nil && len(from) > 0 {
		r.FromName, r.FromAddr = from[0].Name, from[0].Address
	} else {
		r.FromAddr = mh.Get("From")
	}
	if to, err := h.AddressList("To"); err == nil && len(to) > 0 {
		parts := make([]string, len(to))
		for i, a := range to {
			if a.Name != "" {
				parts[i] = a.Name + " <" + a.Address + ">"
			} else {
				parts[i] = a.Address
			}
		}
		r.To = strings.Join(parts, ", ")
	} else {
		r.To = mh.Get("To")
	}
}

func readTop(raw []byte) (message.Header, io.Reader, bool) {
	br := bufio.NewReader(bytes.NewReader(raw))
	th, err := textproto.ReadHeader(br)
	if err != nil {
		return message.Header{}, nil, false
	}
	return message.Header{Header: th}, br, true
}

// walk flattens the MIME tree. multipart/alternative keeps only the best
// branch. Parts are decoded by Content-Transfer-Encoding only; charset
// conversion is applied for body text parts in decodeText, so attachments
// stay byte-exact.
func walk(h message.Header, body io.Reader, depth int) []leaf {
	if depth > maxDepth {
		return nil
	}
	mt, params, err := h.ContentType()
	if err != nil || mt == "" {
		mt, params = "text/plain", nil
	}
	mt = strings.ToLower(mt)
	if strings.HasPrefix(mt, "multipart/") && params["boundary"] != "" {
		mr := multipart.NewReader(body, params["boundary"])
		var branches [][]leaf
		for {
			p, err := mr.NextRawPart()
			if err != nil {
				break
			}
			ph := message.Header{Header: textproto.Header{}}
			for k, vs := range p.Header {
				for _, v := range vs {
					ph.Add(k, v)
				}
			}
			branches = append(branches, walk(ph, p, depth+1))
		}
		if mt == "multipart/alternative" {
			return pickAlternative(branches)
		}
		var out []leaf
		for _, b := range branches {
			out = append(out, b...)
		}
		return out
	}
	// Strip charset so go-message does only transfer decoding.
	cs := params["charset"]
	if cs != "" {
		delete(params, "charset")
		h.SetContentType(mt, params)
	}
	e, _ := message.New(h, body) // unknown encoding: e still usable
	if e == nil {
		return nil
	}
	data, err := io.ReadAll(e.Body)
	if err != nil && len(data) == 0 {
		return nil // malformed part: skip
	}
	l := leaf{ctype: mt, data: data, charset: cs}
	disp, dparams, derr := h.ContentDisposition()
	if derr == nil {
		l.attach = strings.EqualFold(disp, "attachment")
		l.filename = dparams["filename"]
	}
	if l.filename == "" {
		l.filename = params["name"]
	}
	if cid := strings.TrimSpace(h.Get("Content-ID")); cid != "" {
		l.cid = strings.Trim(cid, "<> \t")
	}
	return []leaf{l}
}

func pickAlternative(branches [][]leaf) []leaf {
	best := -1
	rank := func(b []leaf) int {
		r := 0
		for _, l := range b {
			if l.ctype == "text/html" && !l.attach {
				return 3
			}
			if l.ctype == "text/plain" && !l.attach {
				r = 2
			}
		}
		if r == 0 && len(b) > 0 {
			r = 1
		}
		return r
	}
	bestRank := 0
	for i, b := range branches {
		if r := rank(b); r > 0 && r >= bestRank {
			best, bestRank = i, r
		}
	}
	if best < 0 {
		return nil
	}
	return branches[best]
}

// classify splits leaves into body text parts and attachments. If any HTML
// body exists, plain-text bodies are dropped (they are alternatives or
// duplicates of it). Inline resources referenced by cid are in neither list.
func classify(leaves []leaf) (bodies, atts []leaf) {
	var html, plain []leaf
	for _, l := range leaves {
		isText := l.ctype == "text/html" || l.ctype == "text/plain"
		switch {
		case isText && !l.attach && l.filename == "":
			if l.ctype == "text/html" {
				html = append(html, l)
			} else {
				plain = append(plain, l)
			}
		case l.cid != "" && strings.HasPrefix(l.ctype, "image/") && cidReferenced(leaves, l.cid):
			// inline image, embedded in body
		default:
			atts = append(atts, l)
		}
	}
	if len(html) > 0 {
		return html, atts
	}
	return plain, atts
}

var cidRe = regexp.MustCompile(`(?i)\bcid:([^"'\s)>]+)`)

func cidKey(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		s = u
	}
	return strings.ToLower(strings.Trim(s, "<> "))
}

func htmlBodies(leaves []leaf) []string {
	var out []string
	for _, l := range leaves {
		if l.ctype == "text/html" && !l.attach && l.filename == "" {
			out = append(out, decodeText(l))
		}
	}
	return out
}

func cidReferenced(leaves []leaf, cid string) bool {
	want := cidKey(cid)
	for _, h := range htmlBodies(leaves) {
		for _, m := range cidRe.FindAllStringSubmatch(h, -1) {
			if cidKey(m[1]) == want {
				return true
			}
		}
	}
	return false
}

func substituteCID(h string, leaves []leaf) string {
	byCID := map[string]leaf{}
	for _, l := range leaves {
		if l.cid != "" && strings.HasPrefix(l.ctype, "image/") {
			byCID[cidKey(l.cid)] = l
		}
	}
	return cidRe.ReplaceAllStringFunc(h, func(m string) string {
		l, ok := byCID[cidKey(m[4:])]
		if !ok {
			return m
		}
		return "data:" + l.ctype + ";base64," + base64.StdEncoding.EncodeToString(l.data)
	})
}

// decodeText returns UTF-8 text. go-message already converted known
// charsets; for bytes that remain invalid (missing/unknown charset) fall back
// to windows-1252.
func decodeText(l leaf) string {
	if l.charset != "" {
		if r, err := charset.Reader(l.charset, bytes.NewReader(l.data)); err == nil {
			if out, err := io.ReadAll(r); err == nil {
				return string(bytes.ToValidUTF8(out, []byte("\uFFFD")))
			}
		}
	}
	return toUTF8NoCharset(l.data)
}

func toUTF8NoCharset(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	if out, err := charmap.Windows1252.NewDecoder().Bytes(b); err == nil {
		return string(out)
	}
	return strings.ToValidUTF8(string(b), "�")
}

var urlRe = regexp.MustCompile(`https?://[^\s]+`)

// plainToHTML escapes text, links URLs, and wraps it for display.
func plainToHTML(text string) string {
	esc := html.EscapeString(text)
	esc = urlRe.ReplaceAllStringFunc(esc, func(u string) string {
		tail := ""
		for {
			trimmed := false
			for _, suf := range []string{"&gt;", "&#34;", "&#39;", "&lt;", ".", ",", ";", ":", "!", "?", ")", "]"} {
				if strings.HasSuffix(u, suf) && len(u) > len(suf) {
					u, tail = strings.TrimSuffix(u, suf), suf+tail
					trimmed = true
				}
			}
			if !trimmed {
				break
			}
		}
		return `<a href="` + u + `">` + u + `</a>` + tail
	})
	return `<div style="white-space:pre-wrap;font-family:Arial,sans-serif">` + esc + `</div>`
}
