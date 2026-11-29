import { FunnelIcon } from '@console/components/icons'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  Button,
  Combobox,
  EmptyState,
  Input,
  Modal,
  Pagination,
  Select,
  Spinner,
} from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { useToast } from '@console/state/toast'
import type { QueryRecord } from '@console/types'

const PAGE_SIZE = 20

// The narrower questions this page can be asked: this dataset, this connection, this person, since
// this morning, touching this table. The endpoint has taken all of them since it was written; the
// page asked about status and nothing else, which is a log nobody can search.
const SPANS = ['', 'hour', 'day', 'week', 'month'] as const
type Span = (typeof SPANS)[number]

const SPAN_HOURS: Record<Exclude<Span, ''>, number> = {
  hour: 1,
  day: 24,
  week: 24 * 7,
  month: 24 * 30,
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
  { key: 'statement', label: 'audit.colStatement', numeric: false },
] as const

/**
 * The filter for one column, in that column's header: an icon that opens a panel under it.
 *
 * Not a second row of controls — a table with a filter row is a table with two headers, and the one
 * people read is the first. The icon is small, sits at the end of the header, and says whether it is
 * narrowing anything.
 */
function HeaderFilter({ active, label, children }: { active: boolean; label: string; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const [at, setAt] = useState({ left: 0, top: 0 })
  const button = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const closing = useRef<number | undefined>(undefined)

  const show = () => {
    window.clearTimeout(closing.current)
    const box = button.current?.getBoundingClientRect()
    if (!box) return
    setAt({ left: box.left, top: box.bottom + 6 })
    setOpen(true)
  }
  // A pointer on its way from the icon to the panel crosses a few pixels of table; leaving without
  // that grace closes the panel before it can be reached.
  const hide = () => {
    closing.current = window.setTimeout(() => setOpen(false), 140)
  }

  return (
    <>
      <button
        ref={button}
        type="button"
        className={active ? 'audit-filter is-on' : 'audit-filter'}
        aria-label={label}
        aria-expanded={open}
        onMouseEnter={show}
        onMouseLeave={hide}
        onFocus={show}
        onBlur={hide}
        onClick={() => (open ? setOpen(false) : show())}
      >
        <FunnelIcon size={12} />
      </button>
      {open
        ? createPortal(
            <div
              ref={panel}
              className="audit-filter-panel"
              role="group"
              aria-label={label}
              style={{ left: at.left, top: at.top }}
              onMouseEnter={() => window.clearTimeout(closing.current)}
              onMouseLeave={hide}
            >
              {children}
            </div>,
            document.body,
          )
        : null}
    </>
  )
}

const statusChip = (status: string) =>
  status === 'ok' ? 'access-chip' : 'access-chip access-chip-bad'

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
  const { t, dateTime, relative } = useI18n()
  const { push } = useToast()
  const [status, setStatus] = useState('')
  const [datasetId, setDatasetId] = useState('')
  const [dataSourceId, setDataSourceId] = useState('')
  const [actorId, setActorId] = useState('')
  const [span, setSpan] = useState<Span>('')
  // A floor in milliseconds, typed: any number, not the four somebody guessed when this page was
  // written. '' is no floor.
  const [floor, setFloor] = useState('')
  const [rowsFloor, setRowsFloor] = useState('')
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
    const timer = setTimeout(() => setAsked(keyword.trim()), 300)
    return () => clearTimeout(timer)
  }, [keyword])

  // Every filter starts the log again at the first page: page four of a different question is a
  // page nobody asked for.
  const narrow = <T,>(set: (value: T) => void) => (value: T) => {
    set(value)
    setPage(1)
  }

  const trail = useQuery({
    queryKey: ['queryLog', { status, datasetId, dataSourceId, actorId, span, floor, rowsFloor, asked, sort, desc, page }],
    queryFn: () =>
      api.listAuditQueries({
        status: status || undefined,
        datasetId: datasetId || undefined,
        dataSourceId: dataSourceId || undefined,
        actorId: actorId || undefined,
        q: asked || undefined,
        minElapsedMs: floor ? Number(floor) : undefined,
        minRows: rowsFloor ? Number(rowsFloor) : undefined,
        from: since(span),
        sort: sort === 'time' ? undefined : sort,
        dir: desc ? 'desc' : 'asc',
        pageSize: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      }),
    placeholderData: keepPreviousData,
  })

  // What the three pickers offer. A log page that loaded every dataset before it could be read
  // would cost more than the log; the pickers' own filter is what narrows a list longer than this.
  const datasets = useQuery({
    queryKey: ['datasets', 'query-log-picker'],
    queryFn: () => api.listDatasets({ pageSize: 200 }),
    staleTime: 5 * 60_000,
  })
  const sources = useQuery({
    queryKey: ['datasources', 'query-log-picker'],
    queryFn: () => api.listDataSources({ pageSize: 200 }),
    staleTime: 5 * 60_000,
  })
  const people = useQuery({
    queryKey: ['users', 'query-log-picker'],
    queryFn: () => api.listUsers({ pageSize: 200 }),
    staleTime: 5 * 60_000,
  })

  const items = trail.data?.items ?? []
  const chosen = items.find((one: QueryRecord) => one.id === open)
  const total = trail.data?.total ?? 0
  const narrowed = Boolean(asked || status || datasetId || dataSourceId || actorId || span || floor)

  // A header toggles its own column: first press sorts by it, the next turns it around.
  const sortBy = (key: string) => {
    if (sort === key) setDesc(!desc)
    else {
      setSort(key)
      setDesc(key === 'time' || key === 'elapsed' || key === 'rows')
    }
    setPage(1)
  }

  // Each column's filter, as the header asks for it: the control itself, not a row of them.
  const filterFor = (key: string) => {
    if (key === 'time') {
      return (
        <HeaderFilter active={Boolean(span)} label={t('audit.anyTime')}>
          <Select
            aria-label={t('audit.anyTime')}
            value={span}
            onChange={(event) => narrow(setSpan)(event.target.value as Span)}
          >
            <option value="">{t('audit.anyTime')}</option>
            <option value="hour">{t('audit.spanHour')}</option>
            <option value="day">{t('audit.spanDay')}</option>
            <option value="week">{t('audit.spanWeek')}</option>
            <option value="month">{t('audit.spanMonth')}</option>
          </Select>
        </HeaderFilter>
      )
    }
    if (key === 'dataset') {
      return (
        <HeaderFilter active={Boolean(datasetId)} label={t('audit.anyDataset')}>
          <Combobox
            editable
            aria-label={t('audit.anyDataset')}
            placeholder={t('audit.anyDataset')}
            value={datasetId}
            onChange={narrow(setDatasetId)}
            options={[
              { value: '', label: t('audit.anyDataset') },
              ...(datasets.data?.items ?? []).map((one) => ({
                value: one.id, label: one.name || one.slug, keywords: one.slug,
              })),
            ]}
          />
        </HeaderFilter>
      )
    }
    if (key === 'source') {
      return (
        <HeaderFilter active={Boolean(dataSourceId)} label={t('audit.anySource')}>
          <Combobox
            editable
            aria-label={t('audit.anySource')}
            placeholder={t('audit.anySource')}
            value={dataSourceId}
            onChange={narrow(setDataSourceId)}
            options={[
              { value: '', label: t('audit.anySource') },
              ...(sources.data?.items ?? []).map((one) => ({
                value: one.id, label: one.name || one.slug, keywords: one.slug,
              })),
            ]}
          />
        </HeaderFilter>
      )
    }
    if (key === 'status') {
      return (
        <HeaderFilter active={Boolean(status)} label={t('audit.anyStatus')}>
          <Select
            aria-label={t('audit.anyStatus')}
            value={status}
            onChange={(event) => narrow(setStatus)(event.target.value)}
          >
            <option value="">{t('audit.anyStatus')}</option>
            <option value="ok">{t('audit.statusOk')}</option>
            <option value="failed">{t('audit.statusFailed')}</option>
            <option value="cancelled">{t('audit.statusCancelled')}</option>
            <option value="running">{t('audit.statusRunning')}</option>
          </Select>
        </HeaderFilter>
      )
    }
    if (key === 'actor') {
      return (
        <HeaderFilter active={Boolean(actorId)} label={t('audit.anyActor')}>
          <Combobox
            editable
            aria-label={t('audit.anyActor')}
            placeholder={t('audit.anyActor')}
            value={actorId}
            onChange={narrow(setActorId)}
            options={[
              { value: '', label: t('audit.anyActor') },
              ...(people.data?.items ?? []).map((one) => ({
                value: one.id, label: one.name || one.username, keywords: `${one.username} ${one.email}`,
              })),
            ]}
          />
        </HeaderFilter>
      )
    }
    if (key === 'rows') {
      return (
        <HeaderFilter active={Boolean(rowsFloor)} label={t('audit.rowsFloor')}>
          <Input
            type="number"
            min={0}
            inputMode="numeric"
            aria-label={t('audit.rowsFloor')}
            placeholder={t('audit.rowsFloor')}
            value={rowsFloor}
            onChange={(event) => narrow(setRowsFloor)(event.target.value)}
          />
        </HeaderFilter>
      )
    }
    if (key === 'rows') {
      return (
        <HeaderFilter active={Boolean(rowsFloor)} label={t('audit.rowsFloor')}>
          <Input
            type="number"
            min={0}
            inputMode="numeric"
            aria-label={t('audit.rowsFloor')}
            placeholder={t('audit.rowsFloor')}
            value={rowsFloor}
            onChange={(event) => narrow(setRowsFloor)(event.target.value)}
          />
        </HeaderFilter>
      )
    }
    if (key === 'elapsed') {
      return (
        <HeaderFilter active={Boolean(floor)} label={t('audit.anySpeed')}>
          <Input
            type="number"
            min={0}
            inputMode="numeric"
            aria-label={t('audit.anySpeed')}
            placeholder={t('audit.slowPlaceholder')}
            value={floor}
            onChange={(event) => narrow(setFloor)(event.target.value)}
          />
        </HeaderFilter>
      )
    }
    return null
  }

  const copy = (record: QueryRecord) => {
    void navigator.clipboard.writeText(record.statement).then(
      () => push('success', t('audit.statementCopied')),
      () => push('error', t('audit.statementCopyFailed')),
    )
  }

  return (
    <div className="section">
      {/* The one control that is a text box, on a line of its own: a search field squeezed between
          two pickers is a field nobody sees. */}
      <div className="audit-search-row">
        <Input
          className="audit-search"
          value={keyword}
          placeholder={t('audit.searchStatement')}
          aria-label={t('audit.searchStatement')}
          onChange={(event) => {
            setKeyword(event.target.value)
            setPage(1)
          }}
        />
      </div>
      {trail.isPending ? (
        <div className="panel-loading">
          <Spinner />
        </div>
      ) : items.length === 0 ? (
        <EmptyState
          title={narrowed ? t('audit.noMatchingQueries') : t('audit.noQueries')}
          description={t('audit.noQueriesHint')}
        />
      ) : (
        <table className="audit-table">
          {/* Widths are the filters' widths: a column is as wide as the control somebody types in,
              not just as the value it prints. */}
          <colgroup>
            <col style={{ width: '11rem' }} />
            <col style={{ width: '11rem' }} />
            <col style={{ width: '10rem' }} />
            <col style={{ width: '8rem' }} />
            <col style={{ width: '7rem' }} />
            <col style={{ width: '7rem' }} />
            <col style={{ width: '4rem' }} />
            <col />
          </colgroup>
          <thead>
            <tr>
              {COLUMNS.map((column) => {
                const active = sort === column.key
                const sortable = column.key !== 'statement'
                return (
                  <th
                    key={column.key}
                    className={column.numeric ? 'audit-th audit-th-num' : 'audit-th'}
                    aria-sort={active ? (desc ? 'descending' : 'ascending') : undefined}
                  >
                    <span className="audit-th-inner">
                      {sortable ? (
                        <button type="button" className="audit-sort" onClick={() => sortBy(column.key)}>
                          {t(column.label)}
                          <span className="audit-sort-mark">{active ? (desc ? '↓' : '↑') : ''}</span>
                        </button>
                      ) : (
                        <span className="audit-th-label">{t(column.label)}</span>
                      )}
                      {filterFor(column.key)}
                    </span>
                  </th>
                )
              })}
            </tr>
          </thead>
          <tbody>
            {items.map((record: QueryRecord) => (
              // The whole line opens the statement: it is written to look like one row of a table,
              // and a row that only responds on three characters is a row people click twice.
              <tr
                key={record.id}
                className="audit-tr"
                tabIndex={0}
                onClick={() => setOpen(record.id)}
                onKeyDown={(event) => { if (event.key === 'Enter') setOpen(record.id) }}
              >
                <td className="audit-td-when">{dateTime(record.createdAt)}</td>
                <td className="audit-td-name">{record.datasetSlugs?.join(', ') || record.datasetSlug || '—'}</td>
                <td className="audit-td-name">{record.dataSourceSlug || '—'}</td>
                <td>
                  <span className={statusChip(record.status)}>{record.status}</span>
                </td>
                <td className="audit-td-name">{record.actorName || '—'}</td>
                <td className="audit-td-num">{record.elapsedMs}ms</td>
                <td className="audit-td-num">{record.rowCount}</td>
                <td className="audit-td-sql">{record.statement}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      <Modal
        open={Boolean(chosen)}
        onClose={() => setOpen('')}
        title={chosen ? `${chosen.datasetSlugs?.join(', ') || chosen.datasetSlug || chosen.dataSourceSlug || '—'} · ${chosen.status}` : ''}
        size="lg"
        footer={
          <Button variant="secondary" size="sm" onClick={() => chosen && copy(chosen)}>
            {t('audit.copyStatement')}
          </Button>
        }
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
      {/* Where the trail is and how far back it goes, on one line: both are about the list, and two
          muted lines under a list read as an unfinished page. */}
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
