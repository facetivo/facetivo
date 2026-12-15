import type { DatasetShape, DatasetSQLCapability, DocumentFormat, PanelFilter } from '@console/types'
import type { I18n } from '@console/i18n'
import { aggregateSQL, countStarOnly, DISTINCT_COUNT, fieldAggregations, fieldChoice, formulaFields } from '@console/components/dataset/fields/aggregations'
import { comparisons, comparisonsFor, comparisonType, comparisonValue, type Comparison } from '@console/components/dataset/fields/conditions'
import { columnFromShape, definitionReference, fieldDisplayName, quoteFieldName as quote } from '@console/components/dataset/fields/fieldMetadata'
import { GRAIN_CHOICES, ROW_COUNT, weekShift } from '../../chart-spec/model/field'
import { dateValues, isCalendarWeek, matchingWeekRule, resolveRange, validDays } from '../dashboards/model/calendar'
import { metricRequirements } from './metricRequirements'
import { fieldLabelsOf, pickText, structuredChartTitle } from '../../chart-spec/model/text'
import { buildQuestion, dayAfter, distinctSlotKeys, emptyForm, figure, measureKey, newDefinitionMeasure } from '../dashboards/model/dashboard'

export type AnalysisMetric = { metric: string; fn: string; type?: 'bar' | 'line'; axis?: 'left' | 'right' }

export type AnalysisChoice = AnalysisMetric & {
  dimension: string
  grain: string
  weekStart?: string
  periods?: AnalysisPeriod[]
  additional?: AnalysisMetric[]
  filters?: string[]
  conditions?: AnalysisCondition[]
  limit: number
  order?: AnalysisOrder
}

export type AnalysisOrder = { by: 'dimension' | 'metric'; desc: boolean; metricIndex?: number }

export function analysisMetrics({ metric, fn, axis, type, additional = [] }: AnalysisChoice): AnalysisMetric[] {
  return [{ metric, fn, axis, type }, ...additional]
}

export function changeAnalysisMetric(choice: AnalysisChoice, index: number, patch: Partial<AnalysisMetric>): AnalysisChoice {
  const [primary, ...additional] = analysisMetrics(choice).map((item, at) => at === index ? { ...item, ...patch } : item)
  return { ...choice, ...primary, additional }
}

export function analysisRequirements(shape: DatasetShape, choice: AnalysisChoice) {
  const metrics = analysisMetrics(choice).map(({ metric }) => metric.startsWith('@') ? metric.slice(1) : undefined)
  return metricRequirements(shape.dataDefinitions ?? [], metrics, choice.filters ?? [])
}

export function removeAnalysisMetric(choice: AnalysisChoice, index: number): AnalysisChoice {
  const metrics = analysisMetrics(choice)
  if (metrics.length < 2 || !metrics[index]) return choice
  metrics.splice(index, 1)
  const [primary, ...additional] = metrics
  let { order } = choice
  if (order?.by === 'metric') {
    const sorted = order.metricIndex ?? 0
    if (sorted === index) order = undefined
    else if (sorted > index) order = { ...order, metricIndex: sorted - 1 }
  }
  return { ...choice, type: undefined, axis: undefined, ...primary, additional, order }
}

export function defaultOrder(temporal: boolean): AnalysisOrder {
  return { by: temporal ? 'dimension' : 'metric', desc: true }
}

export const analysisLimit = 500

export function validLimit(value: number) {
  return Number.isInteger(value) && value >= 1 && value <= analysisLimit
}

/** The two bounds and selected weekdays belong to the field, independently of grouping.
 * A preset records the selection made in the picker. SQL and panel filters use the same bounds. */
export type AnalysisPeriod = { field: string; values: string[]; rule?: string }

// An explicit change of calendar moves only this dimension's live weekly
// preset. Fixed bounds, other dates and the weekday mask are independent.
export function changeAnalysisWeekStart(choice: AnalysisChoice, day: string, now = new Date()): AnalysisChoice {
  const weekStart = day === '1' ? undefined : day
  const periods = choice.periods?.map((period) => {
    if (period.field !== choice.dimension || !isCalendarWeek(period.rule)) return period
    const rule = matchingWeekRule(period.rule, period.values, choice.weekStart, now)
    if (!rule) return { ...period, rule: undefined }
    return { ...period, values: dateValues(resolveRange(rule, now, weekStart), period.values.slice(2)) }
  })
  return { ...choice, weekStart, periods }
}

