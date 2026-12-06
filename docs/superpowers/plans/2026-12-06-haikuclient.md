# haikuclient Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A Windows read-only IMAP client (`haikuclient.exe`) where mailboxes are added in seconds (one by one or as a pasted `адрес:пароль` list) with the server auto-detected, new mail from all mailboxes appears within seconds in one feed, and HTML mail renders safely.

**Architecture:** Go backend in `internal/*` packages (autoconfig, imapclient, store, secret, batch, errtext, render, sync) wired into a Wails v2 `App` whose methods the Svelte + TypeScript frontend calls; backend pushes changes to the UI through Wails events. One `syncer` goroutine per mailbox keeps an IMAP IDLE connection on INBOX and polls Spam.

**Tech Stack:** Go 1.24, Wails v2.17.x, Svelte + TypeScript (Vite, Wails `svelte-ts` template), `github.com/emersion/go-imap/v2` (v2.0.0-beta.9), `github.com/emersion/go-message`, `github.com/microcosm-cc/bluemonday`, `modernc.org/sqlite`, `golang.org/x/sys/windows` (DPAPI), `@fontsource/onest`, vitest.

**Spec:** `docs/superpowers/specs/2026-12-06-haikuclient-design.md` (in Russian). Mockups: https://claude.ai/artifact/G68yT4VArP3Em2pVcMipUm — boards «Итог · C в тёмных цветах» and «Добавление ящиков списком».

## Global Constraints

- Target: Windows 10/11 x64 only; one `haikuclient.exe`, no installer, no side files. Build: `wails build -platform windows/amd64 -clean`.
- Data dir: `%APPDATA%\haikuclient\` — `haikuclient.db`, `haikuclient.log`. Passwords never in the log, never on disk in plaintext (DPAPI).
- Read-only toward the server: bodies fetched with `BODY.PEEK[]`; never STORE, EXPUNGE, MOVE, APPEND. No SMTP, no OAuth, no POP3.
- Plaintext IMAP (`socketType=plain`) is never used. Only TLS (993) or STARTTLS (143).
- UI language: Russian. All user-facing strings are Russian; exact copy where this plan gives it.
- Palette: bg `#16181B`, panels `#111315`, borders `#26292E`, text `#E7E5E0`, secondary `#A9A6A0`, accent `#F0B357`, error `#F08C6C`, success `#5FD0B8`. Font Onest, bundled (no network fonts).
- Mailbox colors (assigned in order, first unused): `#7FA2FF #F0B357 #5FD0B8 #C9A2FF #FF9DB8 #9BD46A #6FD3F0 #F2A07B`.
- No gradients, emoji, left-stripe cards. Mail body always on white.
- Scale: ~10 mailboxes. Parallel connection limit while adding/starting: 8.
- Timings: per-step autodetect network timeout 5 s; IDLE restart every 25 min; INBOX poll fallback 30 s (server without IDLE); Spam poll 60 s; reconnect backoff 5 s doubling to 5 min; auto-check paused after 3 consecutive auth failures; cache keeps last 200 messages per folder.
- Tray, Windows notifications, autostart: OUT of scope (deferred). Closing the window exits the app.
- Module path: `github.com/id070/haikuclient`.

## Review Focus

1. Pasted list with Windows CRLF line endings, trailing spaces, passwords containing `:`/spaces, uppercase domains → each line parsed correctly, email normalized to lower-case (test in Task 4).
2. German mail with RFC 2047-encoded headers and ISO-8859-1 / Windows-1252 bodies (umlauts, `ß`, `€`) → displayed without mojibake (tests in Task 7 and Task 6).
3. IDLE connection dropped by server or after sleep → syncer reconnects with backoff, catches up, and never inserts duplicate messages (test in Task 8).
4. UIDVALIDITY change on a folder → that folder's cache is rebuilt, old rows gone (test in Task 8).
5. Mailbox with empty INBOX and no Spam/Junk folder → added and synced without errors (test in Task 8).

---

## File Structure

```
main.go                       Wails bootstrap (window 1280×800, min 900×600, frameless=false)
app.go                        App: bindings for the frontend, DTOs, event emission
app_test.go                   DTO helpers (initials, colors)
internal/autoconfig/
  types.go                    Server, Security, Result, Provider, errors
  providers.json              embedded built-in provider table
  providers.go                Lookup(domain), LookupMX(host)
  clientconfig.go             ParseClientConfig (ISPDB/Thunderbird XML)
  detect.go                   Detector.Detect chain
  *_test.go, testdata/*.xml
internal/secret/
  secret.go                   Box interface
  dpapi_windows.go            DPAPI implementation
  plain_other.go              non-Windows dev/test implementation
internal/store/
  store.go schema.sql accounts.go messages.go misc.go store_test.go
internal/batch/
  batch.go batch_test.go      parsing of «адрес:пароль» lists
internal/errtext/
  errtext.go errtext_test.go  error → Russian short/full text with provider hints
internal/imapclient/
  client.go errors.go client_test.go (against imapmemserver)
internal/render/
  render.go sanitize.go document.go render_test.go testdata/*.eml
internal/sync/
  folder.go syncer.go manager.go sync_test.go
frontend/src/
  App.svelte main.ts style.css
  lib/api.ts lib/time.ts lib/time.test.ts
  lib/ChipBar.svelte lib/MessageList.svelte lib/Reader.svelte
  lib/AddDialog.svelte lib/ConfirmDialog.svelte lib/EmptyState.svelte
.github/workflows/build.yml
```

---

### Task 1: Project scaffold and Windows build

**Files:**
- Create: `main.go`, `app.go`, `wails.json`, `go.mod`, `frontend/*` (from template), `.gitignore`, `.github/workflows/build.yml`, `README.md`

**Interfaces:**
- Produces: `type App struct{ ctx context.Context }`, `func NewApp() *App`, `func (a *App) startup(ctx context.Context)`; frontend builds with Vite; `frontend/src/style.css` holds the palette as CSS variables `--bg --panel --border --text --text-2 --accent --error --success` and `font-family: 'Onest'`.

