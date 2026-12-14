import type { I18n, MessageKey } from '@console/i18n'
import type { DatasetColumn, DatasetSQLCapability } from '@console/types'
import { allFieldNodes, datasetFieldNodes, fieldDisplayName, type DatasetFieldNode } from './fieldMetadata'

// Keep the editor's existing P90 spec readable in saved local drafts.
export const DISTINCT_COUNT = 'count distinct'
export const percentileFn = (share: string) => share === '0.9' ? 'percentile' : `percentile(${share})`
export const measurePercentile = (fn: string) => fn === 'percentile' ? '0.9' : /^percentile\(([\d.e+-]+)\)$/.exec(fn)?.[1]
export const percentileName = (share: string) => `P${Number((Number(share) * 100).toPrecision(14))}`
export const PERCENTILES = ['0.25', '0.5', '0.75', '0.9', '0.95', '0.99'].map(percentileFn)

const labels: Partial<Record<string, MessageKey>> = {
  col: 'dashboards.aggregateRaw', count: 'dashboards.aggregateCount', [DISTINCT_COUNT]: 'dashboards.aggregateCountDistinct',
  sum: 'dashboards.aggregateSum', avg: 'dashboards.aggregateAvg', max: 'dashboards.aggregateMax', min: 'dashboards.aggregateMin',
}

export function aggregationLabel(fn: string, t: I18n['t']) {
  const share = measurePercentile(fn)
  if (share) return percentileName(share)
  const key = labels[fn]
  return key ? t(key) : ''
}

export function aggregations(numeric: boolean, percentiles: boolean) {
  return numeric ? ['sum', 'avg', 'max', 'min', 'count', DISTINCT_COUNT, ...(percentiles ? PERCENTILES : [])] : ['count', DISTINCT_COUNT]
}

export function countStarOnly(functions?: DatasetSQLCapability[]) {
  return functions?.some((one) => one.name === 'count' && one.signature === 'count(*)') ?? false
}

export function fieldAggregations(numeric: boolean, functions?: DatasetSQLCapability[]) {
  // Local tables advertise only COUNT(*) and cannot count a column or calculate a percentile.
  const supported = (name: string) => functions?.some((one) => one.name === name) ?? true
  return aggregations(numeric, supported('percentile')).filter((fn) => {
    if (fn === DISTINCT_COUNT || fn === 'count') {
      return supported('count') && !countStarOnly(functions)
    }
    return measurePercentile(fn) || supported(fn)
  })
}

export function aggregateSQL(fn: string, field: string) {
  const share = measurePercentile(fn)
  if (share) return `PERCENTILE(${field}, ${share})`
  if (fn === DISTINCT_COUNT) return `COUNT(DISTINCT ${field})`
  return `${fn.toUpperCase()}(${field})`
}

/** A direct SQL reference requires a scalar field with a named path, including Struct members. */
export function formulaFields(columns: DatasetColumn[], usage: 'dimension' | 'filterable' | 'aggregatable') {
  return allFieldNodes(datasetFieldNodes(columns)).filter((node): node is DatasetFieldNode & { sql: string; names: string[] } =>
    Boolean(node.sql && node.names && node.column[usage] && isFormulaField(node)))
}

export function isFormulaField(node: DatasetFieldNode) {
  return Boolean(node.sql && node.column.name.trim() &&
    ['text', 'number', 'boolean', 'date', 'time', 'datetime', 'instant'].includes(node.column.dataType))
}

export function fieldChoice(node: DatasetFieldNode, defaultLocale: string, locale: string) {
  const label = fieldDisplayName(node.column, defaultLocale, locale)
  return { value: node.path, label: node.depth ? `${label} · ${node.path}` : label, keywords: node.path }
}
