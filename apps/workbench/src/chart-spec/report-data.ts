import type { DatasetAnswer } from '@console/types'
import {
  evaluateMetric, metricInputs, numeric,
  type PanelReport, type ReportRow, type ReportValue,
} from '@console/lib/report'

export interface ReportData {
  answer: DatasetAnswer
  records: ReportRow[]
  values: Record<string, ReportValue>[]
  visible: string[]
  totalIndexes: Set<number>
  problems: string[]
}

export function prepareReport(answer: DatasetAnswer, report: PanelReport, now = Date.now()): ReportData {
  const problems: string[] = []
  if (report.totals && answer.truncated) problems.push('calculated totals require an untruncated answer; return a totalRow from the query instead')
  const has = (key: string) => answer.columns.includes(key)
  for (const [key, metric] of Object.entries(report.metrics)) {
    for (const input of metricInputs(key, metric)) if (!has(input)) problems.push(`${key}: missing input ${input}`)
  }
  for (const key of [report.product?.idField, report.product?.nameField, report.totalRow?.field, report.attainment?.actual, report.attainment?.target]) {
    if (key && !has(key) && !report.metrics[key]) problems.push(`missing input ${key}`)
  }
  const records = answer.rows.map((row) => Object.fromEntries(answer.columns.map((key, at) => [key, row[at]])))
  const totalIndexes = new Set<number>()
  records.forEach((row, at) => {
    if (report.totalRow && String(row[report.totalRow.field]) === report.totalRow.value) totalIndexes.add(at)
  })
  const values = records.map((row) => Object.fromEntries(Object.entries(report.metrics).map(([key, metric]) => [key, evaluateMetric(key, metric, row, now)])))
  if (report.totals) {
    const detail = records.filter((_, at) => !totalIndexes.has(at))
    const sum = (key: string) => {
      const input = detail.map((row) => numeric(row[key]))
      return input.some((value) => value === null) ? null : input.reduce<number>((total, value) => total + value!, 0)
    }
    const total: ReportRow = {}
    const result: Record<string, ReportValue> = {}
    for (const [key, method] of Object.entries(report.totals)) {
      const metric = report.metrics[key]
      if (method === 'weighted') {
        const immature = values.some((row) => row[key]?.status === 'immature')
        const unknownMaturity = (metric.maturity || metric.baselineMaturity) && values.some((row) => row[key]?.status === 'missing')
        total[metric.numerator!] = sum(metric.numerator!)
        total[metric.denominator!] = sum(metric.denominator!)
        result[key] = evaluateMetric(key, { ...metric, maturity: undefined, baselineMaturity: undefined }, total, now)
        if (unknownMaturity) result[key] = { value: null, status: 'missing' }
        else if (immature && result[key].value !== null) result[key].status = 'immature'
      } else {
        const input = values.map((row) => row[key])
        const value = input.some((one) => one.value === null) ? null : input.reduce((total, one) => total + one.value!, 0)
        result[key] = { value, status: value === null ? 'missing' : input.some((one) => one.status === 'immature') ? 'immature' : 'ready' }
      }
    }
    totalIndexes.add(records.length)
    records.push(total)
    values.push(result)
  }
  const columns = [...new Set([...answer.columns, ...Object.keys(report.metrics)])]
  const helpers = new Set(Object.entries(report.metrics).flatMap(([key, metric]) => metricInputs(key, metric).filter((input) => input !== key)))
  if (report.product) helpers.add(report.product.nameField)
  const visible = report.columns ?? columns.filter((key) => !helpers.has(key) || report.metrics[key] || report.dimensions?.includes(key) || key === report.product?.idField)
  for (const key of visible) {
    if (!columns.includes(key)) problems.push(`missing visible column ${key}`)
    if (key !== visible[0] && !report.dimensions?.includes(key) && !report.metrics[key] && records.some((row) => numeric(row[key]) !== null)) problems.push(`${key}: configure a metric or declare a dimension`)
  }
  const rows = records.map((row, at) => columns.map((key) => {
    if (report.metrics[key]) return values[at][key]?.value ?? null
    if (report.totals && totalIndexes.has(at) && key === visible[0]) return '合计'
    return row[key] ?? null
  }))
  return { answer: { ...answer, columns, rows }, records, values, visible, totalIndexes, problems: [...new Set(problems)] }
}

export function reportDrawingAnswer(data: ReportData, gaugeKey?: string): DatasetAnswer {
  const rows = data.answer.rows.filter((_, at) => !data.totalIndexes.has(at))
  if (gaugeKey) {
    const at = data.answer.columns.indexOf(gaugeKey)
    return { ...data.answer, columns: [gaugeKey], rows: rows.map((row) => [row[at]]) }
  }
  return { ...data.answer, rows }
}

export function productName(row: ReportRow, report: PanelReport): string {
  if (!report.product) return ''
  const id = row[report.product.idField]
  const name = row[report.product.nameField]
  return name === null || name === undefined || name === '' ? String(id ?? '-') : `${id ?? '-'} (${name})`
}