- [ ] **Step 1:** Install the CLI: `go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1`. Run `wails init -n haikuclient -t svelte-ts` in the scratchpad and move its contents into the repo root (keep `docs/`). Set module to `github.com/id070/haikuclient` in `go.mod` and imports.
- [ ] **Step 2:** In `main.go`: title `haikuclient`, width 1280, height 800, `MinWidth` 900, `MinHeight` 600, `BackgroundColour` `#16181B`. In `frontend`: `npm i @fontsource/onest` and import weights 400/500/600/700 in `main.ts`; replace template CSS with the palette variables; replace template App with a placeholder that renders `haikuclient` in Onest on `--bg`.
- [ ] **Step 3:** `.gitignore`: `build/bin/`, `frontend/node_modules/`, `frontend/dist/` (keep `frontend/dist/.gitkeep` so `go:embed` compiles), `.superpowers/`.
- [ ] **Step 4:** Verify: `go vet ./... && go test ./...` → exit 0. `wails build -platform windows/amd64 -clean` → `build/bin/haikuclient.exe` exists (`file build/bin/haikuclient.exe` reports `PE32+ executable ... x86-64`).
- [ ] **Step 5:** `.github/workflows/build.yml`: on push; job on `windows-latest`: setup-go 1.24, setup-node 22, `go install` wails v2.17.1, `go test ./...`, `wails build -clean`, upload `build/bin/haikuclient.exe` as artifact.
- [ ] **Step 6:** `README.md`: one paragraph what it is, build commands. Commit `chore: scaffold Wails app`.

---

### Task 2: autoconfig — types, built-in providers, XML parsing

**Files:**
- Create: `internal/autoconfig/types.go`, `providers.json`, `providers.go`, `clientconfig.go`, `providers_test.go`, `clientconfig_test.go`, `testdata/web.de.xml`, `testdata/gmx.de.xml`, `testdata/t-online.de.xml`, `testdata/placeholders.xml`

**Interfaces:**
- Produces:
```go
type Security string
const (SecurityTLS Security = "tls"; SecurityStartTLS Security = "starttls")
type Server struct { Host string; Port int; Security Security; Username string }
type Result struct { Server Server; Source string; ProviderID string }
// Source ∈ "builtin","ispdb","provider","mx","srv","guess","cache","manual"
type Provider struct {
    ID, Name string
    Domains, MXSuffixes []string
    Host string; Port int; Security Security
    Username string      // template: "%EMAILADDRESS%" or "%EMAILLOCALPART%"
    OAuthOnly bool
}
var ErrNotFound = errors.New("autoconfig: server not found")
var ErrOAuthOnly = errors.New("autoconfig: provider requires OAuth")
func SplitEmail(email string) (local, domain string, err error) // trims, lower-cases domain
func Lookup(domain string) (Provider, bool)
func LookupMX(mxHost string) (Provider, bool) // suffix match on MXSuffixes
func (p Provider) ServerFor(email string) Server
func ParseClientConfig(r io.Reader, email string) (Server, error) // ErrNotFound if no usable imap server
func ExpandPlaceholders(s, email string) string
```

Provider IDs used by later tasks: `webde`, `gmx`, `tonline`, `freenet`, `posteo`, `mailboxorg`, `ionos`, `strato`, `arcor`, `mailde`, `vodafone`, `google`, `yahoo`, `microsoft`.

- [ ] **Step 1: Write failing tests** in `providers_test.go`:
```go
func TestLookupBuiltin(t *testing.T) {
    cases := map[string]struct{ host string; port int; id string }{
        "web.de": {"imap.web.de", 993, "webde"},
        "gmx.de": {"imap.gmx.net", 993, "gmx"}, "gmx.net": {"imap.gmx.net", 993, "gmx"},
        "t-online.de": {"secureimap.t-online.de", 993, "tonline"},
        "magenta.de": {"secureimap.t-online.de", 993, "tonline"},
        "posteo.de": {"posteo.de", 993, "posteo"},
        "freenet.de": {"mx.freenet.de", 993, "freenet"},
        "mailbox.org": {"imap.mailbox.org", 993, "mailboxorg"},
    }
    // for each: Lookup(domain) ok, p.ID==id, p.ServerFor("x@"+domain) == Server{host,port,SecurityTLS,"x@"+domain}
}
func TestLookupOAuthOnly(t *testing.T) // Lookup("outlook.de"), ("hotmail.de"), ("outlook.com") → OAuthOnly==true, ID "microsoft"
func TestLookupMX(t *testing.T)        // LookupMX("mx00.ionos.de.") → ID "ionos"; LookupMX("mx01.emig.gmx.net") → "gmx"; LookupMX("mx.example.org") → false
func TestSplitEmail(t *testing.T)      // " Anna.B@WEB.DE " → ("Anna.B","web.de"); "nope" → error; "a@" → error
```
`clientconfig_test.go`:
```go
func TestParseClientConfigWebDE(t *testing.T) // testdata/web.de.xml → {imap.web.de 993 tls a@web.de}
func TestParseClientConfigPrefersTLS(t *testing.T) // xml with STARTTLS:143 listed first and SSL:993 second → 993 tls
func TestParseClientConfigSkipsPlain(t *testing.T) // only plain imap server → ErrNotFound
func TestParseClientConfigPOPOnly(t *testing.T)    // only pop3 → ErrNotFound
func TestPlaceholders(t *testing.T) // username "%EMAILLOCALPART%" for "jo@x.de" → "jo"; hostname "imap.%EMAILDOMAIN%" → "imap.x.de"
```
Save real responses from `https://autoconfig.thunderbird.net/v1.1/<domain>` into `testdata/`.

- [ ] **Step 2:** Run `go test ./internal/autoconfig/` → FAIL (undefined).
- [ ] **Step 3:** Implement. `providers.json` embedded with `//go:embed`; each entry checked against ISPDB or provider docs (record the source URL in a `"source"` field). Include at least: web.de; gmx (gmx.de, gmx.net, gmx.at, gmx.ch, MX `gmx.net`); tonline (t-online.de, magenta.de, MX `t-online.de`); freenet; posteo (posteo.de, posteo.net); mailboxorg; ionos (ionos.de, 1und1.de, online.de, MX `ionos.de`, `kundenserver.de`, host `imap.ionos.de`); strato (MX `rzone.de`, host `imap.strato.de`); arcor; mailde (mail.de); vodafone (vodafonemail.de); google (gmail.com, googlemail.com); yahoo (yahoo.de, yahoo.com); microsoft (outlook.de, outlook.com, hotmail.de, hotmail.com, live.de, MX `protection.outlook.com`, OAuthOnly). `ParseClientConfig`: `encoding/xml` over `clientConfig/emailProvider/incomingServer[@type="imap"]`; socketType `SSL`→tls, `STARTTLS`→starttls, `plain`→skip; first TLS wins, else first STARTTLS.
- [ ] **Step 4:** `go test ./internal/autoconfig/` → PASS.
- [ ] **Step 5:** Commit `feat(autoconfig): provider table and client config parsing`.

