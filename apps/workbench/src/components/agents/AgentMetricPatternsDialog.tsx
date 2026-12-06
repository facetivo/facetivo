import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Field, Select, Spinner } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { PrometheusAgentPatterns, PrometheusWorkspacePatterns } from '@console/types'
import { ConfigurationDrawer } from '../ConfigurationDrawer'
import { metricPatternsKey } from '../../pages/space/MetricPatterns'
import { agentPatternsQuery } from './agent-settings-queries'

export function AgentMetricPatternsDialog({ group, agent, close }: { group: string; agent: string; close: () => void }) {
  const { t, errorText } = useI18n()
  const workspace = useQuery({ queryKey: metricPatternsKey(group), queryFn: () => api.prometheus.patterns(group) })
  const choice = useQuery(agentPatternsQuery(group, agent))
  if (workspace.data && choice.data) return <AgentMetricPatternsForm group={group} agent={agent} initial={choice.data.settings}
    workspace={workspace.data.settings} close={close} />
  const error = choice.error ?? workspace.error
  return <ConfigurationDrawer title={t('prometheus.patterns')} onClose={close}>
    {error ? <div className="dialog-stack" role="alert">
      <p className="field-error">{errorText(error)}</p>
      <div><Button type="button" size="sm" loading={workspace.isFetching || choice.isFetching} onClick={() => {
        if (workspace.isError) void workspace.refetch()
        if (choice.isError) void choice.refetch()
      }}>{t('common.retry')}</Button></div>
    </div> : <div role="status"><Spinner /></div>}
  </ConfigurationDrawer>
}

function AgentMetricPatternsForm({ group, agent, initial, workspace, close }: {
  group: string; agent: string; initial: PrometheusAgentPatterns; workspace: PrometheusWorkspacePatterns; close: () => void
}) {
  const { t, errorText } = useI18n()
  const cache = useQueryClient()
  const [draft, setDraft] = useState(initial)
  const save = useMutation({
    mutationFn: () => api.prometheus.saveAgentPatterns(group, agent, {
      ...draft, patternIds: workspace.patterns.filter((item) => draft.patternIds.includes(item.id)).map((item) => item.id),
    }),
    onSuccess: (result) => {
      cache.setQueryData(agentPatternsQuery(group, agent).queryKey, result)
      close()
    },
  })
  const dirty = JSON.stringify(draft) !== JSON.stringify(initial)
  return <ConfigurationDrawer title={t('prometheus.patterns')} onClose={close} dirty={dirty} busy={save.isPending}
    canSave={dirty} onSave={() => save.mutate()}>
    <Field label={t('prometheus.discovery')} help={t('prometheus.agentPatternsHelp')}>
      <Select value={draft.custom ? 'custom' : 'inherit'} onChange={(e) => {
        const custom = e.target.value === 'custom'
        setDraft({
          ...draft, custom, patternIds: custom && !initial.custom && !draft.patternIds.length
            ? workspace.patterns.filter((item) => !workspace.limited || item.default).map((item) => item.id)
            : draft.patternIds,
        })
      }}>
        <option value="inherit">{t('prometheus.inheritPatterns')}</option>
        <option value="custom">{t('prometheus.discoverSelected')}</option>
      </Select>
    </Field>
    <ul className="wb-metric-pattern-list">
      {workspace.patterns.filter((item) => draft.custom || !workspace.limited || item.default).map((item) =>
        <li key={item.id}>
          <label className="wb-metric-pattern-row">
            {draft.custom ? <input type="checkbox" checked={draft.patternIds.includes(item.id)} onChange={(e) => {
              setDraft({ ...draft, patternIds: e.target.checked ? [...draft.patternIds, item.id] : draft.patternIds.filter((id) => id !== item.id) })
            }} /> : null}
            <span className="wb-metric-pattern-label" title={item.name}>{item.name}</span>
          </label>
        </li>)}
    </ul>
    {draft.custom && !draft.patternIds.some((id) => workspace.patterns.some((item) => item.id === id))
      ? <p className="wb-settings-note">{t('prometheus.noDiscovery')}</p> : null}
    {!draft.custom && !workspace.limited ? <p className="wb-settings-note">{t('prometheus.discoverAll')}</p> : null}
    {save.error ? <p className="field-error" role="alert">{errorText(save.error)}</p> : null}
  </ConfigurationDrawer>
}
