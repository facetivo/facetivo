import { useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { ArrowUpRightIcon, CalendarIcon, ClockIcon, EyeIcon, GlobeIcon, PulseIcon, RefreshIcon, UsersIcon } from '@console/components/icons'
import { IconButton, InfoTip, Input, Select } from '@console/components/ui'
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

export const activityMetrics = [
  { key: 'people', tab: 'users', Icon: UsersIcon },
  { key: 'visits', tab: 'sessions', Icon: GlobeIcon },
  { key: 'views', tab: 'pages', Icon: EyeIcon },
  { key: 'clicks', tab: 'actions', Icon: PulseIcon },
] as const

export function ActivitySummary({ totals, personal = false, link }: {
  totals: UsageTotals
  personal?: boolean
  link: (tab: ActivityTab) => string | undefined
}) {
  const { t, locale } = useI18n()
  const { state } = useLocation()
  const number = new Intl.NumberFormat(locale)
  return <div className="activity-totals activity-summary">
    {activityMetrics.map(({ key, tab, Icon }) => {
      const visible = personal && key === 'people'
      const Mark = visible ? ClockIcon : Icon
      const label = visible ? t('insights.visible') : t(`insights.${key}`)
      const value = visible ? duration(totals.visibleMs, locale) : number.format(totals[key])
      const to = visible ? undefined : link(tab)
      const body = <>
        <span><Mark size={17} />{label}{to && <ArrowUpRightIcon size={14} />}</span>
        <strong>{value}</strong>
      </>
      return to ? <Link to={to} state={personal ? state : undefined} key={key}>{body}</Link> : <div key={key}>{body}</div>
    })}
  </div>
}

export function DailyTrend({ period, days, metric, onMetric, link, time }: {
  period: UsageWindow
  days: DailyUsage[]
  time: string
  metric: typeof activityMetrics[number]['key']
  onMetric: (key: string) => void
  link: (date: string) => string
}) {
  const { t, locale } = useI18n()
  const [hovered, setHovered] = useState<number>()
  const [focused, setFocused] = useState<number>()
  const values = fillDays(period, days)
  const peak = Math.max(1, ...values.map(d => d[metric]))
  const empty = !values.some(day => activityMetrics.some(({ key }) => day[key] > 0))
  const fmt = new Intl.DateTimeFormat(locale, { month: 'numeric', day: 'numeric' })
  const fullDate = new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric' })
  const dayLabel = (day: DailyUsage) => fullDate.format(new Date(day.date + 'T00:00:00'))
  const numbers = new Intl.NumberFormat(locale)
  const compact = new Intl.NumberFormat(locale, { notation: 'compact', maximumFractionDigits: 1 })
  // The last bar normally ends mid-day. Compare full days only, and use counts so zero is a valid baseline.
  const cutoffDay = localDay(new Date(period.to))
  const lastComplete = values.length - (values.at(-1)?.date === cutoffDay ? 2 : 1)
  const active = hovered ?? focused ?? lastComplete
  const selected = values[active]
  const previous = values[active - 1]
  const change = previous && selected ? selected[metric] - previous[metric] : 0
  const delta = (change < 0 ? '−' : change > 0 ? '+' : '') + numbers.format(Math.abs(change))
  const detail = (day: DailyUsage) => t('insights.dayLabel', {
    date: day.date, people: numbers.format(day.people), visits: numbers.format(day.visits),
    views: numbers.format(day.views), clicks: numbers.format(day.clicks),
  })
  return <section className="activity-trend" aria-label={t('insights.dailyTrend')}>
    <div className="activity-heading">
      <h2 className="panel-title">{t('insights.dailyTrend')}</h2>
      <Select aria-label={t('insights.metric')} value={metric} onChange={event => onMetric(event.target.value)}>
        {activityMetrics.map(({ key }) => <option key={key} value={key}>{t(`insights.${key}`)}</option>)}
      </Select>
    </div>
    {!empty && selected && <div className="activity-reading" aria-live="polite" aria-atomic="true">
      <time dateTime={selected.date}>{dayLabel(selected)}</time>
      <strong>{numbers.format(selected[metric])}</strong>
      <span>{selected.date === cutoffDay ? t('insights.asOf', { time })
        : previous && t('insights.dayChange', { date: dayLabel(previous), change: delta })}</span>
    </div>}
    <div className="activity-bars">
      {empty && <p className="activity-note">{t('insights.noActivity')}</p>}
      {values.map((day, index) => <Link key={day.date} to={link(day.date)} aria-label={detail(day)} data-icon-hint={detail(day)}
        data-active={!empty && index === active || undefined} data-incomplete={day.date === cutoffDay || undefined}
        onPointerEnter={event => { if (event.pointerType !== 'touch') setHovered(index) }}
        onPointerLeave={() => setHovered(undefined)}
        onFocus={() => { setHovered(undefined); setFocused(index) }} onBlur={() => setFocused(undefined)}
        onKeyDown={event => {
          if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
          const next = event.key === 'Home' ? 0 : event.key === 'End' ? values.length - 1
            : event.key === 'ArrowLeft' ? Math.max(0, index - 1)
              : event.key === 'ArrowRight' ? Math.min(values.length - 1, index + 1) : null
          if (next === null) return
          event.preventDefault()
          event.currentTarget.parentElement?.querySelectorAll('a')[next]?.focus()
        }}>
        <span className="activity-bar" style={{ height: day[metric] / peak * 100 + '%' }}>
          <span>{day[metric] < 10000 ? numbers.format(day[metric]) : compact.format(day[metric])}</span>
        </span>
        <span className="activity-tick" data-day={day.date.slice(-2)}>{fmt.format(new Date(day.date + 'T00:00:00'))}</span>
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
  const failures = data.failures.slice(0, home ? 3 : 5)
  const shown = failures.reduce((sum, row) => sum + row.failed, 0)
  const metric = (label: string, value: string, to?: string) => {
    const body = <><span>{label}{logs && to && <ArrowUpRightIcon size={13} />}</span><strong>{value}</strong></>
    return logs && to ? <Link to={to}>{body}</Link> : <div>{body}</div>
  }
  return <section className="activity-health" aria-label={t('insights.health')}>
    <div className="activity-heading">
      <h2 className="panel-title">{t('insights.health')}</h2>
      {logs && <Link className="link-quiet" to={queryLogURL(period)}>{t('nav.queryLog')} <ArrowUpRightIcon size={13} /></Link>}
    </div>
    <div className="activity-totals activity-query-counts" data-failed={facts.failed > 0 || undefined}>
      {metric(t('insights.ran'), numbers.format(facts.queries), queryLogURL(period))}
      {metric(t('insights.failed'), numbers.format(facts.failed), queryLogURL(period, true))}
      {metric(t('insights.rate'), rate(facts.failed, facts.queries))}
    </div>
    {Date.now() - Date.parse(period.from) > 30 * 86400_000 && <p className="activity-note">{t('insights.retention')}</p>}
    {failures.length ? <div className="activity-failures">
      <div className="activity-failure">
        <span>{t('insights.errors')}</span><span>{t('insights.failedTotal')}</span><span>{t('insights.rate')}</span>
      </div>
      {failures.map(row => {
        const body = <>
          <span>{row.dataset}{logs && <ArrowUpRightIcon size={13} />}</span>
          <span data-label={t('insights.failedTotal')}>{numbers.format(row.failed)} / {numbers.format(row.total)}</span>
          <span data-label={t('insights.rate')}>{rate(row.failed, row.total)}</span>
        </>
        return logs ? <Link key={row.dataset} className="activity-failure" to={queryLogURL(period, true, row.dataset)}>{body}</Link>
          : <div key={row.dataset} className="activity-failure">{body}</div>
      })}
    </div> : !facts.failed && <p className="activity-note">{t(facts.queries ? 'insights.allGood' : 'insights.noQuery')}</p>}
    {shown < facts.failed && <div className="activity-heading">
      <span className="activity-note">{t('insights.failuresShown', { shown: numbers.format(shown), total: numbers.format(facts.failed) })}</span>
      {logs && <Link className="link-quiet" to={queryLogURL(period, true)}>{t('insights.allFailedQueries')} <ArrowUpRightIcon size={13} /></Link>}
    </div>}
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
