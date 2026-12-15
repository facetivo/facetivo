import { useState } from 'react'
import type { ReactNode } from 'react'
import { ChevronRightIcon } from '@console/components/icons'
import { useI18n, type I18n } from '@console/i18n'
import type { DatasetColumn, DatasetDefinitionMetadata, DatasetMeasure } from '@console/types'
import { Drawer } from '@console/components/ui'
import { DatasetFieldReference, FieldPathCopy } from './DatasetFieldReference'
import { definitionReference, fieldDescription, fieldDisplayName, fieldRoleLabels, fieldTooltip, fieldType, fieldTypeLabels, fieldUsage, timeEncoding, type DatasetFieldNode, formatExtras } from './fieldMetadata'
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

export function DatasetFieldTree({ nodes, defaultLocale, search = '', accept = () => true, actions, onSelect, initiallyOpen, filterKey = '' }: {
  nodes: DatasetFieldNode[]; defaultLocale: string; search?: string
  filterKey?: string
  accept?: (node: DatasetFieldNode) => boolean; actions?: (node: DatasetFieldNode) => ReactNode
  onSelect: (node: DatasetFieldNode) => void
  initiallyOpen?: string
}) {
  const { t, locale } = useI18n()
  const [branches, setBranches] = useState<Record<string, boolean>>(() => initiallyOpen ? { [initiallyOpen]: true } : {})
  const [filteredBranches, setFilteredBranches] = useState<{ query: string; branches: Record<string, boolean> }>({ query: '', branches: {} })
  const query = filterKey + search.trim()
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

const usageActions = {
  dimension: 'datasets.useGroup', filterable: 'datasets.useFilter',
  aggregatable: 'datasets.useAggregate', temporal: 'datasets.useTime',
} as const

export function DatasetFieldProperties({ node, measure, definition, definitions, defaultLocale, sqlDefinitionReference = false }: {
  node?: DatasetFieldNode; measure?: DatasetMeasure; definition?: DatasetDefinitionMetadata; definitions?: DatasetDefinitionMetadata[]; defaultLocale: string; sqlDefinitionReference?: boolean
}) {
  const { t, locale } = useI18n()
  if (definition) {
    const name = sqlDefinitionReference ? definitionReference(definition) : definition.name
    const rule = definition.requires
    const consumers = definitions?.filter((item) => item.requires?.conditions.includes(definition.name)) ?? []
    const label = (key: string) => {
      const condition = definitions?.find((item) => item.name === key)
      const reference = definitionReference({ name: key })
      if (!condition) return reference
      const display = fieldDisplayName(condition, defaultLocale, locale)
      return sqlDefinitionReference ? `${display} (${reference})` : display
    }
    return <div className="dataset-field-properties">
      <dl className="dataset-field-property-list">
        <dt>{t('sql.fieldKind')}</dt><dd>{t(definition.kind === 'filter' ? 'datasets.conditionType' : 'datasets.metricType')}</dd>
        {rule ? <><dt>{t(rule.conditions.length === 1 ? 'datasets.requiredConditions' : rule.mode === 'all' ? 'datasets.allRequired' : 'datasets.anyRequired')}</dt>
          <dd>{rule.conditions.map(label).join(locale === 'zh' ? '、' : ', ')}</dd></> : null}
        {consumers.length ? <><dt>{t('datasets.dependsOn')}</dt>
          <dd>{consumers.map((one) => label(one.name)).join(locale === 'zh' ? '、' : ', ')}</dd></> : null}
      </dl>
      {definition.description ? <p className="dataset-field-property-description">{definition.description}</p> : null}
      {definition.kind === 'filter' ? <p className="dataset-field-property-note">{t('datasets.conditionApplies')}</p> : null}
      <dl className="dataset-field-property-reference">
        <dt>{t('datasets.dataDefinitionKey')}</dt><dd className="dataset-field-reference"><code>{name}</code>
          <DatasetFieldReference value={name} label={t('datasets.content.copyField', { name })} /></dd>
      </dl>
      <section className="dataset-field-property-section">
        <h3>{t('datasets.columnExpression')}</h3><pre>{definition.expression}</pre>
      </section>
    </div>
  }
  const field = node?.column ?? measure
  if (!field) return null
  const column = node?.column
  const label = fieldDescription(field.labels, defaultLocale, locale)
  const description = fieldDescription(field.description, defaultLocale, locale)
  const format = column?.format ?? {}
  const usage = column && fieldUsage(column)
  const countOnly = column && ['text', 'boolean', 'date', 'time', 'datetime', 'instant'].includes(column.dataType)
  const extraFormat = formatExtras(format)
  const encoding = column && (format.kind === 'layout' || format.kind === 'epoch' || format.layout || format.unit)
  return <div className="dataset-field-properties">
    <dl className="dataset-field-property-reference">
      <dt>{t(node ? !node.sql ? 'datasets.schemaPath' : 'datasets.sqlFieldName' : 'datasets.measureName')}</dt>
      <dd className="dataset-field-reference">
        <code>{node ? (node.sqlSegments ?? node.segments).map((segment, index) =>
          <span key={index}>{index ? <><wbr />{node.sqlSegments ? '.' : null}</> : null}{segment}</span>) : field.name}</code>
        {node ? <FieldPathCopy key={node.path} node={node} /> : <DatasetFieldReference value={field.name} label={t('datasets.content.copyField', { name: field.name })} />}
      </dd>
    </dl>
    {description ? <p className="dataset-field-property-description">{description}</p> : null}
    {node && !node.sql ? <p className="dataset-field-property-note">{t('datasets.schemaReferenceHint')}</p> : null}
    {node || label && label !== field.name || field.tags?.length ? <dl className="dataset-field-property-list">
      {node ? <>
        <dt>{t('datasets.columnType')}</dt><dd>{fieldTypeLabel(node.column, t)}</dd>
        {fieldType(node.column).includes('<') ? <><dt>{t('datasets.fieldStructure')}</dt><dd><code>{fieldType(node.column)}</code></dd></> : null}
        {column?.nativeType ? <><dt>{t('datasets.nativeType')}</dt><dd><code>{column.nativeType}</code></dd></> : null}
      </> : null}
      {label && label !== field.name ? <><dt>{t('datasets.displayName')}</dt><dd>{label}</dd></> : null}
      {column && encoding ? <>
        <dt>{t('datasets.timeEncoding')}</dt><dd>{t(timeEncoding(column) === 'epoch' ? 'datasets.timeKindEpoch' : 'datasets.timeKindLayout')}</dd>
        {typeof format.layout === 'string' && format.layout ? <><dt>{t('datasets.timeLayout')}</dt><dd><code>{format.layout}</code></dd></> : null}
        {typeof format.unit === 'string' && format.unit ? <><dt>{t('datasets.timeEpochUnit')}</dt><dd><code>{format.unit}</code></dd></> : null}
      </> : null}
      {typeof format.tz === 'string' && format.tz ? <><dt>{t('datasets.timeZone')}</dt><dd>{format.tz}</dd></> : null}
      {Object.keys(extraFormat).length ? <><dt>{t('datasets.fieldFormat')}</dt><dd><code>{JSON.stringify(extraFormat)}</code></dd></> : null}
      {node?.role === 'key' ? <><dt>{t('datasets.fieldUsage')}</dt><dd>{t('datasets.schemaKeyFlags')}</dd></> : column ? <>
        <dt>{t('datasets.fieldUsage')}</dt>
        <dd>{usage?.length ? <ul className="dataset-field-property-usage" lang={locale}>
          {usage.map(flag => <li key={flag}>{t(flag === 'aggregatable' && countOnly ? 'datasets.useCount' : usageActions[flag])}</li>)}
        </ul> : t('datasets.fieldNoUsage')}</dd>
        {column.dataType === 'map' || column.dataType.startsWith('map<') ? <>
          <dt>{t('datasets.allowMapKeys')}</dt><dd>{t(column.allowMapKeys ? 'datasets.fieldAllowed' : 'datasets.fieldNotAllowed')}</dd>
        </> : null}
      </> : null}
      {field.tags?.length ? <><dt>{t('datasets.tags')}</dt><dd>{field.tags.join(' · ')}</dd></> : null}
    </dl> : null}
    {field.expression ? <section className="dataset-field-property-section">
      <h3>{t('datasets.columnExpression')}</h3><pre>{field.expression}</pre>
    </section> : null}
  </div>
}

export function DatasetFieldDrawer({ node, measure, definition, definitions, defaultLocale, sqlDefinitionReference, onClose, children, footer }: {
  node?: DatasetFieldNode; measure?: DatasetMeasure; definition?: DatasetDefinitionMetadata; definitions?: DatasetDefinitionMetadata[]; defaultLocale: string; sqlDefinitionReference?: boolean
  onClose: () => void; children?: ReactNode; footer?: ReactNode
}) {
  const { t, locale } = useI18n()
  const field = node?.column ?? measure
  const title = field ? node?.role ? t(fieldRoleLabels[node.role]) : fieldDisplayName(field, defaultLocale, locale)
    : definition ? fieldDisplayName(definition, defaultLocale, locale) : ''
  return <Drawer open size="md" className="dataset-field-drawer" onClose={onClose} title={t('datasets.fieldProperties')} description={title} footer={footer}>
    <DatasetFieldProperties node={node} measure={measure} definition={definition} definitions={definitions} defaultLocale={defaultLocale} sqlDefinitionReference={sqlDefinitionReference} />
    {children}
  </Drawer>
}
