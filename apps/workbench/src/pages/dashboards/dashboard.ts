// What a dashboard means without a screen: the address that holds its filter values, the conditions
// those values become, and the grid arithmetic a drag performs.
//
// None of this touches React or the network. A dashboard is a document, its filters are a query string,
// and a panel is a question — so all three can be written down and tested as such.

import type {
  Dashboard,
  DashboardBody,
  DashboardFilter,
  DashboardFilterRow,
  DashboardPanel,
  PanelCompare,
  PanelConditional,
  PanelFieldFormat,
  PanelFilter,
  PanelHeaderStyle,
  PanelReference,
  PanelTableStyle,
  PanelTotals,
  QueryFilter,
} from '@console/types'
import { SLOTS, parseChartSpec } from '../../chart-spec/spec'
import type { ChartKind, ChartPanel, PanelFormat } from '../../chart-spec/spec'
import type { Localized } from '../../chart-spec/text'

/** The values the address currently holds, by filter id. Empty means the filter is not narrowing. */
export type FilterValues = Record<string, string[]>

export const GRID = { columns: 12, rowHeight: 32, gap: 12 }

const object = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value)
const strings = (value: unknown): value is string[] =>
  Array.isArray(value) && value.every((one) => typeof one === 'string')
const integer = (value: unknown, min: number, max: number): value is number =>
  typeof value === 'number' && Number.isInteger(value) && value >= min && value <= max
const optionalString = (value: unknown) => value === undefined || typeof value === 'string'
const OPERATORS = ['eq', 'ne', 'in', 'not_in', 'gt', 'gte', 'lt', 'lte', 'contains', 'not_contains', 'like', 'not_like', 'range', 'last']

function validFormat(value: unknown): boolean {
  if (value === undefined) return true
  if (!object(value)) return false
  return (value.unit === undefined || ['none', 'short', 'currency', 'percent', 'bytes', 'duration', 'scientific'].includes(String(value.unit))) &&
    (value.decimals === undefined || integer(value.decimals, 0, 6)) &&
    (value.currency === undefined || typeof value.currency === 'string' && /^[A-Z]{3}$/.test(value.currency)) &&
    (value.bytesMode === undefined || value.bytesMode === 'binary' || value.bytesMode === 'decimal')
}

function validMetadata(value: Record<string, unknown>): boolean {
  if (!validFormat(value.format) || !optionalString(value.timezone)) return false
  if (typeof value.timezone === 'string' && value.timezone) {
    try { new Intl.DateTimeFormat('en', { timeZone: value.timezone }) } catch { return false }
  }
  // Text, locale maps and formats reuse chart fence parsing rules; viz is checked separately against the dashboard's internal shape.
  return parseChartSpec(JSON.stringify({ sql: 'SELECT 1', viz: { type: 'table' },
    title: value.title, labels: value.labels, format: value.format, defaultLocale: value.defaultLocale })).ok
}

function validExpr(value: unknown, depth = 0): boolean {
  if (!object(value) || depth > 24) return false
  if (value.kind === 'column') return typeof value.name === 'string' && value.name.trim() !== '' &&
    optionalString(value.from) && optionalString(value.grain) && optionalString(value.zone)
  if (value.kind === 'literal') return typeof value.type === 'string' && typeof value.value === 'string'
  if (value.kind === 'call') return typeof value.fn === 'string' && value.fn !== '' &&
    (value.distinct === undefined || typeof value.distinct === 'boolean') &&
    Array.isArray(value.args) && value.args.every((one) => validExpr(one, depth + 1))
  return false
}

function validQuestion(value: unknown): boolean {
  if (!object(value) || !Array.isArray(value.select) || value.select.length === 0) return false
  const keys = new Set<string>()
  for (const one of value.select) {
    if (!object(one) || typeof one.key !== 'string' || !one.key || keys.has(one.key) || !validExpr(one.expr)) return false
    keys.add(one.key)
  }
  if (value.group !== undefined && (!Array.isArray(value.group) || !value.group.every((one) => integer(one, 1, keys.size)))) return false
  if (value.order !== undefined && (!Array.isArray(value.order) || !value.order.every((one) => object(one) && validExpr(one.expr) && (one.desc === undefined || typeof one.desc === 'boolean')))) return false
  if (value.limit !== undefined && !integer(value.limit, 1, 1_000_000)) return false
  // The current panel compiler supports only a single dataset; unknown SQL ASTs must not enter the renderer as editable questions.
  return value.joins === undefined && value.from === undefined && value.where === undefined && value.having === undefined
}

