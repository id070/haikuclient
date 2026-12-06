package render

import (
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

var policy = newPolicy()

func newPolicy() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowStyling()
	p.AllowAttrs("style").Globally()
	p.AllowAttrs("width", "height", "align", "valign", "bgcolor", "border", "cellpadding", "cellspacing").
		OnElements("table", "thead", "tbody", "tfoot", "tr", "td", "th", "img", "div", "p", "hr")
	p.AllowURLSchemes("http", "https", "mailto", "data", "cid")
	p.AllowDataURIImages()
	// AllowUnsafe is required for <style> content to survive; the only
	// element that can carry raw text is <style>, and cleanStyleBlocks below
	// scrubs it. script/iframe/object/embed/form are not in the allow list.
	p.AllowUnsafe(true)
	p.AllowElements("style")
	return p
}

var (
	styleSelfCloseRe = regexp.MustCompile(`(?i)<style\b[^>]*/\s*>`)
	styleBlockRe     = regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)(</style\s*>|\z)`)
	cssBadRe         = regexp.MustCompile(`(?i)@import|expression\s*\(|javascript\s*:|vbscript\s*:|behaviou?r\s*:|-moz-binding`)
)

// sanitizeHTML returns a safe HTML fragment. <style> blocks are kept only if
// properly closed, free of markup and of @import/script-ish constructs;
// anything else (unterminated, self-closing, suspicious) is dropped.
func sanitizeHTML(in string) string {
	out := policy.Sanitize(in)
	out = styleSelfCloseRe.ReplaceAllString(out, "")
	return styleBlockRe.ReplaceAllStringFunc(out, func(block string) string {
		m := styleBlockRe.FindStringSubmatch(block)
		css := m[1]
		if m[2] == "" || strings.Contains(css, "<") || cssBadRe.MatchString(css) {
			return ""
		}
		return "<style>" + css + "</style>"
	})
}

var (
	remoteImgRe = regexp.MustCompile(`(?i)<img\b[^>]*?\ssrc="\s*(?:https?:)?//`)
	remoteURLRe = regexp.MustCompile(`(?i)url\(\s*(?:&#39;|&#34;|&quot;|['"])?\s*(?:https?:)?//`)
)

// hasRemote reports whether sanitized html refers to remote images.
func hasRemote(sanitized string) bool {
	return remoteImgRe.MatchString(sanitized) || remoteURLRe.MatchString(sanitized)
}
