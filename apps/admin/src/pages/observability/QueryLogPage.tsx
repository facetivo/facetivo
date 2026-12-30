import { useSearchParams } from 'react-router-dom'
import { ChevronRightIcon, CloseIcon, CopyIcon, FunnelIcon, SortDirectionIcon } from '@console/components/icons'
import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  Button,
  Combobox,
  EmptyState,
  Field,
  IconButton,
  Input,
  Modal,
  Pagination,
  Select,
  Spinner,
} from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { resourceLabel } from '@console/lib/format'
import { adminApi as api } from '@console/lib/api'
import { collectPages } from '@console/lib/pages'
import { useToast } from '@console/state/toast'
import type { QueryRecord } from '@console/types'
import { ClearFilters, ResourceSearch, SortHeader } from '../../components/ResourceList'
import './query-log.css'

const PAGE_SIZE = 20

// The narrower questions this page can be asked: this dataset, this connection, this person, since
// this morning, touching this table. The endpoint has taken all of them since it was written; the
// page asked about status and nothing else, which is a log nobody can search.
type Span = '' | 'hour' | 'day' | 'week' | 'month'

const SPAN_HOURS: Record<Exclude<Span, ''>, number> = {
  hour: 1,
  day: 24,
  week: 24 * 7,
  month: 24 * 30,
}

const queryStatuses = {
  ok: 'audit.statusOk',
  failed: 'audit.statusFailed',
  cancelled: 'audit.statusCancelled',
  running: 'audit.statusRunning',
} as const

type QueryFilters = {
  status: string
  period?: { from: string; to: string }
  target?: string
  datasetId: string
  dataSourceId: string
  actorId: string
  span: Span
  floor: string
  rowsFloor: string
}

const emptyFilters: QueryFilters = {
  status: '', datasetId: '', dataSourceId: '', actorId: '', span: '', floor: '', rowsFloor: '',
}

// The columns of the log, in the order the eye reads them. Each one says what it sorts by, so the
// header is the control.
const COLUMNS = [
  { key: 'time', label: 'audit.colTime', numeric: false },
  { key: 'dataset', label: 'audit.colDataset', numeric: false },
  { key: 'source', label: 'audit.colSource', numeric: false },
  { key: 'status', label: 'audit.colStatus', numeric: false },
  { key: 'actor', label: 'audit.colActor', numeric: false },
  { key: 'elapsed', label: 'audit.colElapsed', numeric: true },
  { key: 'rows', label: 'audit.colRows', numeric: true },
] as const

function queryDatasets(record: QueryRecord) {
  return record.datasetSlugs?.join(', ') || record.datasetSlug
}

function querySource(record: QueryRecord) {
  return queryDatasets(record) || record.dataSourceSlug || '—'
}

function since(span: Span): string | undefined {
  if (!span) return undefined
  return new Date(Date.now() - SPAN_HOURS[span] * 3600_000).toISOString()
}

