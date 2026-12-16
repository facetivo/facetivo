import { useId, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, IconButton, Modal, Spinner } from '@console/components/ui'
import { CloseIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { ApiError, adminApi as api } from '@console/lib/api'
import type { DatasetDomain, DatasetDomainAccess, DatasourceGrant } from '@console/types'
import { DatasetDomainPrincipalPicker, principalKey } from './DatasetDomainPrincipalPicker'

export function DatasetDomainAccessDialog({ domain, onClose }: { domain: DatasetDomain; onClose: () => void }) {
  const { t, errorText, fieldText } = useI18n()
  const grantLabelId = useId()
  const client = useQueryClient()
  const accessKey = ['dataset-domain-access', domain.id]
  const access = useQuery({ queryKey: accessKey, queryFn: () => api.datasetDomainAccess(domain.id) })
  const [draft, setDraft] = useState<DatasetDomainAccess>()
  const grants = draft?.grants ?? access.data?.grants ?? []
  const save = useMutation({
    mutationFn: (value: DatasetDomainAccess) => api.setDatasetDomainAccess(domain.id, value.grants, value.version),
    onSuccess: (updated) => {
      client.setQueryData(accessKey, updated)
      void client.invalidateQueries({ queryKey: ['dataset-domains'] })
      onClose()
    },
  })
  const chosen = new Set(grants.map(principalKey))
  const change = (next: DatasourceGrant[]) => {
    const current = draft ?? access.data
    if (!current) return
    save.reset()
    setDraft({ ...current, grants: next })
  }
  const different = draft && access.data && (draft.grants.length !== access.data.grants.length ||
    access.data.grants.some((previous) => !chosen.has(principalKey(previous))))
  const conflict = save.error instanceof ApiError && save.error.status === 409

  return <Modal open size="md" title={t('datasets.domainAccess')} onClose={() => { if (!save.isPending) onClose() }}
    description={domain.name} busy={save.isPending}
    footer={<>
      <Button variant="ghost" disabled={save.isPending} onClick={onClose}>{t('common.cancel')}</Button>
      <Button variant="primary" loading={save.isPending} disabled={!different || conflict} onClick={() => { if (draft) save.mutate(draft) }}>
        {t('common.save')}
      </Button>
    </>}>
    <div className="form-stack domain-access-form">
      <p className="field-hint">{t('datasets.domainAccessHint')}</p>
      {access.isPending ? <Spinner /> : null}
      {access.isError ? <div><p role="alert" className="field-error">{errorText(access.error)}</p>
        <Button size="sm" onClick={() => void access.refetch()}>{t('common.retry')}</Button></div> : null}
      {access.data ? <>
        <DatasetDomainPrincipalPicker
          chosen={chosen}
          disabled={save.isPending}
          onSelect={(principal) => change([...grants, principal])}>
          {grants.length ? <section className="domain-access-selection" aria-labelledby={grantLabelId}>
            <h3 id={grantLabelId}>{t('datasets.domainAccessSelected')} <span>{grants.length}</span></h3>
            <ul className="grant-list domain-access-grants" aria-label={t('datasets.domainAccessSelected')}>
              {grants.map((grant) => <li className="grant-chip" key={principalKey(grant)}>
                <span className="grant-kind">{t(grant.principalType === 'group' ? 'datasource.grantsGroups' : 'datasource.grantsPeople')}</span>
                <span className="grant-name" title={grant.name}>{grant.name || grant.principalId}</span>
                <IconButton className="grant-remove" label={t('datasource.grantRemove', { name: grant.name || grant.principalId })}
                  disabled={save.isPending} onClick={() => change(grants.filter((item) => principalKey(item) !== principalKey(grant)))}>
                  <CloseIcon size={12} />
                </IconButton>
              </li>)}
            </ul>
          </section> : <p className="muted">{t('datasets.domainAccessEmpty')}</p>}
        </DatasetDomainPrincipalPicker>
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
