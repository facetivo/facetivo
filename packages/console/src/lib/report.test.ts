import { evaluateMetric, metricInputs, parseReport, reportFigure, reportStatus, reportTone, type ReportMetric } from './report.ts'

function equal(actual: unknown, expected: unknown, name: string) {
  if (JSON.stringify(actual) !== JSON.stringify(expected)) throw new Error(`${name}: ${JSON.stringify(actual)} != ${JSON.stringify(expected)}`)
}
const metric = (kind: ReportMetric['kind'], extra: Partial<ReportMetric> = {}): ReportMetric => ({ kind, ...extra })

for (const [value, kind, expected] of [
  [47130, 'spend', '$47,130'], [1.18, 'cpi', '$1.18'], [1, 'cpi', '$1.00'],
  [154495, 'install', '154,495'], [22071, 'dailyInstall', '22,071'],
  [17.62, 'roas', '17.62%'], [68.6, 'ctr', '68.6%'],
  [5, 'change', '+5%'], [-27, 'change', '-27%'],
  [-2.5, 'pp', '-2.5pp'], [2.5, 'pp', '+2.5pp'],
] as const) equal(reportFigure(value, metric(kind)), expected, `format ${kind}`)
for (const value of [null, undefined, NaN, Infinity, -Infinity, '', ' ', 'NaN', 'undefined', 'null', 'Infinity']) {
  equal(reportFigure(value), '-', `blank ${String(value)}`)
}
equal(reportFigure('US'), 'US', 'text preserved')
equal(reportFigure(-0.001, metric('change')), '0%', 'rounded zero has no sign')
equal(reportFigure(-12, metric('spend')), '-$12', 'negative money sign')
equal(reportFigure(12, metric('roas'), 'label'), '12.00%', 'chart labels fixed two places')
equal(reportFigure(47130, metric('spend'), 'label'), '47,130', 'spend bar label omits dollar')

const ratio = metric('roas', { numerator: 'revenue', denominator: 'spend', scale: 'ratio' })
equal(evaluateMetric('roas', ratio, { revenue: 17.62, spend: 100 }), { value: 17.62, status: 'ready' }, 'ratio computed once')
equal(evaluateMetric('roas', ratio, { revenue: 1, spend: 0 }), { value: null, status: 'missing' }, 'zero denominator')
equal(evaluateMetric('roas', ratio, { revenue: 1 }), { value: null, status: 'missing' }, 'missing denominator')
equal(evaluateMetric('roas', metric('roas', { scale: 'ratio' }), { roas: 0.1762 }).value, 17.62, 'precomputed ratio')
equal(evaluateMetric('change', metric('change', { scale: 'ratio' }), { change: 0.05 }).value, 5, 'precomputed change ratio')
const change = metric('change', { current: 'now', baseline: 'previous', baselineSpend: 'previous', newWhenZero: true, lowBaseThreshold: 100 })
equal(evaluateMetric('change', change, { now: 120, previous: 0 }).status, 'new', 'new takes priority')
equal(evaluateMetric('change', change, { now: 200, previous: 99 }).status, 'lowBase', 'low base suppressed')
equal(evaluateMetric('change', change, { now: 105, previous: 100 }).value, 5, 'threshold boundary')
equal(evaluateMetric('change', change, { now: 73, previous: 100 }).value, -27, 'relative decrease')
equal(evaluateMetric('change', metric('change', { current: 'now', baseline: 'previous' }), { now: 0, previous: 0 }).value, null, 'zero base no infinity')
equal(evaluateMetric('pp', metric('pp', { current: 'now', baseline: 'previous', scale: 'ratio' }), { now: 0.1, previous: 0.125 }).value!.toFixed(1), '-2.5', 'points difference')

const mature = metric('roas', { maturity: { days: 7, ageField: 'age' } })
equal(evaluateMetric('roas', mature, { roas: 12, age: 6 }), { value: 12, status: 'immature' }, 'immature value retained')
equal(evaluateMetric('roas', mature, { roas: 12, age: 7 }).status, 'ready', 'seven day boundary')
equal(evaluateMetric('roas', mature, { roas: 12 }).status, 'missing', 'missing maturity input')
equal(evaluateMetric('change', { ...change, maturity: { days: 7, ageField: 'age' } }, { now: 120, previous: 100, age: 6 }), { value: null, status: 'immature' }, 'immature comparison suppressed')
equal(evaluateMetric('change', { ...change, baselineMaturity: { days: 7, matureField: 'mature' } }, { now: 120, previous: 100, mature: false }).status, 'immature', 'baseline maturity')
equal(evaluateMetric('roas', metric('roas', { maturity: { days: 7, dateField: 'date', asOf: '2026-11-09T00:00:00Z' } }), { roas: 12, date: '2026-11-02T00:00:00Z' }).status, 'ready', 'date maturity fixed asOf')
equal(reportStatus({ value: null, status: 'new' }, 'zh'), '新增', 'localized badge')
equal(reportStatus({ value: null, status: 'lowBase' }, 'en'), 'Low base', 'english badge')
equal(reportTone({ value: 5, status: 'ready' }, metric('change')), 'good', 'CL default')
equal(reportTone({ value: 5, status: 'ready' }, metric('change', { direction: 'CLi' })), 'bad', 'inverse direction')
equal(reportTone({ value: -5, status: 'ready' }, metric('change', { direction: 'CLi' })), 'good', 'CPI decrease good')
equal(reportTone({ value: 0, status: 'ready' }, metric('change')), undefined, 'zero neutral')
equal(metricInputs('roas', ratio), ['revenue', 'spend'], 'calculation inputs not virtual output')

const valid = { preset: 'generic', metrics: { spend: { kind: 'spend' } } }
equal(parseReport(valid).report, valid, 'valid report roundtrip')
equal(parseReport({ ...valid, metrics: {} }).report, { ...valid, metrics: {} }, 'generic style needs no metric rule')
for (const report of [
  { ...valid, typo: true },
  { ...valid, height: 600 }, { ...valid, metrics: { spend: { kind: 'spend', decimals: -1 } } },
  { ...valid, metrics: { spend: { kind: 'spend', scale: 'ratio' } } },
  { ...valid, metrics: { change: { kind: 'change', lowBaseThreshold: 100 } } },
  { ...valid, metrics: { roas: { kind: 'roas', maturity: { days: 7 } } } },
  { ...valid, totals: { spend: 'weighted' } },
  { preset: 'attainment', metrics: { roas: { kind: 'roas' } } },
]) equal(Boolean(parseReport(report).problem), true, 'invalid config rejected')
console.log('Report formatting, exceptions and config validation passed')
