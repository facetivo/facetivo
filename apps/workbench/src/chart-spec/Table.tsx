import { useState } from 'react'
import { Button } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { DatasetAnswer } from '@console/types'
import type { PanelFormat } from './spec'
import { dashboardFigure as figure } from './format'
import type { PanelReport } from '@console/lib/report'
import { productName, type ReportData } from './report-data'
import { ReportCell } from './ReportCell'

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
  report,
  reportData,
}: {
  report?: PanelReport
  reportData?: ReportData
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
  const indexes = reportData ? reportData.visible.map((key) => answer.columns.indexOf(key)) : answer.columns.map((_, at) => at)
  return (
    <div className="wb-chart-stack wb-report">
      <div className="wb-chart-scroll">
        <table className="wb-chart-table">
          <thead>
            <tr>
              {indexes.map((at) => (
                <th key={answer.columns[at]}>{headers[at] ?? answer.columns[at]}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row, at) => (
              <tr key={at} className={reportData?.totalIndexes.has(start + at) ? 'tt' : undefined}>
                {indexes.map((index, visibleAt) => (
                  <td key={index} className={visibleAt === 0 ? 'lt' : undefined}>
                    {report ? <ReportCell
                      value={reportData?.values[start + at][answer.columns[index]]}
                      metric={report.metrics[answer.columns[index]]}
                      literal={!report.metrics[answer.columns[index]]}
                      raw={report.product && answer.columns[index] === report.product.idField && reportData && !reportData.totalIndexes.has(start + at)
                        ? productName(reportData.records[start + at], report)
                        : row[index] === '合计' && reportData?.totalIndexes.has(start + at) && locale !== 'zh' ? 'Total' : row[index]}
                      locale={locale ?? 'en'}
                    /> : <span className={row[index] === null || row[index] === undefined || row[index] === '' ? 'fl' : undefined}>{figure(row[index], format, locale)}</span>}
                  </td>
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
