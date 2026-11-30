import { useI18n } from '@console/i18n'
import type { Dataset, DatasetDomainList } from '@console/types'
import './dataset-domains.css'

export function DatasetDomainPicker({ catalog, selected, onSelect }: {
  catalog?: DatasetDomainList
  selected: string | undefined
  onSelect: (id: string | undefined) => void
}) {
  const { t } = useI18n()
  if (!catalog || (!catalog.items.length && !catalog.standaloneCount)) return null
  const entries = [
    ...(catalog.standaloneCount > 0 ? [{ id: '', name: t('datasets.standaloneDatasets'), count: catalog.standaloneCount }] : []),
    ...catalog.items.map((domain) => ({ id: domain.id, name: domain.name, count: domain.datasetCount })),
  ]
  return <nav className="dataset-domain-picker" aria-label={t('datasets.catalogFilters')}>
    <button type="button" aria-pressed={selected === undefined} onClick={() => onSelect(undefined)}>{t('datasets.catalogAll')}</button>
    {entries.map(({ id, name, count }) => <button key={id} type="button" title={name} aria-pressed={selected === id} onClick={() => onSelect(id)}>
      <span className="dataset-domain-name">{name}</span><span className="dataset-domain-count">{count}</span>
    </button>)}
  </nav>
}

export function groupDatasets<T extends Pick<Dataset, 'domainId' | 'domainName'>>(items: T[]) {
  const groups = new Map<string, { id: string; name: string; items: T[] }>()
  for (const item of items) {
    const id = item.domainId ?? ''
    const found = groups.get(id)
    if (found) found.items.push(item)
    else groups.set(id, { id, name: item.domainName ?? '', items: [item] })
  }
  return [...groups.values()]
}