---

### Task 3: autoconfig — detection chain

**Files:**
- Create: `internal/autoconfig/detect.go`, `internal/autoconfig/detect_test.go`

**Interfaces:**
- Consumes: Task 2.
- Produces:
```go
type Resolver interface {
    LookupMX(ctx context.Context, name string) ([]*net.MX, error)
    LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)
}
type Cache interface {
    GetAutoconfig(domain string) (Result, bool, error)
    PutAutoconfig(domain string, r Result) error
}
type ProbeFunc func(ctx context.Context, s Server) error // TLS/STARTTLS handshake + IMAP greeting
type Detector struct {
    HTTP *http.Client; Resolver Resolver; Probe ProbeFunc; Cache Cache // Cache may be nil
    ISPDBBase string                         // default "https://autoconfig.thunderbird.net/v1.1/"
    ProviderURLs func(domain string) []string // default: autoconfig.<d>/mail/config-v1.1.xml?emailaddress=<e>, <d>/.well-known/autoconfig/mail/config-v1.1.xml
    StepTimeout time.Duration                // default 5s
}
func NewDetector(c Cache) *Detector // real http/net defaults, Probe = imapclient-independent probe in detect.go
func (d *Detector) Detect(ctx context.Context, email string) (Result, error)
```
Order: cache → builtin → ISPDB(domain) → provider URLs → MX (LookupMX of first MX host's provider, else ISPDB of the MX host's registrable domain = last two labels) → SRV `_imaps._tcp` (tls), `_imap._tcp` (starttls) → guess `imap.<d>`, `mail.<d>`, `<d>` × {993 tls, 143 starttls} via Probe. OAuthOnly provider found at any step → `ErrOAuthOnly`. Success from any network step is written to Cache. Each network step bounded by `StepTimeout`.

- [ ] **Step 1: Write failing tests** with `httptest.Server`, a fake Resolver and fake Probe:
```go
func TestDetectBuiltinNoNetwork(t *testing.T)   // "a@web.de", HTTP client that fails every request → Source "builtin"
func TestDetectISPDB(t *testing.T)              // unknown "a@foo.example", ISPDBBase=httptest serving xml for foo.example → Source "ispdb", host from xml
func TestDetectProviderURL(t *testing.T)        // ISPDB 404, ProviderURLs → httptest → Source "provider"
func TestDetectViaMXBuiltin(t *testing.T)       // ISPDB/provider 404; MX "mx00.ionos.de." → Source "mx", host "imap.ionos.de", Username full email
func TestDetectSRV(t *testing.T)                // SRV _imaps._tcp → target "mail.foo.example." port 993 → Source "srv", Security tls, host without trailing dot
func TestDetectGuess(t *testing.T)              // all fail, Probe ok only for mail.foo.example:993 → Source "guess"
func TestDetectNotFound(t *testing.T)           // everything fails → errors.Is(err, ErrNotFound)
func TestDetectOAuthOnly(t *testing.T)          // "a@outlook.de" → ErrOAuthOnly; custom domain with MX "x.mail.protection.outlook.com" → ErrOAuthOnly
func TestDetectUsesAndFillsCache(t *testing.T)  // ispdb result stored; second Detect with failing HTTP → Source "cache"
func TestDetectStepTimeout(t *testing.T)        // ISPDB handler sleeps 2s, StepTimeout 100ms → falls through to next step, total < 1s
```
- [ ] **Step 2:** `go test ./internal/autoconfig/ -run Detect` → FAIL.
- [ ] **Step 3:** Implement `detect.go`. Default Probe: dial with `net.Dialer` (timeout StepTimeout); for tls `tls.Client` handshake then read a line starting `* OK`; for starttls read greeting, send `a STARTTLS\r\n`, expect `a OK`, then handshake.
- [ ] **Step 4:** `go test ./internal/autoconfig/` → PASS.
- [ ] **Step 5:** Commit `feat(autoconfig): detection chain`.

---

### Task 4: batch parsing, secret box, error texts

Three small pure packages; one reviewer gate.

**Files:**
- Create: `internal/batch/batch.go`, `batch_test.go`; `internal/secret/secret.go`, `dpapi_windows.go`, `plain_other.go`, `secret_test.go`; `internal/errtext/errtext.go`, `errtext_test.go`

**Interfaces:**
- Consumes: `autoconfig.SplitEmail`, `autoconfig.ErrNotFound`, `autoconfig.ErrOAuthOnly`; `imapclient.Error`/`Kind*` from Task 6 — to avoid an import cycle errtext defines its own input: it inspects errors via `errors.As` against `interface{ IMAPKind() string }` which Task 6's `*imapclient.Error` implements.
- Produces:
```go
// batch
type LineStatus string
const (LineOK LineStatus = ""; LineInvalid LineStatus = "invalid"; LineDupInList LineStatus = "dup_list"; LineDupExisting LineStatus = "dup_existing")
type Line struct { N int; Raw string; Email, Password string; Status LineStatus }
func Parse(text string, existing []string) []Line // N = 1-based source line; blank lines skipped

// secret
type Box interface { Seal(plain []byte) ([]byte, error); Open(sealed []byte) ([]byte, error) }
func New() Box // windows: DPAPI CurrentUser; others: reversible dev box (prefix "plain:"), build-tagged

// errtext
type Text struct { Short, Full string }
func Describe(err error, providerID string) Text
func ForLine(s batch.LineStatus) Text
```
Exact copy (`Describe`), keyed on error kind and provider:

| Condition | Short | Full |
|---|---|---|
| auth, providerID `webde`/`gmx` | `пароль или IMAP` | `Неверный пароль или выключен IMAP. Включите IMAP: Einstellungen → POP3/IMAP Abruf` |
| auth, `tonline` | `пароль` | `Неверный пароль. Нужен отдельный пароль для почтовых программ (E-Mail-Passwort), а не пароль от входа в Kundencenter` |
| auth, `google`/`yahoo` | `пароль` | `Неверный пароль. Нужен пароль приложения` |
| auth, other | `пароль` | `Неверный пароль` |
| `autoconfig.ErrNotFound` | `сервер?` | `Не удалось определить сервер. Укажите его вручную` |
| `autoconfig.ErrOAuthOnly` | `нужен OAuth` | `Этот сервис требует OAuth, haikuclient его не поддерживает` |
| network | `нет связи` | `Нет подключения к серверу` |
| timeout | `не отвечает` | `Сервер не отвечает` |
| tls | `сертификат` | `Ошибка сертификата сервера` |
| other | `ошибка` | `Не удалось подключиться` |

