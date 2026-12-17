import { Fragment, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { ArrowRightIcon, ChevronRightIcon, ClearFiltersIcon, CloseIcon } from '@console/components/icons'
import { EmptyState, IconButton, InfoTip, Pagination } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { ActivityReport, UsageScope } from '@console/types'
import { ResourceSearch } from '../../components/ResourceList'
import { duration, MAX_STEPS, stepLabel } from './insightsRange'
import type { ActivityTab } from './ActivitySummary'

export type PathFilter = Pick<UsageScope, 'path' | 'start' | 'end'>
type SelectPath = (filter: PathFilter, before?: boolean) => void
const LIMIT = 12

export function PathSelection({ scope, journey, select, link }: {
  scope: UsageScope
  journey: ActivityReport['journey']
  select: SelectPath
  link: (tab: ActivityTab) => string | undefined
}) {
  const { t, locale } = useI18n()
  const { state } = useLocation()
  const steps = scope.path?.split('>') ?? []
  const count = new Intl.NumberFormat(locale)
  const reach = (tab: 'users' | 'sessions', text: string) => {
    const to = link(tab)
    return to ? <Link to={to} state={state}>{text}<ChevronRightIcon size={12} /></Link> : <span>{text}</span>
  }
  return <div className="activity-selection">
    <div className="activity-crumbs">
      {scope.start && <><button type="button" aria-label={t('insights.removeStart')} onClick={() => select({ ...scope, start: false })}>
        {t('insights.notBefore')}<CloseIcon size={12} />
      </button><ArrowRightIcon size={14} /></>}
      {steps.map((key, i) => <Fragment key={i}>
        {i > 0 && <ArrowRightIcon size={14} />}
        {i < steps.length - 1 || scope.end ? <button type="button" aria-label={t('insights.backTo', { name: stepLabel(t, key) })}
          onClick={() => select({ path: steps.slice(0, i + 1).join('>'), start: scope.start })}>
          {stepLabel(t, key)}
        </button> : <strong>{stepLabel(t, key)}</strong>}
      </Fragment>)}
      {scope.end && <><ArrowRightIcon size={14} /><button type="button" aria-label={t('insights.removeEnd')}
        onClick={() => select({ ...scope, end: false })}>{t('insights.notAfter')}<CloseIcon size={12} /></button></>}
      <IconButton type="button" label={t('insights.clearPath')} onClick={() => select({})}><ClearFiltersIcon size={15} /></IconButton>
    </div>
    <div className="activity-reach">
      <span>{t('insights.pathCount', { n: count.format(journey.count) })}</span>
      {reach('sessions', t('insights.visitCount', { n: count.format(journey.visits) }))}
      {reach('users', t('insights.userCount', { n: count.format(journey.people) }))}
    </div>
  </div>
}

export function PathReport({ data, scope, select, tab, personal, before, onDirection }: {
  data: ActivityReport
  scope: UsageScope
  select: SelectPath
  tab: 'pages' | 'actions' | 'path'
  personal: boolean
  before: boolean
  onDirection: (before: boolean) => void
}) {
  const { t, locale } = useI18n()
  const [changes, setChanges] = useState(true)
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(1)
  const count = new Intl.NumberFormat(locale)
  const percent = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 })
  const { journey } = data
  const filtered = Boolean(scope.path)
  const full = (scope.path?.split('>').length ?? 0) >= MAX_STEPS
  const search = query.trim().toLocaleLowerCase(locale)
  const matches = (label: string) => label.toLocaleLowerCase(locale).includes(search)
  const name = (step: string) => stepLabel(t, step)
  const different = (row: ActivityReport['journey']['branches'][number]) => row.next && row.next !== row.step
  const canChange = journey.branches.some(different)
  const changesOnly = !filtered && changes && canChange
  const branches = (before ? journey.previous : journey.branches).filter(row => {
    if (changesOnly && !different(row)) return false
    return ((!before || !filtered) && matches(row.next ? name(row.next) : t('insights.notAfter'))) ||
      ((before || !filtered) && matches(row.step ? name(row.step) : t('insights.notBefore')))
  })
  const entities = data.entities.filter(row => matches(name(row.entity)))
  const actions = data.actions.filter(row => matches(name(row.target)))
  const length = tab === 'path' ? branches.length : tab === 'pages' ? entities.length : actions.length
  const offset = (page - 1) * LIMIT
  const countLabel = t(tab === 'pages' ? 'insights.views' : tab === 'actions' ? 'insights.count' : 'insights.matches')
  const bar = (value: number, max: number) => <span className="activity-magnitude" data-label={countLabel}>
    <span aria-hidden="true"><i style={{ width: value / Math.max(max, 1) * 100 + '%' }} /></span>
    {count.format(value)}
  </span>
  const reach = (row: { visits: number; people: number }) => <>
    <span data-label={t('insights.visits')}>{count.format(row.visits)}</span>
    {!personal && <span data-label={t('insights.people')}>{count.format(row.people)}</span>}
  </>
  const closed = scope.start && scope.end
  const heading = tab === 'pages' ? t('insights.page') : tab === 'actions' ? t('insights.action')
    : !filtered ? t('insights.adjacent') : t(before ? 'insights.source' : 'insights.destination')
  const columns = 'activity-row activity-' + tab + (personal ? ' personal' : '') + (filtered ? ' selected' : '')
  if (closed || full) return <p className="activity-note">{t(full ? 'insights.maxPath' : 'insights.pathDone')}</p>
  return <>
    <div className="activity-heading">
      <ResourceSearch label={t('insights.searchStep')} value={query} onChange={next => { setQuery(next); setPage(1) }} />
      {tab === 'path' && <div className="activity-tools">
        {!filtered && canChange && <label className="activity-change">
          <input type="checkbox" checked={changes} onChange={event => { setChanges(event.target.checked); setPage(1) }} />
          {t('insights.changes')}
        </label>}
        {filtered && <div className="activity-options" role="group" aria-label={t('insights.direction')}>
          {(['source', 'destination'] as const).map(value => <button type="button" key={value}
            disabled={value === 'source' ? scope.start : scope.end} aria-pressed={before === (value === 'source')}
            onClick={() => { onDirection(value === 'source'); setPage(1); setQuery('') }}>{t(`insights.${value}`)}</button>)}
        </div>}
        <InfoTip label={t('insights.path')}>{t('insights.pathHelp')}</InfoTip>
      </div>}
    </div>
    {length === 0 ? <EmptyState title={search ? t('insights.noMatch') : tab === 'pages' ? t('insights.noViews')
      : tab === 'actions' ? t('insights.noActions') : filtered ? t('insights.noVisit') : t('insights.noActivity')}
      description={search ? '' : t('insights.tryRange')} /> : <div className="activity-list">
      <div className={columns}>
        <span>{heading}</span>
        <span>{countLabel}</span>
        {filtered && <span>{t('insights.share')}</span>}
        <span>{t('insights.visits')}</span>{!personal && <span>{t('insights.people')}</span>}
        {tab === 'pages' && <><span>{t('insights.median')}</span><span className="activity-extra">{t('insights.p90')}</span></>}
        <span />
      </div>
      {tab === 'path' && branches.slice(offset, offset + LIMIT).map(row => {
        const path = scope.path ? [before && row.step, scope.path, !before && row.next] : [row.step, row.next]
        const branch = { path: path.filter(Boolean).join('>'), start: scope.start || !row.step, end: scope.end || !row.next }
        return <button className={columns} key={row.step + '>' + row.next} type="button" onClick={() => select(branch, before)}>
          <span className="activity-steps">
            {(!filtered || before) && (row.step ? <span>{name(row.step)}</span> : <em>{t('insights.notBefore')}</em>)}
            {!filtered && <ArrowRightIcon size={14} />}
            {!before && (row.next ? <span>{name(row.next)}</span> : <em>{t('insights.notAfter')}</em>)}
          </span>
          {bar(row.count, filtered ? journey.count : branches[0].count)}
          {filtered && <span data-label={t('insights.share')}>{percent.format(row.count / journey.count)}</span>}
          {reach(row)}<ChevronRightIcon size={14} />
        </button>
      })}
      {tab === 'pages' && entities.slice(offset, offset + LIMIT).map(row =>
        <button key={row.entity} type="button" className={columns} onClick={() => select({ path: row.entity })}>
          <span>{name(row.entity)}</span>{bar(row.views, entities[0].views)}{reach(row)}
          <span data-label={t('insights.median')}>{duration(row.dwellP50Ms, locale)}</span><span className="activity-extra">{duration(row.dwellP90Ms, locale)}</span>
          <ChevronRightIcon size={14} />
        </button>)}
      {tab === 'actions' && actions.slice(offset, offset + LIMIT).map(row =>
        <button key={row.target} type="button" className={columns} onClick={() => select({ path: row.target })}>
          <span>{name(row.target)}</span>{bar(row.count, actions[0].count)}{reach(row)}<ChevronRightIcon size={14} />
        </button>)}
      {length > LIMIT && <Pagination page={page} pageSize={LIMIT} total={length} onPageChange={setPage} />}
    </div>}
  </>
}