export type AnalysisCondition = { field: string; op: Comparison; value: string }

export const defaultChoice: AnalysisChoice = { dimension: '', grain: '', metric: ROW_COUNT, fn: '', limit: 10 }

export function analysisFields(shape: DatasetShape, functions: DatasetSQLCapability[] | undefined, { locale, t }: Pick<I18n, 'locale' | 't'>) {
  const columns = shape.columns.map(columnFromShape)
  const name = (one: { name: string; labels?: Record<string, string> }) => fieldDisplayName(one, shape.defaultLocale, locale)
  // The catalog's SQL paths quote each segment, while the panel editor uses the field names.
  const supports = (name: string) => functions?.some((one) => one.name === name)
  const dateTrunc = supports('date_trunc')
  const weekStart = Boolean(dateTrunc && supports('date_add') && supports('date_sub'))
  const fields = (use: 'dimension' | 'aggregatable' | 'filterable') => formulaFields(columns, use).map((node) => ({
    ...fieldChoice(node, shape.defaultLocale, locale), sql: node.sql,
    path: node.names.join('.'), type: comparisonType(node.column),
    grains: node.column.temporal && dateTrunc ? GRAIN_CHOICES[node.column.dataType] ?? [] : [],
    weekStart,
    weekdays: Boolean(dateTrunc && supports('date_diff') && node.column.filterable && node.column.temporal &&
      !['time', 'text'].includes(node.column.dataType)),
    numeric: node.column.dataType === 'number', temporal: node.column.temporal,
  }))
  const definitions = shape.dataDefinitions ?? []
  const occupied = new Set([...shape.columns, ...shape.measures].map((one) => one.name))
  const metrics: { value: string; label: string; keywords?: string; sql: string; spec: string; functions: string[] }[] = [
    { value: ROW_COUNT, label: t('dashboards.rowCount'), sql: 'COUNT(*)', spec: ROW_COUNT, functions: [] },
    ...shape.measures.map((one) => ({
      value: `measure:${one.name}`, label: `${t('datasets.analysisPublished')} · ${name(one)}`, keywords: one.name,
      sql: quote(one.name), spec: one.name, functions: [],
    })),
    ...definitions.filter((one) => one.kind === 'metric').map((one) => ({
      value: definitionReference(one), label: `${t('datasets.analysisDefinition')} · ${name(one)}`, keywords: one.name,
      sql: definitionReference(one), spec: newDefinitionMeasure(one.name, occupied), functions: [],
    })),
    ...fields('aggregatable').map((one) => ({
      ...one, label: `${t('datasets.analysisColumn')} · ${one.label}`, value: `field:${one.value}`,
      spec: one.path, functions: fieldAggregations(one.numeric, functions),
    })).filter((one) => one.functions.length),
  ]
  const filters = definitions.filter((one) => one.kind === 'filter').map((one) => ({
    value: one.name, label: name(one), keywords: definitionReference(one), sql: definitionReference(one),
  }))
  // The local executor groups only COUNT(*) on aggregate-only tables.
  const canGroup = !countStarOnly(functions) || shape.resultMode === 'aggregate'
  const filterable = fields('filterable')
  const calendars = filterable.filter((one) => ['date', 'time', 'datetime', 'instant'].includes(one.type))
  return { dimensions: canGroup ? fields('dimension') : [], metrics, filters, filterable, calendars }
}

