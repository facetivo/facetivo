// How a value coming back from a driver is written down, and the two places where there is no
// room to write all of it.

import type { PanelFormat } from './spec'
import type { NumberFormat } from '@console/lib/number-format'

/** Display only: never writes normalized or rounded values back to the answer or chart data. */
export function dashboardFigure(value: unknown, format?: NumberFormat, locale = 'en'): string {
  const text = cell(value)
  if (!text.trim() || /^(NaN|undefined|null|[+-]?Infinity)$/i.test(text.trim())) return '-'
  const parsed = Number(text)
  if (!Number.isFinite(parsed)) return text
  const unit = format?.unit ?? 'none'
  const places = format?.decimals ?? (unit === 'pp' ? 1 : unit === 'short' ? 1 : 2)
  if (unit === 'bytes') return bytes(parsed, places, format?.bytesMode ?? 'binary')
  if (unit === 'duration') return duration(parsed, places)
  if (unit === 'scientific') return parsed.toExponential(places)
  const scaled = (unit === 'percent' || unit === 'pp') && format?.scale === 'ratio' ? parsed * 100 : parsed
  const short = unit === 'short' ? shortened(scaled, 'auto', locale) : { value: scaled, suffix: '' }
  const body = new Intl.NumberFormat('en-US', {
    minimumFractionDigits: format?.fixedDecimals ? places : 0,
    maximumFractionDigits: places,
    signDisplay: format?.sign === 'always' ? 'exceptZero' : 'auto',
  }).format(Number(short.value.toFixed(places))) + short.suffix
  if (unit === 'currency') {
    const symbol = currencySymbol(format?.currency ?? 'USD', 'en-US')
    return /^[+-]/.test(body) ? `${body[0]}${symbol}${body.slice(1)}` : `${symbol}${body}`
  }
  return unit === 'percent' ? `${body}%` : unit === 'pp' ? `${body}pp` : body
}

/**
 * A lone figure, as a person reads one.
 *
 * The API sends numerics as strings to keep every digit, which is right for arithmetic and wrong
 * for a card: `1119.5176991150442478` is a float artefact, not a measurement. Two decimals is where
 * a figure stops saying anything more than that.
 */
export function figure(value: unknown, format?: PanelFormat, locale = 'en'): string {
  const text = cell(value)
  const parsed = Number(text)
  if (text.trim() === '' || !Number.isFinite(parsed)) return text
  return written(parsed, format, locale)
}

// A figure as this panel writes it down: shortened, then given its unit. Which is a decision about
// the panel — the same number is 1.2万 in a summary and 12,345.67 in a detail list.
function written(value: number, format: PanelFormat | undefined, locale: string): string {
  const unit = format?.unit ?? 'none'
  // A shortened figure has no room for two decimals, and one is already too many at 1.2万.
  const short = unit === 'short' ? shortened(value, 'auto', locale) : { value, suffix: '' }
  const places = format?.decimals ?? (unit === 'short' ? 1 : 2)
  if (unit === 'bytes') return bytes(value, places, format?.bytesMode ?? 'binary')
  if (unit === 'duration') return duration(value, places)
  if (unit === 'scientific') return value.toExponential(places)
  const body = `${short.value.toLocaleString(locale, {
    minimumFractionDigits: 0,
    maximumFractionDigits: places,
  })}${short.suffix}`
  if (unit === 'percent') return `${body}%`
  if (unit === 'currency') return `${currencySymbol(format?.currency ?? 'CNY', locale)}${body}`
  return body
}

// A size, in the units people read sizes in. Binary counts in 1024s because a byte count is a
// count; decimal counts in 1000s because a disk's spec sheet does. The lowercase k is the only
// thing that tells them apart on screen, which is the convention the rest of the world uses.
function bytes(value: number, places: number, mode: 'binary' | 'decimal'): string {
  const units =
    mode === 'binary' ? ['B', 'KB', 'MB', 'GB', 'TB', 'PB'] : ['B', 'kB', 'MB', 'GB', 'TB', 'PB']
  const base = mode === 'binary' ? 1024 : 1000
  let size = Math.abs(value)
  let step = 0
  while (size >= base && step < units.length - 1) {
    size /= base
    step += 1
  }
  const signed = value < 0 ? -size : size
  return `${signed.toFixed(step === 0 ? 0 : Math.min(places, 1))} ${units[step]}`
}

// A span, in the units people read spans in: 90 is "1m 30s", 5400 is "1h 30m".
function duration(value: number, places: number): string {
  const total = Math.abs(value)
  if (total < 1) return `${value.toFixed(places)}s`
  const parts: string[] = []
  const days = Math.floor(total / 86400)
  const hours = Math.floor((total % 86400) / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = total % 60
  if (days) parts.push(`${days}d`)
  if (hours) parts.push(`${hours}h`)
  if (minutes) parts.push(`${minutes}m`)
  if (seconds && parts.length < 2) {
    parts.push(`${Number.isInteger(seconds) ? seconds : seconds.toFixed(places)}s`)
  }
  return parts.join(' ')
}

/** The short form of a number, in the reader's own units: 万/亿 in Chinese, k/M/B elsewhere. */
function shortened(value: number, scale: string, locale: string): { value: number; suffix: string } {
  const size = Math.abs(value)
  const chinese = locale.toLowerCase().startsWith('zh')
  const pick = (unit: number, suffix: string) =>
    size >= unit ? { value: value / unit, suffix } : null
  switch (scale) {
    case 'k':
      return { value: value / 1e3, suffix: 'k' }
    case 'm':
      return { value: value / 1e6, suffix: 'M' }
    case 'b':
      return { value: value / 1e9, suffix: 'B' }
    case 'auto':
      return (
        (chinese ? pick(1e8, '亿') ?? pick(1e4, '万') : pick(1e9, 'B') ?? pick(1e6, 'M') ?? pick(1e3, 'k')) ?? {
          value,
          suffix: '',
        }
      )
    default:
      return { value, suffix: '' }
  }
}

function currencySymbol(currency: string, locale: string): string {
  try {
    const parts = new Intl.NumberFormat(locale, { style: 'currency', currency }).formatToParts(0)
    return parts.find((part) => part.type === 'currency')?.value ?? ''
  } catch {
    return ''
  }
}

/** A blank is a blank rather than the word "null". */
export function cell(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (typeof value === 'string') return value
  return String(value)
}

// An axis label is read at a glance and there is no room for it. A date arrives as a whole
// timestamp — the time is midnight when the column is a date, and the zone is the same for every
// point — so the part that never changes is dropped.
export function label(value: unknown): string {
  const text = cell(value)
  const stamp = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})/.exec(text)
  if (!stamp) return text
  const midnight = stamp[2] === '00:00' && /^\d{4}-\d{2}-\d{2}[T ]00:00(:00)?(\.0+)?Z?$/.test(text)
  return midnight ? stamp[1] : `${stamp[1]} ${stamp[2]}`
}

/** A big number is shortened rather than wrapped. */
export function tick(value: number): string {
  const size = Math.abs(value)
  if (size >= 1_000_000) return `${(value / 1_000_000).toFixed(size >= 10_000_000 ? 0 : 1)}M`
  if (size >= 10_000) return `${(value / 1_000).toFixed(0)}k`
  if (Number.isInteger(value)) return String(value)
  return value.toFixed(size >= 100 ? 0 : 1)
}
