// What a dashboard means without a screen: the address that holds its filter values, the conditions
// those values become, and the grid arithmetic a drag performs.
//
// None of this touches React or the network. A dashboard is a document, its filters are a query string,
// and a panel is a question — so all three can be written down and tested as such.

import type {
  Dashboard,
  DashboardBody,
  DashboardFilter,
  DashboardSection,
  DashboardPanel,
  DatasetDefinitionRef,
  DatasetPanelQuestion,
  DatasetQueryModel,
  DatasetQuerySelect,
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
import { offsetUnits } from '../../../chart-spec/model/compare'
import { SLOTS, parseChartSpec } from '../../../chart-spec/model/spec'
import { arrayParents, dimensionFieldOf, EXPANDED_COUNT, EXPANDED_COUNT_KEY, ROW_COUNT, ROW_COUNT_KEY,
  fieldExpression, fieldPathOf, isNestedField, isScalarField, percentileShare, weekExpression, weekShift } from '../../../chart-spec/model/field'
import { DISTINCT_COUNT, measurePercentile, percentileFn, percentileName } from '@console/components/dataset/fields/aggregations'
import type { ChartKind, ChartPanel, ChartSeries, PanelFormat } from '../../../chart-spec/model/spec'
import { calendarDay, dateValues, resolveRange, validDays } from './calendar'
import type { Localized } from '../../../chart-spec/model/text'

/** A date control shared by a group uses one calendar for the entire group.
 * Only weekly buckets of this exact field contribute to its week boundary.
 * In a mixed-calendar group a common calendar defaults to ISO Monday. */
export function groupWeekStart(panels: DashboardPanel[], section: string, field: string): string {
  const starts = new Set<string>()
  for (const panel of panels) {
    if (panel.section !== section) continue
    for (const { expr } of panel.question?.select ?? []) {
      const dimension = dimensionFieldOf(expr)
      if (dimension?.path === field && dimension.grain === 'week') starts.add(dimension.weekStart ?? '1')
    }
  }
  return starts.size === 1 ? [...starts][0] : '1'
}

export function groupCalendars(sections: DashboardSection[], panels: DashboardPanel[]) {
  const starts = new Map<string, string>()
  for (const section of sections) {
    for (const filter of section.filters ?? []) {
      if (filter.kind === 'date') starts.set(filter.id, groupWeekStart(panels, section.id, filter.slot.field))
    }
  }
  return starts
}

/** The values the address currently holds, by filter id. Empty means the filter is not narrowing. */
export type FilterValues = Record<string, string[]>

export const GRID = { columns: 12, rowHeight: 32, gap: 12 }
export const PANEL_LIMIT = 60
export const dashboardDraftQueryKey = (id: string) => ['dashboard-draft', id] as const
export const dashboardEditorParams = { editor: 'dashboardEditor', panel: 'dashboardPanel', section: 'dashboardSection', mode: 'dashboardMode' } as const

const object = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value)
const strings = (value: unknown): value is string[] =>
  Array.isArray(value) && value.every((one) => typeof one === 'string')
const integer = (value: unknown, min: number, max: number): value is number =>
  typeof value === 'number' && Number.isInteger(value) && value >= min && value <= max
const optionalString = (value: unknown) => value === undefined || typeof value === 'string'
const OPERATORS = ['eq', 'ne', 'in', 'not_in', 'gt', 'gte', 'lt', 'lte', 'contains', 'not_contains', 'like', 'not_like', 'range', 'last']
function validExpansions(value: unknown): boolean {
  return value === undefined || strings(value) && value.every((path) => path.trim() !== '') && new Set(value).size === value.length
}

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

function validDefinitionRef(value: unknown): value is DatasetDefinitionRef {
  return object(value) && typeof value.name === 'string' && /^[a-z_][a-z0-9_]{0,63}$/.test(value.name) &&
    (value.version === undefined || integer(value.version, 1, Number.MAX_SAFE_INTEGER))
}

function validDefinitionFilters(value: unknown): boolean {
  return value === undefined || (Array.isArray(value) && value.every(validDefinitionRef))
}

function validExpr(value: unknown, depth = 0): boolean {
  if (!object(value) || depth > 24 || value.from !== undefined || value.query !== undefined) return false
  if (value.kind === 'definition') return depth === 0 && validDefinitionRef(value)
  if (value.kind === 'column') return typeof value.name === 'string' && value.name.trim() !== '' &&
    optionalString(value.grain) && optionalString(value.zone)
  if (value.kind === 'field') return typeof value.field === 'string' && value.field.trim() !== '' &&
    Array.isArray(value.args) && value.args.length === 1 && object(value.args[0]) &&
    ['column', 'field', 'index'].includes(String(value.args[0].kind)) && validExpr(value.args[0], depth + 1)
  if (value.kind === 'index') return Array.isArray(value.args) && value.args.length === 2 &&
    object(value.args[0]) && ['column', 'field', 'index'].includes(String(value.args[0].kind)) && validExpr(value.args[0], depth + 1) &&
    object(value.args[1]) && value.args[1].kind === 'literal' && typeof value.args[1].type === 'string' &&
    isScalarField(value.args[1].type) && validExpr(value.args[1], depth + 1)
  if (value.kind === 'literal') return typeof value.type === 'string' && (value.type === 'text' && value.value === undefined || typeof value.value === 'string')
  if (value.kind === 'call') return typeof value.fn === 'string' && value.fn !== '' &&
    (value.distinct === undefined || typeof value.distinct === 'boolean') &&
    Array.isArray(value.args) && value.args.every((one) => validExpr(one, depth + 1))
  return false
}

function validQuestion(value: unknown): boolean {
  if (!object(value) || !Array.isArray(value.select) || value.select.length === 0 ||
      !validDefinitionFilters(value.definitionFilters) || !validExpansions(value.expandArrays)) return false
  const keys = new Set<string>()
  for (const one of value.select) {
    if (!object(one) || typeof one.key !== 'string' || !one.key || keys.has(one.key) || !validExpr(one.expr)) return false
    keys.add(one.key)
  }
  if (value.group !== undefined && (!Array.isArray(value.group) || !value.group.every((one) => integer(one, 1, keys.size)))) return false
  if (value.order !== undefined && (!Array.isArray(value.order) || !value.order.every((one) => object(one) && validExpr(one.expr) && (one.desc === undefined || typeof one.desc === 'boolean')))) return false
  if (value.limit !== undefined && !integer(value.limit, 1, 1_000_000)) return false
  // The current panel compiler supports only a single dataset; unknown SQL ASTs must not enter the renderer as editable questions.
  return value.joins === undefined && value.from === undefined && value.with === undefined && value.unionAll === undefined && value.where === undefined && value.having === undefined
}

