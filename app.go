package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/id070/haikuclient/internal/autoconfig"
	"github.com/id070/haikuclient/internal/batch"
	"github.com/id070/haikuclient/internal/errtext"
	"github.com/id070/haikuclient/internal/imapclient"
	"github.com/id070/haikuclient/internal/netproxy"
	"github.com/id070/haikuclient/internal/render"
	"github.com/id070/haikuclient/internal/secret"
	"github.com/id070/haikuclient/internal/store"
	mailsync "github.com/id070/haikuclient/internal/sync"
)

// DTOs bound to the frontend. Field names are used as-is in models.ts.

type AccountDTO struct {
	ID                int64
	Email, Initials   string
	Color             string
	Unread            int
	ErrShort, ErrFull string
	Paused            bool
}

type MessageDTO struct {
	ID, AccountID                 int64
	AccountEmail, Initials, Color string
	FromName, FromAddr, Subject   string
	Date                          string // RFC3339, UTC
	Read, Junk                    bool
}

type AttachmentDTO struct {
	Index    int
	Filename string
	Size     int64
}

type MessageView struct {
	ID                                    int64
	Subject, FromName, FromAddr, To, Date string
	AccountEmail                          string
	Doc                                   string
	HasRemoteImages, ImagesShown          bool
	Attachments                           []AttachmentDTO
}

type CheckRow struct {
	Line    int
	Email   string
	Status  string // "checking" | "ok" | "warn" | "error"
	Server  string // "host:port"
	Message string
	Count   int
	Token   string
}

type ManualServer struct {
	Host     string
	Port     int
	Security string
	Username string
}

const (
	listLimit     = 500
	tokenTTL      = 10 * time.Minute
	checkTimeout  = 90 * time.Second
	fetchTimeout  = 60 * time.Second
	batchParallel = 8
	msgLoadFailed = "Не удалось загрузить письмо"
	msgNotReady   = "Хранилище недоступно"
	msgNoServer   = "Укажите сервер"
	msgInternal   = "Внутренняя ошибка. Подробности в журнале"
	msgSaveFailed = "Не удалось сохранить файл"
	msgBadURL     = "Ссылка не поддерживается"
	msgNeedInput  = "Введите адрес и пароль"
)

var maxAuthFailures = mailsync.DefaultOptions().MaxAuthFailures

var palette = [...]string{"#7FA2FF", "#F0B357", "#5FD0B8", "#C9A2FF", "#FF9DB8", "#9BD46A", "#6FD3F0", "#F2A07B"}

// detector and manager are the seams tests replace.
type detector interface {
	Detect(ctx context.Context, email string) (autoconfig.Result, error)
}

type manager interface {
	Add(accountID int64)
	Reconnect()
	Remove(accountID int64)
	Refresh()
	RefreshAccount(accountID int64)
	Retry(accountID int64)
}

type pendingAccount struct {
	email      string
	sealed     []byte
	server     autoconfig.Server
	providerID string
	expires    time.Time
}

// App is bound to the frontend. Only its exported methods are callable from JS.
type App struct {
	st  *store.Store
	box secret.Box
	det detector
	mgr manager

	// proxy routes every connection the app opens; http uses it too.
	proxy *netproxy.Switch
	http  *http.Client

	dial       func(ctx context.Context, cfg imapclient.Config) (*imapclient.Conn, error)
	now        func() time.Time
	testProxy  func(ctx context.Context, cfg netproxy.Config) error
	saveDialog func(defaultName string) (string, error)
	openURL    func(u string)

	mu      sync.Mutex
	ctx     context.Context
	emit    func(name string, data ...any)
	pending map[string]pendingAccount

	// production only (set in startup)
	sync    *mailsync.Manager
	logFile *rotatingFile
}

// NewApp returns an App whose dependencies are created in startup.
func NewApp() *App { return newApp(nil, nil, nil, nil) }

