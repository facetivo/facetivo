export type ReportMetricKind =
  | 'number' | 'spend' | 'install' | 'dailyInstall' | 'cpi'
  | 'roas' | 'ctr' | 'cvr' | 'retention' | 'change' | 'pp'
export type ReportPreset =
  | 'generic' | 'dailySpend' | 'roas' | 'regions' | 'ctrCvr'
  | 'products' | 'productRoas' | 'retention' | 'attainment'

export interface ReportMaturity {
  days: number
  ageField?: string
  dateField?: string
  matureField?: string
  asOf?: string
}

export interface ReportMetric {
  kind: ReportMetricKind
  stage?: 'D0' | 'D1' | 'D3' | 'D7'
  decimals?: number
  /** Ratios are converted to percentage points exactly once, before drawing or formatting. */
  scale?: 'ratio' | 'percent'
  direction?: 'CL' | 'CLi'
  source?: string
  numerator?: string
  denominator?: string
  current?: string
  baseline?: string
  /** The spend used to judge a comparison's base, not necessarily its own baseline value. */
  baselineSpend?: string
  newWhenZero?: boolean
  lowBaseThreshold?: number
  maturity?: ReportMaturity
  baselineMaturity?: ReportMaturity
  axis?: 'left' | 'right'
  color?: string
  labelPosition?: 'top' | 'bottom'
}

export interface ReportReference {
  series: string
  value: number
  label: string
  kind: 'target' | 'benchmark'
  color?: string
}

export interface PanelReport {
  preset: ReportPreset
  metrics: Record<string, ReportMetric>
  /** Visible table columns. Helper inputs can be returned by SQL without appearing in the table. */
  columns?: string[]
  dimensions?: string[]
  height?: number
  seriesOrder?: string[]
  product?: { idField: string; nameField: string }
  totalRow?: { field: string; value: string }
  totals?: Record<string, 'sum' | 'weighted'>
  references?: ReportReference[]
  attainment?: { actual: string; target: string }
}

export const REPORT_KINDS: ReportMetricKind[] = [
  'number', 'spend', 'install', 'dailyInstall', 'cpi', 'roas', 'ctr', 'cvr', 'retention', 'change', 'pp',
]
export const REPORT_PRESETS: ReportPreset[] = [
  'generic', 'dailySpend', 'roas', 'regions', 'ctrCvr', 'products', 'productRoas', 'retention', 'attainment',
]
export const REPORT_COLORS = ['#2E5F8A', '#E08A3C', '#4C9A5A', '#7FA8C9', '#A87CA0']
export const REGION_ORDER = ['欧美', '东南亚', '拉美', '中东', '其他']
export const REGION_COLORS = [...REPORT_COLORS.slice(0, 4), '#9AA7B8']

function object(value: unknown, path: string): Record<string, unknown> {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) throw new Error(`${path}: expected an object`)
  return value as Record<string, unknown>
}
function keys(value: Record<string, unknown>, allowed: string[], path: string) {
  for (const key of Object.keys(value)) if (!allowed.includes(key)) throw new Error(`${path}.${key}: unknown setting`)
}
function text(value: unknown, path: string) {
  if (typeof value !== 'string' || !value.trim()) throw new Error(`${path}: expected nonempty text`)
}
function number(value: unknown, path: string, min: number, max: number, integer = false) {
  if (typeof value !== 'number' || !Number.isFinite(value) || value < min || value > max || (integer && !Number.isInteger(value))) {
    throw new Error(`${path}: expected ${integer ? 'an integer' : 'a number'} from ${min} to ${max}`)
  }
}
function maturity(value: unknown, path: string) {
  const item = object(value, path)
  keys(item, ['days', 'ageField', 'dateField', 'matureField', 'asOf'], path)
  number(item.days, `${path}.days`, 1, 365, true)
  const fields = ['ageField', 'dateField', 'matureField'].filter((key) => item[key] !== undefined)
  if (fields.length !== 1) throw new Error(`${path}: choose exactly one of ageField, dateField, matureField`)
  for (const key of fields) text(item[key], `${path}.${key}`)
  if (item.asOf !== undefined) {
    text(item.asOf, `${path}.asOf`)
    if (!Number.isFinite(Date.parse(String(item.asOf)))) throw new Error(`${path}.asOf: invalid date`)
  }
}

