import { useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { SearchIcon } from '@console/components/icons'
import { Button, Spinner, Tabs } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { GroupDataChoice, GroupDatasetChoice } from '@console/types'
import { nextPage, useDirectoryQuery, useLoaded } from '../../paging'
import { PanelSearch } from '../shell/Pane'

export interface DatasetSelections {
  datasets: GroupDataChoice[]
  domains: GroupDataChoice[]
}

export function sameDataSelections(before: DatasetSelections, after: DatasetSelections) {
  return (['domains', 'datasets'] as const).every((kind) => {
    if (before[kind].length !== after[kind].length) return false
    const selected = new Set(before[kind].map((item) => item.id))
    return after[kind].every((item) => selected.has(item.id))
  })
}

export function DataScopeChoices({ groupId, draft, onChange, saving, empty, scrollInDrawer }: {
  groupId: string
  draft: DatasetSelections
  onChange: (value: DatasetSelections) => void
  saving: boolean
  empty: string
  scrollInDrawer?: boolean
}) {
  const { t, errorText, locale } = useI18n()
  const [kind, setKind] = useState<'domains' | 'datasets'>('domains')
  const [search, setSearch] = useState('')
  const [onlySelected, setOnlySelected] = useState(false)
  const query = useDirectoryQuery(search)
  const term = search.trim().toLocaleLowerCase(locale)
  const domainMode = kind === 'domains'
  const domains = useQuery({
    queryKey: ['groups', groupId, 'admission-domains'],
    queryFn: () => api.groupAdmissionDomains(groupId),
    enabled: domainMode && !onlySelected,
  })
  const datasets = useInfiniteQuery({
    queryKey: ['groups', groupId, 'admission-datasets', query],
    queryFn: ({ pageParam }) => api.groupAdmissionDatasets(groupId, { q: query, page: pageParam, pageSize: 30 }),
    enabled: !domainMode && !onlySelected,
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const loadedDatasets = useLoaded(datasets.data)
  const current = domainMode ? domains : datasets
  const selected = draft[kind]
  const options: (GroupDataChoice | GroupDatasetChoice)[] = onlySelected || domainMode
    ? (onlySelected ? selected : domains.data?.items ?? []).filter((item) => item.name.toLocaleLowerCase(locale).includes(term))
    : loadedDatasets
  const checked = new Set(selected.map((item) => item.id))
  const select = (item: GroupDataChoice, checked: boolean) => onChange({
    ...draft, [kind]: checked ? [...selected, item] : selected.filter((one) => one.id !== item.id),
  })
  const pending = !onlySelected && (current.isPending || (!domainMode && query !== search.trim()))
  const failed = !onlySelected && current.isError
  const count = draft.domains.length + draft.datasets.length

  return <section className="wb-scope-picker" aria-label={t('spaces.dataAdmissionChoices')}>
    <Tabs value={kind} onChange={(value) => { setKind(value); setSearch('') }} label={t('spaces.dataAdmissionChoices')} items={[
      { value: 'domains', label: t('spaces.dataAdmissionDomains') },
      { value: 'datasets', label: t('nav.datasets') },
    ]} />
    <div className="wb-scope-tools">
      <PanelSearch value={search} onChange={setSearch} icon={<SearchIcon size={15} />}
        placeholder={t(domainMode ? 'spaces.dataAdmissionDomainSearch' : 'datasets.searchPlaceholder')}
        label={t(domainMode ? 'spaces.dataAdmissionDomainSearch' : 'datasets.searchLabel')} />
      <Button type="button" size="sm" aria-pressed={onlySelected} onClick={() => setOnlySelected(!onlySelected)}>
        {t('spaces.dataAdmissionOnlySelected', { count: selected.length })}
      </Button>
    </div>
    {pending ? <div className="wb-scope-state" role="status"><Spinner /></div> : null}
    {failed ? <div className="wb-scope-state" role="alert"><p className="field-error">{errorText(current.error)}</p>
      <Button type="button" size="sm" onClick={() => void current.refetch()}>{t('common.retry')}</Button></div> : null}
    {!pending && !failed && !options.length ? <p className="wb-scope-state field-hint" role="status">
      {onlySelected && !term ? t('spaces.dataAdmissionNothingSelected') : t(term ? 'common.nothingMatches' : 'spaces.dataAdmissionNoChoices')}
    </p> : null}
    {!pending && options.length ? <ul className="wb-admission-choices" data-scroll-in-drawer={scrollInDrawer || undefined}
      aria-label={t(domainMode ? 'spaces.dataAdmissionDomains' : 'nav.datasets')}>
      {options.map((item) => <li key={item.id}>
        <label className="wb-checkbox">
          <input type="checkbox" disabled={saving} checked={checked.has(item.id)} onChange={(event) => select(item, event.target.checked)} />
          <span title={item.name}>{item.name}</span>
          {'domainName' in item && item.domainName ? <small title={item.domainName}>{item.domainName}</small> : null}
        </label>
      </li>)}
    </ul> : null}
    {!onlySelected && !domainMode && !pending && !failed && datasets.hasNextPage ? <Button type="button" size="sm"
      loading={datasets.isFetchingNextPage} onClick={() => void datasets.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
    <p className="field-hint" role="status">{count
      ? t('spaces.dataAdmissionSummary', { datasets: draft.datasets.length, domains: draft.domains.length }) : empty}</p>
  </section>
}
