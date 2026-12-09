import { columnFromShape, datasetFieldNodes, fieldDeclaresUsage, type DatasetFieldNode } from '@console/components/dataset/fields/fieldMetadata'
import type { DatasetColumnShape } from '@console/types'
import { arrayParents, isScalarField, mapKeySuffix, mapShape, type MapKey } from '../../../chart-spec/model/field'

export type ColumnRole = 'dimension' | 'aggregatable' | 'filterable'

export interface CatalogField {
  path: string
  node: DatasetFieldNode
  root: DatasetFieldNode
  column: DatasetColumnShape
  depth: number
  key?: MapKey
  lookup?: { type: string; list: boolean }
  array?: { expanded: boolean; membership: boolean }
  children: CatalogField[]
}

export function buildFieldCatalog(columns: DatasetColumnShape[], options: {
  keys: Map<string, MapKey[]>; mapSupported: boolean; membershipSupported: boolean; expanded: string[]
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
      return { path, node, root, column, depth, key, children, lookup: { type: map.key, list: Boolean(column.keys) && !arrayParents(path).length } }
    }
    if (column.type === 'array') {
      const element = node.children.find((child) => child.role === 'element')
      const membership = options.membershipSupported && column.filter && Boolean(column.element && isScalarField(column.element.type))
      const expanded = options.expanded.includes(path)
      const structure = column.element?.type === 'struct'
      const entry = column.element && element
        ? visit(column.element, element, root, `${path}[]`, structure ? depth : depth + 1) : undefined
      const children = entry ? structure ? entry.children : [entry] : []
      return { path, node, root, column, depth, key, children, array: { expanded, membership } }
    }
    const children = (column.fields ?? []).map((child, index) =>
      visit(child, node.children[index], root, `${path}.${child.name}`, depth + 1))
    return { path, node, root, column, depth, key, children }
  }
  return columns.map((column, index) => visit(column, roots[index], roots[index], column.name, 0))
}

export function catalogColumns(fields: CatalogField[]): DatasetColumnShape[] {
  return fields.flatMap(({ path, column, depth, children, array }) => {
    const leaves = array && !array.expanded ? [] : catalogColumns(children)
    if (array) return array.membership ? [{ ...column, name: path }, ...leaves] : leaves
    if (['struct', 'map'].includes(column.type) || column.type.startsWith('map<') || (depth > 0 && !isScalarField(column.type))) return leaves
    return [{ ...column, name: path }, ...leaves]
  })
}

export function fieldsForRole(
  fields: CatalogField[], role: ColumnRole, matches: (field: CatalogField) => boolean,
): CatalogField[] {
  const project = (field: CatalogField, parentMatches: boolean): CatalogField[] => {
    const match = parentMatches || matches(field)
    const children = field.children.flatMap((child) => project(child, match))
    // The schema also describes fields that have no bound map key or expanded array yet.
    const matchesSchema = (node: DatasetFieldNode): boolean =>
      (fieldDeclaresUsage(node, role) && (match || matches({ ...field, node, key: undefined }))) || node.children.some(matchesSchema)
    if (!children.length && !matchesSchema(field.node)) return []
    return [{ ...field, children }]
  }
  return fields.flatMap((field) => project(field, false))
}

export function unexpandedArrays(fields: CatalogField[]): CatalogField[] {
  return fields.flatMap(field => field.array && !field.array.expanded
    ? [field] : unexpandedArrays(field.children))
}
