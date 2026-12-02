import { useState } from 'react'
import { IconButton, Input, Menu } from '@console/components/ui'
import { ChevronDownIcon, FunnelIcon, PlusIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { localizedText } from '@console/lib/text'
import type { DatasetShape } from '@console/types'
import './dataset-sql-fields.css'

const fieldRoles = {
  dimension: 'datasets.dimension',
  filter: 'datasets.filterable',
  aggregate: 'datasets.aggregatable',
  temporal: 'datasets.temporal',
  computed: 'sql.computedColumns',
  measure: 'datasets.tabMeasures',
  definition: 'datasets.dataDefinitions',
} as const

type FieldRole = keyof typeof fieldRoles
type Filter = 'all' | FieldRole
const filters: Filter[] = ['all', ...Object.keys(fieldRoles) as FieldRole[]]

export function DatasetSQLFields({ dataset, insertName }: { dataset: DatasetShape; insertName: (name: string, literal?: boolean) => void }) {
  const { t, locale } = useI18n()
  const [filter, setFilter] = useState<Filter>('all')
  const [search, setSearch] = useState('')
  const [expanded, setExpanded] = useState('')
  const roleLabel = (role: Filter) => t(role === 'all' ? 'sql.allFields' : fieldRoles[role])
  const filterLabel = `${t('sql.fieldKind')} · ${roleLabel(filter)}`
  const fields = [
    ...dataset.columns.map((column) => ({
      ...column,
      key: `column:${column.name}`,
      roles: [
        ...(column.show ? ['dimension' as const] : []),
        ...(column.filter ? ['filter' as const] : []),
        ...(column.aggregate ? ['aggregate' as const] : []),
        ...(column.time ? ['temporal' as const] : []),
        ...(column.expression ? ['computed' as const] : []),
      ],
    })),
    ...dataset.measures.map((measure) => ({
      ...measure, key: `measure:${measure.name}`, roles: ['measure' as const], type: '',
    })),
    ...(dataset.dataDefinitions ?? []).map((one) => ({
      ...one, name: '@' + one.name, key: `definition:${one.name}`, roles: ['definition' as const],
      type: t(one.kind === 'metric' ? 'datasets.dataDefinitionMetric' : 'datasets.dataDefinitionFilter'),
      labels: undefined,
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
      <IconButton type="button" label={t('sql.insertReference')} onClick={() => insertName(dataset.slug)}><PlusIcon size={15} /></IconButton>
    </header>
    {dataset.resultMode === 'aggregate' ? <p className="field-hint">{t('datasets.aggregateOnlyHint')}</p> : null}
    <div className="dataset-sql-field-filters">
      <Input aria-label={t('datasets.content.searchFields')} placeholder={t('datasets.content.searchFields')}
        value={search} onChange={(event) => setSearch(event.target.value)} />
      <Menu label={t('sql.fieldKind')} panelWidth={176}
        trigger={<IconButton label={filterLabel} aria-label={filterLabel} data-filter-active={filter !== 'all' || undefined}>
          <FunnelIcon size={15} />
        </IconButton>}
        items={filters.map((value) => ({ label: roleLabel(value), checked: filter === value, onSelect: () => setFilter(value) }))} />
    </div>
    <ul>
      {matching.map((field) => {
        const isOpen = expanded === field.key
        return <li key={field.key}>
          <div className="dataset-sql-field-row">
            <button type="button" className="btn btn-ghost btn-sm" aria-expanded={isOpen} title={field.name}
              onClick={() => setExpanded(isOpen ? '' : field.key)}>
              <ChevronDownIcon size={12} />
              <span className="dataset-sql-field-label" title={field.label}>{field.label}</span>
            </button>
            <IconButton type="button" label={t('sql.insertField', { name: field.name })}
              onClick={() => field.key.startsWith('definition:') ? insertName(field.name, true) : insertName(field.name)}>
              <PlusIcon size={13} />
            </IconButton>
          </div>
          {isOpen ? <div className="dataset-sql-field-detail">
            {field.label !== field.name ? <p className="dataset-sql-field-detail-label">{field.label}</p> : null}
            <p><code>{field.name}</code>{field.type ? <span className="muted"> · {field.type}</span> : null}</p>
            {field.roles.length ? <p className="muted">{field.roles.map(roleLabel).join(' · ')}</p> : null}
            {field.description ? <p>{field.description}</p> : null}
            {field.expression ? <pre aria-label={t('datasets.measureExpression')}>{field.expression}</pre> : null}
          </div> : null}
        </li>
      })}
    </ul>
    {!matching.length ? <p className="muted">{t('common.nothingMatches')}</p> : null}
  </section>
}