func newApp(st *store.Store, box secret.Box, det detector, mgr manager) *App {
	sw := &netproxy.Switch{}
	return &App{
		st: st, box: box, det: det, mgr: mgr,
		proxy:      sw,
		http:       &http.Client{Transport: newHTTPTransport(sw), Timeout: imageTimeout},
		dial:       imapclient.Dial,
		now:        time.Now,
		testProxy:  defaultTestProxy,
		saveDialog: func(string) (string, error) { return "", errors.New("no window") },
		openURL:    func(string) {},
		emit:       func(string, ...any) {},
		pending:    make(map[string]pendingAccount),
	}
}

// startup opens the store and log in %APPDATA%\haikuclient and starts syncing.
func (a *App) startup(ctx context.Context) {
	dir, err := dataDir()
	if err != nil {
		slog.Error("data dir", "err", err)
		return
	}
	// Logging is non-essential: without the file, slog keeps writing to stderr.
	if lf, err := openRotating(filepath.Join(dir, "haikuclient.log"), 5<<20); err == nil {
		a.logFile = lf
		slog.SetDefault(slog.New(slog.NewTextHandler(lf, nil)))
	} else {
		slog.Error("open log", "err", err)
	}
	slog.Info("startup")
	st, err := store.Open(filepath.Join(dir, "haikuclient.db"))
	if err != nil {
		slog.Error("open store", "err", err)
		return
	}
	box := secret.New()
	a.mu.Lock()
	a.st, a.box = st, box
	a.mu.Unlock()
	// Before anything connects: a saved proxy must be in place first.
	a.loadProxy()
	opt := mailsync.DefaultOptions()
	opt.Dial = func(ctx context.Context, cfg imapclient.Config) (*imapclient.Conn, error) {
		cfg.Dial = a.proxy.DialContext
		return imapclient.Dial(ctx, cfg)
	}
	m := mailsync.NewManager(st, box, syncEvents{a}, opt)

	a.mu.Lock()
	a.det, a.mgr, a.sync = newDetector(st, a.proxy, a.http.Transport), m, m
	a.ctx = ctx
	a.saveDialog = func(name string) (string, error) {
		return runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{DefaultFilename: name})
	}
	a.openURL = func(u string) { runtime.BrowserOpenURL(ctx, u) }
	a.emit = func(name string, data ...any) { runtime.EventsEmit(ctx, name, data...) }
	a.mu.Unlock()

	m.Start(ctx)
}

// shutdown stops syncing and closes the store and the log.
func (a *App) shutdown(context.Context) {
	if a.sync != nil {
		a.sync.Stop()
	}
	if a.st != nil {
		if err := a.st.Close(); err != nil {
			slog.Error("close store", "err", err)
		}
	}
	slog.Info("shutdown")
	if a.logFile != nil {
		a.logFile.Close()
	}
}

func dataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "haikuclient")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func (a *App) baseCtx() context.Context {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) emitEvent(name string, data ...any) {
	a.mu.Lock()
	emit := a.emit
	a.mu.Unlock()
	if emit != nil {
		emit(name, data...)
	}
}

func (a *App) ready() error {
	if a.st == nil || a.box == nil {
		return errors.New(msgNotReady)
	}
	return nil
}

// internalErr logs the real cause and returns the fixed user-facing text.
func internalErr(op string, err error, args ...any) error {
	slog.Error(op, append(args, "err", err)...)
	return errors.New(msgInternal)
}

// Initials: local part split on . _ - + → first letters of the first two
// parts; a single part gives its first two letters. Upper case.
func Initials(email string) string {
	local, _, _ := strings.Cut(email, "@")
	parts := strings.FieldsFunc(local, func(r rune) bool { return strings.ContainsRune("._-+", r) })
	var rs []rune
	switch {
	case len(parts) >= 2:
		r1, _ := utf8.DecodeRuneInString(parts[0])
		r2, _ := utf8.DecodeRuneInString(parts[1])
		rs = []rune{r1, r2}
	case len(parts) == 1:
		rs = []rune(parts[0])
		if len(rs) > 2 {
			rs = rs[:2]
		}
	}
	for i := range rs {
		rs[i] = unicode.ToUpper(rs[i])
	}
	return string(rs)
}

