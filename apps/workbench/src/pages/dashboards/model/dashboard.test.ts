import { beforeEach, describe, expect, it } from 'vitest'
import type { DashboardBody, DashboardFilter, DashboardPanel } from '@console/types'
import { dashboardDrafts } from '../../../state/dashboardDraft'
import { dimensionFieldOf, mapKeySuffix, ROW_COUNT } from '../../../chart-spec/model/field'
import { filterChanges, buildQuestion, panelQueryShape, changeAggregation, datasetOf, DISTINCT_COUNT, distinctSlotKeys, emptyForm, figure,
  asChartPanel, isDashboardBody, isPanelForm, groupConditions, newDefinitionMeasure, parseDashboardBody, readPanelForm,
  withMeasures, type PanelForm } from './dashboard'

const panel: DashboardPanel = { id: 'one', x: 0, y: 0, w: 6, h: 7, dataset: 'orders',
  question: { select: [{ key: 'amount', expr: { kind: 'column', name: 'amount' } }] }, viz: { kind: 'number' } }
const body: DashboardBody = { grid: { columns: 12, rowHeight: 32, gap: 12 }, panels: [panel] }

beforeEach(() => { dashboardDrafts.setReader(''); sessionStorage.clear(); dashboardDrafts.clear('', 'test'); dashboardDrafts.clear('group', 'test') })

it('invalidates selections on a new field, operator or default and keeps them on default removal', () => {
  const filter: DashboardFilter = { id: 'region', slot: { field: 'region' }, kind: 'enum' }
  const group = { id: 'sales', dataset: 'orders', title: 'Orders', filters: [filter] }
  const changed = (patch: Partial<DashboardFilter>) =>
    filterChanges([group], [{ ...group, filters: [{ ...filter, ...patch }] }]).filter((one) => one.reset).map((one) => one.id)
  expect(changed({ name: 'New name', op: 'in' })).toEqual([])
  expect(changed({ slot: { field: 'channel' } })).toEqual(['region'])
  expect(changed({ kind: 'text' })).toEqual(['region'])
  expect(changed({ op: 'not_in' })).toEqual(['region'])
  expect(changed({ default: ['east'] })).toEqual(['region'])
  expect(filterChanges([group], [{ ...group, dataset: 'deliveries' }])).toEqual([{ id: 'region', existed: true, reset: true }])
  expect(filterChanges([], [group])).toEqual([{ id: 'region', existed: false, reset: true }])
  const initial = { ...group, filters: [{ ...filter, default: ['east'] }] }
  expect(filterChanges([initial], [group])).toEqual([{ id: 'region', existed: true, reset: false }])
  expect(filterChanges([initial], [])).toEqual([{ id: 'region', existed: true, reset: true }])
})

