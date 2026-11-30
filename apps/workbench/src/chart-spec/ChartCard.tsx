import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { DownloadIcon } from '@console/components/icons'
import { downloadCsv } from '../components/tools/csv'
import { useQuery } from '@tanstack/react-query'
import { RefreshIcon } from '@console/components/icons'
import { useSpaceOrNull } from '../state/space'
import { useI18n } from '@console/i18n'
import { Modal } from '@console/components/ui'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import type { DatasetAnswer, PanelCompareAnswer, QueryFilter } from '@console/types'
import { change, figure, formatFor, label, pointsText } from './format'
import { Number as NumberView } from './Number'
import { Cell, ChangeText, KIND_TEXT, scaleVars, Table, TOTALS_TEXT } from './Table'
import type { ChartPanel, ChartViz } from './spec'
import { binsOf, type Drawn, type DrawnReference, type DrawnSeries, type Slice, type TreeNode } from './option'
import { fieldLabelsOf, pickLanguage, pickText, type Localized } from './text'
import { lookColumn, ruleFor, signLook } from './conditional'
import { headerInk } from './header'
import { changesAt, compareActive, comparedColumns, compareRequest, pointsScale, type Change } from './compare'

// The charting library arrives with the first chart and not before. A conversation is mostly
// text, and a table and a single number are drawn by this app rather than by a library.
const Chart = lazy(() => import('./Chart'))

// One panel, as a card: a fence of its own, an answer of its own, a header of its own. A row is
// several of these side by side, which is why the card knows nothing about rows.
/** What a card can say about the answer it is holding, for whoever draws its header. */
export interface ChartChrome {
  rowCount: number
  /** How long the answer took, when it was timed now. A stored or written-in answer has no such
   *  number, and inventing a zero for it would be a duration for work nobody did. */
  elapsedMs?: number
  hasSql: boolean
  sqlOpen: boolean
  refreshing: boolean
  canRefresh: boolean
  refresh: () => void
  toggleSql: () => void
}

