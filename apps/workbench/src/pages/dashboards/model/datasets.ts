import { useQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'

export function useDashboardDatasets(home: string, enabled = true) {
  return useQuery({
    queryKey: ['dashboard-datasets', home],
    enabled,
    staleTime: 60_000,
    queryFn: async () => {
      const pageSize = 100
      const first = await api.listDatasets({ home, pageSize })
      const items = [...first.items]
      for (let page = 2; items.length < first.total; page++) {
        const next = await api.listDatasets({ home, pageSize, page })
        if (!next.items.length) break
        items.push(...next.items)
      }
      return items.filter((one) => one.canQuery !== false)
    },
  })
}
