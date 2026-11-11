// What a dashboard means without a screen: the address that holds its filter values, the conditions
// those values become, and the grid arithmetic a drag performs.
//
// None of this touches React or the network. A dashboard is a document, its filters are a query string,
// and a panel is a question — so all three can be written down and tested as such.

import type { DashboardFilter, DashboardFilterRow, DashboardPanel, PanelFilter, QueryFilter } from '@console/types'
import type { PanelReport } from '@console/lib/report'
import { SLOTS } from '../../chart-spec/spec'
import type { ChartKind, ChartPanel, PanelFormat } from '../../chart-spec/spec'

/** The values the address currently holds, by filter id. Empty means the filter is not narrowing. */
export type FilterValues = Record<string, string[]>

export const GRID = { columns: 12, rowHeight: 32, gap: 12 }

export function filterKey(id: string): string {
  return `f.${id}`
}

/**
 * What the address says, read against the filters this dashboard actually declares.
 *
 * A key nobody declared is ignored rather than carried: a link to one dashboard opened after another
 * must not quietly narrow the second one with the first one's values.
 */
export function readFilters(params: URLSearchParams, filters: DashboardFilter[]): FilterValues {
  const values: FilterValues = {}
  for (const filter of filters) {
    const raw = params.getAll(filterKey(filter.id))
    if (raw.length === 0) continue
    if (filter.kind === 'date') {
      const [from, to] = splitRange(raw[0])
      if (from || to) values[filter.id] = [from, to]
      continue
    }
    const kept = raw.filter((one) => one !== '')
    if (kept.length > 0) values[filter.id] = kept
  }
  return values
}

/** The address, rebuilt from the filters alone. Rebuilding is what drops everybody else's keys. */
export function writeFilters(values: FilterValues, filters: DashboardFilter[]): URLSearchParams {
  const params = new URLSearchParams()
  for (const filter of filters) {
    const held = values[filter.id]
    if (!held || held.every((one) => one === '')) continue
    if (filter.kind === 'date') {
      params.set(filterKey(filter.id), `${held[0] ?? ''}..${held[1] ?? ''}`)
      continue
    }
    for (const one of held) {
      if (one !== '') params.append(filterKey(filter.id), one)
    }
  }
  return params
}

// `2026-10-01..2026-10-27`, either end optionally empty. Chosen over two parameters because a range
// read as one value is one thing to copy out of an address and one thing to paste back.
function splitRange(raw: string): [string, string] {
  const at = raw.indexOf('..')
  if (at === -1) return [raw, '']
  return [raw.slice(0, at), raw.slice(at + 2)]
}

/**
 * The values a dashboard opens with when the address carries none.
 *
 * A rule rather than a value: `last7d` is resolved here, every time, so a dashboard opened next month
 * still means a week. What the address holds afterwards is an absolute range — a link is a
 * snapshot, which is what makes it worth sending.
 */
export function defaultsOf(filters: DashboardFilter[], now = new Date()): FilterValues {
  const values: FilterValues = {}
  for (const filter of filters) {
    if (filter.kind === 'date') {
      const range = resolveRange(filter.default, now)
      if (range) values[filter.id] = range
      continue
    }
    if (typeof filter.default === 'string' && filter.default) {
      values[filter.id] = [filter.default]
    } else if (Array.isArray(filter.default) && filter.default.length > 0) {
      values[filter.id] = filter.default
    }
  }
  return values
}

function resolveRange(rule: DashboardFilter['default'], now: Date): [string, string] | null {
  if (Array.isArray(rule) && rule.length >= 2) return [rule[0], rule[1]]
  if (typeof rule !== 'string' || !rule) return null

  const today = startOfDay(now)
  switch (rule) {
    case 'today':
      return [day(today), day(addDays(today, 1))]
    case 'last7d':
      return [day(addDays(today, -6)), day(addDays(today, 1))]
    case 'last30d':
      return [day(addDays(today, -29)), day(addDays(today, 1))]
    case 'mtd':
      return [day(new Date(today.getFullYear(), today.getMonth(), 1)), day(addDays(today, 1))]
    default:
      return null
  }
}

function startOfDay(at: Date): Date {
  return new Date(at.getFullYear(), at.getMonth(), at.getDate())
}

function addDays(at: Date, days: number): Date {
  return new Date(at.getFullYear(), at.getMonth(), at.getDate() + days)
}

