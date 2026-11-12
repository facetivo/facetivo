import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import type { DatasetAnswer } from '@console/types'
import type { NumberFormat, PanelNumberFormat } from '@console/lib/number-format'
import { numberTone, panelNumberFormat } from '@console/lib/number-format'
import { I18nProvider } from '@console/i18n'
import { dashboardFigure, figure } from './format'
import { chartOption, type Drawn } from './option'
import { drawingFormats, STANDARD_PALETTE, standardChartOption } from './style'
import { Number as NumberView } from './Number'
import { Table } from './Table'

function equal(actual: unknown, expected: unknown, label: string) {
  if (JSON.stringify(actual) !== JSON.stringify(expected)) throw new Error(`${label}: ${JSON.stringify(actual)} != ${JSON.stringify(expected)}`)
}
function check(ok: unknown, label: string) { if (!ok) throw new Error(label) }
const money: NumberFormat = { unit: 'currency', currency: 'USD', decimals: 0 }
const cpi: NumberFormat = { unit: 'currency', currency: 'USD', decimals: 2, fixedDecimals: true }
const percent: NumberFormat = { unit: 'percent', scale: 'ratio', decimals: 1 }
const count: NumberFormat = { decimals: 0 }
equal(dashboardFigure('47130', money, 'zh'), '$47,130', 'dollars and separators independent of interface language')
equal(dashboardFigure('1', cpi), '$1.00', 'fixed CPI decimals')
equal(dashboardFigure('0.125', percent), '12.5%', 'ratio converts only for display')
equal(dashboardFigure('12.5', { ...percent, scale: 'percent' }), '12.5%', 'percentage is not scaled twice')
equal(dashboardFigure('-0.025', { unit: 'pp', scale: 'ratio', decimals: 1 }), '-2.5pp', 'already calculated pp value gets its unit')
equal(dashboardFigure('5', { unit: 'percent', sign: 'always', decimals: 0 }), '+5%', 'already calculated positive change gets sign')
equal(dashboardFigure(0, { sign: 'always' }), '0', 'zero has no plus sign')
equal(dashboardFigure(null), '-', 'missing dash')
equal(dashboardFigure(Infinity), '-', 'non-finite dash')
equal(dashboardFigure('words'), 'words', 'text unchanged')
equal(figure(null), '', 'existing public formatter unchanged')
equal(numberTone(-5, { direction: 'decreaseGood' }), 'good', 'colors use returned change, not recalculated delta')

const answer: DatasetAnswer = {
  columns: ['day', 'renamed_spend', 'installs', 'cpi', 'roas'],
  rows: [['W1', '1200', 1100, '1.0909090909090909', '0.3']], rowCount: 1, truncated: false, elapsedMs: 0,
}
const panelFormat: PanelNumberFormat = { fields: { renamed_spend: money, installs: count, cpi, roas: percent } }
const before = JSON.stringify(answer)
const html = renderToStaticMarkup(createElement(I18nProvider, null, createElement(Table, { answer, headers: answer.columns, format: panelFormat })))
for (const text of ['$1,200', '1,100', '$1.09', '30%']) check(html.includes(text), `table uses panel format ${text}`)
const numeric = renderToStaticMarkup(createElement(NumberView, { value: answer.rows[0][1], format: panelNumberFormat(panelFormat, 'renamed_spend') }))
check(numeric.includes('$1,200'), 'number uses same panel settings')
const otherPanel = renderToStaticMarkup(createElement(I18nProvider, null, createElement(Table, { answer, headers: answer.columns, format: { fields: { renamed_spend: { decimals: 1, fixedDecimals: true } } } })))
check(otherPanel.includes('1,200.0') && !otherPanel.includes('$1,200'), 'same answer can have different independent panel formats')
equal(JSON.stringify(answer), before, 'React rendering cannot modify shared answer rows')

const cart: Drawn = { shape: 'cartesian', labels: ['W1'], series: [
  { name: 'Spend', type: 'bar', axis: 'left', values: [1200] },
  { name: 'ROAS', type: 'line', axis: 'right', values: [0.3] },
] }
const formats = drawingFormats(cart, { kind: 'bar', x: 'day', series: [{ key: 'renamed_spend', type: 'bar' }, { key: 'roas', type: 'line', axis: 'right' }] }, answer, panelFormat)
equal(formats, [money, percent], 'returned aliases use this panel format only')
const base = chartOption(cart, STANDARD_PALETTE)
const unchanged = JSON.stringify(base)
const styled = standardChartOption(base, cart, formats) as any
equal(styled.series[0].data, [1200], 'bar data unchanged')
equal(styled.series[1].data, [0.3], 'ratio remains fraction in series data')
equal(styled.series[1].label.formatter({ value: 0.3, dataIndex: 0 }), '30%', 'label only scales its text')
equal(styled.yAxis[1].axisLabel.formatter(0.3), '30%', 'axis uses same measure units')
check(styled.tooltip.formatter([{ axisValue: 'W1', seriesIndex: 0, seriesName: 'Spend', value: 1200 }, { seriesIndex: 1, seriesName: 'ROAS', value: 0.3 }]).includes('ROAS: 30%'), 'tooltip shares percent format')
equal(JSON.stringify(base), unchanged, 'wrapper leaves base option and data untouched')
const colored = standardChartOption(base, cart, [money, { ...percent, direction: 'increaseGood' }]) as any
equal(colored.series[1].label.formatter({ value: 0.3, dataIndex: 0 }), '{good|30%}', 'change color only decorates label')
equal(colored.series[1].data, base.series && (base.series as any[])[1].data, 'change color leaves ratio data intact')

