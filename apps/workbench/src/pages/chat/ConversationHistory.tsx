import { useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { Button, Modal, Spinner } from '@console/components/ui'
import { PlusIcon, TrashIcon, WorkbenchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { useAuth } from '@console/state/auth'
import { hasConversationDraft } from './state/conversationDraft'
import { useConversations } from './state/useConversations'
import type { Conversation } from '@console/types'
import { useSpace } from '../../state/space'
import { ResourceDirectory } from '../../components/ResourceDirectory'
import { useDirectoryQuery } from '../../paging'
import { WorkPane } from '../shell/Pane'
import './chat-content.css'

export function ConversationHistory({ activeId }: { activeId?: string | null }) {
  const { t, errorText, relative } = useI18n()
  const space = useSpace()
  const client = useQueryClient()
  const navigate = useNavigate()
  const { user } = useAuth()
  const scope = `${user?.id}:${space.key}`
  const [params, setParams] = useSearchParams()
  const [sidebarSearch, setSidebarSearch] = useState('')
  const search = activeId ? sidebarSearch : params.get('q') ?? ''
  const setSearch = (term: string) => {
    if (activeId) return setSidebarSearch(term)
    const next = new URLSearchParams(params)
    if (term) next.set('q', term)
    else next.delete('q')
    setParams(next, { replace: true, preventScrollReset: true })
  }
  const query = useDirectoryQuery(search)
  const history = useConversations(query)
  const threads = history.data?.pages.flatMap((page) => page.items) ?? []
  const [target, setTarget] = useState<Conversation | null>(null)
  const deleting = useRef(false)
  const remove = useMutation({
    mutationFn: (item: Conversation) => api.deleteConversation(item.id, item.version),
    onSuccess: (_, item) => {
      setTarget(null)
      if (activeId === item.id) navigate(space.href(''))
      void client.invalidateQueries({ queryKey: ['conversations'] })
    },
    onSettled: () => { deleting.current = false },
  })
  const confirm = () => {
    if (!target || deleting.current) return
    deleting.current = true
    remove.mutate(target)
  }

  return <>
    <ResourceDirectory search={search} onSearch={setSearch}
      columns={{ name: t('workbench.contextConversation'), meta: t('workbench.lastActivity') }}
      placeholder={t('workbench.searchHistory')} pending={history.isPending || (!threads.length && query !== search.trim())}
      error={history.isError && !history.isFetchNextPageError ? errorText(history.error) : undefined}
      onRetry={() => void history.refetch()}
      empty={threads.length ? undefined : t(query ? 'common.nothingMatches' : 'workbench.emptyDescription')}
      onScroll={(event) => {
        const node = event.currentTarget
        if (node.scrollHeight - node.scrollTop - node.clientHeight < 240 && history.hasNextPage && !history.isFetching && !history.isError) void history.fetchNextPage()
      }}>
      {threads.map((item) => {
        const draft = hasConversationDraft(scope, item.id)
        return <div key={item.id} className={`wb-row resource-directory-row wb-chat-history-row${item.id === activeId ? ' wb-row-on' : ''}`}>
          <Link to={space.href(`/c/${encodeURIComponent(item.id)}`)} className="wb-row-main" aria-current={item.id === activeId ? 'page' : undefined}
            title={item.title} aria-label={item.title} aria-description={draft ? t('workbench.unsentDraft') : undefined}>
            <WorkbenchIcon size={16} /><span className="wb-row-name">{item.title}</span>
            {draft && <span className="wb-draft-label">{t('workbench.unsentDraft')}</span>}
          </Link>
          <time className="wb-row-aside resource-directory-meta" dateTime={item.updatedAt}>{relative(item.updatedAt)}</time>
          <button type="button" className="wb-row-action" aria-label={`${t('common.delete')} ${item.title}`} disabled={remove.isPending}
            onClick={() => { remove.reset(); setTarget(item) }}><TrashIcon size={14} /></button>
        </div>
      })}
      {history.isFetchNextPageError ? <p className="wb-pane-empty" role="alert">{errorText(history.error)}</p> : null}
      {history.isFetchNextPageError || history.hasNextPage ? <Button size="sm" disabled={history.isFetching}
        onClick={() => void history.fetchNextPage()}>{t(history.isFetchNextPageError ? 'workbench.loadRetry' : 'workbench.loadMore')}</Button> : null}
      {history.isFetchingNextPage ? <Spinner /> : null}
    </ResourceDirectory>
    {target ? <Modal open title={t('workbench.deleteTitle')} onClose={() => { if (!deleting.current) setTarget(null) }}
      footer={<><Button variant="ghost" disabled={remove.isPending} onClick={() => setTarget(null)}>{t('common.cancel')}</Button>
        <Button variant="danger" loading={remove.isPending} disabled={remove.isPending} onClick={confirm}>{t('common.delete')}</Button></>}>
      <p>{t('workbench.deleteHint', { title: target.title })}</p>
      {remove.isError ? <p role="alert">{errorText(remove.error)}</p> : null}
    </Modal> : null}
  </>
}

export function ConversationHistoryPage() {
  const { t } = useI18n()
  const space = useSpace()
  return <WorkPane label={t('workbench.history')} className="wb-chat-pane" listHref={space.href('/history')}
    directoryIndex open onOpenChange={() => undefined} head={<h1 className="wb-page-title">{t('workbench.history')}</h1>}
    listAction={<Link className="btn btn-primary btn-sm btn-icon wb-add-conversation" to={space.href()}
      aria-label={t('workbench.new')} title={t('workbench.new')}><PlusIcon size={16} /></Link>}
    panel={<ConversationHistory />}>{null}</WorkPane>
}
