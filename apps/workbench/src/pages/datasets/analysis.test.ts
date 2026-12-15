import { describe, expect, it } from 'vitest'
import { catalogs } from '@console/i18n/locales'
import type { I18n } from '@console/i18n'
import type { DatasetColumnShape, DatasetShape } from '@console/types'
import { fieldAggregations } from '@console/components/dataset/fields/aggregations'
import { comparisonValue } from '@console/components/dataset/fields/conditions'
import { parseChartSpec } from '../../chart-spec/model/spec'
import { buildQuestion, readPanelForm } from '../dashboards/model/dashboard'
import { analysisFields, analysisSource, buildAnalysis, changeAnalysisMetric, changeAnalysisWeekStart, defaultChoice, removeAnalysisMetric } from './analysis'

const t: I18n['t'] = (key) => catalogs.en.messages[key]
const i18n = { locale: 'en' as const, t }
const base: DatasetColumnShape = { name: 'region', type: 'text', labels: { en: 'Region', zh: '地区' },
  show: true, filter: true, aggregate: false, time: false }
const shape: DatasetShape = {
  name: 'Orders', slug: 'orders', defaultLocale: 'en', domainId: 'warehouse', resultMode: 'aggregate',
  columns: [
    base, { ...base, name: 'ordered', type: 'date', time: true, labels: { en: 'Date' } },
    { ...base, name: 'amount', labels: { en: 'Amount' }, type: 'number', show: false, aggregate: true },
    { ...base, name: 'private', show: false, filter: false },
    { ...base, name: 'line', type: 'struct', fields: [{ ...base, name: 'code' }] },
    { ...base, name: 'tags', type: 'array', element: { ...base, name: '' } },
  ],
  measures: [{ name: 'revenue', expression: 'SUM(private)', labels: { en: 'Net sales' } }],
  dataDefinitions: [
    { name: 'units', kind: 'metric', expression: 'SUM(hidden_units)', description: '', labels: { en: 'Units sold' } },
    { name: 'paid', kind: 'filter', expression: "status = 'paid'", description: '' },
  ],
}
const functions = ['sum', 'percentile', 'count', 'date_trunc'].map((name) => ({ name, signature: name + '(value)' }))
const fields = analysisFields(shape, functions, i18n)
const analyze = (choice: Partial<typeof defaultChoice>) => buildAnalysis(shape, fields, { ...defaultChoice, ...choice }, 'en')

