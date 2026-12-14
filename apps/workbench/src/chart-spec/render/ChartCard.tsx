import { lazy, Suspense, useCallback, useContext, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { DownloadIcon } from '@console/components/icons'
import { downloadCsv } from '../../components/tools/csv'
import { useQuery } from '@tanstack/react-query'
import { RefreshIcon } from '@console/components/icons'
import { useSpaceOrNull } from '../../state/space'
import { useI18n } from '@console/i18n'
import { Modal } from '@console/components/ui'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import type { DatasetAnswer, DatasetShape, PanelCompareAnswer, PanelFilter, QueryFilter } from '@console/types'
import { categoryLabels, change, figure, formatFor, pointsText } from '../model/format'
import { dimensionFieldOf } from '../model/field'
import { Number as NumberView } from './Number'
import { Cell, ChangeText, KIND_TEXT, scaleVars, Table, TOTALS_TEXT } from './Table'
import type { ChartPanel, ChartViz, PanelFormat } from '../model/spec'
import { binsOf, type Drawn, type DrawnReference, type DrawnSeries, type Slice, type TreeNode } from './option'
import { fieldLabelsOf, outputLabel, pickText, structuredChartTitle, type Localized } from '../model/text'
import { lookColumn, ruleFor, signLook } from '../model/conditional'
import { headerInk, tableHeadProps } from '../model/header'
import { changesAt, compareActive, comparedColumns, compareRequest, pointsScale, type Change } from '../model/compare'
import { CARD_HIDDEN, captureElement } from '../export/capture'
import { ConversationChartScope } from './ConversationChartScope'

// The charting library arrives with the first chart and not before. A conversation is mostly
// text, and a table and a single number are drawn by this app rather than by a library.
const Chart = lazy(() => import('./Chart'))

export type ChartDisplayValue = string | number | boolean | null
export type ChartDisplayFilters = Readonly<Partial<Record<string, readonly ChartDisplayValue[]>>>

export interface ChartDisplayData {
  columns: DatasetAnswer['columns']
  rows: DatasetAnswer['rows']
  headers: string[]
  shape?: DatasetShape
}

// One panel, as a card: a fence of its own, an answer of its own, a header of its own. A row is
// several of these side by side, which is why the card knows nothing about rows.
/** What a card can say about the answer it is holding, for whoever draws its header. */
export interface ChartChrome {
  title?: string
  rowCount: number
  /** The returned rows and their labels, before display filters are applied. */
  displayData?: ChartDisplayData
  /** How long the answer took, when it was timed now. A stored or written-in answer has no such
   *  number, and inventing a zero for it would be a duration for work nobody did. */
  elapsedMs?: number
  hasSql: boolean
  sqlOpen: boolean
  refreshing: boolean
  canRefresh: boolean
  refresh: () => void
  toggleSql: () => void
  exportPicture?: (download: boolean) => void
}

export default function ChartCard({
  panel,
  filters,
  fixedFilters,
  displayFilters,
  onPick,
  bare = false,
  captionless = false,
  showRowIndex = true,
  onChrome,
  refreshKey,
}: {
  panel: ChartPanel
  refreshKey?: number
  /**
   * The narrowing a dashboard already decided on: its filters' values, folded onto the statement.
   *
   * Not part of the SQL: the values are not SQL, and a card that pasted them in would be a second
   * place that knows how to quote one. The server folds them in before compiling, so a condition is
   * checked against the declarations like every other one.
   */
  filters?: QueryFilter[]
  /** Structured conditions saved on the panel itself. */
  fixedFilters?: PanelFilter[]
  /** Result aliases and selected values that narrow what this card displays. */
  displayFilters?: ChartDisplayFilters
  /** What clicking a point means. A reply has no use for it; a dashboard wires it to a filter. */
  onPick?: (label: string) => void
  /**
   * Draw the answer without a strip of its own. A dashboard puts those controls in the card's own
   * header, where they belong, and a second strip under them is a line nobody needs.
   */
  bare?: boolean
  /** The card around this one already names the figure, so a lone number carries no caption. */
  captionless?: boolean
  showRowIndex?: boolean
  /** Handed the answer's facts and controls, so a header somewhere above can show them. */
  onChrome?: (chrome: ChartChrome | null) => void
}) {
  // A card can be read on a public share, where there is no space to ask a warehouse of — and no
  // right to ask one. What such a page shows is what the fence carried with it.
  const space = useSpaceOrNull()
  const conversationId = useContext(ConversationChartScope)
  const conversationArg = conversationId ? [conversationId] as const : []
  const homeKey = space?.homeKey ?? ''
  const { t, locale, fieldText } = useI18n()
  // The statement is folded away by default: a picture is read at a glance, and the SQL is what
  // somebody opens when the picture and the numbers disagree.
  const [sqlOpen, setSqlOpen] = useState(false)
  // A right-click on a drawing offers the picture itself: the card is copied as the image a reader
  // would paste into a document, with its title bar rather than a bare canvas.
  const figureRef = useRef<HTMLElement>(null)
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null)
  const [note, setNote] = useState('')

  useEffect(() => {
    if (!menu) return
    const close = () => setMenu(null)
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setMenu(null)
    }
    document.addEventListener('pointerdown', close)
    document.addEventListener('keydown', escape)
    window.addEventListener('scroll', close, true)
    return () => {
      document.removeEventListener('pointerdown', close)
      document.removeEventListener('keydown', escape)
      window.removeEventListener('scroll', close, true)
    }
  }, [menu])

  const translate = useRef(t)
  translate.current = t
  const copyPicture = useCallback(async (download: boolean) => {
    const t = translate.current
    setMenu(null)
    const figure = figureRef.current
    if (!figure) return
    const card = figure.closest('.wb-dashboard-card') as HTMLElement | null
    const head = card?.querySelector('.wb-dashboard-card-head') as HTMLElement | null
    const tools = figure.querySelector('.wb-chart-tools') as HTMLElement | null
    const titleEl =
      head?.querySelector('.wb-dashboard-card-title') ?? tools?.querySelector('.wb-chart-title')
    const title = titleEl?.textContent?.trim() ?? ''
    const canvas = figure.querySelector('canvas')
    let out: HTMLCanvasElement | null = null
    if (canvas) {
      canvas.dispatchEvent(new CustomEvent('wb:capture', { bubbles: true }))
      await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)))
      if (figure.querySelector('.wb-chart-legend')) {
        out = await captureElement(card ?? figure, {
          hidden: CARD_HIDDEN, hideCanvases: true, paintCanvases: true, clipCanvases: true, fitRect: true,
        })
      }
    }
    if (canvas && !out) {
      const bar = head ?? tools
      const surface = getComputedStyle(card ?? figure).backgroundColor
      const page = surface === 'rgba(0, 0, 0, 0)' ? '#ffffff' : surface
      const width = Math.ceil(figure.getBoundingClientRect().width)
      const chartHeight = Math.ceil(canvas.getBoundingClientRect().height)
      const headHeight = bar ? Math.ceil(bar.getBoundingClientRect().height) : 0
      const scale = 2
      out = document.createElement('canvas')
      out.width = Math.max(1, width * scale)
      out.height = Math.max(1, (headHeight + chartHeight) * scale)
      const ctx = out.getContext('2d')
      if (!ctx) return
      ctx.scale(scale, scale)
      ctx.fillStyle = page
      ctx.fillRect(0, 0, width, headHeight + chartHeight)
      if (bar && headHeight > 0) {
        const barStyle = getComputedStyle(bar)
        const fill = barStyle.backgroundColor
        ctx.fillStyle = fill === 'rgba(0, 0, 0, 0)' ? page : fill
        ctx.fillRect(0, 0, width, headHeight)
        ctx.strokeStyle = barStyle.borderBottomColor
        ctx.lineWidth = 1
        ctx.beginPath()
        ctx.moveTo(0, headHeight - 0.5)
        ctx.lineTo(width, headHeight - 0.5)
        ctx.stroke()
        if (title) {
          ctx.fillStyle = barStyle.color
          ctx.font = '600 13px system-ui, -apple-system, "Segoe UI", sans-serif'
          ctx.textBaseline = 'middle'
          ctx.fillText(title, 12, headHeight / 2)
        }
      }
      ctx.drawImage(canvas, 0, headHeight, width, chartHeight)
    } else if (!canvas) {
      // A table or a figure is DOM rather than a canvas: the card is serialized with its computed
      // styles into an SVG and drawn as one picture, title bar included.
      out = await captureElement(card ?? figure, { hidden: CARD_HIDDEN, expand: true })
    }
    if (!out) return
    const blob = await new Promise<Blob | null>((resolve) => out!.toBlob(resolve, 'image/png'))
    if (!blob) return
    const name = `${title || t('workbench.chartTitleFallback')}.png`
    const save = () => {
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = name
      link.click()
      URL.revokeObjectURL(url)
    }
    try {
      if (!download && navigator.clipboard && typeof ClipboardItem !== 'undefined') {
        await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })])
        setNote(t('workbench.chartCopied'))
      } else {
        save()
        setNote(t('workbench.chartDownloaded'))
      }
    } catch {
      save()
      setNote(t('workbench.chartCopyFailed'))
    }
    window.setTimeout(() => setNote(''), 2200)
  }, [])

  // The panel's own title, in the reader's language: a fence written once reads the same everywhere,
  // one written per language says what this reader calls it.
  const title = pickText(panel.title, locale, panel.defaultLocale)
  // What is asked, and what narrows it, are both part of the question: two panels that read the same
  // thing under different values are two answers, and a cached one must not stand in for the other.
  //
  // A panel that asks does it one of two ways — the statement it carries, or the question it built
  // over a declared dataset — and the card does not turn one into the other: both go to the same
  // endpoint and come back the same.
  const asked = useMemo(
    () =>
      JSON.stringify({
        panel: panel.sql
          ? { sql: panel.sql, domainId: panel.domainId || undefined }
          : { dataset: panel.dataset, question: panel.question, timezone: panel.timezone, filters: fixedFilters },
        // A statement carries its own narrowing; a dashboard's filters fold into a question, not
        // into the statement. A comparison is the exception: its period is a condition.
        filters: panel.sql && !compareActive(panel.viz.compare) ? [] : filters ?? [],
        // A comparison is a second question, not a way of drawing the first: it is part of what is
        // asked, and the only thing on `viz` that is.
        compare: compareActive(panel.viz.compare) ? compareRequest(panel) : null,
      }),
    [panel, filters, fixedFilters],
  )
  // An answer that was put away, when the fence named one. This is the whole point of storing it: the
  // card draws bytes instead of asking the dataset, so a reply that is scrolled past a hundred times
  // is read a hundred times and queried once.
  const stored = useQuery({
    queryKey: ['object', homeKey, panel.objectId],
    queryFn: async () => validateAnswer(await api.storedObjectBody<unknown>(panel.objectId as string)),
    enabled: Boolean(panel.objectId) && space !== null,
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
  })
  // Three ways a panel can have its rows, and the fence named exactly one: its own `data`, an answer
  // that was put away, or a statement. None falls back to another — a row that is gone means the
  // numbers are gone, and asking the warehouse again would put today's figure under a fence that was
  // written about a settled one.
  const inline = panel.data
  const askLive = !inline && !panel.objectId && space !== null && Boolean(panel.sql || panel.dataset)
  const comparing = askLive && compareActive(panel.viz.compare)
  const question = panel.question
  const usesDefinitions = Boolean(question?.definitionFilters?.length ||
    question?.select.some(({ expr }) => expr.kind === 'definition') ||
    question?.order?.some(({ expr }) => expr.kind === 'definition'))
  const revalidate = Boolean(conversationId) || usesDefinitions
  // Answer keys are stable. Their display names come from the dataset's current declarations.
  const datasetSlug = panel.dataset?.trim() ?? ''
  const shapeQuery = useQuery({
    queryKey: ['dataset-shape', homeKey, datasetSlug, ...conversationArg],
    queryFn: () => api.datasetShape(datasetSlug, { group: homeKey }, ...conversationArg),
    enabled: Boolean(datasetSlug) && space !== null,
    staleTime: revalidate ? 0 : Infinity,
    refetchOnWindowFocus: usesDefinitions,
    retry: false,
  })
  const live = useQuery({
    queryKey: ['chart', homeKey, asked, ...conversationArg],
    queryFn: async (): Promise<{ answer: DatasetAnswer; compare: PanelCompareAnswer | null }> => {
      const narrowed = filters && filters.length > 0 ? filters : undefined
      const domainId = panel.domainId || undefined
      const datasetPanel = { dataset: panel.dataset, question: panel.question, timezone: panel.timezone, filters: fixedFilters }
      const plain = async () =>
        validateAnswer(
          panel.sql
            ? await api.askStatement(panel.sql, homeKey, domainId, ...conversationArg)
            : await api.askPanel(datasetPanel, narrowed, homeKey, ...conversationArg),
        )
      if (comparing) {
        try {
          const compare = compareRequest(panel)
          const compared = panel.sql
            ? await api.compareSQLPanel({ sql: panel.sql, timezone: panel.timezone, domainId }, compare, narrowed, homeKey, ...conversationArg)
            : await api.comparePanel(datasetPanel, compare, narrowed, homeKey, ...conversationArg)
          return {
            answer: validateAnswer(compared.current),
            compare: compared.unavailable ? null : compared,
          }
        } catch (error) {
          // A server that does not know how to compare still knows how to answer: the panel shows
          // its figures without the comparison rather than not at all.
          if (error instanceof ApiError && (error.status === 404 || error.status === 405)) {
            return { answer: await plain(), compare: null }
          }
          throw error
        }
      }
      return { answer: await plain(), compare: null }
    },
    enabled: askLive && Boolean(panel.sql || panel.dataset),
    staleTime: revalidate ? 0 : Infinity,
    retry: false,
    refetchOnWindowFocus: revalidate,
    refetchOnMount: revalidate,
    refetchOnReconnect: revalidate,
  })
  const refetch = live.refetch
  const refetchShape = shapeQuery.refetch
  const refresh = useCallback(() => {
    if (!askLive) return
    void refetch()
    if (usesDefinitions && datasetSlug) void refetchShape()
  }, [askLive, datasetSlug, refetch, refetchShape, usesDefinitions])
  const lastRefresh = useRef(refreshKey)
  useEffect(() => {
    if (lastRefresh.current === refreshKey) return
    lastRefresh.current = refreshKey
    refresh()
  }, [refreshKey, refresh])
  const toggleSql = useCallback(() => setSqlOpen((open) => !open), [])
  // Rows a fence carried are an answer in the shape the rest of this file already reads: nothing was
  // timed and nothing was cut, so the two numbers nothing asked for are the two true ones — a copy
  // of what is on screen, not a claim about a warehouse.
  const inlineAnswer = useMemo<DatasetAnswer | undefined>(() => inline && validRows(inline) ? {
    columns: inline.columns, rows: inline.rows, rowCount: inline.rows.length, truncated: false, elapsedMs: 0,
  } : undefined, [inline])
  const accessDenied = live.error instanceof ApiError && (live.error.status === 403 || live.error.status === 404)
  const hasStored = Boolean(panel.objectId) && space !== null
  const unavailable = panel.viz.kind !== 'text' && !inline && !askLive && !hasStored
  const drawn = inline ? inlineAnswer : askLive ? (accessDenied ? undefined : live.data?.answer) : hasStored ? stored.data : undefined
  const compared = askLive && !accessDenied ? (live.data?.compare ?? null) : null
  // A query that was never enabled still reports itself as pending, so the panel that carried its
  // own rows is asked about neither: it is not waiting, and nothing failed.
  const reading = inline ? false : askLive ? live.isPending : hasStored && stored.isPending
  const failed = inline ? !inlineAnswer : askLive ? live.isError : hasStored && stored.isError
  const failure = inline ? new Error('Invalid chart data.') : askLive ? live.error : stored.error
  // A stored answer is a snapshot: asking again is what "refresh" would mean, and that is a decision
  // for the conversation, not for the card. So the button is only there where asking is possible.
  const refreshing = askLive && live.isFetching && !live.isPending
  const chromeRefreshing = askLive && live.isFetching

  const shape = shapeQuery.data?.dataset
  const fieldLabels = useMemo(
    () => fieldLabelsOf(shape, panel.question, { semantic: Boolean(panel.question) }),
    [shape, panel.question],
  )
  const fieldLocale = shape?.defaultLocale
  const fallbackTitle = !title && panel.question ? structuredChartTitle(panel, fieldLabels, locale, fieldLocale) : undefined
  const columns = drawn?.columns
  const panelLabels = panel.labels
  const panelLocale = panel.defaultLocale
  const headers = useMemo(
    () => columns && headersOf(columns, panelLabels, locale, fieldLabels, panelLocale, fieldLocale),
    [columns, panelLabels, locale, fieldLabels, panelLocale, fieldLocale],
  )
  const displayData = useMemo<ChartDisplayData | undefined>(
    () => drawn && headers && { columns: drawn.columns, rows: drawn.rows, headers, shape },
    [drawn, headers, shape],
  )
  const { answer: visibleAnswer, compare: visibleCompare } = useMemo(
    () => filterDisplayRows(drawn, compared, displayFilters), [drawn, compared, displayFilters],
  )

  // Reported upwards rather than drawn here: the card's header is somebody else's row.
  const chrome = useMemo<ChartChrome | null>(
    () =>
      drawn || askLive || panel.viz.kind === 'text'
        ? {
            title: fallbackTitle,
            rowCount: drawn?.rowCount ?? 0,
            displayData,
            elapsedMs: askLive ? drawn?.elapsedMs : undefined,
            hasSql: Boolean(drawn?.sql ?? panel.sql),
            sqlOpen,
            refreshing: chromeRefreshing,
            canRefresh: askLive,
            refresh,
            toggleSql,
            exportPicture: drawn || panel.viz.kind === 'text' ? copyPicture : undefined,
          }
        : null,
    [fallbackTitle, drawn, displayData, chromeRefreshing, sqlOpen, askLive, refresh, toggleSql, panel.sql, panel.viz.kind, copyPicture],
  )
  // The callback is read at report time: a header that re-renders must not re-report.
  const report = useRef(onChrome)
  report.current = onChrome
  useEffect(() => {
    report.current?.(chrome)
  }, [chrome])

  return (
    <figure
      ref={figureRef}
      className="wb-chart"
      onContextMenu={(event) => {
        if (!figureRef.current) return
        event.preventDefault()
        setMenu({ x: event.clientX, y: event.clientY })
      }}
      // Only a panel in a row has a share; one on its own line takes the line.
      style={panel.span ? ({ '--wb-span': panel.span } as CSSProperties) : undefined}
      data-kind={panel.viz.kind}
      // The controls stay hidden until the block is looked at, except when there is something to
      // say about them: a refresh in flight (the first load says so in the body instead), or an
      // answer that failed and can be asked for again.
      data-tools={refreshing || failed ? '' : undefined}
    >
      {bare ? null : (
      <div
        className="wb-chart-tools"
        data-header={panel.viz.header ? '' : undefined}
        style={
          panel.viz.header
            ? { background: panel.viz.header.fill, color: headerInk(panel.viz.header) }
            : undefined
        }
      >
        {/* A panel is named here; a reply is named by the sentence above it, so this is empty
            there and the strip is just the room the controls need. */}
        {title ? <span className="wb-chart-title">{title}</span> : null}
        <div className="wb-chart-aside">
          {/* What the answer cost, where a reader has to go looking for it: a row count and a
              duration are how you tell a cached answer from a fresh one, not something to read
              every time the picture is looked at. A stored answer has no duration to show —
              nobody is waiting for it — so it says when it was taken instead. */}
          {/* A duration belongs to work that was done: a live ask was timed, and that is worth saying.
              A stored answer and rows written into the fence were neither — nobody waited — so they
              say when the answer was taken instead of how long it took. */}
          {drawn ? (
            <span className="wb-chart-meta">
              {askLive
                ? `${drawn.elapsedMs} ms`
                : drawn.computedAt
                  ? t('workbench.chartComputed', { when: new Date(drawn.computedAt).toLocaleString(locale) })
                  : null}
            </span>
          ) : null}
          {/* Whatever the picture is — bar, pivot, table, a single number — the rows behind it are
              the answer, and the answer is downloadable. */}
          {visibleAnswer && visibleAnswer.columns.length > 0 && visibleAnswer.rows.length > 0 ? (
            <button
              type="button"
              className="wb-chart-icon-button"
              onClick={() => downloadCsv(panel.dataset ?? title ?? 'result', visibleAnswer.columns, visibleAnswer.rows)}
              aria-label={t('workbench.chartCsvTitle')}
              title={t('workbench.chartCsvTitle')}
            >
              <DownloadIcon size={12} />
            </button>
          ) : null}
          {drawn?.sql ?? panel.sql ? (
            <button
              type="button"
              className="wb-chart-sql-toggle"
              aria-expanded={sqlOpen}
              onClick={() => setSqlOpen(!sqlOpen)}
              title={t('workbench.chartSql')}
            >
              {t('workbench.chartSql')}
            </button>
          ) : null}
          {askLive ? (
            <button
              type="button"
              className="wb-chart-refresh"
              onClick={() => void live.refetch()}
              disabled={live.isFetching}
              aria-label={t('workbench.chartRefresh')}
              title={t('workbench.chartRefresh')}
            >
              {live.isFetching ? t('workbench.chartReading') : <RefreshIcon size={12} />}
            </button>
          ) : null}
        </div>
      </div>
      )}

      {/* The statement opens over the page rather than inside the card: a card that grows a
          scrollable block rearranges the dashboard underneath it, and the SQL is read — not
          compared with the neighbours. */}
      <Modal
        open={sqlOpen && Boolean(drawn?.sql ?? panel.sql)}
        size="lg"
        onClose={() => setSqlOpen(false)}
        title={t('workbench.chartSql')}
      >
        <pre className="wb-chart-sql">{drawn?.sql ?? panel.sql ?? ''}</pre>
      </Modal>
      {unavailable ? <p className="wb-chart-note">{t('workbench.chartUnavailable')}</p> : null}
      {reading ? <p className="wb-chart-note" data-reading>{t('workbench.chartReading')}</p> : null}
      {failed ? <p className="wb-chart-note wb-chart-bad">{reason(failure, fieldText)}</p> : null}
      {visibleAnswer && headers ? (
        <Body
          shape={shape}
          panel={panel}
          answer={visibleAnswer}
          headers={headers}
          compare={visibleCompare}
          filtered={visibleAnswer !== drawn}
          captionless={captionless}
          showRowIndex={showRowIndex}
          locale={locale}
          onPick={onPick}
        />
      ) : null}
      {panel.viz.kind === 'text' ? <TextBody viz={panel.viz} /> : null}
      {/* Said only when it is true: a drawing that is not the whole answer has to say so, or it
          is read as the whole answer. */}
      {drawn?.truncated ? (
        <p className="wb-chart-note">
          {t('workbench.chartTruncated', { shown: drawn.rows.length })}
        </p>
      ) : null}
      {note ? <div className="wb-chart-toast">{note}</div> : null}
      {menu ? (
        <div
          className="wb-chart-menu"
          style={{ left: menu.x, top: menu.y }}
          onPointerDown={(event) => event.stopPropagation()}
          role="menu"
        >
          <button type="button" role="menuitem" onClick={() => void copyPicture(false)}>
            {t('workbench.chartCopyImage')}
          </button>
          <button type="button" role="menuitem" onClick={() => void copyPicture(true)}>
            {t('workbench.chartDownloadImage')}
          </button>
        </div>
      ) : null}
    </figure>
  )
}

