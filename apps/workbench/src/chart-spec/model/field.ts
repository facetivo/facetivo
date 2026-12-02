import type { DatasetColumnShape, DatasetQueryModel, DatasetShape } from '@console/types'

const scalarTypes = ['text', 'number', 'boolean', 'date', 'datetime', 'instant', 'time']

export function isScalarField(type: string): boolean {
  return scalarTypes.includes(type)
}

export function isNestedField(path: string): boolean {
  return /[.\[]/.test(path)
}

export interface MapKey { type: string; value: string }

type PathPart = string | MapKey

export function mapKeySuffix({ type, value }: MapKey): string {
  // Keep the delimiters of the editor's measure and grain specs out of the reference.
  const literal = JSON.stringify(value).replaceAll(':', '\\u003a').replaceAll('@', '\\u0040')
  return `[${type === 'text' ? '' : `${type} `}${literal}]`
}

function pathParts(path: string): PathPart[] | undefined {
  const token = /(?:\.([^.[\]]+)|\[(?:([a-z]+) )?("(?:[^"\\]|\\.)*")\])/y
  const root = /^[^.[\]]*/.exec(path)![0]
  const parts: PathPart[] = [root]
  for (let offset = root.length; offset < path.length; offset = token.lastIndex) {
    token.lastIndex = offset
    const match = token.exec(path)
    if (!match) return
    if (match[1] !== undefined) parts.push(match[1])
    else {
      try {
        const type = match[2] ?? 'text'
        if (!isScalarField(type)) return
        parts.push({ type, value: JSON.parse(match[3]) })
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
  const [name, ...fields] = pathParts(path) ?? [path]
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

export function dimensionFieldOf(expr: DatasetQueryModel | undefined): { path: string; grain?: string } | undefined {
  const path = fieldPathOf(expr)
  if (path) return { path, grain: expr?.grain }
  if (expr?.kind !== 'call' || expr.fn !== 'date_trunc' || expr.args?.length !== 2) return
  const [grain, value] = expr.args
  const field = fieldPathOf(value)
  if (field && grain.kind === 'literal' && grain.type === 'text' && grain.value) return { path: field, grain: grain.value }
}

export function describeField(shape: DatasetShape | undefined, path: string) {
  const parts = pathParts(path)
  const steps: { column: DatasetColumnShape; key?: MapKey }[] = []
  let columns = shape?.columns
  let parent: DatasetColumnShape | undefined
  for (const part of parts ?? []) {
    if (typeof part === 'string') {
      parent = columns?.find((one) => one.name === part)
      if (!parent) return []
      steps.push({ column: parent })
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
  return describeField(shape, path).reduce((text, { column, key }) => key
    ? `${text}[${key.type === 'text' ? JSON.stringify(key.value) : key.value}]`
    : `${text ? `${text} › ` : ''}${label(column)}`, '') || path
}

export function fieldParents(path: string): string[] {
  const parents: string[] = []
  let parent = ''
  for (const part of pathParts(path) ?? []) {
    if (parent) parents.push(parent)
    parent = typeof part === 'string' ? (parent ? `${parent}.${part}` : part) : parent + mapKeySuffix(part)
  }
  return parents
}

// Map pickers can restore all the key selections implied by saved slots without storing a second copy.
export function mapKeysOf(paths: string[]): Map<string, MapKey[]> {
  const keys = new Map<string, MapKey[]>()
  for (const path of paths) {
    let parent = ''
    for (const part of pathParts(path) ?? []) {
      if (typeof part === 'string') {
        parent = parent ? `${parent}.${part}` : part
      } else {
        const entries = keys.get(parent) ?? []
        if (!entries.some((entry) => entry.type === part.type && entry.value === part.value)) keys.set(parent, [...entries, part])
        parent += mapKeySuffix(part)
      }
    }
  }
  return keys
}
