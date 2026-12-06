// Package mailsync keeps the local store in step with each mailbox's INBOX
// and spam folder: one long-lived IDLE connection per mailbox plus short
// polling connections for spam. It never changes anything on the server.
//
// The directory is internal/sync; the package is named mailsync so that the
// standard library's sync package can be used inside it without aliasing.
package mailsync

import (
	"context"
	"slices"

	"github.com/id070/haikuclient/internal/imapclient"
	"github.com/id070/haikuclient/internal/store"
)

// fetchChunk is the number of UIDs per FETCH of headers.
const fetchChunk = 100

// SyncFolder runs one reconcile pass of f on c (which must be logged in):
// EXAMINE, drop locally stored UIDs the server no longer has, fetch headers
// for missing UIDs among the newest keep, insert, trim to keep, and mark the
// folder bootstrapped. added holds the newly stored rows. A negative keep
// means no limit.
func SyncFolder(ctx context.Context, c *imapclient.Conn, st *store.Store, f store.Folder, keep int) (added []store.Message, removed bool, err error) {
	added, removed, _, err = syncFolder(ctx, c, st, f, keep)
	return added, removed, err
}

// syncFolder is SyncFolder that also reports whether this pass was the
// folder's initial load (never bootstrapped, or reset by a UIDVALIDITY change).
func syncFolder(ctx context.Context, c *imapclient.Conn, st *store.Store, f store.Folder, keep int) (added []store.Message, removed, initial bool, err error) {
	state, err := c.Select(ctx, f.Name)
	if err != nil {
		return nil, false, false, err
	}
	if state.UIDValidity != f.UIDValidity {
		old, err := st.FolderUIDs(f.ID)
		if err != nil {
			return nil, false, false, err
		}
		if err := st.ResetFolder(f.ID, state.UIDValidity); err != nil {
			return nil, false, false, err
		}
		removed = len(old) > 0
		f.UIDValidity, f.Bootstrapped = state.UIDValidity, false
	}
	initial = !f.Bootstrapped

	server, err := c.AllUIDs(ctx)
	if err != nil {
		return nil, removed, initial, err
	}
	local, err := st.FolderUIDs(f.ID)
	if err != nil {
		return nil, removed, initial, err
	}

	// server and local are both ascending.
	var gone []uint32
	for _, u := range local {
		if _, ok := slices.BinarySearch(server, u); !ok {
			gone = append(gone, u)
		}
	}
	if len(gone) > 0 {
		if err := st.DeleteUIDs(f.ID, gone); err != nil {
			return nil, removed, initial, err
		}
		removed = true
	}

	window := server
	if keep >= 0 && len(window) > keep {
		window = window[len(window)-keep:]
	}
	var want []uint32
	for _, u := range window {
		if _, ok := slices.BinarySearch(local, u); !ok {
			want = append(want, u)
		}
	}

	junk := f.Kind == "junk"
	var msgs []store.Message
	for chunk := range slices.Chunk(want, fetchChunk) {
		hs, err := c.FetchHeaders(ctx, chunk)
		if err != nil {
			return nil, removed, initial, err
		}
		for _, h := range hs {
			msgs = append(msgs, store.Message{
				UID: h.UID, FromName: h.FromName, FromAddr: h.FromAddr,
				Subject: h.Subject, Date: h.Date, Read: h.Seen, Junk: junk,
			})
		}
	}
	if len(msgs) > 0 {
		added, err = st.InsertMessages(f.ID, msgs)
		if err != nil {
			return nil, removed, initial, err
		}
	}
	if keep >= 0 {
		if err := st.TrimFolder(f.ID, keep); err != nil {
			return added, removed, initial, err
		}
	}
	if !f.Bootstrapped {
		if err := st.SetBootstrapped(f.ID); err != nil {
			return added, removed, initial, err
		}
	}
	return added, removed, initial, nil
}
