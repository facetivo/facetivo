import { useRef, useState } from 'react'
import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query'
import { ChevronRightIcon } from '@console/components/icons'
import { Button, EmptyState, Modal, Pagination, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import type { AuditEvent } from '@console/types'
import { ClearFilters } from '../../components/ResourceList'
import './audit.css'

const PAGE_SIZE = 20
const entityLabels = {
  dataset: 'audit.entityDataset',
  datasource: 'audit.entityDatasource',
  dataset_domain: 'datasets.domain',
  group: 'audit.entityGroup',
  agent: 'audit.entityAgent',
} as const
const actionLabels = {
  create: 'audit.actionCreate',
  update: 'audit.actionUpdate',
  delete: 'audit.actionDelete',
  grants: 'audit.actionGrants',
} as const

// The control plane: who changed what, and the proof that the record says what it said.
//
// This is the trail CloudTrail is the model for — a handful of rows a week about decisions, kept
// long, and checkable: every row carries a digest of itself and of the one before it, so a row
// somebody edited or removed breaks the chain after it. The query log next door is the other kind
// of thing and lives on its own page.
export function AuditPage() {
  const { t, dateTime, relative, errorText } = useI18n()
  const verify = useMutation({ mutationFn: () => api.verifyAudit() })
  const entitySelect = useRef<HTMLSelectElement>(null)
  const [entityType, setEntityType] = useState('')
  const [action, setAction] = useState('')
  const [page, setPage] = useState(1)
  const [selected, setSelected] = useState<AuditEvent | null>(null)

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
  const filtered = Boolean(entityType || action)

  return (
    <div className="section audit-entities">
      <div className="audit-entities-toolbar">
        <Select
          aria-label={t('audit.anyEntity')}
          ref={entitySelect} value={entityType} data-filtered={Boolean(entityType)}
          onChange={(event) => {
            setEntityType(event.target.value)
            setPage(1)
          }}
        >
          <option value="">{t('audit.anyEntity')}</option>
          {Object.entries(entityLabels).map(([option, label]) => <option key={option} value={option}>{t(label)}</option>)}
        </Select>
        <Select
          aria-label={t('audit.anyAction')}
          value={action} data-filtered={Boolean(action)}
          onChange={(event) => {
            setAction(event.target.value)
            setPage(1)
          }}
        >
          <option value="">{t('audit.anyAction')}</option>
          {Object.entries(actionLabels).map(([option, label]) => <option key={option} value={option}>{t(label)}</option>)}
        </Select>
        <ClearFilters active={filtered} onClear={() => {
          entitySelect.current?.focus()
          setEntityType('')
          setAction('')
          setPage(1)
        }} />
        <Button type="button" loading={verify.isPending} onClick={() => verify.mutate()}>{t('audit.verify')}</Button>
      </div>

      {verify.isError ? <p className="field-error" role="alert">{errorText(verify.error)}</p> : null}
      {verify.data ? (
        <p className={verify.data.intact ? 'audit-verify-result muted' : 'audit-verify-result field-error'} role="status">
          {verify.data.intact
            ? t('audit.verifyOk', { count: String(verify.data.checked ?? 0) })
            : t('audit.verifyBroken', { seq: String(verify.data.brokenAt ?? '?') })}
        </p>
      ) : null}
      {trail.isPending ? (
        <div className="panel-loading">
          <Spinner />
        </div>
      ) : trail.isError ? (
        <div className="audit-entities-error">
          <p className="field-error" role="alert">{errorText(trail.error)}</p>
          <Button type="button" size="sm" onClick={() => void trail.refetch()}>{t('common.retry')}</Button>
        </div>
      ) : items.length === 0 ? (
        <EmptyState title={t(filtered ? 'common.nothingMatches' : 'audit.empty')}
          description={filtered ? '' : t('audit.emptyHint')} />
      ) : (
        <ul className="audit-event-list">
          {items.map((event) => (
            <li key={event.id}>
              <button type="button" className="audit-event-row" onClick={() => setSelected(event)}>
                <span className="audit-event-name" title={event.entityName || event.entityId}>{event.entityName || event.entityId || '—'}</span>
                <span className="audit-event-type">{t(entityLabels[event.entityType])}</span>
                <span className="audit-event-action">{t(actionLabels[event.action])}</span>
                <span className="audit-event-actor" title={event.actorName}>{event.actorName || t('audit.someone')}</span>
                <time dateTime={event.at} title={dateTime(event.at)}>{relative(event.at)}</time>
                <ChevronRightIcon size={14} />
              </button>
            </li>
          ))}
        </ul>
      )}
      {!trail.isError && total > 0 ? (
        <Pagination page={page} pageSize={PAGE_SIZE} total={total} onPageChange={setPage} note={t('audit.windowEntities')} />
      ) : null}
      {selected ? <AuditEventDialog event={selected} onClose={() => setSelected(null)} /> : null}
    </div>
  )
}

function AuditEventDialog({ event, onClose }: { event: AuditEvent; onClose: () => void }) {
  const { t, dateTime } = useI18n()
  return (
    <Modal open title={event.entityName || event.entityId || '—'} onClose={onClose} size="lg">
      <dl className="audit-event-details">
        <dt>{t('audit.entityType')}</dt><dd>{t(entityLabels[event.entityType])}</dd>
        <dt>{t('audit.action')}</dt><dd>{t(actionLabels[event.action])}</dd>
        <dt>{t('audit.colActor')}</dt><dd>{event.actorName || t('audit.someone')}</dd>
        <dt>{t('audit.colTime')}</dt><dd><time dateTime={event.at}>{dateTime(event.at)}</time></dd>
      </dl>
      {event.changes?.length ? <>
        <h3 className="audit-event-changes-title">{t('audit.tabEntities')}</h3>
        <ul className="audit-event-changes">
          {event.changes.map(({ field, before, after }) => (
            <li key={field}>
              <code>{field}</code>
              <dl>
                <div><dt>{t('audit.valueBefore')}</dt><dd><pre>{before === undefined ? '—' : JSON.stringify(before, null, 2)}</pre></dd></div>
                <div><dt>{t('audit.valueAfter')}</dt><dd><pre>{after === undefined ? '—' : JSON.stringify(after, null, 2)}</pre></dd></div>
              </dl>
            </li>
          ))}
        </ul>
      </> : null}
    </Modal>
  )
}