// A grouped, original shard key (or the sole argument of an ungrouped distinct count)
// can identify the shard, but a time bucket or another function on that key cannot.
export function analysisConditions(shape: DatasetShape, fields: ReturnType<typeof analysisFields>, choice: AnalysisChoice) {
  const fixed: PanelFilter[] = []
  const predicates: string[] = []
  let valid = true
  for (const { field, op, value } of choice.conditions ?? []) {
    const column = fields.filterable.find((item) => item.value === field)
    const literal = column && comparisonValue(column.type, value)
    if (!column || !literal || !comparisonsFor(column.type).includes(op)) {
      valid = false
      continue
    }
    fixed.push({ field: column.path, op, values: [literal.value] })
    predicates.push(`${column.sql} ${comparisons[op].sql} ${literal.sql}`)
  }
  const applied = new Set<string>()
  for (const { field, values } of choice.periods ?? []) {
    const column = fields.calendars.find((one) => one.value === field)
    const [from = '', to = '', ...days] = values
    if (!column || applied.has(field) || (!from && !to && !days.length) ||
      (from && to && (to.length === 10 ? from.slice(0, 10) : from) > to)) {
      valid = false
      continue
    }
    applied.add(field)
    if (from || to) {
      const timestamp = column.type === 'datetime' || column.type === 'instant'
      const bound = (value: string) => comparisonValue(column.type, timestamp && value.length === 10 ? value + 'T00:00:00' : value)
      const after = column.type === 'time' ? to : dayAfter(to)
      const lower = from && bound(from)
      const upper = to && bound(after)
      if ((from && !lower) || (to && (!upper || !bound(to)))) {
        valid = false
        continue
      }
      if (lower) predicates.push(`${column.sql} >= ${lower.sql}`)
      if (upper) predicates.push(`${column.sql} ${after === to ? '<=' : '<'} ${upper.sql}`)
      fixed.push({ field: column.path, op: 'range', values: [from, to] })
    }
    if (days.length) {
      if (!column.weekdays || !validDays(days)) {
        valid = false
        continue
      }
      fixed.push({ field: column.path, op: 'weekday', values: days })
      const offsets = days.map((day) => Number(day) - 1)
      predicates.push(`DATE_DIFF('day', DATE_TRUNC('week', ${column.sql}), DATE_TRUNC('day', ${column.sql})) IN (${offsets.join(', ')})`)
    }
  }
  const missing = (shape.shardKeys ?? []).filter((key) => {
    if (fixed.some((item) => item.op === 'eq' && item.field === key)) return false
    if (!shape.shardFanout) return true
    if (choice.dimension) return Boolean(choice.grain) || !fields.dimensions.some((item) => item.value === choice.dimension && item.path === key)
    return Boolean(choice.additional?.length) || choice.fn !== DISTINCT_COUNT || !fields.metrics.some((item) => item.value === choice.metric && item.spec === key)
  })
  // Only the server can resolve the current definition and check its predicates.
  return { fixed, predicates, missing, valid: valid && (!missing.length || Boolean(choice.filters?.length)) }
}

/** Build the panel and Dataset SQL together. Only choices resolved against this shape may enter either. */
export function buildAnalysis(shape: DatasetShape, fields: ReturnType<typeof analysisFields>, choice: AnalysisChoice, locale: I18n['locale']) {
  const dimension = fields.dimensions.find((one) => one.value === choice.dimension)
  const measures: string[] = []
  const expressions: string[] = []
  const series = analysisMetrics(choice)
  for (const selection of series) {
    const metric = fields.metrics.find((one) => one.value === selection.metric)
    if (!metric) return
    const fn = selection.fn || metric.functions[0]
    if (fn && !metric.functions.includes(fn)) return
    const spec = fn ? `${fn}:${metric.spec}` : metric.spec
    if (measures.includes(spec)) return
    measures.push(spec)
    expressions.push(fn ? aggregateSQL(fn, metric.sql) : metric.sql)
  }
  const filters = [...new Set(choice.filters ?? [])]
  if ((choice.dimension && !dimension) || filters.some((value) => !fields.filters.some((one) => one.value === value)) ||
    analysisRequirements(shape, choice).length) return
  const conditions = analysisConditions(shape, fields, choice)
  if (!conditions.valid) return
  const where = [...filters.map((name) => definitionReference({ name })), ...conditions.predicates]
  const grain = choice.grain
  if (grain && !dimension?.grains.includes(grain)) return
  if (choice.weekStart && (grain !== 'week' || !dimension?.weekStart || !validDays([choice.weekStart]))) return
  const shift = weekShift(choice.weekStart)
  const order = choice.order ?? defaultOrder(Boolean(dimension?.temporal))
  const byMetric = order.by === 'metric'
  const index = order.metricIndex ?? 0
  if (dimension && byMetric && !measures[index]) return
  const limit = choice.limit
  if (dimension && !validLimit(limit)) return
  const defaultType = dimension?.temporal ? 'line' : 'bar'
  const form = distinctSlotKeys({
    ...emptyForm(shape.slug), measures,
    filters: conditions.fixed,
    ...(shift && dimension && choice.weekStart ? { weekStarts: { [dimension.path]: choice.weekStart } } : {}),
    kind: !dimension ? (measures.length > 1 ? 'table' : 'number') : choice.type ?? defaultType,
    ...(dimension ? { rows: [grain ? `${dimension.path}@${grain}` : dimension.path],
      order: { by: byMetric ? measures[index] : '', desc: order.desc }, limit } : {}),
    ...(filters.length ? { definitionFilters: filters.map((name) => ({ name })) } : {}),
  })
  if (dimension && series.length > 1) {
    const seriesTypes: NonNullable<typeof form.seriesTypes> = {}
    for (const [at, item] of series.entries()) {
      const key = measureKey(measures[at], form.measureAliases)
      const type = item.type ?? defaultType
      if (type !== form.kind) seriesTypes[key] = type
      if (item.axis === 'right') form.rightAxis.push(key)
    }
    if (Object.keys(seriesTypes).length) form.seriesTypes = seriesTypes
  }
  const question = buildQuestion(form)
  const viz = figure(form)
  const keys = question.select.map(({ key }) => key)
  const group = dimension && (shift
    ? `DATE_SUB('day', ${shift}, DATE_TRUNC('week', DATE_ADD('day', ${shift}, DATE_TRUNC('day', ${dimension.sql}))))`
    : grain ? `DATE_TRUNC('${grain}', ${dimension.sql})` : dimension.sql)
  const values = [...(group ? [group] : []), ...expressions]
  if (keys.length !== values.length) return
  const sql = [
    'SELECT ' + values.map((value, at) => `${value} AS ${quote(keys[at])}`).join(', '),
    `FROM ${quote(shape.slug)}`,
    ...(where.length ? [`WHERE ${where.join(' AND ')}`] : []),
    ...(dimension ? ['GROUP BY 1', `ORDER BY ${byMetric ? index + 2 : 1} ${order.desc ? 'DESC' : 'ASC'}`, `LIMIT ${limit}`] : []),
  ].join('\n')
  const declared = fieldLabelsOf(shape, question, { semantic: true })
  const labels = Object.fromEntries(keys.map((key) => [key, declared[key] ?? key]))
  const title = structuredChartTitle({ question, viz }, labels, locale, shape.defaultLocale) ?? shape.name
  const panel = { dataset: shape.slug, question, viz, ...(form.filters.length ? { filters: form.filters } : {}) }
  const chart = { sql, ...(shape.domainId ? { domainId: shape.domainId } : {}), labels, title,
    viz: { type: viz.kind, ...(viz.kind === 'table' ? {} : { x: viz.x, y: viz.y, series: viz.series }) } }
  const headers = keys.map((key) => pickText(labels[key], locale, shape.defaultLocale) ?? key)
  return { form, panel, chart, headers }
}

