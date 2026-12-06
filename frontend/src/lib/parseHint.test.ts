import { describe, expect, it } from 'vitest'
import { addLabel, mailboxesWord, maskLine, maskParts, parsePort, removeLines, rowMatchesLine } from './parseHint'

describe('mailboxesWord', () => {
  it.each([
    [0, 'ящиков'],
    [1, 'ящик'],
    [2, 'ящика'],
    [4, 'ящика'],
    [5, 'ящиков'],
    [11, 'ящиков'],
    [12, 'ящиков'],
    [14, 'ящиков'],
    [21, 'ящик'],
    [22, 'ящика'],
    [25, 'ящиков'],
    [111, 'ящиков'],
    [101, 'ящик'],
  ])('%i → %s', (n, word) => {
    expect(mailboxesWord(n)).toBe(word)
  })

  it('builds the add button label', () => {
    expect(addLabel(1)).toBe('Добавить 1 ящик')
    expect(addLabel(2)).toBe('Добавить 2 ящика')
    expect(addLabel(5)).toBe('Добавить 5 ящиков')
  })
})

describe('maskLine', () => {
  it('hides the password behind a fixed-length mask', () => {
    expect(maskLine('a@x.de:pw')).toBe('a@x.de:••••••••')
    expect(maskLine('a@x.de:a-much-longer-password')).toBe('a@x.de:••••••••')
  })

  it('leaves lines without a separator alone', () => {
    expect(maskLine('nope')).toBe('nope')
    expect(maskLine('')).toBe('')
  })

  it('uses the first of the separators the backend accepts', () => {
    expect(maskLine('a@x.de;p:w')).toBe('a@x.de;••••••••')
    expect(maskLine('a@x.de\tpw')).toBe('a@x.de\t••••••••')
    expect(maskLine('a@x.de:p;w')).toBe('a@x.de:••••••••')
  })

  it('shows no mask while the password is still empty', () => {
    expect(maskLine('a@x.de:')).toBe('a@x.de:')
  })

  it('never leaks any password character', () => {
    const line = 'a@x.de : Secret123'
    const [shown, masked] = maskParts(line)
    expect(shown + masked).not.toContain('Secret')
    expect(shown).toBe('a@x.de ')
    expect(masked).toBe(':••••••••')
  })

  it('drops a trailing carriage return', () => {
    expect(maskLine('a@x.de:pw\r')).toBe('a@x.de:••••••••')
  })
})

describe('removeLines', () => {
  it('removes 1-based lines and maps the rest to new numbers', () => {
    const { text, renumber } = removeLines('a:1\nb:2\n\nc:3\nd:4', new Set([1, 4]))
    expect(text).toBe('b:2\n\nd:4')
    expect(renumber(2)).toBe(1)
    expect(renumber(5)).toBe(3)
  })

  it('drops trailing blank lines', () => {
    expect(removeLines('a:1\nb:2\n\n', new Set([2])).text).toBe('a:1')
    expect(removeLines('a:1\n', new Set([1])).text).toBe('')
  })
})

describe('rowMatchesLine', () => {
  const text = 'a@x.de:pw\n\nB@Y.de ; pw2\nnope'
  it('accepts a row whose address equals its line address', () => {
    expect(rowMatchesLine(text, 1, 'a@x.de')).toBe(true)
    expect(rowMatchesLine(text, 3, 'b@y.de')).toBe(true)
    expect(rowMatchesLine(text, 4, 'nope')).toBe(true)
  })
  it('rejects rows from another list', () => {
    expect(rowMatchesLine(text, 1, 'old@x.de')).toBe(false)
    expect(rowMatchesLine(text, 2, '')).toBe(false)
    expect(rowMatchesLine(text, 5, 'x@x.de')).toBe(false)
    expect(rowMatchesLine(text, 0, 'a@x.de')).toBe(false)
  })
})

describe('parsePort', () => {
  it('accepts integers 1–65535 only', () => {
    expect(parsePort('993')).toBe(993)
    expect(parsePort(' 143 ')).toBe(143)
    expect(parsePort('65535')).toBe(65535)
    for (const s of ['', '0', '65536', '99.5', '1e3', 'abc', '-1', '+5']) expect(parsePort(s)).toBeNull()
  })
})
