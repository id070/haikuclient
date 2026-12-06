package mailsync

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/id070/haikuclient/internal/errtext"
	"github.com/id070/haikuclient/internal/imapclient"
	"github.com/id070/haikuclient/internal/store"
)

// syncer owns one account: a long-lived connection idling on INBOX, plus a
// short-lived connection per spam poll. All fields except the channels are
// used by its goroutine only.
type syncer struct {
	m      *Manager
	id     int64
	cancel context.CancelFunc
	done   chan struct{} // closed when run returns
	wake   chan struct{} // Refresh: sync now
	retry  chan struct{} // Retry: resume after auth pause

	backoff time.Duration // current reconnect delay; 0 = none yet
	forced  bool          // one attempt allowed despite the auth pause
}

func (s *syncer) stop() {
	s.cancel()
	<-s.done
}

func (s *syncer) run(ctx context.Context) {
	defer close(s.done)
	opt := s.m.opt
	for ctx.Err() == nil {
		acct, err := s.m.st.GetAccount(s.id)
		if errors.Is(err, store.ErrNotFound) {
			return // account deleted
		}
		if err != nil {
			if !s.sleep(ctx) {
				return
			}
			continue
		}
		if acct.AuthFailures >= opt.MaxAuthFailures && !s.forced {
			select {
			case <-ctx.Done():
				return
			case <-s.retry:
				s.forced, s.backoff = true, 0
				continue
			}
		}
		s.forced = false

		err = s.session(ctx, acct)
		if ctx.Err() != nil {
			return // Remove/Stop: not an account error
		}
		if !errors.Is(err, errRecorded) {
			s.recordError(err)
		}
		s.m.ev.Checked(s.id)
		if !s.sleep(ctx) {
			return
		}
	}
}

// errRecorded ends a session whose error recordError has already stored.
var errRecorded = errors.New("mailsync: error already recorded")

// recordError stores err as the account's last error and returns the
// resulting auth-failure count. Only authentication failures count toward
// the auth pause.
func (s *syncer) recordError(err error) int {
	acct, gerr := s.m.st.GetAccount(s.id)
	if gerr != nil {
		return 0
	}
	failures := acct.AuthFailures
	var ie *imapclient.Error
	if errors.As(err, &ie) && ie.Kind == imapclient.KindAuth {
		failures++
	}
	txt := errtext.Describe(err, acct.ProviderID)
	if s.m.st.SetAccountError(s.id, failures, txt.Short, txt.Full) == nil {
		s.m.ev.AccountChanged(s.id)
	}
	return failures
}

// sleep waits for the next backoff step (BackoffMin doubling to BackoffMax).
// Refresh or Retry cut it short. It returns false when ctx ends.
func (s *syncer) sleep(ctx context.Context) bool {
	opt := s.m.opt
	if s.backoff == 0 {
		s.backoff = opt.BackoffMin
	} else {
		s.backoff = min(s.backoff*2, opt.BackoffMax)
	}
	t := time.NewTimer(s.backoff)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
	case <-s.wake:
	case <-s.retry:
		s.forced = true
	}
	return true
}