/** A text panel's body: the author's own words, on the surface and in the ink they chose. */
export function TextBody({ viz }: { viz: Pick<ChartViz, 'text' | 'textStyle'> }) {
  const style = viz.textStyle ?? {}
  return (
    <div
      className="wb-chart-text"
      style={{
        ...(style.fill ? { background: style.fill } : {}),
        ...(style.color ? { color: style.color } : {}),
        ...(style.size ? { fontSize: `${style.size}px` } : {}),
        ...(style.weight === 'medium' ? { fontWeight: 500 } : style.weight === 'bold' ? { fontWeight: 600 } : {}),
        ...(style.align ? { textAlign: style.align } : {}),
      }}
    >
      {viz.text ?? ''}
    </div>
  )
}

function validRows(value: unknown): value is { columns: string[]; rows: unknown[][] } {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return false
  const data = value as Record<string, unknown>
  if (!Array.isArray(data.columns) || !data.columns.every((one) => typeof one === 'string') || !Array.isArray(data.rows)) return false
  const width = data.columns.length
  return data.rows.every((row) => Array.isArray(row) && row.length === width && row.every((cell) =>
    cell === null || typeof cell === 'string' || typeof cell === 'boolean' || typeof cell === 'number' && Number.isFinite(cell)))
}

function filterDisplayRows(
  answer: DatasetAnswer | undefined,
  compare: PanelCompareAnswer | null,
  filters: ChartDisplayFilters | undefined,
): { answer: DatasetAnswer | undefined; compare: PanelCompareAnswer | null } {
  if (!answer || !filters) return { answer, compare }
  const active = answer.columns.flatMap((column, at) => {
    const values = Object.hasOwn(filters, column) ? filters[column] : undefined
    return values?.length ? [{ at, values: new Set<unknown>(values) }] : []
  })
  if (active.length === 0) return { answer, compare }
  const kept: number[] = []
  answer.rows.forEach((row, at) => {
    if (active.every(({ at, values }) => values.has(row[at]))) kept.push(at)
  })
  if (kept.length === answer.rows.length) return { answer, compare }

  const visible = { ...answer, rows: kept.map((at) => answer.rows[at]), rowCount: kept.length }
  if (!compare) return { answer: visible, compare }
  // The previous-period rows are aligned to the current answer before any display filter.
  const previous = compare.previous && Object.fromEntries(Object.entries(compare.previous).map(([kind, rows]) =>
    [kind, kept.map((at) => rows[at] ?? null)],
  ))
  return { answer: visible, compare: { ...compare, current: visible, previous } }
}

