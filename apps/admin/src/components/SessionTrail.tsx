import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { EmptyState, Pagination } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import type { SessionUsage, UsageScope } from '@console/types'
import { duration, stepLabel } from '../pages/observability/insightsRange'
import { AdminLoadError, AdminLoading } from './AdminQueryFeedback'

const PAGE_SIZE = 40

export function SessionTrail({ visit, scope, actor }: {
  visit: SessionUsage
  scope: UsageScope
  actor?: string
}) {
  const { t, locale } = useI18n()
  const [page, setPage] = useState(() => Math.floor(visit.firstMatch / PAGE_SIZE) + 1)
  const offset = (page - 1) * PAGE_SIZE
  const params = { ...scope, actor, visit: visit.visitId, pageSize: PAGE_SIZE, offset }
  const sequence = useQuery({
    queryKey: ['sessionSequence', visit.sessionId, params],
    queryFn: () => api.sessionSequence(visit.sessionId, params),
  })
  const point = useRef<HTMLLIElement>(null)
  useEffect(() => {
    if (sequence.data) point.current?.scrollIntoView?.({ block: 'center' })
  }, [sequence.data])
  if (sequence.isError) return <AdminLoadError error={sequence.error} retrying={sequence.isFetching} retry={() => void sequence.refetch()} />
  if (sequence.isPending) return <AdminLoading />
  const { items, total } = sequence.data
  if (!items.length) return <EmptyState title={t('insights.noTrail')} description="" />
  const clock = new Intl.DateTimeFormat(locale, {
    month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23',
  })
  // The match marker is on the final step. Center the visible run so the
  // earlier steps of a long path stay in view as well.
  const last = items.findIndex(item => item.matched)
  const first = Math.max(0, last + 1 - (scope.path?.split('>').length ?? 1))
  const focus = last < 0 ? 0 : Math.floor((first + last) / 2)
  return <div className="activity-trail">
    <ol start={offset + 1}>
      {items.map((step, i) => {
        const open = step.name === 'page.view'
        return <li key={offset + i} ref={i === focus ? point : undefined} data-match={step.inPath || undefined}>
          <span className="activity-order">{offset + i + 1}</span>
          <div className="activity-step-body">
            <div className="activity-steps">
              <time dateTime={step.occurredAt}>{clock.format(new Date(step.occurredAt))}</time>
              <span>{t(open ? 'insights.viewStep' : 'insights.clickStep')}</span>
              {step.matched && <strong>{t('insights.matchedPath')}</strong>}
            </div>
            <div className="activity-steps">
              <strong>{stepLabel(t, step.props.target ?? step.entity)}</strong>
              {open && step.props.visibleMs != null && <span>{duration(step.props.visibleMs, locale)}</span>}
              {!open && <span>{stepLabel(t, step.entity)}</span>}
            </div>
            {open && step.entityId && <details>
              <summary>{t('insights.resource')}</summary>
              <code>{step.entityId}</code>
            </details>}
          </div>
        </li>
      })}
    </ol>
    {total > PAGE_SIZE && <Pagination total={total} pageSize={PAGE_SIZE} page={page} onPageChange={setPage} />}
  </div>
}
