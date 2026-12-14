import type { DatasetColumnShape, DatasetQueryModel, DatasetShape } from '@console/types'

const scalarTypes = ['text', 'number', 'boolean', 'date', 'datetime', 'instant', 'time']
export const EXPANDED_COUNT = '$expanded_rows'
export const EXPANDED_COUNT_KEY = 'expanded_row_count'
export const ROW_COUNT = '$rows'
export const ROW_COUNT_KEY = 'row_count'

// How a moment is stored decides what it can be cut into: a string can be sliced to a day or a
// month but a week is not a substring of anything, and a date has no hours. The server refuses the
// rest; offering them here would be offering a refusal.
export const GRAIN_CHOICES: Record<string, string[]> = {
  date: ['day', 'week', 'month', 'quarter', 'year'],
  datetime: ['hour', 'day', 'week', 'month', 'quarter', 'year'],
  instant: ['hour', 'day', 'week', 'month', 'quarter', 'year'],
  time: ['minute', 'hour'],
  text: ['day', 'month', 'year'],
  number: ['hour', 'day', 'week', 'month', 'quarter', 'year'],
}

export const GRAINS = {
  '': 'dashboards.grainRaw',
  minute: 'dashboards.grainMinute',
  hour: 'dashboards.grainHour',
  day: 'dashboards.grainDay',
  week: 'dashboards.grainWeek',
  month: 'dashboards.grainMonth',
  quarter: 'dashboards.grainQuarter',
  year: 'dashboards.grainYear',
} as const

/** Preserve the fraction when an existing panel uses a percentile outside the editor presets. */
export function percentileShare(expr: DatasetQueryModel): string | undefined {
  if (expr.kind !== 'call' || expr.fn !== 'percentile') return
  const fraction = expr.args?.[1]
  if (fraction?.kind !== 'literal' || fraction.type !== 'number' || !fraction.value?.trim()) return
  const share = Number(fraction.value)
  return share >= 0 && share <= 1 ? String(share) : undefined
}

export type MomentInput = 'date' | 'time' | 'datetime-local'

/** The input follows the stored value, independently of a chart's display grain. */
export function momentInput(field?: DatasetColumnShape): MomentInput {
  if (field?.type === 'datetime' || field?.type === 'instant') return 'datetime-local'
  if (field?.type === 'time') return 'time'
  if (field?.time && (field.type === 'number' || field.type === 'text')) {
    const layout = field.format?.layout
    if ((typeof layout === 'string' && /15|03/.test(layout)) || field.format?.unit) return 'datetime-local'
  }
  return 'date'
}

export function isScalarField(type: string): boolean {
  return scalarTypes.includes(type)
}