export function validateAnswer(value: unknown): DatasetAnswer {
  if (!validRows(value)) throw new Error('Invalid chart answer: columns and rows must match.')
  const answer = value as Record<string, unknown>
  for (const key of ['rowCount', 'elapsedMs']) {
    if (typeof answer[key] !== 'number' || !Number.isFinite(answer[key]) || answer[key] < 0) throw new Error(`Invalid chart answer: ${key}.`)
  }
  if (!Number.isInteger(answer.rowCount) || typeof answer.truncated !== 'boolean') throw new Error('Invalid chart answer metadata.')
  for (const key of ['sql', 'source', 'queryId', 'computedAt']) {
    if (answer[key] !== undefined && typeof answer[key] !== 'string') throw new Error(`Invalid chart answer: ${key}.`)
  }
  if (answer.cached !== undefined && typeof answer.cached !== 'boolean') throw new Error('Invalid chart answer: cached.')
  return value as DatasetAnswer
}

// A refused question comes back as the answer to a form: a sentence meant for a form, with the
// reasons in `fields`. There is no form here, so the reasons are what gets said.
function reason(error: unknown, fieldText: (error: unknown) => Record<string, string>): string {
  if (error instanceof ApiError) {
    const reasons = Object.values(fieldText(error))
    if (reasons.length > 0) return reasons.join('; ')
  }
  return error instanceof Error ? error.message : String(error)
}

