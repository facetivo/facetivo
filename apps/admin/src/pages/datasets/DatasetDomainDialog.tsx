import { useState } from 'react'
import { Button, Field, Input, Modal, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import type { DataSource, DatasetDomain } from '@console/types'

export function DatasetDomainDialog({ domain, sources, onClose, onSaved }: {
  domain?: DatasetDomain
  sources: DataSource[]
  onClose: () => void
  onSaved: (id: string | undefined) => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const { can } = useAuth()
  const [name, setName] = useState(domain?.name ?? '')
  const [description, setDescription] = useState(domain?.description ?? '')
  const [source, setSource] = useState(domain?.dataSourceId ?? '')
  const [busy, setBusy] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const save = async () => {
    if (busy) return
    setBusy(true)
    setError('')
    setFields({})
    try {
      if (domain && confirming) {
        await api.deleteDatasetDomain(domain.id, domain.version!)
        onSaved(undefined)
      } else {
        const result = domain
          ? await api.updateDatasetDomain(domain.id, { name, description, expectedVersion: domain.version! })
          : await api.createDatasetDomain({ name, description, dataSourceId: source })
        onSaved(result.domain.id)
      }
    } catch (err) {
      setError(errorText(err))
      setFields(fieldText(err))
    } finally {
      setBusy(false)
    }
  }

  return <Modal open size="sm" title={t(domain ? 'datasets.domainEdit' : 'datasets.domainNew')} onClose={() => { if (!busy) onClose() }}
    footer={<>
      {domain?.datasetCount === 0 && can('data:datasets:delete') && !confirming ? <Button variant="ghost" disabled={busy} onClick={() => setConfirming(true)}>{t('common.delete')}</Button> : null}
      <Button variant="ghost" disabled={busy} onClick={onClose}>{t('common.cancel')}</Button>
      <Button variant={confirming ? 'danger' : 'primary'} loading={busy} disabled={!name.trim() || !source} onClick={() => void save()}>
        {t(confirming ? 'common.delete' : 'common.save')}
      </Button>
    </>}>
    {confirming ? <p>{domain?.name}</p> : <div className="form-stack">
      <Field label={t('datasets.name')} htmlFor="dataset-domain-name" error={fields.name}>
        <Input id="dataset-domain-name" required value={name} maxLength={100} onChange={(event) => setName(event.target.value)} />
      </Field>
      <Field label={t('datasets.description')} htmlFor="dataset-domain-description" error={fields.description}>
        <textarea id="dataset-domain-description" className="input" value={description} maxLength={2000} onChange={(event) => setDescription(event.target.value)} />
      </Field>
      <Field label={t('datasets.dataSource')} htmlFor="dataset-domain-source" error={fields.dataSourceId}>
        <Select id="dataset-domain-source" required value={source} disabled={Boolean(domain)} onChange={(event) => setSource(event.target.value)}>
          <option value="">{t('datasets.dataSource')}</option>
          {sources.map((one) => <option value={one.id} key={one.id}>{one.name}</option>)}
        </Select>
      </Field>
    </div>}
    {error ? <p className="field-error" role="alert">{error}</p> : null}
  </Modal>
}
