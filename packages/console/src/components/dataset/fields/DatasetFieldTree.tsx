import { useState } from 'react'
import type { ReactNode } from 'react'
import { ChevronRightIcon } from '@console/components/icons'
import { useI18n, type I18n } from '@console/i18n'
import type { DatasetColumn, DatasetDefinition, DatasetMeasure } from '@console/types'
import { Drawer } from '@console/components/ui'
import { DatasetFieldReference, FieldPathCopy } from './DatasetFieldReference'
import { definitionKindLabel, definitionReference, fieldDescription, fieldDisplayName, fieldRoleLabels, fieldTooltip, fieldType, fieldTypeLabels, fieldUsage, fieldUsageLabels, timeEncoding, type DatasetFieldNode, formatExtras } from './fieldMetadata'
import './dataset-fields.css'

export function fieldTypeLabel(column: DatasetColumn, t: I18n['t']): string {
  const key = fieldTypeLabels[column.dataType as keyof typeof fieldTypeLabels]
  const legacy = /^map<([^,]+),\s*(.+)>$/.exec(column.dataType)
  if (legacy) {
    const type = (value: string) => fieldTypeLabels[value as keyof typeof fieldTypeLabels] ? t(fieldTypeLabels[value as keyof typeof fieldTypeLabels]) : value
    return t('datasets.typeMap') + '<' + type(legacy[1]) + ', ' + type(legacy[2]) + '>'
  }
  return key ? t(key) : column.dataType
}

export function fieldNodeName(node: Pick<DatasetFieldNode, 'column' | 'role'>, defaultLocale: string, locale: string, t: I18n['t']) {
  return node.role ? t(fieldRoleLabels[node.role]) : fieldDisplayName(node.column, defaultLocale, locale)
}

export function fieldNodeMatches(node: Pick<DatasetFieldNode, 'column' | 'role' | 'path'>, term: string, defaultLocale: string, locale: string, t: I18n['t']) {
  return [node.column.name, node.path, fieldType(node.column), fieldNodeName(node, defaultLocale, locale, t), fieldTypeLabel(node.column, t),
    node.column.nativeType, fieldDescription(node.column.description, defaultLocale, locale), ...(node.column.tags ?? [])]
    .some(value => value.toLocaleLowerCase(locale).includes(term.trim().toLocaleLowerCase(locale)))
}

export function FieldTreeName({ name, title, depth, branch, expanded, onToggle, onSelect, selected, detailsLabel }: {
  name: string; title?: string; depth: number; branch: boolean; expanded: boolean; onToggle?: () => void
  onSelect: () => void; selected?: boolean; detailsLabel?: string
}) {
  const { t } = useI18n()
  return <div className="dataset-field-name" style={{ paddingInlineStart: `min(${depth * 12}px, 3rem)` }}>
    {branch ? <button type="button" className="dataset-field-toggle" aria-expanded={expanded}
      aria-label={t('datasets.toggleFieldChildren', { name })} onClick={onToggle}><ChevronRightIcon size={13} /></button>
      : <span className="dataset-field-spacer" />}
    <button type="button" className="dataset-field-label" aria-label={detailsLabel} aria-haspopup="dialog"
      aria-pressed={selected || undefined} title={title ?? name} onClick={onSelect}>{name}</button>
  </div>
}

