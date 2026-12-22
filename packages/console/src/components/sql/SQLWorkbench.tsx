import { lazy, Suspense, useId, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type CSSProperties, type KeyboardEvent, type ReactNode } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { PanelResize, useContainerWidth, usePairedPanelResize, usePanelSize } from '../PanelResize'
import { Button, IconButton, InfoTip, Select, Spinner, Tabs } from '../ui'
import { ChevronDownIcon, ChevronLeftIcon, ChevronRightIcon, ClockIcon, CopyIcon, DownloadIcon, PanelLeftIcon, PlayIcon } from '../icons'
import { useI18n } from '../../i18n'
import { ApiError } from '../../lib/api'
import { metricError, metricErrorOffset } from '../dataset/fields/metricError'
import type { SQLResultPage, SQLRun, SQLRunError, SQLRunInput } from '../../types'
import type { SQLEditorHandle, SQLCompletion } from './SQLEditor'
import { SQLText } from './SQLText'
import { statementAt, type SQLDialect } from './statement'
import './workbench.css'

const Editor = lazy(() => import('./SQLEditor'))
const PAGE_SIZE = 100
const active = (run?: SQLRun) => run?.status === 'queued' || run?.status === 'running' || run?.status === 'cancelling'
const COMPACT_PANELS = '(max-width: 900px)'

function subscribeToPanelWidth(change: () => void) {
  const media = window.matchMedia(COMPACT_PANELS)
  media.addEventListener('change', change)
  return () => media.removeEventListener('change', change)
}

const compactPanels = () => window.matchMedia(COMPACT_PANELS).matches
type Panel = 'catalog' | 'history'
type CatalogInsert = (text: string, starterEdit?: { from: number; to: number; text: string }) => void

export interface SQLWorkbenchAPI {
  submit: (input: SQLRunInput) => Promise<{ run: SQLRun }>
  list: (cursor?: string) => Promise<{ items: SQLRun[]; nextCursor?: string }>
  run: (id: string) => Promise<{ run: SQLRun }>
  result: (id: string, position: number, offset: number, limit: number) => Promise<SQLResultPage>
  cancel: (id: string) => Promise<void>
}