describe('dashboard external input validation', () => {
  it('accepts the complete internal shape and fills the default grid', () => {
    expect(isDashboardBody(body)).toBe(true)
    expect(parseDashboardBody({ panels: [] })).toMatchObject({ grid: { columns: 12 } })
  })

  it('combines named conditions only when rendering and preserves the original panel query', () => {
    const inherited = [{ name: 'paid' }, { name: 'shipped' }]
    const saved = { ...panel, question: { ...panel.question!, definitionFilters: [{ name: 'paid' }, { name: 'domestic' }] } }
    const section = { id: 'group', dataset: 'orders', title: 'Revenue', definitionFilters: inherited }
    expect(isDashboardBody({ ...body, sections: [section] })).toBe(true)
    expect(isDashboardBody({ ...body, sections: [{ ...section, definitionFilters: ['paid = true'] }] })).toBe(false)
    expect(isDashboardBody({ ...body, sections: [{ ...section, definitionFilters: [...inherited, inherited[0]] }] })).toBe(false)
    expect(asChartPanel(saved, 'orders', inherited).question?.definitionFilters).toEqual([...inherited, { name: 'domestic' }])
    expect(asChartPanel(saved).question?.definitionFilters).toEqual([{ name: 'paid' }, { name: 'domestic' }])
  })

  it.each([
    { panels: [null] }, { panels: [{ ...panel, viz: null }] }, { panels: [{ ...panel, viz: { kind: 'unknown' } }] },
    { panels: [{ ...panel, question: { select: [null] } }] }, { panels: [{ ...panel, question: { select: [{ key: 'amount', expr: null }] } }] },
    { panels: [{ ...panel, x: '0' }] }, { panels: [{ ...panel, h: 0 }] }, { panels: [{ ...panel, filters: [null] }] },
    { panels: [{ ...panel, title: 2 }] }, { panels: [{ ...panel, labels: { amount: [] } }] },
    { panels: [{ ...panel, format: { decimals: '2' } }] }, { panels: [{ ...panel, timezone: 'invalid' }] },
    { panels: [panel, panel] }, { panels: [panel], filterRows: [null] },
    { panels: [panel], filterRows: [{ filters: [{ id: 'abcd', slot: null, kind: 'text' }] }] },
    { panels: [panel], links: [{ from: { panel: 'gone', field: 'amount' }, to: { filter: 'abcd' } }] },
    { panels: [panel], grid: { columns: 12, rowHeight: 0, gap: 12 } },
    { panels: [{ ...panel, sql: 'select 1' }] },
  ])('rejects corrupt shapes before unvalidated JSON reaches rendering', (bad) => {
    expect(isDashboardBody(bad)).toBe(false)
    expect(() => parseDashboardBody(bad)).toThrow()
  })

  it('resolves grouped panels from their group and validates group filter operators', () => {
    const filter: DashboardFilter = { id: 'abcd', kind: 'number', slot: { field: 'amount' }, op: 'gte' }
    const group = { id: 'group', title: 'Sales', dataset: 'orders', filters: [filter] }
    const grouped = { ...panel, dataset: undefined, section: group.id }
    const source = { ...body, panels: [grouped], sections: [group] }
    expect(isDashboardBody(source)).toBe(true)
    expect(datasetOf(grouped, [group])).toBe('orders')
    expect(isDashboardBody({ ...source, panels: [{ ...grouped, dataset: 'another' }] })).toBe(false)
    expect(isDashboardBody({ ...source, sections: [{ ...group, filters: [{ ...filter, op: 'contains' }] }] })).toBe(false)
  })
})

