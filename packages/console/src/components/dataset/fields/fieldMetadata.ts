import type { DatasetColumn, DatasetColumnShape, DatasetDefinitionMetadata, DatasetDefinitionRef, DatasetMeasure, DatasetMeasureShape } from '@console/types'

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
  if (typeof column.format?.layout === 'string' && column.format.layout) return 'layout'
  if (typeof column.format?.unit === 'string' && column.format.unit) return 'epoch'
  return column.dataType === 'number' ? 'epoch' : 'layout'
}

export function formatExtras(format: DatasetColumn['format']) {
  return Object.fromEntries(Object.entries(format).filter(([key, value]) => {
    if (key === 'kind') return value !== 'layout' && value !== 'epoch'
    return !['layout', 'unit', 'tz'].includes(key) || typeof value !== 'string'
  }))
}

export function timeFormat(column: DatasetColumn, kind: 'layout' | 'epoch'): DatasetColumn['format'] {
  const { layout, unit, ...rest } = column.format ?? {}
  return kind === 'epoch'
    ? { ...rest, kind, unit: epochUnits.some((option) => option === unit) ? unit : 's' }
    : { ...rest, kind, layout: typeof layout === 'string' ? layout : '' }
}

/** A schema path identifies metadata. An executable SQL reference exists only for named fields. */
export type FieldRole = 'element' | 'key' | 'value'
export const fieldRoleLabels = {
  element: 'datasets.schemaElement', key: 'datasets.schemaKey', value: 'datasets.schemaValue',
} as const

export const fieldTypeLabels = {
  text: 'datasets.typeText', number: 'datasets.typeNumber', boolean: 'datasets.typeBoolean',
  date: 'datasets.typeDate', time: 'datasets.typeTime', datetime: 'datasets.typeDatetime', instant: 'datasets.typeInstant',
  struct: 'datasets.typeStruct', array: 'datasets.typeArray', map: 'datasets.typeMap', json: 'datasets.typeJson',
  bitmap: 'datasets.typeBitmap', hll: 'datasets.typeHll', percentile: 'datasets.typePercentile', other: 'datasets.typeOther',
} as const

export const fieldUsageLabels = {
  dimension: 'datasets.flagDimension', filterable: 'datasets.flagFilterable',
  aggregatable: 'datasets.flagAggregatable', temporal: 'datasets.flagTemporal',
} as const

export function fieldUsage(column: DatasetColumn) {
  return (Object.keys(fieldUsageLabels) as (keyof typeof fieldUsageLabels)[]).filter(key => column[key])
}

export function fieldDescription(value: Record<string, string> | string | undefined, defaultLocale: string, locale: string): string {
  if (typeof value === 'string') return value.trim()
  const entries = Object.entries(value ?? {})
  for (const tag of [locale, locale.split('-')[0], defaultLocale, defaultLocale?.split('-')[0]]) {
    const text = entries.find(([key]) => key.trim().toLowerCase() === tag?.trim().toLowerCase())?.[1]?.trim()
    if (text) return text
  }
  return entries.find(([, text]) => text.trim())?.[1].trim() ?? ''
}

export function fieldDisplayName(column: { name: string; labels?: Record<string, string> }, defaultLocale: string, locale: string) {
  return fieldDescription(column.labels, defaultLocale, locale) || column.name
}

export function fieldTooltip(label: string, name: string) {
  return label === name ? name : `${label} · ${name}`
}

export function schemaChildren(column: DatasetColumn): { column: DatasetColumn; step: number | FieldRole; role?: FieldRole }[] {
  const children: { column: DatasetColumn; step: number | FieldRole; role?: FieldRole }[] =
    (column.fields ?? []).map((child, step) => ({ column: child, step }))
  for (const role of ['element', 'key', 'value'] as const) {
    if (column[role]) children.push({ column: column[role]!, step: role, role })
  }
  return children
}

export function childFieldPath(parent: string, child: DatasetColumn, role?: FieldRole) {
  if (role === 'element') return parent + '[]'
  if (role === 'key' || role === 'value') return parent + '{' + role + '}'
  return fieldPath(parent, child.name)
}

export const quoteFieldName = (name: string) => '"' + name.replaceAll('"', '""') + '"'

export interface DatasetFieldNode {
  column: DatasetColumn
  path: string
  /** Unquoted names of the steps in a direct reference, for structured queries. */
  names?: string[]
  sql?: string
  sqlSegments?: string[]
  role?: FieldRole
  depth: number
  segments: string[]
  children: DatasetFieldNode[]
}

export function fieldDeclaresUsage({ column, role }: Pick<DatasetFieldNode, 'column' | 'role'>, usage: keyof typeof fieldUsageLabels) {
  return role !== 'key' && column[usage]
}

export function datasetFieldNodes(columns: DatasetColumn[]): DatasetFieldNode[] {
  const visit = (column: DatasetColumn, segments: string[], names?: string[], role?: FieldRole): DatasetFieldNode => {
    const path = segments.join('')
    const sqlSegments = names?.map(quoteFieldName)
    return {
      column, path, segments, depth: segments.length - 1, sql: sqlSegments?.join('.'), sqlSegments, names, role,
      children: schemaChildren(column).map(child => visit(child.column, [...segments, childFieldPath(path, child.column, child.role).slice(path.length)],
        names && !child.role ? [...names, child.column.name] : undefined, child.role)),
    }
  }
  return columns.map(column => visit(column, [fieldPath('', column.name)], [column.name]))
}

export function allFieldNodes(nodes: DatasetFieldNode[]): DatasetFieldNode[] {
  return nodes.flatMap(node => [node, ...allFieldNodes(node.children)])
}

export function columnFromShape(shape: DatasetColumnShape): DatasetColumn {
  return {
    name: shape.name, dataType: shape.type, nativeType: shape.nativeType ?? '', expression: shape.expression ?? '',
    format: shape.format ?? {}, labels: shape.labels, description: shape.descriptions ?? (shape.description ? { '': shape.description } : {}),
    tags: shape.tags, dimension: Boolean(shape.show), filterable: Boolean(shape.filter), aggregatable: Boolean(shape.aggregate),
    temporal: Boolean(shape.time), allowMapKeys: shape.keys, position: 0,
    fields: shape.fields?.map(columnFromShape), element: shape.element && columnFromShape(shape.element),
    key: shape.key && columnFromShape(shape.key), value: shape.value && columnFromShape(shape.value),
  }
}

/** Search the metadata available in this view, including alternate display languages. */
export function measureMatches(measure: DatasetMeasure, search: string, locale: string) {
  const term = search.trim().toLocaleLowerCase(locale)
  if (!term) return true
  return [measure.name, measure.expression, ...Object.values(measure.labels ?? {}),
    ...Object.values(measure.description ?? {}), ...(measure.tags ?? [])]
    .some((value) => value?.toLocaleLowerCase(locale).includes(term))
}

export function measureFromShape(shape: DatasetMeasureShape): DatasetMeasure {
  return { name: shape.name, expression: shape.expression ?? '', labels: shape.labels, tags: shape.tags, position: 0,
    description: shape.descriptions ?? (shape.description ? { '': shape.description } : {}) }
}

export function definitionReference(definition: Pick<DatasetDefinitionRef, 'name'>) {
  return `@${definition.name}`
}

export function definitionKindLabel(definition: DatasetDefinitionMetadata) {
  return definition.kind === 'metric' ? 'datasets.dataDefinitionMetric' : 'datasets.dataDefinitionFilter'
}
