// A row under a table that sums up what it shows. Computed from the rows on the page: an answer that
// was cut short has no total to give, because a total of the first five hundred rows read as the
// total of all of them is the one number on the page that would be wrong.

import type { PanelTotals } from '@console/types'

export interface TotalsRow {
  /** One cell per column: a number for a numeric column, null for anything else. */
  values: (number | null)[]
}

/** Which columns hold numbers: every value present is a number, and at least one is present. */
export function numericColumns(rows: unknown[][], width: number): boolean[] {
  return Array.from({ length: width }, (_, column) => {
    let seen = false
    for (const row of rows) {
      const value = row[column]
      if (value === null || value === undefined || value === '') continue
      if (!Number.isFinite(Number(value))) return false
      seen = true
    }
    return seen
  })
}

/** The totals row, or nothing when there is nothing honest to say. */
export function totalsOf(
  rows: unknown[][],
  width: number,
  totals: PanelTotals | undefined,
  truncated: boolean,
  skip: (column: number) => boolean = () => false,
): TotalsRow | null {
  if (!totals || truncated || rows.length === 0) return null
  const numeric = numericColumns(rows, width)
  return {
    values: numeric.map((isNumber, column) => {
      if (!isNumber || skip(column)) return null
      const present = rows
        .map((row) => row[column])
        .filter((value) => value !== null && value !== undefined && value !== '')
        .map(Number)
      if (totals.fn === 'count') return present.length
      const sum = present.reduce((total, value) => total + value, 0)
      if (totals.fn === 'avg') return present.length ? sum / present.length : null
      return sum
    }),
  }
}

/** One value's share of its column's sum, 0–1, or null when there is no sum to share. */
export function shareOf(value: unknown, columnSum: number | null): number | null {
  if (columnSum === null || columnSum === 0) return null
  if (value === null || value === undefined || value === '') return null
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed / columnSum : null
}

/** Each column's sum, for shares: computed even when the totals row shows an average. */
export function columnSums(rows: unknown[][], width: number): (number | null)[] {
  const numeric = numericColumns(rows, width)
  return numeric.map((isNumber, column) => {
    if (!isNumber) return null
    return rows.reduce<number>((total, row) => {
      const value = row[column]
      if (value === null || value === undefined || value === '') return total
      return total + Number(value)
    }, 0)
  })
}