// What the answer becomes: the kind the spec asked for, or the refusal that says why it cannot be
// drawn. Both are the panel's answer, so both are decided here.
function Body({
  panel,
  shape,
  answer,
  headers,
  compare,
  filtered,
  captionless,
  showRowIndex,
  locale,
  onPick,
}: {
  panel: ChartPanel
  answer: DatasetAnswer
  headers: string[]
  compare: PanelCompareAnswer | null
  filtered: boolean
  shape?: DatasetShape
  captionless: boolean
  showRowIndex: boolean
  locale: string
  onPick?: (label: string) => void
}) {
  const { t } = useI18n()
  const { kind } = panel.viz

  // The two words a tooltip names a comparison with: the canvas is outside the page's own text.
  const words = useMemo(
    () => ({ yoy: t('dashboards.compareYoY'), previous: t('dashboards.comparePrevious') }),
    [t],
  )
  // Memoize the drawing so subsequent text in a streaming reply does not redraw an unchanged answer.
  const read_ = useMemo(
    () => read(answer, panel, headers, compare, locale, words),
    [answer, panel, headers, compare, locale, words],
  )

  if (answer.rows.length === 0) {
    return <p className="wb-chart-note">{t(filtered ? 'common.nothingMatches' : 'workbench.chartEmpty')}</p>
  }

  const tableOf = () => (
    <Table
      shape={shape}
      question={panel.question}
      answer={answer}
      headers={headers}
      format={panel.format}
      locale={locale}
      viz={panel.viz}
      compare={compare}
      withRowIndex={showRowIndex}
    />
  )

  if (kind === 'number') {
    // Anything that is not one cell is a table wearing a number's name, and a table is what it
    // gets rather than a figure that hides the rest of the answer.
    if (answer.columns.length === 1 && answer.rows.length === 1) {
      const comparing = compare && compareActive(panel.viz.compare) ? panel.viz.compare : undefined
      const sign = signLook(answer.rows[0][0], ruleFor(panel.viz.conditional, answer.columns[0]))
      return (
        <NumberView
          value={answer.rows[0][0]}
          // A card that already carries a title has said what the figure is; the column's name
          // under it would be the same word twice.
          caption={captionless ? undefined : headers[0]}
          format={formatFor(answer.columns[0], panel)}
          locale={locale}
          color={sign.ink}
          plus={sign.plus}
          changes={
            comparing
              ? changesAt(compare!, comparing, 0, 0, pointsScale(formatFor(answer.columns[0], panel)))
              : undefined
          }
        />
      )
    }
    return tableOf()
  }

  if (kind === 'table') return tableOf()

  // Everything else is drawn, and each kind brings its own shape: an axis, a cut, or a path.
  if (read_.needsSplit) {
    return <p className="wb-chart-note">{t('workbench.chartNeedsSplit')}</p>
  }
  if (read_.needsRaw) {
    return <p className="wb-chart-note">{t('workbench.chartNeedsRaw')}</p>
  }
  if (read_.duplicateGroups) return <>
    <p className="wb-chart-note" role="status">{t('workbench.chartDuplicateGroups')}</p>
    {tableOf()}
  </>
  if (read_.missing !== undefined) {
    return (
      <p className="wb-chart-note wb-chart-bad">
        {t('workbench.chartMissingColumn', { column: read_.missing })}
      </p>
    )
  }
  const drawn = read_.drawn
  // An answer whose numbers are all empty is a picture of nothing: it says so rather than drawing
  // an empty frame that reads as "there were no rows".
  const plotted = drawn !== undefined && hasData(drawn)
  if (!drawn || !plotted) {
    return (
      <p className="wb-chart-note wb-chart-bad">
        {t('workbench.chartNotNumeric', {
          column: (drawn?.shape === 'cartesian' ? drawn.series.map((one) => one.name) : []).join(', '),
        })}
      </p>
    )
  }
  // A pivot has no drawing: it is a table with one dimension across the top.
  if (drawn.shape === 'grid') {
    return <Pivot drawn={drawn} panel={panel} compare={compare} answer={answer} locale={locale} />
  }

  // The box is held open while the library loads, so the sentence under the fence does not
  // jump once the picture arrives.
  const legendKey = drawn.shape === 'cartesian' ? panel.viz.split : panel.viz.x
  const legendDimension = legendKey ? headers[answer.columns.indexOf(legendKey)] : undefined
  return (
    <Suspense fallback={<div className="wb-chart-canvas" />}>
      <Chart
        key={JSON.stringify([panel.dataset ?? panel.objectId ?? panel.sql, drawn.shape, legendKey])}
        drawn={drawn}
        legendDimension={legendDimension}
        onPick={onPick}
      />
    </Suspense>
  )
}

