import { allFieldNodes, columnFromShape, datasetFieldNodes, type DatasetFieldNode } from '@console/components/dataset/fields/fieldMetadata'
import type { DatasetColumnShape } from '@console/types'
import { arrayParents, isScalarField, mapKeySuffix, mapShape, type MapKey } from '../../../chart-spec/model/field'

export const COLUMN_ROLES = ['filterable', 'dimension', 'aggregatable'] as const
export type ColumnRole = typeof COLUMN_ROLES[number]

export interface CatalogField {
  path: string
  node: DatasetFieldNode
  root: DatasetFieldNode
  column: DatasetColumnShape
  depth: number
  key?: MapKey
  lookup?: { type: string; list: boolean; value: DatasetFieldNode }
  array?: { expandable: boolean; expanded: boolean; membership: boolean }
  children: CatalogField[]
}

export function buildFieldCatalog(columns: DatasetColumnShape[], options: {
  keys: Map<string, MapKey[]>; mapSupported: boolean; arraySupported: boolean; membershipSupported: boolean; expanded: string[]
}): CatalogField[] {
  const roots = datasetFieldNodes(columns.map(columnFromShape))
  const visit = (
    column: DatasetColumnShape, node: DatasetFieldNode, root: DatasetFieldNode, path: string, depth: number, key?: MapKey,
  ): CatalogField => {
    const map = options.mapSupported ? mapShape(column) : undefined
    if (map) {
      const value = node.children.find((child) => child.role === 'value') ?? datasetFieldNodes([columnFromShape(map.value)])[0]
      const children = (options.keys.get(path) ?? []).filter((entry) => entry.type === map.key).map((entry) =>
        visit(map.value, value, root, path + mapKeySuffix(entry), depth + 1, entry))
      return { path, node, root, column, depth, key, children, lookup: { type: map.key, list: Boolean(column.keys) && !arrayParents(path).length, value } }
    }
    if (column.type === 'array' && column.element && (options.arraySupported || options.membershipSupported && column.filter && isScalarField(column.element.type))) {
      const element = node.children.find((child) => child.role === 'element')!
      const membership = options.membershipSupported && column.filter && isScalarField(column.element.type)
      const expanded = options.expanded.includes(path)
      const structure = column.element.type === 'struct'
      const entry = options.arraySupported ? visit(column.element, element, root, `${path}[]`, structure ? depth : depth + 1) : undefined
      const children = entry ? structure ? entry.children : [entry] : []
      return { path, node, root, column, depth, key, children, array: { expandable: options.arraySupported, expanded, membership } }
    }
    const children = (column.fields ?? []).map((child, index) =>
      visit(child, node.children[index], root, `${path}.${child.name}`, depth + 1))
    return { path, node, root, column, depth, key, children }
  }
  return columns.map((column, index) => visit(column, roots[index], roots[index], column.name, 0))
}

export function catalogColumns(fields: CatalogField[], membershipSupported: boolean): DatasetColumnShape[] {
  return fields.flatMap(({ path, column, depth, children, array }) => {
    const leaves = array && !array.expanded ? [] : catalogColumns(children, membershipSupported)
    if (column.type === 'array') {
      return membershipSupported && column.filter && column.element && isScalarField(column.element.type)
        ? [{ ...column, name: path }, ...leaves] : leaves
    }
    if (['struct', 'map'].includes(column.type) || column.type.startsWith('map<') || (depth > 0 && !isScalarField(column.type))) return leaves
    return [{ ...column, name: path }, ...leaves]
  })
}

export function fieldsForRole(
  fields: CatalogField[], role: ColumnRole, matches: (field: CatalogField) => boolean,
): (CatalogField & { count: number })[] {
  const project = (field: CatalogField, parentMatches: boolean): (CatalogField & { count: number })[] => {
    const match = parentMatches || matches(field)
    const children = field.children.flatMap((child) => project(child, match))
    const declared = field.array
      ? match && (role === 'filterable' && field.array.membership || role === 'aggregatable' && field.array.expandable)
      : field.lookup
      ? mapHasRole(field.lookup.value, role, (node) => match || children.length > 0 || matches({ ...field, node }))
      : allFieldNodes([field.node]).some((node) => node.role !== 'key' && node.column[role] && (match || matches({ ...field, node })))
    if (!declared && !children.length) return []
    const count = children.reduce((total, child) => total + child.count, 0)
    return [{ ...field, children, count: count || 1 }]
  }
  return fields.flatMap((field) => project(field, false))
}

function mapHasRole(node: DatasetFieldNode, role: ColumnRole, matches: (node: DatasetFieldNode) => boolean): boolean {
  if (isScalarField(node.column.dataType)) return node.column[role] && matches(node)
  if (node.column.dataType === 'struct') return node.children.some((child) => mapHasRole(child, role, matches))
  if (node.column.dataType === 'array') return node.children.some((child) => mapHasRole(child, role, matches))
  if (node.column.dataType === 'map') return node.children.some((child) => child.role === 'value' && mapHasRole(child, role, matches))
  // Older declarations encode the value type in the field itself.
  const legacy = /^map<([^,]+),\s*(.+)>$/.exec(node.column.dataType)
  return Boolean(legacy && isScalarField(legacy[1]) && node.column[role] && matches(node))
}
