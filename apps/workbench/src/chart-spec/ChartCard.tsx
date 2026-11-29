import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { DownloadIcon } from '@console/components/icons'
import { downloadCsv } from '../components/tools/csv'
import { useQuery } from '@tanstack/react-query'
import { RefreshIcon } from '@console/components/icons'
import { useSpaceOrNull } from '../state/space'
import { useI18n } from '@console/i18n'
import { Modal } from '@console/components/ui'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import type { DatasetAnswer, QueryFilter } from '@console/types'
import { figure, label } from './format'
import { Number as NumberView } from './Number'
import { Table } from './Table'
import type { ChartPanel, ChartViz } from './spec'
import type { Drawn, DrawnSeries, Slice, TreeNode } from './option'
import { fieldLabelsOf, pickLanguage, pickText, type Localized } from './text'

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
  /** Handed the answer's facts and controls, so a header somewhere above can show them. */
  onChrome?: (chrome: ChartChrome | null) => void
}) {
  // A card can be read on a public share, where there is no space to ask a warehouse of — and no
  // right to ask one. What such a page shows is what the fence carried with it.
  const space = useSpaceOrNull()
  const homeKey = space?.homeKey ?? ''
  const { t, locale, fieldText } = useI18n()
  // The statement is folded away by default: a picture is read at a glance, and the SQL is what
  // somebody opens when the picture and the numbers disagree.
  const [sqlOpen, setSqlOpen] = useState(false)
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
        panel: panel.sql ? { sql: panel.sql, domainId: panel.domainId || undefined } : { dataset: panel.dataset, question: panel.question, timezone: panel.timezone, domainId: panel.domainId || undefined },
        filters: panel.sql ? [] : filters ?? [],
      }),
    [panel.sql, panel.dataset, panel.question, panel.timezone, panel.domainId, filters],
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
  const live = useQuery({
    queryKey: ['chart', homeKey, asked],
    queryFn: async () => validateAnswer(await (
      panel.sql
        ? api.askStatement(panel.sql, homeKey, panel.domainId || undefined)
        : api.askPanel(
            { dataset: panel.dataset, question: panel.question, timezone: panel.timezone, domainId: panel.domainId || undefined },
            filters && filters.length > 0 ? filters : undefined,
            homeKey,
          ))),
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
  const unavailable = !inline && !askLive && !hasStored
  const drawn = inline ? inlineAnswer : askLive ? live.data : hasStored ? stored.data : undefined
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
      className="wb-chart"
      // Only a panel in a row has a share; one on its own line takes the line.
      style={panel.span ? ({ '--wb-span': panel.span } as CSSProperties) : undefined}
      data-kind={panel.viz.kind}
      // The controls stay hidden until the block is looked at, except when there is something to
      // say about them: a refresh in flight (the first load says so in the body instead), or an
      // answer that failed and can be asked for again.
      data-tools={refreshing || failed ? '' : undefined}
    >
      {bare ? null : (
      <div className="wb-chart-tools">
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
      {reading ? <p className="wb-chart-note">{t('workbench.chartReading')}</p> : null}
      {failed ? <p className="wb-chart-note wb-chart-bad">{reason(failure, fieldText)}</p> : null}
      {drawn ? (
        <Body
          panel={panel}
          answer={drawn}
          locale={locale}
          fieldLabels={fieldLabels}
          fieldLocale={fieldLocale}
          onPick={onPick}
        />
      ) : null}
      {/* Said only when it is true: a drawing that is not the whole answer has to say so, or it
          is read as the whole answer. */}
      {drawn?.truncated ? (
        <p className="wb-chart-note">
          {t('workbench.chartTruncated', { shown: drawn.rows.length })}
        </p>
      ) : null}
    </figure>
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
  answer,
  locale,
  fieldLabels,
  fieldLocale,
  onPick,
}: {
  panel: ChartPanel
  answer: DatasetAnswer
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
  const read_ = useMemo(() => read(answer, panel.viz, headers), [answer, panel.viz, headers])

  if (answer.rows.length === 0) {
    return <p className="wb-chart-note">{t('workbench.chartEmpty')}</p>
  }

  if (kind === 'number') {
    // Anything that is not one cell is a table wearing a number's name, and a table is what it
    // gets rather than a figure that hides the rest of the answer.
    if (answer.columns.length === 1 && answer.rows.length === 1) {
      return (
        <NumberView value={answer.rows[0][0]} caption={headers[0]} format={panel.format} locale={locale} />
      )
    }
    return <Table answer={answer} headers={headers} format={panel.format} locale={locale} />
  }

  if (kind === 'table') {
    return <Table answer={answer} headers={headers} format={panel.format} locale={locale} />
  }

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
  if (drawn.shape === 'grid') return <Pivot drawn={drawn} />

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
function read(answer: DatasetAnswer, viz: ChartViz, headers: string[]): Read {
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
  // A box, a gauge and a scatter read the answer by position rather than by an axis, so they name
  // no axis to look for; each checks its own columns below.
  const positional = viz.kind === 'boxplot' || viz.kind === 'gauge' || viz.kind === 'scatter'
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
    for (const row of answer.rows) {
      const riAt = rows.indexOf(label(row[ri]))
      const ciAt = columns.indexOf(label(row[si]))
      numbers.forEach((one, mi) => {
        cells[riAt * width + ciAt * numbers.length + mi] = number(row[at(one.key)])
      })
    }
    return {
      drawn: {
        shape: 'grid',
        rows,
        columns,
        measures: numbers.map((one) => headers[at(one.key)] ?? one.key),
        cells,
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
        series: groups.map((group) => ({
          name: group,
          // The pivot decides how many series; the panel decides what shape they are.
          type: viz.kind === 'line' || viz.kind === 'area' ? 'line' : 'bar',
          axis: 'left',
          values: categories.map((category) => cells.get(`${category}\u0000${group}`) ?? null),
        })),
      },
    }
  }

  const labels = answer.rows.map((row) => name(row[xi]))
  const series: DrawnSeries[] = numbers.map((one) => {
    const yi = at(one.key)
    return {
      name: headers[yi] ?? one.key,
      type: one.type,
      axis: one.axis ?? 'left',
      values: answer.rows.map((row) => number(row[yi])),
    }
  })
  return {
    drawn: { shape: 'cartesian', labels, series, stack: viz.stack, area: viz.kind === 'area' },
  }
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
  }
}

/**
 * The grid as a table: rows down, one band of columns per number.
 *
 * One number needs no band — the header is the columns themselves. Several do, or the reader cannot
 * tell which `84,337` belongs to the revenue and which to the count.
 */
function Pivot({
  drawn,
}: {
  drawn: { rows: string[]; columns: string[]; measures: string[]; cells: (number | null)[] }
}) {
  const width = drawn.columns.length
  const many = drawn.measures.length > 1
  return (
    <div className="wb-chart-scroll">
      <table className="wb-chart-grid">
        <thead>
          {many ? (
            <tr>
              <th rowSpan={2} />
              {drawn.columns.map((column) => (
                <th key={column} colSpan={drawn.measures.length}>
                  {column}
                </th>
              ))}
            </tr>
          ) : null}
          <tr>
            {many ? null : <th />}
            {many
              ? drawn.columns.flatMap((column) =>
                  drawn.measures.map((measure) => (
                    <th key={`${measure}-${column}`}>{measure}</th>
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
                  const value = drawn.cells[(ri * width + ci) * drawn.measures.length + mi]
                  return <td key={`${column}-${measure}`}>{value === null ? '—' : figure(value)}</td>
                }),
              )}
            </tr>
          ))}
        </tbody>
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