/**
 * What to print over each column of the answer.
 *
 * Two sources of a name, in order of how close each one is to this drawing: the panel's own
 * label and the display name the dataset declares for that field. Language comes before source:
 * a name in the reader's language wins, then the same name in another language (the declared
 * default first, then whichever was written), and only then the machine name the answer carries.
 * A field nobody wrote a display name for is printed as it is.
 */
function headersOf(
  columns: string[],
  panelLabels: ChartPanel['labels'],
  locale: string,
  fieldLabels: Record<string, Localized>,
  panelLocale?: string,
  fieldLocale?: string,
): string[] {
  return columns.map((key) => outputLabel(panelLabels?.[key], fieldLabels[key], locale, panelLocale, fieldLocale) ?? key)
}

/** What reading an answer produced, or why it could not produce anything. */
interface Read {
  /** More than one result for the same pair would overwrite a cell. */
  duplicateGroups?: boolean
  /** The key the answer does not have, when the spec named one it does not have. */
  missing?: string
  /** A grid or a flow with no second dimension has nothing to shade or route between. */
  needsSplit?: boolean
  /** A scatter or a box reads raw columns, and a measure is already a folded number. */
  needsRaw?: boolean
  drawn?: Drawn
}

/**
 * What to draw, from what came back.
 *
 * Three pictures come out of this: something over an axis (with a second dimension cutting it, if
 * the spec said so), something cut into slices, and something nested by levels. Which one is a
 * question about the kind, not about the answer.
 */
