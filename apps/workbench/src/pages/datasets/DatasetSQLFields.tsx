import { useState } from 'react'
import { Button, IconButton, Input, Menu } from '@console/components/ui'
import { FunnelIcon, PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { DatasetDefinition, DatasetMeasure, DatasetShape } from '@console/types'
import { allFieldNodes, columnFromShape, datasetFieldNodes, definitionKindLabel, definitionReference, fieldDescription, fieldDisplayName, fieldUsageLabels, measureFromShape, type DatasetFieldNode } from '@console/components/dataset/fields/fieldMetadata'
import { DatasetFieldDrawer, DatasetFieldTree, DatasetFieldEntry, fieldNodeMatches } from '@console/components/dataset/fields/DatasetFieldTree'
import './dataset-sql-fields.css'

const roles = {
  ...fieldUsageLabels, computed: 'sql.computedColumns', measure: 'datasets.tabMeasures', definition: 'datasets.dataDefinitions',
} as const

type Filter = 'all' | keyof typeof roles
const filters: Filter[] = ['all', ...Object.keys(roles) as (keyof typeof roles)[]]

export function DatasetSQLFields({ dataset, insertName }: { dataset: DatasetShape; insertName: (name: string, literal?: boolean) => void }) {
  const { t, locale } = useI18n()
  const [filter, setFilter] = useState<Filter>('all')
  const [search, setSearch] = useState('')
  const [selection, setSelection] = useState<{ node?: DatasetFieldNode; measure?: DatasetMeasure; definition?: DatasetDefinition }>()
  const roleLabel = (role: Filter) => t(role === 'all' ? 'sql.allFields' : roles[role])
  const filterLabel = `${t('sql.fieldKind')} · ${roleLabel(filter)}`
  const nodes = datasetFieldNodes(dataset.columns.map(columnFromShape))
  const acceptsColumn = ({ column, role }: DatasetFieldNode) => {
    if (filter === 'all') return true
    if (role === 'key' || filter === 'measure' || filter === 'definition') return false
    return filter === 'computed' ? Boolean(column.expression) : column[filter]
  }
  const term = search.trim().toLocaleLowerCase(locale)
  const matches = (...values: string[]) => values.some(value => value.toLocaleLowerCase(locale).includes(term))
  const measures = filter === 'all' || filter === 'measure' ? dataset.measures.map(measureFromShape).filter(measure =>
    matches(measure.name, fieldDisplayName(measure, dataset.defaultLocale, locale), fieldDescription(measure.description, dataset.defaultLocale, locale))) : []
  const definitions = filter === 'all' || filter === 'definition'
    ? (dataset.dataDefinitions ?? []).filter(definition => matches('@' + definition.name, definition.description)) : []
  const showsColumns = allFieldNodes(nodes).some(node => acceptsColumn(node) && fieldNodeMatches(node, search, dataset.defaultLocale, locale, t))
  const insertButton = (name: string, insert: () => void) => <IconButton type="button" label={t('sql.insertField', { name })} onClick={insert}><PlusIcon size={13} /></IconButton>
  const insertColumn = (node: DatasetFieldNode) => {
    if (!node.sql) return
    if (node.depth) insertName(node.sql, true)
    else insertName(node.column.name)
  }

  return <section className="dataset-sql-fields" aria-label={t('sql.datasetFields', { name: dataset.name })}>
    <header>
      <h3 title={dataset.name}>{dataset.name}</h3>
      <IconButton type="button" label={t('sql.insertReference')} onClick={() => insertName(dataset.slug)}><PlusIcon size={15} /></IconButton>
    </header>
    {dataset.resultMode === 'aggregate' ? <p className="field-hint">{t('datasets.aggregateOnlyHint')}</p> : null}
    <div className="dataset-sql-field-filters">
      <Input aria-label={t('datasets.content.searchFields')} placeholder={t('datasets.content.searchFields')}
        value={search} onChange={event => setSearch(event.target.value)} />
      <Menu label={t('sql.fieldKind')} panelWidth={176}
        trigger={<IconButton label={filterLabel} aria-label={filterLabel} data-filter-active={filter !== 'all' || undefined}>
          <FunnelIcon size={15} />
        </IconButton>}
        items={filters.map(value => ({ label: roleLabel(value), checked: filter === value, onSelect: () => setFilter(value) }))} />
    </div>

    {showsColumns ? <DatasetFieldTree nodes={nodes} defaultLocale={dataset.defaultLocale} search={search} accept={acceptsColumn}
      onSelect={node => setSelection({ node })} actions={node => node.sql ? insertButton(node.depth ? node.path : node.column.name, () => insertColumn(node)) : null} /> : null}
    {measures.length || definitions.length ? <ul className="dataset-field-tree">
      {measures.map(measure => {
        const label = fieldDisplayName(measure, dataset.defaultLocale, locale)
        return <DatasetFieldEntry key={'measure:' + measure.name} name={label} title={label === measure.name ? label : `${label} · ${measure.name}`}
          type={t('datasets.fieldMeasure')} onSelect={() => setSelection({ measure })}>
          {insertButton(measure.name, () => insertName(measure.name))}
        </DatasetFieldEntry>
      })}
      {definitions.map(definition => {
        const name = '@' + definition.name
        return <DatasetFieldEntry key={'definition:' + definition.name} name={name} title={definitionReference(definition)}
          type={t(definitionKindLabel(definition))} onSelect={() => setSelection({ definition })}>
          {insertButton(name, () => insertName(name, true))}
        </DatasetFieldEntry>
      })}
    </ul> : null}
    {!showsColumns && !measures.length && !definitions.length ? <p className="muted">{t('common.nothingMatches')}</p> : null}
    {selection ? <DatasetFieldDrawer {...selection} defaultLocale={dataset.defaultLocale} onClose={() => setSelection(undefined)}>
      {selection.node?.sql || selection.measure || selection.definition ? <Button size="sm" type="button"
        aria-label={t('sql.insertField', { name: selection.node?.path ?? selection.measure?.name ?? ('@' + selection.definition?.name) })}
        icon={<PlusIcon size={13} />} onClick={() => {
          if (selection.node) insertColumn(selection.node)
          if (selection.measure) insertName(selection.measure.name)
          if (selection.definition) insertName(definitionReference(selection.definition), true)
          setSelection(undefined)
        }}>{t('sql.insertReference')}</Button> : null}
    </DatasetFieldDrawer> : null}
  </section>
}
