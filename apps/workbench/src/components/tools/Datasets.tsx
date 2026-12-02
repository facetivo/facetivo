import { useState } from 'react'
import { useI18n } from '@console/i18n'
import type { DatasetColumnShape, DatasetDefinition, DatasetMeasure, DatasetMeasureShape } from '@console/types'
import { columnFromShape, datasetFieldNodes, definitionKindLabel, definitionReference, fieldDisplayName, measureFromShape, type DatasetFieldNode } from '@console/components/dataset/fields/fieldMetadata'
import { DatasetFieldDrawer, DatasetFieldTree, DatasetFieldEntry } from '@console/components/dataset/fields/DatasetFieldTree'
import { flag, list, object, text } from './shared'

function fields(value: unknown): Record<string, unknown>[] {
  return list(value).map(object).filter((field) => text(field.name) || text(field.type))
}

// Tool responses may be replayed from older conversations, so keep wire decoding at this boundary.
function columnShape(row: Record<string, unknown>): DatasetColumnShape {
  const child = (value: unknown) => {
    const field = object(value)
    return text(field.type) ? columnShape(field) : undefined
  }
  return {
    name: text(row.name) ?? '', type: text(row.type) ?? 'other', description: text(row.description),
    descriptions: textMap(row.descriptions), labels: textMap(row.labels), nativeType: text(row.nativeType),
    format: object(row.format), tags: list(row.tags).flatMap(value => typeof value === 'string' ? [value] : []),
    expression: text(row.expression), show: flag(row.show), filter: flag(row.filter), aggregate: flag(row.aggregate),
    time: flag(row.time), keys: flag(row.keys), fields: fields(row.fields).map(columnShape),
    key: child(row.key), value: child(row.value), element: child(row.element),
  }
}

function textMap(value: unknown) {
  const entries = Object.entries(object(value)).flatMap(([key, value]) => typeof value === 'string' ? [[key, value]] : [])
  return entries.length ? Object.fromEntries(entries) : undefined
}

function measureShape(row: Record<string, unknown>): DatasetMeasureShape {
  return { name: text(row.name) ?? '', description: text(row.description), labels: textMap(row.labels),
    descriptions: textMap(row.descriptions), expression: text(row.expression),
    tags: list(row.tags).flatMap(value => typeof value === 'string' ? [value] : []) }
}

export function DatasetDescription({ result }: { result: Record<string, unknown> }) {
  const { t, locale } = useI18n()
  const [selection, setSelection] = useState<{ node?: DatasetFieldNode; measure?: DatasetMeasure; definition?: DatasetDefinition }>()
  const defaultLocale = text(result.defaultLocale) ?? 'en'
  const columns = datasetFieldNodes(fields(result.columns).map(columnShape).map(columnFromShape))
  const measures = fields(result.measures).map(measureShape).map(measureFromShape)
  const definitions = fields(result.dataDefinitions)
  const name = text(result.name) ?? text(result.slug)
  if (!name && !columns.length && !measures.length && !definitions.length) return null
  const description = text(result.description)
  return <div className="tool-dataset">
    {name ? <strong className="tool-dataset-name">{name}</strong> : null}
    {description ? <p className="tool-dataset-description">{description}</p> : null}
    {columns.length ? <details className="tool-dataset-section" open><summary>{t('datasets.tabColumns')} · {columns.length}</summary>
      <DatasetFieldTree nodes={columns} defaultLocale={defaultLocale} onSelect={node => setSelection({ node })} />
    </details> : null}
    {measures.length ? <details className="tool-dataset-section"><summary>{t('datasets.tabMeasures')} · {measures.length}</summary>
      <ul className="dataset-field-tree">{measures.map(measure => <DatasetFieldEntry key={measure.name}
        name={fieldDisplayName(measure, defaultLocale, locale)} title={measure.name}
        type={t('datasets.fieldMeasure')} onSelect={() => setSelection({ measure })} />)}</ul>
    </details> : null}
    {definitions.length ? <details className="tool-dataset-section" open><summary>{t('datasets.dataDefinitions')} · {definitions.length}</summary>
      <ul className="dataset-field-tree">{definitions.map(row => {
        const name = text(row.name)
        if (!name) return null
        const definition: DatasetDefinition = {
          name, kind: row.kind === 'filter' ? 'filter' : 'metric', version: typeof row.version === 'number' ? row.version : 0,
          expression: text(row.expression) ?? '', description: text(row.description) ?? '',
        }
        const reference = definitionReference(definition)
        return <DatasetFieldEntry key={reference} name={reference} type={t(definitionKindLabel(definition))}
          onSelect={() => setSelection({ definition })} />
      })}</ul>
    </details> : null}
    {selection ? <DatasetFieldDrawer {...selection} defaultLocale={defaultLocale} onClose={() => setSelection(undefined)} /> : null}
  </div>
}