function validViz(raw: unknown): boolean {
  if (!object(raw)) return false
  const value: Record<string, unknown> = { ...raw, kind: raw.kind ?? raw.type }
  if (typeof value.kind !== 'string' || !Object.hasOwn(SLOTS, value.kind)) return false
  // A text panel has no slots and no answer; its body is the author's own words.
  if (value.kind === 'text') return true
  for (const key of ['x', 'y', 'split']) {
    if (value[key] !== undefined && (typeof value[key] !== 'string' || !value[key].trim())) return false
  }
  if (value.path !== undefined && (!strings(value.path) || !value.path.every(Boolean) || new Set(value.path).size !== value.path.length)) return false
  if (value.stack !== undefined && !['grouped', 'stacked', 'percent'].includes(String(value.stack))) return false
  if (value.series !== undefined && (!Array.isArray(value.series) || value.series.length === 0 || !value.series.every((one) =>
    object(one) && typeof one.key === 'string' && one.key !== '' && (one.type === 'bar' || one.type === 'line') &&
    (one.axis === undefined || one.axis === 'left' || one.axis === 'right')))) return false
  // A histogram bins one column and names no axis; a figure and a box name none either.
  if (value.kind === 'table' || value.kind === 'number' || value.kind === 'gauge' || value.kind === 'boxplot' || value.kind === 'histogram') return true
  if (value.kind === 'scatter') return Boolean(value.x && value.y && value.x !== value.y) ||
    Array.isArray(value.series) && value.series.length >= 2
  if (!value.x || (!value.y && !value.series)) return false
  if (['pivot', 'heatmap', 'sankey'].includes(value.kind) && !value.split) return false
  if (value.split === value.x) return false
  if (['pie', 'sunburst', 'funnel', 'waterfall', 'heatmap', 'sankey'].includes(value.kind) && Array.isArray(value.series) && value.series.length !== 1) return false
  return true
}

function validPanelFilter(value: unknown): boolean {
  return object(value) && typeof value.field === 'string' && value.field.trim() !== '' &&
    typeof value.op === 'string' && OPERATORS.includes(value.op) && value.op !== 'like' && value.op !== 'not_like' && strings(value.values)
}

function validFilter(value: unknown): value is DashboardFilter {
  if (!object(value) || typeof value.id !== 'string' || !/^[a-z0-9]{4,16}$/.test(value.id) ||
    !object(value.slot) || typeof value.slot.field !== 'string' || !value.slot.field.trim() ||
    !['date', 'text', 'enum', 'number'].includes(String(value.kind))) return false
  if (value.op !== undefined && (typeof value.op !== 'string' || !['eq', 'ne', 'in', 'not_in', 'gt', 'gte', 'lt', 'lte', 'contains', 'range'].includes(value.op))) return false
  if (value.kind === 'number' && value.op !== undefined && !['eq', 'ne', 'gt', 'gte', 'lt', 'lte', 'in', 'not_in'].includes(String(value.op))) return false
  if (value.default !== undefined && typeof value.default !== 'string' && !strings(value.default)) return false
  if (value.muted !== undefined && !strings(value.muted)) return false
  // A filter's name is written once per language when the author gave it more than one; either
  // shape is a name. Passing the object into a chart title is what rejected half the boards.
  if (value.name !== undefined && value.name !== null && typeof value.name !== 'string' &&
    !(object(value.name) && Object.values(value.name).every((one) => typeof one === 'string'))) return false
  return parseChartSpec(JSON.stringify({ sql: 'SELECT 1', title: typeof value.name === 'string' ? value.name : undefined })).ok
}

/** All external JSON entry points validate the complete shape before entering drafts or React rendering. */
type ExternalDashboardBody = Omit<DashboardBody, 'grid' | 'links'> & Partial<Pick<DashboardBody, 'grid' | 'links'>>

