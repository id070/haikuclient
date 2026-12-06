import { describe, expect, it } from 'vitest'
import { formatClock, formatListTime, formatReaderDate } from './time'

const now = new Date('2026-12-06T15:00:00')

describe('formatListTime', () => {
  it('follows the brief', () => {
    expect(formatListTime('2026-12-06T14:32:00', now)).toBe('14:32')
    expect(formatListTime('2026-12-05T08:15:00', now)).toBe('вчера')
    expect(formatListTime('2026-12-01T10:00:00', now)).toBe('вт')
    expect(formatListTime('2026-11-20T10:00:00', now)).toBe('20.11')
    expect(formatListTime('2025-12-20T10:00:00', now)).toBe('20.12.25')
  })

  it('pads single digits and handles edges', () => {
    expect(formatListTime('2026-12-06T09:05:00', now)).toBe('09:05')
    expect(formatListTime('2026-11-30T10:00:00', now)).toBe('пн')
    expect(formatListTime('2026-11-29T10:00:00', now)).toBe('29.11')
    expect(formatListTime('2026-01-02T10:00:00', now)).toBe('02.01')
    expect(formatListTime('', now)).toBe('')
    expect(formatListTime('not a date', now)).toBe('')
  })
})

describe('formatReaderDate', () => {
  it('names today and yesterday, otherwise a date', () => {
    expect(formatReaderDate('2026-12-06T13:05:00', now)).toBe('сегодня, 13:05')
    expect(formatReaderDate('2026-12-05T08:15:00', now)).toBe('вчера, 08:15')
    expect(formatReaderDate('2026-11-20T10:00:00', now)).toBe('20 ноября, 10:00')
    expect(formatReaderDate('2025-03-01T10:00:00', now)).toBe('1 марта 2025, 10:00')
    expect(formatReaderDate('', now)).toBe('')
  })
})

describe('formatClock', () => {
  it('is HH:MM', () => {
    expect(formatClock(new Date('2026-12-06T07:03:00'))).toBe('07:03')
  })
})