describe('filter and chart editing semantics', () => {
  it('round-trips aliased dimensions and row counts from a structured Agent-built chart', () => {
    const region = { kind: 'column' as const, name: 'region' }
    const count = { kind: 'call' as const, fn: 'count', args: [] }
    const question = {
      select: [{ key: 'market', expr: region }, { key: 'orders', expr: count }],
      group: [1], order: [{ expr: count, desc: true }],
    }
    const stored: DashboardPanel = { ...panel, question, viz: { kind: 'bar', x: 'market', y: 'orders' } }
    const form = readPanelForm(stored)
    expect(form).toMatchObject({ rows: ['region'], measures: [ROW_COUNT], order: { by: ROW_COUNT, desc: true } })
    expect(buildQuestion(form)).toEqual(question)
    expect(figure(form)).toEqual(stored.viz)
    expect(buildQuestion({ ...form, order: undefined }).select).toEqual(question.select)
  })

  it('opens a standalone number counting all rows', () => {
    const form = { ...emptyForm('orders'), kind: 'number' as const, measures: [ROW_COUNT] }
    const question = buildQuestion(form)
    expect(question.select).toEqual([{ key: 'row_count', expr: { kind: 'call', fn: 'count', args: [] } }])
    expect(readPanelForm({ ...panel, question, viz: figure(form) }).measures).toEqual([ROW_COUNT])
  })

  it('round-trips typed map keys without interpreting key text as a field, aggregation or time grain', () => {
    const key = 'a:b@x.[]"雪'
    const root = 'delivery' + mapKeySuffix({ type: 'text', value: key })
    const numeric = 'scores' + mapKeySuffix({ type: 'number', value: '9007199254740993' })
    const form = {
      ...emptyForm('orders'), rows: [`${root}.region`], measures: [`sum:${numeric}`],
      order: { by: `sum:${numeric}`, desc: true },
      filters: [{ field: `${root}.provider`, op: 'eq' as const, values: ['express'] }],
    }
    const question = buildQuestion(form)
    const stored = { ...panel, question, viz: figure(form), filters: form.filters }
    expect(isDashboardBody({ ...body, panels: [stored] })).toBe(true)
    expect(question.select[0].expr).toEqual({ kind: 'field', field: 'region', args: [{ kind: 'index', args: [
      { kind: 'column', name: 'delivery' }, { kind: 'literal', type: 'text', value: key },
    ] }] })
    expect(question.select[1].expr.args?.[0].args?.[1]).toEqual({ kind: 'literal', type: 'number', value: '9007199254740993' })
    const reopened = readPanelForm(stored)
    expect(reopened).toMatchObject({ rows: form.rows, measures: form.measures, order: form.order, filters: form.filters })
    expect(buildQuestion(reopened)).toEqual(question)
  })

  it('round-trips Struct leaves in axes, aggregate inputs and original filter paths', () => {
    const form = {
      ...emptyForm('orders'), kind: 'table' as const,
      rows: ['delivery.zone', 'delivery.shipped_on@month', 'delivery.shipped_on_month'],
      measures: ['sum:delivery.metrics.amount'], order: { by: 'sum:delivery.metrics.amount', desc: true },
      filters: [{ field: 'delivery.provider', op: 'eq' as const, values: ['express'] }],
    }
    const question = buildQuestion(form)
    const stored = { ...panel, question, viz: figure(form), filters: form.filters }
    expect(isDashboardBody({ ...body, panels: [stored] })).toBe(true)
    expect(question.select.map((one) => one.expr.kind)).toEqual(['field', 'call', 'field', 'call'])
    expect(new Set(question.select.map((one) => one.key)).size).toBe(4)
    expect(question.select[3].expr.args).toEqual([{ kind: 'field', field: 'amount', args: [
      { kind: 'field', field: 'metrics', args: [{ kind: 'column', name: 'delivery' }] },
    ] }])
    const reopened = readPanelForm(stored)
    expect(reopened).toMatchObject({ rows: form.rows, measures: form.measures, order: form.order, filters: form.filters })
    expect(buildQuestion(reopened)).toEqual(question)
  })

  it.each(['scatter', 'histogram', 'boxplot'] as const)('keeps Struct inputs when reopening a %s', (kind) => {
    const form = { ...emptyForm('orders'), kind,
      ...(kind === 'boxplot' ? { rows: ['delivery.zone'], measures: ['sum:delivery.amount'] }
        : { measures: kind === 'scatter' ? ['col:delivery.amount', 'col:delivery.count'] : ['col:delivery.amount'] }),
    }
    const question = buildQuestion(form)
    const stored = { ...panel, question, viz: figure(form) }
    expect(isDashboardBody({ ...body, panels: [stored] })).toBe(true)
    const reopened = readPanelForm(stored)
    expect(reopened.measures).toHaveLength(form.measures.length)
    expect(buildQuestion(reopened)).toEqual(question)
  })

  it('compiles numeric and text group conditions against their declared operators', () => {
    const filters: DashboardFilter[] = [
      { id: 'abcd', kind: 'number', slot: { field: 'amount' }, op: 'gte' },
      { id: 'efgh', kind: 'text', slot: { field: 'region' }, op: 'not_in' },
    ]
    expect(groupConditions(filters, { abcd: ['12'], efgh: ['A', 'B'] })).toEqual([
      { field: 'amount', op: 'gte', values: ['12'] }, { field: 'region', op: 'not_in', values: ['A', 'B'] },
    ])
  })

  it('scatter axes use the same keys after saving and reopening while questions retain raw columns', () => {
    const form = { ...emptyForm('orders'), kind: 'scatter' as const, measures: ['col:amount', 'col:cost'] }
    const viz = figure(form)
    expect(viz).toEqual({ kind: 'scatter', x: 'amount', y: 'cost' })
    const question = buildQuestion(form)
    expect(question).not.toHaveProperty('group')
    expect(readPanelForm({ ...panel, viz, question }).measures).toEqual(form.measures)
  })

  it('does not sort by hidden rows excluded by the current chart', () => {
    const form = { ...emptyForm('orders'), kind: 'scatter' as const, rows: ['old@month'], measures: ['col:amount', 'col:cost'] }
    expect(buildQuestion(form)).not.toHaveProperty('order')
  })

  it('upgrades legacy definition references while keeping output aliases and field configuration', () => {
    const key = 'definition_gross_total_v2'
    const metric = { kind: 'definition' as const, name: 'gross_total' }
    const pinned = { ...metric, version: 2 }
    const filters = [{ name: 'business_orders' }]
    const region = { key: 'region', expr: { kind: 'column' as const, name: 'region' } }
    const labels = { [key]: { zh: '总金额' } }
    const stored: DashboardPanel = { ...panel, labels, viz: { kind: 'bar', x: 'region', y: key }, question: {
      definitionFilters: [{ ...filters[0], version: 3 }, { ...filters[0], version: 4 }],
      select: [region, { key, expr: pinned }], group: [1], order: [{ expr: pinned, desc: true }],
    } }
    expect(isDashboardBody({ ...body, panels: [stored] })).toBe(true)
    const form = readPanelForm(stored)
    expect(form).toMatchObject({ rows: ['region'], definitionFilters: filters, labels, order: { by: form.measures[0], desc: true } })
    const question = buildQuestion(form)
    expect(question).toEqual({ definitionFilters: filters, select: [region, { key, expr: metric }],
      group: [1], order: [{ expr: metric, desc: true }] })
    expect(figure(form)).toMatchObject({ x: 'region', y: key })
    expect(isDashboardBody({ ...body, panels: [{ ...stored, question }] })).toBe(true)
  })

  it('uses versionless definition references and chooses an alias that fits and is free', () => {
    const form = { ...emptyForm('orders'), kind: 'number' as const }
    const reference = (name: string, taken: string[] = []) =>
      buildQuestion({ ...form, measures: [newDefinitionMeasure(name, new Set(taken))] }).select[0]
    expect(reference('gross_total')).toEqual({ key: 'definition_gross_total', expr: { kind: 'definition', name: 'gross_total' } })
    expect(reference('gross_total', ['definition_gross_total']).key).not.toBe('definition_gross_total')
    const name = 'a'.repeat(64)
    const long = reference(name)
    expect(long.key.length).toBeLessThanOrEqual(63)
    expect(long.expr).toEqual({ kind: 'definition', name })
  })

  it('saves and reopens distinct counts in both measures and sort order', () => {
    const measure = `${DISTINCT_COUNT}:customer`
    const form = { ...emptyForm('orders'), kind: 'bar' as const, rows: ['region'], measures: [measure],
      order: { by: measure, desc: true } }
    const question = buildQuestion(form)
    const expression = { kind: 'call', fn: 'count', distinct: true, args: [{ kind: 'column', name: 'customer' }] }
    expect(question).toMatchObject({
      select: [{ key: 'region' }, { key: 'count_distinct_customer', expr: expression }],
      order: [{ expr: expression, desc: true }],
    })
    const stored = { ...panel, viz: figure(form), question }
    expect(isDashboardBody({ ...body, panels: [stored] })).toBe(true)
    expect(readPanelForm(stored)).toMatchObject({ measures: form.measures, order: form.order })
  })
})