// session connects, runs the first passes and then the IDLE/poll loop until
// an error or ctx end. It always returns a non-nil error.
func (s *syncer) session(ctx context.Context, acct store.Account) error {
	m, opt := s.m, s.m.opt
	pw, err := m.box.Open(acct.PasswordSealed)
	if err != nil {
		return fmt.Errorf("mailsync: open password: %w", err)
	}
	cfg := imapclient.Config{Server: acct.Server, Password: string(pw)}

	if !m.acquire(ctx) {
		return ctx.Err()
	}
	held := true
	release := func() {
		if held {
			held = false
			m.release()
		}
	}
	defer release()

	c, err := opt.Dial(ctx, cfg)
	if err != nil {
		return err
	}
	defer c.Close()
	// Close aborts a blocked call (e.g. DONE on a dead link) as soon as the
	// syncer is stopped, so Remove/Stop return promptly.
	defer context.AfterFunc(ctx, func() { c.Close() })()

	select { // a Retry that arrived while not paused is moot now
	case <-s.retry:
	default:
	}
	if acct.AuthFailures != 0 || acct.LastErrorShort != "" || acct.LastErrorFull != "" {
		if err := m.st.SetAccountError(s.id, 0, "", ""); err != nil {
			return err
		}
		m.ev.AccountChanged(s.id)
	}

	folders, err := c.FindFolders(ctx)
	if err != nil {
		return err
	}
	if err := s.pass(ctx, c, "inbox", folders.Inbox); err != nil {
		return err
	}
	hasJunk := folders.Junk != ""
	if hasJunk {
		if err := s.pass(ctx, c, "junk", folders.Junk); err != nil {
			return err
		}
		// Reselect INBOX for IDLE and pick up mail that arrived meanwhile.
		if err := s.pass(ctx, c, "inbox", folders.Inbox); err != nil {
			return err
		}
	}
	release()
	s.backoff = 0
	m.ev.Checked(s.id)
	nextJunk := time.Now().Add(opt.PollJunk)
	junkFailed := false // an error from a spam poll is on the account

	for {
		wait := opt.PollInbox
		if c.SupportsIdle() {
			wait = opt.IdleRestart
		}
		if hasJunk {
			wait = min(wait, time.Until(nextJunk))
		}
		refresh, err := s.wait(ctx, c, wait)
		if err != nil {
			return err
		}
		if err := s.pass(ctx, c, "inbox", folders.Inbox); err != nil {
			return err
		}
		if hasJunk && (refresh || !time.Now().Before(nextJunk)) {
			err := s.junkPass(ctx, cfg, folders.Junk)
			nextJunk = time.Now().Add(opt.PollJunk)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// A failing spam poll (connection limit, vanished folder)
				// must not take INBOX down: record it, keep idling and try
				// again at the next poll. Only an auth pause ends the session.
				if s.recordError(err) >= opt.MaxAuthFailures {
					return errRecorded
				}
				junkFailed = true
			} else if junkFailed {
				junkFailed = false
				if err := m.st.SetAccountError(s.id, 0, "", ""); err != nil {
					return err
				}
				m.ev.AccountChanged(s.id)
			}
		}
		m.ev.Checked(s.id)
	}
}

// wait blocks on the selected INBOX for up to d: IDLE if supported, else a
// plain sleep. refresh is true when Refresh woke it.
func (s *syncer) wait(ctx context.Context, c *imapclient.Conn, d time.Duration) (refresh bool, err error) {
	if d <= 0 {
		return false, ctx.Err()
	}
	if !c.SupportsIdle() {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-t.C:
			return false, nil
		case <-s.wake:
			return true, nil
		}
	}

	select { // a pending Refresh needs no IDLE round trip
	case <-s.wake:
		return true, nil
	default:
	}
	ictx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop, exited := make(chan struct{}), make(chan struct{})
	var woke bool
	go func() {
		defer close(exited)
		select {
		case <-s.wake:
			woke = true
			cancel()
		case <-stop:
		}
	}()
	_, err = c.Idle(ictx, d)
	close(stop)
	<-exited
	if err != nil {
		if woke && ctx.Err() == nil && errors.Is(err, context.Canceled) {
			return true, nil // interrupted by Refresh; the connection is still usable
		}
		return false, err
	}
	return woke, nil
}

// junkPass syncs the spam folder over its own short connection, so it never
// disturbs the IDLE connection.
func (s *syncer) junkPass(ctx context.Context, cfg imapclient.Config, name string) error {
	c, err := s.m.opt.Dial(ctx, cfg)
	if err != nil {
		return err
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	return s.pass(ctx, c, "junk", name)
}

// pass syncs one folder and emits the matching events.
func (s *syncer) pass(ctx context.Context, c *imapclient.Conn, kind, name string) error {
	m := s.m
	f, err := m.st.EnsureFolder(s.id, kind, name)
	if err != nil {
		return err
	}
	added, removed, initial, err := syncFolder(ctx, c, m.st, f, m.opt.Keep)
	if len(added) > 0 || (initial && err == nil) {
		m.ev.MessagesAdded(s.id, added, initial)
	}
	if removed {
		m.ev.MessagesRemoved(s.id)
	}
	if len(added) > 0 || removed {
		m.ev.AccountChanged(s.id)
	}
	return err
}