export function isDashboardBody(value: unknown): value is ExternalDashboardBody {
  if (!object(value) || !Array.isArray(value.panels) || value.panels.length > 60) return false
  const grid = value.grid
  if (grid !== undefined && (!object(grid) || !integer(grid.columns, 1, 12) || !integer(grid.rowHeight, 16, 120) || !integer(grid.gap, 0, 48))) return false
  const columns = object(grid) && typeof grid.columns === 'number' ? grid.columns : GRID.columns
  const sectionIds = new Set<string>()
  if (value.sections !== undefined) {
    if (!Array.isArray(value.sections) || value.sections.length > 20) return false
    for (const one of value.sections) {
      if (!object(one) || typeof one.id !== 'string' || !/^[A-Za-z0-9_-]{1,32}$/.test(one.id) ||
        sectionIds.has(one.id) || typeof one.title !== 'string' || one.title.trim() === '' ||
        [...one.title].length > 120 || (one.collapsed !== undefined && typeof one.collapsed !== 'boolean') ||
        (one.y !== undefined && !integer(one.y, 0, 400))) return false
      sectionIds.add(one.id)
    }
  }
  const panelIds = new Set<string>()
  for (const one of value.panels) {
    if (!object(one) || typeof one.id !== 'string' || !/^[A-Za-z0-9_-]{1,32}$/.test(one.id) || panelIds.has(one.id) ||
      !integer(one.x, 0, columns - 1) || !integer(one.y, 0, 400) || !integer(one.w, 1, columns) ||
      !integer(one.h, 1, 40) || one.x + one.w > columns || !validViz(one.viz) || !validMetadata(one)) return false
    const sql = typeof one.sql === 'string' && one.sql.trim() !== ''
    const textPanel = (one.viz as { kind?: string }).kind === 'text'
    if (one.sql !== undefined && typeof one.sql !== 'string') return false
    if (one.domainId !== undefined && typeof one.domainId !== 'string') return false
    if (one.section !== undefined && (typeof one.section !== 'string' || !sectionIds.has(one.section))) return false
    if (textPanel) {
      // A text panel asks nothing: it carries no dataset, question or statement.
      if (one.sql !== undefined || one.dataset !== undefined || one.question !== undefined) return false
    } else if (sql ? (String(one.sql).length > 16 * 1024 || one.dataset !== undefined || one.question !== undefined)
      : typeof one.dataset !== 'string' || !one.dataset.trim() || !validQuestion(one.question)) return false
    if (one.filters !== undefined && (!Array.isArray(one.filters) || !one.filters.every(validPanelFilter))) return false
    panelIds.add(one.id)
  }
  if (value.filters !== undefined && (!Array.isArray(value.filters) || !value.filters.every(validFilter))) return false
  if (value.filterRows !== undefined && (!Array.isArray(value.filterRows) || value.filterRows.length > 8 || !value.filterRows.every((one) =>
    object(one) && Array.isArray(one.filters) && one.filters.every(validFilter)))) return false
  const filters = Array.isArray(value.filterRows) && value.filterRows.length > 0
    ? value.filterRows.flatMap((one) => object(one) && Array.isArray(one.filters) ? one.filters : [])
    : Array.isArray(value.filters) ? value.filters : []
  if (filters.length > 12) return false
  const filterIds = new Set<string>()
  for (const one of filters) {
    if (!validFilter(one) || filterIds.has(one.id) || one.muted?.some((id) => !panelIds.has(id))) return false
    filterIds.add(one.id)
  }
  if (value.links !== undefined && (!Array.isArray(value.links) || !value.links.every((one) =>
    object(one) && object(one.from) && object(one.to) && typeof one.from.panel === 'string' && panelIds.has(one.from.panel) &&
    typeof one.from.field === 'string' && one.from.field.trim() !== '' && typeof one.to.filter === 'string' && filterIds.has(one.to.filter)))) return false
  return JSON.stringify(value).length <= 256 * 1024
}

export function parseDashboardBody(value: unknown): DashboardBody {
  if (!isDashboardBody(value)) throw new Error('Invalid dashboard body. Check panels, filters, links and grid settings.')
  return { ...value, grid: value.grid ?? GRID, panels: value.panels.map((panel) => {
    const viz = panel.viz as ChartPanel['viz'] & { type?: ChartKind }
    return { ...panel, viz: { ...viz, kind: viz.kind ?? viz.type! } }
  }), filterRows: filterRowsOf(value).map((row) => ({ filters: row.filters.map((filter) =>
    filter.name === null ? { ...filter, name: undefined } : filter) })), links: value.links ?? [] }
}

export function parseDashboard(value: unknown): Dashboard {
  if (!object(value) || typeof value.id !== 'string' || typeof value.name !== 'string' || typeof value.description !== 'string' ||
    !integer(value.version, 1, Number.MAX_SAFE_INTEGER) ||
    (value.groupId !== undefined && value.groupId !== null && typeof value.groupId !== 'string') ||
    !isDashboardBody(value.body)) throw new Error('Invalid dashboard response.')
  for (const key of ['createdBy', 'createdAt', 'updatedAt']) {
    if (typeof value[key] !== 'string') throw new Error(`Invalid dashboard response: ${key}.`)
  }
  return { ...value, body: parseDashboardBody(value.body) } as Dashboard
}

