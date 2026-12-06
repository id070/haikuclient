// Helpers for the "Списком" tab of the add dialog.

/** Russian plural of «ящик» for a count: 1 ящик, 2 ящика, 5 ящиков, 21 ящик. */
export function mailboxesWord(n: number): string {
  const n100 = Math.abs(n) % 100
  const n10 = n100 % 10
  if (n100 >= 11 && n100 <= 14) return 'ящиков'
  if (n10 === 1) return 'ящик'
  if (n10 >= 2 && n10 <= 4) return 'ящика'
  return 'ящиков'
}

export function addLabel(n: number): string {
  return `Добавить ${n} ${mailboxesWord(n)}`
}

const MASK = '••••••••'

/**
 * Splits a pasted line into the part shown as typed (the address) and the
 * masked rest (separator + fixed-length dots). The separator is the first of
 * ':' ';' tab, as in internal/batch. No password character is ever returned,
 * and the mask length does not reveal the password length.
 */
export function maskParts(line: string): [string, string] {
  line = line.replace(/\r$/, '')
  const i = line.search(/[:;\t]/)
  if (i < 0) return [line, '']
  const sep = line[i]
  return [line.slice(0, i), line.length > i + 1 ? sep + MASK : sep]
}

export function maskLine(line: string): string {
  return maskParts(line).join('')
}

/**
 * Removes the given 1-based lines from text (trailing blank lines are dropped
 * too) and returns a function that maps a kept old line number to its new one.
 */
export function removeLines(text: string, lines: Set<number>) {
  const kept: string[] = []
  const map = new Map<number, number>()
  text.split('\n').forEach((l, i) => {
    if (lines.has(i + 1)) return
    kept.push(l)
    map.set(i + 1, kept.length)
  })
  while (kept.length > 0 && kept[kept.length - 1].trim() === '') kept.pop()
  return { text: kept.join('\n'), renumber: (n: number) => map.get(n) ?? 0 }
}

/**
 * Whether a batch:row for 1-based `line` belongs to `text`: the line exists
 * and its address part (before the first ':' ';' tab, trimmed) equals the
 * row's address, ignoring case. Rows of an earlier, cancelled check carry no
 * batch id, so this is how they are told apart.
 */
export function rowMatchesLine(text: string, line: number, email: string): boolean {
  if (line < 1) return false
  const l = text.split('\n')[line - 1]
  if (l === undefined || l.trim() === '') return false
  return maskParts(l)[0].trim().toLowerCase() === email.trim().toLowerCase()
}

/** A port typed by the user: an integer 1–65535, else null. */
export function parsePort(s: string): number | null {
  s = s.trim()
  if (!/^\d{1,5}$/.test(s)) return null
  const n = Number(s)
  return n >= 1 && n <= 65535 ? n : null
}
