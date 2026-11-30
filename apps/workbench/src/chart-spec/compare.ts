// Year on year and period on period, as a reader sees them.
//
// The server answers the panel twice — over the board's period and over the one it is compared
// with — and lines the rows up. What is left here is arithmetic: the change between two numbers,
// which way it went, and whether that way is good news for this metric.

import type { CompareGood, PanelCompare, PanelCompareAnswer } from '@console/types'
import type { PanelFormat } from './spec'

export type CompareKind = 'yoy' | 'previous'

/** One comparison of one number. `ratio` is null when there is nothing honest to compute. */
export interface Change {
  kind: CompareKind
  ratio: number | null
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
  if (value === null || value === undefined || value === '') return null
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
    const earlier = answer.previous?.[kind]?.[row] ?? null
    const now = answer.current.rows[row]?.[column]
    if (scale !== null) {
      const points = earlier ? pointsOf(now, earlier[column], scale) : null
      return { kind, ratio: null, points, direction: directionOf(points), tone: toneOf(points, good) }
    }
    const ratio = earlier ? changeOf(now, earlier[column]) : null
    return { kind, ratio, direction: directionOf(ratio), tone: toneOf(ratio, good) }
  })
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

interface SelectEntry {
  key?: string
  expr?: { kind?: string; name?: string; grain?: string }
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
  question?: Record<string, unknown>
  viz: { compare?: PanelCompare }
}): { timeField: string; timeKey?: string; grain?: string; keys?: string[]; kinds: string[] } {
  const compare = panel.viz.compare
  if (!compare) return { timeField: '', kinds: [] }
  if (panel.sql) {
    return {
      timeField: compare.timeField,
      timeKey: compare.timeField,
      grain: compare.grain || 'day',
      kinds: compare.kinds,
    }
  }
  const select = (Array.isArray(panel.question?.select) ? panel.question.select : []) as SelectEntry[]
  const group = (Array.isArray(panel.question?.group) ? panel.question.group : []) as number[]
  const grouped = group
    .map((position) => select[position - 1])
    .filter((one): one is SelectEntry => Boolean(one?.key))
  const time = grouped.find((one) => one.expr?.kind === 'column' && one.expr.name === compare.timeField)
  return {
    timeField: compare.timeField,
    ...(time ? { timeKey: time.key, grain: time.expr?.grain || 'day' } : {}),
    keys: grouped.filter((one) => one !== time).map((one) => one.key as string),
    kinds: compare.kinds,
  }
}
