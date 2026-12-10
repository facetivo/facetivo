import { useI18n } from '@console/i18n'
import type { Dataset, DatasetDomainList } from '@console/types'
import { Combobox } from '../../ui'
import './dataset-domains.css'

export function DatasetDomainPicker({ catalog, selected, onSelect }: {
  catalog?: DatasetDomainList
  selected: string | undefined
  onSelect: (id: string | undefined) => void
}) {
  const { t } = useI18n()
  if (!catalog || (!catalog.items.length && !catalog.standaloneCount)) return null
  const entries = [
    ...(catalog.standaloneCount > 0 ? [{ id: '', name: t('datasets.standaloneDatasets') }] : []),
    ...catalog.items,
  ]
  return <>
    <nav className="dataset-domain-picker" aria-label={t('datasets.catalogFilters')}>
      <button type="button" aria-pressed={selected === undefined} onClick={() => onSelect(undefined)}>{t('datasets.catalogAll')}</button>
      {entries.map(({ id, name }) => <button key={id} type="button" title={name} aria-pressed={selected === id} onClick={() => onSelect(id)}>
        <span className="dataset-domain-name">{name}</span>
      </button>)}
    </nav>
    <Combobox className="dataset-domain-compact" aria-label={t('datasets.catalogFilters')} value={selected ?? '*'}
      onChange={(id) => onSelect(id === '*' ? undefined : id)}
      options={[{ value: '*', label: t('datasets.catalogAll') }, ...entries.map(({ id, name }) => ({ value: id, label: name }))]} />
  </>
}

export function matchesDatasetDomain(dataset: Pick<Dataset, 'domainId'>, domainId: string | undefined) {
  return domainId === undefined || (dataset.domainId ?? '') === domainId
}
