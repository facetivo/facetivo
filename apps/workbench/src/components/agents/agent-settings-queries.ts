import { queryOptions } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'

export const agentHandbookQuery = (id: string) => queryOptions({
  queryKey: ['handbook-defaults', 'agent', id],
  queryFn: () => api.agentHandbookDefaults(id),
})

export const agentPatternsQuery = (group: string, id: string) => queryOptions({
  queryKey: ['prometheus', 'agent-patterns', group, id],
  queryFn: () => api.prometheus.agentPatterns(group, id),
})

export const agentGrantsQuery = (id: string) => queryOptions({
  queryKey: ['agent-grants', id],
  queryFn: () => api.listAgentGrants(id),
  staleTime: 30_000,
  refetchOnWindowFocus: false,
})

export const agentScopeQuery = (group: string, id: string) => queryOptions({
  queryKey: ['agent-data-scope', group, id],
  queryFn: () => api.agentDataScope(group, id),
})