// ColorHex returns the mailbox color for a color index.
func ColorHex(i int) string {
	n := len(palette)
	return palette[((i%n)+n)%n]
}

func utc(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// ListAccounts returns all mailboxes with unread counts and error state.
func (a *App) ListAccounts() ([]AccountDTO, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	accts, err := a.st.ListAccounts()
	if err != nil {
		return nil, internalErr("list accounts", err)
	}
	unread, err := a.st.UnreadCounts()
	if err != nil {
		return nil, internalErr("unread counts", err)
	}
	out := make([]AccountDTO, 0, len(accts))
	for _, ac := range accts {
		out = append(out, AccountDTO{
			ID: ac.ID, Email: ac.Email, Initials: Initials(ac.Email), Color: ColorHex(ac.ColorIndex),
			Unread: unread[ac.ID], ErrShort: ac.LastErrorShort, ErrFull: ac.LastErrorFull,
			Paused: ac.AuthFailures >= maxAuthFailures,
		})
	}
	return out, nil
}

// ListMessages lists the newest messages of one account (0 = all accounts).
func (a *App) ListMessages(accountID int64) ([]MessageDTO, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	ms, err := a.st.ListMessages(accountID, listLimit)
	if err != nil {
		return nil, internalErr("list messages", err)
	}
	out := make([]MessageDTO, 0, len(ms))
	for _, m := range ms {
		out = append(out, messageDTO(m.Message, m.AccountEmail, m.ColorIndex))
	}
	return out, nil
}

func messageDTO(m store.Message, email string, color int) MessageDTO {
	return MessageDTO{
		ID: m.ID, AccountID: m.AccountID, AccountEmail: email, Initials: Initials(email),
		Color: ColorHex(color), FromName: m.FromName, FromAddr: m.FromAddr, Subject: m.Subject,
		Date: utc(m.Date), Read: m.Read, Junk: m.Junk,
	}
}

// OpenMessage renders a message (fetching its body once over a short
// connection), marks it read locally and shows images if the sender is allowed.
func (a *App) OpenMessage(id int64) (MessageView, error) {
	if err := a.ready(); err != nil {
		return MessageView{}, err
	}
	m, err := a.st.GetMessage(id)
	if err != nil {
		slog.Error("open message", "id", id, "err", err)
		return MessageView{}, errors.New(msgLoadFailed)
	}
	allowed, err := a.st.ImagesAllowed(m.FromAddr)
	if err != nil {
		slog.Error("images allowed", "err", err)
	}
	v, err := a.view(m, allowed)
	if err != nil {
		return MessageView{}, err
	}
	if !m.Read {
		if err := a.st.MarkRead(id); err != nil {
			slog.Error("mark read", "id", id, "err", err)
		} else {
			a.emitEvent("accounts:changed")
		}
	}
	return v, nil
}

// ShowImages re-renders with remote images; always remembers the sender.
func (a *App) ShowImages(id int64, always bool) (MessageView, error) {
	if err := a.ready(); err != nil {
		return MessageView{}, err
	}
	m, err := a.st.GetMessage(id)
	if err != nil {
		slog.Error("show images", "id", id, "err", err)
		return MessageView{}, errors.New(msgLoadFailed)
	}
	if always && m.FromAddr != "" {
		if err := a.st.AllowImages(m.FromAddr); err != nil {
			return MessageView{}, internalErr("allow images", err)
		}
	}
	return a.view(m, true)
}

func (a *App) view(m store.ListedMessage, images bool) (MessageView, error) {
	raw, err := a.body(m)
	if err != nil {
		return MessageView{}, err
	}
	r, err := render.Parse(raw)
	if err != nil {
		slog.Error("render", "id", m.ID, "err", err)
		return MessageView{}, errors.New(msgLoadFailed)
	}
	allowRemote := images
	if images && r.HasRemoteImages && !a.proxy.Direct() {
		// The reader's web view would load remote images itself, bypassing
		// the proxy: fetch them here through the proxy and embed them, and
		// keep the document's CSP closed to remote URLs.
		ctx, cancel := context.WithTimeout(a.baseCtx(), imageTimeout)
		r.Body = render.InlineRemoteImages(ctx, r.Body, a.fetchImage)
		cancel()
		allowRemote = false
	}
	v := MessageView{
		ID: m.ID, Subject: r.Subject, FromName: r.FromName, FromAddr: r.FromAddr, To: r.To,
		Date: utc(r.Date), AccountEmail: m.AccountEmail, Doc: render.Document(r, allowRemote),
		HasRemoteImages: r.HasRemoteImages, ImagesShown: images,
		Attachments: make([]AttachmentDTO, 0, len(r.Attachments)),
	}
	if v.Subject == "" {
		v.Subject = m.Subject
	}
	if v.FromAddr == "" {
		v.FromName, v.FromAddr = m.FromName, m.FromAddr
	}
	if v.Date == "" {
		v.Date = utc(m.Date)
	}
	for _, at := range r.Attachments {
		v.Attachments = append(v.Attachments, AttachmentDTO{Index: at.Index, Filename: at.Filename, Size: at.Size})
	}
	return v, nil
}

// body returns the cached raw message or fetches it with BODY.PEEK[] over a
// separate short connection and caches it.
func (a *App) body(m store.ListedMessage) ([]byte, error) {
	raw, ok, err := a.st.GetBody(m.ID)
	if err != nil {
		slog.Error("get body", "id", m.ID, "err", err)
		return nil, errors.New(msgLoadFailed)
	}
	if ok {
		return raw, nil
	}
	raw, err = a.fetchBody(m)
	if err != nil {
		slog.Error("fetch body", "id", m.ID, "account", m.AccountID, "err", err)
		return nil, errors.New(msgLoadFailed)
	}
	if err := a.st.PutBody(m.ID, raw); err != nil {
		slog.Error("put body", "id", m.ID, "err", err)
	}
	return raw, nil
}

func (a *App) fetchBody(m store.ListedMessage) ([]byte, error) {
	acct, err := a.st.GetAccount(m.AccountID)
	if err != nil {
		return nil, err
	}
	f, err := a.st.GetFolder(m.FolderID)
	if err != nil {
		return nil, err
	}
	pw, err := a.box.Open(acct.PasswordSealed)
	if err != nil {
		return nil, fmt.Errorf("open password: %w", err)
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), fetchTimeout)
	defer cancel()
	c, err := a.imapDial(ctx, imapclient.Config{Server: acct.Server, Password: string(pw)})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	fs, err := c.Select(ctx, f.Name)
	if err != nil {
		return nil, err
	}
	if f.UIDValidity != 0 && fs.UIDValidity != f.UIDValidity {
		return nil, fmt.Errorf("uidvalidity changed: %w", imapclient.ErrNoMessage)
	}
	return c.FetchRaw(ctx, m.UID)
}

