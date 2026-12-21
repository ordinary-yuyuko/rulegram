const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 365 * 24 * 3600],
  ['month', 30 * 24 * 3600],
  ['day', 24 * 3600],
  ['hour', 3600],
  ['minute', 60],
  ['second', 1],
]

export function relativeTime(iso: string, locale: string, now = Date.now()): string {
  const diff = (Date.parse(iso) - now) / 1000
  const fmt = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' })
  for (const [unit, sec] of UNITS) {
    if (Math.abs(diff) >= sec || unit === 'second') return fmt.format(Math.round(diff / sec), unit)
  }
  return ''
}

export function minutesSince(iso: string, now = Date.now()): number {
  return Math.max(0, Math.floor((now - Date.parse(iso)) / 60_000))
}

const pad = (n: number) => String(n).padStart(2, '0')

export function dateTime(iso: string): string {
  const d = new Date(iso)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function dateTimeSeconds(iso: string): string {
  const d = new Date(iso)
  return `${dateTime(iso)}:${pad(d.getSeconds())}`
}

export function dayTime(iso: string, now = Date.now()): string {
  const d = new Date(iso)
  return new Date(now).toDateString() === d.toDateString() ? `${pad(d.getHours())}:${pad(d.getMinutes())}` : dateTime(iso)
}

const TOKEN_UNITS = [
  { at: 1e9, suffix: 'B' },
  { at: 1e6, suffix: 'M' },
  { at: 1e3, suffix: 'k' },
] as const
const TOKEN_DIGITS = 3

export function tokenCountToString(count: number, locale: string): string {
  const fmt = new Intl.NumberFormat(locale, { maximumFractionDigits: TOKEN_DIGITS })
  const scale = 10 ** TOKEN_DIGITS
  for (const u of TOKEN_UNITS) {
    if (Math.abs(count) < u.at) continue
    // Truncate instead of rounding so a count never shows as reaching the next unit (999,999,600 stays 999.999M).
    // Dividing by an integer step first keeps float error from truncating 4.096 down to 4.095.
    const scaled = Math.trunc(count / (u.at / scale)) / scale
    return `${fmt.format(scaled)}${u.suffix}`
  }
  return fmt.format(count)
}

