import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { EmptyState, Pagination, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { api } from '@console/lib/api'
import type { QueryRecord } from '@console/types'

const PAGE_SIZE = 20

// The data plane: every statement the platform ran.
//
// Thousands a day, which is why the hot window is thirty days and why this is not the audit page:
// an audit answers "who changed the definition", this answers "what touched the table". Same
// evidence, different question, different retention.
export function QueryLogPage() {
  const { t, dateTime, relative } = useI18n()
  const [status, setStatus] = useState('')
  const [page, setPage] = useState(1)

  const trail = useQuery({
    queryKey: ['queryLog', { status, page }],
    queryFn: () =>
      api.listAuditQueries({
        status: status || undefined,
        pageSize: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      }),
    placeholderData: keepPreviousData,
  })

  const items = trail.data?.items ?? []
  const total = trail.data?.total ?? 0

  return (
    <div className="section">
      <div className="toolbar">
        <div className="toolbar-filters">
          <Select
            value={status}
            onChange={(event) => {
              setStatus(event.target.value)
              setPage(1)
            }}
          >
            <option value="">{t('audit.anyStatus')}</option>
            <option value="ok">{t('audit.statusOk')}</option>
            <option value="failed">{t('audit.statusFailed')}</option>
            <option value="cancelled">{t('audit.statusCancelled')}</option>
            <option value="running">{t('audit.statusRunning')}</option>
          </Select>
        </div>
        <div className="toolbar-actions">
          <span className="muted">{t('audit.windowQueries')}</span>
        </div>
      </div>

      {trail.isPending ? (
        <div className="panel-loading">
          <Spinner />
        </div>
      ) : items.length === 0 ? (
        <EmptyState title={t('audit.noQueries')} description={t('audit.noQueriesHint')} />
      ) : (
        <div className="access-list">
          {items.map((record: QueryRecord) => (
            <div key={record.id} className="access-row">
              <div className="access-row-main">
                <span className="access-row-name">
                  {record.datasetSlug || record.dataSourceSlug || '—'}
                  <span className="access-chip">{record.source}</span>
                  <span className="access-chip">{record.status}</span>
                </span>
                <span className="access-row-meta">
                  {dateTime(record.createdAt)}（{relative(record.createdAt)}）· {record.rowCount}{' '}
                  {t('audit.rows')} · {record.elapsedMs}ms
                </span>
                <span className="access-row-meta audit-statement">{record.statement}</span>
              </div>
            </div>
          ))}
        </div>
      )}
      {total > 0 ? (
        <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
      ) : null}
    </div>
  )
}
