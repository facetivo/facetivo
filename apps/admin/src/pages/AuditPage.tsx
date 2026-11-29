import { useState } from 'react'
import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query'
import { Button, EmptyState, Pagination, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import type { AuditEvent } from '@console/types'

const PAGE_SIZE = 20

// The control plane: who changed what, and the proof that the record says what it said.
//
// This is the trail CloudTrail is the model for — a handful of rows a week about decisions, kept
// long, and checkable: every row carries a digest of itself and of the one before it, so a row
// somebody edited or removed breaks the chain after it. The query log next door is the other kind
// of thing and lives on its own page.
export function AuditPage() {
  const { t } = useI18n()
  const verify = useMutation({ mutationFn: () => api.verifyAudit() })

  return (
    <div className="section">
      <div className="toolbar">
        <div className="toolbar-actions">
          <Button size="sm" loading={verify.isPending} onClick={() => verify.mutate()}>
            {t('audit.verify')}
          </Button>
          {verify.data ? (
            <span className="muted">
              {verify.data.intact
                ? t('audit.verifyOk', { count: String(verify.data.checked ?? 0) })
                : t('audit.verifyBroken', { seq: String(verify.data.brokenAt ?? '?') })}
            </span>
          ) : null}
        </div>
      </div>
      <EntityTrail />
    </div>
  )
}

function EntityTrail() {
  const { t, dateTime, relative } = useI18n()
  const [entityType, setEntityType] = useState('')
  const [action, setAction] = useState('')
  const [page, setPage] = useState(1)

  const trail = useQuery({
    queryKey: ['audit', 'entities', { entityType, action, page }],
    queryFn: () =>
      api.listAuditEntities({
        entityType: entityType || undefined,
        action: action || undefined,
        pageSize: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      }),
    placeholderData: keepPreviousData,
  })

  const items = trail.data?.items ?? []
  const total = trail.data?.total ?? 0

  return (
    <>
      <div className="toolbar">
        <div className="toolbar-filters">
          <Select
            value={entityType}
            onChange={(event) => {
              setEntityType(event.target.value)
              setPage(1)
            }}
          >
            <option value="">{t('audit.anyEntity')}</option>
            <option value="dataset">{t('audit.entityDataset')}</option>
            <option value="datasource">{t('audit.entityDatasource')}</option>
          </Select>
          <Select
            value={action}
            onChange={(event) => {
              setAction(event.target.value)
              setPage(1)
            }}
          >
            <option value="">{t('audit.anyAction')}</option>
            <option value="create">{t('audit.actionCreate')}</option>
            <option value="update">{t('audit.actionUpdate')}</option>
            <option value="delete">{t('audit.actionDelete')}</option>
            <option value="grants">{t('audit.actionGrants')}</option>
          </Select>
        </div>
        <div className="toolbar-actions">
          <span className="muted">{t('audit.windowEntities')}</span>
        </div>
      </div>

      {trail.isPending ? (
        <div className="panel-loading">
          <Spinner />
        </div>
      ) : items.length === 0 ? (
        <EmptyState title={t('audit.empty')} description={t('audit.emptyHint')} />
      ) : (
        <div className="access-list">
          {items.map((event: AuditEvent) => (
            <div key={event.id} className="access-row">
              <div className="access-row-main">
                <span className="access-row-name">
                  {event.entityName || event.entityId || '—'}
                  <span className="access-chip">
                    {event.entityType === 'dataset'
                      ? t('audit.entityDataset')
                      : t('audit.entityDatasource')}
                  </span>
                  <span className="access-chip">
                    {event.action === 'create'
                      ? t('audit.actionCreate')
                      : event.action === 'update'
                        ? t('audit.actionUpdate')
                        : event.action === 'delete'
                          ? t('audit.actionDelete')
                          : t('audit.actionGrants')}
                  </span>
                </span>
                <span className="access-row-meta">
                  {event.actorName || t('audit.someone')} · {dateTime(event.at)}（{relative(event.at)}）
                </span>
                {event.changes?.length ? (
                  <span className="access-row-meta">
                    {event.changes.map((change) => change.field).join(', ')}
                  </span>
                ) : null}
              </div>
            </div>
          ))}
        </div>
      )}
      {total > 0 ? (
        <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} />
      ) : null}
    </>
  )
}
