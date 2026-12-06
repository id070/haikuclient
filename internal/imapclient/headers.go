package imapclient

import (
	"mime"
	"sort"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
)

// wordDecoder decodes RFC 2047 encoded words in subjects and display names,
// covering ISO-8859-*, Windows-125x, KOI8-R and the rest of go-message's
// charset table, not just the UTF-8/ISO-8859-1/US-ASCII that mime knows.
var wordDecoder = &mime.WordDecoder{CharsetReader: charset.Reader}

// Header is the list-view summary of one message.
type Header struct {
	UID      uint32
	FromName string
	FromAddr string
	Subject  string
	Date     time.Time
	Seen     bool
}

// headerFrom converts a FETCH result. Date is the Date header, or
// INTERNALDATE when the header is missing or unparsable.
func headerFrom(m *imapclient.FetchMessageBuffer) Header {
	h := Header{UID: uint32(m.UID), Date: m.InternalDate}
	for _, f := range m.Flags {
		if f == imap.FlagSeen {
			h.Seen = true
		}
	}
	if env := m.Envelope; env != nil {
		h.Subject = env.Subject
		if !env.Date.IsZero() {
			h.Date = env.Date
		}
		from := env.From
		if len(from) == 0 {
			from = env.Sender
		}
		if len(from) > 0 {
			h.FromName = from[0].Name
			h.FromAddr = from[0].Addr()
		}
	}
	return h
}

// headersFrom converts FETCH results, keeping only messages whose UID was
// requested: unsolicited FETCH responses (e.g. flag changes on other
// messages) can be collected alongside and must not become headers.
func headersFrom(msgs []*imapclient.FetchMessageBuffer, want []uint32) []Header {
	wanted := make(map[uint32]bool, len(want))
	for _, u := range want {
		wanted[u] = true
	}
	out := make([]Header, 0, len(msgs))
	seen := make(map[uint32]bool, len(msgs))
	for _, m := range msgs {
		uid := uint32(m.UID)
		if !wanted[uid] || seen[uid] || m.Envelope == nil {
			continue
		}
		seen[uid] = true
		out = append(out, headerFrom(m))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UID < out[j].UID })
	return out
}
