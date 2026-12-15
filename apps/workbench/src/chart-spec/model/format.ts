// How a value coming back from a driver is written down, and the two places where there is no
// room to write all of it.

import { filterValueLabel } from '@console/components/dataset/fields/conditions'
import type { I18n } from '@console/i18n'
import type { DatasetQueryModel, DatasetShape } from '@console/types'
import { describeField, dimensionFieldOf } from './field'
import type { PanelFormat } from './spec'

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
function written(raw: number, format: PanelFormat | undefined, locale: string): string {
  // What a zero says is its own decision: a dash in a table of missing measurements, nothing in a
  // card where the number is already named. It is not a formatting of the digits.
  if (raw === 0 && format?.zero === 'dash') return '—'
  if (raw === 0 && format?.zero === 'blank') return ''
  // Accounting parentheses are a way of writing the sign, so the number inside them is the size.
  const parentheses = raw < 0 && format?.negative === 'parentheses'
  const signed = parentheses ? -raw : raw
  const unit = format?.unit ?? 'none'
  // A ratio is stored as a fraction and read as a percentage: 0.25 is 25%. Only a column that says
  // so is multiplied, so a panel saved before the choice existed keeps writing what it wrote.
  const value = unit === 'percent' && format?.percentScale === 'ratio' ? signed * 100 : signed
  // A shortened figure has no room for two decimals, and one is already too many at 1.2万.
  const short = unit === 'short' ? shortened(value, 'auto', locale) : { value, suffix: '' }
  const places = format?.decimals ?? (unit === 'short' ? 1 : 2)
  const prefix = format?.prefix ?? ''
  const suffix = format?.suffix ?? ''
  const body = `${short.value.toLocaleString(locale, {
    minimumFractionDigits: 0,
    maximumFractionDigits: places,
  })}${short.suffix}`
  let out: string
  if (unit === 'bytes') out = `${prefix}${bytes(value, places, format?.bytesMode ?? 'binary')}${suffix}`
  else if (unit === 'duration') out = `${prefix}${duration(value, places)}${suffix}`
  else if (unit === 'scientific') out = `${prefix}${value.toExponential(places)}${suffix}`
  // The currency sign leads, then whatever the column adds, then the number and its own unit.
  else if (unit === 'percent') out = `${prefix}${body}${suffix}%`
  else if (unit === 'currency') {
    out = `${currencySymbol(format?.currency ?? 'CNY', locale)}${prefix}${body}${suffix}`
  } else out = `${prefix}${body}${suffix}`
  if (parentheses) return `(${out})`
  // A plus is a statement the author made about the column, and it leads the unit rather than the
  // digits: +¥1,200, not ¥+1,200.
  if (raw > 0 && format?.sign === 'plus') return `+${out}`
  return out
}

/**
 * The format one column of a panel is written in.
 *
 * The column's own format is the author's decision about that column; the panel's is the default
 * for every column that has none. A dataset declares how a column is *stored* (a time's layout, an
 * epoch's unit), which says nothing about how a number should read, so it is not a step here.
 */
export function formatFor(
  key: string,
  panel: { viz?: { fields?: Record<string, PanelFormat> }; format?: PanelFormat },
): PanelFormat | undefined {
  const own = panel.viz?.fields?.[key]
  if (!own || Object.keys(own).length === 0) return panel.format
  return { ...panel.format, ...own }
}

/** A change as a reader reads one: a percentage with one decimal. The sign is the arrow's. */
export function change(ratio: number, locale = 'en', decimals = 1): string {
  const value = Math.abs(ratio * 100)
  return `${value.toLocaleString(locale, { minimumFractionDigits: decimals, maximumFractionDigits: decimals })}%`
}

/** A change of a rate, in percentage points. */
export function pointsText(points: number, locale = 'en', decimals = 1): string {
  const value = Math.abs(points)
  return `${value.toLocaleString(locale, { minimumFractionDigits: decimals, maximumFractionDigits: decimals })}pp`
}

/**
 * A number on an axis: short, and in the panel's unit when it has one. An axis of rates reads
 * `20%`, not `0.2`; an axis of money reads `¥10k`, not `10000`.
 */
export function axisText(value: number, format: PanelFormat | undefined, locale = 'en'): string {
  const unit = format?.unit ?? 'none'
  if (unit === 'none' || unit === 'short') return tick(value)
  if (unit === 'percent' || unit === 'scientific' || unit === 'duration' || unit === 'bytes') {
    return figure(value, { ...format, decimals: Math.min(format?.decimals ?? 0, 1) }, locale)
  }
  // Money on an axis is shortened like any other number, with its sign in front.
  const short = tick(value)
  return unit === 'currency' ? `${currencySymbol(format?.currency ?? 'CNY', locale)}${short}` : short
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
export function label(value: unknown, grain?: string): string {
  const text = cell(value)
  if (/^\d{4}-\d\d-\d\d(?:[T ]|$)/.test(text)) {
    if (grain === 'day' || grain === 'week') return text.slice(0, 10)
    if (grain === 'year') return text.slice(0, 4)
    if (grain === 'quarter') return `${text.slice(0, 4)} Q${Math.ceil(Number(text.slice(5, 7)) / 3)}`
    if (grain === 'month') return text.slice(0, 7)
  }
  const stamp = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})/.exec(text)
  if (!stamp) return text
  const midnight = stamp[2] === '00:00' && /^\d{4}-\d{2}-\d{2}[T ]00:00(:00)?(\.0+)?(Z|[+-]\d\d:\d\d)?$/.test(text)
  return midnight && !['hour', 'minute', 'second'].includes(grain ?? '') ? stamp[1] : `${stamp[1]} ${stamp[2]}`
}

// A projected boolean may arrive as text. Without field metadata only a column
// of native booleans is safe to translate, since a literal "true" can be a tag.
export function booleanLabels(
  rows: unknown[][], column: number, expr: DatasetQueryModel | undefined, shape: DatasetShape | undefined, t: I18n['t'],
) {
  const field = dimensionFieldOf(expr)
  const type = field && describeField(shape, field.path).at(-1)?.column.type
  const isBoolean = type ? type === 'boolean' : rows.every((row) => row[column] == null || typeof row[column] === 'boolean')
  if (isBoolean) return (value: unknown) => filterValueLabel(cell(value), 'boolean', t)
}

/** Use the full value when shortening time labels would merge distinct chart categories. */
export function categoryLabels(values: unknown[], grain?: string): (value: unknown) => string {
  const firstByLabel = new Map<string, string>()
  const ambiguous = new Set<string>()
  for (const value of values) {
    const raw = cell(value)
    const short = label(raw, grain)
    const first = firstByLabel.get(short)
    if (first === undefined) firstByLabel.set(short, raw)
    else if (first !== raw) ambiguous.add(short)
  }
  return (value) => {
    const short = label(value, grain)
    return ambiguous.has(short) ? cell(value) : short
  }
}

/** A big number is shortened rather than wrapped. */
export function tick(value: number): string {
  const size = Math.abs(value)
  if (size >= 1_000_000) return `${(value / 1_000_000).toFixed(size >= 10_000_000 ? 0 : 1)}M`
  if (size >= 10_000) return `${(value / 1_000).toFixed(0)}k`
  if (Number.isInteger(value)) return String(value)
  return value.toFixed(size >= 100 ? 0 : 1)
}