export function DatasetFieldTree({ nodes, defaultLocale, search = '', accept = () => true, actions, onSelect }: {
  nodes: DatasetFieldNode[]; defaultLocale: string; search?: string
  accept?: (node: DatasetFieldNode) => boolean; actions?: (node: DatasetFieldNode) => ReactNode
  onSelect: (node: DatasetFieldNode) => void
}) {
  const { t, locale } = useI18n()
  const [branches, setBranches] = useState<Record<string, boolean>>({})
  const [filteredBranches, setFilteredBranches] = useState<{ query: string; branches: Record<string, boolean> }>({ query: '', branches: {} })
  const query = search.trim()
  const searching = Boolean(query)
  const matchingPaths = new Set<string>()
  const visit = (node: DatasetFieldNode): boolean => {
    const childVisible = node.children.map(visit).some(Boolean)
    const matches = accept(node) && fieldNodeMatches(node, search, defaultLocale, locale, t)
    if (matches || childVisible) matchingPaths.add(node.path)
    return matches || childVisible
  }
  nodes.forEach(visit)
  const render = (list: DatasetFieldNode[]): ReactNode => list.map(node => {
    if (!matchingPaths.has(node.path)) return null
    const branch = node.children.some(child => matchingPaths.has(child.path))
    const overrides = searching ? filteredBranches.query === query ? filteredBranches.branches : {} : branches
    const expanded = overrides[node.path] ?? (searching && branch)
    const name = fieldNodeName(node, defaultLocale, locale, t)
    return <li key={node.path}>
      <div className="dataset-field-row">
        <FieldTreeName name={name} title={node.role ? node.path : fieldTooltip(name, node.column.name)}
          depth={node.depth} branch={branch} expanded={expanded}
          onToggle={() => searching
            ? setFilteredBranches({ query, branches: { ...overrides, [node.path]: !expanded } })
            : setBranches(previous => ({ ...previous, [node.path]: !expanded }))} onSelect={() => onSelect(node)} />
        <span className="dataset-field-type" title={fieldType(node.column)}>{fieldTypeLabel(node.column, t)}</span>
        {actions ? <div className="dataset-field-actions">{actions(node)}</div> : null}
      </div>
      {branch && expanded ? <ul className="dataset-field-tree">{render(node.children)}</ul> : null}
    </li>
  })
  return matchingPaths.size ? <ul className="dataset-field-tree">{render(nodes)}</ul>
    : <DatasetFieldEmpty>{t(searching || nodes.length ? 'common.nothingMatches' : 'datasets.content.noColumns')}</DatasetFieldEmpty>
}

export function DatasetFieldEmpty({ children }: { children: string }) {
  return <p className="dataset-field-empty" role="status">{children}</p>
}

export function DatasetFieldEntry({ name, type, title, onSelect, children }: {
  name: string; type: string; title?: string; onSelect: () => void; children?: ReactNode
}) {
  return <li className="dataset-field-row">
    <FieldTreeName name={name} title={title} depth={0} branch={false} expanded={false} onSelect={onSelect} />
    <span className="dataset-field-type" title={type}>{type}</span>
    {children ? <div className="dataset-field-actions">{children}</div> : null}
  </li>
}