export function SQLWorkbench({
  title, scopeKey, runID, openRun, api, dialect, initialSQL = '', canRun = true, script = false, catalog,
  target, backLink, compact: containerCompact, domainId, completions, actions, scopeNotice, scopeName, onLoadRun, showTitle = true,
}: {
  title: string
  showTitle?: boolean
  scopeKey: string
  runID: string
  openRun: (id: string) => void
  api: SQLWorkbenchAPI
  dialect: SQLDialect
  initialSQL?: string
  canRun?: boolean
  script?: boolean
  target: ReactNode
  backLink?: ReactNode
  compact?: boolean
  domainId?: string
  catalog: (insert: CatalogInsert) => ReactNode
  scopeNotice?: ReactNode
  scopeName?: (domainId?: string) => string
  completions: SQLCompletion[]
  actions?: (statement: () => string, empty: boolean) => ReactNode
  onLoadRun?: (run: SQLRun) => void
}) {
  const { t, locale, dateTime, errorText, fieldText } = useI18n()
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState<{ sql: string; domainId?: string; starter?: string }>()
  const sql = draft?.sql ?? initialSQL
  const changeSQL = (value: string) => setDraft((current) => {
    if (current?.starter === value && current.domainId === domainId) return undefined
    if (current?.sql === value) return current
    return current && (current.sql.trim() || current.starter !== undefined)
      ? { ...current, sql: value }
      : { sql: value, domainId, ...(current || !initialSQL ? {} : { starter: initialSQL }) }
  })
  const [rows, setRows] = useState(500)
  const previewLimitId = useId()
  const detailsId = useId()
  const [detailsFor, setDetailsFor] = useState<string>()
  const native = dialect !== 'dataset'
  const [editorSize, setEditorSize] = usePanelSize(native ? 'facetivo.admin.height.sql-editor' : undefined, native ? 42 : 25, 20, 64)
  const drag = useRef<{ pointer: number; y: number; size: number } | null>(null)
  const editorId = useId()
  const resizeEditor = (size: number) => setEditorSize(Math.round(Math.max(20, Math.min(64, size))))
  const viewportCompact = useSyncExternalStore(subscribeToPanelWidth, compactPanels)
  const body = useContainerWidth<HTMLDivElement>()
  // A smaller desktop can still fit the editor and one resizable side panel.
  const compact = containerCompact ?? (viewportCompact || (native && body.width < 600))
  const singleSide = native && body.width < 832
  const [desktopPanels, setDesktopPanels] = useState({ catalog: true, history: false })
  const [compactPanel, setCompactPanel] = useState<Panel | null>(null)
  const historyOpen = compact ? compactPanel === 'history' : desktopPanels.history
  const catalogOpen = compact ? compactPanel === 'catalog' : desktopPanels.catalog && (!singleSide || !historyOpen)
  const split = native && !compact
  const { left: catalogResize, right: historyResize } = usePairedPanelResize({
    leftKey: native ? 'facetivo.admin.width.sql-catalog' : undefined,
    rightKey: native ? 'facetivo.admin.width.sql-history' : undefined,
    leftOpen: catalogOpen, rightOpen: historyOpen, availableWidth: body.width - 384,
    initialWidth: Math.min(256, Math.max(176, window.innerWidth * 0.18)), minWidth: 176, maxWidth: 520,
  })
  const catalogId = useId()
  const historyId = useId()
  const catalogPanel = useRef<HTMLElement>(null)
  const historyPanel = useRef<HTMLElement>(null)
  const catalogTrigger = useRef<HTMLButtonElement>(null)
  const historyTrigger = useRef<HTMLButtonElement>(null)
  const resultsHead = useRef<HTMLDivElement>(null)
  const focusAfterPanelChange = useRef<Panel | 'results' | null>(null)
  useLayoutEffect(() => {
    const target = focusAfterPanelChange.current
    focusAfterPanelChange.current = null
    if (target === 'results') resultsHead.current?.focus()
    if (target === 'catalog' && catalogOpen) catalogPanel.current?.focus({ preventScroll: true })
    if (target === 'history' && historyOpen) historyPanel.current?.focus({ preventScroll: true })
  }, [catalogOpen, historyOpen])
  const [submitted, setSubmitted] = useState<{ run: string; draft: string; offset: number }>()
  const [previous, setPrevious] = useState<string>()
  const editor = useRef<SQLEditorHandle | null>(null)
  const fallback = useRef<HTMLTextAreaElement>(null)
  const focusedStarter = useRef<string | undefined>(undefined)
  const runRequest = useRef<{ signature: string; key: string }>(null)
  const submitting = useRef(false)
  const runKey = ['sql-run', scopeKey, runID]
  const listKey = ['sql-run-history', scopeKey]
  const runQuery = useQuery({
    queryKey: runKey,
    queryFn: () => api.run(runID),
    enabled: Boolean(runID),
    refetchInterval: (query) => {
      const run = query.state.data?.run
      if (!run) return false
      if (!active(run)) return false
      const seconds = (Date.now() - Date.parse(run.queuedAt)) / 1000
      return seconds < 5 ? 250 : seconds < 30 ? 750 : 2000
    },
    staleTime: 0,
    retry: 1,
  })
  const run = runQuery.isError ? undefined : runQuery.data?.run
  const historyQuery = useInfiniteQuery({
    queryKey: listKey, queryFn: ({ pageParam }) => api.list(pageParam || undefined), enabled: historyOpen,
    initialPageParam: '', getNextPageParam: (last) => last.nextCursor,
    refetchInterval: (query) => query.state.data?.pages.some((page) => page.items.some(active)) ? 2000 : false,
  })
  const historyTime = useMemo(() => new Intl.DateTimeFormat(locale, {
    month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23',
  }), [locale])
  const historyItems = historyQuery.data?.pages.flatMap((page) => page.items)
  const submit = useMutation({
    mutationFn: ({ input }: { input: SQLRunInput; offset: number; draft: typeof draft; sql: string }) => api.submit(input),
    onSuccess: ({ run: next }, { input, offset, draft: performedDraft, sql: performedSQL }) => {
      if (run?.results?.some((result) => result.kind !== 'error')) setPrevious(run.id)
      setDetailsFor(undefined)
      runRequest.current = null
      queryClient.setQueryData(['sql-run', scopeKey, next.id], { run: next })
      setSubmitted({ run: next.id, offset, draft: performedSQL })
      if (input.sql === performedSQL.trim()) setDraft((current) => current && current === performedDraft
        ? { sql: current.sql, domainId: input.domainId } : current)
      openRun(next.id)
      void queryClient.invalidateQueries({ queryKey: listKey })
    },
    onSettled: () => { submitting.current = false },
  })
  const cancel = useMutation({
    mutationFn: api.cancel,
    onSuccess: (_, id) => {
      void queryClient.invalidateQueries({ queryKey: ['sql-run', scopeKey, id] })
      void queryClient.invalidateQueries({ queryKey: listKey })
    },
  })

  const selection = () => editor.current?.selection() ?? {
    from: fallback.current?.selectionStart ?? 0, to: fallback.current?.selectionEnd ?? 0,
    intentional: focusedStarter.current === sql,
  }
  const current = () => {
    const { from, to } = selection()
    return to > from ? { from, to } : statementAt(sql, from, dialect)
  }
  const selectedSQL = () => {
    const { from, to } = current()
    return sql.slice(from, to).trim()
  }
  const reveal = (offset: number) => {
    if (editor.current) editor.current.reveal(offset)
    else if (fallback.current) {
      fallback.current.focus()
      fallback.current.setSelectionRange(offset, offset)
    }
  }
  const insert: CatalogInsert = (text, starterEdit) => {
    const caret = selection()
    const { from, to, text: value } = !draft && !caret.intentional && starterEdit
      ? starterEdit : { ...caret, text }
    if (editor.current) editor.current.insert(value, { from, to })
    else if (sql.slice(from, to) !== value) changeSQL(sql.slice(0, from) + value + sql.slice(to))
    if (compact) setCompactPanel(null)
    requestAnimationFrame(() => reveal(from + value.length))
  }
  const execute = (wholeScript: boolean) => {
    if (!canRun || submitting.current) return
    const { from, to } = wholeScript ? { from: 0, to: sql.length } : current()
    const raw = sql.slice(from, to)
    const statement = raw.trim()
    if (!statement) return
    const signature = JSON.stringify([statement, domainId, wholeScript, rows])
    if (runRequest.current?.signature !== signature) {
      runRequest.current = { signature, key: crypto.randomUUID() }
    }
    submitting.current = true
    submit.mutate({
      input: { sql: statement, script: wholeScript, maxRows: rows, domainId, submitKey: runRequest.current.key },
      offset: from + raw.length - raw.trimStart().length,
      draft, sql,
    })
  }

  const currentError = submit.variables?.sql === sql && submit.variables.input.domainId === domainId ? submit.error : undefined
  const rejected = currentError instanceof ApiError ? currentError : undefined
  const issue = currentError ? metricError(rejected, { t, locale }) || Object.values(fieldText(currentError)).join(' · ') || errorText(currentError) : ''
  const location = submit.variables && metricErrorOffset(rejected, submit.variables.input.sql)
  const resultEntries = run?.results ?? []
  const hasResultError = resultEntries.some((result) => result.kind === 'error')
  const scriptStopped = run?.status === 'failed' && hasResultError && resultEntries.length > 1
  const settingsDiffer = run && ((run.domainId || undefined) !== domainId || run.maxRows !== rows)
  const draftDiffers = run && (run.sql.trim() !== sql.trim() || settingsDiffer)
  const partialQuery = run && submitted?.run === run.id && submitted.draft === sql && !settingsDiffer && draftDiffers
  const detailsOpen = Boolean(run && detailsFor === run.id)
  const movedDraft = dialect === 'dataset' && draft?.sql.trim() && draft.domainId !== domainId
  // The API assigns a retention deadline to every finished run, including failures.
  // Once it passes, the run endpoint omits the result entries altogether.
  const expired = Boolean(run?.expiresAt && Date.parse(run.expiresAt) <= Date.now())
  const elapsed = run?.startedAt
    ? Math.max(0, ((run.finishedAt ? Date.parse(run.finishedAt) : Date.now()) - Date.parse(run.startedAt)) / 1000)
    : undefined
  const showFailure = (error: SQLRunError) => {
    const position = Number(error.fields?.position)
    const details = Object.entries(error.fields ?? {}).filter(([key]) => key !== 'position').map(([, value]) => value)
    const metricOffset = run && metricErrorOffset(error, run.sql)
    const canReveal = (metricOffset !== undefined || position > 0) && run && submitted?.run === run.id && submitted.draft === sql
    return <div className="sql-workbench-error">
      <p role="alert">{metricError(error, { t, locale }) || details.join(' · ') || error.message}</p>
      {canReveal ? <Button size="sm" onClick={() => {
        reveal((metricOffset ?? [...run.sql].slice(0, position - 1).join('').length) + submitted.offset)
      }}>{t('sql.errorLocation')}</Button> : null}
    </div>
  }

  const showPanel = (panel: Panel, show: boolean) => {
    if (compact) setCompactPanel(show ? panel : null)
    else if (singleSide && show) setDesktopPanels({ catalog: panel === 'catalog', history: panel === 'history' })
    else setDesktopPanels((current) => ({ ...current, [panel]: show }))
  }
  const togglePanel = (panel: Panel, shown: boolean) => {
    if (!shown) focusAfterPanelChange.current = panel
    showPanel(panel, !shown)
  }
  const closePanelOnEscape = (event: KeyboardEvent<HTMLElement>, panel: Panel) => {
    if (event.key !== 'Escape' || event.defaultPrevented) return
    event.preventDefault()
    showPanel(panel, false)
    ;(panel === 'catalog' ? catalogTrigger : historyTrigger).current?.focus()
  }
  const selectHistory = (id: string) => {
    if (id !== runID) setDetailsFor(undefined)
    openRun(id)
    if (!compact) return
    focusAfterPanelChange.current = 'results'
    setCompactPanel(null)
  }

  const historyPane = (
    <aside ref={historyPanel} id={historyId} className="sql-workbench-history" aria-label={t('sql.history')}
      tabIndex={-1} hidden={!historyOpen} onKeyDown={(event) => closePanelOnEscape(event, 'history')}>
      <h2>{t('sql.history')}</h2>
      {historyQuery.isPending ? <Spinner /> : historyQuery.isError ? <p className="field-error" role="alert">
        {errorText(historyQuery.error)} <Button type="button" size="sm" onClick={() =>
          void (historyQuery.isFetchNextPageError ? historyQuery.fetchNextPage() : historyQuery.refetch())}>{t('common.retry')}</Button>
      </p> : null}
      {historyItems?.length === 0 ? <p className="muted">{t('sql.noHistory')}</p> : null}
      {historyItems?.map((item) => {
        const status = item.id === run?.id && active(item) ? run.status : item.status
        return <button type="button" key={item.id} aria-current={item.id === runID ? 'true' : undefined}
          onClick={() => selectHistory(item.id)}>
          <time dateTime={item.queuedAt} title={dateTime(item.queuedAt)}>{historyTime.format(new Date(item.queuedAt))}</time>
          <span data-status={status}>{t(`sql.status.${status}`)}</span>
          <code><SQLText>{item.sql.length > 200 ? item.sql.slice(0, 200) + '…' : item.sql}</SQLText></code>
        </button>
      })}
      {historyQuery.hasNextPage && !historyQuery.isError ? <div>
        <Button type="button" size="sm" loading={historyQuery.isFetchingNextPage}
          onClick={() => void historyQuery.fetchNextPage({ cancelRefetch: false })}>{t('common.loadMore')}</Button>
      </div> : null}
    </aside>
  )

  return <section className="sql-workbench" data-compact={compact || undefined} aria-label={title}>
    <header className="sql-workbench-head" data-has-title={showTitle || undefined}>
      {showTitle && backLink ? <div className="sql-workbench-heading">{backLink}<h1>{title}</h1></div> : showTitle ? <h1>{title}</h1> : null}
      <div className="sql-workbench-target">{target}</div>
      <div className="sql-workbench-actions" role="group" aria-label={t('sql.panels')}>
        <IconButton ref={catalogTrigger} type="button" label={t('sql.catalog')} aria-pressed={catalogOpen}
          aria-controls={catalogId} onClick={() => togglePanel('catalog', catalogOpen)}><PanelLeftIcon size={16} /></IconButton>
        <IconButton ref={historyTrigger} type="button" label={t('sql.history')} aria-pressed={historyOpen}
          aria-controls={historyId} onClick={() => togglePanel('history', historyOpen)}><ClockIcon size={16} /></IconButton>
      </div>
    </header>
    <div className="sql-workbench-body" ref={native ? body.ref : undefined} data-split={split || undefined}
      style={split ? { '--catalog-width': `${catalogResize.width}px`, '--history-width': `${historyResize.width}px` } as CSSProperties : undefined}>
      <aside ref={catalogPanel} id={catalogId} className="sql-workbench-catalog" aria-label={t('sql.catalog')}
        tabIndex={-1} hidden={!catalogOpen} onKeyDown={(event) => closePanelOnEscape(event, 'catalog')}>{catalog(insert)}</aside>
      {split && catalogOpen ? <PanelResize resize={catalogResize} controls={catalogId}
        label={t('workbench.layout.resizePanel', { name: t('sql.catalog') })} /> : null}
      {compact ? historyPane : null}
      <div className="sql-workbench-center">
        <div className="sql-workbench-toolbar">
          <div className="sql-workbench-run-actions">
            <Button variant="primary" size="sm" icon={<PlayIcon size={14} />} loading={submit.isPending}
              disabled={!canRun || !sql.trim()} onClick={() => execute(false)} title={t('sql.runHint')}>
              {t('sql.run')}
            </Button>
            {script ? <Button size="sm" icon={<PlayIcon size={14} />} disabled={!canRun || !sql.trim() || submit.isPending} onClick={() => execute(true)}>{t('sql.runScript')}</Button> : null}
            {actions && canRun ? actions(selectedSQL, !sql.trim()) : null}
          </div>
          <div className="sql-workbench-limit"><label htmlFor={previewLimitId}>{t('sql.previewLimit')}</label>
            <Select id={previewLimitId} value={rows} onChange={(event) => setRows(Number(event.target.value))}>
              {[100, 500, 1000, 2000].map((count) => <option key={count} value={count}>{count.toLocaleString(locale)}</option>)}
            </Select>
            <InfoTip label={t('sql.previewLimit')}>{t('sql.previewLimitHint')}</InfoTip>
          </div>
        </div>
        {scopeNotice ?? (movedDraft ? <p className="sql-workbench-scope-notice" role="status">{t('sql.scopeChangedDraft')}</p> : null)}
        {issue ? <div className="sql-workbench-error">
          <p role="alert">{issue}</p>
          {location !== undefined ? <Button type="button" size="sm" onClick={() => reveal(location + (submit.variables?.offset ?? 0))}>
            {t('sql.errorLocation')}
          </Button> : null}
        </div> : null}
        <div id={editorId} className="sql-workbench-editor" style={{ '--editor-height': `${editorSize}vh` } as CSSProperties}>
          <Suspense fallback={<textarea ref={fallback} aria-label={t('sql.editor')} value={sql}
            onFocus={() => { focusedStarter.current = sql }} onChange={(event) => changeSQL(event.target.value)} onKeyDown={(event) => {
              if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') { event.preventDefault(); execute(false) }
            }} />}>
            <Editor label={t('sql.editor')} value={sql} onChange={changeSQL} onRun={() => execute(false)} onReady={(value) => { editor.current = value }}
              workbenchTheme={dialect === 'dataset'} dark={document.documentElement.dataset.theme === 'dark'} completions={completions} />
          </Suspense>
        </div>
        <div className="sql-workbench-resize" role="separator" tabIndex={0} aria-orientation="horizontal"
          aria-controls={editorId} aria-label={t('sql.editorHeight')} aria-valuemin={20} aria-valuemax={64} aria-valuenow={editorSize}
          onPointerDown={event => {
            if (event.button !== 0 || !event.isPrimary) return
            drag.current = { pointer: event.pointerId, y: event.clientY, size: editorSize }
            event.currentTarget.setPointerCapture(event.pointerId)
          }}
          onPointerMove={event => {
            const origin = drag.current
            if (origin?.pointer === event.pointerId) resizeEditor(origin.size + (event.clientY - origin.y) * 100 / window.innerHeight)
          }}
          onLostPointerCapture={() => { drag.current = null }}
          onDoubleClick={() => setEditorSize(null)}
          onKeyDown={event => {
            const next = { ArrowDown: editorSize + 2, ArrowUp: editorSize - 2, Home: 20, End: 64 }[event.key]
            if (next === undefined) return
            event.preventDefault()
            resizeEditor(next)
          }}
        />
        <section className="sql-workbench-output" aria-label={t('sql.results')}>
          <div ref={resultsHead} className="sql-workbench-results-head" tabIndex={-1}>
            <h2>{t('sql.results')}</h2>
            {run ? <>
              {draftDiffers ? <span className="sql-workbench-context">{t(partialQuery ? 'sql.partialQuery' : 'sql.differentQuery')}</span> : null}
              {elapsed !== undefined ? <span className="muted">{elapsed.toFixed(run.finishedAt ? 2 : 0)} s</span> : null}
              <span className="sql-workbench-status" data-status={scriptStopped ? 'stopped' : run.status} role="status">
                {t(scriptStopped ? 'sql.scriptStopped' : `sql.status.${run.status}`)}
              </span>
              {active(run) ? <Button size="sm" disabled={run.status === 'cancelling'} loading={cancel.isPending && cancel.variables === run.id} onClick={() => cancel.mutate(run.id)}>{t('sql.cancel')}</Button> : null}
              <Button type="button" variant="ghost" size="sm" aria-controls={detailsOpen ? detailsId : undefined} aria-expanded={detailsOpen}
                onClick={() => setDetailsFor(detailsOpen ? undefined : run.id)}>
                {t('sql.runDetails')}{detailsOpen ? <ChevronDownIcon size={14} /> : <ChevronRightIcon size={14} />}
              </Button>
            </> : null}
          </div>
          {run && detailsOpen ? <div id={detailsId} className="sql-workbench-run-details">
            <div className="sql-workbench-run-meta">
              <time dateTime={run.queuedAt}>{t('sql.submittedAt', { time: dateTime(run.queuedAt) })}</time>
              {scopeName ? <span>{t('sql.scope')} · {scopeName(run.domainId)}</span> : null}
              <span>{t('sql.previewLimit')} · {run.maxRows.toLocaleString(locale)}</span>
              {!expired && run.expiresAt && resultEntries.some((result) => result.kind === 'table')
                ? <span>{t('sql.expires', { time: dateTime(run.expiresAt) })}</span> : null}
            </div>
            <pre aria-label={t('sql.submitted')}>{run.sql}</pre>
            {draftDiffers ? <Button size="sm" onClick={() => {
              setDraft({ sql: run.sql, domainId: run.domainId || undefined })
              setRows(run.maxRows)
              setDetailsFor(undefined)
              onLoadRun?.(run)
              requestAnimationFrame(() => reveal(run.sql.length))
            }}>{t('sql.useStatement')}</Button> : null}
          </div> : null}
          {runQuery.isError ? <p className="sql-workbench-error" role="alert">{errorText(runQuery.error)} <Button size="sm" onClick={() => void runQuery.refetch()}>{t('common.retry')}</Button></p> : null}
          {cancel.isError && cancel.variables === runID ? <p className="sql-workbench-error" role="alert">{errorText(cancel.error)}</p> : null}
          {run?.error && !hasResultError ? showFailure(run.error) : null}
          {run?.resultsTruncated ? <p className="muted">{t('sql.runTruncated')}</p> : null}
          {run && resultEntries.length ? (
            <SQLResults key={run.id} run={run} api={api} scopeKey={scopeKey} expired={expired}
              multiple={run.script || resultEntries.length > 1} showFailure={showFailure} />
          ) : expired && run?.status === 'succeeded' ? <p className="muted">{t('sql.expired')}</p>
            : active(run) || runID && runQuery.isPending ? <Spinner /> : !runID && !submit.isPending ? (
            <p className="sql-workbench-empty">{t('sql.awaiting')}</p>
          ) : null}
          {previous && previous !== runID && submitted?.run === runID && run && !active(run) && run.status !== 'succeeded' && !resultEntries.length ? (
            <Button size="sm" onClick={() => openRun(previous)}>{t('sql.previous')}</Button>
          ) : null}
        </section>
      </div>
      {split && historyOpen ? <PanelResize resize={historyResize} controls={historyId}
        label={t('workbench.layout.resizePanel', { name: t('sql.history') })} /> : null}
      {!compact ? historyPane : null}
    </div>
  </section>
}

