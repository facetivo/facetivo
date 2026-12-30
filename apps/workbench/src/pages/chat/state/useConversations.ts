import { useInfiniteQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { useSpace } from '../../../state/space'

export function useConversations(search = '') {
  const { user } = useAuth()
  const space = useSpace()
  const home = space.personal ? '' : space.key
  return useInfiniteQuery({
    queryKey: ['conversations', home, user?.id, search],
    queryFn: ({ pageParam }) => api.listConversations({ cursor: pageParam || undefined, group: home, q: search || undefined }),
    staleTime: 15_000,
    initialPageParam: '', getNextPageParam: (page) => page.nextCursor || undefined,
  })
}