function day(at: Date): string {
  const month = `${at.getMonth() + 1}`.padStart(2, '0')
  const date = `${at.getDate()}`.padStart(2, '0')
  return `${at.getFullYear()}-${month}-${date}`
}

/**
 * Every condition on the bar, in reading order. A condition does not know which line it is on — the
 * line does — so anything that reads conditions rather than layout asks here.
 */
export function filtersOf(rows: DashboardFilterRow[]): DashboardFilter[] {
  return rows.flatMap((row) => row.filters)
}

/** The lines a dashboard opens with: what it stored, or its flat list folded into one line. */
export function filterRowsOf(body: {
  filterRows?: DashboardFilterRow[]
  filters?: DashboardFilter[]
}): DashboardFilterRow[] {
  if (body.filterRows && body.filterRows.length > 0) return body.filterRows
  return [{ filters: body.filters ?? [] }]
}

/**
 * One panel, with the dashboard's filters folded in as conditions.
 *
 * The panel never learns that a dashboard exists: it is handed what it asks and a list of conditions,
 * and a question narrowed by three filters is just a question. That is also why a fence in a
 * conversation and a card on a dashboard are the same component with the same drawing code.
 *
 * A condition is not SQL here either. It names a column, an operation and values; the server writes
 * the literal from the column's declaration and checks that the column may be compared — so a panel
 * over a dataset and a panel over a statement are narrowed by the same rule, and neither has to know
 * what the other reads.
 */
export function panelFilters(
  panel: DashboardPanel,
  filters: DashboardFilter[],
  values: FilterValues,
): QueryFilter[] {
  // What the panel insists on comes first: a dashboard filter narrows a panel, it does not overrule it.
  const out: QueryFilter[] = []
  for (const one of panel.filters ?? []) {
    // A span that moves is one comparison: `now-7d` is the lower bound of "the last seven days",
    // and the engine writes the bound as an interval from now.
    if (one.op === 'last') {
      if (one.values[0]) out.push({ field: one.field, op: 'gte', values: [one.values[0]] })
      continue
    }
    // A span stays a span: the statement reads `BETWEEN`, which is what a person reading the SQL
    // asked for, and splitting it here would say the same thing in a shape nobody writes.
    if (one.op === 'range') {
      const [from, to] = one.values
      if (from || to) out.push({ field: one.field, op: 'range', values: [from ?? '', to ?? ''] })
      continue
    }
    out.push({ field: one.field, op: one.op, values: one.values })
  }
  for (const filter of filters) {
    if (filter.muted?.includes(panel.id)) continue
    const field = filter.slot.field.trim()
    if (!field) continue
    const held = values[filter.id]
    if (!held) continue

    if (filter.kind === 'date') {
      const [from, to] = held
      // Half-open: the day after the last day is the boundary, so a day's worth of rows is counted
      // once rather than at whichever end the engine rounds.
      if (from) out.push({ field, op: 'gte', values: [from] })
      if (to) out.push({ field, op: 'lt', values: [to] })
      continue
    }
    const kept = held.filter((one) => one !== '')
    if (kept.length === 0) continue
    if (filter.kind === 'text') {
      const op = filter.op === 'eq' || filter.op === 'ne' ? filter.op : 'contains'
      out.push({ field, op, values: [kept[0]] })
      continue
    }
    // A set of values is one condition and not n of them: `in` is what an engine can push down, and
    // three `or`s are three chances for a predicate it cannot.
    out.push({ field, op: filter.op === 'not_in' ? 'not_in' : 'in', values: kept })
  }
  return out
}

/** One panel as a drawing reads it: what it asks, and how it is drawn. */
export function asChartPanel(panel: DashboardPanel): ChartPanel {
  return {
    ...(panel.sql
      ? { sql: panel.sql }
      : { dataset: panel.dataset ?? '', question: panel.question ?? {} }),
    viz: panel.viz,
    // The dashboard's own header already says what the panel is called: a second title inside the card
    // would be the same words twice, two lines apart.
    labels: panel.labels,
    // How the panel writes its numbers down travels with it: it is the panel's own decision, not
    // something the card can infer from the answer.
    format: panel.format,
    report: panel.report,
    defaultLocale: panel.defaultLocale,
    ...(panel.timezone ? { timezone: panel.timezone } : {}),
  }
}