export function isNestedField(path: string): boolean {
  return /[.\[]/.test(path)
}

export interface MapKey { type: string; value: string }

const arrayElement = Symbol('array element')
type PathPart = string | MapKey | typeof arrayElement

export function arrayParents(path: string): string[] {
  return fieldParents(path).filter((parent) => path.slice(parent.length).startsWith('[]'))
}

export function mapKeySuffix({ type, value }: MapKey): string {
  // Keep the delimiters of the editor's measure and grain specs out of the reference.
  const literal = JSON.stringify(value).replaceAll(':', '\\u003a').replaceAll('@', '\\u0040')
  return `[${type === 'text' ? '' : `${type} `}${literal}]`
}

function pathParts(path: string): PathPart[] | undefined {
  const token = /(?:\.([^.[\]]+)|(\[\])|\[(?:([a-z]+) )?("(?:[^"\\]|\\.)*")\])/y
  const root = /^[^.[\]]*/.exec(path)![0]
  const parts: PathPart[] = [root]
  for (let offset = root.length; offset < path.length; offset = token.lastIndex) {
    token.lastIndex = offset
    const match = token.exec(path)
    if (!match) return
    if (match[1] !== undefined) parts.push(match[1])
    else if (match[2]) parts.push(arrayElement)
    else {
      try {
        const type = match[3] ?? 'text'
        if (!isScalarField(type)) return
        parts.push({ type, value: JSON.parse(match[4]) })
      } catch { return }
    }
  }
  return parts
}

export function mapShape(column: DatasetColumnShape): { key: string; value: DatasetColumnShape } | undefined {
  if (column.type === 'map' && column.key && column.value) return { key: column.key.type, value: column.value }
  const legacy = /^map<([^,]+),\s*(.+)>$/.exec(column.type)
  if (legacy) return { key: legacy[1], value: { ...column, keys: false, name: '', type: legacy[2] } }
}

export function fieldExpression(path: string): DatasetQueryModel {
  const parts = pathParts(path) ?? [path]
  const elementAt = parts.lastIndexOf(arrayElement)
  const name = elementAt < 0 ? parts[0] : parts.slice(0, elementAt + 1).reduce(appendPath, '')
  const fields = parts.slice(Math.max(0, elementAt) + 1).filter((part) => part !== arrayElement)
  return fields.reduce<DatasetQueryModel>((base, field) => typeof field === 'string'
    ? { kind: 'field', field, args: [base] }
    : { kind: 'index', args: [base, { kind: 'literal', ...field }] }, { kind: 'column', name: String(name) })
}

export function fieldPathOf(expr: DatasetQueryModel | undefined): string | undefined {
  if (expr?.kind === 'column') return expr.name
  if (expr?.kind === 'field' && expr.field && expr.args?.length === 1) {
    const base = fieldPathOf(expr.args[0])
    if (base) return `${base}.${expr.field}`
  }
  if (expr?.kind === 'index' && expr.args?.length === 2) {
    const base = fieldPathOf(expr.args[0])
    const key = expr.args[1]
    if (base && key.kind === 'literal' && key.type && isScalarField(key.type)) {
      return base + mapKeySuffix({ type: key.type, value: key.value ?? '' })
    }
  }
}

export interface DimensionField {
  path: string
  grain?: string
  weekStart?: string
}

/** Shift the chosen first day to ISO Monday, then shift the week boundary back. */
export function weekShift(weekStart?: string): number {
  return weekStart && /^[2-7]$/.test(weekStart) ? 8 - Number(weekStart) : 0
}

export function weekExpression(day: DatasetQueryModel, shift: number): DatasetQueryModel {
  const unit: DatasetQueryModel = { kind: 'literal', type: 'text', value: 'day' }
  const amount: DatasetQueryModel = { kind: 'literal', type: 'number', value: String(shift) }
  const moved: DatasetQueryModel = { kind: 'call', fn: 'date_add', args: [unit, amount, day] }
  const week: DatasetQueryModel = { kind: 'call', fn: 'date_trunc', args: [{ ...unit, value: 'week' }, moved] }
  return { kind: 'call', fn: 'date_sub', args: [unit, amount, week] }
}

function isUnit(expr: DatasetQueryModel | undefined, value: string) {
  return expr?.kind === 'literal' && expr.type === 'text' && expr.value === value
}

// Read only the symmetric calendar expression the editor writes. Other date arithmetic is
// not a grouping declaration and must not be flattened into a column on a subsequent edit.
function shiftedWeek(expr: DatasetQueryModel): DimensionField | undefined {
  const [unit, amount, week] = expr.args ?? []
  if (expr.args?.length !== 3 || !isUnit(unit, 'day') || amount?.kind !== 'literal' ||
    amount.type !== 'number' || !/^[1-6]$/.test(amount.value ?? '')) return
  if (week?.kind !== 'call' || week.fn !== 'date_trunc' || week.args?.length !== 2 || !isUnit(week.args[0], 'week')) return
  const moved = week.args[1]
  if (moved?.kind !== 'call' || moved.fn !== 'date_add' || moved.args?.length !== 3 || !isUnit(moved.args[0], 'day')) return
  const [, shift, day] = moved.args
  if (shift?.kind !== 'literal' || shift.type !== 'number' || shift.value !== amount.value) return
  const path = day?.kind === 'call' && day.fn === 'date_trunc' && day.args?.length === 2 && isUnit(day.args[0], 'day')
    ? fieldPathOf(day.args[1]) : day?.grain === 'day' ? fieldPathOf(day) : undefined
  if (path) return { path, grain: 'week', weekStart: String(8 - Number(amount.value)) }
}

export function dimensionFieldOf(expr: DatasetQueryModel | undefined): DimensionField | undefined {
  if (expr?.kind === 'call' && expr.fn === 'date_sub') return shiftedWeek(expr)
  const path = fieldPathOf(expr)
  if (path) return { path, grain: expr?.grain }
  if (expr?.kind !== 'call' || expr.fn !== 'date_trunc' || expr.args?.length !== 2) return
  const [grain, value] = expr.args
  const field = fieldPathOf(value)
  if (field && grain.kind === 'literal' && grain.type === 'text' && grain.value) return { path: field, grain: grain.value }
}

/** Keep timestamp precision for unbucketed instants. SQL drivers can return
 * both calendar dates and the start of a time bucket as midnight timestamps. */
export function calendarGrain(expr?: DatasetQueryModel, shape?: DatasetShape): string | undefined {
  const field = dimensionFieldOf(expr)
  if (!field) return
  if (field.grain) return ['year', 'quarter', 'month', 'week', 'day'].includes(field.grain) ? 'day' : field.grain
  return describeField(shape, field.path).at(-1)?.column.type === 'date' ? 'day' : undefined
}

export function describeField(shape: DatasetShape | undefined, path: string) {
  const parts = pathParts(path)
  const steps: { column: DatasetColumnShape; key?: MapKey; element?: boolean }[] = []
  let columns = shape?.columns
  let parent: DatasetColumnShape | undefined
  for (const part of parts ?? []) {
    if (typeof part === 'string') {
      parent = columns?.find((one) => one.name === part)
      if (!parent) return []
      steps.push({ column: parent })
    } else if (part === arrayElement) {
      if (parent?.type !== 'array' || !parent.element) return []
      parent = parent.element
      steps.push({ column: parent, element: true })
    } else {
      const map = parent && mapShape(parent)
      if (!map || map.key !== part.type) return []
      parent = map.value
      steps.push({ column: parent, key: part })
    }
    columns = parent.type === 'struct' ? parent.fields : undefined
  }
  return steps
}

export function fieldPathLabel(shape: DatasetShape | undefined, path: string, label: (column: DatasetColumnShape) => string): string {
  return describeField(shape, path).reduce((text, { column, key, element }) => key
    ? `${text}[${key.type === 'text' ? JSON.stringify(key.value) : key.value}]`
    : element ? `${text}[]`
    : `${text ? `${text} › ` : ''}${label(column)}`, '') || path
}

function appendPath(parent: string, part: PathPart): string {
  if (typeof part === 'string') return parent ? `${parent}.${part}` : part
  return parent + (part === arrayElement ? '[]' : mapKeySuffix(part))
}

export function fieldParents(path: string): string[] {
  const parents: string[] = []
  let parent = ''
  for (const part of pathParts(path) ?? []) {
    if (parent) parents.push(parent)
    parent = appendPath(parent, part)
  }
  return parents
}

// Map pickers can restore all the key selections implied by saved slots without storing a second copy.
export function mapKeysOf(paths: string[]): Map<string, MapKey[]> {
  const keys = new Map<string, MapKey[]>()
  for (const path of paths) {
    let parent = ''
    for (const part of pathParts(path) ?? []) {
      if (typeof part !== 'string' && part !== arrayElement) {
        const entries = keys.get(parent) ?? []
        if (!entries.some((entry) => entry.type === part.type && entry.value === part.value)) keys.set(parent, [...entries, part])
      }
      parent = appendPath(parent, part)
    }
  }
  return keys
}
