import { useI18n } from '@console/i18n'
import type { DatasetAnswer, PanelFormats } from '@console/types'
import { figure, isBlank, toneOf } from './format'

// A table is the one thing here that can be longer than a conversation should be, so it is cut —
// and says so, rather than letting the foot account for rows nobody can see.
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
  formats,
}: {
  answer: DatasetAnswer
  headers: string[]
  formats?: PanelFormats
}) {
  const { t } = useI18n()
  const rows = answer.rows.slice(0, TABLE_ROWS)
  const formatOf = (at: number) => formats?.[answer.columns[at]] ?? formats?.['*']
  return (
    <>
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
                  const format = formatOf(index)
                  const tone = toneOf(value, format)
                  const classes = [
                    index === 0 ? 'lt' : '',
                    isBlank(value) ? 'fl' : '',
                    tone ? `wb-chart-tone-${tone}` : '',
                  ]
                    .filter(Boolean)
                    .join(' ')
                  return (
                    <td key={index} className={classes || undefined}>
                      {figure(value, format)}
                    </td>
                  )
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {answer.rows.length > TABLE_ROWS ? (
        <p className="wb-chart-note">
          {t('workbench.chartMoreRows', { count: answer.rows.length - TABLE_ROWS })}
        </p>
      ) : null}
    </>
  )
}
