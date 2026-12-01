import type { DatasetColumn } from '@console/types'

type Field = Pick<DatasetColumn, 'dataType' | 'element' | 'key' | 'value'>

export const epochUnits = ['s', 'ms', 'us', 'ns'] as const

export function fieldType(field: Field): string {
  if (field.dataType === 'array' && field.element) {
    return `array<${field.element.dataType}>`
  }
  if (field.dataType === 'map' && field.key && field.value) {
    return `map<${field.key.dataType}, ${field.value.dataType}>`
  }
  return field.dataType
}

export function fieldPath(parent: string, name: string): string {
  if (/^[A-Za-z_][A-Za-z0-9_]*$/.test(name)) {
    return parent ? `${parent}.${name}` : name
  }
  return `${parent}[${JSON.stringify(name)}]`
}

export function timeEncoding(column: DatasetColumn): 'layout' | 'epoch' {
  const kind = column.format?.kind
  if (kind === 'layout' || kind === 'epoch') return kind
  return column.dataType === 'number' ? 'epoch' : 'layout'
}

export function timeFormat(column: DatasetColumn, kind: 'layout' | 'epoch'): DatasetColumn['format'] {
  const { layout, unit, ...rest } = column.format ?? {}
  return kind === 'epoch'
    ? { ...rest, kind, unit: epochUnits.some((option) => option === unit) ? unit : 's' }
    : { ...rest, kind, layout: typeof layout === 'string' ? layout : '' }
}