// SaveAttachment asks for a target path and writes the attachment there.
// Cancelling the dialog is not an error.
func (a *App) SaveAttachment(messageID int64, index int) error {
	if err := a.ready(); err != nil {
		return err
	}
	m, err := a.st.GetMessage(messageID)
	if err != nil {
		return errors.New(msgLoadFailed)
	}
	raw, err := a.body(m)
	if err != nil {
		return err
	}
	name, data, err := render.ExtractAttachment(raw, index)
	if err != nil {
		slog.Error("extract attachment", "id", messageID, "index", index, "err", err)
		return errors.New(msgLoadFailed)
	}
	path, err := a.saveDialog(safeFilename(name))
	if err != nil {
		slog.Error("save dialog", "err", err)
		return errors.New(msgSaveFailed)
	}
	if path == "" { // cancelled
		return nil
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		slog.Error("write attachment", "err", err)
		return errors.New(msgSaveFailed)
	}
	return nil
}

func safeFilename(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if name == "" {
		return "attachment"
	}
	return name
}

// OpenURL opens http, https and mailto links in the default browser.
func (a *App) OpenURL(u string) error {
	u = strings.TrimSpace(u)
	if !allowedURL(u) {
		return errors.New(msgBadURL)
	}
	a.mu.Lock()
	open := a.openURL
	a.mu.Unlock()
	open(u)
	return nil
}

func allowedURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return u.Opaque != "" || u.Path != ""
	}
	return false
}

// --- checking and adding mailboxes ---

// CheckOne tests one mailbox (autodetected or manual server).
func (a *App) CheckOne(email, password string, manual *ManualServer) (CheckRow, error) {
	if err := a.ready(); err != nil {
		return CheckRow{}, err
	}
	email = strings.TrimSpace(email)
	row := CheckRow{Line: 1, Email: email}
	if _, _, err := autoconfig.SplitEmail(email); err != nil || password == "" {
		return fail(row, msgNeedInput), nil
	}
	if dup, err := a.exists(email); err != nil {
		return CheckRow{}, internalErr("list accounts", err)
	} else if dup {
		return fail(row, errtext.ForLine(batch.LineDupExisting).Full), nil
	}
	return a.check(row, password, manual), nil
}

// CheckBatch parses "email:password" lines and checks them concurrently,
// emitting "batch:row" whenever a row changes.
func (a *App) CheckBatch(text string) ([]CheckRow, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	accts, err := a.st.ListAccounts()
	if err != nil {
		return nil, internalErr("list accounts", err)
	}
	existing := make([]string, len(accts))
	for i, ac := range accts {
		existing[i] = ac.Email
	}
	lines := batch.Parse(text, existing)
	rows := make([]CheckRow, len(lines))
	sem := make(chan struct{}, batchParallel)
	var wg sync.WaitGroup
	for i, l := range lines {
		row := CheckRow{Line: l.N, Email: l.Email}
		if l.Status != batch.LineOK {
			row.Email = addressPart(l.Raw) // never anything after the separator
			rows[i] = fail(row, errtext.ForLine(l.Status).Full)
			a.emitEvent("batch:row", rows[i])
			continue
		}
		row.Status = "checking"
		a.emitEvent("batch:row", row)
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rows[i] = a.check(row, l.Password, nil)
			a.emitEvent("batch:row", rows[i])
		}()
	}
	wg.Wait()
	return rows, nil
}

// addressPart returns the trimmed text before the first ':' ';' or tab.
func addressPart(raw string) string {
	if i := strings.IndexAny(raw, ":;\t"); i >= 0 {
		raw = raw[:i]
	}
	return strings.TrimSpace(raw)
}

func fail(row CheckRow, msg string) CheckRow {
	row.Status, row.Message, row.Token = "error", msg, ""
	return row
}

func (a *App) exists(email string) (bool, error) {
	accts, err := a.st.ListAccounts()
	if err != nil {
		return false, err
	}
	for _, ac := range accts {
		if strings.EqualFold(ac.Email, email) {
			return true, nil
		}
	}
	return false, nil
}

