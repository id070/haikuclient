const WEEKDAYS = ['вс', 'пн', 'вт', 'ср', 'чт', 'пт', 'сб']
const MONTHS = [
  'января', 'февраля', 'марта', 'апреля', 'мая', 'июня',
  'июля', 'августа', 'сентября', 'октября', 'ноября', 'декабря',
]
const DAY = 24 * 60 * 60 * 1000

const pad = (n: number) => String(n).padStart(2, '0')

function parse(iso: string): Date | null {
  if (!iso) return null
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? null : d
}

// Whole calendar days between the local dates of a and b (b - a).
function daysBetween(a: Date, b: Date): number {
  const da = new Date(a.getFullYear(), a.getMonth(), a.getDate())
  const db = new Date(b.getFullYear(), b.getMonth(), b.getDate())
  return Math.round((db.getTime() - da.getTime()) / DAY)
}

export function formatClock(d: Date): string {
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`
}

// Short time for the message list: 14:32, вчера, вт, 20.11, 20.12.25.
export function formatListTime(iso: string, now: Date): string {
  const d = parse(iso)
  if (!d) return ''
  const days = daysBetween(d, now)
  if (days === 0) return formatClock(d)
  if (days === 1) return 'вчера'
  if (days > 1 && days <= 6) return WEEKDAYS[d.getDay()]
  const dm = `${pad(d.getDate())}.${pad(d.getMonth() + 1)}`
  if (d.getFullYear() !== now.getFullYear()) return `${dm}.${String(d.getFullYear() % 100).padStart(2, '0')}`
  return dm
}

// Longer date for the reader header: сегодня, 13:05 / 20 ноября, 10:00.
export function formatReaderDate(iso: string, now: Date): string {
  const d = parse(iso)
  if (!d) return ''
  const days = daysBetween(d, now)
  let day: string
  if (days === 0) day = 'сегодня'
  else if (days === 1) day = 'вчера'
  else {
    day = `${d.getDate()} ${MONTHS[d.getMonth()]}`
    if (d.getFullYear() !== now.getFullYear()) day += ` ${d.getFullYear()}`
  }
  return `${day}, ${formatClock(d)}`
}
