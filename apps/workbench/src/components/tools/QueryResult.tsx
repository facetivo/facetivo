import { useState } from 'react'
import { useI18n } from '@console/i18n'
import { DownloadIcon } from '@console/components/icons'
import { Modal } from '@console/components/ui'
import { downloadCsv } from './csv'
import Markdown from '../Markdown'
import { flag, list, object, text } from './shared'

/**
 * The statement a query was asked with.
 *
 * It is its own block because it is its own thing: what was asked, beside what came back. Folding it
 * into the answer's card made two facts share one frame, and a frame inside a frame.
 */
export function QueryRequest({ input }: { input: Record<string, unknown> }) {
  const sql = text(input.sql) ?? text(input.statement) ?? text(input.question)
  if (!sql) return null

  // The same fence the rest of the conversation reads: one highlighter, one set of colours, and the
  // copy button that comes with it.
  return (
    <div className="tool-block tool-sql-block">
      <Markdown text={'```sql\n' + sql + '\n```'} />
    </div>
  )
}

/**
 * What the query returned: a table, qualified by the two things that matter — how long it took, and
 * whether the reader stopped at its cap.
 */
export function QueryResponse({ result }: { result: Record<string, unknown> }) {
  const { t } = useI18n()
  const body = object(result.result) // dataset_ask wraps its answer; a plain QueryResult does not
  const answer = 'columns' in result ? result : body
  const columns = list(answer.columns).filter((one): one is string => typeof one === 'string')
  const rows = list(answer.rows).map((row) => (Array.isArray(row) ? row : []))
  const source = text(answer.source)
  const elapsed = typeof answer.elapsedMs === 'number' ? answer.elapsedMs : undefined
  const truncated = flag(answer.truncated)
  // The statement the engine ran is not the one that was asked: this is the compiled, dialect form,
  // which is what a reader checks when a number looks wrong.
  const executed = text(answer.sql)
  const [statement, setStatement] = useState(false)

  if (columns.length === 0 && rows.length === 0) return null

  return (
    <div className="tool-block tool-table-card">
      <div className="tool-table-head">
        <span className="tool-table-source">{source ?? ''}</span>
        {truncated ? (
          <span className="tool-table-more" title={t('tools.truncatedHint')}>
            {t('tools.truncated')}
          </span>
        ) : null}
        {/* An ask was made either way: a cached answer still went through the dataset and came back,
            so the time it took is the time this step took. */}
        {elapsed === undefined ? null : <span className="tool-table-time">{elapsed} ms</span>}
        {rows.length > 0 ? (
          <button
            type="button"
            className="tool-table-icon"
            onClick={() => downloadCsv(source ?? 'result', columns, rows)}
            aria-label={t('tools.downloadCsv')}
            title={t('tools.downloadCsv')}
          >
            <DownloadIcon size={12} />
          </button>
        ) : null}
        {executed ? (
          <button type="button" className="tool-table-action" onClick={() => setStatement(true)}>
            SQL
          </button>
        ) : null}
      </div>
      <div className="sql-grid-scroll tool-grid">
        <table className="sql-grid">
          <thead>
            <tr>
              <th className="sql-grid-index" scope="col">
                #
              </th>
              {columns.map((column) => (
                <th key={column} scope="col">
                  {column}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row, index) => (
              <tr key={index}>
                <th className="sql-grid-index" scope="row">
                  {index + 1}
                </th>
                {columns.map((_, cell) => {
                  const value = row[cell]
                  return (
                    <td key={cell}>
                      {value === null || value === undefined ? <span className="sql-grid-null">∅</span> : String(value)}
                    </td>
                  )
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <Modal
        open={statement}
        onClose={() => setStatement(false)}
        title={t('tools.executedSql')}
        description={source}
        size="lg"
      >
        <div className="tool-sql-wrap">
          <Markdown text={'```sql\n' + executed + '\n```'} />
        </div>
      </Modal>
    </div>
  )
}