export function isPanelForm(value: unknown): value is PanelForm {
  return object(value) && (value.mode === 'dataset' || value.mode === 'sql') && typeof value.sql === 'string' &&
    typeof value.dataset === 'string' && (value.domainId === undefined || typeof value.domainId === 'string') && strings(value.rows) && strings(value.columns) && strings(value.measures) &&
    strings(value.rightAxis) && typeof value.kind === 'string' && Object.hasOwn(SLOTS, value.kind) &&
    typeof value.title === 'string' && typeof value.timezone === 'string' && Array.isArray(value.filters) &&
    value.filters.every(validPanelFilter) && validFormat(value.format) &&
    (value.stack === undefined || ['grouped', 'stacked', 'percent'].includes(String(value.stack))) &&
    (value.order === undefined || object(value.order) && typeof value.order.by === 'string' && typeof value.order.desc === 'boolean') &&
    (value.limit === undefined || integer(value.limit, 1, 1_000_000))
}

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
    if (kept.length > 0 || (filter.kind === 'enum' && filter.default)) values[filter.id] = kept
  }
  return values
}

/** The address, rebuilt from the filters alone. Rebuilding is what drops everybody else's keys. */
export function writeFilters(values: FilterValues, filters: DashboardFilter[]): URLSearchParams {
  const params = new URLSearchParams()
  for (const filter of filters) {
    const held = values[filter.id]
    if (!held) continue
    if (held.every((one) => one === '')) {
      // An empty enum value in the address explicitly clears a saved default.
      if (filter.kind === 'enum' && filter.default) params.set(filterKey(filter.id), '')
      continue
    }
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
 *
 * A range is written the way a person picks one: the first day and the last day, both included.
 * The date boxes show it that way, and the condition turns the last day into "before the day after".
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
      return [day(today), day(today)]
    case 'last7d':
      return [day(addDays(today, -6)), day(today)]
    case 'last30d':
      return [day(addDays(today, -29)), day(today)]
    case 'mtd':
      return [day(new Date(today.getFullYear(), today.getMonth(), 1)), day(today)]
    default:
      return null
  }
}

/**
 * The bound after a last day: the day after it, when it is a day. A moment with a time of day is
 * already a bound and is left as it is.
 */
export function dayAfter(value: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value.trim())
  if (!match) return value
  return day(new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]) + 1))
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
  // The SQL endpoint does not accept external conditions; ignored conditions must not appear effective.
  if (panel.sql) return []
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
      // once rather than at whichever end the engine rounds — and the last day picked is in it.
      if (from) out.push({ field, op: 'gte', values: [from] })
      if (to) out.push({ field, op: 'lt', values: [dayAfter(to)] })
      continue
    }
    const kept = held.filter((one) => one !== '')
    if (kept.length === 0) continue
    if (filter.kind === 'number') {
      if (!kept.every((one) => Number.isFinite(Number(one)))) continue
      const op = filter.op ?? 'eq'
      out.push({ field, op, values: op === 'in' || op === 'not_in' ? kept : [kept[0]] })
      continue
    }
    if (filter.kind === 'text') {
      const op = filter.op ?? 'contains'
      out.push({ field, op, values: op === 'in' || op === 'not_in' ? kept : [kept[0]] })
      continue
    }
    if (filter.op === 'eq' || filter.op === 'ne') {
      out.push({ field, op: filter.op, values: [kept[0]] })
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
    ...(panel.domainId ? { domainId: panel.domainId } : {}),
    viz: panel.viz,
    // A card drawn outside a dashboard header — the editor preview — still carries the name; a
    // dashboard card is `bare` and never draws it, so the header's word is not repeated.
    ...(typeof panel.title === 'string' && panel.title ? { title: panel.title } : {}),
    labels: panel.labels,
    // How the panel writes its numbers down travels with it: it is the panel's own decision, not
    // something the card can infer from the answer.
    format: panel.format,
    defaultLocale: panel.defaultLocale,
    ...(panel.timezone ? { timezone: panel.timezone } : {}),
  }
}

/**
 * The rules a dashboard filter opens with, as the menu offers them. Each is resolved when the board
 * opens, so a board opened next month still means its own last week.
 */
export const DEFAULT_RULES = ['last7d', 'last30d', 'mtd', 'today'] as const

/**
 * The address a board should be at: what it already says, plus every default it does not say yet,
 * written out as values. A link copied from that address is the same period for whoever opens it —
 * a rule that was left in the board would mean a different week to somebody who opens it next week.
 * Returns null when the address already says everything.
 */
