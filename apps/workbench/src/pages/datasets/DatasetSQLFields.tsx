import { useState } from 'react'
import { Button, IconButton, Input, Select } from '@console/components/ui'
import { ChevronDownIcon, PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { localizedText } from '@console/lib/text'
import type { DatasetShape } from '@console/types'
import './dataset-sql-fields.css'

const filters = [
  ['all', 'sql.allFields'],
  ['dimension', 'datasets.dimension'],
  ['aggregate', 'datasets.aggregatable'],
  ['computed', 'sql.computedColumns'],
  ['measure', 'datasets.tabMeasures'],
] as const

type Filter = (typeof filters)[number][0]

export function DatasetSQLFields({ dataset, insertName }: { dataset: DatasetShape; insertName: (name: string) => void }) {
  const { t, locale } = useI18n()
  const [filter, setFilter] = useState<Filter>('all')
  const [search, setSearch] = useState('')
  const [expanded, setExpanded] = useState('')
  const fields = [
    ...dataset.columns.map((column) => ({
      ...column,
      key: `column:${column.name}`,
      roles: [
        ...(column.show ? ['dimension' as const] : []),
        ...(column.aggregate ? ['aggregate' as const] : []),
        ...(column.expression ? ['computed' as const] : []),
      ],
    })),
    ...dataset.measures.map((measure) => ({
      ...measure, key: `measure:${measure.name}`, roles: ['measure' as const], type: '',
    })),
  ].map((field) => ({
    ...field,
    label: localizedText(field.labels, dataset.defaultLocale, locale) || field.name,
  }))
  const term = search.trim().toLocaleLowerCase(locale)
  const matching = fields.filter((field) =>
    (filter === 'all' || field.roles.some((role) => role === filter)) &&
    [field.name, field.label].some((value) => value.toLocaleLowerCase(locale).includes(term)))

  return <section className="dataset-sql-fields" aria-label={t('sql.datasetFields', { name: dataset.name })}>
    <header>
      <h3 title={dataset.name}>{dataset.name}</h3>
      <Button size="sm" onClick={() => insertName(dataset.slug)}>{t('sql.insertReference')}</Button>
    </header>
    <div className="dataset-sql-field-filters">
      <Input aria-label={t('datasets.content.searchFields')} placeholder={t('datasets.content.searchFields')}
        value={search} onChange={(event) => setSearch(event.target.value)} />
      <Select aria-label={t('sql.fieldKind')} value={filter} onChange={(event) => setFilter(event.target.value as Filter)}>
        {filters.map(([value, label]) => <option key={value} value={value}>{t(label)}</option>)}
      </Select>
    </div>
    <ul>
      {matching.map((field) => {
        const isOpen = expanded === field.key
        const roles = filters.filter(([value]) => field.roles.some((role) => role === value)).map(([, label]) => t(label))
        return <li key={field.key}>
          <div className="dataset-sql-field-row">
            <button type="button" className="btn btn-ghost btn-sm" aria-expanded={isOpen} title={field.name}
              onClick={() => setExpanded(isOpen ? '' : field.key)}>
              <ChevronDownIcon size={12} />
              <span>{field.label}</span>
              {roles.length ? <small title={roles.join(' · ')}>{roles.join(' · ')}</small> : null}
            </button>
            <IconButton type="button" label={t('sql.insertField', { name: field.name })} onClick={() => insertName(field.name)}>
              <PlusIcon size={13} />
            </IconButton>
          </div>
          {isOpen ? <div className="dataset-sql-field-detail">
            <p><code>{field.name}</code>{field.type ? <span className="muted"> · {field.type}</span> : null}</p>
            {roles.length ? <p className="muted">{roles.join(' · ')}</p> : null}
            {field.description ? <p>{field.description}</p> : null}
            {field.expression ? <pre aria-label={t('datasets.measureExpression')}>{field.expression}</pre> : null}
          </div> : null}
        </li>
      })}
    </ul>
    {!matching.length ? <p className="muted">{t('common.nothingMatches')}</p> : null}
  </section>
}
