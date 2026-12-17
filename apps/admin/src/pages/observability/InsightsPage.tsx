import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useLocation, useParams, useSearchParams } from 'react-router-dom'
import { ArrowLeftIcon } from '@console/components/icons'
import { EmptyState, Tabs } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { adminApi as api, ApiError } from '@console/lib/api'
import { AdminLoadError, AdminLoading } from '../../components/AdminQueryFeedback'
import { ActivitySummary, QueryHealth, ReportRange, type ActivityTab } from './ActivitySummary'
import { activityRange, pathScope } from './insightsRange'
import { PathReport, PathSelection, type PathFilter } from './PathReport'
import { UsersReport, VisitReport } from './VisitReport'

export function InsightsPage() {
  const { t } = useI18n()
  const { can } = useAuth()
  const { actorId } = useParams()
  const location = useLocation()
  const [params, setParams] = useSearchParams()
  const [now, setNow] = useState(() => new Date().toISOString())
  const range = activityRange(params, now)
  const personal = Boolean(actorId)
  const access = can(personal ? 'analytics:people' : 'analytics:read')
  const tabs: ActivityTab[] = ['path', 'pages', 'actions']
  if (!personal && can('analytics:people')) tabs.push('users')
  if (can('analytics:sessions')) tabs.push('sessions')
  if (!personal) tabs.push('queries')
  const tab = tabs.find(item => item === params.get('tab')) ?? 'path'
  const scoped = tab === 'path' || tab === 'users' || tab === 'sessions'
  const scope = pathScope(range.period, scoped ? params : new URLSearchParams())
  const report = useQuery({
    queryKey: ['insights', actorId ?? null, scope],
    queryFn: async () => actorId ? api.personDetail(actorId, scope) : api.insights(scope),
    // Path changes leave the period totals unchanged. Keep the header and tab
    // focus stable, but do not show old branches or a different account.
    placeholderData: (old, query) => {
      const prior = query?.queryKey[2] as typeof scope | undefined
      if (query?.queryKey[1] === (actorId ?? null) && prior?.from === scope.from &&
        prior.to === scope.to && prior.tz === scope.tz) return old
      return undefined
    },
    enabled: access,
  })
  if (!access || (report.error instanceof ApiError && report.error.status === 403)) {
    return <EmptyState title={t(personal ? 'insights.peopleDenied' : 'insights.denied')}
      description={t(personal ? 'insights.peopleDeniedHint' : 'insights.deniedHint')} />
  }

  const upstream = params.get('direction') === 'source'
  function filters(next: ActivityTab, path: PathFilter = scope, before = upstream) {
    const updated = new URLSearchParams({ days: String(range.days), at: range.at, tab: next })
    if (range.date) updated.set('date', range.date)
    if (path.path && (next === 'path' || next === 'sessions' || next === 'users')) {
      updated.set('path', path.path)
      if (path.start) updated.set('start', 'true')
      if (path.end) updated.set('end', 'true')
      if (before && !path.start) updated.set('direction', 'source')
    }
    return updated
  }

  const update = (next: URLSearchParams, replace = false) => setParams(next, {
    replace, state: personal || (tab === 'users' && next.get('tab') === 'users') ? location.state : undefined,
  })
  const select = (filter: PathFilter, before = false) => update(filters('path', filter, before))
  const link = (next: ActivityTab, path: PathFilter) =>
    tabs.includes(next) ? location.pathname + '?' + filters(next, path) : undefined
  const refresh = () => {
    const stamp = new Date().toISOString()
    setNow(stamp)
    const updated = filters(tab)
    updated.set('at', stamp)
    update(updated, true)
  }
  const from = location.state?.from
  const accounts = location.state?.source === 'accounts' || !can('analytics:read')
  const back = accounts ? '/users' : typeof from === 'string' && (from === '/insights' || from.startsWith('/insights?'))
    ? from : '/insights?' + filters('users')
  const personLink = (id: string) => '/insights/person/' + encodeURIComponent(id) + '?' + filters(can('analytics:sessions') ? 'sessions' : 'path')
  const page = Math.max(1, Math.min(1000000, Number.parseInt(params.get('page') ?? '1', 10) || 1))
  function listParams(value: number) {
    const next = filters(tab)
    if (value > 1) next.set('page', String(value))
    return next
  }
  const onPage = (value: number, replace = false) => update(listParams(value), replace)
  const returnTo = location.pathname + '?' + listParams(page)
  const data = report.data
  const key = JSON.stringify(scope)
  return <div className="activity-page">
    {personal && <div className="activity-person">
      <Link className="link-quiet" to={back} state={accounts ? { accounts: location.state?.accounts } : { search: location.state?.search }}><ArrowLeftIcon size={14} />
        {t(location.state?.source === 'sessions' ? 'insights.backVisits' : 'insights.back')}</Link>
      <h2>{data && 'name' in data ? data.name || t('insights.unknown') : '…'}</h2>
    </div>}
    <ReportRange {...range} loading={report.isFetching} onRefresh={refresh} onDay={date => {
      const updated = filters(tab)
      updated.set('date', date)
      update(updated)
    }} onChange={days => {
      const updated = filters(tab)
      updated.set('days', String(days))
      updated.delete('date')
      update(updated)
    }} />
    {report.isError ? <AdminLoadError error={report.error} retrying={report.isFetching} retry={() => void report.refetch()} />
      : !data ? <AdminLoading /> : <>
        <ActivitySummary totals={data.totals} personal={personal} link={next => link(next, {})} />
        <Tabs<ActivityTab> label={t('nav.insights')} id="activity" items={tabs.map(value => ({ value, label: t(`insights.${value}`) }))}
          value={tab} onChange={value => update(filters(value))} />
        <div role="tabpanel" tabIndex={0} id={`activity-panel-${tab}`} aria-labelledby={`activity-tab-${tab}`} className="activity-panel">
          {report.isPlaceholderData ? <AdminLoading /> : <>
            {scope.path && <PathSelection scope={scope} journey={data.journey} select={select} link={next => link(next, scope)} />}
            {tab === 'users' && <UsersReport key={key} scope={scope} page={page} onPage={onPage}
              returnTo={returnTo} personLink={personLink}
              onSearch={search => setParams(listParams(1), { replace: true, state: { search } })} />}
            {tab === 'sessions' && <VisitReport key={key} scope={scope} page={page} onPage={onPage} actor={actorId} returnTo={returnTo}
              personLink={!personal && can('analytics:people') ? personLink : undefined} />}
            {tab === 'queries' && 'conversations' in data && <QueryHealth data={data} period={range.period} />}
            {(tab === 'path' || tab === 'actions' || tab === 'pages') &&
              <PathReport key={tab + key} tab={tab} scope={scope} data={data} select={select} personal={personal}
                before={Boolean(scope.end || (upstream && scope.path && !scope.start))}
                onDirection={before => update(filters('path', scope, before), true)} />}
          </>}
        </div>
      </>}
  </div>
}
