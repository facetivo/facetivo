import { useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { localizedText } from '@console/lib/text'
import { Button, Modal, Spinner } from '@console/components/ui'
import { PlusIcon, RobotIcon } from '@console/components/icons'
import AgentsPanel from '../../components/agents/AgentsPanel'
import AgentEditor from '../../components/agents/AgentEditor'
import AgentGlyph from '../../components/agents/AgentGlyph'
import '../configuration.css'
import { nextPage, useLoaded } from '../../paging'
import { spaceHref, spaceKeyOf, useSpace } from '../../state/space'
import { useHeadSlot, usePaneOpen, useUnsavedNavigation, WorkPane } from '../shell/Pane'

const PAGE_SIZE = 20

export function AgentsPage() {
  const { t, locale, errorText } = useI18n()
  const { agentId } = useParams()
  const navigate = useNavigate()
  const space = useSpace()
  const [dirty, setDirty] = useState(false)
  const navigation = useUnsavedNavigation(dirty)
  const [open, setOpen] = usePaneOpen('agents')
  const head = useHeadSlot()
  const homeKey = space.personal ? '' : space.key
  // The column is this space's agents. The word typed into its search box goes to the server with
  // the page, because a filter over the rows that happen to have arrived is a filter that hides
  // the one you wanted until you scroll far enough to have it.
  const [search, setSearch] = useState('')
  const [query, setQuery] = useState('')
  useEffect(() => {
    const timer = window.setTimeout(() => setQuery(search.trim()), 240)
    return () => window.clearTimeout(timer)
  }, [search])

  const agentsQuery = useInfiniteQuery({
    queryKey: ['agents', homeKey, query],
    queryFn: ({ pageParam }) =>
      api.listAgents({ home: homeKey, q: query, page: pageParam, pageSize: PAGE_SIZE }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
  })
  const providers = useQuery({
    queryKey: ['providers'],
    queryFn: () => api.listProviders({ pageSize: 100 }),
  })
  const agents = useLoaded(agentsQuery.data)
  const total = agentsQuery.data?.pages.at(-1)?.total ?? 0
  const homeName = space.personal ? t('spaces.personal') : space.group?.name || space.key
  const creating = agentId === 'new'
  const listHref = space.href('/agents')
  const showList = () => navigate(listHref)
  const openNewAgent = () => { if (!creating) navigate(space.href('/agents/new')) }
  const pending = navigation.blocker.state === 'blocked' ? navigation.blocker.location.pathname : null

  return (
    <>
      <WorkPane
        className="configuration-page configuration-agents"
        label={t('agents.title')}
        listHref={listHref}
        onShowList={showList}
        open={open}
        onOpenChange={setOpen}
        headSlot={head}
        head={agentId ? null : <h1 className="wb-page-title">{t('agents.title')}</h1>}
        panel={
          <AgentsPanel
            items={agents}
            total={total}
            loading={agentsQuery.isPending}
            error={agentsQuery.isError ? errorText(agentsQuery.error) : undefined}
            onRetry={() => void agentsQuery.refetch()}
            fetching={agentsQuery.isFetchingNextPage}
            hasMore={Boolean(agentsQuery.hasNextPage)}
            onLoadMore={() => void agentsQuery.fetchNextPage()}
            search={search}
            onSearch={setSearch}
            searching={query !== ''}
            activeId={agentId ?? null}
            creating={creating}
            onSelect={(id) => navigate(space.href(`/agents/${id}`), { replace: id === agentId })}
            onNew={openNewAgent}
          />
        }
      >
        {providers.isError ? <p role="alert">{errorText(providers.error)} <Button onClick={() => void providers.refetch()}>{t('docs.reload')}</Button></p> : null}
        {agentId ? (
          <AgentEditor
            key={agentId}
            agentId={creating ? undefined : agentId}
            providers={providers.data?.items ?? []}
            home={homeKey}
            homeName={homeName}
            headSlot={head.node}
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
        ) : (
          <section className="configuration-overview" aria-labelledby="agents-overview-title">
            <header className="configuration-overview-head">
              <RobotIcon size={22} />
              <div><h2 id="agents-overview-title">{t('agents.landingTitle')}</h2>
                <p>{t('agents.landingDescription')}</p></div>
              <Button variant="primary" size="sm" icon={<PlusIcon size={14} />} onClick={openNewAgent}>{t('agents.new')}</Button>
            </header>
            <div className="configuration-overview-meta"><span>{homeName}</span><span>{total} {t('agents.title')}</span></div>
            {agentsQuery.isPending ? <Spinner /> : agents.length ? (
              <div className="configuration-overview-rows">
                {agents.slice(0, 6).map((agent) => <button type="button" key={agent.id}
                  className="configuration-overview-row" onClick={() => navigate(space.href(`/agents/${agent.id}`))}>
                  <AgentGlyph icon={agent.icon} size={16} />
                  <span className="configuration-row-name">{localizedText(agent.name, agent.defaultLocale, locale)}</span>
                  <span className="configuration-row-meta">{agent.modelId}</span>
                </button>)}
              </div>
            ) : !agentsQuery.isError ? <p className="configuration-overview-empty">{query ? t('agents.emptyFiltered') : t('agents.emptyTitle')}</p> : null}
          </section>
        )}
      </WorkPane>
      <Modal
        open={navigation.blocker.state === 'blocked'}
        onClose={navigation.cancel}
        title={t('agents.unsavedTitle')}
        description={t('agents.unsavedDescription')}
        footer={
          <>
            <Button variant="secondary" onClick={navigation.cancel}>{t('agents.keepEditing')}</Button>
            <Button variant="danger" onClick={navigation.discard}>{t('agents.discard')}</Button>
          </>
        }
      >
        {pending ? <p className="ag-modal-name">{(() => {
          const agent = agents.find((item) => space.href(`/agents/${item.id}`) === pending)
          return agent ? localizedText(agent.name, agent.defaultLocale, locale) : ''
        })()}</p> : null}
      </Modal>
    </>
  )
}
