import type { UseQueryResult } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { ChevronRightIcon, SortDirectionIcon } from '@console/components/icons'
import { EmptyState, IconButton, Pagination, Select, TableSkeleton } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { TokenCounts, TokenReport, UsageWindow } from '@console/types'
import { AdminLoadError } from '../../components/AdminQueryFeedback'
import { SortHeader } from '../../components/ResourceList'
import { AccountSearch, PAGE_SIZE, useValidPage } from './VisitReport'
import { localDay, moveDays } from './insightsRange'
import './tokens.css'

const columns = [
  ['total', 'totalTokens'], ['input', 'promptTokens'], ['output', 'completionTokens'],
  ['cached', 'cachedTokens'], ['cacheWrite', 'cacheWriteTokens'], ['requests', 'requests'],
] as const

export function tokenOrder(params: URLSearchParams) {
  const sort = columns.find(([key]) => key === params.get('sort'))?.[0] ?? 'total'
  const dir = params.get('dir') === 'asc' ? 'asc' : 'desc'
  return { sort, dir } as const
}

export function TokenSummary({ counts }: { counts?: TokenCounts }) {
  const { t, locale } = useI18n()
  const number = new Intl.NumberFormat(locale)
  return <div className="activity-totals token-totals" data-long={(counts?.totalTokens ?? 0) >= 1_000_000_000 || undefined}>
    {columns.filter(([key]) => key !== 'cached' && key !== 'cacheWrite').map(([key, field]) => {
      const value = counts ? number.format(counts[field]) : '—'
      return <div key={key}><span>{t(`tokens.${key}`)}</span>
        <strong>{value}</strong>
      </div>
    })}
  </div>
}

type TrendProps = {
  period: UsageWindow
  onDay: (date: string) => void
}

function TokenTrend({ data, period, onDay }: TrendProps & { data: TokenReport }) {
  const { t, locale } = useI18n()
  const dates: string[] = []
  for (let day = new Date(period.from); day < new Date(period.to); day = moveDays(day, 1)) dates.push(localDay(day))
  if (dates.length <= 1) return null
  const byDay = new Map(data.days.map(day => [day.date, day]))
  const peak = Math.max(1, ...data.days.map(day => day.totalTokens))
  const number = new Intl.NumberFormat(locale)
  const compact = new Intl.NumberFormat(locale, { notation: 'compact', maximumFractionDigits: 1 })
  const fmt = new Intl.DateTimeFormat(locale, { month: 'numeric', day: 'numeric' })
  const tickCount = Math.min(dates.length, 7)
  const ticks = Array.from({ length: tickCount }, (_, i) => Math.round(i * (dates.length - 1) / (tickCount - 1)))
  const peakIndex = dates.findIndex(date => byDay.get(date)?.totalTokens === peak)
  return <section className="token-trend" aria-label={t('tokens.daily')}>
    <div className="activity-heading">
      <h2 className="panel-title">{t('tokens.daily')}</h2>
      <div className="token-legend">
        <span><i className="token-input" />{t('tokens.input')}</span>
        <span><i className="token-output" />{t('tokens.output')}</span>
      </div>
    </div>
    <div className="token-bars" data-days={dates.length}>
      {dates.map((date, index) => {
        const day = byDay.get(date)
        const detail = t('tokens.day', {
          date, total: number.format(day?.totalTokens ?? 0), input: number.format(day?.promptTokens ?? 0),
          output: number.format(day?.completionTokens ?? 0), requests: number.format(day?.requests ?? 0),
        })
        const tick = ticks.indexOf(index)
        return <button key={date} type="button" aria-label={detail} data-icon-hint={detail}
          tabIndex={index === 0 ? 0 : -1} onClick={() => onDay(date)}
          onKeyDown={event => {
            const last = dates.length - 1
            const next = event.key === 'Home' ? 0 : event.key === 'End' ? last
              : event.key === 'ArrowLeft' ? Math.max(0, index - 1)
                : event.key === 'ArrowRight' ? Math.min(last, index + 1) : null
            if (next == null) return
            event.preventDefault()
            event.currentTarget.parentElement?.querySelectorAll('button')[next]?.focus()
          }}>
          <span className="token-stack" aria-hidden="true">
            {(dates.length <= 7 || index === peakIndex) && <span className="token-value">{compact.format(day?.totalTokens ?? 0)}</span>}
            <i className="token-output" style={{ height: (day?.completionTokens ?? 0) / peak * 100 + '%' }} />
            <i className="token-input" style={{ height: (day?.promptTokens ?? 0) / peak * 100 + '%' }} />
          </span>
          {tick >= 0 && <span className="token-tick" data-skip={tick % 2 !== 0 || undefined}
            aria-hidden="true">{fmt.format(new Date(date + 'T00:00:00'))}</span>}
        </button>
      })}
    </div>
  </section>
}

