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
import { PAGE_SIZE, UsersReport, VisitReport } from './VisitReport'
import { TokenPanel, TokenSummary, tokenOrder } from './TokenReport'

export function InsightsPage() {
  const { t } = useI18n()
  const { can } = useAuth()
  const { actorId } = useParams()
  const location = useLocation()
  const [params, setParams] = useSearchParams()
  const [now, setNow] = useState(() => new Date().toISOString())
  const range = activityRange(params, now)
  const personal = Boolean(actorId)
  const people = can('analytics:people')
  const activity = personal ? people : can('analytics:read')
  const tabs: ActivityTab[] = activity ? ['path', 'pages', 'actions'] : []
  if (activity && !personal && people) tabs.push('users')
  if (people) tabs.push('tokens')
  if (activity && can('analytics:sessions')) tabs.push('sessions')
  if (activity && !personal) tabs.push('queries')
  const individual = personal || params.get('tab') === 'tokens'
  const tab = tabs.find(item => item === params.get('tab')) ?? tabs[0] ?? 'path'
  const tokens = tab === 'tokens'
  const page = Math.max(1, Math.min(1000000, Number.parseInt(params.get('page') ?? '1', 10) || 1))
  const search = !personal && typeof location.state?.search === 'string' ? location.state.search : ''
  const order = tokenOrder(params)
  const tokenParams = { ...range.period, actor: actorId, q: search || undefined, ...order, offset: (page - 1) * PAGE_SIZE, pageSize: PAGE_SIZE }
  const usage = useQuery({
    queryKey: ['tokenUsage', tokenParams],
    queryFn: () => api.tokenUsage(tokenParams),
    enabled: people && tokens,
    // Sorting and paging change only the rows. Never show a prior account's
    // numbers, a different time window or an unfiltered search result.
    placeholderData: (old, query) => {
      const prior = query?.queryKey[1] as typeof tokenParams | undefined
      if (prior && prior.actor === actorId && prior.q === tokenParams.q && prior.from === tokenParams.from &&
        prior.to === tokenParams.to && prior.tz === tokenParams.tz) return old
      return undefined
    },
  })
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
    enabled: activity && !tokens && (!individual || people),
  })
  const current = tokens ? usage : report
  if (!tabs.length || (individual && !people) || (current.error instanceof ApiError && current.error.status === 403)) {
    return <EmptyState title={t(individual ? 'insights.peopleDenied' : 'insights.denied')}
      description={t(individual ? 'insights.peopleDeniedHint' : 'insights.deniedHint')} />
  }

  const upstream = params.get('direction') === 'source'
  function filters(next: ActivityTab, path: PathFilter = scope, before = upstream) {
    const updated = new URLSearchParams({ days: String(range.days), at: range.at, tab: next })
    if (range.date) updated.set('date', range.date)
    if (tokens && next === 'tokens') {
      if (order.sort !== 'total') updated.set('sort', order.sort)
      if (order.dir === 'asc') updated.set('dir', 'asc')
    }
    if (path.path && (next === 'path' || next === 'sessions' || next === 'users')) {
      updated.set('path', path.path)
      if (path.start) updated.set('start', 'true')
      if (path.end) updated.set('end', 'true')
      if (before && !path.start) updated.set('direction', 'source')
    }
    return updated
  }

  const update = (next: URLSearchParams, replace = false) => setParams(next, {
    replace, state: personal || ((tokens || tab === 'users') && next.get('tab') === tab) ? location.state : undefined,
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
  const returnToTokens = location.state?.source === 'tokens' || (tokens && !from && !location.state?.source)
  const accounts = location.state?.source === 'accounts' || (!can('analytics:read') && !returnToTokens)
  const back = accounts ? '/users' : typeof from === 'string' && (from === '/insights' || from.startsWith('/insights?'))
    ? from : '/insights?' + filters(returnToTokens ? 'tokens' : 'users')
  const personLink = (id: string) => '/insights/person/' + encodeURIComponent(id) + '?' + filters(tokens ? 'tokens' : can('analytics:sessions') ? 'sessions' : 'path')
  function listParams(value: number) {
    const next = filters(tab)
    if (value > 1) next.set('page', String(value))
    return next
  }
  const onPage = (value: number, replace = false) => update(listParams(value), replace)
  const onSearch = (search: string) => setParams(listParams(1), { replace: true, state: { search } })
  const onDay = (date: string) => {
    const updated = filters(tab)
    updated.set('date', date)
    update(updated)
  }
  const returnTo = location.pathname + '?' + listParams(page)
  const data = tokens ? undefined : report.data
  const account = tokens ? usage.data?.actor : undefined
  const username = account?.username ?? (data && 'name' in data ? data.name : undefined)
  const key = JSON.stringify(scope)
  return <div className="activity-page" data-usage={people || undefined}>
    {personal && <div className="activity-person">
      <Link className="link-quiet" to={back} state={accounts ? { accounts: location.state?.accounts } : { search: location.state?.search }}><ArrowLeftIcon size={14} />
        {t(returnToTokens ? 'tokens.back' : location.state?.source === 'sessions' ? 'insights.backVisits' : 'insights.back')}</Link>
      <h2>{account?.name || username || (current.isPending ? '…' :
        current.isError && !(current.error instanceof ApiError && current.error.status === 404) ? '—' : t('insights.unknown'))}</h2>
      {account?.name && account.name !== username && <span className="activity-note">@{username}</span>}
    </div>}
    <ReportRange {...range} help={tokens ? t('tokens.help') : undefined}
      loading={current.isFetching} onRefresh={refresh} onDay={onDay} onChange={days => {
      const updated = filters(tab)
      updated.set('days', String(days))
      updated.delete('date')
      update(updated)
    }} />
    {tokens ? <TokenSummary counts={usage.data?.totals} /> : data ?
      <ActivitySummary totals={data.totals} personal={personal} link={next => link(next, {})} /> : <div />}
    <Tabs<ActivityTab> label={t('nav.insights')} id="activity" items={tabs.map(value => ({ value, label: t(`insights.${value}`) }))}
      value={tab} onChange={value => update(filters(value))} />
    <div role="tabpanel" tabIndex={0} id={`activity-panel-${tab}`} aria-labelledby={`activity-tab-${tab}`} className="activity-panel">
      {tokens ? <TokenPanel key={actorId ?? 'all'} personal={personal} period={range.period} report={usage}
        page={page} onPage={onPage} search={search} onSearch={onSearch} onDay={onDay} returnTo={returnTo} personLink={personLink}
        order={order} onSort={column => {
          const next = listParams(1)
          next.set('sort', column)
          next.set('dir', order.sort === column && order.dir === 'desc' ? 'asc' : 'desc')
          update(next)
        }} />
        : report.isError ? <AdminLoadError error={report.error} retrying={report.isFetching} retry={() => void report.refetch()} />
          : !data || report.isPlaceholderData ? <AdminLoading /> : <>
            {scope.path && <PathSelection scope={scope} journey={data.journey} select={select} link={next => link(next, scope)} />}
            {tab === 'users' && <UsersReport key={key} scope={scope} page={page} onPage={onPage}
              returnTo={returnTo} personLink={personLink}
              onSearch={onSearch} />}
            {tab === 'sessions' && <VisitReport key={key} scope={scope} page={page} onPage={onPage} actor={actorId} returnTo={returnTo}
              personLink={!personal && can('analytics:people') ? personLink : undefined} />}
            {tab === 'queries' && 'conversations' in data && <QueryHealth data={data} period={range.period} />}
            {(tab === 'path' || tab === 'actions' || tab === 'pages') &&
              <PathReport key={tab + key} tab={tab} scope={scope} data={data} select={select} personal={personal}
                before={Boolean(scope.end || (upstream && scope.path && !scope.start))}
                onDirection={before => update(filters('path', scope, before), true)} />}
          </>}
    </div>
  </div>
}