export function overlaps(a: DashboardPanel, b: DashboardPanel): boolean {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h
}

export function clampPlacement(panel: DashboardPanel, columns = GRID.columns): DashboardPanel {
  const w = Math.min(Math.max(1, Math.round(panel.w)), columns)
  const h = Math.max(1, Math.round(panel.h))
  return {
    ...panel,
    w,
    h,
    x: Math.min(Math.max(0, Math.round(panel.x)), columns - w),
    y: Math.max(0, Math.round(panel.y)),
  }
}

/**
 * Where everything ends up after one panel moved.
 *
 * The moved panel is passed in rather than looked up by id: a caller that has just dragged it holds
 * the new placement and not the old one, and a lookup would silently settle the panel back where it
 * started.
 */
export function settle(
  panels: DashboardPanel[],
  moved: DashboardPanel,
  columns = GRID.columns,
): DashboardPanel[] {
  const placed: DashboardPanel[] = [clampPlacement(moved, columns)]
  const rest = panels
    .filter((one) => one.id !== moved.id)
    .sort((a, b) => a.y - b.y || a.x - b.x)

  for (const panel of rest) {
    let next = clampPlacement(panel, columns)
    // A guard, not a rule: a dashboard is bounded by its panel count, so this can only be reached by a
    // placement that cannot settle, and an infinite loop on a page is worse than a stack of cards.
    for (let guard = 0; guard < 400; guard += 1) {
      if (!placed.some((one) => overlaps(one, next))) break
      next = { ...next, y: next.y + 1 }
    }
    placed.push(next)
  }

  // The caller's order is kept — the grid reads coordinates, not the array, and a stored order that
  // reshuffled on every drag would be noise in the document. The moved panel is in the answer even
  // when the list it came with did not contain it.
  const byID = new Map(placed.map((one) => [one.id, one]))
  const order = panels.some((one) => one.id === moved.id) ? panels : [...panels, moved]
  return order.map((one) => byID.get(one.id) ?? one)
}

/**
 * Every panel, packed from the top. A dashboard that just lost one has a hole where it was, and a hole
 * is a layout nobody chose: removing a card moves the rest up, the way closing a gap in a list does.
 */
export function repack(panels: DashboardPanel[], columns = GRID.columns): DashboardPanel[] {
  const ordered = [...panels].sort((a, b) => a.y - b.y || a.x - b.x)
  const placed: DashboardPanel[] = []
  for (const panel of ordered) {
    let next = clampPlacement({ ...panel, y: 0 }, columns)
    for (let guard = 0; guard < 400; guard += 1) {
      if (!placed.some((one) => overlaps(one, next))) break
      next = { ...next, y: next.y + 1 }
    }
    placed.push(next)
  }
  const byID = new Map(placed.map((one) => [one.id, one]))
  return panels.map((one) => byID.get(one.id) ?? one)
}

/** The first row nothing occupies — where a panel added to the end of a dashboard goes. */
export function nextRow(panels: DashboardPanel[]): number {
  return panels.reduce((low, one) => Math.max(low, one.y + one.h), 0)
}

// ── The form behind a panel ──────────────────────────────────────────────────────────────────
//
// A panel stores a question and not a recipe: the question is what gets asked, and a second copy of
// the same decision is a second thing to keep in step. So opening a panel for editing reads the
// question back. It is best effort on purpose — a panel a model wrote may ask something this form
// cannot say, and the form then opens on the part it could read rather than refusing to open.

/**
 * A number, as a slot holds it: a measure the dataset declares (`revenue`), or an aggregate over a
 * column written `sum:quantity`.
 *
 * The second is what makes a dimension that may be added up usable as a number without the dataset
 * having declared a measure for it — and it is the only spelling that survives a round trip through
 * a select key, because a key is a plain name and `sum(quantity)` is not.
 */
