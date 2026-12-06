import { useQuery } from '@tanstack/react-query'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { integrationKeys } from '../../pages/integrations/integrationsModel'
import { metricPatternsKey } from '../../pages/space/MetricPatterns'
import { agentGrantsQuery, agentHandbookQuery, agentPatternsQuery, agentScopeQuery } from './agent-settings-queries'

export function useAgentSettingSummaries(id: string, group: string, flags: {
  visible: boolean
  editable: boolean
  outbound: boolean
  metrics: boolean
  customScope: boolean
}) {
  const { locale, t } = useI18n()
  const enabled = Boolean(id) && flags.visible
  const handbook = useQuery({ ...agentHandbookQuery(id), enabled: enabled && flags.editable })
  const grants = useQuery({ ...agentGrantsQuery(id), enabled: enabled && flags.editable })
  const channels = useQuery({
    queryKey: integrationKeys.outbound(group, 'agent', id),
    queryFn: () => api.outboundChannels(group, 'agent', id),
    enabled: enabled && flags.outbound,
  })
  const scope = useQuery({ ...agentScopeQuery(group, id), enabled: enabled && flags.customScope })
  const metrics = useQuery({ ...agentPatternsQuery(group, id), enabled: enabled && flags.metrics })
  const workspacePatterns = useQuery({
    queryKey: metricPatternsKey(group),
    queryFn: () => api.prometheus.patterns(group),
    enabled: enabled && flags.metrics && metrics.data?.settings.custom === true,
  })

  const joinNames = new Intl.ListFormat(locale)
  const names = (values: string[], hasEntries = values.length > 0) =>
    values.length ? joinNames.format(values) : t(hasEntries ? 'agents.hasSettings' : 'agents.notConfigured')
  const effective = handbook.data?.effective
  const entries = effective ? new Set([
    ...(effective.briefIds ?? []), ...(effective.guidelineIds ?? []), effective.playbookId,
  ].filter(Boolean)) : undefined
  const enabledChannels = channels.data?.bindings.filter((binding) => binding.enabled)
  const patterns = metrics.data?.settings

  return {
    handbook: entries ? names((handbook.data?.entries ?? []).filter(({ id }) => entries.has(id)).map(({ title }) => title), entries.size > 0) : undefined,
    grants: grants.data ? names(grants.data.grants.flatMap(({ name }) => name ? [name] : []), grants.data.grants.length > 0) : undefined,
    channels: enabledChannels ? enabledChannels.length > 0
      ? names(enabledChannels.map(({ name }) => name))
      : t(channels.data?.bindings.length ? 'agents.outboundPaused' : 'agents.notConfigured') : undefined,
    scope: scope.data ? names([...scope.data.domains, ...scope.data.datasets].map(({ name }) => name)) : undefined,
    metrics: patterns ? !patterns.custom ? t('prometheus.inheritPatterns') :
      names((workspacePatterns.data?.settings.patterns ?? []).filter(({ id }) => patterns.patternIds.includes(id)).map(({ name }) => name),
        patterns.patternIds.length > 0) : undefined,
  }
}
