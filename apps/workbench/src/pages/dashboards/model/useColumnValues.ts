import { useInfiniteQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'

export function useColumnValues(home: string, dataset: string, field: string, enabled: boolean) {
  const query = useInfiniteQuery({
    queryKey: ['dataset-value-pages', home, dataset, field],
    queryFn: ({ pageParam }) => pageParam === 0 ? api.listColumnValues(dataset, field, home)
      : api.listColumnValues(dataset, field, home, '', pageParam),
    initialPageParam: 0,
    getNextPageParam: (last, _pages, offset) => last.nextOffset && last.nextOffset > offset ? last.nextOffset : undefined,
    enabled, staleTime: 60_000,
  })
  const values = [...new Set(query.data?.pages.flatMap((page) =>
    page.rows.flatMap(([value]) => value == null || value === '' ? [] : [String(value)])))]
  return { ...query, values }
}