`ForLine`: invalid → `Не похоже на адрес:пароль`; dup_list → `Повтор в списке`; dup_existing → `Уже добавлен` (Short = Full).

- [ ] **Step 1: Write failing tests.**
```go
func TestParseBasic(t *testing.T)        // "a@web.de:pw1\r\n\r\n  b@GMX.de : p:w 2 \r\n" → 2 lines; [0]{N1,"a@web.de","pw1",OK}; [1]{N3,"b@gmx.de","p:w 2",OK}
// password: text after the first separator with surrounding spaces trimmed; email lower-cased fully
func TestParseSeparators(t *testing.T)   // "a@x.de;pw", "a2@x.de\tpw" → OK; first of ':' ';' '\t' whichever comes first
func TestParseInvalid(t *testing.T)      // "nope", "a@x.de", "a@x.de:", ":pw" → LineInvalid
func TestParseDuplicates(t *testing.T)   // "a@x.de:1\nA@x.de:2" → [1].Status dup_list; existing ["c@x.de"] + "c@x.de:3" → dup_existing
func TestBoxRoundTrip(t *testing.T)      // Open(Seal("geheim:1")) == "geheim:1"; on windows sealed != plain
func TestDescribe(t *testing.T)          // table above, row by row (fake error implementing IMAPKind() "auth"/"network"/"timeout"/"tls")
func TestForLine(t *testing.T)
```
- [ ] **Step 2:** `go test ./internal/batch/ ./internal/secret/ ./internal/errtext/` → FAIL.
- [ ] **Step 3:** Implement. DPAPI via `windows.CryptProtectData`/`CryptUnprotectData` with `CRYPTPROTECT_UI_FORBIDDEN`, free output with `LocalFree`.
- [ ] **Step 4:** Same command → PASS; also `GOOS=windows go vet ./internal/secret/` → exit 0.
- [ ] **Step 5:** Commit `feat: batch parsing, DPAPI box, error texts`.

---

### Task 5: store (SQLite)

**Files:**
- Create: `internal/store/store.go`, `schema.sql`, `accounts.go`, `messages.go`, `misc.go`, `store_test.go`

**Interfaces:**
- Consumes: `autoconfig.Server`, `autoconfig.Result` (store implements `autoconfig.Cache`).
- Produces:
```go
var ErrDuplicate = errors.New("store: duplicate")
var ErrNotFound  = errors.New("store: not found")
func Open(path string) (*Store, error) // creates schema; PRAGMA foreign_keys=ON, journal_mode=WAL
func (s *Store) Close() error

type Account struct {
    ID int64; Email string; Server autoconfig.Server; ProviderID string
    PasswordSealed []byte; ColorIndex int
    AuthFailures int; LastErrorShort, LastErrorFull string
    CreatedAt time.Time
}
func (s *Store) AddAccount(a Account) (int64, error)           // email unique → ErrDuplicate; ColorIndex = first unused 0..7 else id%8
func (s *Store) ListAccounts() ([]Account, error)               // ordered by CreatedAt, ID
func (s *Store) GetAccount(id int64) (Account, error)
func (s *Store) DeleteAccount(id int64) error                   // cascades folders, messages, bodies
func (s *Store) UpdatePassword(id int64, sealed []byte) error   // also resets AuthFailures and errors
func (s *Store) SetAccountError(id int64, authFailures int, short, full string) error

type Folder struct { ID, AccountID int64; Kind string /* "inbox"|"junk" */; Name string; UIDValidity uint32; Bootstrapped bool }
func (s *Store) EnsureFolder(accountID int64, kind, name string) (Folder, error)
func (s *Store) ResetFolder(folderID int64, uidValidity uint32) error // deletes its messages, sets validity, Bootstrapped=false
func (s *Store) SetBootstrapped(folderID int64) error

type Message struct {
    ID, AccountID, FolderID int64; UID uint32
    FromName, FromAddr, Subject string; Date time.Time
    Read, Junk bool
}
func (s *Store) InsertMessages(folderID int64, ms []Message) ([]Message, error) // ignores existing (folder_id,uid); returns inserted with IDs
func (s *Store) FolderUIDs(folderID int64) ([]uint32, error)
func (s *Store) DeleteUIDs(folderID int64, uids []uint32) error
func (s *Store) TrimFolder(folderID int64, keep int) error // keep highest `keep` UIDs

type ListedMessage struct { Message; AccountEmail string; ColorIndex int }
func (s *Store) ListMessages(accountID int64, limit int) ([]ListedMessage, error) // accountID 0 = all; Date desc
func (s *Store) GetMessage(id int64) (ListedMessage, error)
func (s *Store) MarkRead(id int64) error
func (s *Store) UnreadCounts() (map[int64]int, error)
func (s *Store) GetBody(messageID int64) ([]byte, bool, error)
func (s *Store) PutBody(messageID int64, raw []byte) error

func (s *Store) GetAutoconfig(domain string) (autoconfig.Result, bool, error)
func (s *Store) PutAutoconfig(domain string, r autoconfig.Result) error
func (s *Store) AllowImages(sender string) error   // sender lower-cased
func (s *Store) ImagesAllowed(sender string) (bool, error)
```
- [ ] **Step 1: Write failing tests** (temp-dir DB):
```go
func TestAccountsCRUD(t *testing.T)       // add 2 → list order; duplicate email → ErrDuplicate; GetAccount; Delete; Get → ErrNotFound
func TestColorIndexReuse(t *testing.T)    // add a,b,c → 0,1,2; delete b; add d → 1
func TestDeleteCascades(t *testing.T)     // account with folder, messages, body → after delete ListMessages(0) empty, GetBody not found
func TestInsertIdempotent(t *testing.T)   // insert UIDs 1,2; insert 2,3 → returns only 3; FolderUIDs == [1 2 3]
func TestResetFolder(t *testing.T)        // ResetFolder → FolderUIDs empty, UIDValidity updated, Bootstrapped false
func TestTrimFolder(t *testing.T)         // UIDs 1..250, TrimFolder(200) → UIDs 51..250
func TestListAndUnread(t *testing.T)      // 2 accounts; ListMessages(0) date-desc across both; ListMessages(id) filtered; UnreadCounts; MarkRead decrements
func TestUpdatePasswordResetsErrors(t *testing.T)
func TestAutoconfigCache(t *testing.T)
func TestAllowImagesCaseInsensitive(t *testing.T) // AllowImages("Shop@X.de") → ImagesAllowed("shop@x.de") true
```
- [ ] **Step 2:** `go test ./internal/store/` → FAIL.
- [ ] **Step 3:** Implement with `database/sql` + `modernc.org/sqlite` (driver name `sqlite`), schema in embedded `schema.sql`; `SetMaxOpenConns(1)` to avoid writer contention.
- [ ] **Step 4:** `go test ./internal/store/` → PASS.
- [ ] **Step 5:** Commit `feat(store): SQLite storage`.

