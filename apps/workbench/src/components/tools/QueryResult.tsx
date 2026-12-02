import { useState } from 'react'
import { useI18n } from '@console/i18n'
import { DownloadIcon } from '@console/components/icons'
import { Modal } from '@console/components/ui'
import { downloadCsv, queryCellText } from './csv'
import Markdown from '../content/Markdown'
import { flag, list, object, text } from './shared'

export function queryStatement(input: Record<string, unknown>): string | undefined {
  return text(input.sql) ?? text(input.statement) ?? text(input.question)
}

export function queryResultPayload(result: Record<string, unknown>): Record<string, unknown> | undefined {
  return [result, object(result.result)].find((answer) =>
    Array.isArray(answer.columns) && (Array.isArray(answer.rows) || answer.rows === null))
}

/**
 * The statement a query was asked with.
 *
 * It is its own block because it is its own thing: what was asked, beside what came back. Folding it
 * into the answer's card made two facts share one frame, and a frame inside a frame.
 */
export function QueryRequest({ input }: { input: Record<string, unknown> }) {
  const sql = queryStatement(input)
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
export function QueryResponse({ result: answer }: { result: Record<string, unknown> }) {
  const { t } = useI18n()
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
      <div className="tool-grid-scroll tool-query-scroll" role="region" tabIndex={0} aria-label={t('sql.resultTable')}>
        <table className="tool-grid tool-query-grid">
          <thead>
            <tr>
              <th className="sql-grid-index" scope="col">
                #
              </th>
              {columns.map((column, index) => (
                <th key={index} scope="col">
                  <span title={column}>{column}</span>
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
                  const content = queryCellText(value)
                  return (
                    <td key={cell}>
                      {value == null ? <span className="sql-grid-null">∅</span> : <span title={content}>{content}</span>}
                    </td>
                  )
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {rows.length === 0 ? <p className="tool-query-empty">{t('sql.zeroRows')}</p> : null}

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