export type Analysis = NonNullable<ReturnType<typeof buildAnalysis>>

// A document holds a live definition, never rows or an account-specific preview.
export function analysisSource({ chart, headers, form }: Analysis, format: DocumentFormat, t: I18n['t']) {
  if (format === 'markdown') return ['```chart', JSON.stringify(chart, null, 2), '```'].join('\n')
  const data = JSON.stringify({ sql: chart.sql, label: chart.title, domainId: chart.domainId, headers, metricStart: form.rows.length,
    empty: t('datasets.analysisNoRows'), failed: t('datasets.analysisReadFail'), truncated: t('datasets.analysisTruncated'),
    loading: t('datasets.analysisLoading') }).replaceAll('<', '\\u003c')
  return `<section aria-live="polite" style="display:flow-root"></section>
<script>
(async (root, query) => {
  const add = (parent, tag, value) => {
    const el = document.createElement(tag)
    el.textContent = value ?? ''
    parent.appendChild(el)
    return el
  }
  add(root, 'h3', query.label)
  const status = add(root, 'p', query.loading)
  try {
    const result = await facetivo.ask(query.sql, { label: query.label, domainId: query.domainId })
    if (!result.rows.length) { status.textContent = query.empty; return }
    const table = add(root, 'table')
    const head = table.createTHead().insertRow()
    for (const name of query.headers) add(head, 'th', name)
    const body = table.createTBody()
    const number = new Intl.NumberFormat(undefined, { maximumSignificantDigits: 14 })
    for (const values of result.rows) {
      const row = body.insertRow()
      values.forEach((value, index) => {
        const metric = index >= query.metricStart && value != null && value !== '' && Number.isFinite(Number(value))
        const decimal = metric && !Number.isInteger(Number(value))
        const cell = add(row, 'td', decimal ? number.format(value) : value)
        if (metric) cell.style.textAlign = 'right'
      })
    }
    if (result.truncated) status.textContent = query.truncated
    else status.remove()
  } catch {
    status.textContent = query.failed
  }
})(document.currentScript.previousElementSibling, ${data})
</script>`
}
