import { useInfiniteQuery } from '@tanstack/react-query'
import { CodeIcon, NotePenIcon } from '@console/components/icons'
import { Button } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { useDirectoryQuery, nextPage, useLoaded } from '../../paging'
import { useSpace } from '../../state/space'
import { DirectoryResults, ResourceDirectoryLink } from '../ResourceDirectory'

export function DocumentLibrary({ readOnly, drafts, search }: { readOnly: boolean; drafts: boolean; search: string }) {
  const { t, relative, dateTime, errorText } = useI18n()
  const space = useSpace()
  const query = useDirectoryQuery(search)
  const filter = readOnly ? 'reading' : drafts ? 'drafts' : undefined
  const library = useInfiniteQuery({
    queryKey: ['documents', 'library', space.homeKey, query, filter],
    queryFn: ({ pageParam }) => api.documentLibrary({
      group: space.homeKey, q: query, filter, page: pageParam, pageSize: 30,
    }),
    initialPageParam: 1, getNextPageParam: nextPage,
  })
  const pages = useLoaded(library.data)

  return <DirectoryResults
    columns={{ name: t('docs.titleLabel'), meta: t('docs.lastEdited') }}
    pending={library.isPending}
    error={library.isError && !library.isFetchNextPageError ? errorText(library.error) : undefined} onRetry={() => void library.refetch()}
    empty={pages.length ? undefined : t(query ? 'common.nothingMatches' : drafts ? 'docs.noDrafts' : 'docs.empty')}>
    {pages.map((page) => <ResourceDirectoryLink key={page.id}
      href={space.href(`/doc/${encodeURIComponent(page.id)}`) + (!readOnly && page.hasDraft ? '?edit=1' : '')}
      icon={page.format === 'html' ? <CodeIcon size={16} /> : <NotePenIcon size={16} />}
      name={page.title || t('docs.untitled')}
      tag={page.hasDraft ? t('docs.draft') : undefined}
      meta={<time dateTime={page.editedAt} title={dateTime(page.editedAt)}>{relative(page.editedAt)}</time>} />)}
    {library.isFetchNextPageError ? <div className="wb-pane-empty" role="alert">
      {errorText(library.error)}{' '}
      <Button size="sm" loading={library.isFetchingNextPage} onClick={() => void library.fetchNextPage()}>{t('common.retry')}</Button>
    </div> : library.hasNextPage ? <Button size="sm" loading={library.isFetchingNextPage} onClick={() => void library.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
  </DirectoryResults>
}
