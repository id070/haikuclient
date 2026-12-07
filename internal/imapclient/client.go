// Package imapclient is haikuclient's read-only IMAP access layer.
//
// It only ever connects with implicit TLS or STARTTLS, opens folders with
// EXAMINE and reads bodies with BODY.PEEK[]: nothing in this package changes
// server state (no STORE, EXPUNGE, MOVE or APPEND).
package imapclient

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/id070/haikuclient/internal/autoconfig"
)

// DefaultTimeout applies when Config.Timeout is zero.
const DefaultTimeout = 20 * time.Second

// logoutTimeout bounds the polite LOGOUT sent by Close.
const logoutTimeout = time.Second

// Config describes one IMAP login.
type Config struct {
	Server   autoconfig.Server
	Password string
	// Timeout bounds Dial as a whole and every later command except FetchRaw
	// (bounded by ctx and the library's per-read timeouts) and the waiting
	// part of Idle. Zero means DefaultTimeout.
	Timeout time.Duration
	// TLSConfig is cloned; nil means system roots with ServerName = Server.Host.
	// InsecureSkipVerify is for tests only.
	TLSConfig *tls.Config
	// Dial opens the TCP connection (e.g. through a proxy); nil means a
	// direct net.Dialer.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Conn is a logged-in IMAP connection.
//
// A Conn must be used by one goroutine at a time. The only exception is
// Close, which may be called from another goroutine to abort a blocked call;
// the aborted call then returns an error.
//
// When a ctx passed to a method ends (or the command exceeds Config.Timeout)
// while the command is in flight, the socket is closed and the Conn is no
// longer usable; Idle is the exception and stops IDLE cleanly on ctx end.
type Conn struct {
	cl      *imapclient.Client
	raw     net.Conn
	timeout time.Duration
	idle    bool

	events chan struct{} // unsolicited EXISTS/EXPUNGE, capacity 1
	busy   atomic.Int32
	closed atomic.Bool
}

// Dial connects, negotiates TLS and logs in. Every error is an *Error.
func Dial(ctx context.Context, cfg Config) (*Conn, error) {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	s := cfg.Server
	if s.Security != autoconfig.SecurityTLS && s.Security != autoconfig.SecurityStartTLS {
		return nil, &Error{KindProtocol, fmt.Errorf("imapclient: security %q not allowed, only tls or starttls", s.Security)}
	}
	if err := ctx.Err(); err != nil {
		return nil, ctxError(err)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dial := cfg.Dial
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	raw, err := dial(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if err != nil {
		return nil, classify(err, ctx.Err(), phaseConnect)
	}
	// Closing the socket is the only way to interrupt the library's blocking
	// calls, so the deadline/cancellation is enforced by this watchdog.
	stop := context.AfterFunc(ctx, func() { raw.Close() })

	c := &Conn{raw: raw, timeout: timeout, events: make(chan struct{}, 1)}
	p, err := c.setup(ctx, cfg)
	fired := !stop()
	if err == nil && fired {
		err = ctx.Err()
	}
	if err != nil {
		if c.cl != nil {
			c.cl.Close()
		}
		raw.Close()
		var ctxErr error
		if fired {
			ctxErr = ctx.Err()
		}
		return nil, classify(err, ctxErr, p)
	}
	return c, nil
}

// setup runs TLS, greeting, LOGIN and CAPABILITY; it reports the phase that failed.
func (c *Conn) setup(ctx context.Context, cfg Config) (phase, error) {
	s := cfg.Server
	tlsCfg := &tls.Config{}
	if cfg.TLSConfig != nil {
		tlsCfg = cfg.TLSConfig.Clone()
	}
	if tlsCfg.ServerName == "" {
		tlsCfg.ServerName = s.Host
	}
	opts := &imapclient.Options{
		TLSConfig:   tlsCfg,
		WordDecoder: wordDecoder,
		UnilateralDataHandler: &imapclient.UnilateralDataHandler{
			Expunge: func(uint32) { c.signal() },
			Mailbox: func(d *imapclient.UnilateralDataMailbox) {
				if d.NumMessages != nil {
					c.signal()
				}
			},
		},
	}

	if s.Security == autoconfig.SecurityTLS {
		if tlsCfg.NextProtos == nil {
			tlsCfg.NextProtos = []string{"imap"}
		}
		tc := tls.Client(c.raw, tlsCfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			return phaseTLS, err
		}
		c.cl = imapclient.New(tc, opts)
	} else {
		cl, err := imapclient.NewStartTLS(c.raw, opts)
		if err != nil {
			return phaseStartTLS, err
		}
		c.cl = cl
	}

	if err := c.cl.WaitGreeting(); err != nil {
		return phaseLogin, err
	}
	if err := c.cl.Login(s.Username, cfg.Password).Wait(); err != nil {
		return phaseLogin, err
	}
	caps := c.cl.Caps()
	if caps == nil {
		return phaseCommand, errors.New("imapclient: no CAPABILITY response")
	}
	c.idle = caps.Has(imap.CapIdle)
	return phaseCommand, nil
}

func (c *Conn) signal() {
	select {
	case c.events <- struct{}{}:
	default:
	}
}

func (c *Conn) drainEvents() {
	select {
	case <-c.events:
	default:
	}
}

// do runs f with a watchdog that closes the socket when ctx ends or timeout
// (if > 0) elapses. Errors come back as *Error.
func (c *Conn) do(ctx context.Context, timeout time.Duration, f func() error) error {
	if err := ctx.Err(); err != nil {
		return ctxError(err)
	}
	if c.closed.Load() {
		return &Error{KindNetwork, net.ErrClosed}
	}
	return c.run(ctx, timeout, f)
}

// run is do without the closed check; Close uses it for LOGOUT.
func (c *Conn) run(ctx context.Context, timeout time.Duration, f func() error) error {
	select {
	case <-c.cl.Closed():
		return &Error{KindNetwork, errors.New("imapclient: connection closed by server")}
	default:
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	c.busy.Add(1)
	defer c.busy.Add(-1)
	stop := context.AfterFunc(ctx, func() { c.raw.Close() })
	err := f()
	if !stop() {
		// The socket was closed under f; report the cause, not the EOF.
		return ctxError(ctx.Err())
	}
	return classify(err, nil, phaseCommand)
}

// Close logs out (best effort, only if no call is in flight) and closes the
// connection. It is safe to call more than once.
func (c *Conn) Close() error {
	if c.closed.Swap(true) {
		return nil
	}
	if c.busy.Load() == 0 {
		_ = c.run(context.Background(), logoutTimeout, func() error { return c.cl.Logout().Wait() })
	}
	c.cl.Close()
	return nil
}

// SupportsIdle reports whether the server advertised IDLE after login.
func (c *Conn) SupportsIdle() bool { return c.idle }

// Folders holds the mailbox names to sync. Junk is "" if none was found.
type Folders struct{ Inbox, Junk string }

// junkNames is the fallback when no mailbox carries \Junk, in priority order.
var junkNames = []string{"Spam", "Junk", "Spamverdacht", "Unbekannt", "INBOX.Spam", "INBOX.Junk"}

// FindFolders lists all mailboxes and picks INBOX and the spam folder: the
// first one with the \Junk special-use attribute, else the first name match
// (case-insensitive) from junkNames.
func (c *Conn) FindFolders(ctx context.Context) (Folders, error) {
	var list []*imap.ListData
	err := c.do(ctx, c.timeout, func() error {
		var opts *imap.ListOptions
		if caps := c.cl.Caps(); caps.Has(imap.CapSpecialUse) &&
			(caps.Has(imap.CapListExtended) || caps.Has(imap.CapIMAP4rev2)) {
			opts = &imap.ListOptions{ReturnSpecialUse: true}
		}
		var err error
		list, err = c.cl.List("", "*", opts).Collect()
		return err
	})
	if err != nil {
		return Folders{}, err
	}
	return pickFolders(list), nil
}

func pickFolders(list []*imap.ListData) Folders {
	f := Folders{Inbox: "INBOX"}
	selectable := list[:0:0]
	for _, d := range list {
		if slices.Contains(d.Attrs, imap.MailboxAttrNoSelect) || slices.Contains(d.Attrs, imap.MailboxAttrNonExistent) {
			continue
		}
		selectable = append(selectable, d)
		if strings.EqualFold(d.Mailbox, "INBOX") {
			f.Inbox = d.Mailbox
		}
	}
	for _, d := range selectable {
		if slices.Contains(d.Attrs, imap.MailboxAttrJunk) {
			f.Junk = d.Mailbox
			return f
		}
	}
	for _, name := range junkNames {
		for _, d := range selectable {
			if strings.EqualFold(d.Mailbox, name) {
				f.Junk = d.Mailbox
				return f
			}
		}
	}
	return f
}

// FolderState is the EXAMINE result needed for UID bookkeeping.
type FolderState struct{ UIDValidity, UIDNext, Messages uint32 }

// Select opens name read-only (EXAMINE).
func (c *Conn) Select(ctx context.Context, name string) (FolderState, error) {
	var data *imap.SelectData
	err := c.do(ctx, c.timeout, func() error {
		c.drainEvents() // pending EXISTS/EXPUNGE belonged to the previous folder
		var err error
		data, err = c.cl.Select(name, &imap.SelectOptions{ReadOnly: true}).Wait()
		return err
	})
	if err != nil {
		return FolderState{}, err
	}
	return FolderState{UIDValidity: data.UIDValidity, UIDNext: uint32(data.UIDNext), Messages: data.NumMessages}, nil
}

// AllUIDs returns every UID of the selected folder in ascending order (UID SEARCH ALL).
func (c *Conn) AllUIDs(ctx context.Context) ([]uint32, error) {
	var data *imap.SearchData
	err := c.do(ctx, c.timeout, func() error {
		var err error
		data, err = c.cl.UIDSearch(&imap.SearchCriteria{}, nil).Wait()
		return err
	})
	if err != nil {
		return nil, err
	}
	all := data.AllUIDs()
	out := make([]uint32, len(all))
	for i, u := range all {
		out[i] = uint32(u)
	}
	slices.Sort(out)
	return out, nil
}

// FetchHeaders fetches ENVELOPE, FLAGS and INTERNALDATE for uids in the
// selected folder, sorted by UID. UIDs that no longer exist are skipped.
// An empty uids returns nil, nil without a round trip.
func (c *Conn) FetchHeaders(ctx context.Context, uids []uint32) ([]Header, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	set := uidSet(uids)
	var msgs []*imapclient.FetchMessageBuffer
	err := c.do(ctx, c.timeout, func() error {
		var err error
		msgs, err = c.cl.Fetch(set, &imap.FetchOptions{
			UID: true, Envelope: true, Flags: true, InternalDate: true,
		}).Collect()
		return err
	})
	if err != nil {
		return nil, err
	}
	return headersFrom(msgs, uids), nil
}

// FetchRaw returns the full RFC 822 message via BODY.PEEK[] (does not set
// \Seen). A missing UID yields an *Error wrapping ErrNoMessage.
func (c *Conn) FetchRaw(ctx context.Context, uid uint32) ([]byte, error) {
	section := &imap.FetchItemBodySection{Peek: true}
	var msgs []*imapclient.FetchMessageBuffer
	err := c.do(ctx, 0, func() error {
		var err error
		msgs, err = c.cl.Fetch(uidSet([]uint32{uid}), &imap.FetchOptions{
			UID: true, BodySection: []*imap.FetchItemBodySection{section},
		}).Collect()
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, m := range msgs {
		if uint32(m.UID) != uid {
			continue
		}
		if b := m.FindBodySection(section); b != nil {
			return b, nil
		}
	}
	return nil, &Error{KindProtocol, fmt.Errorf("uid %d: %w", uid, ErrNoMessage)}
}

// Idle runs IDLE on the selected folder for at most maxWait. It returns
// changed=true as soon as the server reports EXISTS or EXPUNGE (including
// ones that arrived unsolicited since the last Select), and false when
// maxWait elapses. If ctx ends first it returns false and an *Error wrapping
// ctx.Err(). In all these cases IDLE is ended with DONE and its tagged
// response awaited, so the Conn stays usable. Any other error means the
// connection is broken.
func (c *Conn) Idle(ctx context.Context, maxWait time.Duration) (changed bool, err error) {
	if !c.idle {
		return false, &Error{KindProtocol, errors.New("imapclient: server does not support IDLE")}
	}
	if err := ctx.Err(); err != nil {
		return false, ctxError(err)
	}
	select {
	case <-c.events:
		return true, nil
	default:
	}

	// Starting IDLE ignores ctx (still bounded by the timeout): a ctx ending
	// mid-start would close the socket. The select below notices it at once
	// and ends IDLE cleanly.
	var cmd *imapclient.IdleCommand
	if err := c.do(context.WithoutCancel(ctx), c.timeout, func() error {
		var err error
		cmd, err = c.cl.Idle()
		return err
	}); err != nil {
		return false, err
	}

	c.busy.Add(1)
	timer := time.NewTimer(maxWait)
	var ctxErr error
	select {
	case <-c.events:
		changed = true
	case <-timer.C:
	case <-ctx.Done():
		ctxErr = ctx.Err()
	case <-c.cl.Closed():
	}
	timer.Stop()

	// End IDLE regardless of ctx: DONE + wait for the tagged OK. busy stays
	// raised until then so a concurrent Close never sends LOGOUT mid-IDLE.
	err = c.do(context.Background(), c.timeout, func() error {
		if err := cmd.Close(); err != nil {
			return err
		}
		return cmd.Wait()
	})
	c.busy.Add(-1)
	if err != nil {
		return false, err
	}
	if ctxErr != nil {
		return false, ctxError(ctxErr)
	}
	return changed, nil
}

func uidSet(uids []uint32) imap.UIDSet {
	l := make([]imap.UID, len(uids))
	for i, u := range uids {
		l[i] = imap.UID(u)
	}
	return imap.UIDSetNum(l...)
}