---

### Task 6: imapclient

**Files:**
- Create: `internal/imapclient/client.go`, `errors.go`, `headers.go`, `client_test.go`

**Interfaces:**
- Consumes: `autoconfig.Server`, `autoconfig.SecurityTLS/StartTLS`.
- Produces:
```go
type Kind string
const (KindAuth Kind = "auth"; KindNetwork Kind = "network"; KindTimeout Kind = "timeout"; KindTLS Kind = "tls"; KindProtocol Kind = "protocol")
type Error struct { Kind Kind; Err error }
func (e *Error) Error() string; func (e *Error) Unwrap() error; func (e *Error) IMAPKind() string

type Config struct { Server autoconfig.Server; Password string; Timeout time.Duration /* default 20s */; TLSConfig *tls.Config }
func Dial(ctx context.Context, cfg Config) (*Conn, error) // connect + LOGIN; all errors are *Error
func (c *Conn) Close() error
func (c *Conn) SupportsIdle() bool

type Folders struct { Inbox, Junk string } // Junk "" if none
func (c *Conn) FindFolders(ctx context.Context) (Folders, error)
// Junk: LIST with \Junk special-use; else first case-insensitive name match of "Spam","Junk","Spamverdacht","Unbekannt","INBOX.Spam","INBOX.Junk"

type FolderState struct { UIDValidity, UIDNext, Messages uint32 }
func (c *Conn) Select(ctx context.Context, name string) (FolderState, error) // read-only EXAMINE
func (c *Conn) AllUIDs(ctx context.Context) ([]uint32, error)              // UID SEARCH ALL
type Header struct { UID uint32; FromName, FromAddr, Subject string; Date time.Time; Seen bool }
func (c *Conn) FetchHeaders(ctx context.Context, uids []uint32) ([]Header, error) // ENVELOPE+FLAGS+INTERNALDATE; decoded subjects/names
func (c *Conn) FetchRaw(ctx context.Context, uid uint32) ([]byte, error)       // BODY.PEEK[]
func (c *Conn) Idle(ctx context.Context, maxWait time.Duration) (changed bool, err error)
// returns changed=true on EXISTS/EXPUNGE from server, false when maxWait or ctx elapsed (after DONE)
```
- [ ] **Step 1: Write failing tests** against an in-process server (`imapserver` + `imapmemserver`, TLS with a self-signed cert from `httptest`-style generated key, client `TLSConfig.InsecureSkipVerify` in tests only):
```go
func TestDialOK(t *testing.T)
func TestDialBadPassword(t *testing.T)     // *Error Kind == KindAuth
func TestDialRefused(t *testing.T)         // closed port → KindNetwork
func TestDialTLSMismatch(t *testing.T)     // server plain on port, client tls → KindTLS or KindNetwork (assert not KindAuth)
func TestFindFoldersSpecialUse(t *testing.T)  // mailbox "Spamverdacht" without attribute → Junk "Spamverdacht"; with none → ""
func TestSelectAndUIDs(t *testing.T)       // append 3 msgs → Messages 3, AllUIDs len 3
func TestFetchHeadersDecoding(t *testing.T) // appended msg with "Subject: =?ISO-8859-1?Q?Gr=FC=DFe?=" and From "=?utf-8?B?...?= <a@b.de>" → "Grüße", decoded name
func TestFetchHeadersSeen(t *testing.T)    // \Seen flag carried
func TestFetchRawDoesNotSetSeen(t *testing.T) // after FetchRaw, flags of message still lack \Seen
func TestIdleWakesOnAppend(t *testing.T)   // Idle in goroutine; append from second client → changed==true within 2s
func TestIdleTimeout(t *testing.T)         // maxWait 200ms, nothing happens → changed==false, err nil
```
- [ ] **Step 2:** `go test ./internal/imapclient/` → FAIL.
- [ ] **Step 3:** Implement on `imapclient.Client` from go-imap v2 (`DialTLS`/`DialStartTLS`, `Options.WordDecoder` with `charset.Reader` from `github.com/emersion/go-message/charset` for ISO-8859-*, Windows-1252, UTF-8). `Select` uses `SelectOptions{ReadOnly: true}`. Map errors: `imap.Error` with code `AUTHENTICATIONFAILED`/NO on LOGIN → KindAuth; `net.Error.Timeout()` → KindTimeout; `x509`/`tls` errors → KindTLS; other dial errors → KindNetwork. Idle via `UnilateralDataHandler` signalling a channel.
- [ ] **Step 4:** `go test ./internal/imapclient/` → PASS.
- [ ] **Step 5:** Commit `feat(imapclient): IMAP access`.

---

### Task 7: render — MIME, sanitizing, iframe document

**Files:**
- Create: `internal/render/render.go`, `sanitize.go`, `document.go`, `render_test.go`, `testdata/newsletter.eml`, `testdata/latin1-plain.eml`, `testdata/cid-image.eml`, `testdata/evil.eml`, `testdata/attachment.eml`

**Interfaces:**
- Produces:
```go
type Attachment struct { Index int; Filename, ContentType string; Size int64 }
type Rendered struct {
    Subject, FromName, FromAddr, To string; Date time.Time
    Body string            // sanitized HTML fragment (plain text converted to escaped HTML with links)
    HasRemoteImages bool
    Attachments []Attachment
}
func Parse(raw []byte) (Rendered, error)
func Document(r Rendered, allowRemote bool) string
func ExtractAttachment(raw []byte, index int) (filename string, data []byte, err error)
```
Rules: prefer `text/html` part of `multipart/alternative`, else `text/plain`. `cid:` references inside the HTML are replaced by `data:` URIs of the matching inline parts (inline images are not listed in Attachments). Attachments = parts with `Content-Disposition: attachment` or a filename and not referenced by cid. Plain text: HTML-escape, convert `https?://\S+` into `<a href>`, wrap in `<div style="white-space:pre-wrap;font-family:Arial,sans-serif">`.
Sanitizer: bluemonday `UGCPolicy()` plus `AllowStyling()`, `AllowAttrs("style")` globally, table attrs (`width height align valign bgcolor border cellpadding cellspacing`), `AllowURLSchemes("http","https","mailto","data","cid")`, `AllowDataURIImages()`, `<style>` blocks allowed via `AllowUnsafe(true)` only for `style` element; then strip any `<script>`, `<iframe>`, `<object>`, `<embed>`, `<form>`, `on*` attrs, `javascript:` (guaranteed by policy). `HasRemoteImages` = any `img src`/CSS `url(` with `http(s)://` after cid substitution.
`Document`: full HTML doc for `<iframe srcdoc>`:
```html
<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:{{REMOTE}}; font-src data:">
<base target="_blank"><style>body{margin:0;padding:16px;background:#fff;color:#111;font-family:Arial,sans-serif}img{max-width:100%;height:auto}</style>
</head><body>{{Body}}</body></html>
```
where `{{REMOTE}}` is ` https: http:` when allowRemote, else empty.

