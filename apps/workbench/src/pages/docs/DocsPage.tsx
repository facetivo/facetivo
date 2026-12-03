import { useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useToast } from '@console/state/toast'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import type { DocumentFormat, DocumentNode } from '@console/types'
import { useAuth } from '@console/state/auth'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import { Button, Menu, Tabs } from '@console/components/ui'
import { PlusIcon } from '@console/components/icons'
import DocumentsPanel, { documentCreateItems } from '../../components/documents/DocumentsPanel'
import { DirectoryToolbar } from '../../components/ResourceDirectory'
import { DocumentLibrary } from '../../components/documents/DocumentLibrary'
import DocumentEditor from '../../components/documents/DocumentEditor'
import { nextPage, useLoaded } from '../../paging'
import { spaceHref, spaceKeyOf, useSpace } from '../../state/space'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { useHeadSlot, usePaneOpen, WorkPane } from '../shell/Pane'

const PAGE_SIZE = 20

// Pages: the tree, and the page that is being read. Both are the page's own — the tree opens from the
// title row it shares with the page — so the section owns its queries, its navigations and its two
// surfaces; the shell only lends the sidebar and the measurements.
export function DocsPage() {
  const { t, errorText } = useI18n()
  const { push } = useToast()
  const [creating, setCreating] = useState(false)
  const creatingNow = useRef(false)
  const { user } = useAuth()
  const id = workspaceRouteID(useParams().id)
  const { search: locationSearch, hash: locationHash, state: locationState } = useLocation()
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const view = params.get('view') === 'outline' ? 'outline' : params.get('view') === 'drafts' ? 'drafts' : 'all'
  const search = params.get('q') ?? ''
  const setSearch = (value: string) => {
    setParams((current) => {
      const next = new URLSearchParams(current)
      if (value) next.set('q', value)
      else next.delete('q')
      return next
    }, { replace: true, preventScrollReset: true })
  }
  const outline = Boolean(id) || view === 'outline'
  const client = useQueryClient()
  const space = useSpace()
  const [open, setOpen] = usePaneOpen('docs')
  const head = useHeadSlot()

  const homeKey = space.personal ? '' : space.key

  // The tree is one home's, and the home is part of the question: a page moves between spaces, and
  // only the address says which one is being read. A page of it is a page of top-level pages, each
  // arriving with everything filed under it, so scrolling adds branches rather than single rows.
  const documentsQuery = useInfiniteQuery({
    queryKey: ['documents', homeKey],
    enabled: outline,
    queryFn: ({ pageParam }) =>
      api.listDocuments({ group: homeKey, page: pageParam, pageSize: PAGE_SIZE }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
  })
  const documentQuery = useQuery({
    queryKey: ['document', id],
    queryFn: () => api.getDocument(id!),
    enabled: Boolean(id),
  })
  const actual = documentQuery.data?.document
  useEffect(() => {
    if (!id || !actual || spaceKeyOf(actual.groupId) === space.key) return
    if (actual.groupId ? !space.groups.some((group) => group.id === actual.groupId) : actual.ownerId !== user?.id) return
    navigate({
      pathname: spaceHref(spaceKeyOf(actual.groupId), `/doc/${encodeURIComponent(id)}`),
      search: locationSearch,
      hash: locationHash,
    }, { replace: true, state: locationState })
  }, [actual, id, navigate, space.key, space.groups, user?.id, locationSearch, locationHash, locationState])

  const items = useLoaded(documentsQuery.data)
  const containsActive = (root: string) => {
    const seen = new Set<string>()
    let current = id
    while (current && !seen.has(current)) {
      if (current === root) return true
      seen.add(current)
      current = items.find((item) => item.id === current)?.parentId ?? undefined
    }
    return false
  }
  const total = documentsQuery.data?.pages.at(-1)?.total ?? 0

  // A page is opened by its id: a name is only unique inside one tree.
  const openDocument = (id: string) => navigate(space.href(`/doc/${encodeURIComponent(id)}`))

  // A drop: the tree is redrawn from the answer rather than patched, because a move renumbers the
  // siblings it left and the ones it joined, and guessing that locally is how a tree drifts.
  const moveDocument = async (target: string, parentId: string | null, beforeId: string | null) => {
    try {
      await api.moveDocument(target, { parentId, beforeId })
      void client.invalidateQueries({ queryKey: ['documents'] })
      void client.invalidateQueries({ queryKey: ['document', target] })
    } catch (failure) {
      push('error', t('docs.move'), errorText(failure))
    }
  }

  // The other kind of move: another home, which is another answer to who may read it. An empty
  // group is the person's own tree, which is how the endpoint spells "take it back out".
  const moveDocumentHome = async (target: string, groupId: string | null) => {
    const { document: moved } = await api.moveDocument(target, { groupId: groupId ?? '', parentId: null, beforeId: null })
    void client.invalidateQueries({ queryKey: ['documents'] })
    void client.invalidateQueries({ queryKey: ['document'] })
    if (id && containsActive(target)) navigate(spaceHref(spaceKeyOf(moved.groupId), `/doc/${encodeURIComponent(id)}`))
  }

  // A page is created before it is named. The name is typed in the editor, so the tree never
  // interrupts anybody with a dialog asking what to call it. Where it is created is not a question
  // the tree asks either: it is the space the reader is standing in.
  const createDocument = async (parentId: string | null, format: DocumentFormat) => {
    if (creatingNow.current) return
    creatingNow.current = true
    setCreating(true)
    press('document.create', { format })
    try {
      const { document: created } = await api.createDocument({
        title: '', parentId, format, groupId: homeKey === '' ? null : homeKey,
      })
      void client.invalidateQueries({ queryKey: ['documents'] })
      navigate(spaceHref(spaceKeyOf(created.groupId), `/doc/${encodeURIComponent(created.id)}`) + '?edit=1')
    } catch (failure) {
      push('error', t('docs.new'), errorText(failure))
    } finally {
      creatingNow.current = false
      setCreating(false)
    }
  }

  // Deleting belongs to the tree, so this has to answer the question the tree cannot: where the
  // page in front of the reader goes when the page itself is gone.
  const deleteDocument = async (node: DocumentNode) => {
    press('document.delete')
    await api.deleteDocument(node.id, node.version)
    void client.invalidateQueries({ queryKey: ['documents'] })
    if (containsActive(node.id)) navigate(space.href('/doc'))
  }

  const views = !id ? (
    <Tabs value={view} label={t('docs.title')}
      onChange={(view) => setParams((current) => {
        const next = new URLSearchParams(current)
        if (view === 'all') next.delete('view')
        else next.set('view', view)
        return next
      })}
      items={[{ value: 'all', label: t('docs.allPages') }, { value: 'drafts', label: t('docs.myDrafts') },
        { value: 'outline', label: t('docs.outline') }]} />
  ) : undefined

  const tree = <DocumentsPanel
    indexSearch={id ? undefined : search}
    items={items}
    total={total}
    loading={documentsQuery.isPending}
    error={outline && documentsQuery.isError ? errorText(documentsQuery.error) : undefined}
    creating={creating}
    fetching={documentsQuery.isFetchingNextPage}
    hasMore={Boolean(documentsQuery.hasNextPage)}
    onLoadMore={() => void documentsQuery.fetchNextPage()}
    activeId={id ?? null}
    groups={space.groups.map((group) => ({ id: group.id, name: group.name }))}
    groupsLoading={space.groupsLoading}
    groupsError={space.groupsError ? errorText(space.groupsError) : undefined}
    hasMoreGroups={space.hasMoreGroups}
    onLoadMoreGroups={space.loadMoreGroups}
    onRetryGroups={space.retryGroups}
    onSelect={openDocument}
    onNew={(parentId, format) => void createDocument(parentId, format)}
    onMove={(target, parentId, beforeId) => void moveDocument(target, parentId, beforeId)}
    onMoveHome={moveDocumentHome}
    viewerId={user?.id ?? null}
    onDelete={deleteDocument}
  />

  return (
    <WorkPane
      className="wb-doc-workspace"
      label={t(id ? 'docs.outline' : 'docs.title')}
      listHref={space.href('/doc')}
      directoryIndex
      open={open}
      onOpenChange={setOpen}
      headSlot={head}
      head={id ? null : <h1 className="wb-page-title">{t('docs.title')}</h1>}
      listAction={<>
        {outline && documentsQuery.isError ? <Button size="sm" onClick={() => void documentsQuery.refetch()}>{t('docs.reload')}</Button> : null}
        <Menu label={t('docs.new')} panelWidth={180} items={documentCreateItems(t, creating, (format) => void createDocument(null, format))}
          trigger={<Button variant={id ? 'secondary' : 'primary'} size="sm" loading={creating} iconLabel={t('docs.new')} icon={<PlusIcon size={16} />} />} />
      </>}
      panel={id ? tree : <div className="resource-directory wb-document-library">
        <DirectoryToolbar controls={views} value={search} onChange={setSearch} placeholder={t(outline ? 'docs.searchLoaded' : 'docs.searchLibrary')} />
        {outline ? tree : <DocumentLibrary drafts={view === 'drafts'} search={search} />}
      </div>}
    >
      {id ? <DocumentEditor key={id} id={id} initialEdit={params.get('edit') === '1'} headSlot={head.node} onSaved={() => undefined} /> : null}
    </WorkPane>
  )
}
