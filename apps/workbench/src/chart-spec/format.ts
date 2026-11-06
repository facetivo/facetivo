// How a value coming back from a driver is written down, and the two places where there is no
// room to write all of it.

import type { NumberFormat } from '@console/types'

/** One blank for every blank: never `NaN`, `undefined`, `null`, an empty cell or an infinity. */
export const BLANK = '-'

const DECIMALS: Record<NumberFormat['kind'], number> = {
  number: 2,
  integer: 0,
  currency: 2,
  percent: 2,
  ratio: 2,
  pp: 1,
  signedPercent: 0,
}

/** Whether a cell has nothing to say. Text that is not a number is not blank — it is a name. */
export function isBlank(value: unknown): boolean {
  if (value === null || value === undefined) return true
  if (typeof value === 'number') return !Number.isFinite(value)
  const text = typeof value === 'string' ? value.trim() : String(value).trim()
  return (
    text === '' ||
    text === 'NaN' ||
    text === 'undefined' ||
    text === 'null' ||
    text === 'Infinity' ||
    text === '-Infinity'
  )
}

export function cell(value: unknown): string {
  if (isBlank(value)) return BLANK
  if (typeof value === 'string') return value
  return String(value)
}

/**
 * A lone figure, as a person reads one.
 *
 * The API sends numerics as strings to keep every digit, which is right for arithmetic and wrong
 * for a card: `1119.5176991150442478` is a float artefact, not a measurement. What the digits
 * mean — money, a rate, a change — is the panel's to say in `format`; without one, two decimals
 * is where a figure stops saying anything more than that.
 */
export function figure(value: unknown, format?: NumberFormat): string {
  if (isBlank(value)) return BLANK
  const text = cell(value)
  const parsed = Number(text)
  if (!Number.isFinite(parsed)) return text
  if (!format) return parsed.toLocaleString(undefined, { maximumFractionDigits: 2 })

  const decimals = format.decimals ?? DECIMALS[format.kind]
  const scaled = format.kind === 'ratio' ? parsed * 100 : parsed
  // Money and point changes keep their decimals even when they are round (`$1.00`); a rate does
  // not, so `68.6%` is not padded into `68.60%`.
  const fixed = format.kind === 'currency' || format.kind === 'pp'
  const digits = (amount: number) =>
    new Intl.NumberFormat(undefined, {
      minimumFractionDigits: fixed ? decimals : 0,
      maximumFractionDigits: decimals,
    }).format(amount)

  switch (format.kind) {
    case 'currency': {
      const sign = scaled < 0 ? '-' : ''
      return `${sign}${format.currency ?? '$'}${digits(Math.abs(scaled))}`
    }
    case 'percent':
    case 'ratio':
      return `${digits(scaled)}%`
    case 'signedPercent':
      return `${scaled > 0 ? '+' : ''}${digits(scaled)}%`
    case 'pp':
      return `${digits(scaled)}pp`
    default:
      return digits(scaled)
  }
}

/**
 * Which way a change reads. Only a column that says what a rise means is coloured: CL is more is
 * better (spend, installs, ROAS), CLi is less is better (CPI). Zero has no direction.
 */
export function toneOf(value: unknown, format?: NumberFormat): 'good' | 'bad' | undefined {
  if (!format?.direction || isBlank(value)) return undefined
  const parsed = Number(cell(value))
  if (!Number.isFinite(parsed) || parsed === 0) return undefined
  const good = format.direction === 'CL' ? parsed > 0 : parsed < 0
  return good ? 'good' : 'bad'
}

/** The unit an axis writes after its shortened ticks, when the panel named one. */
export function suffixOf(format?: NumberFormat): string {
  if (!format) return ''
  if (format.kind === 'percent' || format.kind === 'ratio' || format.kind === 'signedPercent') return '%'
  return format.kind === 'pp' ? 'pp' : ''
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
