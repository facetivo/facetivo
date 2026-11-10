import type { DatasetAnswer } from '@console/types'
import type { PanelReport, ReportMetric } from '@console/lib/report'
import { parseReport } from '@console/lib/report'
import { parseChartSpec, type ChartPanel } from './spec'
import { prepareReport, productName, reportDrawingAnswer } from './report-data'
import { attainmentRows, reportChartOption, reportChartProblems } from './report-option'
import type { Drawn } from './option'

const check = (condition: unknown, label: string) => { if (!condition) throw new Error(label) }
const equal = (actual: unknown, expected: unknown, label: string) => check(JSON.stringify(actual) === JSON.stringify(expected), `${label}: ${JSON.stringify(actual)}`)
const answer = (columns: string[], rows: unknown[][]): DatasetAnswer => ({ columns, rows, source: 'test', elapsedMs: 0, rowCount: rows.length, truncated: false })
const chart = (report: PanelReport, series: string[], extra: Partial<ChartPanel['viz']> = {}): ChartPanel => ({
  sql: 'select test', report,
  viz: { kind: 'line', x: 'date', series: series.map((key) => ({ key, type: 'line' })), ...extra },
})
const drawn: Drawn = { shape: 'cartesian', labels: [], series: [] }
const option = (panel: ChartPanel, input: DatasetAnswer) => {
  const data = prepareReport(input, panel.report!)
  const result = reportChartOption(drawn, panel, data, input.columns, 'zh', {})
  return { data, result, series: result.series as Record<string, any>[] }
}

const roas: PanelReport = { preset: 'roas', metrics: {
  d0: { kind: 'roas', stage: 'D0', scale: 'ratio' },
  d7: { kind: 'roas', stage: 'D7', scale: 'ratio', maturity: { days: 7, ageField: 'age' } },
}, references: [{ series: 'd7', value: 35, label: '目标', kind: 'target' }] }
const line = option(chart(roas, ['d0', 'd7']), answer(['date', 'd0', 'd7', 'age'], [['W1', .18, .30, 8], ['W2', .20, .32, 7], ['W3', .22, .34, 6]]))
equal(line.data.problems, [], 'helper fields hidden')
equal(line.data.visible, ['date', 'd0', 'd7'], 'helper age excluded')
equal((line.result.yAxis as { max: number }).max, 120, 'ROAS max floor')
equal(line.series[0].itemStyle.color, '#7FA8C9', 'D0 color')
equal(line.series[1].itemStyle.color, '#E08A3C', 'D7 color')
equal(line.series[0].smooth, .3, 'smooth lines')
equal(line.series[1].label.position, 'bottom', 'D7 bottom label')
equal(line.series[2].lineStyle.type, 'dashed', 'immature dashed segment')
equal(line.series[2].label.formatter({ dataIndex: 2 }), '34.00%*', 'immature star label')
equal(line.series[1].markLine.data[0].lineStyle, { type: 'dashed', width: 1.4, color: '#C0392B' }, 'target line standard')

const rates: PanelReport = { preset: 'ctrCvr', metrics: { ctr: { kind: 'ctr' }, cvr: { kind: 'cvr' } } }
const dual = option(chart(rates, ['cvr', 'ctr']), answer(['date', 'ctr', 'cvr'], [['W1', 2, 3]]))
equal(dual.series.map((one) => one.yAxisIndex), [1, 0], 'CTR/CVR reversed input still correct axes')
equal(dual.series[0].itemStyle.color, '#4C9A5A', 'CVR green')
equal(dual.series[1].itemStyle.color, '#2E5F8A', 'CTR blue')
equal(dual.series.map((one) => one.label.position), ['top', 'top'], 'both labels top')

