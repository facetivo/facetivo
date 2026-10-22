import { useI18n } from '@console/i18n'
import type { DatasetAnswer } from '@console/types'
import { cell } from './format'

// A table is the one thing here that can be longer than a conversation should be, so it is cut —
// and says so, rather than letting the foot account for rows nobody can see.
const TABLE_ROWS = 50

export function Table({ answer }: { answer: DatasetAnswer }) {
  const { t } = useI18n()
  const rows = answer.rows.slice(0, TABLE_ROWS)
  return (
    <>
      <div className="wb-chart-scroll">
        <table className="wb-chart-table">
          <thead>
            <tr>
              {answer.columns.map((column) => (
                <th key={column}>{column}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row, at) => (
              <tr key={at}>
                {row.map((value, index) => (
                  <td key={index}>{cell(value)}</td>
                ))}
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