- [ ] **Step 1: Write failing tests:**
```go
func TestParseNewsletterHTML(t *testing.T)    // multipart/alternative → Body contains a known <table>, not the plain alternative text
func TestParseLatin1Plain(t *testing.T)       // ISO-8859-1 text/plain "Grüße, 5 €"(windows-1252 for €) → Body contains "Grüße" and "€"; link wrapped in <a href="https://example.de/x">
func TestParseCIDImage(t *testing.T)          // <img src="cid:logo"> → src starts "data:image/png;base64,"; Attachments empty
func TestSanitizeEvil(t *testing.T)           // evil.eml with <script>, onload=, <iframe>, <a href="javascript:..">, <form> → none present in Body
func TestRemoteImagesDetected(t *testing.T)   // <img src="https://t.example/p.gif"> → HasRemoteImages true
func TestDocumentCSP(t *testing.T)            // Document(r,false) contains "img-src data:;" ; Document(r,true) contains "img-src data: https: http:"
func TestAttachments(t *testing.T)            // attachment.eml → [{0,"Rechnung.pdf","application/pdf",size>0}]; ExtractAttachment(raw,0) bytes equal original
func TestEncodedSubject(t *testing.T)         // "=?UTF-8?Q?Bestellbest=C3=A4tigung?=" → "Bestellbestätigung"
```
- [ ] **Step 2:** `go test ./internal/render/` → FAIL.
- [ ] **Step 3:** Implement with `github.com/emersion/go-message/mail` (import `_ "github.com/emersion/go-message/charset"`).
- [ ] **Step 4:** `go test ./internal/render/` → PASS.
- [ ] **Step 5:** Commit `feat(render): safe mail rendering`.

---

### Task 8: sync — folder reconcile, per-mailbox syncer, manager

**Files:**
- Create: `internal/sync/folder.go`, `syncer.go`, `manager.go`, `sync_test.go`, `testserver_test.go` (shared in-process IMAP server helper)

**Interfaces:**
- Consumes: `store.*` (Task 5), `imapclient.*` (Task 6), `secret.Box` (Task 4), `errtext.Describe` (Task 4).
- Produces:
```go
type Events interface {
    MessagesAdded(accountID int64, msgs []store.Message, initial bool)
    MessagesRemoved(accountID int64)
    AccountChanged(accountID int64) // status/error/unread changed
}
type Options struct {
    PollInbox, PollJunk, IdleRestart, BackoffMin, BackoffMax time.Duration // 30s, 60s, 25m, 5s, 5m
    MaxAuthFailures, Keep, MaxParallel int                                // 3, 200, 8
    Dial func(ctx context.Context, cfg imapclient.Config) (*imapclient.Conn, error) // default imapclient.Dial
}
func DefaultOptions() Options

// one folder pass on an open, selected-capable connection
func SyncFolder(ctx context.Context, c *imapclient.Conn, st *store.Store, f store.Folder, keep int) (added []store.Message, removed bool, err error)

type Manager struct{ ... }
func NewManager(st *store.Store, box secret.Box, ev Events, opt Options) *Manager
func (m *Manager) Start(ctx context.Context)   // starts a syncer for every stored account
func (m *Manager) Add(accountID int64)
func (m *Manager) Remove(accountID int64)      // stops its syncer, waits for it to exit
func (m *Manager) Refresh()                    // all syncers run a pass now
func (m *Manager) Retry(accountID int64)       // resumes a paused syncer
func (m *Manager) Stop()
```
`SyncFolder` algorithm (fixed by spec):
1. `Select(f.Name)`; if `UIDValidity != f.UIDValidity` → `ResetFolder`.
2. `server := AllUIDs`; `local := FolderUIDs`. Delete `local − server` (set `removed`).
3. `candidates := server − local`, keep only the highest `keep` of all server UIDs; `FetchHeaders(candidates)` in chunks of 100; Message.Read = Header.Seen; Junk = f.Kind=="junk".
4. `InsertMessages`; `TrimFolder(keep)`; if `!f.Bootstrapped` → `SetBootstrapped`, and report `initial=true` to the caller.

Syncer loop per mailbox: open password via `box.Open`; dial (limited by a manager-wide semaphore of `MaxParallel` for the dial+first pass); `FindFolders` → `EnsureFolder` for inbox/junk; pass on both; then loop: `Idle(IdleRestart)` on INBOX (or sleep `PollInbox` if `!SupportsIdle()`), after wake run `SyncFolder(inbox)`; every `PollJunk` a separate short connection syncs junk. On auth error: `AuthFailures++`, `SetAccountError` with `errtext.Describe`; at `MaxAuthFailures` the syncer pauses until `Retry`. On other errors: `SetAccountError` (failures unchanged), close, wait backoff (doubling from BackoffMin to BackoffMax), reconnect. Successful login clears the error (`SetAccountError(id,0,"","")`). Every change emits the matching event.

