// Fixtures for `VITE_MOCK=1 npm run dev` (screenshots and UI work without
// the Go backend). Loaded only from api.ts in dev mode.
import type { Account, Backend, CheckRow, Message, MessageView, ProxySettings } from './api'

const BOXES: [string, string, string, number, string, string][] = [
  // email, initials, color, unread, ErrShort, ErrFull
  ['anna.becker@web.de', 'AB', '#7FA2FF', 3, '', ''],
  ['m.wolf@gmx.de', 'MW', '#F0B357', 4, '', ''],
  ['j.schmidt@freenet.de', 'JS', '#5FD0B8', 2, '', ''],
  ['kontakt@posteo.de', 'KP', '#C9A2FF', 0, '', ''],
  ['bernd.h@web.de', 'BH', '#FF9DB8', 0, 'IMAP выкл.',
    'Неверный пароль или выключен IMAP. Включите IMAP: Einstellungen → POP3/IMAP Abruf'],
  ['lena.k@t-online.de', 'LK', '#9BD46A', 0, 'пароль',
    'Неверный пароль. Нужен отдельный пароль для почтовых программ (E-Mail-Passwort), а не пароль от входа в Kundencenter'],
]

const COLORS = ['#7FA2FF', '#F0B357', '#5FD0B8', '#C9A2FF', '#FF9DB8', '#9BD46A', '#6FD3F0', '#F2A07B']

// CheckBatch results by address: [delay ms, row fields]. Any other valid
// address is ok after 700 ms; the password is never looked at.
const BATCH: Record<string, [number, Partial<CheckRow>]> = {
  'anna.becker@web.de': [500, { Status: 'ok', Server: 'imap.web.de:993', Message: 'Подключён · 128 писем', Count: 128 }],
  'm.wolf@gmx.de': [800, { Status: 'ok', Server: 'imap.gmx.net:993', Message: 'Подключён · 46 писем', Count: 46 }],
  'bernd.h@web.de': [1100, { Status: 'warn', Server: 'imap.web.de:993',
    Message: 'Неверный пароль или выключен IMAP. Включите IMAP: Einstellungen → POP3/IMAP Abruf' }],
  'lena.k@t-online.de': [1300, { Status: 'error', Server: 'secureimap.t-online.de:993',
    Message: 'Неверный пароль. Нужен отдельный пароль для почтовых программ (E-Mail-Passwort), а не пароль от входа в Kundencenter' }],
  'j.schmidt@freenet.de': [6000, { Status: 'ok', Server: 'mx.freenet.de:993', Message: 'Подключён · 211 писем', Count: 211 }],
}

// from, subject, days ago, HH:MM, mailbox, unread, junk
const MAILS: [string, string, number, string, string, boolean, boolean][] = [
  ['Nordpaket', 'Ihr Paket kommt heute zwischen 15 und 18 Uhr', 0, '14:32', 'm.wolf@gmx.de', true, false],
  ['Kaffeerösterei Nord', 'Bestellbestätigung Nr. 20418', 0, '13:05', 'anna.becker@web.de', true, false],
  ['Stadtbibliothek', 'Leihfrist endet in 3 Tagen', 0, '11:48', 'j.schmidt@freenet.de', true, false],
  ['Wohnungsbörse', 'Neue Angebote für Ihre Suche', 0, '10:20', 'anna.becker@web.de', false, true],
  ['Bürgeramt Termine', 'Terminbestätigung 18.12., 09:40', 1, '16:10', 'm.wolf@gmx.de', false, false],
  ['Fitnesswerk', 'Ihr Kursplan für Dezember', 1, '08:15', 'kontakt@posteo.de', false, false],
  ['Stromwerk Nord', 'Ihre Jahresabrechnung ist da', 4, '09:30', 'j.schmidt@freenet.de', false, false],
  ['Stadtbibliothek', 'Ihre Vormerkung ist abholbereit', 4, '08:02', 'j.schmidt@freenet.de', false, false],
  ['Nordpaket', 'Paket wurde zugestellt', 5, '17:45', 'kontakt@posteo.de', false, false],
]

