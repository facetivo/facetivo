import { useLayoutEffect, useRef, useState } from 'react'
import { Link, useLocation, useNavigationType, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ArrowUpRightIcon, CalendarIcon, RefreshIcon } from '@console/components/icons'
import { IconButton, InfoTip } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import { adminApi as api } from '@console/lib/api'
import { AdminLoadError, AdminLoading } from '../../components/AdminQueryFeedback'
import { ActivitySummary, DailyTrend, QueryHealth, activityMetrics, type ActivityTab } from './ActivitySummary'
import { activityRange } from './insightsRange'

export function ActivityOverview() {
  const { t, locale } = useI18n()
  const { can } = useAuth()
  const home = useRef<HTMLElement>(null)
  const navigation = useNavigationType()
  const { state } = useLocation()
  const [params, setParams] = useSearchParams()
  const [now, setNow] = useState(() => new Date().toISOString())
  const { period, days, at } = activityRange(new URLSearchParams({ at: params.get('at') ?? state?.snapshot ?? '' }), now)
  const metric = activityMetrics.find(item => item.key === params.get('metric')) ?? activityMetrics[1]
  const format = new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric' })
  const caption = format.formatRange(new Date(period.from), new Date(Date.parse(period.to) - 1))
  const time = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(new Date(at))
  const report = useQuery({
    queryKey: ['overview-activity', period],
    queryFn: () => api.activityOverview(period),
  })

  // Match a date or query target by its destination, even if the rankings have changed.
  useLayoutEffect(() => {
    if (navigation !== 'POP' || !state?.returnLink || !report.isSuccess) return
    const links = Array.from(home.current?.querySelectorAll('a') ?? [])
    links.find(link => link.getAttribute('href') === state.returnLink)?.focus()
  }, [navigation, state, report.isSuccess])

  // Preserve the selected series and snapshot across a drill-down and browser Back.
  function select(key: string, stamp = at) {
    const next = new URLSearchParams(params)
    next.set('metric', key)
    next.set('at', stamp)
    setParams(next, { replace: true })
  }
  function link(tab: ActivityTab, date?: string) {
    const params = new URLSearchParams({ days: String(days), at, tab })
    if (date) params.set('date', date)
    return '/insights?' + params
  }
  function allowed(tab: ActivityTab) {
    if (tab === 'users') return can('analytics:people')
    if (tab === 'sessions') return can('analytics:sessions')
    return true
  }

  return <section className="activity-home" aria-busy={report.isFetching} ref={home}
    onClickCapture={event => {
      if (event.button !== 0 || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
      const returnLink = event.target instanceof Element && event.target.closest('a')?.getAttribute('href')
      if (returnLink) setParams(params, { replace: true, state: { snapshot: at, returnLink } })
    }}>
    <div className="activity-heading">
      <div className="activity-tools">
        <h2 className="panel-title">{t('insights.workbench')}</h2>
        <InfoTip label={t('insights.workbench')}>{t('insights.totalsHelp')}</InfoTip>
        <span className="activity-window" data-icon-hint={period.tz}><CalendarIcon size={15} />{t('insights.lastDays', { n: days })} · {caption} · {t('insights.asOf', { time })}</span>
      </div>
      <div className="activity-tools">
        {can('analytics:people') && <Link className="link-quiet" to={link('tokens')}>{t('insights.tokens')} <ArrowUpRightIcon size={13} /></Link>}
        <Link className="link-quiet" to={link('path')}>{t('nav.insights')} <ArrowUpRightIcon size={13} /></Link>
        <IconButton type="button" label={t('common.refresh')} loading={report.isFetching}
          onClick={() => {
            const stamp = new Date().toISOString()
            setNow(stamp)
            select(metric.key, stamp)
          }}><RefreshIcon size={16} /></IconButton>
      </div>
    </div>
    {report.isError ? <AdminLoadError error={report.error} retrying={report.isFetching} retry={() => void report.refetch()} />
      : report.isPending ? <AdminLoading /> : <>
        <ActivitySummary totals={report.data.totals} link={tab => allowed(tab) ? link(tab) : undefined} />
        <div className="activity-home-grid">
          <div className="activity-chart">
            <DailyTrend period={period} days={report.data.days} metric={metric.key} onMetric={select} time={time}
              link={date => link(allowed(metric.tab) ? metric.tab : 'path', date)} />
          </div>
          <QueryHealth data={report.data} period={period} home />
        </div>
      </>}
  </section>
}
