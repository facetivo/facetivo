import { useDeferredValue, useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { CloseIcon } from '@console/components/icons'
import { Button, IconButton, Input, Spinner, Tabs } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { GroupDataChoice } from '@console/types'
import { nextPage, useLoaded } from '../../paging'

export interface DatasetSelections {
  datasets: GroupDataChoice[]
  domains: GroupDataChoice[]
}

export function DataScopeChoices({ groupId, draft, onChange, saving, label, hint, empty }: {
  groupId: string
  draft: DatasetSelections
  onChange: (value: DatasetSelections) => void
  saving: boolean
  label: string
  hint: string
  empty: string
}) {
  const { t, errorText, locale } = useI18n()
  const [kind, setKind] = useState<'domains' | 'datasets'>('domains')
  const [search, setSearch] = useState('')
  const query = useDeferredValue(search.trim())
  const domainMode = kind === 'domains'
  const domains = useQuery({
    queryKey: ['groups', groupId, 'admission-domains'],
    queryFn: () => api.groupAdmissionDomains(groupId),
    enabled: domainMode,
  })
  const datasets = useInfiniteQuery({
    queryKey: ['groups', groupId, 'admission-datasets', query],
    queryFn: ({ pageParam }) => api.groupAdmissionDatasets(groupId, { q: query, page: pageParam, pageSize: 30 }),
    enabled: !domainMode,
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const loadedDatasets = useLoaded(datasets.data)
  const options = domainMode ? (domains.data?.items ?? []).filter((item) =>
    item.name.toLocaleLowerCase(locale).includes(query.toLocaleLowerCase(locale))) : loadedDatasets
  const current = domainMode ? domains : datasets
  const select = (list: 'domains' | 'datasets', item: GroupDataChoice, checked: boolean) => {
    onChange({
      ...draft, [list]: checked ? [...draft[list], { id: item.id, name: item.name }] : draft[list].filter((one) => one.id !== item.id),
    })
  }
  const checked = new Set(draft[kind].map((item) => item.id))

  return <>
    <p className="field-hint">{hint}</p>
    {draft.domains.length || draft.datasets.length ? <ul className="grant-list" aria-label={label}>
      {(['domains', 'datasets'] as const).flatMap((list) => draft[list].map((item) => <li className="grant-chip" key={list + ':' + item.id}>
        <span className="grant-kind">{t(list === 'domains' ? 'datasets.domain' : 'datasets.detailTitle')}</span>
        <span className="grant-name" title={item.name}>{item.name}</span>
        <IconButton disabled={saving} className="grant-remove" label={t('datasource.grantRemove', { name: item.name })}
          onClick={() => select(list, item, false)}><CloseIcon size={12} /></IconButton>
      </li>))}
    </ul> : <p className="field-hint">{empty}</p>}
    <Tabs value={kind} onChange={(value) => { setKind(value); setSearch('') }} label={t('spaces.dataAdmissionChoices')} items={[
      { value: 'domains', label: t('spaces.dataAdmissionDomains') },
      { value: 'datasets', label: t('nav.datasets') },
    ]} />
    <Input value={search} onChange={(event) => setSearch(event.target.value)}
      placeholder={t(domainMode ? 'spaces.dataAdmissionDomainSearch' : 'datasets.searchPlaceholder')}
      aria-label={t(domainMode ? 'spaces.dataAdmissionDomainSearch' : 'datasets.searchLabel')} />
    {current.isPending ? <Spinner /> : null}
    {current.isError ? <div><p role="alert" className="field-error">{errorText(current.error)}</p>
      <Button size="sm" onClick={() => void current.refetch()}>{t('common.retry')}</Button></div> : null}
    {!options.length && current.isSuccess ? <p className="muted">{t('common.nothingMatches')}</p> : null}
    {options.length ? <ul className="wb-admission-choices" aria-label={t('spaces.dataAdmissionChoices')}>
      {options.map((item) => <li key={item.id}>
        <label className="wb-checkbox">
          <input type="checkbox" disabled={saving} checked={checked.has(item.id)} onChange={(event) => select(kind, item, event.target.checked)} />
          <span title={item.name}>{item.name}</span>
          {'domainName' in item && item.domainName ? <small title={item.domainName}>{item.domainName}</small> : null}
        </label>
      </li>)}
    </ul> : null}
    {!domainMode && datasets.hasNextPage ? <Button size="sm" disabled={datasets.isFetchingNextPage}
      onClick={() => void datasets.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
  </>
}