export function measureExpr(spec: string): { expr: Record<string, unknown>; key: string } {
  const at = spec.indexOf(':')
  const name = at <= 0 ? spec : spec.slice(at + 1)
  const fn = at <= 0 ? '' : spec.slice(0, at)
  const target = { kind: 'column', name }
  if (!fn) return { expr: target, key: spec }
  // `col:` is the column itself, unfolded: a scatter point and a box's quartiles are read from raw
  // values, and aggregating them first would leave one number instead of a distribution.
  if (fn === 'col') return { expr: target, key: name }
  // A percentile is the one aggregate whose second argument is part of the choice, not of the
  // column: a menu can offer `P90` without asking somebody to type `0.9`.
  const args: unknown[] =
    fn === 'percentile'
      ? [target, { kind: 'literal', type: 'number', value: '0.9' }]
      : [target]
  return {
    expr: { kind: 'call', fn, args },
    key: fn === 'percentile' ? `p90_${name}` : `${fn}_${name}`,
  }
}

export function measureBase(spec: string): string {
  const at = spec.indexOf(':')
  return at < 0 ? spec : spec.slice(at + 1)
}

/** The aggregate a slot applies, or empty for a measure used as it was declared. */
export function measureFn(spec: string): string {
  const at = spec.indexOf(':')
  return at < 0 ? '' : spec.slice(0, at)
}

export function measureKey(spec: string): string {
  return measureExpr(spec).key
}

/** Every level a question groups by, side first: what the rows name, then what the columns name. */
export function levelsOf(form: PanelForm): string[] {
  return [...form.rows, ...form.columns].filter(Boolean)
}

/** The alias a dimension is written under: `ordered_at@month` is one name with a grain in it. */
export function dimensionKey(spec: string): string {
  return spec.replace('@', '_')
}

/** How a panel asks: over a declared dataset, or over a statement it wrote itself. */
export type PanelMode = 'dataset' | 'sql'

/**
 * One link of the chain: a table joined onto whatever came before it.
 *
 * A list rather than one, because "orders ⋈ users ⋈ cities" is the ordinary shape of a warehouse
 * question and one join was the platform's limit leaking into the form.
 */

export interface PanelForm {
  /** Which of the two ways this panel asks. */
  mode: PanelMode
  /** The statement, when the panel writes one instead of naming a declared dataset. */
  sql: string
  dataset: string
  /**
   * The values down the side, outermost first.
   *
   * A table stacks them, a hierarchy reads them as levels, a bar chart reads the first as its axis —
   * the side is what names a row, and that is one axis however many levels it has.
   */
  rows: string[]
  /**
   * The values across the top.
   *
   * A pivot crosses them with the rows; a bar chart draws one series per value of the first one.
   * Separate from the rows because "across" and "down" are different roles in every table there is,
   * and one list made the second dimension mean two things at once.
   */
  columns: string[]
  /**
   * The numbers, in the order they are drawn.
   *
   * More than one is a comparison rather than a single answer, and each becomes a series over the
   * same axis — which is what the chart has to be able to do before a form is allowed to ask it.
   */
  measures: string[]
  /** How those bars sit: beside each other, on top of each other, or each category to 100%. */
  stack?: 'grouped' | 'stacked' | 'percent'
  /**
   * What the rows are ordered by, when it is not the axis itself: a measure's key, because a table
   * read top-to-bottom is read in the order of the number that matters.
   */
  order?: { by: string; desc: boolean }
  /** What this panel insists on, whatever the dashboard narrows. */
  filters: PanelFilter[]
  /** How many rows the answer may hold, when the panel asked for a bound. */
  limit?: number
  /** The numbers read against the right-hand axis. Carried so an edit does not move them. */
  rightAxis: string[]
  kind: ChartKind
  title: string
  /** One zone for the panel: dimension buckets and time filter boundaries both read it. */
  timezone: string
  /** How the panel writes its numbers down. Absent is plain, unscaled, two decimals. */
  format?: PanelFormat
  report?: PanelReport
  original?: {
    viz: ChartPanel['viz']
    question?: Record<string, unknown>
    selection: string
    drawing: string
  }
}

function selectionSignature(form: PanelForm): string {
  return JSON.stringify([form.mode, form.dataset, form.kind, form.rows, form.columns, form.measures])
}

function drawingKeys(form: PanelForm): string[] {
  if (!form.report) return form.measures.filter(Boolean).map(measureKey)
  const ordered = form.report.seriesOrder?.filter((key) => form.report!.metrics[key])
  return ordered?.length ? ordered : Object.keys(form.report.metrics)
}

function drawingSignature(form: PanelForm): string {
  return JSON.stringify([
    selectionSignature(form), form.stack, form.rightAxis,
    drawingKeys(form),
    form.report ? Object.entries(form.report.metrics).map(([key, metric]) => [key, metric.axis]) : null,
  ])
}