// The data plane: every statement the platform ran.
//
// Thousands a day, which is why the hot window is thirty days and why this is not the audit page:
// an audit answers "who changed the definition", this answers "what touched the table". Same
// evidence, different question, different retention.
export function QueryLogPage() {
  const [params, setParams] = useSearchParams()
  const from = params.get('from') ?? ''
  const to = params.get('to') ?? ''
  const period = Date.parse(from) < Date.parse(to) ? {
    from: new Date(from).toISOString(), to: new Date(to).toISOString(),
  } : undefined
  const status = params.get('status') ?? ''
  const span = params.get('span') ?? ''
  const filters: QueryFilters = {
    period,
    target: params.get('target') || undefined,
    status: Object.hasOwn(queryStatuses, status) ? status : '',
    span: !period && Object.hasOwn(SPAN_HOURS, span) ? span as Span : '',
    datasetId: params.get('datasetId') ?? '',
    dataSourceId: params.get('dataSourceId') ?? '',
    actorId: params.get('actorId') ?? '',
    floor: params.get('floor') ?? '',
    rowsFloor: params.get('rowsFloor') ?? '',
  }
  const setFilters = ({ period, ...next }: QueryFilters) => {
    const search = new URLSearchParams(period)
    for (const [key, value] of Object.entries(next)) if (value) search.set(key, value)
    setParams(search, { replace: true })
  }
  const { t, locale, dateTime, relative, errorText } = useI18n()
  const logTime = useMemo(() => new Intl.DateTimeFormat(locale, {
    month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23',
  }), [locale])
  const { push } = useToast()
  const filterButton = useRef<HTMLButtonElement>(null)
  const [filtersOpen, setFiltersOpen] = useState(false)
  // Which column the list is read down, and which way. The log is a table, so its header says so.
  const [sort, setSort] = useState('time')
  const [desc, setDesc] = useState(true)
  const [keyword, setKeyword] = useState('')
  const [asked, setAsked] = useState('')
  const [page, setPage] = useState(1)
  const [open, setOpen] = useState('')

  // A filter being typed is not a question, and this is the only one that arrives a character at a
  // time: it waits for the typing to stop before the log is asked again.
  useEffect(() => {
    const term = keyword.trim()
    if (term === asked) return
    const timer = setTimeout(() => {
      setAsked(term)
      setPage(1)
    }, 300)
    return () => clearTimeout(timer)
  }, [asked, keyword])

  const scope = JSON.stringify({ ...filters, asked })
  const trail = useQuery({
    queryKey: ['queryLog', scope, { sort, desc, page }],
    queryFn: () =>
      api.listAuditQueries({
        status: filters.status || undefined,
        datasetId: filters.datasetId || undefined,
        dataSourceId: filters.dataSourceId || undefined,
        actorId: filters.actorId || undefined,
        q: asked || undefined,
        minElapsedMs: filters.floor ? Number(filters.floor) : undefined,
        minRows: filters.rowsFloor ? Number(filters.rowsFloor) : undefined,
        from: filters.period?.from ?? since(filters.span),
        to: filters.period?.to,
        target: filters.target,
        sort: sort === 'time' ? undefined : sort,
        dir: desc ? 'desc' : 'asc',
        pageSize: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      }),
    // Keep headers mounted while sorting the same records, but never pair new filters with old rows.
    placeholderData: (data, prior) => prior?.queryKey[1] === scope ? data : undefined,
  })

  const items = trail.data?.items ?? []
  const chosen = items.find((one: QueryRecord) => one.id === open)
  const total = trail.data?.total ?? 0
  const activeFilterCount = Object.values(filters).filter(Boolean).length
  const filterLabel = t('audit.filters') + (activeFilterCount ? ` (${activeFilterCount})` : '')
  const narrowed = Boolean(asked || activeFilterCount)
  const clearFilters = () => {
    setFilters(emptyFilters)
    filterButton.current?.focus()
    setPage(1)
  }

  // A header toggles its own column: first press sorts by it, the next turns it around.
  const sortBy = (key: string) => {
    if (sort === key) setDesc(!desc)
    else {
      setSort(key)
      setDesc(key === 'time' || key === 'elapsed' || key === 'rows')
    }
    setPage(1)
  }

  const copy = (record: QueryRecord) => {
    void navigator.clipboard.writeText(record.statement).then(
      () => push('success', t('audit.statementCopied')),
      () => push('error', t('audit.statementCopyFailed')),
    )
  }

  return (
    <div className="section query-log" aria-busy={trail.isFetching}>
      <div className="audit-search-row">
        <ResourceSearch label={t('audit.searchStatement')} value={keyword} onChange={setKeyword} />
        <div className="query-filter-actions">
          <IconButton ref={filterButton} type="button" label={filterLabel} aria-haspopup="dialog"
            className="query-filter" data-filtered={activeFilterCount > 0} onClick={() => setFiltersOpen(true)}>
            <FunnelIcon size={18} />
            {activeFilterCount > 0 ? <span aria-hidden="true">{activeFilterCount}</span> : null}
          </IconButton>
          {activeFilterCount > 0 ? <ClearFilters active onClear={clearFilters} /> : null}
        </div>
      </div>
      {(filters.period || filters.target || filters.status) && <div className="query-log-scope">
        {filters.period && <span>
          {logTime.formatRange(new Date(filters.period.from), new Date(filters.period.to))}
          <IconButton type="button" label={t('insights.clearPeriod')} onClick={() => {
            setFilters({ ...filters, period: undefined })
            setPage(1)
          }}><CloseIcon size={14} /></IconButton>
        </span>}
        {filters.target && <span>
          {filters.target}
          <IconButton type="button" label={t('insights.clearTarget')} onClick={() => {
            setFilters({ ...filters, target: undefined })
            setPage(1)
          }}><CloseIcon size={14} /></IconButton>
        </span>}
        {filters.status && <span>
          {t(queryStatuses[filters.status as keyof typeof queryStatuses])}
          <IconButton type="button" label={t('insights.clearStatus')} onClick={() => {
            setFilters({ ...filters, status: '' })
            setPage(1)
          }}><CloseIcon size={14} /></IconButton>
        </span>}
      </div>}
      {trail.isPending ? (
        <div className="panel-loading">
          <Spinner />
        </div>
      ) : trail.isError && !trail.data ? (
        <div className="content">
          <p className="field-error" role="alert">{errorText(trail.error)}</p>
          <Button type="button" size="sm" onClick={() => void trail.refetch()}>{t('common.retry')}</Button>
        </div>
      ) : items.length === 0 ? (
        <EmptyState
          title={narrowed ? t('audit.noMatchingQueries') : t('audit.noQueries')}
          description={narrowed ? '' : t('audit.noQueriesHint')}
        />
      ) : (<>
        <div className="query-log-compact">
          <div className="query-log-order">
            <Select aria-label={t('audit.sortQueries')} value={sort} onChange={(event) => sortBy(event.currentTarget.value)}>
              {COLUMNS.map(({ key, label }) => <option key={key} value={key}>{t(label)}</option>)}
            </Select>
            <IconButton type="button" label={t(desc ? 'audit.sortAscending' : 'audit.sortDescending')}
              onClick={() => sortBy(sort)}>
              <SortDirectionIcon descending={desc} />
            </IconButton>
          </div>
          <ul className="query-log-records">
            {items.map((record) => <li key={record.id}>
              <button className="query-log-row" type="button" aria-haspopup="dialog" onClick={() => setOpen(record.id)}>
                <span className="query-log-identity" title={querySource(record)}>{querySource(record)}</span>
                <span className="query-log-status" data-status={record.status}>{t(queryStatuses[record.status])}</span>
                <span className="query-log-meta"><time dateTime={record.createdAt}>{dateTime(record.createdAt)}</time><span>{record.elapsedMs}ms</span></span>
                <ChevronRightIcon size={14} aria-hidden="true" />
              </button>
            </li>)}
          </ul>
        </div>
        <div className="table-scroll query-log-wide" role="region" aria-label={t('nav.queryLog')}>
          <table className="audit-table">
            <colgroup>{COLUMNS.map(({ key }) => <col key={key} className={`query-col-${key}`} />)}</colgroup>
            <thead>
              <tr>
                {COLUMNS.map((column) => (
                  <SortHeader key={column.key} column={column.key} label={t(column.label)}
                    className={column.numeric ? 'audit-th audit-th-num' : 'audit-th'}
                    sort={sort} order={desc ? 'desc' : 'asc'} onSort={sortBy} />
                ))}
              </tr>
            </thead>
            <tbody>
              {items.map((record) => {
                const timestamp = logTime.format(new Date(record.createdAt))
                const datasets = queryDatasets(record)
                return <tr key={record.id} className="audit-tr" onClick={(event) => {
                  event.currentTarget.querySelector('button')?.focus({ preventScroll: true })
                  setOpen(record.id)
                }}>
                  <td className="audit-td-when">
                    <button type="button" className="audit-query-open" aria-haspopup="dialog"
                      aria-label={[t('audit.showStatement'), querySource(record), timestamp].join(' · ')}>
                      <time dateTime={record.createdAt} title={dateTime(record.createdAt)}>
                        {timestamp}
                      </time>
                      <ChevronRightIcon size={14} aria-hidden="true" />
                    </button>
                  </td>
                  <td className="audit-td-name" title={datasets}>
                    {datasets || '—'}
                  </td>
                  <td className="audit-td-name" title={record.dataSourceSlug}>{record.dataSourceSlug || '—'}</td>
                  <td>
                    <span className="query-log-status" data-status={record.status}>{t(queryStatuses[record.status])}</span>
                  </td>
                  <td className="audit-td-name" title={record.actorName}>{record.actorName || '—'}</td>
                  <td className="audit-td-num" title={record.elapsedMs + 'ms'}>{record.elapsedMs}ms</td>
                  <td className="audit-td-num" title={String(record.rowCount)}>{record.rowCount}</td>
                </tr>
              })}
            </tbody>
          </table>
        </div>
      </>)}

      {filtersOpen ? <QueryFilterDialog value={filters} onClose={() => setFiltersOpen(false)} onApply={(next) => {
        setFilters(next)
        setPage(1)
        setFiltersOpen(false)
      }} /> : null}
      <Modal
        open={Boolean(chosen)}
        onClose={() => setOpen('')}
        title={chosen ? `${querySource(chosen)} · ${t(queryStatuses[chosen.status])}` : ''}
        size="lg"
        headerActions={chosen && <IconButton type="button" label={t('audit.copyStatement')}
          onClick={() => copy(chosen)}>
          <CopyIcon size={16} />
        </IconButton>}
      >
        {chosen ? (
          <div className="audit-detail">
            <p className="audit-detail-meta">
              {dateTime(chosen.createdAt)}（{relative(chosen.createdAt)}） · {chosen.source}
              {chosen.actorName ? ` · ${chosen.actorName}` : ''} · {chosen.rowCount} {t('audit.rows')} ·{' '}
              {chosen.elapsedMs}ms
            </p>
            {/* The vendor's sentence, on its own line and allowed to wrap: it is the reason somebody
                opened this row, and a chip cuts it in half. */}
            {chosen.error ? <p className="audit-detail-error">{chosen.error}</p> : null}
            <pre className="audit-statement">{chosen.statement}</pre>
          </div>
        ) : null}
      </Modal>
      {total > 0 ? (
        <Pagination
          page={page}
          pageSize={PAGE_SIZE}
          total={total}
          onPageChange={setPage}
          note={t('audit.windowQueries')}
        />
      ) : (
        <p className="audit-foot-note">{t('audit.windowQueries')}</p>
      )}
    </div>
  )
}

