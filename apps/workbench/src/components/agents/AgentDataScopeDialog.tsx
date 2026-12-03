import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Field, Modal, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { DataScopeChoices, type DatasetSelections } from '../../pages/space/DataScopeChoices'

type ScopeDraft = DatasetSelections & { custom: boolean; version: number }

export function AgentDataScopeDialog({ agentId, groupId, onClose }: {
  agentId: string
  groupId: string
  onClose: () => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const client = useQueryClient()
  const scopeKey = ['agent-data-scope', groupId, agentId]
  const scope = useQuery({ queryKey: scopeKey, queryFn: () => api.agentDataScope(groupId, agentId), staleTime: 0 })
  const [draft, setDraft] = useState<ScopeDraft>()
  const value = draft ?? scope.data
  const save = useMutation({
    mutationFn: (current: ScopeDraft) => api.setAgentDataScope(groupId, agentId, current.version, current.custom ? {
      datasetIds: current.datasets.map((item) => item.id), domainIds: current.domains.map((item) => item.id),
    } : null),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: scopeKey })
      void client.invalidateQueries({ queryKey: ['agent', agentId] })
      void client.invalidateQueries({ queryKey: ['agents'] })
      onClose()
    },
  })
  const conflict = save.error instanceof ApiError && save.error.status === 409
  const busy = save.isPending || scope.isFetching
  return <Modal open size="md" title={t('agents.dataScope')} busy={save.isPending}
    onClose={() => { if (!save.isPending) onClose() }}
    footer={<>
      <Button variant="ghost" disabled={save.isPending} onClick={onClose}>{t('common.cancel')}</Button>
      <Button variant="primary" disabled={!draft || conflict || busy} loading={save.isPending}
        onClick={() => { if (draft) save.mutate(draft) }}>{t('common.saveChanges')}</Button>
    </>}>
    <div className="form-stack">
      {scope.isPending ? <Spinner /> : null}
      {scope.isError ? <div><p role="alert" className="field-error">{errorText(scope.error)}</p>
        <Button size="sm" onClick={() => void scope.refetch()}>{t('common.retry')}</Button></div> : null}
      {value ? <>
        <Field label={t('agents.dataScopeMode')} htmlFor="agent-data-scope-mode">
          <Select id="agent-data-scope-mode" value={value.custom ? 'custom' : 'inherit'} disabled={busy}
            onChange={(event) => setDraft({ ...value, custom: event.target.value === 'custom' })}>
            <option value="inherit">{t('agents.dataScopeInherit')}</option>
            <option value="custom">{t('agents.dataScopeCustom')}</option>
          </Select>
        </Field>
        {value.custom ? <DataScopeChoices groupId={groupId} draft={value} saving={busy}
          label={t('agents.dataScopeCustom')} hint={t('agents.dataScopeHint')} empty={t('agents.dataScopeEmpty')}
          onChange={(choices) => setDraft({ ...value, ...choices })} />
          : <p className="field-hint">{t('agents.dataScopeInheritHint')}</p>}
      </> : null}
      {save.error ? <div><p role="alert" className="field-error">
        {Object.values(fieldText(save.error)).join(' ') || errorText(save.error)}
      </p>{conflict ? <Button size="sm" disabled={busy} onClick={async () => {
        const loaded = await scope.refetch()
        if (loaded.isSuccess) { setDraft(undefined); save.reset() }
      }}>{t('datasets.reloadAccess')}</Button> : null}</div> : null}
    </div>
  </Modal>
}