function retainReportDrawing(form: PanelForm, panel: DashboardPanel): PanelForm {
  if (!panel.report) return form
  return {
    ...form,
    original: {
      viz: panel.viz,
      question: panel.question,
      selection: selectionSignature(form),
      drawing: drawingSignature(form),
    },
  }
}

interface StoredQuestion {
  select?: { expr?: { name?: string; from?: string }; key?: string }[]
  group?: number[]
  joins?: {
    as?: string
    kind?: string
    source?: { query?: { from?: { dataset?: string }; select?: { key?: string }[] } }
    on?: { args?: { name?: string }[] }
  }[]
}

export function readPanelForm(panel: DashboardPanel): PanelForm {
  // A statement has no tree to read back: what it draws is written on the drawing, and the columns
  // it names there are the answer's own names.
  if (panel.sql) {
    const viz = panel.viz
    const numbers = (viz.series ?? []).map((one) => one.key).filter(Boolean)
    return retainReportDrawing({
      mode: 'sql',
      sql: panel.sql,
      dataset: '',
      measures: numbers.length > 0 ? numbers : viz.y ? [viz.y] : [''],
      rows: viz.x ? [viz.x] : [],
      columns: viz.split ? [viz.split] : [],
      stack: viz.stack,
      filters: panel.filters ?? [],
      rightAxis: (viz.series ?? []).filter((one) => one.axis === 'right').map((one) => one.key),
      kind: viz.kind,
      title: typeof panel.title === 'string' ? panel.title : '',
      timezone: panel.timezone ?? '',
      format: panel.format,
      report: panel.report,
    }, panel)
  }
  const question = panel.question as StoredQuestion
  const select = question.select ?? []
  // A table has no axis. Its question's group positions identify dimensions even when declared
  // measures use column expressions rather than aggregation calls.
  const ungrouped = Array.isArray(question.group)
    ? question.group.map((position) => select[position - 1]?.key ?? select[position - 1]?.expr?.name ?? '').filter(Boolean)
    : (select as { key?: string; expr?: { fn?: string; name?: string } }[])
      .filter((one) => !one.expr?.fn)
      .map((one) => one.key ?? one.expr?.name ?? '')
      .filter((one) => one !== '')
  // A number panel has no axis, so every selection in one is a measure. Anything else starts with
  // the dimension that names its rows.
  // A single number with no levels has nothing but measures in it; a number computed over a
  // question is that question's rows aggregated, so it still opens the dimension it grouped by.
  // A scatter names numbers where a plot names an axis, and a figure names no axis at all.
  const axis = [panel.viz.x, panel.viz.split, ...(panel.viz.path ?? [])].filter(
    (one): one is string => Boolean(one),
  )
  const keys =
    panel.viz.kind === 'scatter' || panel.viz.kind === 'number' || panel.viz.kind === 'gauge'
      ? []
      : axis.length > 0
        ? axis
        : ungrouped
  const entries = select as {
    key?: string
    expr?: {
      name?: string
      grain?: string
      fn?: string
      from?: string
      args?: { name?: string; value?: string }[]
    }
  }[]
  // A grain is read back off the column, which is where the tree keeps it.
  const specOf = (key: string) => {
    const expr = entries.find((one) => one.key === key)?.expr
    if (expr?.name && expr.grain) return `${expr.name}@${expr.grain}`
    return key
  }
  // The split is what the top of the table is; everything else the drawing names down the side.
  const rows = keys.filter((key) => key !== panel.viz.split).map(specOf)
  const columns = panel.viz.split ? [specOf(panel.viz.split)] : []
  const axes = [...rows, ...columns]
  const measures = entries
    .map((one) => {
      const call = one.expr?.fn
      const column = one.expr?.args?.[0]?.name
      return call && column ? `${call}:${column}` : (one.expr?.name ?? '')
    })
    .filter((one) => one !== '' && !axes.includes(one))
  return retainReportDrawing({
    mode: 'dataset',
    sql: '',
    dataset: panel.dataset ?? '',
    measures,
    rows,
    columns,
    stack: panel.viz.stack,
    filters: panel.filters ?? [],
    limit: typeof (panel.question as { limit?: unknown }).limit === 'number'
      ? ((panel.question as { limit: number }).limit)
      : undefined,
    rightAxis: (panel.viz.series ?? [])
      .filter((one) => one.axis === 'right')
      .map((one) => one.key),
    kind: panel.viz.kind,
    title: typeof panel.title === 'string' ? panel.title : '',
    timezone: panel.timezone ?? '',
    format: panel.format,
    report: panel.report,
  }, panel)
}

