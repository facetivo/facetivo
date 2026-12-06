import { useQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { dashboardDraftQueryKey, parseDashboardBody } from './dashboard'

export interface EmbeddedPanelSource {
  id: string
  panelId?: string
  sectionId?: string
  returnTo: string
}

export function dashboardDraftOptions(id: string) {
  return {
    queryKey: dashboardDraftQueryKey(id),
    queryFn: async () => {
      const { draft } = await api.dashboardDraft(id)
      return { draft: draft ? { ...draft, body: parseDashboardBody(draft.body) } : null }
    },
  }
}

export function useDashboardDraft(id: string, enabled: boolean, live = false) {
  return useQuery({
    ...dashboardDraftOptions(id),
    enabled,
    refetchInterval: live ? 3000 : false,
  })
}
