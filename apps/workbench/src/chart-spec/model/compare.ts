// Year on year and period on period, as a reader sees them.
//
// The server answers the panel twice — over the board's period and over the one it is compared
// with — and lines the rows up. What is left here is arithmetic: the change between two numbers,
// which way it went, and whether that way is good news for this metric.

import type { CompareGood, CompareOffset, DatasetPanelQuestion, DatasetQuerySelect, PanelCompare, PanelCompareAnswer, PanelCompareQuery } from '@console/types'
import type { I18n, MessageKey } from '@console/i18n'
import type { PanelFormat } from './spec'
import { dimensionFieldOf } from './field'
import { change, figure, pointsText } from './format'

export type CompareKind = 'yoy' | 'previous'

const offsetLabels: Record<CompareOffset['unit'], MessageKey> = {
  day: 'dashboards.compareOffsetDay', week: 'dashboards.compareOffsetWeek', month: 'dashboards.compareOffsetMonth',
  quarter: 'dashboards.compareOffsetQuarter', year: 'dashboards.compareOffsetYear',
}

export function offsetUnits(grain?: string): CompareOffset['unit'][] {
  if (grain === 'year') return ['year']
  if (grain === 'quarter') return ['quarter', 'year']
  if (grain === 'month') return ['month', 'quarter', 'year']
  if (grain === 'week') return ['week']
  return ['day', 'week', 'month', 'quarter', 'year']
}

export function comparisonName(kind: CompareKind, offset: CompareOffset | undefined, t: I18n['t']) {
  if (kind === 'yoy') return t('dashboards.compareYoY')
  return offset ? t(offsetLabels[offset.unit], { count: offset.count }) : t('dashboards.comparePrevious')
}

type Period = NonNullable<PanelCompareAnswer['periods']>[string]

/** Calendar ranges in the controls include the last day. The service returns an exclusive boundary by default. */
export function periodText(period: Period) {
  const dateOnly = (value: string) => /^\d{4}-\d\d-\d\d$/.test(value) &&
    Number.isFinite(Date.parse(value)) && new Date(value).toISOString().slice(0, 10) === value
  if (dateOnly(period.from) && dateOnly(period.to)) {
    const day = (date: string, shift: number) => new Date(Date.parse(date) + shift * 86400000).toISOString().slice(0, 10)
    const start = day(period.from, period.fromExclusive ? 1 : 0)
    const end = day(period.to, period.toInclusive ? 0 : -1)
    if (start <= end) return start === end ? start : `${start} – ${end}`
  }
  return `${period.fromExclusive ? '(' : '['}${period.from}, ${period.to}${period.toInclusive ? ']' : ')'}`
}

/** One comparison of one number. `ratio` is null when there is nothing honest to compute. */
export interface Change {
  kind: CompareKind
  ratio: number | null
  offset?: CompareOffset
  baseline: number | null
  difference: number | null
  display?: PanelCompare['display']
  decimals?: number
  /**
   * For a rate, the difference in percentage points instead of a ratio: a margin going from 20% to
   * 22% is "+2 pp", and "+10%" would be a number nobody means.
   */
  points?: number | null
  /** Which way the number moved: up, down, or not at all. */
  direction: 'up' | 'down' | 'flat' | null
  /** What that movement means for this metric. */
  tone: 'good' | 'bad' | 'neutral'
}

function number(value: unknown): number | null {
  if ((typeof value !== 'string' && typeof value !== 'number') || String(value).trim() === '') return null
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : null
}

/**
 * The change from `before` to `now`, as a share of `before`.
 *
 * A period with nothing in it, or with zero, has no share to give: 0 → 5 is not "infinitely more",
 * and writing 0% for it would say nothing changed.
 */
export function changeOf(now: unknown, before: unknown): number | null {
  const current = number(now)
  const previous = number(before)
  if (current === null || previous === null || previous === 0) return null
  return (current - previous) / Math.abs(previous)
}

/** Whether a change is good news. A metric that should fall is good when it falls. */
export function toneOf(ratio: number | null, good: CompareGood): Change['tone'] {
  if (ratio === null || ratio === 0 || good === 'neutral') return 'neutral'
  const rose = ratio > 0
  return rose === (good === 'up') ? 'good' : 'bad'
}

export function directionOf(ratio: number | null): Change['direction'] {
  if (ratio === null) return null
  if (ratio > 0) return 'up'
  if (ratio < 0) return 'down'
  return 'flat'
}

/** The good direction of a metric, as the panel's compare says, defaulting to "up is good". */
export function goodOf(compare: PanelCompare | undefined, key: string): CompareGood {
  return compare?.metrics.find((one) => one.key === key)?.good ?? 'up'
}