describe('editing several measures', () => {
  const form: PanelForm = {
    ...emptyForm('orders'), rows: ['region'], measures: ['sum:amount', 'avg:amount'],
    rightAxis: ['avg_amount'], seriesTypes: { avg_amount: 'line' },
    order: { by: 'avg:amount', desc: true }, limit: 10,
    labels: { avg_amount: 'Typical', region: 'Market' },
    display: {
      fields: { avg_amount: { decimals: 1 }, region: { align: 'left' } },
      conditional: [{ field: 'avg_amount', mode: 'bar' }],
      totals: { fn: 'avg', columns: ['avg_amount'], shares: ['avg_amount'] },
      compare: { timeField: 'date', kinds: ['previous'], metrics: [{ key: 'avg_amount', good: 'up' }] },
    },
  }
  it.each([
    ['percentile', '0.9', 'p90_amount'], ['percentile(0.5)', '0.5', 'p50_amount'],
    ['percentile(0.95)', '0.95', 'p95_amount'], ['percentile(0.99)', '0.99', 'p99_amount'],
    ['percentile(0.975)', '0.975', 'p97_5_amount'],
  ])('reopens %s with its exact fraction, order, drawing and metric settings', (fn, value, key) => {
    const next = changeAggregation(form, 'avg:amount', fn)
    const question = buildQuestion(next)
    const expr = { kind: 'call', fn: 'percentile', args: [
      { kind: 'column', name: 'amount' }, { kind: 'literal', type: 'number', value },
    ] }
    expect(question.select[2]).toEqual({ key, expr })
    expect(question.order).toEqual([{ expr, desc: true }])
    expect(next).toMatchObject({
      limit: 10, labels: { [key]: 'Typical' }, rightAxis: [key], seriesTypes: { [key]: 'line' },
      display: { fields: { [key]: { decimals: 1 } }, conditional: [{ field: key }],
        totals: { columns: [key], shares: [key] }, compare: { metrics: [{ key }] } },
    })
    expect(next.labels).not.toHaveProperty('avg_amount')
    const stored = { ...panel, question, viz: figure(next) }
    expect(stored.viz.series?.[1]).toEqual({ key, axis: 'right', type: 'line' })
    const reopened = readPanelForm(stored)
    expect(reopened).toMatchObject({ measures: next.measures, seriesTypes: next.seriesTypes, order: next.order })
    expect(buildQuestion(reopened)).toEqual(question)
    expect(figure(reopened)).toEqual(stored.viz)
    expect(isPanelForm(reopened)).toBe(true)
    expect(isPanelForm({ ...reopened, seriesTypes: { [key]: 'scatter' } })).toBe(false)
  })

  it('keeps authored aliases and avoids collisions with published metrics and axes on either side', () => {
    const aliased = changeAggregation({ ...form, measureAliases: { 'avg:amount': 'named' } }, 'avg:amount', 'max')
    expect(aliased.measureAliases).toEqual({ 'max:amount': 'named' })
    const both = withMeasures(form, [...form.measures, 'avg_amount'])
    expect(buildQuestion(both).select.map(({ key }) => key)).toEqual(['region', 'sum_amount', 'avg_amount', 'avg_amount_2'])
    const moved = distinctSlotKeys({ ...both, rows: ['avg_amount'] }, both)
    expect(figure(moved).x).toBe('avg_amount_3')
    expect(figure(moved).series?.[1]).toMatchObject({ key: 'avg_amount', axis: 'right' })
    const reopened = readPanelForm({ ...panel, question: buildQuestion(moved), viz: figure(moved) })
    expect(buildQuestion(reopened)).toEqual(buildQuestion(moved))
    expect(changeAggregation(form, 'avg:amount', 'sum')).toBe(form)
  })

  it('retires a removed ranking, format, comparison and totals without erasing the dimension', () => {
    const removed = withMeasures(form, ['sum:amount'])
    expect(removed.order).toBeUndefined()
    expect(removed.limit).toBeUndefined()
    expect(removed.rightAxis).toEqual([])
    expect(removed.seriesTypes).toBeUndefined()
    expect(removed.labels).toEqual({ region: 'Market' })
    expect(removed.display.fields).toEqual({ region: { align: 'left' } })
    expect(removed.display.conditional).toEqual([])
    expect(removed.display.compare).toBeUndefined()
    expect(removed.display.totals).toBeUndefined()
    expect(form.order?.by).toBe('avg:amount')
  })

  it('keeps split combination charts editable and uses bars for a stacked split', () => {
    const split = { ...form, columns: ['channel'] }
    const viz = figure(split)
    expect(viz.split).toBe('channel')
    expect(viz.series?.map(({ type }) => type)).toEqual(['bar', 'line'])
    expect(figure({ ...split, stack: 'percent' }).series?.map(({ type }) => type)).toEqual(['bar', 'bar'])
    const line = { ...split, kind: 'line' as const, seriesTypes: { sum_amount: 'bar' as const } }
    const reopened = readPanelForm({ ...panel, question: buildQuestion(line), viz: figure(line) })
    expect(reopened.columns).toEqual(['channel'])
    expect(figure(reopened)).toEqual(figure(line))
    expect(figure({ ...split, kind: 'radar' }).split).toBeUndefined()
  })
})

