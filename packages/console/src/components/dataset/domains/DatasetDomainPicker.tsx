import { useI18n } from '@console/i18n'
import type { Dataset, DatasetDomainList } from '@console/types'
import { CloseIcon } from '../../icons'
import { Combobox } from '../../ui'
import './dataset-domains.css'

export function DatasetDomainPicker({ catalog, selected, onSelect, variant = 'responsive', loading }: {
  catalog?: DatasetDomainList
  selected: string | undefined
  onSelect: (id: string | undefined) => void
  variant?: 'responsive' | 'select'
  loading?: boolean
}) {
  const { t } = useI18n()
  if (!catalog?.items.length && !selected) return null

  // The API uses an empty string for standalone datasets and no domain for the full catalog.
  const entries = [
    ...(catalog?.standaloneCount || selected === '' ? [{ id: '', name: t('datasets.standaloneDatasets') }] : []),
    ...(catalog?.items ?? []),
  ]
  const unavailable = selected !== undefined && !entries.some(({ id }) => id === selected)
  const buttons = variant === 'responsive' && !unavailable
  return <>
    {buttons ? <nav className="dataset-domain-picker" aria-label={t('datasets.catalogFilters')}>
      {entries.map(({ id, name }) => (
        <button key={id} type="button" title={name} aria-pressed={selected === id}
          onClick={() => onSelect(selected === id ? undefined : id)}>
          <span className="dataset-domain-name">{name}</span>
          {selected === id ? <CloseIcon size={14} /> : null}
        </button>
      ))}
    </nav> : null}
    <Combobox
      className={buttons ? 'dataset-domain-compact' : 'dataset-domain-select'}
      aria-label={t('datasets.catalogFilters')}
      value={selected}
      placeholder={unavailable && !loading ? t('datasets.domainUnavailable') : t('datasets.domain')}
      onChange={onSelect}
      clear={{ label: t('datasets.clearDomain'), onClick: () => onSelect(undefined) }}
      options={entries.map(({ id, name }) => ({ value: id, label: name }))}
    />
  </>
}

export function matchesDatasetDomain(dataset: Pick<Dataset, 'domainId'>, domainId: string | undefined) {
  return domainId === undefined || (dataset.domainId ?? '') === domainId
}
