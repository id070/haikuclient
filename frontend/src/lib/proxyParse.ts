// Parsing of a proxy pasted into the host field of the proxy dialog.

export type ProxyType = 'none' | 'http' | 'socks5'

export interface ParsedProxy {
  type?: 'http' | 'socks5'
  host: string
  port?: number
  username?: string
  password?: string
}

export const DEFAULT_PORT: Record<'http' | 'socks5', number> = { http: 8080, socks5: 1080 }

function port(s: string): number | undefined {
  if (!/^\d{1,5}$/.test(s)) return undefined
  const n = Number(s)
  return n >= 1 && n <= 65535 ? n : undefined
}

function scheme(s: string): 'http' | 'socks5' | undefined | null {
  switch (s.toLowerCase()) {
    case 'http':
    case 'https':
      return 'http'
    case 'socks':
    case 'socks5':
    case 'socks5h':
      return 'socks5'
  }
  return null
}

// parseProxy understands
//   scheme://[user:pass@]host[:port]
//   [user:pass@]host:port
//   host:port:user:pass   (the usual proxy-list format)
//   [ipv6]:port
// and returns null for anything that is just a host name or not a proxy.
export function parseProxy(input: string): ParsedProxy | null {
  let s = input.trim()
  if (s === '' || /\s/.test(s)) return null
  const out: ParsedProxy = { host: '' }

  const m = /^([a-z][a-z0-9+.-]*):\/\/(.*)$/i.exec(s)
  if (m) {
    const t = scheme(m[1])
    if (t === null) return null
    out.type = t
    s = m[2].replace(/\/+$/, '')
  }

  const at = s.lastIndexOf('@')
  if (at >= 0) {
    const cred = s.slice(0, at)
    s = s.slice(at + 1)
    const c = cred.indexOf(':')
    out.username = decodeSafe(c >= 0 ? cred.slice(0, c) : cred)
    out.password = c >= 0 ? decodeSafe(cred.slice(c + 1)) : ''
  }

  const v6 = /^\[([0-9a-f:.]+)\](?::(\d+))?$/i.exec(s)
  if (v6) {
    out.host = v6[1]
    if (v6[2] !== undefined) {
      out.port = port(v6[2])
      if (out.port === undefined) return null
    }
    return out
  }

  const parts = s.split(':')
  if (parts.length === 1) {
    if (!m && at < 0) return null // a bare host name: nothing to split
    out.host = parts[0]
  } else if (parts.length === 2) {
    out.host = parts[0]
    out.port = port(parts[1])
    if (out.port === undefined) return null
  } else if (parts.length >= 4 && at < 0) {
    out.host = parts[0]
    out.port = port(parts[1])
    if (out.port === undefined) return null
    out.username = parts[2]
    out.password = parts.slice(3).join(':')
  } else {
    return null
  }
  if (out.host === '') return null
  return out
}

function decodeSafe(s: string): string {
  try {
    return decodeURIComponent(s)
  } catch {
    return s
  }
}