const LETTER = `<div style="background:#3B2A20;color:#F3E9DC;padding:20px 26px;font-size:21px;font-family:Georgia,serif;border-radius:6px 6px 0 0">Kaffeerösterei Nord</div>
<div style="padding:22px 26px;font-size:15px;line-height:1.55;font-family:Georgia,serif;color:#2A2622">
<p style="margin:0 0 12px">Hallo Anna,</p>
<p style="margin:0 0 16px">vielen Dank für Ihre Bestellung. Wir rösten Ihren Kaffee frisch und versenden ihn innerhalb von zwei Werktagen.</p>
<div style="font-family:Arial,sans-serif;font-size:14px;border-top:1px solid #E6DED4">
<div style="display:flex;justify-content:space-between;padding:9px 0;border-bottom:1px solid #E6DED4"><span>Hausmischung, 500 g</span><span>14,90 €</span></div>
<div style="display:flex;justify-content:space-between;padding:9px 0;border-bottom:1px solid #E6DED4"><span>Espresso Sidamo, 250 g</span><span>9,50 €</span></div>
<div style="display:flex;justify-content:space-between;padding:9px 0;font-weight:700"><span>Gesamt</span><span>24,40 €</span></div>
</div>
<a href="https://example.com/sendung" style="display:inline-block;margin-top:14px;background:#3B2A20;color:#F3E9DC;padding:10px 18px;border-radius:4px;text-decoration:none;font-family:Arial,sans-serif;font-size:14px">Sendung verfolgen</a>
</div>`

// Same wrapper as internal/render/document.go.
function doc(body: string): string {
  return `<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:">
<base target="_blank"><style>body{margin:0;padding:16px;background:#fff;color:#111;font-family:Arial,sans-serif}img{max-width:100%;height:auto}</style>
</head><body>${body}</body></html>`
}

function plain(m: Message): string {
  return doc(`<p>${m.FromName} — ${m.Subject}</p><p>Testtext.</p>`)
}

const NO_PROXY: ProxySettings = { Type: 'none', Host: '', Port: 0, Username: '', Password: '', HasPassword: false, Broken: false }