export default function ChartCard({
  panel,
  filters,
  onPick,
  bare = false,
  captionless = false,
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
  /** What clicking a point means. A reply has no use for it; a dashboard wires it to a filter. */
  onPick?: (label: string) => void
  /**
   * Draw the answer without a strip of its own. A dashboard puts those controls in the card's own
   * header, where they belong, and a second strip under them is a line nobody needs.
   */
  bare?: boolean
  /** The card around this one already names the figure, so a lone number carries no caption. */
  captionless?: boolean
  /** Handed the answer's facts and controls, so a header somewhere above can show them. */
  onChrome?: (chrome: ChartChrome | null) => void
}) {
  // A card can be read on a public share, where there is no space to ask a warehouse of — and no
  // right to ask one. What such a page shows is what the fence carried with it.
  const space = useSpaceOrNull()
  const homeKey = space?.homeKey ?? ''
  const { t, locale } = useI18n()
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

  const copyPicture = async (download: boolean) => {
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
    } else {
      // A table or a figure is DOM rather than a canvas: the card is serialized with its computed
      // styles into an SVG and drawn as one picture, title bar included.
      out = await domPicture(card ?? figure)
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
  }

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
        panel: panel.sql ? { sql: panel.sql } : { dataset: panel.dataset, question: panel.question, timezone: panel.timezone },
        // A statement carries its own narrowing; a dashboard's filters fold into a question, not
        // into the statement. A comparison is the exception: its period is a condition.
        filters: panel.sql && !compareActive(panel.viz.compare) ? [] : filters ?? [],
        // A comparison is a second question, not a way of drawing the first: it is part of what is
        // asked, and the only thing on `viz` that is.
        compare: compareActive(panel.viz.compare) ? compareRequest(panel) : null,
      }),
    [panel.sql, panel.dataset, panel.question, panel.timezone, filters, panel.viz.compare],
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
  const live = useQuery({
    queryKey: ['chart', homeKey, asked],
    queryFn: async (): Promise<{ answer: DatasetAnswer; compare: PanelCompareAnswer | null }> => {
      const narrowed = filters && filters.length > 0 ? filters : undefined
      const plain = async () =>
        validateAnswer(
          panel.sql
            ? await api.askStatement(panel.sql, homeKey)
            : await api.askPanel(
                { dataset: panel.dataset, question: panel.question, timezone: panel.timezone },
                narrowed,
                homeKey,
              ),
        )
      if (comparing) {
        // Both ways of asking go through the same door when compared: the server answers the period
        // on the board and the period before it, and lines the rows up.
        try {
          const compared = await api.comparePanel(
            panel.sql
              ? { sql: panel.sql, timezone: panel.timezone }
              : { dataset: panel.dataset, question: panel.question, timezone: panel.timezone },
            compareRequest(panel),
            narrowed,
            homeKey,
          )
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
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnMount: false,
    refetchOnReconnect: false,
  })
  const refetch = live.refetch
  const refresh = useCallback(() => { if (askLive) void refetch() }, [askLive, refetch])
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
  const hasStored = Boolean(panel.objectId) && space !== null
  const unavailable = panel.viz.kind !== 'text' && !inline && !askLive && !hasStored
  const drawn = inline ? inlineAnswer : askLive ? live.data?.answer : hasStored ? stored.data : undefined
  const compared = askLive ? (live.data?.compare ?? null) : null
  // A query that was never enabled still reports itself as pending, so the panel that carried its
  // own rows is asked about neither: it is not waiting, and nothing failed.
  const reading = inline ? false : askLive ? live.isPending : hasStored && stored.isPending
  const failed = inline ? !inlineAnswer : askLive ? live.isError : hasStored && stored.isError
  const failure = inline ? new Error('Invalid chart data.') : askLive ? live.error : stored.error
  // A stored answer is a snapshot: asking again is what "refresh" would mean, and that is a decision
  // for the conversation, not for the card. So the button is only there where asking is possible.
  const refreshing = askLive && live.isFetching && !live.isPending
  const chromeRefreshing = askLive && live.isFetching

  // The answer carries keys, not names. A declaration says what each field is called in the
  // reader's language, so the dataset this panel named is asked for its shape — the same query
  // the dashboard and the panel editor already made, whose cached answer this one shares.
  const datasetSlug = panel.dataset?.trim() ?? ''
  const shapeQuery = useQuery({
    queryKey: ['dataset-shape', homeKey, datasetSlug],
    queryFn: () => api.datasetShape(datasetSlug, { group: homeKey }),
    enabled: Boolean(datasetSlug) && space !== null,
    staleTime: Infinity,
    retry: false,
  })
  const fieldLabels = useMemo(
    () => fieldLabelsOf(shapeQuery.data?.dataset, panel.question),
    [shapeQuery.data?.dataset, panel.question],
  )
  const fieldLocale = shapeQuery.data?.dataset.defaultLocale

  // Reported upwards rather than drawn here: the card's header is somebody else's row.
  const chrome = useMemo<ChartChrome | null>(
    () =>
      drawn || askLive
        ? {
            rowCount: drawn?.rowCount ?? 0,
            elapsedMs: askLive ? drawn?.elapsedMs : undefined,
            hasSql: Boolean(drawn?.sql ?? panel.sql),
            sqlOpen,
            refreshing: chromeRefreshing,
            canRefresh: askLive,
            refresh,
            toggleSql,
          }
        : null,
    [drawn, chromeRefreshing, sqlOpen, askLive, refresh, toggleSql, panel.sql],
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
          {drawn && drawn.columns.length > 0 && drawn.rows.length > 0 ? (
            <button
              type="button"
              className="wb-chart-icon-button"
              onClick={() => downloadCsv(panel.dataset ?? title ?? 'result', drawn.columns, drawn.rows)}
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
              title={t('workbench.chartSqlTitle')}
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
        title={t('workbench.chartSqlTitle')}
        description={
          drawn?.source ? t('workbench.chartSqlOn', { source: drawn.source }) : undefined
        }
      >
        <pre className="wb-chart-sql">{drawn?.sql ?? panel.sql ?? ''}</pre>
      </Modal>
      {unavailable ? <p className="wb-chart-note">{t('workbench.chartUnavailable')}</p> : null}
      {reading ? <p className="wb-chart-note" data-reading>{t('workbench.chartReading')}</p> : null}
      {failed ? <p className="wb-chart-note wb-chart-bad">{reason(failure)}</p> : null}
      {drawn ? (
        <Body
          panel={panel}
          answer={drawn}
          compare={compared}
          captionless={captionless}
          locale={locale}
          fieldLabels={fieldLabels}
          fieldLocale={fieldLocale}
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

/** A DOM card drawn as one picture: computed styles inlined into an SVG, then onto a canvas. */
async function domPicture(element: HTMLElement): Promise<HTMLCanvasElement | null> {
  const rect = element.getBoundingClientRect()
  if (rect.width < 1 || rect.height < 1) return null
  const clone = element.cloneNode(true) as HTMLElement
  const pairs: [Element, HTMLElement][] = [[element, clone]]
  while (pairs.length > 0) {
    const [source, target] = pairs.pop() as [Element, HTMLElement]
    const style = getComputedStyle(source)
    let css = ''
    for (let at = 0; at < style.length; at += 1) {
      const name = style[at]
      css += `${name}:${style.getPropertyValue(name)};`
    }
    target.setAttribute('style', css)
    // A picture has no scrollbars and hides no columns: the card is widened to the table's own
    // width, so what is copied is the whole table rather than the viewport over it.
    if (source.classList.contains('wb-chart-scroll')) {
      target.style.overflow = 'hidden'
      target.style.maxHeight = 'none'
    }
    for (let at = 0; at < source.children.length; at += 1) {
      const from = source.children[at]
      const to = target.children[at]
      if (from && to) pairs.push([from, to as HTMLElement])
    }
  }
  clone
    .querySelectorAll('.wb-dashboard-card-tools, .wb-dashboard-card-grip, .wb-chart-menu, .wb-chart-toast, .wb-chart-refresh, .wb-chart-sql-toggle, .wb-chart-icon-button')
    .forEach((one) => one.remove())
  const scrollers = [...element.querySelectorAll<HTMLElement>('.wb-chart-scroll')]
  const extraWidth = Math.min(1600, Math.max(0, ...scrollers.map((one) => one.scrollWidth - one.clientWidth)))
  const extraHeight = Math.min(1600, Math.max(0, ...scrollers.map((one) => one.scrollHeight - one.clientHeight)))
  clone.style.width = `${rect.width + extraWidth}px`
  clone.style.height = `${rect.height + extraHeight}px`
  clone.style.overflow = 'hidden'
  const markup = new XMLSerializer().serializeToString(clone)
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${rect.width}" height="${rect.height}"><foreignObject width="100%" height="100%"><div xmlns="http://www.w3.org/1999/xhtml">${markup}</div></foreignObject></svg>`
  const image = new Image()
  const loaded = new Promise<void>((resolve, reject) => {
    image.onload = () => resolve()
    image.onerror = () => reject(new Error('The card could not be drawn.'))
  })
  image.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  try {
    await loaded
  } catch {
    return null
  }
  const scale = 2
  const out = document.createElement('canvas')
  out.width = Math.max(1, Math.round(rect.width * scale))
  out.height = Math.max(1, Math.round(rect.height * scale))
  const ctx = out.getContext('2d')
  if (!ctx) return null
  ctx.scale(scale, scale)
  ctx.drawImage(image, 0, 0, rect.width, rect.height)
  return out
}

/** A text panel's body: the author's own words, on the surface and in the ink they chose. */
function TextBody({ viz }: { viz: ChartViz }) {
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
function reason(error: unknown): string {
  if (error instanceof ApiError) {
    const reasons = Object.values(error.fields)
    if (reasons.length > 0) return reasons.join('; ')
  }
  return error instanceof Error ? error.message : String(error)
}

// What the answer becomes: the kind the spec asked for, or the refusal that says why it cannot be
// drawn. Both are the panel's answer, so both are decided here.
function Body({
  panel,
  answer,
  compare,
  captionless,
  locale,
  fieldLabels,
  fieldLocale,
  onPick,
}: {
  panel: ChartPanel
  answer: DatasetAnswer
  compare: PanelCompareAnswer | null
  captionless: boolean
  locale: string
  fieldLabels: Record<string, Localized>
  fieldLocale?: string
  onPick?: (label: string) => void
}) {
  const { t } = useI18n()
  const { kind } = panel.viz

  // What each column is called, before what is drawn: a series is named by its header.
  const headers = useMemo(
    () => headersOf(answer.columns, panel, locale, fieldLabels, fieldLocale),
    [answer.columns, panel, locale, fieldLabels, fieldLocale],
  )
  // Reading the answer is the only work here worth keeping, and the answer does not change
  // while a reply is still arriving — so a token of the sentence after the fence does not redraw
  // the chart.
  // The two words a tooltip names a comparison with: the canvas is outside the page's own text.
  const words = useMemo(
    () => ({ yoy: t('dashboards.compareYoY'), mom: t('dashboards.compareMoM') }),
    [t],
  )
  const read_ = useMemo(
    () => read(answer, panel, headers, compare, locale, words),
    [answer, panel, headers, compare, locale, words],
  )

  if (answer.rows.length === 0) {
    return <p className="wb-chart-note">{t('workbench.chartEmpty')}</p>
  }

  const tableOf = () => (
    <Table
      answer={answer}
      headers={headers}
      format={panel.format}
      locale={locale}
      viz={panel.viz}
      compare={compare}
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
  // The box is held open while the library loads, so the sentence under the fence does not
  // jump once the picture arrives.
  // A pivot has no drawing: it is a table with one dimension across the top.
  if (drawn.shape === 'grid') {
    return <Pivot drawn={drawn} panel={panel} compare={compare} answer={answer} locale={locale} />
  }

  return (
    <Suspense fallback={<div className="wb-chart-canvas" />}>
      <Chart drawn={drawn} onPick={onPick} />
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
  panel: ChartPanel,
  locale: string,
  fieldLabels: Record<string, Localized>,
  fieldLocale?: string,
): string[] {
  return columns.map((key) => {
    const own = panel.labels?.[key]
    const declared = fieldLabels[key]
    return (
      pickLanguage(own, locale) ??
      pickLanguage(declared, locale) ??
      pickText(own, locale, panel.defaultLocale) ??
      pickText(declared, locale, fieldLocale) ??
      key
    )
  })
}

/** What reading an answer produced, or why it could not produce anything. */
interface Read {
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
  words: Record<Change['kind'], string> = { yoy: 'YoY', mom: 'PoP' },
): Read {
  const viz = panel.viz
  const x = viz.x ?? ''
  // The one number a fence names with `y` is drawn as the kind says: a line chart was drawing bars
  // because this fallback had `bar` baked into it.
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
  const name = (value: unknown) => label(value)
  const number = (value: unknown) => {
    // A cell that is not a number is a gap, not a zero: zero would be a statement the answer never
    // made.
    if (value === null || value === '' || value === undefined) return null
    const parsed = Number(value)
    return Number.isFinite(parsed) ? parsed : null
  }

  // Three drawings read the answer by position rather than by the slots a line reads: a scatter
  // names two numbers, a box is five numbers after the label, a gauge is the one cell there is.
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
    return {
      drawn: {
        shape: 'boxes',
        boxes: answer.rows.map((row) => ({
          name: name(row[0]),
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
    return {
      drawn: { shape: 'gauge', value, max: value > 0 ? Math.ceil(value * 1.25) : 1 },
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
      paths.push([x, ...levels].map((key) => name(row[at(key)])))
      values.push(value)
    }
    return { drawn: { shape: 'hierarchy', nodes: tree(paths, values) } }
  }

  const xi = at(x)

  // A pivot is the one drawing that takes several numbers: each gets its own band of columns.
  if (viz.kind === 'pivot') {
    if (!viz.split) return { needsSplit: true }
    const si = at(viz.split)
    const ri = at(x)
    const rows: string[] = []
    const columns: string[] = []
    for (const row of answer.rows) {
      const name = label(row[ri])
      const column = label(row[si])
      if (!rows.includes(name)) rows.push(name)
      if (!columns.includes(column)) columns.push(column)
    }
    const width = columns.length * numbers.length
    const cells: (number | null)[] = new Array(rows.length * width).fill(null)
    const origin: (number | null)[] = new Array(rows.length * width).fill(null)
    answer.rows.forEach((row, source) => {
      const riAt = rows.indexOf(label(row[ri]))
      const ciAt = columns.indexOf(label(row[si]))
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
    if (!viz.split) return { needsSplit: true }
    const si = at(viz.split)
    const yi = at(numbers[0].key)
    const rows: string[] = []
    const columns: string[] = []
    const cells = new Map<string, number | null>()
    for (const row of answer.rows) {
      const name = label(row[xi])
      const column = label(row[si])
      if (!rows.includes(name)) rows.push(name)
      if (!columns.includes(column)) columns.push(column)
      cells.set(`${name}\u0000${column}`, number(row[yi]))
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

  // A split is one number seen under a second dimension: the answer arrives one row per pair, and
  // the picture wants one series per value of the split.
  if (viz.split) {
    const si = at(viz.split)
    const yi = at(numbers[0].key)
    const categories: string[] = []
    const groups: string[] = []
    const cells = new Map<string, number | null>()
    for (const row of answer.rows) {
      const category = name(row[xi])
      const group = name(row[si])
      if (!categories.includes(category)) categories.push(category)
      if (!groups.includes(group)) groups.push(group)
      cells.set(`${category}\u0000${group}`, number(row[yi]))
    }
    return {
      drawn: {
        shape: 'cartesian',
        labels: categories,
        stack: viz.stack ?? 'grouped',
        area: viz.kind === 'area',
        showValues: Boolean(viz.showValues),
        series: groups.map((group) => ({
          name: group,
          // The pivot decides how many series; the panel decides what shape they are.
          type: viz.kind === 'line' || viz.kind === 'area' ? 'line' : 'bar',
          axis: 'left',
          values: categories.map((category) => cells.get(`${category}\u0000${group}`) ?? null),
          format: formatFor(numbers[0].key, panel),
        })),
      },
    }
  }

  const labels = answer.rows.map((row) => name(row[xi]))
  const comparing = compare && compareActive(viz.compare) ? viz.compare : undefined
  const series: DrawnSeries[] = numbers.map((one) => {
    const yi = at(one.key)
    const values = answer.rows.map((row) => number(row[yi]))
    return {
      name: headers[yi] ?? one.key,
      type: one.type,
      axis: one.axis ?? 'left',
      values,
      format: formatFor(one.key, panel),
      // How each point compares, written once here: the tooltip is where a reader asks.
      ...(comparing && comparedColumns(answer.columns, comparing).includes(yi)
        ? {
            changes: answer.rows.map((_, row) =>
              changesAt(compare!, comparing, row, yi, pointsScale(formatFor(one.key, panel))).map((change) =>
                changeLine(change, locale, words),
              ),
            ),
          }
        : {}),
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

/** Nested by level: the first key is the ring, the next one is what a slice of it is made of. */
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
  const at = (ri: number, ci: number, mi: number) => (ri * width + ci) * measures + mi
  // A rule reads one number's values across the whole grid, so a bar is measured against the
  // largest of that number wherever it appears.
  const looks = useMemo(
    () =>
      drawn.keys.map((key, mi) => {
        const values: (number | null)[] = []
        drawn.rows.forEach((_, ri) =>
          drawn.columns.forEach((__, ci) => values.push(drawn.cells[at(ri, ci, mi)])),
        )
        return lookColumn(values, ruleFor(panel.viz.conditional, key))
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [drawn, panel.viz.conditional],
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
        data-head-fill={style.headerFill ? '' : undefined}
        style={
          style.headerFill
            ? ({
                '--wb-table-head': style.headerFill,
                '--wb-table-head-ink': headerInk({ fill: style.headerFill }),
              } as CSSProperties)
            : undefined
        }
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
