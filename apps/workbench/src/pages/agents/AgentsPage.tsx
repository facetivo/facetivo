import { useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { collectPages } from '@console/lib/pages'
import { useI18n } from '@console/i18n'
import { localizedText } from '@console/lib/text'
import { Button, EmptyState } from '@console/components/ui'
import { PlusIcon } from '@console/components/icons'
import { DiscardChangesDialog } from '../../components/DiscardChangesDialog'
import { DirectoryResults, DirectoryToolbar, ResourceDirectoryLink, useDirectorySearch } from '../../components/ResourceDirectory'
import LoadMore from '../../components/LoadMore'
import AgentEditor, { type AgentTab } from '../../components/agents/AgentEditor'
import AgentGlyph from '../../components/agents/AgentGlyph'
import '../configuration.css'
import { useDirectoryQuery, nextPage, useLoaded } from '../../paging'
import { spaceHref, spaceKeyOf, useSpace } from '../../state/space'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { useHeadSlot, usePaneOpen, useUnsavedNavigation, WorkPane } from '../shell/Pane'
import './agent-directory.css'

const PAGE_SIZE = 20

function changesEditor(current: { pathname: string; search: string }, next: { pathname: string; search: string }) {
  const editorSearch = (search: string) => {
    const params = new URLSearchParams(search)
    params.delete('tab')
    params.delete('settings')
    return params.toString()
  }
  return current.pathname !== next.pathname || editorSearch(current.search) !== editorSearch(next.search)
}

export function AgentsPage() {
  const { t, locale, errorText } = useI18n()
  const agentId = workspaceRouteID(useParams().agentId)
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const space = useSpace()
  const [dirty, setDirty] = useState(false)
  const navigation = useUnsavedNavigation(dirty, changesEditor)
  const [open, setOpen] = usePaneOpen('agents')
  const head = useHeadSlot()
  const homeKey = space.personal ? '' : space.key
  // The column is this space's agents. The word typed into its search box goes to the server with
  // the page, because a filter over the rows that happen to have arrived is a filter that hides
  // the one you wanted until you scroll far enough to have it.
  const [search, setSearch] = useState('')
  const { field, clearSearch } = useDirectorySearch(search, setSearch)
  const query = useDirectoryQuery(search)

  const agentsQuery = useInfiniteQuery({
    queryKey: ['agents', homeKey, query],
    queryFn: ({ pageParam }) =>
      api.listAgents({ home: homeKey, q: query, page: pageParam, pageSize: PAGE_SIZE }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
  })
  const providers = useQuery({
    queryKey: ['providers', 'all'],
    enabled: Boolean(agentId),
    queryFn: () => collectPages((page, pageSize) => api.listProviders({ page, pageSize })),
  })
  const agents = useLoaded(agentsQuery.data)
  const nextPageError = agentsQuery.isFetchNextPageError
  const hasSearch = Boolean(search.trim() || query)
  const emptyCatalog = agentsQuery.isSuccess && !agents.length && !hasSearch
  const showDirectory = hasSearch || agents.length > 0
  const homeName = space.personal ? t('spaces.personal') : space.group?.name || space.key
  const creating = agentId === 'new'
  const requestedTab = params.get('tab')
  const selectedTab = requestedTab === 'tools' || requestedTab === 'settings' ? requestedTab : 'configuration'
  const changeTab = (tab: AgentTab) => setParams((previous) => {
    const next = new URLSearchParams(previous)
    if (tab === 'configuration') next.delete('tab')
    else next.set('tab', tab)
    return next
  }, { preventScrollReset: true })
  const listHref = space.href('/agents')
  const showList = () => navigate(listHref)
  const openNewAgent = () => { if (!creating) navigate(space.href('/agents/new')) }
  const pending = navigation.blocker.state === 'blocked' ? navigation.blocker.location.pathname : null
  const destination = pending ? agents.find((agent) => space.href(`/agents/${agent.id}`) === pending) : undefined

  return (
    <>
      <WorkPane
        directoryIndex
        className="configuration-page configuration-agents"
        label={t('agents.title')}
        listHref={listHref}
        onShowList={showList}
        open={open}
        onOpenChange={setOpen}
        headSlot={head}
        head={agentId ? null : <h1 className="wb-page-title">{t('agents.title')}</h1>}
        panel={<div className="resource-directory">
          {showDirectory ? <DirectoryToolbar {...field} placeholder={t('agents.search')}
            controls={!creating ? <Button className="agent-directory-create" variant={agentId ? 'secondary' : 'primary'} size="sm"
              iconLabel={t('agents.new')} icon={<PlusIcon size={16} />} onClick={openNewAgent} /> : null}
          /> : null}
          <DirectoryResults columns={agents.length ? { name: t('agents.name'), detail: t('agents.description') } : undefined}
            pending={agentsQuery.isPending || (!agents.length && query !== search.trim())} onClearSearch={clearSearch}
            error={agentsQuery.isError && !nextPageError ? errorText(agentsQuery.error) : undefined}
            onRetry={() => void agentsQuery.refetch()}
            empty={hasSearch && !agents.length ? t('agents.emptyFiltered') : undefined}>
            {emptyCatalog && !agentId ? <div className="agent-directory-onboarding">
              <EmptyState title={t('agents.emptyTitle')} description={t('agents.emptyDescription')}
                action={<Button variant="primary" onClick={openNewAgent}>{t('agents.create')}</Button>} />
            </div> : null}
            {agents.map((agent) => {
              const name = localizedText(agent.name, agent.defaultLocale, locale)
              const description = localizedText(agent.description, agent.defaultLocale, locale)
              const access = agent.access === 'platform' ? t('agents.platformTag') : agent.access === 'shared' ? t('agents.sharedTag') : ''
              return <ResourceDirectoryLink key={agent.id} href={space.href(`/agents/${encodeURIComponent(agent.id)}`)}
                current={agent.id === agentId} name={name} icon={<AgentGlyph icon={agent.icon} size={16} />}
                tag={access} detail={description}
                title={[name, description, access].filter(Boolean).join(' · ')} />
            })}
            {nextPageError ? <div className="wb-pane-empty" role="alert">
              {errorText(agentsQuery.error)}{' '}
              <Button size="sm" onClick={() => void agentsQuery.fetchNextPage()}>{t('common.retry')}</Button>
            </div> : agentsQuery.hasNextPage ? <LoadMore fetching={agentsQuery.isFetchingNextPage}
              onReach={() => void agentsQuery.fetchNextPage()} /> : null}
          </DirectoryResults>
        </div>}
      >
        {agentId ? (
          <AgentEditor
            key={agentId}
            agentId={creating ? undefined : agentId}
            providers={providers.data ?? []}
            providersPending={providers.isPending}
            providersError={providers.isError ? errorText(providers.error) : undefined}
            onRetryProviders={() => void providers.refetch()}
            home={homeKey}
            homeName={homeName}
            headSlot={head.node}
            selectedTab={selectedTab}
            onTabChange={changeTab}
            outboundLinked={params.get('settings') === 'outbound'}
            onCloseOutboundLink={() => setParams((previous) => {
              const next = new URLSearchParams(previous)
              next.delete('settings')
              next.set('tab', 'settings')
              return next
            }, { replace: true })}
            onDirtyChange={setDirty}
            onSaved={(agent, stillDirty) => {
              setDirty(stillDirty)
              if (creating && !stillDirty) navigation.afterSave(spaceHref(spaceKeyOf(agent.groupId), `/agents/${encodeURIComponent(agent.id)}`), { replace: true })
            }}
            onDeleted={() => { setDirty(false); navigation.afterSave(listHref) }}
            onStartChat={(conversationId, groupId) => {
              setDirty(false)
              navigation.afterSave(spaceHref(spaceKeyOf(groupId), `/c/${conversationId}`))
            }}
            onBack={showList}
          />
        ) : null}
      </WorkPane>
      <DiscardChangesDialog {...navigation.discardPrompt}
        destination={destination ? localizedText(destination.name, destination.defaultLocale, locale) : undefined} />
    </>
  )
}
