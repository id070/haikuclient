package render

import "strings"

const docTemplate = `<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:{{REMOTE}}; font-src data:">
<base target="_blank"><style>body{margin:0;padding:16px;background:#fff;color:#111;font-family:Arial,sans-serif}img{max-width:100%;height:auto}</style>
</head><body>{{BODY}}</body></html>`

// Document wraps r.Body into a full HTML document for <iframe srcdoc>.
func Document(r Rendered, allowRemote bool) string {
	remote := ""
	if allowRemote {
		remote = " https: http:"
	}
	// Replace BODY last so body text containing "{{REMOTE}}" is untouched.
	s := strings.Replace(docTemplate, "{{REMOTE}}", remote, 1)
	return strings.Replace(s, "{{BODY}}", r.Body, 1)
}