- [ ] **Step 1: Write failing tests** (in-process server; small Options: PollInbox 100ms, PollJunk 100ms, IdleRestart 500ms, BackoffMin 50ms, BackoffMax 200ms):
```go
func TestSyncFolderInitial(t *testing.T)        // 3 msgs (one \Seen) → added 3, Read flags copied, folder Bootstrapped
func TestSyncFolderKeepLimit(t *testing.T)      // 250 msgs, keep 200 → 200 rows, lowest UID stored = 51
func TestSyncFolderRemoved(t *testing.T)        // expunge 1 on server → removed true, row gone
func TestSyncFolderUIDValidityChange(t *testing.T) // recreate mailbox (new UIDVALIDITY) → old rows gone, new ones inserted
func TestSyncFolderEmptyAndNoJunk(t *testing.T) // empty INBOX, no Spam mailbox → no error, no junk folder row
func TestManagerNewMailViaIdle(t *testing.T)    // Start; append to INBOX → MessagesAdded(initial=false) within 2s with that subject
func TestManagerJunkPolled(t *testing.T)        // append to "Spam" → MessagesAdded with Junk=true within 2s
func TestManagerReconnectNoDuplicates(t *testing.T) // Dial fails twice (network) then succeeds; server has 2 msgs → exactly 2 rows; then kill server conns, append 1 → 3 rows
func TestManagerAuthPauseAfter3(t *testing.T)   // wrong password → after 3 attempts AuthFailures==3 and no 4th dial within 500ms; UpdatePassword+Retry → connects
func TestManagerRemoveStops(t *testing.T)       // Remove returns; no further dials for that account
```
- [ ] **Step 2:** `go test ./internal/sync/` → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -race ./internal/sync/` → PASS.
- [ ] **Step 5:** Commit `feat(sync): IDLE-based mailbox sync`.

---

### Task 9: App bindings

**Files:**
- Modify: `app.go`, `main.go`
- Create: `app_test.go`

**Interfaces:**
- Consumes: everything above.
- Produces (bound to frontend; Wails generates `frontend/wailsjs/go/main/App.*` and `models.ts`):
```go
type AccountDTO struct { ID int64; Email, Initials, Color string; Unread int; ErrShort, ErrFull string; Paused bool }
type MessageDTO struct { ID, AccountID int64; AccountEmail, Initials, Color, FromName, FromAddr, Subject string; Date string /* RFC3339 */; Read, Junk bool }
type AttachmentDTO struct { Index int; Filename string; Size int64 }
type MessageView struct { ID int64; Subject, FromName, FromAddr, To, Date, AccountEmail string; Doc string; HasRemoteImages, ImagesShown bool; Attachments []AttachmentDTO }
type CheckRow struct { Line int; Email, Status /* "checking"|"ok"|"warn"|"error" */, Server /* "host:port" */, Message string; Count int; Token string }
type ManualServer struct { Host string; Port int; Security, Username string }

func (a *App) ListAccounts() ([]AccountDTO, error)
func (a *App) ListMessages(accountID int64) ([]MessageDTO, error) // limit 500
func (a *App) OpenMessage(id int64) (MessageView, error)           // fetch body if not cached (own short connection), MarkRead, images shown if sender allowed
func (a *App) ShowImages(id int64, always bool) (MessageView, error)
func (a *App) SaveAttachment(messageID int64, index int) error     // runtime.SaveFileDialog with DefaultFilename
func (a *App) OpenURL(url string) error                            // only http, https, mailto → runtime.BrowserOpenURL
func (a *App) CheckOne(email, password string, manual *ManualServer) (CheckRow, error)
func (a *App) CheckBatch(text string) ([]CheckRow, error)          // emits "batch:row" CheckRow per row as it changes; returns final rows
func (a *App) AddChecked(tokens []string) (int, error)             // adds pending accounts by token; returns count
func (a *App) RemoveAccount(id int64) error
func (a *App) UpdatePassword(id int64, password string) (CheckRow, error) // login test first; on ok store + Manager.Retry
func (a *App) Refresh()
func Initials(email string) string  // local part split on . _ - + → first letters of first two parts, upper; one part → first two letters
func ColorHex(i int) string         // palette from Global Constraints
```
Events emitted (Wails `runtime.EventsEmit`): `accounts:changed` (no payload), `messages:added` (`[]MessageDTO`), `messages:removed` (accountID), `batch:row` (`CheckRow`).
Check flow: `autoconfig.Detect` (or manual) → `imapclient.Dial` → `FindFolders` → `Select(inbox)` → Count = Messages. Status: ok → Message `Подключён · N писем`; auth error with providerID webde/gmx → `warn` (text from errtext); other errors → `error`. Successful checks keep `{email, sealed password, server, providerID}` in an in-memory map by random `Token` (10 min TTL); passwords are never sent back to the frontend. `CheckBatch` runs rows concurrently (max 8), rows from `batch.Parse` with non-OK status are returned immediately as `error` with `errtext.ForLine`. `OpenMessage` failures to fetch a body return an error the UI shows as `Не удалось загрузить письмо`.
`main.go`: `startup` opens store at `%APPDATA%\haikuclient\haikuclient.db` (`os.UserConfigDir()`), sets up `slog` to `haikuclient.log` (rotate at 5 MB → `.1`), starts Manager; `OnShutdown` stops Manager and closes store.

- [ ] **Step 1: Write failing tests** in `app_test.go`:
```go
func TestInitials(t *testing.T) // "anna.becker@web.de"→"AB", "m.wolf@gmx.de"→"MW", "kontakt@posteo.de"→"KO", "j_s-x@a.de"→"JS"
func TestColorHex(t *testing.T) // 0→"#7FA2FF", 7→"#F2A07B", 9→"#F0B357"
func TestOpenURLRejects(t *testing.T) // "javascript:alert(1)", "file:///C:/x" → error (call the pure validator `allowedURL(string) bool`)
func TestCheckAndAddFlow(t *testing.T) // App with temp store + in-process IMAP (manual server); CheckBatch("u@test.local:pw\nbad") → rows [ok, error "Не похоже на адрес:пароль"]; AddChecked(token) → 1; ListAccounts len 1
```
Expose test seams: `newApp(st *store.Store, box secret.Box, det detector, mgr manager)` with small interfaces `detector{Detect}` and `manager{Add,Remove,Refresh,Retry}` so tests don't need a Wails context (event emitting goes through an `emit func(name string, data ...any)` field, no-op in tests).
- [ ] **Step 2:** `go test . ` → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./...` → PASS; `wails generate module` → bindings regenerated without error.
- [ ] **Step 5:** Commit `feat: app bindings`.

---

### Task 10: Main window UI

**Files:**
- Create: `frontend/src/lib/api.ts`, `lib/time.ts`, `lib/time.test.ts`, `lib/ChipBar.svelte`, `lib/MessageList.svelte`, `lib/Reader.svelte`, `lib/ConfirmDialog.svelte`, `lib/EmptyState.svelte`
- Modify: `frontend/src/App.svelte`, `frontend/src/style.css`, `frontend/package.json` (vitest, `"test": "vitest run"`)

**Interfaces:**
- Consumes: Task 9 bindings and events.
- Produces: `formatListTime(iso: string, now: Date): string`; `api.ts` re-exports bindings with typed wrappers; `App.svelte` exposes `openAddDialog()` used by Task 11.