function read(
  answer: DatasetAnswer,
  panel: ChartPanel,
  headers: string[],
  compare: PanelCompareAnswer | null = null,
  locale = 'en',
  words: Record<Change['kind'], string> = { yoy: 'YoY', previous: 'PoP' },
): Read {
  const viz = panel.viz
  const x = viz.x ?? ''
  // `y` leaves the series shape implicit. Area panels can also carry a legacy bar series.
  const numbers =
    viz.series ??
    (viz.y
      ? [{ key: viz.y, type: viz.kind === 'line' ? ('line' as const) : ('bar' as const), axis: 'left' as const }]
      : [])
  const levels = viz.path ?? []

  const keys = [x, ...levels, ...numbers.map((one) => one.key), ...(viz.split ? [viz.split] : [])]
  // A box, a gauge, a scatter and a histogram read the answer by position rather than by an axis,
  // so they name no axis to look for; each checks its own columns below.
  const positional =
    viz.kind === 'boxplot' || viz.kind === 'gauge' || viz.kind === 'scatter' || viz.kind === 'histogram'
  // A spec names its columns, and an answer that has none of those names is an answer to a
  // different question — which is a refusal, not an empty drawing.
  const missing = positional
    ? undefined
    : keys.find((name) => !name || !answer.columns.includes(name))
  if (missing !== undefined) return { missing }

  const at = (name: string) => answer.columns.indexOf(name)
  const labelsByColumn = new Map<number, (value: unknown) => string>()
  const labelColumn = (column: number) => {
    const existing = labelsByColumn.get(column)
    if (existing) return existing
    const selection = panel.question?.select.find((one) => one.key === answer.columns[column])
    const label = categoryLabels(answer.rows.map((row) => row[column]), dimensionFieldOf(selection?.expr)?.grain)
    labelsByColumn.set(column, label)
    return label
  }
  const xi = at(x)
  const name = (value: unknown) => labelColumn(xi)(value)
  const number = (value: unknown) => {
    // A cell that is not a number is a gap, not a zero: zero would be a statement the answer never
    // made.
    if (value === null || value === '' || value === undefined) return null
    const parsed = Number(value)
    return Number.isFinite(parsed) ? parsed : null
  }

  // A histogram reads one column's raw values and cuts its range into bins.
  if (viz.kind === 'histogram') {
    const key = numbers[0]?.key ?? answer.columns[0] ?? ''
    const column = at(key)
    if (column < 0) return { missing: key }
    const values = answer.rows
      .map((row) => number(row[column]))
      .filter((one): one is number => one !== null)
    return {
      drawn: {
        shape: 'histogram',
        bins: binsOf(values, viz.bins ?? 10),
        name: headers[column] ?? key,
        format: formatFor(key, panel),
        locale,
      },
    }
  }

  // A diverging bar reads one signed number per category and draws it either side of zero.
  if (viz.kind === 'divergingBar') {
    const yi = at(numbers[0].key)
    return {
      drawn: {
        shape: 'diverging',
        labels: answer.rows.map((row) => name(row[at(x)])),
        values: answer.rows.map((row) => number(row[yi])),
        name: headers[yi] ?? numbers[0].key,
        format: formatFor(numbers[0].key, panel),
        locale,
      },
    }
  }

  // A scatter reads two numbers per row, a box reads five numbers after the label, and a gauge
  // reads one cell.
  if (viz.kind === 'scatter') {
    const xKey = viz.x ?? viz.series?.[0]?.key ?? ''
    const yKey = viz.y ?? viz.series?.[1]?.key ?? ''
    const xi = at(xKey)
    const yi = at(yKey)
    if (xi < 0) return { missing: xKey }
    if (yi < 0) return { missing: yKey }
    const points: [number, number][] = []
    for (const row of answer.rows) {
      const pointX = number(row[xi])
      const pointY = number(row[yi])
      if (pointX !== null && pointY !== null) points.push([pointX, pointY])
    }
    return {
      drawn: {
        shape: 'points',
        points,
        x: headers[xi] ?? '',
        y: headers[yi] ?? '',
      },
    }
  }

  if (viz.kind === 'boxplot') {
    if (answer.columns.length < 6) return { needsRaw: true }
    const median = answer.columns[3]
    return {
      drawn: {
        shape: 'boxes',
        name: panel.labels?.[median] ? headers[3] : undefined,
        boxes: answer.rows.map((row) => ({
          name: labelColumn(0)(row[0]),
          stats: [1, 2, 3, 4, 5].map((at) => number(row[at]) ?? 0) as [
            number,
            number,
            number,
            number,
            number,
          ],
        })),
      },
    }
  }

  if (viz.kind === 'gauge') {
    const value = number(answer.rows[0]?.[0]) ?? 0
    const key = answer.columns[0]
    return {
      drawn: { shape: 'gauge', value, max: value > 0 ? Math.ceil(value * 1.25) : 1, name: panel.labels?.[key] ? headers[0] : undefined },
    }
  }

  // A pie and a funnel are the same read: one cut of one number. They differ in the drawing.
  if (viz.kind === 'pie' || viz.kind === 'funnel') {
    const yi = at(numbers[0].key)
    return {
      drawn: {
        shape: viz.kind === 'funnel' ? 'funnel' : 'slice',
        slices: answer.rows
          .map((row) => ({ name: name(row[at(x)]), value: number(row[yi]) }))
          .filter((one): one is Slice => one.value !== null)
          .map((one) => ({ name: one.name, value: one.value })),
      },
    }
  }

  if (viz.kind === 'sunburst') {
    const yi = at(numbers[0].key)
    const paths: string[][] = []
    const values: number[] = []
    for (const row of answer.rows) {
      const value = number(row[yi])
      if (value === null) continue
      paths.push([x, ...levels].map((key) => {
        const column = at(key)
        return labelColumn(column)(row[column])
      }))
      values.push(value)
    }
    return { drawn: { shape: 'hierarchy', nodes: tree(paths, values) } }
  }

  const si = at(viz.split ?? '')
  const splitName = viz.split ? labelColumn(si) : undefined
  if (splitName) {
    const pairs = new Set<string>()
    for (const row of answer.rows) {
      const pair = JSON.stringify([name(row[xi]), splitName(row[si])])
      if (pairs.has(pair)) return { duplicateGroups: true }
      pairs.add(pair)
    }
  }

  // A pivot is the one drawing that takes several numbers: each gets its own band of columns.
  if (viz.kind === 'pivot') {
    if (!splitName) return { needsSplit: true }
    const rows: string[] = []
    const columns: string[] = []
    for (const row of answer.rows) {
      const category = name(row[xi])
      const column = splitName(row[si])
      if (!rows.includes(category)) rows.push(category)
      if (!columns.includes(column)) columns.push(column)
    }
    const width = columns.length * numbers.length
    const cells: (number | null)[] = new Array(rows.length * width).fill(null)
    const origin: (number | null)[] = new Array(rows.length * width).fill(null)
    answer.rows.forEach((row, source) => {
      const riAt = rows.indexOf(name(row[xi]))
      const ciAt = columns.indexOf(splitName(row[si]))
      numbers.forEach((one, mi) => {
        cells[riAt * width + ciAt * numbers.length + mi] = number(row[at(one.key)])
        origin[riAt * width + ciAt * numbers.length + mi] = source
      })
    })
    return {
      drawn: {
        shape: 'grid',
        rows,
        columns,
        measures: numbers.map((one) => headers[at(one.key)] ?? one.key),
        keys: numbers.map((one) => one.key),
        cells,
        origin,
      },
    }
  }

  // Two dimensions and one number: a grid or a flow. Both read the same rows.
  if (viz.kind === 'heatmap' || viz.kind === 'sankey') {
    // Without the column that cuts it there is one row and no grid: say so rather than draw a fan
    // of sixty days into a single box.
    if (!splitName) return { needsSplit: true }
    const yi = at(numbers[0].key)
    const rows: string[] = []
    const columns: string[] = []
    const cells = new Map<string, number | null>()
    for (const row of answer.rows) {
      const category = name(row[xi])
      const column = splitName(row[si])
      if (!rows.includes(category)) rows.push(category)
      if (!columns.includes(column)) columns.push(column)
      cells.set(`${category}\u0000${column}`, number(row[yi]))
    }
    const grid = rows.flatMap((name) => columns.map((column) => cells.get(`${name}\u0000${column}`) ?? null))
    return { drawn: { shape: 'matrix', rows, columns, cells: grid, kind: viz.kind } }
  }

  // A radar reads the axis as the things being compared, and each number as one closed shape.
  if (viz.kind === 'radar') {
    return {
      drawn: {
        shape: 'radar',
        indicators: answer.rows.map((row) => name(row[xi])),
        series: numbers.map((one) => {
          const yi = at(one.key)
          return {
            name: headers[yi] ?? one.key,
            values: answer.rows.map((row) => number(row[yi])),
          }
        }),
      },
    }
  }

  // A waterfall reads one number as the steps between its values.
  if (viz.kind === 'waterfall') {
    const yi = at(numbers[0].key)
    return {
      drawn: {
        shape: 'waterfall',
        labels: answer.rows.map((row) => name(row[xi])),
        values: answer.rows.map((row) => number(row[yi]) ?? 0),
      },
    }
  }

  const comparing = compare && compareActive(viz.compare) ? viz.compare : undefined
  const comparedIndices = comparing ? comparedColumns(answer.columns, comparing) : []
  const comparisonsFor = (column: number, format: PanelFormat | undefined, rows: (number | undefined)[]) => {
    if (!compare || !comparing || !comparedIndices.includes(column)) return undefined
    const scale = pointsScale(format)
    return rows.map((row) => row === undefined ? [] : changesAt(compare, comparing, row, column, scale)
      .map((change) => changeLine(change, locale, words)))
  }

  // A split creates one series per group and measure. Keep the source row for comparisons.
  if (splitName) {
    const categories = new Set<string>()
    const groups = new Map<string, Map<string, number>>()
    answer.rows.forEach((row, index) => {
      const category = name(row[xi])
      const group = splitName(row[si])
      categories.add(category)
      const groupedRows = groups.get(group) ?? new Map<string, number>()
      groupedRows.set(category, index)
      groups.set(group, groupedRows)
    })
    const labels = [...categories]
    const series = numbers.flatMap(({ key, axis }) => {
      const column = at(key)
      const format = formatFor(key, panel)
      const measureLabel = numbers.length > 1 ? headers[column] ?? key : undefined
      return [...groups].map(([group, groupRows]): DrawnSeries => {
        const rows = labels.map((category) => groupRows.get(category))
        return {
          name: measureLabel === undefined ? group : `${measureLabel} · ${group}`,
          type: viz.kind === 'line' || viz.kind === 'area' ? 'line' : 'bar',
          axis: axis ?? 'left',
          stackGroup: key,
          dimensionValue: group,
          measureLabel,
          values: rows.map((row) => row === undefined ? null : number(answer.rows[row][column])),
          format,
          changes: comparisonsFor(column, format, rows),
        }
      })
    })
    return {
      drawn: {
        shape: 'cartesian',
        labels,
        stack: viz.stack ?? 'grouped',
        area: viz.kind === 'area',
        showValues: Boolean(viz.showValues),
        references: referencesOf(viz, series, locale),
        locale,
        series,
      },
    }
  }

  const labels = answer.rows.map((row) => name(row[xi]))
  const comparisonRows = comparing ? answer.rows.map((_, row) => row) : []
  const series: DrawnSeries[] = numbers.map((one) => {
    const yi = at(one.key)
    const values = answer.rows.map((row) => number(row[yi]))
    const format = formatFor(one.key, panel)
    return {
      name: headers[yi] ?? one.key,
      type: viz.kind === 'area' ? 'line' : one.type,
      axis: one.axis ?? 'left',
      values,
      format,
      changes: comparisonsFor(yi, format, comparisonRows),
    }
  })
  return {
    drawn: {
      shape: 'cartesian',
      labels,
      series,
      stack: viz.stack,
      area: viz.kind === 'area',
      references: referencesOf(viz, series, locale),
      locale,
      showValues: Boolean(viz.showValues),
    },
  }
}

