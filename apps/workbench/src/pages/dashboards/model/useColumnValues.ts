import { useInfiniteQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useDirectoryQuery } from '../../../paging'

export function useColumnValues(home: string, dataset: string, field: string, enabled: boolean, search = '') {
  const term = useDirectoryQuery(search, field)
  const query = useInfiniteQuery({
    queryKey: ['dataset-value-pages', home, dataset, field, term],
    queryFn: ({ pageParam }) => !term && !pageParam ? api.listColumnValues(dataset, field, home)
      : api.listColumnValues(dataset, field, home, '', pageParam || undefined, term || undefined),
    initialPageParam: 0,
    getNextPageParam: (last, _pages, offset) => last.nextOffset && last.nextOffset > offset ? last.nextOffset : undefined,
    enabled, staleTime: 60_000,
  })
  const values = [...new Set(query.data?.pages.flatMap((page) =>
    page.rows.flatMap(([value]) => value == null || value === '' ? [] : [String(value)])))]
  return { ...query, values, settling: search.trim() !== term }
}