describe('complete cross-page drafts', () => {
  it('isolates dashboard and panel drafts across account changes and restores only the returning reader', () => {
    dashboardDrafts.setReader('first')
    dashboardDrafts.set('group', 'private', { name: 'Private draft', description: '', body, baseVersion: 1 })
    dashboardDrafts.setPanel('group', 'private', 'one', { form: emptyForm('orders') })
    dashboardDrafts.setReader('second')
    expect(dashboardDrafts.get('group', 'private')).toBeNull()
    expect(dashboardDrafts.getPanel('group', 'private', 'one')).toBeNull()
    dashboardDrafts.setReader('first')
    expect(dashboardDrafts.get('group', 'private')?.name).toBe('Private draft')
    expect(dashboardDrafts.getPanel('group', 'private', 'one')).not.toBeNull()
  })
  it('name, description, body and baseVersion are isolated by space and written to sessionStorage', () => {
    const saved = dashboardDrafts.set('', 'test', { name: 'Edited name', description: 'Edited description', body, baseVersion: 3 })
    expect(dashboardDrafts.get('', 'test')).toEqual(saved)
    expect(dashboardDrafts.get('group', 'test')).toBeNull()
    expect(JSON.parse(sessionStorage.getItem('facetivo.dashboard.draft:::test')!)).toMatchObject({ name: 'Edited name', description: 'Edited description', baseVersion: 3 })
  })

  it('edits made while saving are not cleared by old requests, which update only baseVersion', () => {
    const first = dashboardDrafts.set('', 'test', { name: 'First', description: '', body, baseVersion: 3 })
    const second = dashboardDrafts.set('', 'test', { name: 'Newer', description: 'Typing while saving', body, baseVersion: 3 })
    expect(dashboardDrafts.saved('', 'test', first.revision, 4)).toBe(false)
    expect(dashboardDrafts.get('', 'test')).toMatchObject({ ...second, baseVersion: 4 })
    expect(dashboardDrafts.saved('', 'test', second.revision, 5)).toBe(true)
    expect(dashboardDrafts.get('', 'test')).toBeNull()
  })

  it('unapplied Explore forms can also be restored across navigation', () => {
    const draft = { form: { ...emptyForm('orders'), title: 'Unsaved panel' } }
    dashboardDrafts.setPanel('', 'test', 'one', draft)
    expect(dashboardDrafts.getPanel('', 'test', 'one')).toEqual(draft)
    dashboardDrafts.clearPanel('', 'test', 'one')
    expect(dashboardDrafts.getPanel('', 'test', 'one')).toBeNull()
  })

  it('restores an unapplied dataset panel after refresh', () => {
    const draft = { form: emptyForm('orders'), baseVersion: 1 }
    sessionStorage.setItem('facetivo.dashboard.draft:::test:panel:restored', JSON.stringify(draft))
    expect(dashboardDrafts.getPanel('', 'test', 'restored')).toEqual(draft)
    dashboardDrafts.clearPanel('', 'test', 'restored')
  })

  it('corrupt sessionStorage data does not enter the editor', () => {
    sessionStorage.setItem('facetivo.dashboard.draft:::broken', JSON.stringify({ name: 'Broken', description: '', body: { panels: [null] }, baseVersion: 1, revision: 1 }))
    expect(dashboardDrafts.get('', 'broken')).toBeNull()
  })
})

