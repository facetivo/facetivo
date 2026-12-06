import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpRightIcon } from '@console/components/icons'
import { Button, Field, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { DataScopeChoices, sameDataSelections, type DatasetSelections } from '../../pages/space/DataScopeChoices'
import { spaceHref } from '../../state/space'

import { ConfigurationDrawer } from '../ConfigurationDrawer'
import { agentScopeQuery } from './agent-settings-queries'

type ScopeDraft = DatasetSelections & { custom: boolean; version: number }

export function AgentDataScopeDialog({ agentId, groupId, onClose }: {
  agentId: string
  groupId: string
  onClose: () => void
}) {
  const { t, errorText, fieldText } = useI18n()
  const client = useQueryClient()
  const scopeOptions = agentScopeQuery(groupId, agentId)
  const scope = useQuery(scopeOptions)
  const [draft, setDraft] = useState<ScopeDraft>()
  const value = draft ?? scope.data
  const save = useMutation({
    mutationFn: (current: ScopeDraft) => api.setAgentDataScope(groupId, agentId, current.version, current.custom ? {
      datasetIds: current.datasets.map((item) => item.id), domainIds: current.domains.map((item) => item.id),
    } : null),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: scopeOptions.queryKey })
      void client.invalidateQueries({ queryKey: ['agent', agentId] })
      void client.invalidateQueries({ queryKey: ['agents'] })
      onClose()
    },
  })
  const conflict = save.error instanceof ApiError && save.error.status === 409
  const busy = save.isPending || scope.isFetching
  const dirty = Boolean(draft && scope.data && (draft.custom !== scope.data.custom || (draft.custom && !sameDataSelections(scope.data, draft))))
  return <ConfigurationDrawer title={t('agents.dataScope')} busy={save.isPending} dirty={dirty} onClose={onClose}
    canSave={dirty && !conflict && !busy} onSave={() => { if (draft) save.mutate(draft) }}>
      {scope.isPending ? <Spinner /> : null}
      {scope.isError ? <div><p role="alert" className="field-error">{errorText(scope.error)}</p>
        <Button type="button" size="sm" onClick={() => void scope.refetch()}>{t('common.retry')}</Button></div> : null}
      {value ? <>
        <Field label={t('agents.dataScopeMode')} htmlFor="agent-data-scope-mode"
          help={t(value.custom ? 'agents.dataScopeHint' : 'agents.dataScopeInheritHint')}>
          <Select id="agent-data-scope-mode" value={value.custom ? 'custom' : 'inherit'} disabled={busy}
            onChange={(event) => setDraft({ ...value, custom: event.target.value === 'custom' })}>
            <option value="inherit">{t('agents.dataScopeInherit')}</option>
            <option value="custom">{t('agents.dataScopeCustom')}</option>
          </Select>
        </Field>
        {value.custom ? <DataScopeChoices groupId={groupId} draft={value} saving={busy} scrollInDrawer
          empty={t('agents.dataScopeEmpty')} onChange={(choices) => setDraft({ ...value, ...choices })} />
          : <InheritedScope groupId={groupId} />}
      </> : null}
      {save.error ? <div><p role="alert" className="field-error">
        {Object.values(fieldText(save.error)).join(' ') || errorText(save.error)}
      </p>{conflict ? <Button type="button" size="sm" disabled={busy} onClick={async () => {
        const loaded = await scope.refetch()
        if (loaded.isSuccess) { setDraft(undefined); save.reset() }
      }}>{t('datasets.reloadAccess')}</Button> : null}</div> : null}
  </ConfigurationDrawer>
}

function InheritedScope({ groupId }: { groupId: string }) {
  const { t, locale, errorText } = useI18n()
  const admission = useQuery({ queryKey: ['groups', groupId, 'data-admission'], queryFn: () => api.groupDataAdmission(groupId) })
  const defaults = admission.data
  const format = new Intl.ListFormat(locale)
  const hasSelections = Boolean(defaults?.domains.length || defaults?.datasets.length)

  return <section className="wb-inherited-scope">
    <div className="wb-inherited-scope-head">
      <h3>{t('spaces.dataAdmission')}</h3>
      <a className="btn btn-secondary btn-sm" href={spaceHref(groupId, '/settings#data-admission')}
        target="_blank" rel="noreferrer">{t('spaces.settings')}<ArrowUpRightIcon size={14} aria-hidden="true" /></a>
    </div>
    {admission.isPending ? <div role="status"><Spinner /></div> : null}
    {admission.isError ? <div role="alert" className="dialog-stack">
      <p className="field-error">{errorText(admission.error)}</p>
      <div><Button size="sm" type="button" onClick={() => void admission.refetch()}>{t('common.retry')}</Button></div>
    </div> : null}
    {defaults?.mode === 'all' ? <p>{t('spaces.dataAdmissionAll')}</p> : null}
    {defaults?.mode === 'selected' && !hasSelections ? <p>{t('spaces.dataAdmissionNone')}</p> : null}
    {defaults?.mode === 'selected' && hasSelections ? <dl>
      {defaults.domains.length > 0 ? <div>
        <dt>{t('spaces.dataAdmissionDomains')}</dt><dd>{format.format(defaults.domains.map((item) => item.name))}</dd>
      </div> : null}
      {defaults.datasets.length > 0 ? <div>
        <dt>{t('nav.datasets')}</dt><dd>{format.format(defaults.datasets.map((item) => item.name))}</dd>
      </div> : null}
    </dl> : null}
  </section>
}
