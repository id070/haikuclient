// Package batch parses pasted "email:password" lists.
package batch

import (
	"strings"

	"github.com/id070/haikuclient/internal/autoconfig"
)

type LineStatus string

const (
	LineOK          LineStatus = ""
	LineInvalid     LineStatus = "invalid"
	LineDupInList   LineStatus = "dup_list"
	LineDupExisting LineStatus = "dup_existing"
)

type Line struct {
	N               int // 1-based source line
	Raw             string
	Email, Password string
	Status          LineStatus
}

// Parse splits text into lines; blank lines are skipped. The separator is
// whichever of ':' ';' '\t' occurs first; the password is everything after it.
func Parse(text string, existing []string) []Line {
	text = strings.TrimPrefix(text, "\xef\xbb\xbf")
	have := make(map[string]bool, len(existing))
	for _, e := range existing {
		have[strings.ToLower(strings.TrimSpace(e))] = true
	}
	seen := map[string]bool{}
	var out []Line
	for i, raw := range strings.Split(text, "\n") {
		raw = strings.TrimRight(raw, "\r")
		if strings.TrimSpace(raw) == "" {
			continue
		}
		l := Line{N: i + 1, Raw: raw, Status: LineInvalid}
		if idx := strings.IndexAny(raw, ":;\t"); idx >= 0 {
			email := strings.ToLower(strings.TrimSpace(raw[:idx]))
			pw := strings.TrimSpace(raw[idx+1:])
			if _, _, err := autoconfig.SplitEmail(email); err == nil && pw != "" && !strings.ContainsAny(email, " \t") {
				l.Email, l.Password, l.Status = email, pw, LineOK
				switch {
				case have[email]:
					l.Status = LineDupExisting
				case seen[email]:
					l.Status = LineDupInList
				}
				seen[email] = true
			}
		}
		out = append(out, l)
	}
	return out
}