/**
 * The lines across a plot, as numbers. An average is the average of what is drawn on its axis —
 * the points on the page, not a figure from somewhere else.
 */
function referencesOf(viz: ChartViz, series: DrawnSeries[], locale: string): DrawnReference[] {
  return (viz.reference ?? []).flatMap((one): DrawnReference[] => {
    const axis = one.axis === 'right' ? 'right' : 'left'
    if (one.kind === 'avg') {
      const values = series
        .filter((two) => two.axis === axis)
        .flatMap((two) => two.values)
        .filter((value): value is number => value !== null)
      if (values.length === 0) return []
      const value = values.reduce((total, two) => total + two, 0) / values.length
      const format = series.find((two) => two.axis === axis)?.format
      const written = figure(value, format, locale)
      return [
        {
          value,
          label: one.label ? `${one.label} ${written}` : written,
          axis,
          tone: one.tone ?? 'muted',
          kind: 'avg',
        },
      ]
    }
    const value = Number(one.value)
    if (one.value === undefined || one.value === '' || !Number.isFinite(value)) return []
    const format = series.find((two) => two.axis === axis)?.format
    const written = figure(value, format, locale)
    return [
      {
        value,
        label: one.label ? `${one.label} ${written}` : written,
        axis,
        tone: one.tone ?? 'danger',
        kind: 'const',
      },
    ]
  })
}

/** A change as a line of a tooltip: which comparison, which way, how much. */
function changeLine(one: Change, locale: string, words: Record<Change['kind'], string>): string {
  const name = words[one.kind]
  const amount = one.points !== undefined ? one.points : one.ratio
  if (amount === null || amount === undefined) return `${name} —`
  const arrow = one.direction === 'up' ? '\u25B2' : one.direction === 'down' ? '\u25BC' : '\u2013'
  return `${name} ${arrow} ${one.points !== undefined ? pointsText(amount, locale) : change(amount, locale)}`
}

/** Whether there is anything to draw: a shape with no rows is a frame around nothing. */
function hasData(drawn: Drawn): boolean {
  switch (drawn.shape) {
    case 'cartesian':
      return drawn.series.some((one) => one.values.some((value) => value !== null))
    case 'slice':
    case 'funnel':
      return drawn.slices.length > 0
    case 'hierarchy':
      return drawn.nodes.length > 0
    case 'matrix':
    case 'grid':
      return drawn.cells.some((one) => one !== null)
    case 'radar':
      return drawn.series.length > 0
    case 'waterfall':
      return drawn.values.length > 0
    case 'boxes':
      return drawn.boxes.length > 0
    case 'gauge':
      return true
    case 'points':
      return drawn.points.length > 0
    case 'histogram':
      return drawn.bins.length > 0
    case 'diverging':
      return drawn.values.some((value) => value !== null)
  }
}