function validCompare(value: unknown): boolean {
  if (value === undefined) return true
  if (!object(value) || typeof value.timeField !== 'string' || !optionalString(value.grain) ||
    !strings(value.kinds) || !value.kinds.every((kind) => kind === 'yoy' || kind === 'previous') ||
    new Set(value.kinds).size !== value.kinds.length || !Array.isArray(value.metrics) ||
    !value.metrics.every((one) => object(one) && typeof one.key === 'string' && one.key &&
      (one.good === undefined || ['up', 'down', 'neutral'].includes(String(one.good))))) return false
  const { offset, decimals, display, showLines } = value
  return (decimals === undefined || integer(decimals, 0, 4)) && (showLines === undefined || typeof showLines === 'boolean') &&
    (display === undefined || typeof display === 'string' && ['auto', 'relative', 'difference', 'baseline'].includes(display)) &&
    (offset === undefined || object(offset) && integer(offset.count, 1, 100) &&
      typeof offset.unit === 'string' && ['day', 'week', 'month', 'quarter', 'year'].includes(offset.unit))
}

function validViz(raw: unknown): boolean {
  if (!object(raw)) return false
  const value: Record<string, unknown> = { ...raw, kind: raw.kind ?? raw.type }
  if (typeof value.kind !== 'string' || !Object.hasOwn(SLOTS, value.kind)) return false
  if (!validCompare(value.compare)) return false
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
    typeof value.op === 'string' && (value.op === 'has_element' || (value.op === 'weekday' && validDays(value.values)) || OPERATORS.includes(value.op)) &&
    value.op !== 'like' && value.op !== 'not_like' && strings(value.values)
}

function validFilter(value: unknown): value is DashboardFilter {
  if (!object(value) || typeof value.id !== 'string' || !/^[a-z0-9]{4,16}$/.test(value.id) ||
    !object(value.slot) || typeof value.slot.field !== 'string' || !value.slot.field.trim() ||
    !['date', 'text', 'enum', 'number'].includes(String(value.kind))) return false
  const operators = {
    date: ['range'],
    enum: ['in', 'not_in', 'eq'],
    text: ['contains', 'eq', 'ne', 'in', 'not_in'],
    number: ['eq', 'ne', 'gt', 'gte', 'lt', 'lte'],
  }[value.kind as DashboardFilter['kind']]
  if (value.op !== undefined && !operators.includes(String(value.op))) return false
  if (value.default != null && typeof value.default !== 'string' && !strings(value.default)) return false
  if (value.weekdays !== undefined && (value.kind !== 'date' || !validDays(value.weekdays))) return false
  if (value.muted !== undefined) return false
  // A filter's name is written once per language when the author gave it more than one; either
  // shape is a name. Passing the object into a chart title is what rejected half the boards.
  if (value.name !== undefined && value.name !== null && typeof value.name !== 'string' &&
    !(object(value.name) && Object.values(value.name).every((one) => typeof one === 'string'))) return false
  return parseChartSpec(JSON.stringify({ sql: 'SELECT 1', title: typeof value.name === 'string' ? value.name : undefined })).ok
}

/** All external JSON entry points validate the complete shape before entering drafts or React rendering. */
type ExternalDashboardBody = Omit<DashboardBody, 'grid'> & Partial<Pick<DashboardBody, 'grid'>>

export function isDashboardBody(value: unknown): value is ExternalDashboardBody {
  if (!object(value) || !Array.isArray(value.panels) || value.panels.length > PANEL_LIMIT) return false
  const grid = value.grid
  if (grid !== undefined && (!object(grid) || !integer(grid.columns, 1, 12) || !integer(grid.rowHeight, 16, 120) || !integer(grid.gap, 0, 48))) return false
  const columns = object(grid) && typeof grid.columns === 'number' ? grid.columns : GRID.columns
  const sectionIds = new Set<string>()
  const filterIds = new Set<string>()
  if (value.sections !== undefined) {
    if (!Array.isArray(value.sections) || value.sections.length > 20) return false
    for (const one of value.sections) {
      if (!object(one) || typeof one.id !== 'string' || !/^[A-Za-z0-9_-]{1,32}$/.test(one.id) ||
        !validDefinitionFilters(one.definitionFilters) || (Array.isArray(one.definitionFilters) &&
          new Set(one.definitionFilters.map((ref) => ref.name)).size !== one.definitionFilters.length) ||
        sectionIds.has(one.id) || typeof one.dataset !== 'string' || !one.dataset.trim() || typeof one.title !== 'string' || one.title.trim() === '' ||
        [...one.title].length > 120 || (one.collapsed !== undefined && typeof one.collapsed !== 'boolean') ||
        (one.y !== undefined && !integer(one.y, 0, 400))) return false
      if (one.filters !== undefined) {
        if (!Array.isArray(one.filters) || one.filters.length > 12) return false
        for (const filter of one.filters) {
          if (!validFilter(filter) || filterIds.has(filter.id)) return false
          filterIds.add(filter.id)
        }
      }
      sectionIds.add(one.id)
    }
  }
  const panelIds = new Set<string>()
  const placed = new Map<string, DashboardPanel[]>()
  for (const one of value.panels) {
    if (!object(one) || typeof one.id !== 'string' || !/^[A-Za-z0-9_-]{1,32}$/.test(one.id) || panelIds.has(one.id) ||
      !integer(one.x, 0, columns - 1) || !integer(one.y, 0, 400) || !integer(one.w, 1, columns) ||
      !integer(one.h, 1, 40) || one.x + one.w > columns || !validViz(one.viz) || !validMetadata(one)) return false
    if (one.sql !== undefined || one.as !== undefined || one.domainId !== undefined) return false
    const viz = one.viz as { kind?: string; type?: string }
    const textPanel = (viz.kind ?? viz.type) === 'text'
    if (one.section !== undefined && (typeof one.section !== 'string' || !sectionIds.has(one.section))) return false
    if (one.prometheus !== undefined) {
      const source = one.prometheus
      if (!['line', 'bar', 'area', 'table'].includes(String(viz.kind ?? viz.type)) || one.section !== undefined || one.dataset !== undefined ||
        one.question !== undefined || one.timezone !== undefined || one.filters !== undefined ||
        !object(source) || typeof source.connectionId !== 'string' ||
        !/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(source.connectionId) ||
        !integer(source.rangeSeconds, 60, 31 * 86400) ||
        (source.stepSeconds !== undefined && !integer(source.stepSeconds, 0, 31 * 86400)) ||
        (source.mode !== undefined && source.mode !== 'range' && source.mode !== 'instant') ||
        (source.mode === 'instant' && (viz.kind ?? viz.type) !== 'table')) return false
      const queries = source.queries ?? [{ id: 'A', expression: source.expression }]
      if (source.queries !== undefined && source.expression !== undefined ||
        !Array.isArray(queries) || queries.length < 1 || queries.length > 16) return false
      const ids = new Set<string>()
      for (const query of queries) {
        if (!object(query) || typeof query.id !== 'string' || !/^[A-Z]$/.test(query.id) ||
          ids.has(query.id) || typeof query.expression !== 'string' || !query.expression.trim() ||
          new TextEncoder().encode(query.expression).length > 16384 ||
          (query.legend !== undefined && (typeof query.legend !== 'string' || new TextEncoder().encode(query.legend).length > 256))) return false
        ids.add(query.id)
      }
    } else if (textPanel || one.section !== undefined) {
      if (one.dataset !== undefined || one.timezone !== undefined || (textPanel && one.filters !== undefined)) return false
    } else if (typeof one.dataset !== 'string' || !one.dataset.trim()) return false
    if (one.prometheus === undefined && (textPanel ? one.question !== undefined : !validQuestion(one.question))) return false
    if (one.filters !== undefined && (!Array.isArray(one.filters) || !one.filters.every(validPanelFilter))) return false
    const scope = typeof one.section === 'string' ? one.section : ''
    const neighbours = placed.get(scope) ?? []
    const panel = one as unknown as DashboardPanel
    if (neighbours.some((other) => overlaps(other, panel))) return false
    neighbours.push(panel)
    placed.set(scope, neighbours)
    panelIds.add(one.id)
  }
  if (value.filters !== undefined || value.filterRows !== undefined || value.links !== undefined) return false
  return JSON.stringify(value).length <= 256 * 1024
}

