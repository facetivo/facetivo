import { useInfiniteQuery } from '@tanstack/react-query'
import { CodeIcon, NotePenIcon } from '@console/components/icons'
import { Button } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { useDirectoryQuery, nextPage, useLoaded } from '../../paging'
import { useSpace } from '../../state/space'
import { DirectoryResults, ResourceDirectoryLink } from '../ResourceDirectory'

export function DocumentLibrary({ drafts, search }: { drafts: boolean; search: string }) {
  const { t, relative, dateTime, errorText } = useI18n()
  const space = useSpace()
  const query = useDirectoryQuery(search)
  const library = useInfiniteQuery({
    queryKey: ['documents', 'library', space.homeKey, query, drafts],
    queryFn: ({ pageParam }) => api.documentLibrary({
      group: space.homeKey, q: query, filter: drafts ? 'drafts' : undefined, page: pageParam, pageSize: 30,
    }),
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const pages = useLoaded(library.data)
  const total = library.data?.pages[0]?.total ?? 0

  return <DirectoryResults count={total}
    columns={{ name: t('docs.titleLabel'), meta: t('docs.lastEdited') }}
    pending={library.isPending}
    error={library.isError ? errorText(library.error) : undefined} onRetry={() => void library.refetch()}
    empty={pages.length ? undefined : t(query ? 'common.nothingMatches' : drafts ? 'docs.noDrafts' : 'docs.empty')}>
    {pages.map((page) => <ResourceDirectoryLink key={page.id}
      href={space.href(`/doc/${encodeURIComponent(page.id)}`) + (page.hasDraft ? '?edit=1' : '')}
      icon={page.format === 'html' ? <CodeIcon size={16} /> : <NotePenIcon size={16} />}
      name={page.title || t('docs.untitled')}
      tag={page.hasDraft ? t('docs.draft') : undefined}
      meta={<time dateTime={page.editedAt} title={dateTime(page.editedAt)}>{relative(page.editedAt)}</time>} />)}
    {library.hasNextPage ? <Button size="sm" loading={library.isFetchingNextPage} onClick={() => void library.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
  </DirectoryResults>
}