const regions: PanelReport = { preset: 'regions', seriesOrder: ['spend'], metrics: { spend: { kind: 'spend' } } }
const regionPanel = chart(regions, ['spend'], { kind: 'bar', split: 'region' })
const region = option(regionPanel, answer(['date', 'region', 'spend'], [['W1', '其他', 250], ['W1', '欧美', 25]]))
equal(region.series.slice(0, 2).map((one) => one.name), ['欧美', '其他'], 'fixed region order')
equal(region.series[0].barWidth, '40%', 'region width')
equal(region.series[0].label.formatter({ dataIndex: 0 }), '25(9%)', 'region amount and share')
equal(region.series[2].data, [275], 'stack total')
equal(region.series[2].label.color, '#2E5F8A', 'total dark blue')
const invalid = prepareReport(answer(['date', 'region', 'spend'], [['W1', 'US', 25]]), regions)
check(reportChartProblems(regionPanel, invalid).some((problem) => problem.includes('region values')), 'reject unknown region categories')
const duplicate = prepareReport(answer(['date', 'region', 'spend'], [['W1', '欧美', 25], ['W1', '欧美', 30]]), regions)
check(reportChartProblems(regionPanel, duplicate).some((problem) => problem.includes('duplicate')), 'reject duplicate grain')

const mixed: PanelReport = { preset: 'generic', metrics: { spend: { kind: 'spend' }, roas: { kind: 'roas' } } }
const stack = option(chart(mixed, ['spend', 'roas'], { kind: 'bar', stack: 'stacked', series: [{ key: 'spend', type: 'bar' }, { key: 'roas', type: 'line' }] }), answer(['date', 'spend', 'roas'], [['W1', 100, 20]]))
equal(stack.series[2].data, [100], 'total excludes ROAS line')
check(reportChartProblems(chart({ ...mixed, metrics: { ...mixed.metrics, roas: { kind: 'roas', axis: 'left' } } }, ['spend', 'roas'])).some((one) => one.includes('incompatible')), 'reject unit conflict')

const retention = option(chart({ preset: 'retention', metrics: { d1: { kind: 'retention', stage: 'D1' }, d3: { kind: 'retention', stage: 'D3' }, d7: { kind: 'retention', stage: 'D7' } } }, ['d1', 'd3', 'd7']), answer(['date', 'd1', 'd3', 'd7'], [['W1', 40, 30, 20]]))
equal((retention.result.yAxis as { max: number }).max, 100, 'retention max100')
equal(retention.series.map((one) => one.itemStyle.color), ['#2E5F8A', '#4C9A5A', '#E08A3C'], 'retention stage colors')

const productReport: PanelReport = { preset: 'products', metrics: { spend: { kind: 'spend' } }, product: { idField: 'id', nameField: 'product' } }
const productData = prepareReport(answer(['date', 'id', 'product', 'spend'], [['W1', '123456', 'Example', 25]]), productReport)
equal(productData.answer.rows[0][1], '123456', 'raw ID retained')
equal(productName(productData.records[0], productReport), '123456 (Example)', 'product label only')

const attainment: PanelReport = { preset: 'attainment', metrics: { actual: { kind: 'roas', scale: 'ratio' }, target: { kind: 'roas', scale: 'percent' } }, attainment: { actual: 'actual', target: 'target' } }
const pair = chart(attainment, ['actual', 'target'])
const attainmentData = prepareReport(answer(['date', 'actual', 'target'], [['Product', .12, 15]]), attainment)
equal(attainmentRows(pair, attainmentData)[0].achieved, 80, 'attainment normalized both units')
const paired = option(pair, answer(['date', 'actual', 'target'], [['Product', .12, 15]]))
equal(paired.series.map((one) => one.itemStyle.color), ['#2E5F8A', '#C9D8E6'], 'actual and target paired bars')
const protectedActual: ReportMetric = { kind: 'roas', source: 'actual', denominator: 'spend' }
const invalidActual = { ...attainment, metrics: { ...attainment.metrics, actual: protectedActual } }
const invalidPair = chart(invalidActual, ['actual', 'target'])
equal(attainmentRows(invalidPair, prepareReport(answer(['date', 'actual', 'target', 'spend'], [['P', 12, 15, 0]]), invalidActual))[0].achieved, null, 'invalid metric not revived from raw data')