/**
 * The grid as a table: rows down, one band of columns per number.
 *
 * One number needs no band — the header is the columns themselves. Several do, or the reader cannot
 * tell which `84,337` belongs to the revenue and which to the count. The cells are laid out band by
 * band, in the order the header names them; laying them out column by column put the second
 * number's values under the first number's band.
 */
function Pivot({
  drawn,
  panel,
  compare,
  answer,
  locale,
}: {
  drawn: {
    rows: string[]
    columns: string[]
    measures: string[]
    keys: string[]
    cells: (number | null)[]
    origin: (number | null)[]
  }
  panel: ChartPanel
  compare: PanelCompareAnswer | null
  answer: DatasetAnswer
  locale: string
}) {
  const { t } = useI18n()
  const width = drawn.columns.length
  const measures = drawn.measures.length
  const many = measures > 1
  const style = panel.viz.style ?? {}
  const comparing = compare && compareActive(panel.viz.compare) ? panel.viz.compare : undefined
  const blank = style.empty === 'blank' ? '' : '—'
  const at = useCallback((ri: number, ci: number, mi: number) => (ri * width + ci) * measures + mi, [width, measures])
  // A rule reads one number's values across the whole grid, so a bar is measured against the
  // largest of that number wherever it appears.
  const conditional = panel.viz.conditional
  const looks = useMemo(
    () =>
      drawn.keys.map((key, mi) => {
        const values: (number | null)[] = []
        drawn.rows.forEach((_, ri) =>
          drawn.columns.forEach((__, ci) => values.push(drawn.cells[at(ri, ci, mi)])),
        )
        return lookColumn(values, ruleFor(conditional, key))
      }),
    [drawn, conditional, at],
  )
  const scales = drawn.keys.map((key) => {
    const rule = ruleFor(panel.viz.conditional, key)
    return rule?.mode === 'scale' ? scaleVars(rule) : undefined
  })
  const totals = panel.viz.totals && !answer.truncated ? panel.viz.totals : undefined
  const totalOf = (ci: number, mi: number) => {
    if (!totals) return null
    if (totals.columns && !totals.columns.includes(drawn.keys[mi])) return null
    const values = drawn.rows
      .map((_, ri) => drawn.cells[at(ri, ci, mi)])
      .filter((one): one is number => one !== null)
    if (totals.fn === 'count') return values.length
    if (values.length === 0) return null
    const sum = values.reduce((total, one) => total + one, 0)
    return totals.fn === 'avg' ? sum / values.length : sum
  }
  const changesFor = (ri: number, ci: number, mi: number): Change[] => {
    if (!comparing || !compare) return []
    const source = drawn.origin[at(ri, ci, mi)]
    const column = answer.columns.indexOf(drawn.keys[mi])
    if (source === null || column < 0) return []
    if (!comparing.metrics.some((one) => one.key === drawn.keys[mi])) return []
    return changesAt(compare, comparing, source, column, pointsScale(formatFor(drawn.keys[mi], panel)))
  }
  const write = (value: number | null, mi: number) => {
    if (value === null) return blank
    const text = figure(value, formatFor(drawn.keys[mi], panel), locale)
    const rule = ruleFor(panel.viz.conditional, drawn.keys[mi])
    return rule?.plus && value > 0 && !text.trim().startsWith('+') ? `+${text}` : text
  }
  // A measure's column is placed where its own format asks, falling back to the grid's alignment.
  const alignOf = (mi: number): 'left' | 'center' | 'right' =>
    formatFor(drawn.keys[mi], panel)?.align ?? ((style.align ?? 'auto') === 'auto' ? 'right' : 'left')

  return (
    <div className="wb-chart-scroll">
      <table
        className="wb-chart-grid"
        data-density={style.density}
        data-zebra={style.zebra ? '' : undefined}
        data-borders={style.borders}
        data-header={style.header}
        data-align={style.align}
        {...tableHeadProps(style.headerFill)}
      >
        <thead>
          {many ? (
            <tr>
              <th rowSpan={2} />
              {drawn.columns.map((column) => (
                <th key={column} colSpan={drawn.measures.length} style={{ textAlign: 'center' }}>
                  {column}
                </th>
              ))}
            </tr>
          ) : null}
          <tr>
            {many ? null : <th />}
            {many
              ? drawn.columns.flatMap((column) =>
                  drawn.measures.map((measure, mi) => (
                    <th key={`${measure}-${column}`} style={{ textAlign: alignOf(mi) }}>
                      {measure}
                    </th>
                  )),
                )
              : drawn.columns.map((column) => <th key={column}>{column}</th>)}
          </tr>
        </thead>
        <tbody>
          {drawn.rows.map((row, ri) => (
            <tr key={row}>
              <th scope="row">{row}</th>
              {drawn.columns.map((column, ci) =>
                drawn.measures.map((measure, mi) => {
                  const value = drawn.cells[at(ri, ci, mi)]
                  const changes = changesFor(ri, ci, mi)
                  return (
                    <Cell
                      key={`${column}-${measure}`}
                      look={looks[mi][ri * width + ci]}
                      align={alignOf(mi)}
                      scale={scales[mi]}
                      t={t}
                      text={
                        <>
                          {write(value, mi)}
                          {changes.length > 0 ? (
                            <span className="wb-cell-changes">
                              {changes.map((one) => (
                                <span key={one.kind} className="wb-cell-change">
                                  <span className="wb-cell-change-kind">{t(KIND_TEXT[one.kind])}</span>
                                  <ChangeText one={one} locale={locale} blank="—" />
                                </span>
                              ))}
                            </span>
                          ) : null}
                        </>
                      }
                    />
                  )
                })
              )}
            </tr>
          ))}
        </tbody>
        {totals ? (
          <tfoot>
            <tr>
              <th scope="row">{t(TOTALS_TEXT[totals.fn])}</th>
              {drawn.columns.map((column, ci) =>
                drawn.measures.map((measure, mi) => {
                  const value = totalOf(ci, mi)
                  return (
                    <td key={`${column}-${measure}`} style={{ textAlign: alignOf(mi) }}>
                      {value === null
                        ? ''
                        : totals.fn === 'count'
                          ? value.toLocaleString(locale)
                          : write(value, mi)}
                    </td>
                  )
                })
              )}
            </tr>
          </tfoot>
        ) : null}
      </table>
    </div>
  )
}

/** Nested by level: the first key is the ring, the next one is what a slice of it is made of. */
function tree(paths: string[][], values: number[]): TreeNode[] {
  const roots: TreeNode[] = []
  for (const [row, path] of paths.entries()) {
    let layer = roots
    for (const [depth, name] of path.entries()) {
      let node = layer.find((one) => one.name === name)
      if (!node) {
        node = { name }
        layer.push(node)
      }
      const last = depth === path.length - 1
      if (last) {
        node.value = (node.value ?? 0) + values[row]
        continue
      }
      node.children ??= []
      layer = node.children
    }
  }
  return roots
}