type ListProps = {
  order: ReturnType<typeof tokenOrder>
  onSort: (column: string) => void
  personLink: (id: string) => string
  returnTo: string
  search: string
}

function TokenTable({ data, pending, order, onSort, personLink, returnTo, search }: ListProps & { data: TokenReport; pending: boolean }) {
  const { t, locale } = useI18n()
  const number = new Intl.NumberFormat(locale)
  const percent = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 })
  const label = t(data.actor ? 'tokens.models' : 'tokens.users')
  return <table className="token-table" aria-label={label} data-long={data.items.some(row => row.totalTokens >= 1_000_000_000) || undefined}>
    <thead><tr>
      <th scope="col">{label}</th>
      {columns.map(([key]) => <SortHeader key={key} label={t(`tokens.${key}`)} column={key}
        sort={order.sort} order={order.dir} onSort={onSort} />)}
      <th scope="col">{t('tokens.share')}</th>
    </tr></thead>
    <tbody aria-busy={pending} inert={pending}>
      {data.items.map(row => {
        const person = row.account
        const share = row.totalTokens / data.totals.totalTokens
        return <tr key={person?.actorId ?? row.modelId ?? ''}>
          <th scope="row">{person ?
            <Link to={personLink(person.actorId)} state={{ source: 'tokens', from: returnTo, search }}>
              <span>{person.name || person.username}
                {person.name && person.name !== person.username && <small>@{person.username}</small>}
              </span>
              <ChevronRightIcon size={14} />
            </Link> : row.modelId || t('tokens.unknownModel')}
          </th>
          {columns.map(([key, field]) => <td key={key} data-label={t(`tokens.${key}`)}>{number.format(row[field])}</td>)}
          <td data-label={t('tokens.share')}>
            <span className="token-share">
              <span aria-hidden="true"><i style={{ width: share * 100 + '%' }} /></span>
              {share > 0 && share < 0.001 ? '<' + percent.format(0.001) : percent.format(share)}
            </span>
          </td>
        </tr>
      })}
    </tbody>
  </table>
}

type PanelProps = ListProps & TrendProps & {
  report: UseQueryResult<TokenReport>
  personal: boolean
  page: number
  onPage: (page: number, replace?: boolean) => void
  onSearch: (text: string) => void
}

export function TokenPanel({ report, personal, period, onDay, page, onPage, onSearch, ...list }: PanelProps) {
  const { t, locale } = useI18n()
  const { search, order, onSort } = list
  const data = report.data
  const valid = useValidPage(data?.total, page, onPage)
  const number = new Intl.NumberFormat(locale)
  return <>
    <div className="activity-heading token-tools">
      {!personal && <AccountSearch label={t('tokens.search')} search={search} onSearch={onSearch} />}
      {data && data.total > 0 && <div className="activity-tools">
        {search && <span>{t('tokens.filtered')}</span>}
        {!personal && <span>{t('insights.userCount', { n: data.total })}</span>}
        <div className="token-sort">
          <Select aria-label={t('tokens.sort')} value={order.sort} onChange={e => onSort(e.target.value)}>
            {columns.map(([key]) => <option key={key} value={key}>{t(`tokens.${key}`)}</option>)}
          </Select>
          <IconButton type="button" label={t(order.dir === 'asc' ? 'audit.sortDescending' : 'audit.sortAscending')}
            onClick={() => onSort(order.sort)}><SortDirectionIcon descending={order.dir === 'desc'} /></IconButton>
        </div>
      </div>}
    </div>
    {report.isError ? <AdminLoadError error={report.error} retrying={report.isFetching} retry={() => void report.refetch()} />
      : !data || !valid ? <div role="status" aria-label={t('workbench.resourcesWait')}><TableSkeleton rows={5} columns={5} /></div> : !data.total ?
        <EmptyState title={t(search ? 'insights.noMatch' : 'tokens.empty')} description={search ? '' : t('insights.tryRange')} />
        : <>
          <TokenTrend period={period} data={data} onDay={onDay} />
          <TokenTable {...list} data={data} pending={report.isPlaceholderData} />
          <Pagination total={data.total} page={page} pageSize={PAGE_SIZE} onPageChange={onPage} />
          <dl className="token-details">
            {([['cached', 'cachedTokens'], ['cacheWrite', 'cacheWriteTokens'], ['summary', 'summaryTokens'], ['title', 'titleTokens']] as const)
              .map(([key, field]) => <div key={key}><dt>{t(`tokens.${key}`)}</dt><dd>{number.format(data.totals[field])}</dd></div>)}
          </dl>
        </>}
  </>
}