/** Validate external configuration at the fence/editor boundary, not in every rendering branch. */
export function parseReport(value: unknown): { report?: PanelReport; problem?: string } {
  if (value === undefined) return {}
  try {
    const raw = object(value, 'report')
    keys(raw, ['preset', 'metrics', 'columns', 'dimensions', 'height', 'seriesOrder', 'product', 'totalRow', 'totals', 'references', 'attainment'], 'report')
    if (!REPORT_PRESETS.includes(raw.preset as ReportPreset)) throw new Error('report.preset: unknown preset')
    const metrics = object(raw.metrics, 'report.metrics')
    if (!Object.keys(metrics).length && raw.preset !== 'generic') throw new Error('report.metrics: configure at least one metric for this preset')
    for (const [key, value] of Object.entries(metrics)) {
      text(key, 'report.metrics key')
      const path = `report.metrics.${key}`
      const item = object(value, path)
      keys(item, ['kind', 'stage', 'decimals', 'scale', 'direction', 'source', 'numerator', 'denominator', 'current', 'baseline', 'baselineSpend', 'newWhenZero', 'lowBaseThreshold', 'maturity', 'baselineMaturity', 'axis', 'color', 'labelPosition'], path)
      if (!REPORT_KINDS.includes(item.kind as ReportMetricKind)) throw new Error(`${path}.kind: unknown metric type`)
      if (item.stage !== undefined && !['D0', 'D1', 'D3', 'D7'].includes(String(item.stage))) throw new Error(`${path}.stage: D0, D1, D3 or D7`)
      if (item.decimals !== undefined) {
        number(item.decimals, `${path}.decimals`, 0, 6, true)
        const fixed: Record<string, number> = { spend: 0, install: 0, dailyInstall: 0, cpi: 2, change: 0, pp: 1 }
        if (fixed[String(item.kind)] !== undefined && item.decimals !== fixed[String(item.kind)]) throw new Error(`${path}.decimals: this metric requires ${fixed[String(item.kind)]} places`)
        if (['roas', 'ctr', 'cvr', 'retention'].includes(String(item.kind)) && item.decimals !== 1 && item.decimals !== 2) throw new Error(`${path}.decimals: rates use 1 or 2 places`)
      }
      if (item.lowBaseThreshold !== undefined) number(item.lowBaseThreshold, `${path}.lowBaseThreshold`, 0, Number.MAX_SAFE_INTEGER)
      for (const field of ['source', 'numerator', 'denominator', 'current', 'baseline', 'baselineSpend']) if (item[field] !== undefined) text(item[field], `${path}.${field}`)
      for (const [field, choices] of Object.entries({ scale: ['ratio', 'percent'], direction: ['CL', 'CLi'], axis: ['left', 'right'], labelPosition: ['top', 'bottom'] })) {
        if (item[field] !== undefined && !choices.includes(String(item[field]))) throw new Error(`${path}.${field}: choose ${choices.join(' or ')}`)
      }
      if (item.color !== undefined && (typeof item.color !== 'string' || !/^#[\da-f]{6}$/i.test(item.color))) throw new Error(`${path}.color: use #RRGGBB`)
      if (item.newWhenZero !== undefined && typeof item.newWhenZero !== 'boolean') throw new Error(`${path}.newWhenZero: expected a boolean`)
      if (item.current !== undefined && item.baseline === undefined || item.baseline !== undefined && item.current === undefined) throw new Error(`${path}: current and baseline must be paired`)
      if (item.numerator !== undefined && item.denominator === undefined) throw new Error(`${path}: numerator requires denominator`)
      if (item.current !== undefined && item.numerator !== undefined) throw new Error(`${path}: comparison and division are different calculations`)
      if (item.current !== undefined && item.kind !== 'change' && item.kind !== 'pp') throw new Error(`${path}: comparisons use change or pp`)
      if (item.scale !== undefined && !['roas', 'ctr', 'cvr', 'retention', 'change', 'pp'].includes(String(item.kind))) throw new Error(`${path}.scale: only rates and percentage changes are scaled`)
      if ((item.newWhenZero !== undefined || item.lowBaseThreshold !== undefined || item.baselineSpend !== undefined || item.baselineMaturity !== undefined) && item.current === undefined) throw new Error(`${path}: base checks require current and baseline inputs`)
      if ((item.newWhenZero || item.lowBaseThreshold !== undefined) && item.baselineSpend === undefined) throw new Error(`${path}: new/low-base checks require baselineSpend in USD`)
      if (item.maturity !== undefined) maturity(item.maturity, `${path}.maturity`)
      if (item.baselineMaturity !== undefined) maturity(item.baselineMaturity, `${path}.baselineMaturity`)
    }
    if (raw.height !== undefined) number(raw.height, 'report.height', 220, 340, true)
    for (const field of ['columns', 'dimensions', 'seriesOrder']) {
      if (raw[field] === undefined) continue
      if (!Array.isArray(raw[field]) || !(raw[field] as unknown[]).length) throw new Error(`report.${field}: expected a nonempty list`)
      for (const item of raw[field] as unknown[]) text(item, `report.${field}`)
      if (new Set(raw[field] as unknown[]).size !== (raw[field] as unknown[]).length) throw new Error(`report.${field}: duplicate entry`)
    }
    for (const [field, names] of Object.entries({ product: ['idField', 'nameField'], totalRow: ['field', 'value'], attainment: ['actual', 'target'] })) {
      if (raw[field] === undefined) continue
      const item = object(raw[field], `report.${field}`)
      keys(item, names, `report.${field}`)
      for (const name of names) text(item[name], `report.${field}.${name}`)
    }
    if (raw.totals !== undefined) {
      for (const [key, method] of Object.entries(object(raw.totals, 'report.totals'))) {
        const metric = metrics[key] as ReportMetric | undefined
        if (!metric || !['sum', 'weighted'].includes(String(method))) throw new Error(`report.totals.${key}: name a configured metric and sum or weighted`)
        if (method === 'sum' && !['spend', 'install', 'number'].includes(metric.kind)) throw new Error(`report.totals.${key}: rates, averages and changes cannot be summed`)
        if (method === 'weighted' && (!metric.numerator || !metric.denominator)) throw new Error(`report.totals.${key}: weighted totals need numerator and denominator`)
      }
    }
    if (raw.references !== undefined) {
      if (!Array.isArray(raw.references)) throw new Error('report.references: expected a list')
      for (const value of raw.references) {
        const item = object(value, 'report.references')
        keys(item, ['series', 'value', 'label', 'kind', 'color'], 'report.references')
        text(item.series, 'report.references.series')
        text(item.label, 'report.references.label')
        if (!metrics[String(item.series)]) throw new Error('report.references.series: name a configured metric')
        number(item.value, 'report.references.value', -Number.MAX_SAFE_INTEGER, Number.MAX_SAFE_INTEGER)
        if (item.kind !== 'target' && item.kind !== 'benchmark') throw new Error('report.references.kind: target or benchmark')
        if (item.color !== undefined && (typeof item.color !== 'string' || !/^#[\da-f]{6}$/i.test(item.color))) throw new Error('report.references.color: use #RRGGBB')
      }
    }
    if (raw.preset === 'attainment') {
      if (!raw.attainment) throw new Error('report.attainment: actual and target are required')
      const pair = raw.attainment as { actual: string; target: string }
      if ((metrics[pair.actual] as ReportMetric)?.kind !== 'roas' || (metrics[pair.target] as ReportMetric)?.kind !== 'roas') throw new Error('report.attainment: actual and target must both be configured ROAS metrics')
    }
    if (raw.totalRow && raw.totals) throw new Error('report: choose a returned totalRow or calculated totals, not both')
    return { report: raw as unknown as PanelReport }
  } catch (error) {
    return { problem: (error as Error).message }
  }
}

export type ReportStatus = 'ready' | 'missing' | 'new' | 'lowBase' | 'immature'
export interface ReportValue {
  value: number | null
  status: ReportStatus
}
export type ReportRow = Record<string, unknown>

export function numeric(value: unknown): number | null {
  if (typeof value !== 'number' && typeof value !== 'string') return null
  if (typeof value === 'string' && !value.trim()) return null
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : null
}

function isMature(rule: ReportMaturity, row: ReportRow, now: number): boolean | null {
  if (rule.matureField) {
    const value = row[rule.matureField]
    return value === true || value === 'true' || value === 1 || value === '1' ? true
      : value === false || value === 'false' || value === 0 || value === '0' ? false : null
  }
  if (rule.ageField) {
    const age = numeric(row[rule.ageField])
    return age === null ? null : age >= rule.days
  }
  const raw = row[rule.dateField!]
  if (typeof raw !== 'string') return null
  const date = Date.parse(raw)
  const asOf = rule.asOf ? Date.parse(rule.asOf) : now
  return Number.isFinite(date) ? asOf - date >= rule.days * 86400000 : null
}

export function evaluateMetric(key: string, metric: ReportMetric, row: ReportRow, now = Date.now()): ReportValue {
  const missing: ReportValue = { value: null, status: 'missing' }
  const comparison = metric.kind === 'change' || metric.kind === 'pp'
  let immature = false
  for (const rule of [metric.maturity, metric.baselineMaturity]) {
    if (!rule) continue
    const mature = isMature(rule, row, now)
    if (mature === null) return missing
    if (!mature) immature = true
  }
  if (immature && comparison) return { value: null, status: 'immature' }
  const factor = metric.scale === 'ratio' ? 100 : 1
  let value = numeric(row[metric.source ?? key])
  if (metric.denominator) {
    const denominator = numeric(row[metric.denominator])
    if (denominator === null || denominator === 0) return missing
    if (metric.numerator) {
      const numerator = numeric(row[metric.numerator])
      if (numerator === null) return missing
      value = numerator / denominator
    }
  }
  if (metric.current && metric.baseline) {
    const current = numeric(row[metric.current])
    const baseline = numeric(row[metric.baseline])
    if (current === null || baseline === null) return missing
    const spend = metric.baselineSpend ? numeric(row[metric.baselineSpend]) : baseline
    if (spend === null) return missing
    if (metric.newWhenZero && spend === 0 && current > 0) return { value: null, status: 'new' }
    if (metric.lowBaseThreshold !== undefined && spend >= 0 && spend < metric.lowBaseThreshold) return { value: null, status: 'lowBase' }
    if (metric.kind === 'change') {
      if (baseline === 0) return missing
      value = (current - baseline) / Math.abs(baseline) * 100
    } else value = (current - baseline) * factor
  } else value = value === null ? null : value * factor
  if (value === null || !Number.isFinite(value)) return missing
  return { value, status: immature ? 'immature' : 'ready' }
}

export function metricUnit(metric: ReportMetric): 'usd' | 'percent' | 'pp' | 'number' {
  if (metric.kind === 'spend' || metric.kind === 'cpi') return 'usd'
  if (metric.kind === 'pp') return 'pp'
  return ['roas', 'ctr', 'cvr', 'retention', 'change'].includes(metric.kind) ? 'percent' : 'number'
}

/** Input is already normalized by evaluateMetric. Locale changes labels, never dollars or separators. */
export function reportFigure(value: unknown, metric?: ReportMetric, context: 'value' | 'label' | 'axis' = 'value'): string {
  const parsed = numeric(value)
  if (parsed === null) {
    if (metric || value === null || value === undefined || typeof value === 'number' || typeof value === 'string' && /^(\s*|NaN|undefined|null|[+-]?Infinity)$/.test(value)) return '-'
    return String(value)
  }
  const kind = metric?.kind ?? 'number'
  const defaults = { number: 2, spend: 0, install: 0, dailyInstall: 0, cpi: 2, roas: 2, ctr: 2, cvr: 2, retention: 2, change: 0, pp: 1 }
  const places = metric?.decimals ?? defaults[kind]
  const signed = kind === 'change' || kind === 'pp'
  const fixed = kind === 'cpi' || kind === 'pp' || context === 'label' && metric !== undefined && metricUnit(metric) === 'percent'
  const rounded = Number(parsed.toFixed(places))
  const body = new Intl.NumberFormat('en-US', {
    minimumFractionDigits: fixed ? places : 0,
    maximumFractionDigits: places,
    signDisplay: signed ? 'exceptZero' : 'auto',
  }).format(Object.is(rounded, -0) ? 0 : rounded)
  if (kind === 'spend' || kind === 'cpi') {
    if (context === 'label' && kind === 'spend') return body
    return parsed < 0 && rounded !== 0 ? `-$${body.replace(/^-/, '')}` : `$${body}`
  }
  if (kind === 'pp') return `${body}pp`
  return metric && metricUnit(metric) === 'percent' ? `${body}%` : body
}

export function reportTone(value: ReportValue, metric: ReportMetric): 'good' | 'bad' | undefined {
  if (value.status !== 'ready' || !value.value) return undefined
  const direction = metric.direction ?? (metric.kind === 'change' || metric.kind === 'pp' ? 'CL' : undefined)
  if (!direction) return undefined
  return (direction === 'CL' ? value.value > 0 : value.value < 0) ? 'good' : 'bad'
}

export function reportStatus(value: ReportValue, locale: string, days = 7): string | undefined {
  const zh = locale === 'zh'
  if (value.status === 'new') return zh ? '新增' : 'New'
  if (value.status === 'lowBase') return zh ? '低基数' : 'Low base'
  if (value.status === 'immature') return zh ? `未满${days}天` : `Under ${days} days`
  return undefined
}

export function metricInputs(key: string, metric: ReportMetric): string[] {
  const fields = [metric.numerator, metric.denominator, metric.current, metric.baseline, metric.baselineSpend]
  if (!metric.numerator && !metric.current) fields.push(metric.source ?? key)
  for (const rule of [metric.maturity, metric.baselineMaturity]) if (rule) fields.push(rule.ageField, rule.dateField, rule.matureField)
  return fields.filter((field): field is string => field !== undefined)
}
