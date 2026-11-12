import { parseChartSpec, type PanelFormat } from './spec'
import { panelNumberFormat } from '@console/lib/number-format'
import { asChartPanel, buildQuestion, readPanelForm } from '../pages/dashboards/dashboard'
import type { DashboardPanel } from '@console/types'

function equal(actual: unknown, expected: unknown, label: string) {
  if (JSON.stringify(actual) !== JSON.stringify(expected)) throw new Error(`${label}: ${JSON.stringify(actual)} != ${JSON.stringify(expected)}`)
}
function check(value: unknown, label: string) { if (!value) throw new Error(label) }
function parsed(format: unknown): PanelFormat | undefined {
  const result = parseChartSpec(JSON.stringify({ sql: 'SELECT total_spend AS spend, roas FROM ads', viz: { type: 'table' }, format }))
  if (!result.ok) throw new Error(result.problem)
  return result.spec.panels[0].format
}
const format: PanelFormat = {
  decimals: 2,
  fields: {
    spend: { unit: 'currency', currency: 'USD', decimals: 0 },
    roas: { unit: 'percent', scale: 'ratio', decimals: 1 },
    cpi: { unit: 'currency', currency: 'USD', decimals: 2, fixedDecimals: true },
    change: { unit: 'percent', scale: 'percent', sign: 'always', direction: 'increaseGood' },
  },
}
equal(parsed(format), format, 'panel format survives chart fence parsing')
equal(parsed({ unit: 'currency', currency: 'usd', decimals: '2' }), { unit: 'currency', decimals: 2, currency: 'USD' }, 'legacy panel settings preserve parsing behavior')
equal(parsed({ unit: 'pp', scale: 'ratio', decimals: 1, fixedDecimals: true, sign: 'always' }),
  { unit: 'pp', decimals: 1, fixedDecimals: true, sign: 'always', scale: 'ratio' }, 'new panel default settings parse')
for (const invalid of [
  { fields: [] }, { fields: null }, { fields: { spend: null } }, { fields: { spend: [] } },
  { fields: { spend: { numerator: 'revenue', denominator: 'spend' } } },
  { fields: { spend: { current: 'now', baseline: 'before' } } },
  { fields: { spend: { totals: 'sum' } } }, { fields: { spend: { fields: {} } } },
  { fields: { spend: { decimals: 7 } } }, { fields: { spend: { fixedDecimals: 'yes' } } },
  { fields: { spend: { currency: 'BAD_CODE' } } }, { fields: { spend: { unit: 'currency', scale: 'ratio' } } },
  { sign: 'invalid' }, { unit: 'none', scale: 'ratio' },
]) {
  const result = parseChartSpec(JSON.stringify({ sql: 'SELECT total_spend AS spend FROM ads', format: invalid }))
  check(!result.ok, `invalid display settings accepted: ${JSON.stringify(invalid)}`)
  if (!result.ok && invalid.fields && !Array.isArray(invalid.fields)) check(result.problem.includes('format.fields['), 'field error identifies column')
}
const prototypeKey = parsed(JSON.parse('{"fields":{"__proto__":{"unit":"percent"},"constructor":{"decimals":0}}}'))
equal(panelNumberFormat(prototypeKey, '__proto__'), { unit: 'percent' }, 'returned key is an own property even when named __proto__')
equal(panelNumberFormat(prototypeKey, 'constructor'), { decimals: 0 }, 'constructor can be a returned alias, not an inherited default')

const question = {
  select: [
    { expr: { kind: 'column', name: 'day' }, key: 'day' },
    { expr: { kind: 'call', fn: 'sum', args: [{ kind: 'column', name: 'spend' }] }, key: 'spend' },
  ], group: [1],
}
const panel: DashboardPanel = { id: 'formatted', dataset: 'ads', question, viz: { kind: 'line', x: 'day', series: [{ key: 'spend', type: 'line', axis: 'left' }] }, x: 0, y: 0, w: 6, h: 8, format }
const form = readPanelForm(panel)
equal(form.format, format, 'dataset panel keeps display settings on edit')
equal(asChartPanel(panel).format, format, 'dashboard renderer receives the original panel settings')
const before = buildQuestion(form)
const after = buildQuestion({ ...form, format: { unit: 'currency', currency: 'EUR', fields: { spend: { decimals: 5 } } } })
equal(before, after, 'editing format never changes dataset query')
const sql = { ...panel, dataset: undefined, question: undefined, sql: 'SELECT total_spend AS spend, roas FROM ads' }
equal(readPanelForm(sql).format, format, 'SQL panel keeps display settings on edit')
console.log('Panel-only format parsing, query independence and roundtrip regressions passed')
