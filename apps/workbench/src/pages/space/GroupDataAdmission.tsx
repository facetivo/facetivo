import { useDeferredValue, useState } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CloseIcon } from '@console/components/icons'
import { Button, Field, IconButton, Input, Modal, Select, Spinner, Tabs } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import type { GroupDataAdmission as Admission, GroupDataChoice } from '@console/types'
import { nextPage, useLoaded } from '../../paging'

export function GroupDataAdmission({ groupId }: { groupId: string }) {
  const { t, errorText } = useI18n()
  const [editing, setEditing] = useState(false)
  const admissionKey = ['groups', groupId, 'data-admission']
  const query = useQuery({ queryKey: admissionKey, queryFn: () => api.groupDataAdmission(groupId) })

  return <section className="wb-settings-section wb-group-data">
    <div className="wb-settings-head">
      <h2 className="wb-settings-title">{t('spaces.dataAdmission')}</h2>
      <p className="wb-settings-hint">{t('spaces.dataAdmissionHint')}</p>
    </div>
    {query.isPending ? <Spinner /> : null}
    {query.isError ? <p className="wb-settings-error" role="alert">{errorText(query.error)}{' '}
      <Button size="sm" onClick={() => void query.refetch()}>{t('common.retry')}</Button></p> : null}
    {query.data ? <>
      <div className="wb-settings-actions">
        <Button onClick={() => setEditing(true)}>{t('spaces.dataAdmissionEdit')}</Button>
        <span className="wb-settings-note">{query.data.mode === 'all' ? t('spaces.dataAdmissionAll')
          : t('spaces.dataAdmissionSummary', { datasets: query.data.datasets.length, domains: query.data.domains.length })}</span>
      </div>
      {editing ? <AdmissionDialog groupId={groupId} initial={query.data}
        onClose={() => setEditing(false)}
        onReload={() => query.refetch().then(({ data }) => data)} /> : null}
    </> : null}
  </section>
}

function AdmissionDialog({ groupId, initial, onClose, onReload }: {
  groupId: string
  initial: Admission
  onClose: () => void
  onReload: () => Promise<Admission | undefined>
}) {
  const { t, errorText, fieldText, locale } = useI18n()
  const client = useQueryClient()
  const [baseline, setBaseline] = useState(initial)
  const [draft, setDraft] = useState(initial)
  const [kind, setKind] = useState<'domains' | 'datasets'>('domains')
  const [search, setSearch] = useState('')
  const [reloading, setReloading] = useState(false)
  const query = useDeferredValue(search.trim())
  const selectedOnly = draft.mode === 'selected'
  const domainMode = kind === 'domains'
  const domains = useQuery({
    queryKey: ['groups', groupId, 'admission-domains'],
    queryFn: () => api.groupAdmissionDomains(groupId),
    enabled: selectedOnly && domainMode,
  })
  const datasets = useInfiniteQuery({
    queryKey: ['groups', groupId, 'admission-datasets', query],
    queryFn: ({ pageParam }) => api.groupAdmissionDatasets(groupId, { q: query, page: pageParam, pageSize: 30 }),
    enabled: selectedOnly && !domainMode,
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const loadedDatasets = useLoaded(datasets.data)
  const options = domainMode ? (domains.data?.items ?? []).filter((item) =>
    item.name.toLocaleLowerCase(locale).includes(query.toLocaleLowerCase(locale))) : loadedDatasets
  const current = domainMode ? domains : datasets
  const save = useMutation({
    mutationFn: () => api.setGroupDataAdmission(groupId, {
      mode: draft.mode, expectedVersion: baseline.version,
      datasetIds: draft.datasets.map((item) => item.id), domainIds: draft.domains.map((item) => item.id),
    }),
    onSuccess: (saved) => {
      client.setQueryData(['groups', groupId, 'data-admission'], saved)
      for (const key of ['datasets', 'dataset-domains', 'dataset', 'dataset-shape', 'dataset-sql-shape', 'dataset-values',
        'sql-datasets', 'sql-run', 'sql-result', 'chart', 'chart-compare']) {
        void client.resetQueries({ queryKey: [key] })
      }
      onClose()
    },
  })
  const saving = save.isPending || reloading
  const conflict = save.error instanceof ApiError && save.error.status === 409
  const sameChoices = (before: GroupDataChoice[], after: GroupDataChoice[]) =>
    before.length === after.length && before.every((item) => after.some((other) => other.id === item.id))
  const dirty = draft.mode !== baseline.mode || !sameChoices(baseline.datasets, draft.datasets) || !sameChoices(baseline.domains, draft.domains)
  const select = (list: 'domains' | 'datasets', item: GroupDataChoice, checked: boolean) => {
    setDraft((value) => ({
      ...value, [list]: checked ? [...value[list], { id: item.id, name: item.name }] : value[list].filter((one) => one.id !== item.id),
    }))
  }
  const checked = new Set(draft[kind].map((item) => item.id))

  return <Modal open size="md" title={t('spaces.dataAdmission')} busy={saving} onClose={() => { if (!saving) onClose() }}
    footer={<>
      <Button variant="ghost" disabled={saving} onClick={onClose}>{t('common.cancel')}</Button>
      <Button variant="primary" disabled={!dirty || saving || conflict} loading={save.isPending} onClick={() => save.mutate()}>
        {t('common.saveChanges')}
      </Button>
    </>}>
    <div className="form-stack">
      <Field label={t('spaces.dataAdmissionMode')}>
        <Select value={draft.mode} disabled={saving} onChange={(event) => setDraft({ ...draft, mode: event.target.value as Admission['mode'] })}>
          <option value="all">{t('spaces.dataAdmissionAll')}</option>
          <option value="selected">{t('spaces.dataAdmissionSelected')}</option>
        </Select>
      </Field>
      {selectedOnly ? <>
        <p className="field-hint">{t('spaces.dataAdmissionSelectedHint')}</p>
        {draft.domains.length || draft.datasets.length ? <ul className="grant-list" aria-label={t('spaces.dataAdmissionSelected')}>
          {(['domains', 'datasets'] as const).flatMap((list) => draft[list].map((item) => <li className="grant-chip" key={list + ':' + item.id}>
            <span className="grant-kind">{t(list === 'domains' ? 'datasets.domain' : 'datasets.detailTitle')}</span>
            <span className="grant-name" title={item.name}>{item.name}</span>
            <IconButton disabled={saving} className="grant-remove" label={t('datasource.grantRemove', { name: item.name })}
              onClick={() => select(list, item, false)}><CloseIcon size={12} /></IconButton>
          </li>))}
        </ul> : <p className="field-hint">{t('spaces.dataAdmissionNone')}</p>}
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
      </> : null}
      {save.error ? <div><p role="alert" className="field-error">
        {Object.values(fieldText(save.error)).join(' ') || errorText(save.error)}
      </p>{conflict ? <Button size="sm" disabled={saving} onClick={async () => {
        setReloading(true)
        try {
          const updated = await onReload()
          if (updated) { setBaseline(updated); setDraft(updated); save.reset() }
        } finally {
          setReloading(false)
        }
      }}>{t('datasets.reloadAccess')}</Button> : null}</div> : null}
    </div>
  </Modal>
}