export function parseDashboardBody(value: unknown): DashboardBody {
  if (!isDashboardBody(value)) throw new Error('Invalid dashboard body. Check panels, panel groups, filters and grid settings.')
  return { ...value, grid: value.grid ?? GRID, panels: value.panels.map((panel) => {
    const viz = panel.viz as ChartPanel['viz'] & { type?: ChartKind }
    return { ...panel, viz: { ...viz, kind: viz.kind ?? viz.type! } }
  }) }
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
  return object(value) && value.mode === undefined && typeof value.dataset === 'string' && strings(value.rows) && strings(value.columns) && strings(value.measures) &&
    strings(value.rightAxis) && typeof value.kind === 'string' && Object.hasOwn(SLOTS, value.kind) &&
    object(value.display) && validCompare(value.display.compare) &&
    (value.seriesTypes === undefined || object(value.seriesTypes) && Object.values(value.seriesTypes).every((type) => type === 'bar' || type === 'line')) &&
    (typeof value.title === 'string' || object(value.title) && Object.values(value.title).every((title) => typeof title === 'string')) &&
    typeof value.timezone === 'string' && Array.isArray(value.filters) &&
    value.filters.every(validPanelFilter) && validDefinitionFilters(value.definitionFilters) && validExpansions(value.expandArrays) && validFormat(value.format) &&
    (value.stack === undefined || ['grouped', 'stacked', 'percent'].includes(String(value.stack))) &&
    (value.order === undefined || object(value.order) && typeof value.order.by === 'string' && typeof value.order.desc === 'boolean') &&
    (value.limit === undefined || integer(value.limit, 1, 1_000_000)) &&
    (value.weekStarts === undefined || object(value.weekStarts) &&
      Object.values(value.weekStarts).every((day) => typeof day === 'string' && /^[1-7]$/.test(day))) &&
    [value.dimensionAliases, value.measureAliases].every((aliases) => aliases === undefined || object(aliases) &&
      Object.values(aliases).every((alias) => typeof alias === 'string' && alias.trim().length > 0))
}

// A reader selection belongs to the field and operation that interpret it.
// A new default previews the new value. Removing a default only changes how
// the board will open; the current reader may still be using that value.
export function filterChanges(before: DashboardSection[] = [], after: DashboardSection[] = []) {
  if (before === after) return []
  const signatures = (sections: DashboardSection[]) => new Map(sections.flatMap((section) =>
    (section.filters ?? []).map((filter) => [filter.id, {
      binding: JSON.stringify([section.dataset, filter.slot.field, filter.kind, filter.op ?? defaultFilterOps[filter.kind]]),
      preset: filter.default || filter.weekdays?.length ? JSON.stringify([filter.default, filter.weekdays]) : undefined,
    }] as const)))
  const from = signatures(before)
  const to = signatures(after)
  return [...new Set([...from.keys(), ...to.keys()])].flatMap((id) => {
    const old = from.get(id)
    const next = to.get(id)
    const rebound = old?.binding !== next?.binding
    if (!rebound && old?.preset === next?.preset) return []
    return [{ id, existed: Boolean(old), reset: rebound || next?.preset !== undefined }]
  })
}

const defaultFilterOps = { date: 'range', text: 'contains', number: 'eq', enum: 'in' } as const

export const weekdayKey = (id: string) => filterKey(id) + '.days'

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
      const selectedDays = params.getAll(weekdayKey(filter.id))
      values[filter.id] = dateValues([from, to], selectedDays)
      continue
    }
    const kept = raw.filter((one) => one !== '')
    values[filter.id] = kept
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
      if (filter.default || filter.weekdays?.length) params.set(filterKey(filter.id), '')
      continue
    }
    if (filter.kind === 'date') {
      params.set(filterKey(filter.id), `${held[0] ?? ''}..${held[1] ?? ''}`)
      for (const weekday of held.slice(2)) params.append(weekdayKey(filter.id), weekday)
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
export function defaultsOf(filters: DashboardFilter[], now = new Date(), weekStarts?: ReadonlyMap<string, string>): FilterValues {
  const values: FilterValues = {}
  for (const filter of filters) {
    if (filter.kind === 'date') {
      const range = dateValues(resolveRange(filter.default, now, weekStarts?.get(filter.id)), filter.weekdays)
      if (range.length) values[filter.id] = range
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

/**
 * The bound after a last day: the day after it, when it is a day. A moment with a time of day is
 * already a bound and is left as it is.
 */
export function dayAfter(value: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value.trim())
  if (!match) return value
  return calendarDay(new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]) + 1))
}

export function datasetOf(panel: DashboardPanel, sections: DashboardSection[]): string {
  if (panel.viz.kind === 'text') return ''
  return panel.section ? sections.find((one) => one.id === panel.section)?.dataset ?? '' : panel.dataset ?? ''
}

