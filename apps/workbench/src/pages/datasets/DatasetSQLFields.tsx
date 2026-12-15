import { useState } from 'react'
import { Button, IconButton, InfoTip } from '@console/components/ui'
import { PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { DatasetDefinitionMetadata, DatasetMeasure, DatasetShape } from '@console/types'
import { allFieldNodes, columnFromShape, datasetFieldNodes, definitionReference, fieldDisplayName, measureFromShape, measureMatches, type DatasetFieldNode } from '@console/components/dataset/fields/fieldMetadata'
import { DatasetFieldDrawer, DatasetFieldTree, DatasetFieldEntry, fieldNodeMatches } from '@console/components/dataset/fields/DatasetFieldTree'
import { FieldCatalogFilter, acceptsCatalogColumn, type FieldCatalogKind } from '@console/components/dataset/fields/FieldCatalogFilter'
import './dataset-sql-fields.css'

export function DatasetSQLFields({ dataset, insertName }: {
  dataset: DatasetShape
  insertName: (name: string, literal?: boolean, reference?: boolean) => void
}) {
  const { t, locale } = useI18n()
  const [filter, setFilter] = useState<FieldCatalogKind>('all')
  const [search, setSearch] = useState('')
  const [selection, setSelection] = useState<{ node?: DatasetFieldNode; measure?: DatasetMeasure; definition?: DatasetDefinitionMetadata }>()
  const nodes = datasetFieldNodes(dataset.columns.map(columnFromShape))
  const acceptsColumn = (node: DatasetFieldNode) => acceptsCatalogColumn(node, filter)
  const term = search.trim().toLocaleLowerCase(locale)
  const matches = (...values: string[]) => values.some(value => value.toLocaleLowerCase(locale).includes(term))
  const measures = filter === 'all' || filter === 'measure' ? dataset.measures.map(measureFromShape).filter(measure =>
    measureMatches(measure, term, locale)) : []
  const definitions = filter === 'all' || filter === 'definition'
    ? (dataset.dataDefinitions ?? []).filter(definition => matches(definitionReference(definition), definition.description, ...Object.values(definition.labels ?? {}))) : []
  const showsColumns = allFieldNodes(nodes).some(node => acceptsColumn(node) && fieldNodeMatches(node, search, dataset.defaultLocale, locale, t))
  const insertButton = (name: string, insert: () => void) => <IconButton type="button" label={t('sql.insertField', { name })} onClick={insert}><PlusIcon size={13} /></IconButton>
  const insertColumn = (node: DatasetFieldNode) => {
    if (!node.sql) return
    if (node.depth) insertName(node.sql, true)
    else insertName(node.column.name)
  }

  return <section className="dataset-sql-fields" aria-label={t('sql.datasetFields', { name: dataset.name })}>
    <header>
      <h3>{t('sql.fields')}</h3>
      <IconButton type="button" label={t('sql.insertDatasetReference', { name: dataset.name })} onClick={() => insertName(dataset.slug, false, true)}><PlusIcon size={15} /></IconButton>
    </header>
    {dataset.resultMode === 'aggregate' ? <div className="heading-with-info">
      <span className="field-hint">{t('datasets.aggregateOnly')}</span>
      <InfoTip label={t('datasets.aggregateOnly')}>{t('datasets.aggregateOnlyHint')}</InfoTip>
    </div> : null}
    {dataset.shardKeys?.length ? <div className="heading-with-info">
      <span className="field-hint">{t(dataset.shardFanout ? 'datasets.shardKeysFanout' : 'datasets.shardKeysRequired', { keys: dataset.shardKeys.join(', ') })}</span>
    </div> : null}
    <FieldCatalogFilter search={search} kind={filter} onSearch={setSearch} onKind={setFilter} />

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
        const reference = definitionReference(definition)
        return <DatasetFieldEntry key={'definition:' + definition.name} name={fieldDisplayName(definition, dataset.defaultLocale, locale)} title={reference}
          type={definition.requires ? t('datasets.requiresCount', { count: definition.requires.conditions.length })
            : t(definition.kind === 'filter' ? 'datasets.conditionType' : 'datasets.metricType')} onSelect={() => setSelection({ definition })}>
          {insertButton(reference, () => insertName(reference, true))}
        </DatasetFieldEntry>
      })}
    </ul> : null}
    {!showsColumns && !measures.length && !definitions.length ? <p className="muted">{t('common.nothingMatches')}</p> : null}
    {selection ? <DatasetFieldDrawer {...selection} definitions={dataset.dataDefinitions} defaultLocale={dataset.defaultLocale} sqlDefinitionReference onClose={() => setSelection(undefined)}
      footer={selection.node?.sql || selection.measure || selection.definition ? <Button size="sm" type="button"
        aria-label={t('sql.insertField', { name: selection.node?.path ?? selection.measure?.name ?? (selection.definition ? definitionReference(selection.definition) : '') })}
        icon={<PlusIcon size={13} />} onClick={() => {
          if (selection.node) insertColumn(selection.node)
          if (selection.measure) insertName(selection.measure.name)
          if (selection.definition) insertName(definitionReference(selection.definition), true)
          setSelection(undefined)
        }}>{t('sql.insertReference')}</Button> : null} /> : null}
  </section>
}
