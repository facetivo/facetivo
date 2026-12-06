import { useState } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { ChevronLeftIcon, ChevronRightIcon } from '@console/components/icons'
import { IconButton } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'

export function usePrometheusMetricPages({ connection, group, search, pattern, enabled }: {
  connection: string; group: string; search?: string; pattern?: string; enabled: boolean
}) {
  const queryKey = ['prometheus-metric-pages', group, connection, search, pattern]
  const key = JSON.stringify(queryKey)
  const [view, setView] = useState({ key, page: 0 })
  if (view.key !== key) setView({ key, page: 0 })
  const query = useInfiniteQuery({
    queryKey, enabled, retry: false, staleTime: 30_000,
    initialPageParam: '',
    queryFn: ({ pageParam }) => api.prometheus.metrics(connection, search, group, pattern, pageParam || undefined),
    getNextPageParam: (last) => last.metrics.nextCursor,
  })
  const last = (query.data?.pages.length ?? 1) - 1
  const page = view.key === key ? Math.min(view.page, last) : 0
  const next = async () => {
    if (page < last) {
      setView({ key, page: page + 1 })
    } else if (query.hasNextPage && !query.isFetching) {
      const result = await query.fetchNextPage({ cancelRefetch: false })
      if (result.data && result.data.pages.length > page + 1) {
        setView((current) => current.key === key ? { key, page: page + 1 } : current)
      }
    }
  }
  return {
    ...query, names: query.data?.pages[page]?.metrics.names, page: page + 1,
    hasNext: page < last || query.hasNextPage, next,
    previous: () => setView({ key, page: Math.max(0, page - 1) }),
    restart: () => {
      setView({ key, page: 0 })
      void query.refetch()
    },
  }
}

export function PrometheusMetricPager({ metrics }: { metrics: ReturnType<typeof usePrometheusMetricPages> }) {
  const { t } = useI18n()
  if (metrics.page === 1 && !metrics.hasNext) return null
  return <div className="pagination-controls">
    <IconButton type="button" label={t('pagination.previous')} disabled={metrics.page === 1 || metrics.isFetchingNextPage}
      onClick={metrics.previous}><ChevronLeftIcon size={15} /></IconButton>
    <span className="pagination-page" aria-live="polite" aria-busy={metrics.isFetchingNextPage}>
      {t('prometheus.metricPage', { page: metrics.page })}
    </span>
    <IconButton type="button" label={t('pagination.next')} disabled={!metrics.hasNext || metrics.isFetching}
      onClick={() => void metrics.next()}><ChevronRightIcon size={15} /></IconButton>
  </div>
}
