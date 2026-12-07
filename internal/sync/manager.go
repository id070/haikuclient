package mailsync

import (
	"context"
	"sync"
	"time"

	"github.com/id070/haikuclient/internal/imapclient"
	"github.com/id070/haikuclient/internal/secret"
	"github.com/id070/haikuclient/internal/store"
)

// Events receives sync notifications. Methods are called from syncer
// goroutines, possibly concurrently, and must not block for long.
type Events interface {
	// MessagesAdded reports newly stored messages. initial is true exactly
	// once per folder load (first sync, or after a UIDVALIDITY reset), and
	// then msgs may be empty.
	MessagesAdded(accountID int64, msgs []store.Message, initial bool)
	MessagesRemoved(accountID int64)
	AccountChanged(accountID int64) // status/error/unread changed
	// Checked reports that a check of the account just finished: the first
	// passes after connecting, every later INBOX (and, when due, spam) pass,
	// or a failed connection attempt.
	Checked(accountID int64)
}

// Options tunes the sync loop. Zero fields are replaced by DefaultOptions.
type Options struct {
	PollInbox, PollJunk, IdleRestart, BackoffMin, BackoffMax time.Duration
	MaxAuthFailures, Keep, MaxParallel                       int
	Dial                                                     func(ctx context.Context, cfg imapclient.Config) (*imapclient.Conn, error)
}

// DefaultOptions returns the production timings and limits.
func DefaultOptions() Options {
	return Options{
		PollInbox:       30 * time.Second,
		PollJunk:        60 * time.Second,
		IdleRestart:     25 * time.Minute,
		BackoffMin:      5 * time.Second,
		BackoffMax:      5 * time.Minute,
		MaxAuthFailures: 3,
		Keep:            200,
		MaxParallel:     8,
		Dial:            imapclient.Dial,
	}
}

func (o Options) withDefaults() Options {
	d := DefaultOptions()
	if o.PollInbox <= 0 {
		o.PollInbox = d.PollInbox
	}
	if o.PollJunk <= 0 {
		o.PollJunk = d.PollJunk
	}
	if o.IdleRestart <= 0 {
		o.IdleRestart = d.IdleRestart
	}
	if o.BackoffMin <= 0 {
		o.BackoffMin = d.BackoffMin
	}
	if o.BackoffMax < o.BackoffMin {
		o.BackoffMax = max(d.BackoffMax, o.BackoffMin)
	}
	if o.MaxAuthFailures <= 0 {
		o.MaxAuthFailures = d.MaxAuthFailures
	}
	if o.Keep <= 0 {
		o.Keep = d.Keep
	}
	if o.MaxParallel <= 0 {
		o.MaxParallel = d.MaxParallel
	}
	if o.Dial == nil {
		o.Dial = d.Dial
	}
	return o
}

// Manager runs one syncer goroutine per account.
type Manager struct {
	st  *store.Store
	box secret.Box
	ev  Events
	opt Options
	sem chan struct{} // bounds concurrent dial + first pass

	mu      sync.Mutex
	base    context.Context
	syncers map[int64]*syncer
	stopped bool
}

func NewManager(st *store.Store, box secret.Box, ev Events, opt Options) *Manager {
	opt = opt.withDefaults()
	return &Manager{
		st: st, box: box, ev: ev, opt: opt,
		sem:     make(chan struct{}, opt.MaxParallel),
		syncers: make(map[int64]*syncer),
	}
}

// Start starts a syncer for every stored account. Syncers stop when ctx ends
// or on Stop.
func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	m.base = ctx
	m.mu.Unlock()
	accts, err := m.st.ListAccounts()
	if err != nil {
		return
	}
	for _, a := range accts {
		m.Add(a.ID)
	}
}

// Add starts a syncer for the account unless one is already running.
func (m *Manager) Add(accountID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return
	}
	if s, ok := m.syncers[accountID]; ok {
		select {
		case <-s.done: // exited on its own (account deleted); replace it
		default:
			return
		}
	}
	base := m.base
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	s := &syncer{
		m: m, id: accountID, cancel: cancel,
		done:  make(chan struct{}),
		wake:  make(chan struct{}, 1),
		retry: make(chan struct{}, 1),
	}
	m.syncers[accountID] = s
	go s.run(ctx)
}

// Remove stops the account's syncer and waits for it to exit.
func (m *Manager) Remove(accountID int64) {
	m.mu.Lock()
	s := m.syncers[accountID]
	delete(m.syncers, accountID)
	m.mu.Unlock()
	if s != nil {
		s.stop()
	}
}

// Refresh makes every running (not paused) syncer sync INBOX and spam now.
func (m *Manager) Refresh() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.syncers {
		poke(s.wake)
	}
}

// RefreshAccount makes one account's syncer sync INBOX and spam now, or
// reconnect now if it is waiting out a backoff. A paused account stays paused.
func (m *Manager) RefreshAccount(accountID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.syncers[accountID]; s != nil {
		poke(s.wake)
	}
}

// Retry resumes a syncer paused after repeated authentication failures (one
// attempt; it pauses again if that fails) or cuts a reconnect backoff short.
func (m *Manager) Retry(accountID int64) {
	m.mu.Lock()
	s := m.syncers[accountID]
	m.mu.Unlock()
	if s != nil {
		poke(s.retry)
	}
}

// Reconnect restarts every running syncer, so that each opens a fresh
// connection (e.g. after the proxy changed). Backoffs are reset; accounts
// paused after authentication failures stay paused.
func (m *Manager) Reconnect() {
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return
	}
	all := m.syncers
	m.syncers = make(map[int64]*syncer)
	m.mu.Unlock()
	for _, s := range all {
		s.cancel()
	}
	for id, s := range all {
		<-s.done
		m.Add(id)
	}
}

// Stop stops all syncers and waits for them to exit. Add is a no-op afterwards.
func (m *Manager) Stop() {
	m.mu.Lock()
	m.stopped = true
	all := m.syncers
	m.syncers = make(map[int64]*syncer)
	m.mu.Unlock()
	for _, s := range all {
		s.cancel()
	}
	for _, s := range all {
		<-s.done
	}
}

func (m *Manager) acquire(ctx context.Context) bool {
	select {
	case m.sem <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (m *Manager) release() { <-m.sem }

// poke does a non-blocking send on a capacity-1 signal channel.
func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