// check resolves the server, logs in, counts INBOX and on success stores a
// pending account under a fresh token.
func (a *App) check(row CheckRow, password string, manual *ManualServer) CheckRow {
	ctx, cancel := context.WithTimeout(a.baseCtx(), checkTimeout)
	defer cancel()

	var res autoconfig.Result
	if manual != nil {
		srv, err := manualServer(*manual, row.Email)
		if err != nil {
			return fail(row, err.Error())
		}
		res = autoconfig.Result{Server: srv, Source: "manual"}
		if _, domain, err := autoconfig.SplitEmail(row.Email); err == nil {
			if p, ok := autoconfig.Lookup(domain); ok {
				res.ProviderID = p.ID
			}
		}
	} else {
		var err error
		res, err = a.det.Detect(ctx, row.Email)
		if err != nil {
			slog.Info("detect failed", "email", row.Email, "err", err)
			if errors.Is(err, autoconfig.ErrOAuthOnly) {
				return fail(row, errtext.Describe(err, "").Full)
			}
			if perr := a.proxyDown(); perr != nil {
				return fail(row, proxyErrText(perr))
			}
			return fail(row, errtext.Describe(err, "").Full)
		}
	}
	row.Server = net.JoinHostPort(res.Server.Host, strconv.Itoa(res.Server.Port))

	n, err := a.login(ctx, res.Server, password)
	if err != nil {
		slog.Info("check failed", "email", row.Email, "server", row.Server, "err", err)
		return failLogin(row, err, res.ProviderID)
	}
	sealed, err := a.box.Seal([]byte(password))
	if err != nil {
		slog.Error("seal password", "err", err)
		return fail(row, errtext.Describe(err, "").Full)
	}
	tok, err := newToken()
	if err != nil {
		slog.Error("token", "err", err)
		return fail(row, errtext.Describe(err, "").Full)
	}
	now := a.now()
	a.mu.Lock()
	for k, p := range a.pending {
		if now.After(p.expires) {
			delete(a.pending, k)
		}
	}
	a.pending[tok] = pendingAccount{email: row.Email, sealed: sealed, server: res.Server,
		providerID: res.ProviderID, expires: now.Add(tokenTTL)}
	a.mu.Unlock()

	row.Status, row.Count, row.Token = "ok", n, tok
	row.Message = fmt.Sprintf("Подключён · %d писем", n)
	return row
}

// failLogin describes a login failure; an auth failure at web.de/GMX is a
// warning (usually IMAP is switched off), everything else an error.
func failLogin(row CheckRow, err error, providerID string) CheckRow {
	row = fail(row, errtext.Describe(err, providerID).Full)
	var ie *imapclient.Error
	if errors.As(err, &ie) && ie.Kind == imapclient.KindAuth && (providerID == "webde" || providerID == "gmx") {
		row.Status = "warn"
	}
	return row
}

// login dials, finds INBOX and returns its message count.
func (a *App) login(ctx context.Context, srv autoconfig.Server, password string) (int, error) {
	c, err := a.imapDial(ctx, imapclient.Config{Server: srv, Password: password})
	if err != nil {
		return 0, err
	}
	defer c.Close()
	fs, err := c.FindFolders(ctx)
	if err != nil {
		return 0, err
	}
	st, err := c.Select(ctx, fs.Inbox)
	if err != nil {
		return 0, err
	}
	return int(st.Messages), nil
}

func manualServer(m ManualServer, email string) (autoconfig.Server, error) {
	host := strings.TrimSpace(m.Host)
	if host == "" {
		return autoconfig.Server{}, errors.New(msgNoServer)
	}
	var sec autoconfig.Security
	switch strings.ToLower(strings.TrimSpace(m.Security)) {
	case "starttls":
		sec = autoconfig.SecurityStartTLS
	default: // "tls", "ssl", "ssl/tls", empty
		sec = autoconfig.SecurityTLS
	}
	port := m.Port
	if port <= 0 || port > 65535 {
		port = 993
		if sec == autoconfig.SecurityStartTLS {
			port = 143
		}
	}
	user := strings.TrimSpace(m.Username)
	if user == "" {
		user = email
	}
	return autoconfig.Server{Host: host, Port: port, Security: sec, Username: user}, nil
}

func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// AddChecked stores the accounts behind valid tokens and starts syncing them.
// Unknown or expired tokens and already-added addresses are skipped.
func (a *App) AddChecked(tokens []string) (int, error) {
	if err := a.ready(); err != nil {
		return 0, err
	}
	now := a.now()
	n := 0
	var firstErr error
	for _, tok := range tokens {
		a.mu.Lock()
		p, ok := a.pending[tok]
		delete(a.pending, tok)
		a.mu.Unlock()
		if !ok || now.After(p.expires) {
			continue
		}
		id, err := a.st.AddAccount(store.Account{Email: p.email, Server: p.server,
			ProviderID: p.providerID, PasswordSealed: p.sealed})
		if errors.Is(err, store.ErrDuplicate) {
			continue
		}
		if err != nil {
			if firstErr == nil {
				firstErr = internalErr("add account", err, "email", p.email)
			} else {
				slog.Error("add account", "email", p.email, "err", err)
			}
			continue
		}
		slog.Info("account added", "id", id, "email", p.email)
		a.mgr.Add(id)
		n++
	}
	if n > 0 {
		a.emitEvent("accounts:changed")
	}
	if n == 0 && firstErr != nil {
		return 0, firstErr
	}
	return n, nil
}

