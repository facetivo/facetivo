import { useMemo, useState } from 'react'
import { Button } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { DatasetAnswer } from '@console/types'
import type { PanelFormat } from './spec'
import { figure } from './format'

// A table is the one thing here that can be longer than a conversation should be: a page at a time,
// with the range it is showing, so the foot accounts for rows somebody can actually reach.
const TABLE_ROWS = 50

// Sorting is a view of the answer, not a change to it: the rows are already here, and the order they
// arrived in is the one the statement asked for. So the third click puts that order back rather than
// leaving a sort nobody asked for on top of it.
type Sort = { column: number; descending: boolean } | null

/**
 * A table is the answer's columns under the names a reader should see.
 *
 * The headers come in already resolved: an answer carries keys (`revenue`, `ordered_on`), and
 * turning one into "Revenue" is three lookups deep — the panel's own label, the dataset column's
 * display name, the key itself — which is a decision about the panel rather than about the table.
 */
export function Table({
  answer,
  headers,
  format,
  locale,
}: {
  answer: DatasetAnswer
  headers: string[]
  /** How this panel writes its numbers: shortening and unit belong to the panel, not the column. */
  format?: PanelFormat
  locale?: string
}) {
  const { t, locale: uiLocale } = useI18n()
  const [page, setPage] = useState(0)
  const [sort, setSort] = useState<Sort>(null)
  const total = answer.rows.length
  const pages = Math.max(1, Math.ceil(total / TABLE_ROWS))
  const current = Math.min(page, pages - 1)
  const start = current * TABLE_ROWS

  // A header is a button: an answer of seventeen rows in a column of numbers is read in whichever
  // direction the question is in, and that is not the direction the statement happened to return.
  const ordered = useMemo(() => {
    if (!sort) return answer.rows
    const columns = collator(locale ?? uiLocale)
    // Stable: equal values keep the order they arrived in, which is how the answer's own order
    // survives a sort by a column that ties.
    return answer.rows
      .map((row, at) => ({ row, at }))
      .sort((left, right) => {
        const compared = compare(left.row[sort.column], right.row[sort.column], columns)
        if (compared !== 0) return sort.descending ? -compared : compared
        return left.at - right.at
      })
      .map((entry) => entry.row)
  }, [answer.rows, sort, locale, uiLocale])

  const rows = ordered.slice(start, start + TABLE_ROWS)
  const toggle = (column: number) => {
    setSort((was) => {
      if (!was || was.column !== column) return { column, descending: false }
      return was.descending ? null : { column, descending: true }
    })
  }
  return (
    <div className="wb-chart-stack">
      <div className="wb-chart-scroll">
        <table className="wb-chart-table">
          <thead>
            <tr>
              {/* A row number is how somebody points at a row: "the seventh one". A count of how many
                  there are is something the reader can see. */}
              <th className="wb-chart-index" scope="col">
                #
              </th>
              {answer.columns.map((column, at) => {
                const active = sort?.column === at
                return (
                  <th
                    key={column}
                    scope="col"
                    aria-sort={active ? (sort.descending ? 'descending' : 'ascending') : 'none'}
                  >
                    <button
                      type="button"
                      className="wb-chart-sort"
                      data-active={active}
                      onClick={() => toggle(at)}
                    >
                      {headers[at] ?? column}
                      <span className="wb-chart-sort-arrow" aria-hidden="true">
                        {active ? (sort.descending ? '\u25BC' : '\u25B2') : ''}
                      </span>
                    </button>
                  </th>
                )
              })}
            </tr>
          </thead>
          <tbody>
            {rows.map((row, at) => (
              <tr key={at}>
                <th className="wb-chart-index" scope="row">
                  {start + at + 1}
                </th>
                {row.map((value, index) => (
                  <td key={index}>{figure(value, format, locale)}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {total > TABLE_ROWS ? (
        <div className="wb-chart-pager">
          <span className="wb-chart-range">
            {start + 1}–{Math.min(start + TABLE_ROWS, total)} / {total}
          </span>
          <Button size="sm" variant="ghost" disabled={current === 0} onClick={() => setPage(current - 1)}>
            {t('workbench.previousPage')}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            disabled={current >= pages - 1}
            onClick={() => setPage(current + 1)}
          >
            {t('workbench.nextPage')}
          </Button>
        </div>
      ) : null}
    </div>
  )
}

// A cell is whatever the answer carried. Numbers sort as numbers even when the engine handed them
// over as text — a column of "9", "10", "100" sorted as text is the one bug every reader notices.
function compare(left: unknown, right: unknown, columns: Intl.Collator): number {
  if (left === right) return 0
  // Nothing to the left of a number: an empty cell is not small, it is absent, and it belongs at the
  // end whichever way the column is sorted.
  if (left === null || left === undefined) return 1
  if (right === null || right === undefined) return -1
  if (typeof left === 'number' && typeof right === 'number') return left - right
  const asNumber = Number(left)
  const otherNumber = Number(right)
  if (!Number.isNaN(asNumber) && !Number.isNaN(otherNumber) && left !== '' && right !== '') {
    return asNumber - otherNumber
  }
  return columns.compare(String(left), String(right))
}

// One collator per language, because sorting is the reader's language's business: "ä" sits with "a"
// in one and after "z" in another, and the rows are the same rows either way.
const collators = new Map<string, Intl.Collator>()
function collator(locale: string): Intl.Collator {
  const found = collators.get(locale)
  if (found) return found
  const made = new Intl.Collator(locale, { numeric: true, sensitivity: 'base' })
  collators.set(locale, made)
  return made
}
