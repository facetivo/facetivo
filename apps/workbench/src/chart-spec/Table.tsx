import { useState } from 'react'
import { Button } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { DatasetAnswer } from '@console/types'
import type { PanelFormat } from './spec'
import { dashboardFigure as figure } from './format'
import { numberTone, panelNumberFormat } from '@console/lib/number-format'

// A table is the one thing here that can be longer than a conversation should be: a page at a time,
// with the range it is showing, so the foot accounts for rows somebody can actually reach.
const TABLE_ROWS = 50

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
  const { t } = useI18n()
  const [page, setPage] = useState(0)
  const total = answer.rows.length
  const pages = Math.max(1, Math.ceil(total / TABLE_ROWS))
  const current = Math.min(page, pages - 1)
  const start = current * TABLE_ROWS
  const rows = answer.rows.slice(start, start + TABLE_ROWS)
  return (
    <div className="wb-chart-stack wb-chart-standard">
      <div className="wb-chart-scroll">
        <table className="wb-chart-table">
          <thead>
            <tr>
              {answer.columns.map((column, at) => (
                <th key={column}>{headers[at] ?? column}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row, at) => (
              <tr key={at}>
                {row.map((value, index) => {
                  const displayFormat = panelNumberFormat(format, answer.columns[index])
                  const text = figure(value, displayFormat, locale)
                  const tone = numberTone(value, displayFormat)
                  return <td key={index} className={index === 0 ? 'lt' : undefined}>
                    <span className={text === '-' ? 'fl' : tone ? `wb-chart-standard-${tone}` : undefined}>{text}</span>
                  </td>
                })}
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