// RemoveAccount stops syncing and deletes the account and its cached mail.
func (a *App) RemoveAccount(id int64) error {
	if err := a.ready(); err != nil {
		return err
	}
	a.mgr.Remove(id)
	if err := a.st.DeleteAccount(id); err != nil && !errors.Is(err, store.ErrNotFound) {
		return internalErr("delete account", err, "id", id)
	}
	slog.Info("account removed", "id", id)
	a.emitEvent("accounts:changed")
	a.emitEvent("messages:removed", id)
	return nil
}

// UpdatePassword tests the new password first; on success stores it and
// resumes the account's sync.
func (a *App) UpdatePassword(id int64, password string) (CheckRow, error) {
	if err := a.ready(); err != nil {
		return CheckRow{}, err
	}
	acct, err := a.st.GetAccount(id)
	if err != nil {
		return CheckRow{}, internalErr("update password", err, "id", id)
	}
	row := CheckRow{Line: 1, Email: acct.Email,
		Server: net.JoinHostPort(acct.Server.Host, strconv.Itoa(acct.Server.Port))}
	if password == "" {
		return fail(row, msgNeedInput), nil
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), checkTimeout)
	defer cancel()
	n, err := a.login(ctx, acct.Server, password)
	if err != nil {
		slog.Info("password check failed", "id", id, "err", err)
		return failLogin(row, err, acct.ProviderID), nil
	}
	sealed, err := a.box.Seal([]byte(password))
	if err != nil {
		return CheckRow{}, internalErr("seal password", err)
	}
	if err := a.st.UpdatePassword(id, sealed); err != nil {
		return CheckRow{}, internalErr("store password", err, "id", id)
	}
	a.mgr.Add(id) // no-op if running
	a.mgr.Retry(id)
	a.emitEvent("accounts:changed")
	row.Status, row.Count = "ok", n
	row.Message = fmt.Sprintf("Подключён · %d писем", n)
	return row, nil
}

// Refresh makes every mailbox sync now.
func (a *App) Refresh() {
	if a.mgr != nil {
		a.mgr.Refresh()
	}
}

// RefreshAccount makes one mailbox sync now. "account:checked" with its id
// follows once the check is done, successful or not.
func (a *App) RefreshAccount(id int64) {
	if a.mgr != nil {
		a.mgr.RefreshAccount(id)
	}
}

// syncEvents forwards mailsync notifications as Wails events. It is a
// separate type so these methods are not bound to the frontend.
type syncEvents struct{ a *App }

func (e syncEvents) MessagesAdded(accountID int64, msgs []store.Message, initial bool) {
	if e.a.st == nil {
		return
	}
	acct, err := e.a.st.GetAccount(accountID)
	if err != nil {
		slog.Error("messages added: account", "id", accountID, "err", err)
		return
	}
	dtos := make([]MessageDTO, 0, len(msgs))
	for _, m := range msgs {
		dtos = append(dtos, messageDTO(m, acct.Email, acct.ColorIndex))
	}
	e.a.emitEvent("messages:added", dtos)
	if len(msgs) > 0 {
		e.a.emitEvent("accounts:changed") // unread counts
	}
}

func (e syncEvents) MessagesRemoved(accountID int64) { e.a.emitEvent("messages:removed", accountID) }
func (e syncEvents) AccountChanged(int64)            { e.a.emitEvent("accounts:changed") }
func (e syncEvents) Checked(accountID int64)         { e.a.emitEvent("account:checked", accountID) }
