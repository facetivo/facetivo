import { Link, useLocation } from 'react-router-dom'
import { ArrowUpRightIcon, CalendarIcon, RefreshIcon } from '@console/components/icons'
import { IconButton, InfoTip, Input } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { useAuth } from '@console/state/auth'
import type { ActivityOverview, DailyUsage, UsageTotals, UsageWindow } from '@console/types'
import { duration, fillDays, INSIGHTS_RANGES, localDay, moveDays, queryLogURL } from './insightsRange'
import './insights.css'

export type ActivityTab = 'path' | 'pages' | 'actions' | 'users' | 'sessions' | 'queries' | 'tokens'

export function ReportRange({ days, date, at, period, onChange, onDay, onRefresh, loading, help }: {
  help?: string
  at: string
  onDay: (date: string) => void
  days: number
  date: string
  period: UsageWindow
  onChange: (days: number) => void
  onRefresh: () => void
  loading: boolean
}) {
  const { t, locale } = useI18n()
  const format = new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric' })
  const last = new Date(at)
  const caption = date || format.formatRange(new Date(period.from), new Date(Date.parse(period.to) - 1))
  return <div className="activity-heading">
    <div className="activity-options" role="group" aria-label={t('insights.scope')}>
      {INSIGHTS_RANGES.map(value => <button key={value} type="button" aria-pressed={!date && days === value}
        onClick={() => onChange(value)}>
        {value === 1 ? t('insights.today') : t('insights.lastDays', { n: value })}
      </button>)}
    </div>
    <div className="activity-tools">
      <label className="activity-date" data-icon-hint={t('insights.pickDay')}>
        <span aria-hidden="true">{caption}<CalendarIcon size={15} /></span>
        <Input type="date" aria-label={t('insights.pickDay')} key={date} defaultValue={date}
          min={localDay(moveDays(last, -89))} max={localDay(last)}
          onClick={event => {
            try { event.currentTarget.showPicker?.() } catch { /* Keep the native keyboard field available. */ }
          }}
          onChange={event => {
            if (event.target.validity.badInput) return
            if (!event.target.value && date) onChange(days)
            else if (event.target.value && event.target.validity.valid) onDay(event.target.value)
          }} />
      </label>
      <InfoTip label={t('insights.scope')}>{help ?? t('insights.totalsHelp')}</InfoTip>
      <IconButton type="button" label={t('common.refresh')} loading={loading} onClick={onRefresh}>
        <RefreshIcon size={16} />
      </IconButton>
    </div>
  </div>
}

export function ActivitySummary({ totals, personal = false, link }: {
  totals: UsageTotals
  personal?: boolean
  link: (tab: ActivityTab) => string | undefined
}) {
  const { t, locale } = useI18n()
  const { state } = useLocation()
  const number = new Intl.NumberFormat(locale)
  const metrics: [string, string, string | undefined][] = [
    personal ? [t('insights.visible'), duration(totals.visibleMs, locale), undefined]
      : [t('insights.people'), number.format(totals.people), link('users')],
    [t('insights.visits'), number.format(totals.visits), link('sessions')],
    [t('insights.views'), number.format(totals.views), link('pages')],
    [t('insights.clicks'), number.format(totals.clicks), link('actions')],
  ]
  return <div className="activity-totals">
    {metrics.map(([label, value, to]) => {
      const body = <><span>{label}{to && <ArrowUpRightIcon size={13} />}</span><strong>{value}</strong></>
      return to ? <Link to={to} state={personal ? state : undefined} key={label}>{body}</Link> : <div key={label}>{body}</div>
    })}
  </div>
}