function QueryFilterDialog({ value, onApply, onClose }: {
  value: QueryFilters
  onApply: (filters: QueryFilters) => void
  onClose: () => void
}) {
  const { t } = useI18n()
  const [draft, setDraft] = useState(value)
  const formId = useId()
  const update = <K extends keyof QueryFilters>(key: K, next: QueryFilters[K]) => {
    setDraft((current) => ({ ...current, [key]: next }))
  }
  const datasets = useQuery({
    queryKey: ['datasets', 'query-log-picker'],
    queryFn: () => collectPages((page, pageSize) => api.listDatasets({ page, pageSize })),
    staleTime: 5 * 60_000,
  })
  const sources = useQuery({
    queryKey: ['datasources', 'query-log-picker'],
    queryFn: () => collectPages((page, pageSize) => api.listDataSources({ page, pageSize })),
    staleTime: 5 * 60_000,
  })
  const people = useQuery({
    queryKey: ['users', 'query-log-picker'],
    queryFn: () => collectPages((page, pageSize) => api.listUsers({ page, pageSize })),
    staleTime: 5 * 60_000,
  })

  return (
    <Modal open title={t('audit.filters')} onClose={onClose} footer={
      <>
        <Button type="button" variant="ghost" disabled={!Object.values(draft).some(Boolean)}
          onClick={() => setDraft(emptyFilters)}>{t('common.clear')}</Button>
        <Button type="submit" variant="primary" form={formId} aria-label={t('audit.applyFilters')}>{t('common.apply')}</Button>
      </>
    }>
      <form id={formId} className="audit-filter-form" onSubmit={(event) => {
        event.preventDefault()
        onApply(draft)
      }}>
        <Field label={t('audit.colTime')}>
          <Select value={draft.period ? 'period' : draft.span} onChange={(event) => {
            const next = event.target.value
            setDraft({ ...draft, period: next === 'period' ? value.period : undefined, span: next === 'period' ? '' : next as Span })
          }}>
            {value.period && <option value="period">{t('insights.selected')}</option>}
            <option value="">{t('audit.anyTime')}</option>
            <option value="hour">{t('audit.spanHour')}</option>
            <option value="day">{t('audit.spanDay')}</option>
            <option value="week">{t('audit.spanWeek')}</option>
            <option value="month">{t('audit.spanMonth')}</option>
          </Select>
        </Field>
        <Field label={t('audit.colStatus')}>
          <Select value={draft.status} onChange={(event) => update('status', event.target.value)}>
            <option value="">{t('audit.anyStatus')}</option>
            {Object.entries(queryStatuses).map(([status, label]) => <option key={status} value={status}>{t(label)}</option>)}
          </Select>
        </Field>
        {draft.target && <div className="query-log-scope">
          <span>{t('insights.target')} · {draft.target}
            <IconButton type="button" label={t('insights.clearTarget')} onClick={() => update('target', undefined)}>
              <CloseIcon size={14} />
            </IconButton>
          </span>
        </div>}
        <Field label={t('audit.colDataset')}>
          <Combobox editable placeholder={t('audit.anyDataset')} value={draft.datasetId}
            onChange={(next) => update('datasetId', next)}
            options={[
              { value: '', label: t('audit.anyDataset') },
              ...(datasets.data ?? []).map((item) => ({ value: item.id, label: resourceLabel(item), keywords: item.slug })),
            ]} />
        </Field>
        <Field label={t('audit.colSource')}>
          <Combobox editable placeholder={t('audit.anySource')} value={draft.dataSourceId}
            onChange={(next) => update('dataSourceId', next)}
            options={[
              { value: '', label: t('audit.anySource') },
              ...(sources.data ?? []).map((item) => ({ value: item.id, label: resourceLabel(item), keywords: item.slug })),
            ]} />
        </Field>
        <Field label={t('audit.colActor')}>
          <Combobox editable placeholder={t('audit.anyActor')} value={draft.actorId}
            onChange={(next) => update('actorId', next)}
            options={[
              { value: '', label: t('audit.anyActor') },
              ...(people.data ?? []).map((item) => ({ value: item.id, label: item.name || item.username, keywords: `${item.username} ${item.email}` })),
            ]} />
        </Field>
        <Field label={t('audit.minElapsed')}>
          <Input type="number" min={0} inputMode="numeric" value={draft.floor} onChange={(event) => update('floor', event.target.value)} />
        </Field>
        <Field label={t('audit.rowsFloor')}>
          <Input type="number" min={0} inputMode="numeric" value={draft.rowsFloor} onChange={(event) => update('rowsFloor', event.target.value)} />
        </Field>
      </form>
    </Modal>
  )
}
