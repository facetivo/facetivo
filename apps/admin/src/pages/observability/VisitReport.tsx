import { Fragment, useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useLocation } from 'react-router-dom'
import { ArrowRightIcon, ArrowUpRightIcon, ChevronRightIcon } from '@console/components/icons'
import { Drawer, EmptyState, Pagination } from '@console/components/ui'
import { adminApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import type { SessionUsage, UsageScope } from '@console/types'
import { AdminLoadError, AdminLoading } from '../../components/AdminQueryFeedback'
import { SessionTrail } from '../../components/SessionTrail'
import { ResourceSearch } from '../../components/ResourceList'
import { duration, stepLabel } from './insightsRange'

export const PAGE_SIZE = 15

interface VisitProps {
  scope: UsageScope
  page: number
  returnTo: string
  onPage: (page: number, replace?: boolean) => void
}

// A shared bookmark or a change to retention can leave a page past the end.
export function useValidPage(total: number | undefined, page: number, onPage: VisitProps['onPage']) {
  const last = total == null ? page : Math.max(1, Math.ceil(total / PAGE_SIZE))
  useEffect(() => {
    if (page > last) onPage(last, true)
  }, [page, last, onPage])
  return page <= last
}

function timeFormat(locale: string) {
  return new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' })
}

// Only the pending keystrokes belong to this particular history entry.
// Browser Back restores its own filter, even if the table stays mounted.
export function AccountSearch({ label, search, onSearch }: {
  label: string
  search: string
  onSearch: (query: string) => void
}) {
  const { key } = useLocation()
  const [draft, setDraft] = useState<{ key: string; value: string }>()
  const text = draft?.key === key ? draft.value : search
  useEffect(() => {
    if (text.trim() === search) return
    const id = setTimeout(() => onSearch(text.trim()), 250)
    return () => clearTimeout(id)
  }, [text, search, onSearch])
  return <ResourceSearch label={label} value={text} onChange={value => setDraft({ key, value })} />
}

export function UsersReport({ scope, page, onPage, personLink, returnTo, onSearch }: VisitProps & {
  personLink: (actor: string) => string
  onSearch: (query: string) => void
}) {
  const { t, locale } = useI18n()
  const location = useLocation()
  // Keep names out of shared URLs while retaining the search on browser Back.
  const search = typeof location.state?.search === 'string' ? location.state.search : ''
  const params = { ...scope, q: search || undefined, offset: (page - 1) * PAGE_SIZE, pageSize: PAGE_SIZE }
  const people = useQuery({ queryKey: ['insightPeople', params], queryFn: () => api.people(params) })
  const valid = useValidPage(people.data?.total, page, onPage)
  const clock = timeFormat(locale)
  const number = new Intl.NumberFormat(locale)
  const rowClass = 'activity-row activity-users' + (scope.path ? ' selected' : '')
  return <>
    <div className="activity-heading">
      <AccountSearch label={t('insights.searchUser')} search={search} onSearch={onSearch} />
      {scope.path && <span className="activity-note">{t('insights.context')}</span>}
    </div>
    {people.isError ? <AdminLoadError error={people.error} retrying={people.isFetching} retry={() => void people.refetch()} />
      : people.isPending || !valid ? <AdminLoading /> : people.data.total === 0 ? <EmptyState title={t(search ? 'insights.noMatch' : 'insights.noActivity')} description={search ? '' : t('insights.tryRange')} />
        : <div className="activity-list">
          <div className={rowClass}>
            <span>{t('insights.named')}</span>
            {scope.path && <span>{t('insights.matches')}</span>}
            <span>{t('insights.visits')}</span><span>{t('insights.views')}</span><span>{t('insights.clicks')}</span>
            <span className="activity-extra">{t('insights.latest')}</span><span />
          </div>
          {people.data.items.map(person => <Link key={person.actorId} className={rowClass} to={personLink(person.actorId)}
            state={{ from: returnTo, search }}>
            <span>{person.name || t('insights.unknown')}</span>
            {scope.path && <span data-label={t('insights.matches')}>{number.format(person.matches)}</span>}
            <span data-label={t('insights.visits')}>{number.format(person.visits)}</span><span data-label={t('insights.views')}>{number.format(person.views)}</span>
            <span data-label={t('insights.clicks')}>{number.format(person.clicks)}</span><span className="activity-extra">{clock.format(new Date(person.lastSeen))}</span>
            <ChevronRightIcon size={14} />
          </Link>)}
          {people.data.total > PAGE_SIZE && <Pagination page={page} pageSize={PAGE_SIZE} total={people.data.total} onPageChange={onPage} />}
        </div>}
  </>
}

export function VisitReport({ scope, page, onPage, actor, personLink, returnTo }: VisitProps & {
  actor?: string
  personLink?: (id: string) => string
}) {
  const { t, locale, dateTime } = useI18n()
  const [open, setOpen] = useState<SessionUsage>()
  const params = { ...scope, actor, offset: (page - 1) * PAGE_SIZE, pageSize: PAGE_SIZE }
  const visits = useQuery({ queryKey: ['insightSessions', params, Boolean(personLink)], queryFn: () => api.sessions(params) })
  const valid = useValidPage(visits.data?.total, page, onPage)
  if (visits.isError) return <AdminLoadError error={visits.error} retrying={visits.isFetching} retry={() => void visits.refetch()} />
  if (visits.isPending || !valid) return <AdminLoading />
  if (visits.data.total === 0) return <EmptyState title={t('insights.noVisit')} description={t('insights.tryRange')} />
  const number = new Intl.NumberFormat(locale)
  const clock = timeFormat(locale)
  const className = 'activity-row activity-sessions' + (scope.path ? ' selected' : '')
  return <>
    {scope.path && <p className="activity-note">{t('insights.context')}</p>}
    <div className="activity-list">
      <div className={className}>
        <span>{t('insights.time')}</span><span>{t('insights.preview')}</span>
        {scope.path && <span>{t('insights.matches')}</span>}
        <span>{t('insights.steps')}</span><span>{t('insights.visible')}</span><span />
      </div>
      {visits.data.items.map(visit => <button type="button" key={visit.visitId} className={className} aria-haspopup="dialog"
        onClick={() => setOpen(visit)}>
        <span className="activity-start">
          <time dateTime={visit.startedAt}>{clock.format(new Date(visit.startedAt))}</time>
          {personLink && visit.actorId && <span>{visit.name || t('insights.unknown')}</span>}
        </span>
        <span className="activity-steps">
          {visit.preview.slice(0, 3).map((step, i) => <Fragment key={i}>
            {i > 0 && <ArrowRightIcon size={13} />}<span>{stepLabel(t, step)}</span>
          </Fragment>)}{visit.events > 3 && <em>…</em>}
        </span>
        {scope.path && <span data-label={t('insights.matches')}>{number.format(visit.matches)}</span>}
        <span data-label={t('insights.steps')}>{number.format(visit.events)}</span><span data-label={t('insights.visible')}>{duration(visit.visibleMs, locale)}</span>
        <ChevronRightIcon size={14} />
      </button>)}
      {visits.data.total > PAGE_SIZE && <Pagination total={visits.data.total} pageSize={PAGE_SIZE} page={page} onPageChange={onPage} />}
    </div>
    {open && <Drawer open size="lg" onClose={() => setOpen(undefined)} title={t('insights.trail')}
      description={[dateTime(open.startedAt), t('insights.stepCount', { n: open.events }), scope.path && t('insights.pathCount', { n: open.matches })].filter(Boolean).join(' · ')}>
      {personLink && open.actorId && <Link className="activity-owner" to={personLink(open.actorId)}
        state={{ from: returnTo, source: 'sessions' }}>
        {open.name || t('insights.unknown')}<ArrowUpRightIcon size={14} />
      </Link>}
      <SessionTrail visit={open} scope={scope} actor={actor} />
    </Drawer>}
  </>
}