describe('custom weekly dimensions', () => {
  it.each(['ordered_at', 'customer.ordered_at'])('keeps the original field, timezone and alias after reopening %s', (path) => {
    const form = { ...emptyForm('orders'), timezone: 'Asia/Shanghai', rows: [path + '@week'], measures: [ROW_COUNT],
      dimensionAliases: { [path + '@week']: 'period' }, weekStarts: { [path]: '6' } }
    const question = buildQuestion(form)
    const bucket = question.select[0].expr
    expect(dimensionFieldOf(bucket)).toEqual({ path, grain: 'week', weekStart: '6' })
    expect(bucket.fn).toBe('date_sub')
    expect(bucket.args?.[1].value).toBe('2')
    expect(bucket.args?.[2].args?.[1].args?.[2].zone).toBe('Asia/Shanghai')
    expect(question.order?.[0].expr).toEqual(bucket)
    const saved = { ...panel, timezone: form.timezone, question, viz: figure(form) }
    expect(isDashboardBody({ ...body, panels: [saved] })).toBe(true)
    const reopened = readPanelForm(saved)
    expect(reopened).toMatchObject({ weekStarts: form.weekStarts, dimensionAliases: form.dimensionAliases, rows: form.rows })
    expect(buildQuestion(reopened)).toEqual(question)
    expect(panelQueryShape(reopened)).not.toBe(panelQueryShape({ ...reopened, weekStarts: undefined }))
    expect(isPanelForm({ ...reopened, weekStarts: { [path]: '8' } })).toBe(false)
    const modified = structuredClone(bucket)
    modified.args![1] = { kind: 'literal', type: 'number', value: '3' }
    expect(dimensionFieldOf(modified)).toBeUndefined()
  })

  it('leaves Monday and other grains as ordinary column buckets', () => {
    const form = { ...emptyForm('orders'), rows: ['ordered@week'], measures: [ROW_COUNT] }
    const iso = buildQuestion(form)
    expect(buildQuestion({ ...form, weekStarts: { ordered: '1' } })).toEqual(iso)
    expect(iso.select[0].expr).toEqual({ kind: 'column', name: 'ordered', grain: 'week' })
    expect(buildQuestion({ ...form, rows: ['ordered@month'], weekStarts: { ordered: '6' } }).select[0].expr)
      .toEqual({ kind: 'column', name: 'ordered', grain: 'month' })
  })
})
