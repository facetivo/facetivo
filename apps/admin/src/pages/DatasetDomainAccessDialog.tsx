import { useState } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Combobox, IconButton, Modal, Spinner } from '@console/components/ui'
import { CloseIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { ApiError, adminApi as api } from '@console/lib/api'
import type { DatasetDomain, DatasetDomainAccess, DatasourceGrant, Paginated } from '@console/types'

function nextPage(page: Pick<Paginated<unknown>, 'page' | 'pageSize' | 'total'>) {
  return page.page * page.pageSize < page.total ? page.page + 1 : undefined
}

export function DatasetDomainAccessDialog({ domain, onClose }: { domain: DatasetDomain; onClose: () => void }) {
  const { t, errorText, fieldText } = useI18n()
  const client = useQueryClient()
  const accessKey = ['dataset-domain-access', domain.id]
  const access = useQuery({ queryKey: accessKey, queryFn: () => api.datasetDomainAccess(domain.id) })
  const [draft, setDraft] = useState<DatasetDomainAccess>()
  const grants = draft?.grants ?? access.data?.grants ?? []
  const users = useInfiniteQuery({
    queryKey: ['users', 'domain-access'],
    queryFn: ({ pageParam }) => api.listUsers({ page: pageParam, pageSize: 100 }),
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const groups = useInfiniteQuery({
    queryKey: ['groups', 'domain-access'],
    queryFn: ({ pageParam }) => api.listGroups({ page: pageParam, pageSize: 100 }),
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const save = useMutation({
    mutationFn: (value: DatasetDomainAccess) => api.setDatasetDomainAccess(domain.id, value.grants, value.version),
    onSuccess: (updated) => {
      client.setQueryData(accessKey, updated)
      void client.invalidateQueries({ queryKey: ['dataset-domains'] })
      onClose()
    },
  })
  const principalKey = (grant: Pick<DatasourceGrant, 'principalId' | 'principalType'>) => grant.principalType + ':' + grant.principalId
  const chosen = new Set(grants.map(principalKey))
  const options = [
    ...(users.data?.pages.flatMap((page) => page.items) ?? []).map((user) => ({
      principal: { principalType: 'user' as const, principalId: user.id, name: user.name },
      group: t('datasource.grantsPeople'), keywords: user.username,
    })),
    ...(groups.data?.pages.flatMap((page) => page.items) ?? []).map((group) => ({
      principal: { principalType: 'group' as const, principalId: group.id, name: group.name },
      group: t('datasource.grantsGroups'), keywords: undefined,
    })),
  ].filter(({ principal }) => !chosen.has(principalKey(principal)))
  const change = (next: DatasourceGrant[]) => {
    const current = draft ?? access.data
    if (!current) return
    save.reset()
    setDraft({ ...current, grants: next })
  }
  const different = draft && access.data && (draft.grants.length !== access.data.grants.length ||
    access.data.grants.some((previous) => !chosen.has(principalKey(previous))))
  const conflict = save.error instanceof ApiError && save.error.status === 409
  const pickerError = users.error ?? groups.error

  return <Modal open size="md" title={t('datasets.domainAccess')} onClose={() => { if (!save.isPending) onClose() }}
    description={domain.name} busy={save.isPending}
    footer={<>
      <Button variant="ghost" disabled={save.isPending} onClick={onClose}>{t('common.cancel')}</Button>
      <Button variant="primary" loading={save.isPending} disabled={!different || conflict} onClick={() => { if (draft) save.mutate(draft) }}>
        {t('common.saveChanges')}
      </Button>
    </>}>
    <div className="form-stack">
      <p className="field-hint">{t('datasets.domainAccessHint')}</p>
      {access.isPending ? <Spinner /> : null}
      {access.isError ? <div><p role="alert" className="field-error">{errorText(access.error)}</p>
        <Button size="sm" onClick={() => void access.refetch()}>{t('common.retry')}</Button></div> : null}
      {access.data ? <>
        {grants.length ? <ul className="grant-list">
          {grants.map((grant) => <li className="grant-chip" key={principalKey(grant)}>
            <span className="grant-kind">{t(grant.principalType === 'group' ? 'datasource.grantsGroups' : 'datasource.grantsPeople')}</span>
            <span className="grant-name" title={grant.name}>{grant.name || grant.principalId}</span>
            <IconButton className="grant-remove" label={t('datasource.grantRemove', { name: grant.name || grant.principalId })}
              disabled={save.isPending} onClick={() => change(grants.filter((item) => principalKey(item) !== principalKey(grant)))}>
              <CloseIcon size={12} />
            </IconButton>
          </li>)}
        </ul> : <p className="muted">{t('datasets.domainAccessEmpty')}</p>}
        <Combobox aria-label={t('datasets.domainAccessAdd')} placeholder={t('datasets.domainAccessAdd')} value=""
          disabled={save.isPending || users.isPending || groups.isPending}
          options={options.map(({ principal, group, keywords }) => ({
            value: principalKey(principal), label: `${principal.name} · ${group}`, keywords,
          }))}
          onChange={(value) => {
            const selected = options.find(({ principal }) => principalKey(principal) === value)
            if (selected) change([...grants, selected.principal])
          }} />
        {users.hasNextPage || groups.hasNextPage ? <Button size="sm" disabled={save.isPending || users.isFetching || groups.isFetching}
          onClick={() => { if (users.hasNextPage) void users.fetchNextPage(); if (groups.hasNextPage) void groups.fetchNextPage() }}>
          {t('common.loadMore')}
        </Button> : null}
        {pickerError ? <div><p role="alert" className="field-error">{errorText(pickerError)}</p>
          <Button size="sm" onClick={() => { if (users.isError) void users.refetch(); if (groups.isError) void groups.refetch() }}>
            {t('common.retry')}
          </Button></div> : null}
      </> : null}
      {save.error ? <div><p role="alert" className="field-error">
        {Object.values(fieldText(save.error)).join(' ') || errorText(save.error)}
      </p>{conflict ? <Button size="sm" disabled={access.isFetching} onClick={() => {
        void access.refetch().then(({ isSuccess }) => {
          if (isSuccess) { setDraft(undefined); save.reset() }
        })
      }}>{t('datasets.reloadAccess')}</Button> : null}</div> : null}
    </div>
  </Modal>
}
