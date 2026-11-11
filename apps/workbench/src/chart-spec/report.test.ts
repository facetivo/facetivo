import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import type { DatasetAnswer } from '@console/types'
import type { PanelReport, ReportMetric } from '@console/lib/report'
import { parseReport } from '@console/lib/report'
import { parseChartSpec, type ChartPanel } from './spec'
import { prepareReport, productName, reportDrawingAnswer } from './report-data'
import { attainmentRows, reportChartOption, reportChartProblems, standardChartOption } from './report-option'
import type { Drawn } from './option'
import { dashboardFigure as figure } from './format'
import { Number as NumberView } from './Number'
import { ReportCell } from './ReportCell'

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

const spendAndCpi = option(chart({ preset: 'dailySpend', metrics: {
  spend: { kind: 'spend', axis: 'left' },
  cpi: { kind: 'cpi', numerator: 'spend', denominator: 'installs', axis: 'right' },
} }, ['spend', 'cpi'], { kind: 'bar', series: [{ key: 'spend', type: 'bar' }, { key: 'cpi', type: 'line', axis: 'right' }] }),
answer(['date', 'spend', 'installs'], [['W1', 1200, 1000]]))
equal(spendAndCpi.series.map((one) => one.type), ['bar', 'line'], 'daily spend keeps CPI on a line')
equal(spendAndCpi.series.map((one) => one.yAxisIndex), [0, 1], 'daily spend puts CPI on the right axis')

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
check(parseReport({ preset: 'generic', metrics: {} }).report, 'plain dashboard needs no metric rules')
equal(figure(12345.678), '12,345.68', 'existing panels use standard comma grouping')
equal(figure(null), '-', 'existing panels show missing values as a dash')
equal(figure(Number.POSITIVE_INFINITY), '-', 'existing panels do not display infinity')
equal(figure(1234, { unit: 'currency', currency: 'USD', decimals: 0 }, 'en'), '$1,234', 'existing unit configuration stays available')
check(renderToStaticMarkup(createElement(NumberView, { value: null })).includes('class="wb-chart-number-value fl">-'), 'plain number card styles missing values')
equal(renderToStaticMarkup(createElement(ReportCell, { literal: true, raw: Number.NaN, locale: 'en' })), '<span class="fl">-</span>', 'configured tables never show NaN in dimension cells')
const basic = standardChartOption({
  legend: { data: ['Installs'] }, xAxis: { type: 'category', data: ['W1'] }, yAxis: { type: 'value' },
  grid: { left: 10 }, tooltip: { trigger: 'axis' },
  series: [{ type: 'bar', name: 'Installs', data: [12345] }],
}, { shape: 'cartesian', labels: ['W1'], series: [{ name: 'Installs', type: 'bar', axis: 'left', values: [12345] }] })
equal(basic.color, ['#2E5F8A', '#E08A3C', '#4C9A5A', '#7FA8C9', '#A87CA0'], 'plain charts use standard palette')
equal((basic.series as Record<string, any>[])[0].itemStyle.borderRadius, [3, 3, 0, 0], 'plain charts use standard bar corners')
equal((basic.yAxis as { axisLabel: { formatter: (value: number) => string } }).axisLabel.formatter(12345), '12,345', 'plain axis uses standard formatting')
equal((basic.tooltip as { formatter: (params: unknown) => string }).formatter([{ axisValue: 'W1', seriesName: 'Installs', value: 12345 }]), 'W1<br>Installs: 12,345', 'plain tooltip uses standard formatting')
check((basic.tooltip as { backgroundColor: string }).backgroundColor.startsWith('rgba(31,78,121,'), 'plain tooltip uses deep blue')
const waterfall = standardChartOption({
  series: [{ type: 'bar', silent: true, itemStyle: { color: 'transparent' } }, { type: 'bar', data: [1200] }],
  tooltip: { trigger: 'axis' },
}, { shape: 'waterfall', labels: ['W1'], values: [-1200] })
const waterfallSeries = waterfall.series as Record<string, any>[]
equal(waterfallSeries[0].itemStyle.color, 'transparent', 'waterfall guide remains transparent')
equal(waterfallSeries[0].label.show, false, 'waterfall guide has no data label')
equal(waterfallSeries[1].label.formatter({ value: 1200, dataIndex: 0 }), '-1,200', 'waterfall label preserves decrease sign')
equal((waterfall.tooltip as { formatter: (value: unknown) => string }).formatter([
  { axisValue: 'W1', seriesIndex: 0, value: 0 }, { axisValue: 'W1', seriesIndex: 1, seriesName: 'Change', value: 1200, dataIndex: 0 },
]), 'W1<br>Change: -1,200', 'waterfall tooltip excludes guide and shows actual delta')
const pie = standardChartOption({ tooltip: { trigger: 'item' }, series: [{ type: 'pie' }] }, { shape: 'slice', slices: [{ name: 'A', value: 1234 }] })
equal((pie.tooltip as { formatter: (value: unknown) => string }).formatter({ name: 'A', value: 1234, percent: 40 }), 'A: 1,234 (40%)', 'pie tooltip keeps the slice percentage')
const heat = standardChartOption({ tooltip: { trigger: 'item' }, grid: {}, series: [{ type: 'heatmap' }] },
  { shape: 'matrix', rows: ['W1'], columns: ['Region'], cells: [1234], kind: 'heatmap' })
equal((heat.tooltip as { formatter: (value: unknown) => string }).formatter({ value: [0, 0, 1234] }), 'W1 / Region: 1,234', 'heatmap tooltip names both dimensions')
const sankey = standardChartOption({ tooltip: { trigger: 'item' }, series: [{ type: 'sankey' }] },
  { shape: 'matrix', rows: ['A'], columns: ['B'], cells: [1234], kind: 'sankey' })
const sankeyTooltip = (sankey.tooltip as { formatter: (value: unknown) => string }).formatter
equal(sankeyTooltip({ data: { source: 'A', target: 'B' }, value: 1234 }), 'A → B: 1,234', 'sankey link keeps both ends')
equal(sankeyTooltip({ name: 'A', data: { name: 'A' } }), 'A', 'sankey node does not invent a missing value')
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
