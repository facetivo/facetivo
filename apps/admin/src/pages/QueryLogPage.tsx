import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  Button,
  Combobox,
  EmptyState,
  Input,
  Pagination,
  Select,
  Spinner,
} from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { api } from '@console/lib/api'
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
  // A floor in milliseconds, as the picker writes it: 100, 1000, 5000, 30000, or '' for no floor.
  const [floor, setFloor] = useState('')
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
    queryKey: ['queryLog', { status, datasetId, dataSourceId, actorId, span, floor, asked, page }],
    queryFn: () =>
      api.listAuditQueries({
        status: status || undefined,
        datasetId: datasetId || undefined,
        dataSourceId: dataSourceId || undefined,
        actorId: actorId || undefined,
        q: asked || undefined,
        minElapsedMs: floor ? Number(floor) : undefined,
        from: since(span),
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
  const total = trail.data?.total ?? 0
  const narrowed = Boolean(asked || status || datasetId || dataSourceId || actorId || span || floor)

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
      <div className="toolbar">
        <div className="toolbar-filters">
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
          <Combobox
            className="combo-compact"
            aria-label={t('audit.anyDataset')}
            placeholder={t('audit.anyDataset')}
            value={datasetId}
            onChange={narrow(setDatasetId)}
            options={[
              { value: '', label: t('audit.anyDataset') },
              ...(datasets.data?.items ?? []).map((one) => ({
                value: one.id,
                label: one.name || one.slug,
                keywords: one.slug,
              })),
            ]}
          />
          <Combobox
            className="combo-compact"
            aria-label={t('audit.anySource')}
            placeholder={t('audit.anySource')}
            value={dataSourceId}
            onChange={narrow(setDataSourceId)}
            options={[
              { value: '', label: t('audit.anySource') },
              ...(sources.data?.items ?? []).map((one) => ({
                value: one.id,
                label: one.name || one.slug,
                keywords: one.slug,
              })),
            ]}
          />
          <Combobox
            className="combo-compact"
            aria-label={t('audit.anyActor')}
            placeholder={t('audit.anyActor')}
            value={actorId}
            onChange={narrow(setActorId)}
            options={[
              { value: '', label: t('audit.anyActor') },
              ...(people.data?.items ?? []).map((one) => ({
                value: one.id,
                label: one.name || one.username,
                keywords: `${one.username} ${one.email}`,
              })),
            ]}
          />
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
          <Select
            aria-label={t('audit.anySpeed')}
            value={floor}
            onChange={(event) => narrow(setFloor)(event.target.value)}
          >
            <option value="">{t('audit.anySpeed')}</option>
            <option value="100">{t('audit.speed100')}</option>
            <option value="1000">{t('audit.speed1s')}</option>
            <option value="5000">{t('audit.speed5s')}</option>
            <option value="30000">{t('audit.speed30s')}</option>
          </Select>
        </div>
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
        <div className="access-list">
          {items.map((record: QueryRecord) => {
            const shown = open === record.id
            return (
              <div key={record.id} className="audit-entry">
                <div className="access-row">
                  <div className="access-row-main">
                    <span className="access-row-name">
                      {record.datasetSlug || record.dataSourceSlug || '—'}
                      <span className="access-chip">{record.source}</span>
                      <span className="access-chip">{record.status}</span>
                      {record.error ? (
                        <span className="access-chip access-chip-bad">{record.error}</span>
                      ) : null}
                    </span>
                    <span className="access-row-meta">
                      {dateTime(record.createdAt)}（{relative(record.createdAt)}）· {record.rowCount}{' '}
                      {t('audit.rows')} · {record.elapsedMs}ms
                    </span>
                    {/* The first line of a paragraph, always; the whole of it is one click away. A
                        log where every row carried its statement would be a wall of SQL. */}
                    <span className="access-row-meta audit-line">{record.statement}</span>
                  </div>
                  <Button
                    size="sm"
                    variant="ghost"
                    aria-expanded={shown}
                    onClick={() => setOpen(shown ? '' : record.id)}
                  >
                    {shown ? t('audit.hideStatement') : t('audit.showStatement')}
                  </Button>
                </div>
                {shown ? (
                  <div className="audit-full">
                    <pre className="audit-statement">{record.statement}</pre>
                    <div className="audit-full-actions">
                      <Button size="sm" variant="ghost" onClick={() => copy(record)}>
                        {t('audit.copyStatement')}
                      </Button>
                    </div>
                  </div>
                ) : null}
              </div>
            )
          })}
        </div>
      )}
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
