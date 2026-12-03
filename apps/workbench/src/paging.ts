import { useEffect, useMemo, useState } from 'react'
import type { InfiniteData } from '@tanstack/react-query'
import type { Paginated } from '@console/types'

/** Keep the field responsive while paginated directories search the server. */
export function useDirectoryQuery(search: string): string {
  const [query, setQuery] = useState(() => search.trim())
  useEffect(() => {
    const timer = window.setTimeout(() => setQuery(search.trim()), 240)
    return () => window.clearTimeout(timer)
  }, [search])
  return query
}

/** Everything that has arrived, in the order the server gave it. */
export function useLoaded<T>(data?: InfiniteData<Paginated<T>>): T[] {
  return useMemo(() => data?.pages.flatMap((page) => page.items) ?? [], [data])
}

/**
 * Which page to ask for next, or nothing when the last answer was the end of the set.
 *
 * It is the server's own arithmetic — where the page it just sent ends, and how many there are —
 * rather than the number of rows that arrived, because one list counts something other than the
 * rows it returns: a page of documents is a page of top-level pages, each arriving with everything
 * filed under it.
 */
export function nextPage(last: Pick<Paginated<unknown>, 'page' | 'pageSize' | 'total'>): number | undefined {
  return last.page * last.pageSize < last.total ? last.page + 1 : undefined
}