/** A form that asks nothing: the state a new panel starts in. */
export function emptyForm(dataset = '', mode: PanelMode = 'dataset'): PanelForm {
  return {
    mode,
    sql: '',
    dataset,
    measures: [''],
    rows: [],
    columns: [],
    stack: 'grouped',
    filters: [],
    rightAxis: [],
    kind: 'bar',
    title: '',
    timezone: '',
  }
}

/**
 * Which of the form's three slots a kind actually reads.
 *
 * The drawn kinds are read from `SLOTS`, which is the same table the renderer uses — one place says a
 * pie holds one number and no second dimension. The two kinds that are not drawn are the exceptions: a
 * table reads every column it is handed, a number reads one value and nothing else.
 *
 * A slot a kind does not read is not shown, and not asked: configuring a column that the picture has
 * nowhere to put is a promise the form cannot keep.
 */
export function editorSlots(kind: ChartKind): { rows: boolean; columns: boolean; measures: boolean } {
  if (kind === 'table') return { rows: true, columns: true, measures: true }
  const rule = SLOTS[kind]
  return { rows: rule.x, columns: rule.split, measures: rule.series !== 0 }
}

export function buildQuestion(form: PanelForm): Record<string, unknown> {

  // A slot this kind does not read is not part of the question, even when it still holds a field from
  // a kind that did: turning a bar into a pie should not keep grouping by the bar's split.
  const slots = editorSlots(form.kind)
  const scoped: PanelForm = {
    ...form,
    rows: slots.rows ? form.rows : [],
    columns: slots.columns ? form.columns : [],
  }
  const measures = slots.measures ? form.measures : []

  // A number and a gauge are one figure: they group by nothing. Everything else groups by every
  // level the panel names — the rows first, then whatever it put across the top.
  const levels = form.kind === 'number' || form.kind === 'gauge' ? [] : levelsOf(scoped)

  // A level may carry a grain — `ordered_at@month` — and then it is not the column but the bucket of
  // it. The grain is a field of the column, not a function around it: the tree has said `grain`
  // since the beginning, and every dialect already knows how to round a moment.
  const select: { expr: unknown; key: string }[] = levels.map((key) => {
    const at = key.indexOf('@')
    const expr: Record<string, unknown> = {
      kind: 'column',
      name: at < 0 ? key : key.slice(0, at),
    }
    if (at >= 0) expr.grain = key.slice(at + 1)
    return { expr, key: dimensionKey(key) }
  })
  // Taken: a key names one column, and the dataset writes it as an alias. Naming the same value
  // twice — once as an axis, once as a number — is a question the server refuses.
  const taken = new Set(levels.map(dimensionKey))
  // A box is five numbers read off one column, so the question asks for all five at once.
  if (form.kind === 'boxplot') {
    const column = measureBase(measures.find((spec) => spec.includes(':')) ?? measures[0] ?? '')
    for (const share of [0, 0.25, 0.5, 0.75, 1]) {
      select.push({
        expr: {
          kind: 'call',
          fn: 'percentile',
          args: [
            { kind: 'column', name: column },
            { kind: 'literal', type: 'number', value: String(share) },
          ],
        },
        key: `p${String(share).replace('.', '')}_${column}`,
      })
    }
    return { select, group: levels.map((_, at) => at + 1) }
  }
  for (const measure of measures) {
    if (!measure) continue
    const built = measureExpr(measure)
    if (taken.has(built.key)) continue
    taken.add(built.key)
    select.push({ expr: built.expr, key: built.key })
  }

  const question: Record<string, unknown> = { select }
  // A panel that asked for 60 rows keeps asking for 60: opening it for a change is not a reason to
  // pull the whole table.
  if (form.limit) question.limit = form.limit
  if (levels.length > 0) {
    question.group = levels.map((_, at) => at + 1)
    // Ordered by what the axis *is*: a bucketed column is not the column, and ordering by the raw
    // one is a column the grouping does not have.
    const head = levelsOf(form)[0]
    const by = form.order?.by
    const cut = head.indexOf('@')
    const ordered: Record<string, unknown> = {
      kind: 'column',
      name: cut < 0 ? head : head.slice(0, cut),
    }
    if (cut >= 0) ordered.grain = head.slice(cut + 1)
    // Ordered by a number when one was named — `ORDER BY sum(amount) DESC` is a grouped query's own
    // right, and it is what makes "the biggest first" mean anything.
    question.order = [
      by
        ? { expr: measureExpr(by).expr, desc: form.order?.desc ?? false }
        : { expr: ordered, desc: form.order?.desc ?? false },
    ]
  }
  if (form.original?.question && form.original.selection === selectionSignature(form)) {
    const preserved = { ...form.original.question }
    if (form.limit) preserved.limit = form.limit
    else delete preserved.limit
    if (form.order) preserved.order = question.order
    return preserved
  }
  return question
}