export function VisitTrend({ period, days, link }: {
  period: UsageWindow
  days: DailyUsage[]
  link: (date: string) => string
}) {
  const { t, locale } = useI18n()
  const values = fillDays(period, days)
  const peak = Math.max(1, ...values.map(d => d.visits))
  const fmt = new Intl.DateTimeFormat(locale, { month: 'numeric', day: 'numeric' })
  const numbers = new Intl.NumberFormat(locale)
  const compact = new Intl.NumberFormat(locale, { notation: 'compact', maximumFractionDigits: 0, useGrouping: false })
  const detail = (day: DailyUsage) => t('insights.dayLabel', {
    date: day.date, people: numbers.format(day.people), visits: numbers.format(day.visits),
    views: numbers.format(day.views), clicks: numbers.format(day.clicks),
  })
  return <section className="activity-trend">
    <h2 className="panel-title">{t('insights.trend')}</h2>
    <div className="activity-bars">
      {values.map(day => <Link key={day.date} to={link(day.date)}
        aria-label={detail(day)} data-icon-hint={detail(day)}>
        <span className="activity-bar" style={{ height: day.visits / peak * 100 + '%' }}>
          <span data-wide={compact.format(day.visits).length > 3 || undefined}>{compact.format(day.visits)}</span>
        </span>
        <span className="activity-tick">{fmt.format(new Date(day.date + 'T00:00:00'))}</span>
      </Link>)}
    </div>
  </section>
}

export function QueryHealth({ data, period, home = false }: {
  data: ActivityOverview
  period: UsageWindow
  home?: boolean
}) {
  const { t, locale } = useI18n()
  const { can } = useAuth()
  const logs = can('data:datasets:update') || can('data:datasources:update')
  const numbers = new Intl.NumberFormat(locale, { maximumFractionDigits: 1 })
  const percent = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 })
  const rate = (failed: number, total: number) => {
    if (!total) return '—'
    return failed > 0 && failed / total < 0.001 ? '<' + percent.format(0.001) : percent.format(failed / total)
  }
  const facts = data.conversations
  const metric = (label: string, value: string, to?: string) => {
    const body = <><span>{label}{logs && to && <ArrowUpRightIcon size={13} />}</span><strong>{value}</strong></>
    return logs && to ? <Link to={to}>{body}</Link> : <div>{body}</div>
  }
  return <section className="activity-health">
    <div className="activity-heading">
      <h2 className="panel-title">{t('insights.health')}</h2>
      {logs && <Link className="link-quiet" to={queryLogURL(period)}>{t('nav.queryLog')} <ArrowUpRightIcon size={13} /></Link>}
    </div>
    <div className="activity-totals activity-query-counts">
      {metric(t('insights.ran'), numbers.format(facts.queries), queryLogURL(period))}
      {metric(t('insights.failed'), numbers.format(facts.failed), queryLogURL(period, true))}
      {metric(t('insights.rate'), rate(facts.failed, facts.queries))}
    </div>
    {Date.now() - Date.parse(period.from) > 30 * 86400_000 && <p className="activity-note">{t('insights.retention')}</p>}
    {data.failures.length ? <div className="activity-failures">
      <div className="activity-failure">
        <span>{t('insights.errors')}</span><span>{t('insights.failedTotal')}</span><span>{t('insights.rate')}</span>
      </div>
      {data.failures.slice(0, home ? 3 : 5).map(row => {
        const body = <>
          <span>{row.dataset}{logs && <ArrowUpRightIcon size={13} />}</span>
          <span data-label={t('insights.failedTotal')}>{numbers.format(row.failed)} / {numbers.format(row.total)}</span>
          <span data-label={t('insights.rate')}>{rate(row.failed, row.total)}</span>
        </>
        return logs ? <Link key={row.dataset} className="activity-failure" to={queryLogURL(period, true, row.dataset)}>{body}</Link>
          : <div key={row.dataset} className="activity-failure">{body}</div>
      })}
    </div> : <p className="activity-note">{t(facts.queries ? 'insights.allGood' : 'insights.noQuery')}</p>}
    {!home && <>
      <div className="activity-totals">
        {metric(t('insights.chat'), numbers.format(facts.conversations))}
        {metric(t('insights.withQueries'), numbers.format(facts.withQueries))}
        {metric(t('insights.sqlPerChat'), facts.conversations ? numbers.format(facts.sqlPerConversation) : '—')}
        {metric(t('insights.p90Chat'), facts.conversations ? numbers.format(facts.p90SqlPerConversation) : '—')}
      </div>
      <p className="activity-note">{t('insights.chatHint')}</p>
    </>}
  </section>
}