const reordered: DatasetAnswer = { ...answer, columns: ['day', 'roas', 'renamed_spend'], rows: [['W1', '0.3', '1200']] }
const scatter: Drawn = { shape: 'points', points: [[1200, 0.3]], x: 'Spend', y: 'ROAS' }
const scatterFormats = drawingFormats(scatter, { kind: 'scatter', series: [{ key: 'renamed_spend', type: 'bar' }, { key: 'roas', type: 'bar' }] }, reordered, panelFormat)
equal(scatterFormats, [money, percent], 'scatter formatting follows selected keys, not answer column order')
const scatterOption = standardChartOption(chartOption(scatter, STANDARD_PALETTE), scatter, scatterFormats) as any
equal(scatterOption.tooltip.formatter({ value: [1200, 0.3] }), ': $1,200 / 30%', 'scatter formats each selected coordinate')
const split: Drawn = { shape: 'cartesian', labels: ['W1'], series: [
  { name: 'Channel A', type: 'bar', axis: 'left', values: [1200] },
  { name: 'Channel B', type: 'bar', axis: 'left', values: [1500] },
] }
equal(drawingFormats(split, { kind: 'bar', x: 'day', split: 'channel', series: [{ key: 'renamed_spend', type: 'bar' }] }, answer, panelFormat), [money, money], 'split series share the selected returned column format')
const radar: Drawn = { shape: 'radar', indicators: ['W1', 'W2'], series: [{ name: 'Spend', values: [1200, 1500] }, { name: 'ROAS', values: [0.3, 0.4] }] }
const radarOption = standardChartOption(chartOption(radar, STANDARD_PALETTE), radar, [money, percent]) as any
equal(radarOption.tooltip.formatter({ seriesIndex: 0, dataIndex: 1, name: 'ROAS', value: [0.3, 0.4] }), 'ROAS: 30% / 40%', 'radar values all use the same selected series format')
equal(panelNumberFormat({ unit: 'currency', currency: 'USD', fields: { roas: {} } }, 'roas'), {}, 'column override replaces defaults')
equal(panelNumberFormat(panelFormat, 'toString'), {}, 'unconfigured key cannot read object prototype')

const drawings: Drawn[] = [
  cart,
  { shape: 'slice', slices: [{ name: 'A', value: 20 }, { name: 'B', value: 30 }] },
  { shape: 'funnel', slices: [{ name: 'A', value: 20 }] },
  { shape: 'radar', indicators: ['Spend', 'Installs'], series: [{ name: 'A', values: [1200, 1100] }] },
  { shape: 'matrix', rows: ['A'], columns: ['B'], cells: [20], kind: 'heatmap' },
  { shape: 'matrix', rows: ['A'], columns: ['B'], cells: [20], kind: 'sankey' },
  { shape: 'points', points: [[0.3, 1200]], x: 'ROAS', y: 'Spend' },
  { shape: 'boxes', boxes: [{ name: 'A', stats: [1, 2, 3, 4, 5] }] },
  { shape: 'waterfall', labels: ['A'], values: [-1200] },
  { shape: 'gauge', value: 0.3, max: 1 },
  { shape: 'hierarchy', nodes: [{ name: 'A', value: 20 }] },
]
for (const drawing of drawings) {
  const source = chartOption(drawing, STANDARD_PALETTE) as any
  const old = JSON.stringify(drawing)
  const output = standardChartOption(source, drawing, [money]) as any
  equal(output.series.map((s: any) => s.data), source.series.map((s: any) => s.data), `${drawing.shape} data unchanged`)
  equal(output.series.map((s: any) => s.type), source.series.map((s: any) => s.type), `${drawing.shape} chart kinds unchanged`)
  equal(output.series.map((s: any) => s.min), source.series.map((s: any) => s.min), `${drawing.shape} minimum unchanged`)
  equal(output.series.map((s: any) => s.max), source.series.map((s: any) => s.max), `${drawing.shape} maximum unchanged`)
  equal(JSON.stringify(drawing), old, `${drawing.shape} input untouched`)
}
console.log('Unified Measure output formatting and unchanged-value regressions passed')
