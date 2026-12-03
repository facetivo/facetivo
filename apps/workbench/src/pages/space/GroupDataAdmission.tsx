import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Field, Modal, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import type { GroupDataAdmission as Admission, GroupDataChoice } from '@console/types'
import { DataScopeChoices } from './DataScopeChoices'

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
        <span className="wb-settings-note">{query.data.mode === 'all' ? t('spaces.dataAdmissionAll')
          : t('spaces.dataAdmissionSummary', { datasets: query.data.datasets.length, domains: query.data.domains.length })}</span>
        <Button size="sm" onClick={() => setEditing(true)}>{t('spaces.dataAdmissionEdit')}</Button>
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
  const { t, errorText, fieldText } = useI18n()
  const client = useQueryClient()
  const [baseline, setBaseline] = useState(initial)
  const [draft, setDraft] = useState(initial)
  const [reloading, setReloading] = useState(false)
  const save = useMutation({
    mutationFn: () => api.setGroupDataAdmission(groupId, {
      mode: draft.mode, expectedVersion: baseline.version,
      datasetIds: draft.datasets.map((item) => item.id), domainIds: draft.domains.map((item) => item.id),
    }),
    onSuccess: (saved) => {
      client.setQueryData(['groups', groupId, 'data-admission'], saved)
      for (const key of ['datasets', 'dataset-domains', 'dataset', 'dataset-shape', 'dataset-sql-shape', 'dataset-definitions', 'dataset-values',
        'sql-datasets', 'sql-run', 'sql-result', 'chart', 'chart-compare']) {
        void client.resetQueries({ queryKey: [key] })
      }
      onClose()
    },
  })
  const saving = save.isPending || reloading
  const selectedOnly = draft.mode === 'selected'
  const conflict = save.error instanceof ApiError && save.error.status === 409
  const sameChoices = (before: GroupDataChoice[], after: GroupDataChoice[]) =>
    before.length === after.length && before.every((item) => after.some((other) => other.id === item.id))
  const dirty = draft.mode !== baseline.mode || !sameChoices(baseline.datasets, draft.datasets) || !sameChoices(baseline.domains, draft.domains)

  return <Modal open size="md" title={t('spaces.dataAdmission')} busy={saving} onClose={() => { if (!saving) onClose() }}
    footer={<>
      <Button variant="ghost" disabled={saving} onClick={onClose}>{t('common.cancel')}</Button>
      <Button variant="primary" disabled={!dirty || saving || conflict} loading={save.isPending} onClick={() => save.mutate()}>
        {t('common.saveChanges')}
      </Button>
    </>}>
    <div className="form-stack">
      <Field label={t('spaces.dataAdmissionMode')} htmlFor="space-admission-mode">
        <Select id="space-admission-mode" value={draft.mode} disabled={saving} onChange={(event) => setDraft({ ...draft, mode: event.target.value as Admission['mode'] })}>
          <option value="all">{t('spaces.dataAdmissionAll')}</option>
          <option value="selected">{t('spaces.dataAdmissionSelected')}</option>
        </Select>
      </Field>
      {selectedOnly ? <DataScopeChoices groupId={groupId} draft={draft} saving={saving}
          label={t('spaces.dataAdmissionSelected')} hint={t('spaces.dataAdmissionSelectedHint')} empty={t('spaces.dataAdmissionNone')}
          onChange={(choices) => setDraft({ ...draft, ...choices })} /> : null}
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