function SQLResults({ run, api, scopeKey, multiple, expired, showFailure }: {
  run: SQLRun
  api: SQLWorkbenchAPI
  scopeKey: string
  multiple: boolean
  expired: boolean
  showFailure: (error: SQLRunError) => ReactNode
}) {
  const { t, errorText } = useI18n()
  const [position, setPosition] = useState(0)
  const [offset, setOffset] = useState(0)
  const [copyState, setCopyState] = useState('')
  const entries = run.results ?? []
  const result = entries.find((entry) => entry.position === position) ?? entries[0]
  const query = useQuery({
    queryKey: ['sql-result', scopeKey, run.id, result.position, offset],
    queryFn: async () => {
      try {
        return await api.result(run.id, result.position, offset, PAGE_SIZE)
      } catch (error) {
        if (error instanceof ApiError && error.code === 'sql_result_expired') return null
        throw error
      }
    },
    enabled: !expired && result.kind === 'table' && result.rowCount > 0,
    gcTime: 0,
  })
  const rows = query.isError ? [] : query.data?.rows ?? []
  const columns = result.columns ?? []
  const cell = (value: unknown) => value === null ? '' : typeof value === 'object' ? JSON.stringify(value) : String(value)
  const line = (values: unknown[], separator: string) => values.map((value) => {
    const content = cell(value)
    return content.includes(separator) || /["\r\n]/.test(content) ? `"${content.replaceAll('"', '""')}"` : content
  }).join(separator)
  return <>
    {multiple ? <div className="sql-workbench-result-list" data-has-error={entries.at(-1)?.kind === 'error' || undefined}>
      <Tabs label={t('sql.results')} value={String(result.position)}
        onChange={(value) => { setPosition(Number(value)); setOffset(0); setCopyState('') }}
        items={entries.map((entry) => ({
          value: String(entry.position),
          label: t(entry.kind === 'error' ? 'sql.errorResult' : entry.kind === 'command' ? 'sql.commandNumber' : 'sql.resultNumber',
            { number: entry.position + 1 }),
        }))} />
    </div> : null}
    {result.kind === 'error' ? <>
      {result.error ? showFailure(result.error) : run.error ? showFailure(run.error) : null}
      {run.script ? <p className="muted">{t('sql.scriptAborted')}</p> : null}
    </> : result.kind === 'command' ? <p className="sql-workbench-command">
      {result.command || t('sql.commandCompleted')}
      {result.affectedRows !== undefined ? ` · ${t('sql.affected', { count: result.affectedRows })}` : ''}
    </p> : expired || query.data === null ? (
      <p className="muted">{t('sql.expired')}</p>
    ) : <>
      <div className="sql-workbench-table-tools">
        <span>{t(result.truncated ? 'sql.truncated' : 'sql.rowCount', { count: result.rowCount })}</span>
        <IconButton type="button" label={t('sql.copyPage')} disabled={!rows.length} onClick={async () => {
          try {
            await navigator.clipboard.writeText([columns, ...rows].map((row) => line(row, '\t')).join('\n'))
            setCopyState(t('shared.copied'))
          } catch (error) { setCopyState(errorText(error)) }
        }}><CopyIcon size={15} /></IconButton>
        <IconButton type="button" label={t('sql.downloadPage')} disabled={!rows.length} onClick={() => {
          const csv = [columns, ...rows].map((row) => line(row, ',')).join('\r\n')
          const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }))
          const link = document.createElement('a')
          link.href = url
          link.download = `query-${run.id.slice(0, 8)}-${result.position + 1}.csv`
          link.click()
          window.setTimeout(() => URL.revokeObjectURL(url), 1000)
        }}><DownloadIcon size={15} /></IconButton>
        {result.rowCount > PAGE_SIZE ? <div className="sql-workbench-pagination">
          <IconButton type="button" label={t('sql.previousPage')} disabled={offset === 0} onClick={() => setOffset(offset - PAGE_SIZE)}><ChevronLeftIcon size={15} /></IconButton>
          <span>{offset + 1}–{Math.min(offset + PAGE_SIZE, result.rowCount)}</span>
          <IconButton type="button" label={t('sql.nextPage')} disabled={offset + PAGE_SIZE >= result.rowCount} onClick={() => setOffset(offset + PAGE_SIZE)}><ChevronRightIcon size={15} /></IconButton>
        </div> : null}
      </div>
      <div className="sql-workbench-copy-feedback" aria-live="polite">{copyState}</div>
      {query.isError ? <p className="sql-workbench-error" role="alert">{errorText(query.error)} <Button size="sm" onClick={() => void query.refetch()}>{t('common.retry')}</Button></p> : null}
      <div className="sql-workbench-grid" tabIndex={0} aria-label={t('sql.resultTable')}>
        <table>
          <thead><tr><th scope="col">#</th>{columns.map((column, index) => <th scope="col" key={index}>
            <span className="sql-workbench-column-label" title={column}>{column}</span>
          </th>)}</tr></thead>
          <tbody>{rows.map((row, index) => <tr key={index}><th scope="row">{offset + index + 1}</th>{row.map((value, column) => (
            <td key={column} className={value === null ? 'sql-workbench-null' : undefined} title={value === null ? 'NULL' : cell(value)}>
              {value === null ? 'NULL' : cell(value)}
            </td>
          ))}</tr>)}</tbody>
        </table>
      </div>
      {result.rowCount === 0 ? <p className="sql-workbench-empty">{t('sql.zeroRows')}</p> : query.isPending ? <Spinner /> : null}
    </>}
  </>
}