describe('dataset analysis', () => {
  it('offers only eligible fields, without inheriting parent permissions or inventing capabilities', () => {
    expect(fields.dimensions.map((item) => item.value)).toEqual(['region', 'ordered', 'line.code'])
    expect(fields.metrics.map((item) => item.value)).toEqual(['$rows', 'measure:revenue', '@units', 'field:amount'])
    expect(fields.filters.map((item) => item.value)).toEqual(['paid'])
    expect(fieldAggregations(true, functions)).toContain('percentile(0.95)')
    expect(fieldAggregations(true, functions.filter(({ name }) => name !== 'percentile'))).toEqual(['sum', 'count', 'count distinct'])
    expect(fieldAggregations(false, functions)).toEqual(['count', 'count distinct'])
    const local = [{ name: 'count', signature: 'count(*)' }]
    expect(fieldAggregations(true, local)).toEqual([])
    expect(analysisFields({ ...shape, resultMode: 'detail' }, local, i18n).dimensions).toEqual([])
    expect(analysisFields(shape, local, i18n).dimensions[0].value).toBe('region')
  })

  it.each([
    ['previousWeek', '2026-12-05', '2026-12-11', '2026-12-07', '2026-12-13', '2026-12-14'],
    ['wtd', '2026-12-12', '2026-12-15', '2026-12-14', '2026-12-15', '2026-12-16'],
  ])('applies a changed week start to %s in analysis, SQL, documents and dashboard conditions', (rule, start, end, from, to, after) => {
    const now = new Date(2026, 11, 15, 9)
    const choice = { ...defaultChoice, dimension: 'ordered', grain: 'week', weekStart: '6',
      periods: [{ field: 'ordered', rule, values: [start, end, '1', '3', '5'] }] }
    const selected = changeAnalysisWeekStart(choice, '1', now)
    expect(selected.periods?.[0]).toEqual({ field: 'ordered', rule, values: [from, to, '1', '3', '5'] })
    const available = analysisFields(shape, [...functions, { name: 'date_diff', signature: '' }], i18n)
    const a = buildAnalysis(shape, available, selected, 'en')!
    expect(a.chart.sql).toContain(`"ordered" >= DATE '${from}' AND "ordered" < DATE '${after}'`)
    expect(a.panel.filters).toEqual([
      { field: 'ordered', op: 'range', values: [from, to] }, { field: 'ordered', op: 'weekday', values: ['1', '3', '5'] },
    ])
    expect(analysisSource(a, 'markdown', t)).toContain(from)
    expect(changeAnalysisWeekStart(selected, '6', now)).toEqual(choice)
  })

  it('keeps fixed dates, rolling weeks, other fields and historical dates when changing the week start', () => {
    const periods = [
      { field: 'ordered', values: ['2026-12-05', '2026-12-11'] },
      { field: 'another', values: ['2026-12-05', '2026-12-11'], rule: 'previousWeek' },
      { field: 'ordered', values: ['2026-12-09', '2026-12-15'], rule: 'last1w' },
    ]
    const choice = { ...defaultChoice, dimension: 'ordered', grain: 'week', weekStart: '6' }
    const now = new Date(2026, 11, 15, 9)
    for (const period of periods) {
      expect(changeAnalysisWeekStart({ ...choice, periods: [period] }, '1', now).periods).toEqual([period])
    }
    const old = { field: 'ordered', rule: 'previousWeek', values: ['2026-11-21', '2026-11-27', '4'] }
    expect(changeAnalysisWeekStart({ ...choice, periods: [old] }, '1', now).periods).toEqual([{ ...old, rule: undefined }])
  })

  it('uses the same Saturday boundary and weekday mask for dataset SQL, embedded charts and the editable question', () => {
    const options = [...functions, ...['date_sub', 'date_add', 'date_diff'].map((name) => ({ name, signature: name }))]
    const available = analysisFields(shape, options, i18n)
    const choice = { ...defaultChoice, dimension: 'ordered', grain: 'week', weekStart: '6',
      periods: [{ field: 'ordered', values: ['', '', '1', '2', '3', '4', '5'] }] }
    const a = buildAnalysis(shape, available, choice, 'en')!
    expect(a.chart.sql).toContain(`DATE_SUB('day', 2, DATE_TRUNC('week', DATE_ADD('day', 2, DATE_TRUNC('day', "ordered"))))`)
    expect(a.chart.sql).toContain(`DATE_DIFF('day', DATE_TRUNC('week', "ordered"), DATE_TRUNC('day', "ordered")) IN (0, 1, 2, 3, 4)`)
    expect(a.panel.filters).toEqual([{ field: 'ordered', op: 'weekday', values: choice.periods[0].values.slice(2) }])
    expect(readPanelForm({ ...a.panel, x: 0, y: 0, w: 4, h: 4, id: 'preview' })).toMatchObject({ weekStarts: { ordered: '6' } })
    expect(analysisSource(a, 'markdown', t)).toContain('DATE_SUB')
    expect(analysisSource(a, 'html', t)).toContain('DATE_DIFF')
    expect(buildAnalysis(shape, fields, choice, 'en')).toBeUndefined()
    expect(buildAnalysis(shape, available, { ...choice, periods: [{ field: 'ordered', values: ['', '', '0'] }] }, 'en')).toBeUndefined()
    expect(buildAnalysis(shape, available, { ...choice, weekStart: '9' }, 'en')).toBeUndefined()
  })

  it.each([
    { metric: 'field:private' }, { metric: 'field:amount', fn: 'avg' }, { dimension: 'amount' },
    { metric: 'measure:revenue', fn: 'sum' }, { filters: ['retired'] }, { grain: 'month' },
    { dimension: 'ordered', grain: 'minute' }, { dimension: 'region', grain: 'week' },
  ])('stops when a selection cannot be resolved against current permissions and functions %j', (selection) => {
    expect(analyze(selection)).toBeUndefined()
  })

  it('keeps time and weekday filters bound to the selected field when grouping changes', () => {
    const source = { ...shape, columns: [...shape.columns,
      { ...base, name: 'created', type: 'datetime' as const, time: true, show: false },
      { ...base, name: 'clock', type: 'time' as const, time: true, show: false }] }
    const columns = analysisFields(source, [...functions, { name: 'date_diff', signature: '' }], i18n)
    const periods = [
      { field: 'ordered', values: ['2026-11-01', '2026-11-30', '1', '2', '3', '4', '5'] },
      { field: 'created', values: ['2026-11-10T16:45', '2026-11-30'] },
      { field: 'clock', values: ['08:00', '17:20:03'] },
    ]
    const run = (dimension: string, dates = periods) => buildAnalysis(source, columns, { ...defaultChoice, dimension, periods: dates }, 'en')
    const grouped = run('region')!
    expect(grouped.chart.sql).toContain(`"ordered" >= DATE '2026-11-01' AND "ordered" < DATE '2026-12-01' AND DATE_DIFF`)
    expect(grouped.chart.sql).toContain(`"created" >= TIMESTAMP '2026-11-10 16:45:00' AND "created" < TIMESTAMP '2026-12-01 00:00:00'`)
    expect(grouped.chart.sql).toContain(`"clock" >= TIME '08:00:00' AND "clock" <= TIME '17:20:03'`)
    expect(grouped.panel.filters).toHaveLength(4)
    expect(grouped.panel.filters).toEqual(run('')!.panel.filters)
    expect(grouped.panel.filters).toEqual(run('ordered')!.panel.filters)
    expect(run('region', [{ field: 'region', values: ['2026-11-01', ''] }])).toBeUndefined()
    expect(run('region', [{ field: 'ordered', values: ['2026-11-01', '2026-10-31'] }])).toBeUndefined()
    expect(run('region', [{ field: 'ordered', values: ['', '2026-02-30'] }])).toBeUndefined()
    expect(run('region', [{ field: 'clock', values: ['', '', '1'] }])).toBeUndefined()
    expect(run('region', [...periods, periods[0]])).toBeUndefined()
  })

  it('resolves fixed conditions once for SQL, document code and editable panel filters', () => {
    const a = analyze({ filters: ['paid'], conditions: [
      { field: 'line.code', op: 'eq', value: "O'Reilly" },
      { field: 'amount', op: 'gte', value: '9007199254740993' },
      { field: 'ordered', op: 'lt', value: '2026-11-30' },
    ] })!
    expect(a.chart.sql).toContain(`WHERE @paid AND "line"."code" = 'O''Reilly' AND "amount" >= 9007199254740993 AND "ordered" < DATE '2026-11-30'`)
    expect(a.panel.filters).toEqual([
      { field: 'line.code', op: 'eq', values: ["O'Reilly"] },
      { field: 'amount', op: 'gte', values: ['9007199254740993'] },
      { field: 'ordered', op: 'lt', values: ['2026-11-30'] },
    ])
    expect(readPanelForm({ ...a.panel, x: 0, y: 0, w: 4, h: 4, id: 'preview' }).filters).toEqual(a.form.filters)
    expect(analysisSource(a, 'markdown', t)).toContain("O''Reilly")
    expect(analysisSource(a, 'html', t)).toContain('9007199254740993')
  })

  it('rejects missing values, unavailable fields and comparisons the type does not support', () => {
    for (const value of ['', '123x', '1e1000', '0x11']) expect(analyze({ conditions: [{ field: 'amount', op: 'eq', value }] })).toBeUndefined()
    expect(analyze({ conditions: [{ field: 'region', op: 'gte', value: '1' }] })).toBeUndefined()
    expect(analyze({ conditions: [{ field: 'private', op: 'eq', value: '1' }] })).toBeUndefined()
    expect(comparisonValue('date', '2026-02-29')).toBeUndefined()
    expect(comparisonValue('datetime', '2026-12-01T08:20')).toEqual({ sql: "TIMESTAMP '2026-12-01 08:20:00'", value: '2026-12-01 08:20:00' })
    expect(comparisonValue('time', '24:00')).toBeUndefined()
    expect(comparisonValue('boolean', '1')).toBeUndefined()
    expect(comparisonValue('boolean', 'false')).toEqual({ sql: 'FALSE', value: 'false' })
  })

  it('requires each shard key unless a definition or a supported fanout can supply it', () => {
    const sharded = { ...shape, shardKeys: ['region', 'ordered'] }
    const run = (choice: Partial<typeof defaultChoice>, shardFanout = false) =>
      buildAnalysis({ ...sharded, shardFanout }, fields, { ...defaultChoice, ...choice }, 'en')
    const region = { field: 'region', op: 'eq' as const, value: 'EMEA' }
    const date = { field: 'ordered', op: 'eq' as const, value: '2026-12-01' }
    expect(run({})).toBeUndefined()
    expect(run({ conditions: [region, date] })?.panel.filters).toHaveLength(2)
    expect(run({ conditions: [region], dimension: 'ordered' })).toBeUndefined()
    expect(run({ conditions: [region], dimension: 'ordered' }, true)).toBeDefined()
    expect(run({ conditions: [region], dimension: 'ordered', grain: 'month' }, true)).toBeUndefined()
    expect(run({ conditions: [region, { ...date, op: 'gte' }] })).toBeUndefined()
    expect(run({ filters: ['paid'] })).toBeDefined()
    expect(run({ filters: ['gone'] })).toBeUndefined()
    const distinct = { ...shape, shardKeys: ['amount'], shardFanout: true }
    const count = { ...defaultChoice, metric: 'field:amount', fn: 'count distinct' }
    expect(buildAnalysis(distinct, fields, count, 'en')).toBeDefined()
    expect(buildAnalysis(distinct, fields, { ...count, dimension: 'region' }, 'en')).toBeUndefined()
  })

  it('accepts only referenced conditions and sends the same intersection to all destinations', () => {
    const condition = { kind: 'filter' as const, name: 'east', expression: "region = 'east'", description: '' }
    const rule = { mode: 'all' as const, conditions: ['paid', 'east'] }
    const dataset = { ...shape, dataDefinitions: [
      { ...shape.dataDefinitions![0], requires: rule }, shape.dataDefinitions![1], condition,
    ] }
    const run = (filters: string[]) => buildAnalysis(dataset, analysisFields(dataset, functions, i18n),
      { ...defaultChoice, metric: '@units', filters, conditions: [{ field: 'region', op: 'eq', value: 'east' }] }, 'en')
    expect(run(['paid'])).toBeUndefined()
    const a = run(['paid', 'east', 'paid'])!
    expect(a.chart.sql).toContain('WHERE @paid AND @east AND "region"')
    expect(a.panel.question.definitionFilters).toEqual([{ name: 'paid' }, { name: 'east' }])
    expect(analysisSource(a, 'markdown', t)).toContain('WHERE @paid AND @east')
    expect(analysisSource(a, 'html', t)).toContain('WHERE @paid AND @east')
  })

  it('starts with a scalar count and keeps limits off ungrouped metrics', () => {
    const count = analyze({})!
    expect(count.chart.sql).toBe('SELECT COUNT(*) AS "row_count"\nFROM "orders"')
    expect(count.panel.viz.kind).toBe('number')
    expect(count.panel.question).not.toHaveProperty('limit')
    expect(parseChartSpec(JSON.stringify(count.chart)).ok).toBe(true)
    expect(analyze({ metric: 'measure:revenue' })?.chart.sql).toBe('SELECT "revenue" AS "revenue"\nFROM "orders"')
  })

  it('ranks by any measure and retains all series in a live document and an editable panel', () => {
    const choice = { ...defaultChoice, dimension: 'ordered', grain: 'month', metric: 'measure:revenue',
      additional: [{ metric: '$rows', fn: '' }, { metric: 'field:amount', fn: 'sum' }],
      order: { by: 'metric' as const, metricIndex: 1, desc: true } }
    const a = analyze(choice)!
    expect(a.chart.sql).toContain('ORDER BY 3 DESC')
    expect(a.panel.question.order).toEqual([{ expr: a.panel.question.select[2].expr, desc: true }])
    expect(a.chart.viz.series?.map((one) => one.key)).toEqual(a.panel.question.select.slice(1).map((item) => item.key))
    expect(parseChartSpec(JSON.stringify(a.chart)).ok).toBe(true)
    const reopened = readPanelForm({ ...a.panel, x: 0, y: 0, w: 6, h: 7, id: 'preview' })
    expect(buildQuestion(reopened)).toEqual(a.panel.question)
    expect(analysisSource(a, 'html', t)).toContain('"metricStart":1')
    expect(analyze(removeAnalysisMetric(choice, 0))?.chart.sql).toContain('ORDER BY 2 DESC')
    expect(analyze(removeAnalysisMetric(choice, 1))?.chart.sql).toContain('ORDER BY 1 DESC')
  })

  it('carries a mixed chart and two scales into a panel and document without changing the query', () => {
    const choice = { ...defaultChoice, dimension: 'ordered', grain: 'month', metric: 'measure:revenue',
      additional: [{ metric: '$rows', fn: '' }] }
    const bars = changeAnalysisMetric(choice, 0, { type: 'bar' })
    const combo = changeAnalysisMetric(bars, 1, { axis: 'right', type: 'line' })
    const a = analyze(combo)!
    const before = analyze(choice)!
    expect(a.chart.sql).toBe(before.chart.sql)
    expect(a.panel.question).toEqual(before.panel.question)
    expect(a.panel.viz).toMatchObject({ kind: 'bar', series: [
      { key: 'revenue', type: 'bar', axis: 'left' }, { key: 'row_count', type: 'line', axis: 'right' },
    ] })
    expect(a.chart.viz.series).toEqual(a.panel.viz.series)
    expect(parseChartSpec(JSON.stringify(a.chart)).ok).toBe(true)
    const reopened = readPanelForm({ ...a.panel, x: 0, y: 0, w: 6, h: 7, id: 'preview' })
    expect(reopened).toMatchObject({ kind: 'bar', rightAxis: ['row_count'], seriesTypes: { row_count: 'line' } })
    expect(analyze(removeAnalysisMetric(combo, 0))?.panel.viz.kind).toBe('line')
    expect(analyze(removeAnalysisMetric(bars, 0))?.panel.viz.kind).toBe('line')
  })

  it('keeps summary measures out of table dimensions and permits distinct aggregations on one field', () => {
    const amount = { metric: 'field:amount', fn: 'sum' }
    const a = analyze({ metric: 'measure:revenue', additional: [amount, { ...amount, fn: 'count' }] })!
    expect(a.chart.viz).toEqual({ type: 'table' })
    expect(parseChartSpec(JSON.stringify(a.chart)).ok).toBe(true)
    expect(a.chart.sql).toContain('COUNT("amount")')
    const reopened = readPanelForm({ ...a.panel, x: 0, y: 0, w: 6, h: 7, id: 'preview' })
    expect(reopened.rows).toEqual([])
    expect(buildQuestion(reopened)).toEqual(a.panel.question)
    expect(analyze({ ...amount, additional: [amount] })).toBeUndefined()
    expect(analyze({ ...amount, additional: [{ metric: 'field:private', fn: 'sum' }] })).toBeUndefined()
  })

  it('uses the same bounded, ordered aggregate for nested dimensions in SQL and the dashboard', () => {
    const a = analyze({ dimension: 'line.code', metric: 'field:amount', fn: 'percentile(0.95)', limit: 500 })!
    expect(a.chart.sql).toContain('SELECT "line"."code" AS "' + a.panel.viz.x + '", PERCENTILE("amount", 0.95) AS "p95_amount"')
    expect(a.chart.sql).toContain('GROUP BY 1\nORDER BY 2 DESC\nLIMIT 500')
    expect(a.panel.question.order).toEqual([{ expr: a.panel.question.select[1].expr, desc: true }])
    expect(a.panel.question.limit).toBe(500)
    const reopened = readPanelForm({ ...a.panel, x: 0, y: 0, w: 6, h: 7, id: 'preview' })
    expect(buildQuestion(reopened)).toEqual(a.panel.question)
    expect(a.headers[1]).toBe('P95 · Amount')
  })

  it('orders recent buckets and category ranks consistently in SQL and editable panels', () => {
    const recent = analyze({ dimension: 'ordered', grain: 'month', limit: 12 })!
    expect(recent.chart.sql).toContain('ORDER BY 1 DESC\nLIMIT 12')
    expect(recent.form.order).toEqual({ by: '', desc: true })
    const low = analyze({ dimension: 'ordered', metric: 'measure:revenue', order: { by: 'metric', desc: false }, limit: 8 })!
    expect(low.chart.sql).toContain('ORDER BY 2 ASC\nLIMIT 8')
    expect(low.panel.question.order).toEqual([{ expr: low.panel.question.select[1].expr, desc: false }])
    expect(analysisSource(low, 'markdown', t)).toContain('ORDER BY 2 ASC')
    expect(analysisSource(low, 'html', t)).toContain('ORDER BY 2 ASC')
    for (const limit of [0, -1, 1.5, 501, NaN]) expect(analyze({ dimension: 'region', limit })).toBeUndefined()
    expect(analyze({ limit: 0 })?.chart.sql).not.toContain('LIMIT')
  })

  it('keeps workspace references and a monthly time bucket editable across all destinations', () => {
    const a = analyze({ dimension: 'ordered', grain: 'month', metric: '@units', filters: ['paid'], order: { by: 'dimension', desc: false } })!
    expect(a.chart.sql).toBe([
      'SELECT DATE_TRUNC(\'month\', "ordered") AS "ordered_month", @units AS "definition_units"',
      'FROM "orders"', 'WHERE @paid', 'GROUP BY 1', 'ORDER BY 1 ASC', 'LIMIT 10',
    ].join('\n'))
    expect(a.panel.question).toMatchObject({
      select: [{ expr: { name: 'ordered', grain: 'month' } }, { expr: { kind: 'definition', name: 'units' } }],
      definitionFilters: [{ name: 'paid' }],
      order: [{ expr: { name: 'ordered', grain: 'month' }, desc: false }],
    })
    const md = analysisSource(a, 'markdown', t)
    const parsed = parseChartSpec(md.split('\n').slice(1, -1).join('\n'))
    expect(parsed).toMatchObject({ ok: true, spec: { panels: [{
      sql: a.chart.sql, domainId: 'warehouse', viz: { kind: 'line', x: 'ordered_month', series: [{ key: 'definition_units' }] },
    }] } })
    const html = analysisSource(a, 'html', t)
    expect(html).toContain('facetivo.ask(')
    expect(html).toContain('"domainId":"warehouse"')
    for (const source of [md, html]) {
      expect(source).not.toMatch(/hidden_units|private|status = 'paid'|revenue|"rows":|"objectId":/)
    }
  })

  it('quotes SQL identifiers, avoids colliding with the count alias, and escapes HTML script data', () => {
    const custom = { ...shape, slug: 'we"ird', columns: [{ ...base, name: 'row_count', labels: { en: '</script><b>Title</b>' } }] }
    const a = buildAnalysis(custom, analysisFields(custom, functions, i18n), { ...defaultChoice, dimension: 'row_count' }, 'en')!
    expect(a.chart.sql).toContain('COUNT(*) AS "row_count_2"\nFROM "we""ird"')
    expect(a.panel.viz.y).toBe('row_count_2')
    const html = analysisSource(a, 'html', t)
    expect(html.match(/<\/script>/g)).toHaveLength(1)
    expect(html).not.toContain('<b>')
    expect(html).toContain('\\u003c/script>')
    expect(html).not.toContain('innerHTML')
  })
})