/**
 * How a form's answer is drawn. A number has no axis, so it names no keys.
 *
 * One measure needs nothing but `y`; several are several series, and the list is what says so —
 * otherwise the drawing would show the first number and quietly leave the others out.
 */
export function figure(form: PanelForm): ChartPanel['viz'] {
  if (form.original?.drawing === drawingSignature(form)) return form.original.viz
  const numbers = drawingKeys(form)
  const side = (key: string) => form.report?.metrics[key]?.axis
    ?? (form.rightAxis.includes(key) ? 'right' as const : 'left' as const)
  // A scatter names two of its numbers: the first is the x, the rest are the y.
  if (form.kind === 'scatter') {
    return { kind: 'scatter', x: numbers[0], y: numbers[1], series: [{ key: numbers[1], type: 'bar' }] }
  }
  if (form.kind === 'boxplot' || form.kind === 'gauge') {
    return { kind: form.kind }
  }
  if (form.kind === 'number') return { kind: 'number' }
  // A pie and a sunburst hold exactly one number and draw no shape per series; a hierarchy also
  // carries its levels.
  // The side names the axis, the top cuts it: the first of each is what a drawing points at.
  const rawAxis = form.rows.filter(Boolean)[0]
  const rawCut = form.columns.filter(Boolean)[0]
  const rawBelow = [...form.rows.filter(Boolean).slice(1), ...form.columns.filter(Boolean).slice(1)]
  const axis = rawAxis === undefined ? undefined : dimensionKey(rawAxis)
  const cut = rawCut === undefined ? undefined : dimensionKey(rawCut)
  const below = rawBelow.map(dimensionKey)

  if (form.kind === 'pie') {
    return {
      kind: 'pie',
      x: axis,
      series: [{ key: numbers[0], type: 'bar', axis: side(numbers[0]) }],
    }
  }
  if (form.kind === 'sunburst') {
    return {
      kind: 'sunburst',
      x: axis,
      path: below,
      series: [{ key: numbers[0], type: 'bar', axis: side(numbers[0]) }],
    }
  }
  if (cut) {
    // A second dimension draws one series per value of it, in the shape this panel is drawn in: a
    // line cut by channel is a line per channel, not a row of bars. Every number the panel names is
    // one of those series — a pivot with two numbers is two bands of columns, not one.
    return {
      kind: form.kind,
      x: axis,
      split: cut,
      // Whatever is named below the first row level still has to be said, or saving the panel drops
      // it: a level the viz does not name comes back as a number on the next read.
      ...(below.length > 0 ? { path: below } : {}),
      stack: form.stack ?? 'grouped',
      series: numbers.map((key) => ({
        key,
        type: form.kind === 'line' || form.kind === 'area' ? ('line' as const) : ('bar' as const),
        axis: side(key),
      })),
    }
  }
  // A table of bare columns names no number at all, while a report may draw a computed number
  // rather than one of the fields used to calculate it.
  const one: ChartPanel['viz'] = {
    kind: form.kind,
    x: axis,
    ...(numbers[0] === undefined ? {} : { y: numbers[0] }),
  }
  if (numbers.length < 2) return one
  return {
    ...one,
    series: numbers.map((key) => ({
      key,
      type: form.kind === 'line' ? ('line' as const) : ('bar' as const),
      axis: side(key),
    })),
  }
}