Layout follows mockup board «Итог · C в тёмных цветах» exactly: chip bar on `--panel` (wraps), list 440px left, reader right on `--panel`. Copy: `Все · N`, `+ Добавить`, list header `Все ящики` or the mailbox address, `обновлено только что` / `обновлено HH:MM`, `Показать картинки`, `Всегда для этого отправителя` (checkbox beside it), attachment `Сохранить`. Junk messages get a small `спам` label. Error chip shows `ErrShort` in `--error`; clicking it opens a popover with `ErrFull`, a password field and `Проверить снова` (calls `UpdatePassword`). Chip `×` → ConfirmDialog: title `Удалить {email}?`, text `Из haikuclient будут удалены ящик и сохранённые письма. На сервере ничего не изменится.`, buttons `Отмена` / `Удалить`. Empty state: `Добавьте первый ящик` + button `Добавить ящики`. Reader renders `MessageView.Doc` in `<iframe sandbox="allow-same-origin" srcdoc=...>` (no `allow-scripts`); on load attach a click listener to `iframe.contentDocument` that intercepts `<a>` clicks, `preventDefault`, and calls `OpenURL(href)`. Iframe height follows content (`contentDocument.body.scrollHeight` on load and on image load). Keyboard: ↑/↓ move selection in the list, Enter opens. All controls are real `<button>`/`<input>` with labels; icon-only buttons have `aria-label`.

`formatListTime`: same day → `HH:MM`; previous day → `вчера`; within 6 days → `пн вт ср чт пт сб вс`; else `DD.MM`; different year → `DD.MM.YY`.

- [ ] **Step 1: Write failing test** `time.test.ts`:
```ts
const now = new Date('2026-12-06T15:00:00')
expect(formatListTime('2026-12-06T14:32:00', now)).toBe('14:32')
expect(formatListTime('2026-12-05T08:15:00', now)).toBe('вчера')
expect(formatListTime('2026-12-01T10:00:00', now)).toBe('вт')
expect(formatListTime('2026-11-20T10:00:00', now)).toBe('20.11')
expect(formatListTime('2025-12-20T10:00:00', now)).toBe('20.12.25')
```
- [ ] **Step 2:** `cd frontend && npm test` → FAIL.
- [ ] **Step 3:** Implement `time.ts` and the components.
- [ ] **Step 4:** `npm test` → PASS; `npm run build` → no errors; `npm run check` (svelte-check) → 0 errors.
- [ ] **Step 5:** Screenshot check: `wails dev` is not possible headless; instead run `npm run dev` with a mock `api.ts` (`VITE_MOCK=1` switches to fixtures copied from the mockup data) and take a Playwright screenshot at 1280×800; compare by eye with the mockup board. Commit `feat(ui): main window`.

---

### Task 11: Add-mailboxes dialog

**Files:**
- Create: `frontend/src/lib/AddDialog.svelte`, `frontend/src/lib/parseHint.ts`
- Modify: `frontend/src/App.svelte`

**Interfaces:**
- Consumes: `CheckOne`, `CheckBatch`, `AddChecked`, event `batch:row`.

Follows mockup board «Добавление ящиков списком». Modal, 720px, title `Добавить ящики`, tabs `Один ящик` / `Списком` (last used tab remembered in `localStorage`).
- **Один ящик:** fields `Адрес`, `Пароль` (type=password), collapsible `Настроить вручную` (Сервер, Порт, Шифрование select `SSL/TLS`|`STARTTLS`, Логин — default the address); button `Добавить`. On ok → `AddChecked([token])`, close. On failure show the row message under the form.
- **Списком:** label `По одной строке: адрес:пароль. Сервер и порт определятся сами.`; a textarea in which the password part of each line is visually masked: implement as a transparent-text `<textarea>` over a mirrored `<div>` that renders `email` + `:••••••••` per line (caret and selection stay native). Button `Проверить`. Results list below, one row per line: status badge (`…` checking, `✓` ok, `!` warn, `×` error — colors `--text-2`, `--success`, `--accent`, `--error`), address, message, server in mono on the right. Footer: `Готово N из M · ящики с ошибкой не добавятся, строку можно исправить`; buttons `Отмена`, primary `Добавить N ящиков` (`Добавить 1 ящик` / `2–4 ящика` / `5+ ящиков` plural rules), disabled when N=0. After adding: successful lines are removed from the textarea, failed ones stay; button `Проверить снова` re-checks the remaining text.

- [ ] **Step 1: Write failing test** `parseHint.test.ts` for the Russian plural helper `mailboxesWord(n: number): string` (1→`ящик`, 2→`ящика`, 5→`ящиков`, 11→`ящиков`, 21→`ящик`, 22→`ящика`) and `maskLine(line: string): string` (`"a@x.de:pw"`→`"a@x.de:••••••••"`, `"nope"`→`"nope"`).
- [ ] **Step 2:** `npm test` → FAIL.
- [ ] **Step 3:** Implement helpers and the dialog.
- [ ] **Step 4:** `npm test && npm run check && npm run build` → pass. Playwright screenshot with mock API at 1280×800 next to the mockup board.
- [ ] **Step 5:** Commit `feat(ui): add-mailboxes dialog`.

---

### Task 12: Release build and manual verification

**Files:**
- Modify: `wails.json` (productName `haikuclient`, version `0.1.0`), `build/windows/icon.ico`, `README.md`
- Create: `docs/manual-test.md`

- [ ] **Step 1:** Icon: simple envelope glyph in `#F0B357` on `#16181B`, generated as 256px PNG → `build/appicon.png` (Wails derives `.ico`).
- [ ] **Step 2:** `wails build -platform windows/amd64 -clean -ldflags "-s -w"` → `build/bin/haikuclient.exe`; record its size (expect < 25 MB).
- [ ] **Step 3:** `docs/manual-test.md` — checklist for the owner on Windows: start exe on clean profile → empty state; add one web.de with IMAP off → hint shown; batch-add 5 real mailboxes (web.de, gmx.de, t-online.de, freenet.de, posteo.de); send a mail to one from a phone → appears within ~10 s; send to spam-prone address → appears with `спам` within ~60 s; open HTML newsletter → renders, images hidden until `Показать картинки`; click a link → opens in default browser; save an attachment; delete a mailbox → gone after restart; restart app → mailboxes and read state preserved; `%APPDATA%\haikuclient\haikuclient.db` contains no readable passwords (`findstr` on a known password finds nothing).
- [ ] **Step 4:** Push; CI workflow green, artifact `haikuclient.exe` downloadable.
- [ ] **Step 5:** Commit `chore: release 0.1.0 build`.