const totalReport: PanelReport = { preset: 'generic', metrics: { roas: { kind: 'roas', scale: 'ratio', numerator: 'revenue', denominator: 'spend', maturity: { days: 7, ageField: 'age' } } }, totals: { roas: 'weighted' } }
const total = prepareReport(answer(['date', 'revenue', 'spend', 'age'], [['W1', 10, 100, 8], ['W2', 40, 200, 8]]), totalReport)
equal(total.values[2].roas.value, 50 / 300 * 100, 'weighted total is ratio of sums')
const missingAge = prepareReport(answer(['date', 'revenue', 'spend', 'age'], [['W1', 10, 100, null]]), totalReport)
equal(missingAge.values[1].roas.status, 'missing', 'weighted total preserves unknown maturity')
check(parseReport({ ...attainment, metrics: { actual: attainment.metrics.actual } }).problem, 'attainment target requires metric')
const fence = parseChartSpec(JSON.stringify({ sql: 'select test', report: roas, viz: { type: 'line', x: 'date', series: [{ key: 'd0', type: 'line' }, { key: 'd7', type: 'line' }] } }))
check(fence.ok, 'fence report accepted')
if (fence.ok) equal(fence.spec.panels[0].report, roas, 'fence keeps full report')
check(reportChartProblems(chart(mixed, ['spend', 'roas'], { split: 'region' })).some((one) => one.includes('one metric')), 'dashboard rejects split with multiple metrics')
const radarReport: PanelReport = { preset: 'generic', metrics: { spend: { kind: 'spend' }, roas: { kind: 'roas' } } }
const radarPanel = chart(radarReport, ['spend', 'roas'], { kind: 'radar' })
const radarData = prepareReport(answer(['date', 'spend', 'roas'], [['A', 100, 10], ['B', 200, 20]]), radarReport)
const radarOption = reportChartOption({ shape: 'radar', indicators: ['A', 'B'], series: [{ name: 'spend', values: [100, 200] }, { name: 'roas', values: [10, 20] }] }, radarPanel, radarData, ['date', 'spend', 'roas'], 'zh', {})
const radarTooltip = (radarOption.tooltip as { formatter: (value: unknown) => string }).formatter
equal(radarTooltip({ name: 'spend', seriesIndex: 0, dataIndex: 0, value: [100, 200] }), 'spend: $100 / $200', 'radar one metric across dimensions')
equal(radarTooltip({ name: 'roas', seriesIndex: 0, dataIndex: 1, value: [10, 20] }), 'roas: 10% / 20%', 'radar ratio dimensions consistent')
const heatReport: PanelReport = { preset: 'generic', metrics: { d7: { kind: 'roas', maturity: { days: 7, ageField: 'age' } } } }
const heatPanel = chart(heatReport, ['d7'], { kind: 'heatmap', split: 'region' })
const heatData = prepareReport(answer(['date', 'region', 'd7', 'age'], [['A', '欧美', 30, 6]]), heatReport)
const heatOption = reportChartOption({ shape: 'matrix', rows: ['A'], columns: ['欧美'], cells: [30], kind: 'heatmap' }, heatPanel, heatData, heatData.answer.columns, 'zh', {})
check((heatOption.tooltip as { formatter: (value: unknown) => string }).formatter({ value: [0, 0, 30], dataIndex: 0 }).includes('未满7天'), 'heatmap retains immature badge')
const gaugeData = prepareReport(answer(['revenue', 'spend'], [[30, 200]]), { preset: 'generic', metrics: { roas: { kind: 'roas', numerator: 'revenue', denominator: 'spend', scale: 'ratio' } } })
equal(reportDrawingAnswer(gaugeData, 'roas').rows, [[15]], 'gauge selects normalized derived metric')
const pieTotal = prepareReport(answer(['region', 'spend'], [['A', 100], ['B', 200], ['Total', 300]]), { preset: 'generic', metrics: { spend: { kind: 'spend' } }, totalRow: { field: 'region', value: 'Total' } })
equal(reportDrawingAnswer(pieTotal).rows.length, 2, 'drawing excludes returned totals')
const truncated = prepareReport({ ...answer(['name', 'spend'], [['A', 100]]), truncated: true }, { preset: 'generic', metrics: { spend: { kind: 'spend' } }, totals: { spend: 'sum' } })
check(truncated.problems.some((one) => one.includes('untruncated')), 'never calculate total from truncated data')
console.log('Report chart, totals, fence and data-grain regressions passed')