/**
 * How many percentage points one unit of a rate is, when the column is a rate: 100 for a fraction
 * written as a percentage, 1 for a number that already is one. Null for anything else.
 */
export function pointsScale(format: PanelFormat | undefined): number | null {
  if (format?.unit !== 'percent') return null
  return format.percentScale === 'ratio' ? 100 : 1
}

/** The difference between two rates in percentage points, or nothing when either is missing. */
export function pointsOf(now: unknown, before: unknown, scale: number): number | null {
  const current = number(now)
  const previous = number(before)
  if (current === null || previous === null) return null
  return (current - previous) * scale
}

/**
 * Every comparison of one cell: the current answer's row and column, against each earlier period's
 * row lined up with it. `scale` turns a rate's comparison into percentage points.
 */
export function changesAt(
  answer: PanelCompareAnswer,
  compare: PanelCompare,
  row: number,
  column: number,
  scale: number | null = null,
): Change[] {
  const key = answer.current.columns[column]
  const good = goodOf(compare, key)
  return compare.kinds.map((kind) => {
    const baseline = number(answer.previous?.[kind]?.[row]?.[column])
    const now = number(answer.current.rows[row]?.[column])
    const difference = now !== null && baseline !== null ? now - baseline : null
    const { display, decimals, offset } = compare
    const points = scale !== null && display !== 'relative' && display !== 'baseline' ? pointsOf(now, baseline, scale) : undefined
    const ratio = points === undefined ? changeOf(now, baseline) : null
    const amount = display === 'baseline' ? null : points !== undefined ? points : display === 'difference' ? difference : ratio
    return { kind, ratio, points, baseline, difference, display, decimals, offset,
      direction: directionOf(amount), tone: toneOf(amount, good) }
  })
}

/** The same change label is used in cards, table cells, and canvas tooltips. */
export function changeText(one: Change, locale: string, format?: PanelFormat): string | undefined {
  if (one.display === 'baseline') return one.baseline === null ? undefined : figure(one.baseline, { ...format, zero: undefined }, locale)
  if (one.points !== undefined) return one.points === null ? undefined : pointsText(one.points, locale, one.decimals)
  if (one.display === 'difference') {
    if (one.difference === null) return
    return figure(Math.abs(one.difference), { ...format, sign: undefined, zero: undefined, decimals: one.decimals ?? format?.decimals }, locale)
  }
  return one.ratio === null ? undefined : change(one.ratio, locale, one.decimals)
}

export function changeArrow(one: Change) {
  if (!one.direction) return ''
  return one.direction === 'up' ? '▲' : one.direction === 'down' ? '▼' : '–'
}

/** The columns a comparison follows: the metrics the panel named, in the answer's order. */
export function comparedColumns(columns: string[], compare: PanelCompare | undefined): number[] {
  if (!compare || compare.kinds.length === 0) return []
  const keys = new Set(compare.metrics.map((one) => one.key))
  return columns.flatMap((name, at) => (keys.has(name) ? [at] : []))
}

/** Whether a compare is asked at all: a time column, at least one kind, at least one number. */
export function compareActive(compare: PanelCompare | undefined): compare is PanelCompare {
  return Boolean(
    compare && compare.timeField && compare.kinds.length > 0 && compare.metrics.length > 0,
  )
}

/**
 * What the server is asked to compare, read off the panel itself.
 *
 * A panel over a dataset says which of its selections name a row — the ones it groups by — and
 * whether one of them is the time column cut into buckets; those are the keys a row of the earlier
 * period is matched on. A statement says nothing about itself, so its time column is a column of
 * its answer and the server reads the rest off the rows.
 */
export function compareRequest(panel: {
  sql?: string
  question?: DatasetPanelQuestion
  viz: { compare?: PanelCompare }
}): PanelCompareQuery {
  const compare = panel.viz.compare
  if (!compare) return { timeField: '', kinds: [] }
  const offset = compare.offset && compare.kinds.includes('previous') ? { offset: compare.offset } : {}
  if (panel.sql) {
    return {
      ...offset,
      timeField: compare.timeField,
      timeKey: compare.timeField,
      grain: compare.grain || 'day',
      kinds: compare.kinds,
    }
  }
  const select = panel.question?.select ?? []
  const group = panel.question?.group ?? []
  const grouped = group
    .map((position) => select[position - 1])
    .filter((one): one is DatasetQuerySelect => Boolean(one?.key))
  const time = grouped.find((one) => dimensionFieldOf(one.expr)?.path === compare.timeField)
  return {
    ...offset,
    timeField: compare.timeField,
    ...(time ? { timeKey: time.key, grain: dimensionFieldOf(time.expr)?.grain || 'day' } : {}),
    keys: grouped.filter((one) => one !== time).map((one) => one.key),
    kinds: compare.kinds,
  }
}