export function createMock(): Backend {
  let proxy: ProxySettings = { ...NO_PROXY }
  const listeners = new Map<string, Set<(...d: any[]) => void>>()
  const emit = (ev: string, ...d: any[]) => listeners.get(ev)?.forEach((cb) => cb(...d))
  const delay = <T>(v: T, ms = 120) => new Promise<T>((r) => setTimeout(() => r(v), ms))

  let accounts: Account[] = BOXES.map(([Email, Initials, Color, Unread, ErrShort, ErrFull], i) => ({
    ID: i + 1, Email, Initials, Color, Unread, ErrShort, ErrFull, Paused: ErrShort !== '',
  }))
  const byEmail = (e: string) => accounts.find((a) => a.Email === e)!
  const now = new Date()
  let messages: Message[] = MAILS.map(([FromName, Subject, ago, hm, box, unread, Junk], i) => {
    const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() - ago, +hm.slice(0, 2), +hm.slice(3))
    if (d > now) d.setTime(now.getTime() - (i + 1) * 60000)
    const a = byEmail(box)
    return {
      ID: i + 1, AccountID: a.ID, AccountEmail: a.Email, Initials: a.Initials, Color: a.Color,
      FromName, FromAddr: `info@${FromName.toLowerCase().replace(/[^a-z]/g, '')}.de`,
      Subject, Date: d.toISOString(), Read: !unread, Junk,
    }
  })
  const allowed = new Set<string>()
  const pending = new Map<string, string>() // token -> email
  let tokenSeq = 0

  function view(id: number, images: boolean): MessageView {
    const m = messages.find((x) => x.ID === id)
    if (!m) throw 'Не удалось загрузить письмо'
    const isLetter = m.FromName === 'Kaffeerösterei Nord'
    return {
      ID: m.ID, Subject: m.Subject, FromName: m.FromName, FromAddr: m.FromAddr, To: m.AccountEmail,
      Date: m.Date, AccountEmail: m.AccountEmail,
      Doc: isLetter ? doc(LETTER) : plain(m),
      HasRemoteImages: isLetter, ImagesShown: images || allowed.has(m.FromAddr),
      Attachments: isLetter ? [{ Index: 0, Filename: 'Rechnung-20418.pdf', Size: 48213 }] : [],
    } as MessageView
  }

  const row = (email: string, extra: Partial<CheckRow>): CheckRow =>
    ({ Line: 1, Email: email, Status: 'ok', Server: 'imap.example.de:993', Message: '', Count: 0, Token: '', ...extra }) as CheckRow

  return {
    async AddChecked(tokens) {
      let n = 0
      for (const t of tokens) {
        const email = pending.get(t)
        pending.delete(t)
        if (!email) continue
        n++
        // The fixture list reuses the existing boxes; count them, add nothing.
        if (accounts.some((a) => a.Email === email)) continue
        const color = COLORS.find((c) => !accounts.some((a) => a.Color === c)) ?? COLORS[0]
        const id = Math.max(0, ...accounts.map((a) => a.ID)) + 1
        const initials = email.slice(0, 2).toUpperCase()
        accounts.push({ ID: id, Email: email, Initials: initials, Color: color, Unread: 0, ErrShort: '', ErrFull: '', Paused: false } as Account)
      }
      if (n > 0) setTimeout(() => emit('accounts:changed'), 0)
      return delay(n, 400)
    },
    // Emits "checking" for every valid line at once, then each final row on
    // its own delay, like the backend. Rows of the add-dialog mockup.
    async CheckBatch(text) {
      const jobs: Promise<CheckRow>[] = []
      text.split('\n').forEach((raw, i) => {
        const line = raw.replace(/\r$/, '')
        if (line.trim() === '') return
        const sep = line.search(/[:;\t]/)
        const email = (sep < 0 ? line : line.slice(0, sep)).trim().toLowerCase()
        const pw = sep < 0 ? '' : line.slice(sep + 1).trim()
        const base = { Line: i + 1, Email: email }
        if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email) || pw === '') {
          const r = row(email, { ...base, Status: 'error', Server: '', Message: 'Не похоже на адрес:пароль' })
          emit('batch:row', r)
          jobs.push(Promise.resolve(r))
          return
        }
        emit('batch:row', row(email, { ...base, Status: 'checking', Server: '' }))
        const [ms, extra] = BATCH[email] ?? [700, { Server: `imap.${email.split('@')[1]}:993`, Message: 'Подключён · 12 писем', Count: 12 }]
        jobs.push(
          delay(null, ms).then(() => {
            const r = row(email, { ...base, ...extra })
            if (r.Status === 'ok') {
              r.Token = `tok-${++tokenSeq}`
              pending.set(r.Token, email)
            }
            emit('batch:row', r)
            return r
          }),
        )
      })
      return Promise.all(jobs)
    },
    // Password "bad" fails; anything else connects.
    async CheckOne(email, password, manual) {
      email = email.trim().toLowerCase()
      const Server = manual ? `${manual.Host}:${manual.Port || 993}` : `imap.${email.split('@')[1]}:993`
      if (accounts.some((a) => a.Email === email)) {
        return delay(row(email, { Status: 'error', Server: '', Message: 'Уже добавлен' }), 200)
      }
      if (password === 'bad') {
        return delay(row(email, { Status: 'error', Server, Message: 'Неверный пароль' }), 900)
      }
      const r = row(email, { Server, Message: 'Подключён · 12 писем', Count: 12, Token: `tok-${++tokenSeq}` })
      pending.set(r.Token, email)
      return delay(r, 900)
    },
    async ListAccounts() {
      return delay(accounts.map((a) => ({ ...a })) as Account[])
    },
    async ListMessages(accountID) {
      return delay(messages.filter((m) => accountID === 0 || m.AccountID === accountID).map((m) => ({ ...m })) as Message[])
    },
    async OpenMessage(id) {
      const m = messages.find((x) => x.ID === id)
      if (m && !m.Read) {
        m.Read = true
        const a = accounts.find((x) => x.ID === m.AccountID)
        if (a && a.Unread > 0) a.Unread--
        setTimeout(() => emit('accounts:changed'), 0)
      }
      return delay(view(id, false))
    },
    async CopyText(text) {
      await navigator.clipboard?.writeText(text)
      return true
    },
    async OpenURL(url) {
      console.info('OpenURL', url)
    },
    async Refresh() {
      for (const a of accounts) if (!a.Paused) setTimeout(() => emit('account:checked', a.ID), 900)
    },
    async RefreshAccount(id) {
      setTimeout(() => emit('account:checked', id), 900)
    },
    async RemoveAccount(id) {
      accounts = accounts.filter((a) => a.ID !== id)
      messages = messages.filter((m) => m.AccountID !== id)
      setTimeout(() => {
        emit('accounts:changed')
        emit('messages:removed', id)
      }, 0)
    },
    async SaveAttachment() {},
    async GetProxy() {
      return delay({ ...proxy, Password: '' })
    },
    async SetProxy(p) {
      await delay(null, 900)
      if (p.Type !== 'none' && p.Host === 'bad') throw 'Прокси недоступен'
      const keep = p.Password === '' && p.HasPassword && p.Username !== ''
      proxy = { ...p, Password: '', HasPassword: p.Username !== '' && (p.Password !== '' || keep), Broken: false }
      if (p.Type === 'none') proxy = { ...NO_PROXY }
    },
    async ShowImages(id, always) {
      const m = messages.find((x) => x.ID === id)
      if (always && m) allowed.add(m.FromAddr)
      return delay(view(id, true))
    },
    async UpdatePassword(id, password) {
      const a = accounts.find((x) => x.ID === id)!
      if (password !== 'ok') return delay(row(a.Email, { Status: 'error', Message: a.ErrFull }), 500)
      a.ErrShort = ''
      a.ErrFull = ''
      a.Paused = false
      setTimeout(() => emit('accounts:changed'), 0)
      return delay(row(a.Email, { Message: 'Подключён · 7 писем', Count: 7 }), 500)
    },
    on(ev, cb) {
      if (!listeners.has(ev)) listeners.set(ev, new Set())
      listeners.get(ev)!.add(cb)
      return () => listeners.get(ev)?.delete(cb)
    },
  }
}