/** Resolves the current values of group filters. Fixed panel filters travel with the panel query. */
export function groupConditions(filters: DashboardFilter[], values: FilterValues): QueryFilter[] {
  const out: QueryFilter[] = []
  for (const filter of filters) {
    const field = filter.slot.field.trim()
    if (!field) continue
    const held = values[filter.id]
    if (!held) continue

    if (filter.kind === 'date') {
      const [from, to] = held
      // Half-open: the day after the last day is the boundary, so a day's worth of rows is counted
      // once rather than at whichever end the engine rounds — and the last day picked is in it.
      if (from) out.push({ field, op: 'gte', values: [from] })
      if (to) {
        const after = dayAfter(to)
        out.push({ field, op: after === to ? 'lte' : 'lt', values: [after] })
      }
      if (validDays(held.slice(2))) out.push({ field, op: 'weekday', values: held.slice(2) })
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

/** Inherited conditions only enter the effective question, never the saved panel. */
export function effectiveConditions(group?: DatasetDefinitionRef[], local?: DatasetDefinitionRef[]) {
  return [...new Set([...(group ?? []), ...(local ?? [])].map((ref) => ref.name))]
}

/** One panel as a drawing reads it: what it asks, and how it is drawn. */
export function asChartPanel(panel: DashboardPanel, dataset = panel.dataset ?? '', group?: DatasetDefinitionRef[]): ChartPanel {
  const question = panel.question && group?.length
    ? { ...panel.question, definitionFilters: effectiveConditions(group, panel.question.definitionFilters).map((name) => ({ name })) }
    : panel.question
  return {
    ...(dataset ? { dataset, question } : {}),
    viz: panel.viz,
    // A card drawn outside a dashboard header — the editor preview — still carries the name; a
    // dashboard card is `bare` and never draws it, so the header's word is not repeated.
    ...(panel.title ? { title: panel.title } : {}),
    labels: panel.labels,
    // How the panel writes its numbers down travels with it: it is the panel's own decision, not
    // something the card can infer from the answer.
    format: panel.format,
    defaultLocale: panel.defaultLocale,
    ...(panel.timezone ? { timezone: panel.timezone } : {}),
  }
}

/**
 * The address a board should be at: what it already says, plus every default it does not say yet,
 * written out as values. A link copied from that address is the same period for whoever opens it —
 * a rule that was left in the board would mean a different week to somebody who opens it next week.
 * Returns null when the address already says everything.
 */
export function addressWithDefaults(
  params: URLSearchParams,
  filters: DashboardFilter[],
  defaults: FilterValues = defaultsOf(filters),
): URLSearchParams | null {
  const said = readFilters(params, filters)
  const missing = Object.keys(defaults).filter((id) => !(id in said))
  if (missing.length === 0) return null
  const next = writeFilters({ ...defaults, ...said }, filters)
  // Keys the board does not own are kept: something else on the page may be reading them.
  for (const [key, value] of params) {
    if (!key.startsWith('f.')) next.append(key, value)
  }
  return next
}

export function overlaps(a: DashboardPanel, b: Pick<DashboardPanel, 'x' | 'y' | 'w' | 'h'>): boolean {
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

export function firstRow(panels: DashboardPanel[]): number {
  return panels.length ? Math.min(...panels.map((panel) => panel.y)) : 0
}

/** Keep horizontal placement and reading order. Each column holds the bottom of the last
 *  panel occupying it. A spanning panel stops as soon as any of its columns is blocked.
 *  The first row can determine a group's order on an existing board. Capture it before
 *  removing or moving a panel, even when the top panel is the one being removed. */
export function compactPanels(panels: DashboardPanel[], section?: string, change?: { moved?: DashboardPanel; removed?: string; start?: number }): DashboardPanel[] {
  const { moved, removed } = change ?? {}
  const original = moved && panels.find((panel) => panel.id === moved.id)
  const movingDown = original && moved && moved.y > original.y
  const members = panels.filter((panel) => (panel.section ?? '') === (section ?? ''))
  const start = change?.start ?? firstRow(members)
  if (removed) {
    const at = members.findIndex((panel) => panel.id === removed)
    if (at < 0) return panels
    members.splice(at, 1)
  }
  if (moved) {
    const at = members.findIndex((panel) => panel.id === moved.id)
    if (at < 0) members.push(moved)
    else members[at] = moved
  }
  members.sort((a, b) => {
    if (a.y !== b.y) return a.y - b.y
    // Dropping on the next row should let it move up. Resizing in place takes precedence.
    if (a === moved) return movingDown ? 1 : -1
    if (b === moved) return movingDown ? -1 : 1
    return a.x - b.x
  })
  const bottom: number[] = []
  const placed = new Map<string, DashboardPanel>()
  for (const panel of members) {
    let y = start
    for (let x = panel.x; x < panel.x + panel.w; x++) y = Math.max(y, bottom[x] ?? 0)
    for (let x = panel.x; x < panel.x + panel.w; x++) bottom[x] = y + panel.h
    placed.set(panel.id, panel.y === y ? panel : { ...panel, y })
  }
  const order = removed ? panels.filter((panel) => panel.id !== removed) : moved && !original ? [...panels, moved] : panels
  return order.map((panel) => placed.get(panel.id) ?? panel)
}

export function settle(panels: DashboardPanel[], moved: DashboardPanel, columns = GRID.columns) {
  return compactPanels(panels, moved.section, { moved: clampPlacement(moved, columns) })
}

export function canJoinGroup(panel: DashboardPanel, dataset: string) {
  return Boolean(dataset && !panel.section && !panel.prometheus && !panel.timezone &&
    (panel.viz.kind === 'text' || panel.dataset === dataset))
}

/** A single undoable move. Preserve horizontal placement and compact just the two grids. */
export function addGroupMembers(panels: DashboardPanel[], section: DashboardSection, ids: string[]) {
  const incoming = panels.filter((panel) => ids.includes(panel.id) && canJoinGroup(panel, section.dataset))
  if (incoming.length === 0) return panels
  const start = firstRow(panels.filter((one) => !one.section))
  const existing = panels.filter((one) => one.section === section.id)
  const offset = nextRow(existing) - firstRow(incoming)
  const moved = panels.map((one) => incoming.includes(one) ?
    { ...one, section: section.id, dataset: undefined, y: one.y + offset } : one)
  return compactPanels(compactPanels(moved, undefined, { start }), section.id)
}

/** Place a new panel in the first available space in its grid. */
export function panelPosition(panels: DashboardPanel[], width: number, height: number, columns: number) {
  const w = Math.min(width, columns)
  const end = nextRow(panels)
  for (let y = firstRow(panels); y < end; y++) {
    for (let x = 0; x + w <= columns; x++) {
      if (!panels.some((panel) => overlaps(panel, { x, y, w, h: height }))) return { x, y, w, h: height }
    }
  }
  return { x: 0, y: end, w, h: height }
}

export function nextRow(panels: DashboardPanel[]): number {
  return panels.reduce((low, one) => Math.max(low, one.y + one.h), 0)
}

// ── The form behind a panel ──────────────────────────────────────────────────────────────────
//
// A panel stores a question and not a recipe: the question is what gets asked, and a second copy of
// the same decision is a second thing to keep in step. So opening a panel for editing reads the
// question back. It is best effort on purpose — a panel a model wrote may ask something this form
// cannot say, and the form then opens on the part it could read rather than refusing to open.

export { DISTINCT_COUNT }

/**
 * A number, as a slot holds it: a measure the dataset declares (`revenue`), or an aggregate over a
 * column written `sum:quantity`.
 *
 * The second is what makes a dimension that may be added up usable as a number without the dataset
 * having declared a measure for it — and it is the only spelling that survives a round trip through
 * a select key, because a key is a plain name and `sum(quantity)` is not.
 */
function definitionKey(name: string): string {
  const key = `definition_${name}`
  // Use a stable short alias for long references so it fits even on PostgreSQL.
  if (key.length <= 63) return key
  return `definition_${fieldHash(key)}`
}

function definitionMeasure(name: string, key?: string): string {
  return key && key !== definitionKey(name) ? `definition:${name}:${key}` : `definition:${name}`
}

function definitionSelection(spec: string): { name: string; key: string } | undefined {
  const choice = /^definition:([a-z_][a-z0-9_]{0,63})(?::(.+))?$/.exec(spec)
  if (choice) return { name: choice[1], key: choice[2] ?? definitionKey(choice[1]) }
}

export function definitionMeasureName(spec: string): string | undefined {
  return definitionSelection(spec)?.name
}

export function newDefinitionMeasure(name: string, occupied: Set<string>): string {
  const preferred = definitionKey(name)
  if (!occupied.has(preferred)) return definitionMeasure(name)
  for (let suffix = 0; ; suffix++) {
    const key = `definition_${fieldHash(`${name}:${suffix}`)}`
    if (!occupied.has(key)) return definitionMeasure(name, key)
  }
}

function fieldHash(key: string): string {
  let hash = 14695981039346656037n
  for (const character of key) {
    hash = BigInt.asUintN(64, (hash ^ BigInt(character.codePointAt(0)!)) * 1099511628211n)
  }
  return hash.toString(36)
}

function columnKey(path: string): string {
  if (!isNestedField(path)) return path
  return `field_${fieldHash(path)}`
}

function aggregateFn(expr: DatasetQueryModel) {
  if (expr.fn === 'count' && expr.distinct) return DISTINCT_COUNT
  const share = percentileShare(expr)
  return share ? percentileFn(share) : expr.fn
}

export function measureExpr(spec: string): { expr: DatasetQueryModel; key: string } {
  if (spec === ROW_COUNT || spec === EXPANDED_COUNT) {
    return { expr: { kind: 'call', fn: 'count', args: [] }, key: spec === ROW_COUNT ? ROW_COUNT_KEY : EXPANDED_COUNT_KEY }
  }
  const reference = definitionSelection(spec)
  if (reference) {
    return { expr: { kind: 'definition', name: reference.name }, key: reference.key }
  }
  const at = spec.indexOf(':')
  const name = at <= 0 ? spec : spec.slice(at + 1)
  const fn = at <= 0 ? '' : spec.slice(0, at)
  const target = fieldExpression(name)
  const key = columnKey(name)
  if (!fn) return { expr: target, key }
  // `col:` is the column itself, unfolded: a scatter point and a box's quartiles are read from raw
  // values, and aggregating them first would leave one number instead of a distribution.
  if (fn === 'col') return { expr: target, key }
  if (fn === DISTINCT_COUNT) {
    return { expr: { kind: 'call', fn: 'count', distinct: true, args: [target] }, key: `count_distinct_${key}` }
  }
  const share = measurePercentile(fn)
  if (share) {
    return {
      expr: { kind: 'call', fn: 'percentile', args: [target, { kind: 'literal', type: 'number', value: share }] },
      key: `${percentileName(share).toLowerCase().replace('.', '_')}_${key}`,
    }
  }
  return { expr: { kind: 'call', fn, args: [target] }, key: `${fn}_${key}` }
}

export function measureBase(spec: string): string {
  const definition = definitionMeasureName(spec)
  if (definition) return definition
  const at = spec.indexOf(':')
  return at < 0 ? spec : spec.slice(at + 1)
}

/** The aggregate a slot applies, or empty for a measure used as it was declared. */
export function measureFn(spec: string): string {
  if (definitionMeasureName(spec)) return ''
  const at = spec.indexOf(':')
  return at < 0 ? '' : spec.slice(0, at)
}

export function supportsElementGrain(spec: string): boolean {
  return !spec || spec === EXPANDED_COUNT || measureFn(spec) === DISTINCT_COUNT || measureFn(spec) === 'col' ||
    arrayParents(measureBase(spec)).length > 0
}

export function arrayGrainChange(form: PanelForm, path: string) {
  const previous = form.expandArrays ?? []
  const removing = previous.includes(path)
  const depends = (field: string) => arrayParents(field.split('@')[0]).includes(path)
  const expanded = removing ? previous.filter((one) => one !== path && !depends(one)) : [...previous, path]
  const removeMeasure = (spec: string) => removing
    ? depends(measureBase(spec)) || spec === EXPANDED_COUNT && expanded.length === 0
    : !supportsElementGrain(spec)
  const removed = form.measures.filter(removeMeasure)
  const rows = form.rows.filter((one) => !removing || !depends(one))
  const columns = form.columns.filter((one) => !removing || !depends(one))
  const filters = form.filters.filter((one) => !removing || !depends(one.field))
  const multiplies = !removing && previous.some((one) => !depends(one) && !arrayParents(path).includes(one))
  return {
    removing, multiplies, removed,
    dropsSelections: Boolean(removed.length || rows.length !== form.rows.length || columns.length !== form.columns.length || filters.length !== form.filters.length),
    next: {
      ...withMeasures(form, form.measures.filter((one) => !removeMeasure(one))),
      expandArrays: expanded.length ? expanded : undefined,
      rows, columns, filters,
    },
  }
}

export function measureKey(spec: string, aliases?: PanelForm['measureAliases']): string {
  return (aliases && Object.hasOwn(aliases, spec) ? aliases[spec] : undefined) ?? measureExpr(spec).key
}

/** A generated column such as avg_amount can also be a published measure. Preserve existing keys
 * (including their labels and formatting), assigning an alias only to the newly added field. */
export function distinctSlotKeys(form: PanelForm, previous?: PanelForm): PanelForm {
  const existingDimensions = new Set(previous ? levelsOf(previous) : [])
  const existingMeasures = new Set(previous?.measures)
  const dimensions = levelsOf(form)
  const measures = form.measures.filter(Boolean)
  const taken = new Set<string>()
  let { dimensionAliases, measureAliases } = form
  const reserve = (key: string) => {
    let unique = key
    for (let n = 2; taken.has(unique); n++) unique = `${key.slice(0, 55)}_${n}`
    taken.add(unique)
    return unique
  }
  for (const existing of [true, false]) {
    for (const spec of dimensions) {
      if (existingDimensions.has(spec) !== existing) continue
      const key = dimensionKey(spec, dimensionAliases)
      const unique = reserve(key)
      if (key !== unique) dimensionAliases = { ...dimensionAliases, [spec]: unique }
    }
    for (const spec of measures) {
      if (existingMeasures.has(spec) !== existing) continue
      const key = measureKey(spec, measureAliases)
      const unique = reserve(key)
      if (key !== unique) measureAliases = { ...measureAliases, [spec]: unique }
    }
  }
  const weekStarts = Object.fromEntries(Object.entries(form.weekStarts ?? {}).filter(([path]) => dimensions.includes(path + '@week')))
  let display = form.display
  const { compare } = display
  if (compare?.offset) {
    const grain = dimensions.find((spec) => spec.split('@')[0] === compare.timeField)?.split('@')[1]
    if (!offsetUnits(grain).includes(compare.offset.unit)) display = { ...display, compare: { ...compare, offset: undefined } }
  }
  return { ...form, display, dimensionAliases, measureAliases, weekStarts: Object.keys(weekStarts).length ? weekStarts : undefined }
}

/** Change a field's aggregation in place. The sort uses the spec, presentation uses the answer key. */
export function changeAggregation(form: PanelForm, spec: string, fn: string): PanelForm {
  const next = `${fn}:${measureBase(spec)}`
  if (!form.measures.includes(spec) || form.measures.includes(next)) return form
  const from = measureKey(spec, form.measureAliases)
  let aliases = form.measureAliases
  if (aliases && Object.hasOwn(aliases, spec)) {
    aliases = { ...aliases, [next]: from }
    delete aliases[spec]
  }
  const changed = distinctSlotKeys({ ...form, measureAliases: aliases,
    measures: form.measures.map((value) => value === spec ? next : value) }, form)
  const to = measureKey(next, changed.measureAliases)
  const rename = (key: string) => key === from ? to : key
  const moved = <T>(values?: Record<string, T>) => {
    if (!values || !Object.hasOwn(values, from) || from === to) return values
    const copy = { ...values, [to]: values[from] }
    delete copy[from]
    return copy
  }
  const { display } = form
  return {
    ...changed,
    order: form.order?.by === spec ? { ...form.order, by: next } : form.order,
    rightAxis: form.rightAxis.map(rename),
    seriesTypes: moved(form.seriesTypes),
    labels: moved(form.labels),
    display: {
      ...display,
      fields: moved(display.fields),
      conditional: display.conditional?.map((rule) => ({ ...rule, field: rename(rule.field) })),
      totals: display.totals && { ...display.totals, columns: display.totals.columns?.map(rename), shares: display.totals.shares?.map(rename) },
      compare: display.compare && { ...display.compare, metrics: display.compare.metrics.map((metric) => ({ ...metric, key: rename(metric.key) })) },
    },
  }
}

/** Removing the sort measure also retires its Top N. Never apply its limit to an unrelated field. */
export function withMeasures(form: PanelForm, measures: string[]): PanelForm {
  const changed = distinctSlotKeys({ ...form, measures }, form)
  const keys = new Set(measures.filter(Boolean).map((spec) => measureKey(spec, changed.measureAliases)))
  const retired = new Set(form.measures.filter(Boolean).map((one) => measureKey(one, form.measureAliases)).filter((key) => !keys.has(key)))
  const kept = (key: string) => !retired.has(key)
  const remaining = <T>(record?: Record<string, T>) => {
    if (!record || !retired.size) return record
    const entries = Object.entries(record).filter(([key]) => kept(key))
    return entries.length ? Object.fromEntries(entries) : undefined
  }
  const { display } = form
  const { compare, totals } = display
  const metrics = compare?.metrics.filter(({ key }) => kept(key))
  const columns = totals?.columns?.filter(kept)
  return {
    ...changed,
    ...(form.order?.by && !measures.includes(form.order.by) ? { order: undefined, limit: undefined } : {}),
    rightAxis: keys.size > 1 ? form.rightAxis.filter((key) => keys.has(key)) : [],
    seriesTypes: keys.size > 1 ? remaining(form.seriesTypes) : undefined,
    labels: remaining(form.labels),
    display: !retired.size ? display : {
      ...display, fields: remaining(display.fields),
      conditional: display.conditional?.filter((rule) => kept(rule.field)),
      totals: totals && columns?.length !== 0 ? { ...totals, columns, shares: totals.shares?.filter(kept) } : undefined,
      compare: compare && metrics?.length ? { ...compare, metrics } : undefined,
    },
  }
}

/** Every level a question groups by, side first: what the rows name, then what the columns name. */
export function levelsOf(form: PanelForm): string[] {
  return [...form.rows, ...form.columns].filter(Boolean)
}

/** The alias a dimension is written under: `ordered_at@month` is one name with a grain in it. */
export function dimensionKey(spec: string, aliases?: PanelForm['dimensionAliases']): string {
  return (aliases && Object.hasOwn(aliases, spec) ? aliases[spec] : undefined) ??
    (isNestedField(spec) ? columnKey(spec) : spec.replace('@', '_'))
}

function dimensionExpression(spec: string, form: PanelForm): DatasetQueryModel {
  const [path, grain] = spec.split('@')
  const value = fieldExpression(path)
  if (!grain) return value
  const shift = grain === 'week' ? weekShift(form.weekStarts?.[path]) : 0
  // The inner day reads the field in its declared format and panel zone before shifting.
  const unit = shift ? 'day' : grain
  const bucket: DatasetQueryModel = value.kind === 'column' ? { ...value, grain: unit }
    : { kind: 'call', fn: 'date_trunc', args: [{ kind: 'literal', type: 'text', value: unit }, value] }
  if (!shift) return bucket
  if (form.timezone) bucket.zone = form.timezone
  return weekExpression(bucket, shift)
}

/** The editable fields of a dashboard panel, including its query and display settings. */
export interface PanelForm {
  dataset: string
  expandArrays?: string[]
  dimensionAliases?: Record<string, string>
  /** ISO day number by field path. Missing values follow the dataset's Monday week. */
  weekStarts?: Record<string, string>
  measureAliases?: Record<string, string>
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
  definitionFilters?: DatasetDefinitionRef[]
  /** How many rows the answer may hold, when the panel asked for a bound. */
  limit?: number
  /** The numbers read against the right-hand axis. Carried so an edit does not move them. */
  rightAxis: string[]
  /** Per-answer-key overrides for a combination chart, independent of series order. */
  seriesTypes?: Record<string, ChartSeries['type']>
  kind: ChartKind
  title: Localized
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
  if (slots.compare && display.compare && display.compare.timeField && display.compare.kinds.length > 0 && display.compare.metrics.length > 0) {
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
function orderOf(question: DatasetPanelQuestion | undefined): PanelForm['order'] {
  const order = question?.order?.[0]
  if (!order) return undefined
  const expr = order.expr
  if (expr.kind === 'call' && expr.fn === 'count' && !expr.args?.length) {
    return { by: question?.expandArrays?.length ? EXPANDED_COUNT : ROW_COUNT, desc: Boolean(order.desc) }
  }
  const select = question?.select ?? []
  const group = question?.group ?? []
  const groupedNames = new Set(group.map((at) => dimensionFieldOf(select[at - 1]?.expr)?.path).filter(Boolean))
  if (expr.kind === 'definition' && validDefinitionRef(expr)) {
    const matches = select.filter((one) => one.expr.kind === 'definition' && one.expr.name === expr.name)
    const metric = matches.find((one) => one.expr.version === expr.version) ?? matches[0]
    return { by: definitionMeasure(expr.name, metric?.key), desc: Boolean(order.desc) }
  }
  const dimension = dimensionFieldOf(expr)
  if (dimension && groupedNames.has(dimension.path)) return { by: '', desc: Boolean(order.desc) }
  if (expr.kind === 'call' && expr.fn) {
    const column = fieldPathOf(expr.args?.[0])
    if (!column) return { by: '', desc: Boolean(order.desc) }
    return { by: `${aggregateFn(expr)}:${column}`, desc: Boolean(order.desc) }
  }
  // A column that is not one of the levels is a declared measure ordered by name.
  if (expr.kind === 'column' && expr.name && !groupedNames.has(expr.name)) {
    return { by: expr.name, desc: Boolean(order.desc) }
  }
  return { by: '', desc: Boolean(order.desc) }
}

/** What every form carries over from the stored panel, whichever way it asks. */
function carried(panel: DashboardPanel) {
  return {
    title: panel.title ?? '',
    timezone: panel.timezone ?? '',
    format: panel.format,
    labels: panel.labels,
    defaultLocale: panel.defaultLocale,
    display: displayOf(panel.viz),
  }
}

export function readPanelForm(panel: DashboardPanel): PanelForm {
  const select = panel.question?.select ?? []
  // A drawing names its axis; a table names nothing, and its rows are the selections that do not
  // aggregate. Reading only `viz.x` left a table with no rows at all, which made the editor think
  // the panel was incomplete and kept Apply disabled.
  // A published measure is also a bare reference. In a summary table the series
  // mark these references as values even without a grouping clause.
  const tableMeasures = panel.viz.kind === 'table' ? new Set(panel.viz.series?.map(({ key }) => key)) : undefined
  const ungrouped = select
    .filter((one) => dimensionFieldOf(one.expr) && !tableMeasures?.has(one.key))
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
  const groupedKeys = (panel.question?.group ?? []).map((at) => select[at - 1]?.key).filter((key): key is string => Boolean(key))
  const keys =
    panel.viz.kind === 'scatter' ||
    panel.viz.kind === 'number' ||
    panel.viz.kind === 'gauge' ||
    panel.viz.kind === 'histogram'
      ? []
      : groupedKeys.length > 0 ? groupedKeys : axis.length > 0 ? axis : ungrouped
  // A grain is read back off the column, which is where the tree keeps it.
  const specOf = (key: string) => {
    const expr = select.find((one) => one.key === key)?.expr
    const field = dimensionFieldOf(expr)
    if (field?.grain) return `${field.path}@${field.grain}`
    return field?.path ?? key
  }
  // The split is what the top of the table is; everything else the drawing names down the side.
  const rows = keys.filter((key) => key !== panel.viz.split).map(specOf)
  const columns = panel.viz.split ? [specOf(panel.viz.split)] : []
  const dimensionKeys = panel.viz.split && !keys.includes(panel.viz.split) ? [...keys, panel.viz.split] : keys
  const weekStarts = Object.fromEntries(select.flatMap(({ key, expr }) => {
    const field = dimensionFieldOf(expr)
    return dimensionKeys.includes(key) && field?.weekStart ? [[field.path, field.weekStart]] : []
  }))
  const dimensionAliases = Object.fromEntries(dimensionKeys.map((key) => [specOf(key), key])
    .filter(([spec, key]) => dimensionKey(spec) !== key))
  // An axis is left out by its key, not by its spelling: a bucketed axis is `ordered_at@day` in the
  // form and `ordered_at` in the tree, and comparing the two read the bucket back as a number.
  const measureSpec = ({ expr, key }: DatasetQuerySelect) => {
    if (expr.kind === 'definition' && validDefinitionRef(expr)) return definitionMeasure(expr.name, key)
    const call = aggregateFn(expr)
    const column = fieldPathOf(expr.args?.[0])
    if (call === 'count' && !expr.args?.length) return panel.question?.expandArrays?.length ? EXPANDED_COUNT : ROW_COUNT
    if (panel.viz.kind === 'boxplot' && column) return `sum:${column}`
    const field = fieldPathOf(expr)
    if (field && (isNestedField(field) || panel.viz.kind === 'scatter' || panel.viz.kind === 'histogram')) return `col:${field}`
    return call && column ? `${call}:${column}` : (field ?? '')
  }
  const measureEntries = select.filter((one) => !dimensionKeys.includes(one.key))
    .map((one) => ({ spec: measureSpec(one), key: one.key }))
    .filter(({ spec }) => spec !== '')
  const measures = measureEntries.map(({ spec }) => spec)
  const measureAliases = Object.fromEntries(measureEntries.filter(({ spec, key }) => measureKey(spec) !== key)
    .map(({ spec, key }) => [spec, key]))
  const seriesTypes = Object.fromEntries((panel.viz.series ?? [])
    .filter((one) => (panel.viz.kind === 'bar' || panel.viz.kind === 'line') && one.type !== panel.viz.kind)
    .map((one) => [one.key, one.type]))
  return {
    dataset: panel.dataset ?? '',
    expandArrays: panel.question?.expandArrays,
    measures: panel.viz.kind === 'boxplot' ? measures.slice(0, 1) : measures,
    rows,
    columns,
    ...(Object.keys(weekStarts).length ? { weekStarts } : {}),
    ...(Object.keys(dimensionAliases).length ? { dimensionAliases } : {}),
    ...(panel.viz.kind !== 'boxplot' && Object.keys(measureAliases).length ? { measureAliases } : {}),
    ...(Object.keys(seriesTypes).length ? { seriesTypes } : {}),
    stack: panel.viz.stack,
    // Read back so opening a panel keeps "biggest first": it was written into the question and
    // nowhere else, and a form that did not read it dropped it on the next apply.
    order: orderOf(panel.question),
    filters: panel.filters ?? [],
    definitionFilters: definitionFiltersByName(panel.question?.definitionFilters),
    limit: panel.question?.limit,
    rightAxis: (panel.viz.series ?? [])
      .filter((one) => one.axis === 'right')
      .map((one) => one.key),
    kind: panel.viz.kind,
    ...carried(panel),
  }
}

/** A form that asks nothing: the state a new panel starts in. */
export function emptyForm(dataset = ''): PanelForm {
  return {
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

export function requiresColumns(kind: ChartKind): boolean {
  return kind === 'pivot' || kind === 'heatmap' || kind === 'sankey'
}

/**
 * Whether a form asks enough to be drawn. A kind that names a row needs one; a scatter needs two
 * numbers; a table needs anything at all.
 */
export function formReady(form: PanelForm): boolean {
  if (!form.dataset) return false
  const numbers = form.measures.filter(Boolean).length
  if (form.kind === 'scatter') return numbers >= 2
  if (form.kind === 'table') return form.rows.some(Boolean) || numbers > 0
  if (requiresColumns(form.kind) && !form.columns.some(Boolean)) return false
  const needsRow = editorSlots(form.kind).rows
  return numbers > 0 && (!needsRow || form.rows.length > 0)
}

/** The keys an answer to this form carries, in order: what the field list and the rules name. */
export function answerKeys(form: PanelForm): string[] {
  const select = buildQuestion(form).select
  return select.map((one) => one.key)
}

function definitionFiltersByName(filters?: DatasetDefinitionRef[]): DatasetDefinitionRef[] | undefined {
  if (!filters?.length) return undefined
  return [...new Set(filters.map(({ name }) => name))].map((name) => ({ name }))
}

export function buildQuestion(form: PanelForm): DatasetPanelQuestion {

  // A slot this kind does not read is not part of the question, even when it still holds a field from
  // a kind that did: turning a bar into a pie should not keep grouping by the bar's split.
  const slots = editorSlots(form.kind)
  const scoped: PanelForm = {
    ...form,
    rows: slots.rows ? form.rows : [],
    columns: slots.columns ? form.columns : [],
  }
  const measures = slots.measures ? form.measures : []
  const definitionFilters = definitionFiltersByName(form.definitionFilters)
  const inputs = {
    ...(definitionFilters ? { definitionFilters } : {}),
    ...(form.expandArrays?.length ? { expandArrays: form.expandArrays } : {}),
  }

  // A number and a gauge are one figure: they group by nothing. Everything else groups by every
  // level the panel names — the rows first, then whatever it put across the top.
  const levels = form.kind === 'number' || form.kind === 'gauge' ? [] : levelsOf(scoped)

  const select: DatasetQuerySelect[] = levels.map((key) => ({ expr: dimensionExpression(key, form), key: dimensionKey(key, form.dimensionAliases) }))
  // Taken: a key names one column, and the dataset writes it as an alias. Naming the same value
  // twice — once as an axis, once as a number — is a question the server refuses.
  const taken = new Set(select.map(({ key }) => key))
  // A box is five numbers read off one column, so the question asks for all five at once.
  if (form.kind === 'boxplot') {
    const column = measureBase(measures.find((spec) => spec.includes(':')) ?? measures[0] ?? '')
    for (const share of [0, 0.25, 0.5, 0.75, 1]) {
      select.push({
        expr: {
          kind: 'call',
          fn: 'percentile',
          args: [
            fieldExpression(column),
            { kind: 'literal', type: 'number', value: String(share) },
          ],
        },
        key: `p${String(share).replace('.', '')}_${columnKey(column)}`,
      })
    }
    return { select, ...inputs, group: levels.map((_, at) => at + 1) }
  }
  // A histogram is the spread of one column's raw values: folding them first would leave one number
  // to cut into bins. The bins themselves are drawn from the rows, not asked for.
  if (form.kind === 'histogram') {
    const measure = measures.find(Boolean) ?? ''
    const column = measureBase(measure)
    const question: DatasetPanelQuestion = {
      select: column ? [{ expr: fieldExpression(column), key: measureKey(measure, form.measureAliases) }] : [],
      ...inputs,
    }
    if (form.limit) question.limit = form.limit
    return question
  }
  for (const measure of measures) {
    if (!measure) continue
    const built = measureExpr(measure)
    const key = measureKey(measure, form.measureAliases)
    if (taken.has(key)) continue
    taken.add(key)
    select.push({ expr: built.expr, key })
  }

  const question: DatasetPanelQuestion = { select, ...inputs }
  // A panel that asked for 60 rows keeps asking for 60: opening it for a change is not a reason to
  // pull the whole table.
  if (form.limit) question.limit = form.limit
  if (levels.length > 0) {
    question.group = levels.map((_, at) => at + 1)
    // Ordered by what the axis *is*: a bucketed column is not the column, and ordering by the raw
    // one is a column the grouping does not have.
    const by = form.order?.by && measures.includes(form.order.by) ? form.order.by : undefined
    // Ordered by a number when one was named — `ORDER BY sum(amount) DESC` is a grouped query's own
    // right, and it is what makes "the biggest first" mean anything.
    question.order = [
      by
        ? { expr: measureExpr(by).expr, desc: form.order?.desc ?? false }
        : { expr: select[0].expr, desc: form.order?.desc ?? false },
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
export function figure(form: PanelForm, original?: DashboardPanel['viz']): ChartPanel['viz'] {
  const slots = original ? { kind: original.kind, x: original.x, y: original.y, path: original.path,
    split: original.split, series: original.series, stack: original.stack } : slotsOf(form)
  return { ...slots, ...displayFor(form.kind, form.display) }
}

/** A title or style edit leaves an existing query and its chart slots intact. */
export function panelSlotShape(form: PanelForm) {
  return JSON.stringify([form.kind, form.rows, form.columns, form.measures, form.dimensionAliases, form.measureAliases,
    form.stack, form.rightAxis, form.seriesTypes])
}

export function panelQueryShape(form: PanelForm) {
  return JSON.stringify([form.dataset, form.kind, form.rows, form.columns, form.measures, form.expandArrays,
    form.dimensionAliases, form.measureAliases, form.order, form.limit, form.definitionFilters,
    form.weekStarts, form.weekStarts ? form.timezone : undefined])
}

export function seriesType(form: PanelForm, key: string): ChartSeries['type'] {
  if (form.kind === 'area') return 'line'
  if (form.kind !== 'line' && form.kind !== 'bar') return 'bar'
  if (form.kind === 'bar' && form.columns.length && form.stack && form.stack !== 'grouped') return 'bar'
  return form.seriesTypes && Object.hasOwn(form.seriesTypes, key) ? form.seriesTypes[key] : form.kind
}

/**
 * The slots of a form's drawing. A number has no axis, so it names no keys.
 *
 * One measure needs nothing but `y`; several are several series, and the list is what says so —
 * otherwise the drawing would show the first number and quietly leave the others out.
 */
function slotsOf(form: PanelForm): ChartPanel['viz'] {
  const dimension = (spec: string) => dimensionKey(spec, form.dimensionAliases)
  const measure = (spec: string) => measureKey(spec, form.measureAliases)
  // A scatter names two of its numbers: the first is the x, the rest are the y.
  if (form.kind === 'scatter') {
    const numbers = form.measures.filter(Boolean).map(measure)
    return { kind: 'scatter', x: numbers[0], y: numbers[1] }
  }
  if (form.kind === 'boxplot' || form.kind === 'gauge') {
    return { kind: form.kind }
  }
  if (form.kind === 'number') return { kind: 'number' }
  // A histogram names the column whose values it bins: the raw column, never a fold of it.
  if (form.kind === 'histogram') {
    return { kind: 'histogram', series: [{ key: measure(form.measures.find(Boolean) ?? ''), type: 'bar' }] }
  }
  // The side names the axis, the top cuts it: the first of each is what a drawing points at.
  const rawAxis = form.rows.filter(Boolean)[0]
  const columns = editorSlots(form.kind).columns ? form.columns.filter(Boolean) : []
  const rawCut = columns[0]
  const rawBelow = [...form.rows.filter(Boolean).slice(1), ...columns.slice(1)]
  const axis = rawAxis === undefined ? undefined : dimension(rawAxis)
  const cut = rawCut === undefined ? undefined : dimension(rawCut)
  const below = rawBelow.map(dimension)

  // Pie, diverging bar and sunburst use one measure. A sunburst also records the remaining levels.
  if (form.kind === 'pie' || form.kind === 'divergingBar') {
    return {
      kind: form.kind,
      x: axis,
      series: [{ key: measure(form.measures.find(Boolean) ?? ''), type: 'bar', axis: 'left' }],
    }
  }
  if (form.kind === 'sunburst') {
    return {
      kind: 'sunburst',
      x: axis,
      path: below,
      series: [{ key: measure(form.measures[0]), type: 'bar', axis: 'left' }],
    }
  }
  const series = form.measures.filter(Boolean).map((spec): ChartSeries => {
    const key = measure(spec)
    return { key, type: seriesType(form, key), axis: form.rightAxis.includes(key) ? 'right' : 'left' }
  })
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
      ...(SLOTS[form.kind].stack ? { stack: form.stack ?? 'grouped' } : {}),
      series,
    }
  }
  // A table of bare columns names no number at all, and asking it for one is what crashed the
  // editor the moment a table was allowed to have no measures.
  const first = form.measures.filter(Boolean)[0]
  const one: ChartPanel['viz'] = {
    kind: form.kind,
    x: axis,
    ...(first === undefined ? {} : { y: measure(first) }),
  }
  return series.length < 2 ? one : { ...one, series }
}