export function addressWithDefaults(
  params: URLSearchParams,
  filters: DashboardFilter[],
  now = new Date(),
): URLSearchParams | null {
  const said = readFilters(params, filters)
  const defaults = defaultsOf(filters, now)
  const missing = Object.keys(defaults).filter((id) => !(id in said))
  if (missing.length === 0) return null
  const next = writeFilters({ ...defaults, ...said }, filters)
  // Keys the board does not own are kept: something else on the page may be reading them.
  for (const [key, value] of params) {
    if (!key.startsWith('f.')) next.append(key, value)
  }
  return next
}

export function overlaps(a: DashboardPanel, b: DashboardPanel): boolean {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h
}

export function clampPlacement(panel: DashboardPanel, columns = GRID.columns): DashboardPanel {
  const w = Math.min(Math.max(1, Math.round(panel.w)), columns)
  const h = Math.min(40, Math.max(1, Math.round(panel.h)))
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

/**
 * Pack one block's panels from the top-left. The order is the order they already read in; widths are
 * kept, heights decide the next row. This is what closes the hole a panel left when it moved into a
 * section, without asking the author to drag every card again.
 */
export function packPanels(
  panels: DashboardPanel[],
  columns = GRID.columns,
  appendId?: string,
): DashboardPanel[] {
  const ordered = [...panels].sort((a, b) => a.y - b.y || a.x - b.x)
  // A panel being added to a block goes to the end of that block, not wherever its old board
  // coordinates happen to sort. That is what puts a wide chart on a fresh row after the cards
  // instead of wedging it between them.
  if (appendId) {
    const at = ordered.findIndex((panel) => panel.id === appendId)
    if (at >= 0) ordered.push(ordered.splice(at, 1)[0])
  }
  const placed = new Map<string, DashboardPanel>()
  let x = 0
  let y = 0
  let rowHeight = 0
  for (const panel of ordered) {
    const next = clampPlacement(panel, columns)
    if (x > 0 && x + next.w > columns) {
      y += rowHeight
      x = 0
      rowHeight = 0
    }
    placed.set(next.id, { ...next, x, y })
    x += next.w
    rowHeight = Math.max(rowHeight, next.h)
    if (x >= columns) {
      y += rowHeight
      x = 0
      rowHeight = 0
    }
  }
  return panels.map((panel) => placed.get(panel.id) ?? panel)
}

/** Pack every block — ungrouped first, then each section — in one pass. */
export function packBlocks(
  panels: DashboardPanel[],
  sections: { id: string }[] | undefined,
  columns = GRID.columns,
  appendId?: string,
): DashboardPanel[] {
  const byID = new Map<string, DashboardPanel>()
  const append = panels.find((panel) => panel.id === appendId)
  const remember = (members: DashboardPanel[], appendHere: boolean) => {
    for (const panel of packPanels(members, columns, appendHere ? appendId : undefined)) {
      byID.set(panel.id, panel)
    }
  }
  remember(
    panels.filter((panel) => !panel.section || !sections?.some((one) => one.id === panel.section)),
    !append?.section,
  )
  for (const section of sections ?? []) {
    remember(panels.filter((panel) => panel.section === section.id), append?.section === section.id)
  }
  return panels.map((panel) => byID.get(panel.id) ?? panel)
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

export const DISTINCT_COUNT = 'count distinct'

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
  if (fn === DISTINCT_COUNT) {
    return { expr: { kind: 'call', fn: 'count', distinct: true, args: [target] }, key: `count_distinct_${name}` }
  }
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

/** The editable fields of a dashboard panel, including its query and display settings. */
export interface PanelForm {
  /** Which of the two ways this panel asks. */
  mode: PanelMode
  /** The statement, when the panel writes one instead of naming a declared dataset. */
  sql: string
  domainId?: string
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
  /**
   * The title as it was stored. A title written per language is kept as it is unless the text box
   * was changed: opening a panel to change its colours must not flatten its Chinese and English
   * names into whichever one the editor happened to show.
   */
  storedTitle?: string | Record<string, string>
  /** One zone for the panel: dimension buckets and time filter boundaries both read it. */
  timezone: string
  /** How the panel writes its numbers down. Absent is plain, unscaled, two decimals. */
  format?: PanelFormat
  /** What each column of the answer is called, per language. Kept through every edit. */
  labels?: Record<string, Localized>
  defaultLocale?: string
  /** What a dashboard panel adds to the drawing; every field is optional. */
  display: PanelDisplay
}

/** The drawing's own settings that are not slots: style, column formats, rules, lines, totals. */
export interface PanelDisplay {
  style?: PanelTableStyle
  fields?: Record<string, PanelFieldFormat>
  conditional?: PanelConditional[]
  reference?: PanelReference[]
  totals?: PanelTotals
  bins?: number
  compare?: PanelCompare
  showValues?: boolean
  header?: PanelHeaderStyle
}

/** Which display settings a kind reads. A setting a kind cannot draw is not saved on it. */
export function displaySlots(kind: ChartKind): {
  table: boolean
  conditional: boolean
  totals: boolean
  reference: boolean
  bins: boolean
  compare: boolean
  values: boolean
} {
  const grid = kind === 'table' || kind === 'pivot'
  const cartesian = kind === 'line' || kind === 'bar' || kind === 'area' || kind === 'scatter'
  return {
    table: grid,
    // A figure reads a sign as well as a table does: green for a rise, red for a fall.
    conditional: grid || kind === 'number',
    totals: grid,
    reference: cartesian,
    bins: kind === 'histogram',
    // A bar writes its number on the bar; a line's labels would be a second line of points.
    values: kind === 'bar',
    // A comparison is shown where a number is read as a number: a figure, a table, a pivot, and the
    // tooltip of a line or a bar.
    compare: grid || kind === 'number' || kind === 'line' || kind === 'bar' || kind === 'area',
  }
}

/** Every kind can dress its title bar, so every kind has a Style tab; the group below it is what
 *  a kind may not have. */
export function hasStyle(_kind: ChartKind): boolean {
  return true
}

/** The display settings a kind keeps, with everything it cannot draw left out. */
export function displayFor(kind: ChartKind, display: PanelDisplay): PanelDisplay {
  const slots = displaySlots(kind)
  const out: PanelDisplay = {}
  if (slots.table && display.style && Object.keys(display.style).length > 0) out.style = display.style
  if (display.fields && Object.keys(display.fields).length > 0) out.fields = display.fields
  if (slots.conditional && display.conditional && display.conditional.length > 0) {
    out.conditional = display.conditional
  }
  if (slots.reference && display.reference && display.reference.length > 0) out.reference = display.reference
  if (slots.totals && display.totals) out.totals = display.totals
  if (slots.bins && display.bins) out.bins = display.bins
  if (slots.values && display.showValues) out.showValues = true
  if (display.header && (display.header.fill || display.header.text)) out.header = display.header
  if (slots.compare && display.compare && display.compare.timeField && display.compare.kinds.length > 0) {
    out.compare = display.compare
  }
  return out
}

function displayOf(viz: DashboardPanel['viz']): PanelDisplay {
  const display: PanelDisplay = {}
  if (viz.style) display.style = viz.style
  if (viz.fields) display.fields = viz.fields
  if (viz.conditional) display.conditional = viz.conditional
  if (viz.reference) display.reference = viz.reference
  if (viz.totals) display.totals = viz.totals
  if (viz.bins) display.bins = viz.bins
  if (viz.compare) display.compare = viz.compare
  if (viz.showValues) display.showValues = true
  if (viz.header) display.header = viz.header
  return display
}

/** The order a question was saved with, read back into the form's words. */
function orderOf(question: Record<string, unknown> | undefined): PanelForm['order'] {
  const order = (question?.order as { expr?: { kind?: string; name?: string; fn?: string; distinct?: boolean; args?: { name?: string }[] }; desc?: boolean }[] | undefined)?.[0]
  if (!order?.expr) return undefined
  const expr = order.expr
  const select = (question?.select as { key?: string; expr?: { kind?: string; name?: string; fn?: string } }[] | undefined) ?? []
  const group = (question?.group as number[] | undefined) ?? []
  const groupedNames = new Set(group.map((at) => select[at - 1]?.expr?.name).filter(Boolean))
  if (expr.kind === 'call' && expr.fn) {
    const column = expr.args?.[0]?.name ?? ''
    // `percentile` is written with its share, which the form names `percentile:column`.
    const aggregate = expr.fn === 'count' && expr.distinct ? DISTINCT_COUNT : expr.fn
    return { by: `${aggregate}:${column}`, desc: Boolean(order.desc) }
  }
  // A column that is not one of the levels is a declared measure ordered by name.
  if (expr.kind === 'column' && expr.name && !groupedNames.has(expr.name)) {
    return { by: expr.name, desc: Boolean(order.desc) }
  }
  return { by: '', desc: Boolean(order.desc) }
}

interface StoredQuestion {
  select?: { expr?: { name?: string; from?: string }; key?: string }[]
  joins?: {
    as?: string
    kind?: string
    source?: { query?: { from?: { dataset?: string }; select?: { key?: string }[] } }
    on?: { args?: { name?: string }[] }
  }[]
}

/** What every form carries over from the stored panel, whichever way it asks. */
function carried(panel: DashboardPanel) {
  return {
    title: typeof panel.title === 'string' ? panel.title : '',
    storedTitle: panel.title,
    timezone: panel.timezone ?? '',
    format: panel.format,
    labels: panel.labels,
    defaultLocale: panel.defaultLocale,
    display: displayOf(panel.viz),
  }
}

export function readPanelForm(panel: DashboardPanel): PanelForm {
  // A statement has no tree to read back: what it draws is written on the drawing, and the columns
  // it names there are the answer's own names.
  if (panel.sql) {
    const viz = panel.viz
    const numbers = viz.kind === 'scatter'
      ? [viz.x ?? viz.series?.[0]?.key, viz.y ?? viz.series?.[1]?.key].filter((one): one is string => Boolean(one))
      : (viz.series ?? []).map((one) => one.key).filter(Boolean)
    return {
      mode: 'sql',
      sql: panel.sql,
      domainId: panel.domainId,
      dataset: '',
      measures: numbers.length > 0 ? numbers : viz.y ? [viz.y] : [''],
      rows: viz.x ? [viz.x] : [],
      columns: viz.split ? [viz.split] : [],
      stack: viz.stack,
      filters: panel.filters ?? [],
      rightAxis: (viz.series ?? []).filter((one) => one.axis === 'right').map((one) => one.key),
      kind: viz.kind,
      ...carried(panel),
    }
  }
  const question = (panel.question ?? {}) as StoredQuestion
  const select = question.select ?? []
  // A drawing names its axis; a table names nothing, and its rows are the selections that do not
  // aggregate. Reading only `viz.x` left a table with no rows at all, which made the editor think
  // the panel was incomplete and kept Apply disabled.
  const ungrouped = (select as { key?: string; expr?: { fn?: string; name?: string } }[])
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
    panel.viz.kind === 'scatter' ||
    panel.viz.kind === 'number' ||
    panel.viz.kind === 'gauge' ||
    panel.viz.kind === 'histogram'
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
      distinct?: boolean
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
  // An axis is left out by its key, not by its spelling: a bucketed axis is `ordered_at@day` in the
  // form and `ordered_at` in the tree, and comparing the two read the bucket back as a number.
  const measures = entries
    .filter((one) => !one.key || !keys.includes(one.key))
    .map((one) => {
      const call = one.expr?.fn
      const column = one.expr?.args?.[0]?.name
      if (call === 'count' && one.expr?.distinct && column) return `${DISTINCT_COUNT}:${column}`
      if (call === 'percentile' && column && one.key?.startsWith('p90_')) return `percentile:${column}`
      if (panel.viz.kind === 'scatter' && one.expr?.name) return `col:${one.expr.name}`
      return call && column ? `${call}:${column}` : (one.expr?.name ?? '')
    })
    .filter((one) => one !== '' && !axes.includes(one))
  return {
    mode: 'dataset',
    sql: '',
    domainId: panel.domainId,
    dataset: panel.dataset ?? '',
    measures,
    rows,
    columns,
    stack: panel.viz.stack,
    // Read back so opening a panel keeps "biggest first": it was written into the question and
    // nowhere else, and a form that did not read it dropped it on the next apply.
    order: orderOf(panel.question),
    filters: panel.filters ?? [],
    limit: typeof (panel.question as { limit?: unknown }).limit === 'number'
      ? ((panel.question as { limit: number }).limit)
      : undefined,
    rightAxis: (panel.viz.series ?? [])
      .filter((one) => one.axis === 'right')
      .map((one) => one.key),
    kind: panel.viz.kind,
    ...carried(panel),
  }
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
    // A new table starts striped: rows are easier to follow across, and a panel saved before this
    // keeps the plain rows it was drawn with.
    display: { style: { zebra: true, borders: 'grid' } },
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
  // A figure draws "as many numbers as it is given", which the table of slots writes as 0 series to
  // draw against an axis — but it still asks for them. Reading 0 as "none" built an empty question.
  if (kind === 'number') return { rows: false, columns: false, measures: true }
  const rule = SLOTS[kind]
  return { rows: rule.x, columns: rule.split, measures: rule.series !== 0 }
}

/**
 * Whether a form asks enough to be drawn. A kind that names a row needs one; a scatter needs two
 * numbers; a table needs anything at all.
 */
export function formReady(form: PanelForm): boolean {
  const asks = form.mode === 'sql' ? form.sql.trim() !== '' : Boolean(form.dataset)
  if (!asks) return false
  const numbers = form.measures.filter(Boolean).length
  if (form.kind === 'scatter') return numbers >= 2
  if (form.kind === 'table') return form.rows.some(Boolean) || numbers > 0
  const needsRow = editorSlots(form.kind).rows
  return numbers > 0 && (!needsRow || form.rows.length > 0)
}

/** The keys an answer to this form carries, in order: what the field list and the rules name. */
export function answerKeys(form: PanelForm, statementColumns: string[] = []): string[] {
  if (form.mode === 'sql') return statementColumns
  const select = (buildQuestion(form).select as { key: string }[] | undefined) ?? []
  return select.map((one) => one.key)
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
  // A histogram is the spread of one column's raw values: folding them first would leave one number
  // to cut into bins. The bins themselves are drawn from the rows, not asked for.
  if (form.kind === 'histogram') {
    const column = measureBase(measures.find(Boolean) ?? '')
    const question: Record<string, unknown> = {
      select: column ? [{ expr: { kind: 'column', name: column }, key: column }] : [],
    }
    if (form.limit) question.limit = form.limit
    return question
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
    const head = levels[0]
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
  return question
}

/**
 * How a form's answer is drawn: its slots, and the display settings its kind can use.
 *
 * A setting the kind cannot draw is left off rather than carried: a pie saved with a table's
 * stripes would bring them back as a surprise the day somebody turns it into a table again.
 */
export function figure(form: PanelForm): ChartPanel['viz'] {
  return { ...slotsOf(form), ...displayFor(form.kind, form.display) }
}

/**
 * The slots of a form's drawing. A number has no axis, so it names no keys.
 *
 * One measure needs nothing but `y`; several are several series, and the list is what says so —
 * otherwise the drawing would show the first number and quietly leave the others out.
 */
function slotsOf(form: PanelForm): ChartPanel['viz'] {
  // A scatter names two of its numbers: the first is the x, the rest are the y.
  if (form.kind === 'scatter') {
    const numbers = form.measures.filter(Boolean).map(measureKey)
    return { kind: 'scatter', x: numbers[0], y: numbers[1] }
  }
  if (form.kind === 'boxplot' || form.kind === 'gauge') {
    return { kind: form.kind }
  }
  if (form.kind === 'number') return { kind: 'number' }
  // A histogram names the column whose values it bins: the raw column, never a fold of it.
  if (form.kind === 'histogram') {
    const column = measureBase(form.measures.find(Boolean) ?? '')
    return { kind: 'histogram', series: [{ key: column, type: 'bar' }] }
  }
  // The side names the axis, the top cuts it: the first of each is what a drawing points at.
  const rawAxis = form.rows.filter(Boolean)[0]
  const rawCut = form.columns.filter(Boolean)[0]
  const rawBelow = [...form.rows.filter(Boolean).slice(1), ...form.columns.filter(Boolean).slice(1)]
  const axis = rawAxis === undefined ? undefined : dimensionKey(rawAxis)
  const cut = rawCut === undefined ? undefined : dimensionKey(rawCut)
  const below = rawBelow.map(dimensionKey)

  // Pie, diverging bar and sunburst use one measure. A sunburst also records the remaining levels.
  if (form.kind === 'pie' || form.kind === 'divergingBar') {
    return {
      kind: form.kind,
      x: axis,
      series: [{ key: measureKey(form.measures.find(Boolean) ?? ''), type: 'bar', axis: 'left' }],
    }
  }
  if (form.kind === 'sunburst') {
    return {
      kind: 'sunburst',
      x: axis,
      path: below,
      series: [{ key: measureKey(form.measures[0]), type: 'bar', axis: 'left' }],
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
      series: form.measures.filter(Boolean).map((spec) => ({
        key: measureKey(spec),
        type: form.kind === 'line' || form.kind === 'area' ? ('line' as const) : ('bar' as const),
        axis: form.rightAxis.includes(measureKey(spec)) ? ('right' as const) : ('left' as const),
      })),
    }
  }
  const side = (spec: string) =>
    form.rightAxis.includes(measureKey(spec)) ? ('right' as const) : ('left' as const)
  // A table of bare columns names no number at all, and asking it for one is what crashed the
  // editor the moment a table was allowed to have no measures.
  const first = form.measures.filter(Boolean)[0]
  const one: ChartPanel['viz'] = {
    kind: form.kind,
    x: axis,
    ...(first === undefined ? {} : { y: measureKey(first) }),
  }
  if (form.measures.length < 2) return one
  return {
    ...one,
    series: form.measures.map((spec) => ({
      key: measureKey(spec),
      type: form.kind === 'line' ? ('line' as const) : ('bar' as const),
      axis: side(spec),
    })),
  }
}