export function DatasetFieldProperties({ node, measure, definition, defaultLocale, children }: {
  node?: DatasetFieldNode; measure?: DatasetMeasure; definition?: DatasetDefinition; defaultLocale: string; children?: ReactNode
}) {
  const { t, locale } = useI18n()
  if (definition) {
    const name = definitionReference(definition)
    return <div className="dataset-field-properties">
      <dl>
        <dt>{t('datasets.dataDefinitionKey')}</dt><dd className="dataset-field-reference"><code>{name}</code>
          <DatasetFieldReference value={name} label={t('datasets.content.copyField', { name })} /></dd>
        <dt>{t('sql.fieldKind')}</dt><dd>{t(definitionKindLabel(definition))}</dd>
        {definition.version > 0 ? <><dt>{t('datasets.fieldVersion')}</dt><dd>{definition.version}</dd></> : null}
        {definition.description ? <><dt>{t('datasets.description')}</dt><dd>{definition.description}</dd></> : null}
      </dl>
      <div className="dataset-field-detail-label">{t('datasets.columnExpression')}</div>
      <pre>{definition.expression}</pre>
      {children}
    </div>
  }
  const field = node?.column ?? measure
  if (!field) return null
  const column = node?.column
  const label = fieldDescription(field.labels, defaultLocale, locale)
  const description = fieldDescription(field.description, defaultLocale, locale)
  const format = column?.format ?? {}
  const usage = column && fieldUsage(column)
  const extraFormat = formatExtras(format)
  const encoding = column && (format.kind === 'layout' || format.kind === 'epoch' || format.layout || format.unit)
  return <div className="dataset-field-properties">
    <dl>
      {node ? <>
        <dt>{t(!node.sql ? 'datasets.schemaPath' : 'datasets.sqlFieldName')}</dt><dd className="dataset-field-reference"><code>{node.sqlSegments ? node.sqlSegments.map((segment, index) =>
          <span key={index}>{index ? <><wbr />.</> : null}{segment}</span>)
          : node.segments.map((segment, index) => <span key={index}>{index ? <wbr /> : null}{segment}</span>)}</code><FieldPathCopy key={node.path} node={node} /></dd>
        <dt>{t('datasets.columnType')}</dt><dd>{fieldTypeLabel(node.column, t)}</dd>
        {fieldType(node.column).includes('<') ? <><dt>{t('datasets.fieldStructure')}</dt><dd><code>{fieldType(node.column)}</code></dd></> : null}
        {column?.nativeType ? <><dt>{t('datasets.nativeType')}</dt><dd><code>{column.nativeType}</code></dd></> : null}
      </> : <><dt>{t('datasets.measureName')}</dt><dd className="dataset-field-reference"><code>{field.name}</code>
        <DatasetFieldReference value={field.name} label={t('datasets.content.copyField', { name: field.name })} /></dd></>}
      {label && label !== field.name ? <><dt>{t('datasets.displayName')}</dt><dd>{label}</dd></> : null}
      {column && encoding ? <>
        <dt>{t('datasets.timeEncoding')}</dt><dd>{t(timeEncoding(column) === 'epoch' ? 'datasets.timeKindEpoch' : 'datasets.timeKindLayout')}</dd>
        {typeof format.layout === 'string' && format.layout ? <><dt>{t('datasets.timeLayout')}</dt><dd><code>{format.layout}</code></dd></> : null}
        {typeof format.unit === 'string' && format.unit ? <><dt>{t('datasets.timeEpochUnit')}</dt><dd><code>{format.unit}</code></dd></> : null}
      </> : null}
      {typeof format.tz === 'string' && format.tz ? <><dt>{t('datasets.timeZone')}</dt><dd>{format.tz}</dd></> : null}
      {Object.keys(extraFormat).length ? <><dt>{t('datasets.fieldFormat')}</dt><dd><code>{JSON.stringify(extraFormat)}</code></dd></> : null}
      {node?.role === 'key' ? <><dt>{t('datasets.fieldUsage')}</dt><dd>{t('datasets.schemaKeyFlags')}</dd></> : column ? <>
        <dt>{t('datasets.fieldUsage')}</dt><dd>{usage?.length ? usage.map(flag => t(fieldUsageLabels[flag])).join(' · ') : t('datasets.fieldNoUsage')}</dd>
        {column.dataType === 'map' || column.dataType.startsWith('map<') ? <>
          <dt>{t('datasets.allowMapKeys')}</dt><dd>{t(column.allowMapKeys ? 'datasets.fieldAllowed' : 'datasets.fieldNotAllowed')}</dd>
        </> : null}
      </> : null}
      {description ? <><dt>{t('datasets.description')}</dt><dd>{description}</dd></> : null}
      {field.tags?.length ? <><dt>{t('datasets.tags')}</dt><dd>{field.tags.join(' · ')}</dd></> : null}
    </dl>
    {field.expression ? <><div className="dataset-field-detail-label">{t('datasets.columnExpression')}</div><pre>{field.expression}</pre></> : null}
    {node && !node.sql ? <p className="muted">{t('datasets.schemaReferenceHint')}</p> : null}
    {children}
  </div>
}

export function DatasetFieldDrawer({ node, measure, definition, defaultLocale, onClose, children }: {
  node?: DatasetFieldNode; measure?: DatasetMeasure; definition?: DatasetDefinition; defaultLocale: string; onClose: () => void; children?: ReactNode
}) {
  const { t, locale } = useI18n()
  const field = node?.column ?? measure
  const title = field ? node?.role ? t(fieldRoleLabels[node.role]) : fieldDisplayName(field, defaultLocale, locale) : definition ? definitionReference(definition) : ''
  return <Drawer open onClose={onClose} title={t('datasets.fieldProperties')} description={title}>
    <DatasetFieldProperties node={node} measure={measure} definition={definition} defaultLocale={defaultLocale}>{children}</DatasetFieldProperties>
  </Drawer>
}
