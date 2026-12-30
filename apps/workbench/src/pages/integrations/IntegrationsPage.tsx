import { useId, useLayoutEffect, useRef, useState } from 'react'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Drawer, Field, IconButton, InfoTip, Input, Menu, Modal, Spinner, Tabs } from '@console/components/ui'
import { CheckIcon, ChevronRightIcon, ClockIcon, ConnectorIcon, CopyIcon, FunnelIcon, PlusIcon, TrashIcon, WebhookIcon, WeComIcon, WorkbenchIcon } from '@console/components/icons'
import { press } from '@console/lib/analytics'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { localizedText } from '@console/lib/text'
import type { ChannelBinding, ChannelKind, ChannelRun, Connector, IntegrationEndpoint } from '@console/types'
import AgentGlyph from '../../components/agents/AgentGlyph'
import { DiscardChangesDialog } from '../../components/DiscardChangesDialog'
import { copyText } from '../../clipboard'
import { type DirectorySection, DirectoryResults, DirectorySectionContent, DirectoryToolbar, ResourceDirectory, ResourceDirectoryLink, useDirectorySearch } from '../../components/ResourceDirectory'
import LoadMore from '../../components/LoadMore'
import { nextPage, useDirectoryQuery, useLoaded } from '../../paging'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { SpaceHome, spaceHref, useSpace } from '../../state/space'
import { ConnectorsPage } from '../connectors/ConnectorsPage'
import { useHeadSlot, useUnsavedNavigation, WorkPane } from '../shell/Pane'
import { BindingEditor, type BindingTarget } from './BindingEditor'
import { RunInspector, TestChannelDialog, TriggerReader, TriggerStatus } from './IntegrationInspectors'
import { deliveryState, integrationKeys, integrationPath, integrationTabs as tabs, newInboundTriggerPath, runState, triggerConnectionState, wecomReplyLabels, wecomReplyMode } from './integrationsModel'
import '../configuration.css'
import './integrations.css'

const iconOf: Record<ChannelKind, typeof ClockIcon> = { schedule: ClockIcon, wecom: WeComIcon, webhook: WebhookIcon, send: ConnectorIcon }
const triggerKinds = ['schedule', 'webhook', 'wecom'] as const
type TriggerKind = typeof triggerKinds[number]
const fallback: { bindings: ChannelBinding[]; endpoints: IntegrationEndpoint[]; runs: ChannelRun[] } = { bindings: [], endpoints: [], runs: [] }
type IndexFeedback = { loading: boolean; error: Error | null; onRetry: () => void }

export function IntegrationsPage() {
  const { homeKey: group } = useSpace()
  const { t, locale } = useI18n()
  const { tab: segment, id: ref } = useParams()
  const tab = segment === undefined ? 'connections' : tabs.find((item) => item === segment)
  const id = workspaceRouteID(ref)
  const navigate = useNavigate()
  const tabId = useId()
  const tabFocus = useRef(false)
  const sectionNav = useRef<HTMLDivElement>(null)
  const index = useQuery({ queryKey: integrationKeys.index(group), queryFn: () => api.integrations(group),
    enabled: tab === 'connections' || tab === 'triggers', refetchInterval: 5000 })
  const data = index.data ?? fallback
  useLayoutEffect(() => {
    const selectedTab = sectionNav.current?.querySelector<HTMLButtonElement>('[aria-selected="true"]')
    if (!selectedTab) return
    const tabList = selectedTab.parentElement
    if (tabList) {
      const area = tabList.getBoundingClientRect()
      const item = selectedTab.getBoundingClientRect()
      if (item.right > area.right) tabList.scrollLeft += item.right - area.right
      else if (item.left < area.left) tabList.scrollLeft -= area.left - item.left
    }
    if (tabFocus.current) selectedTab.focus({ preventScroll: true })
    tabFocus.current = false
  }, [tab, locale])
  if (segment === 'agents' || segment === 'conversations') {
    const ownerType = segment === 'agents' ? 'agent' : 'conversation'
    return <Navigate replace to={{ pathname: integrationPath(group, 'triggers'),
      search: id ? new URLSearchParams({ ownerType, ownerId: ref ?? id }).toString() : '' }} />
  }
  if (!tab) return <SpaceHome />
  const sections: DirectorySection = {
    panelID: `${tabId}-panel-${tab}`,
    tabID: `${tabId}-tab-${tab}`,
    navigation: <div ref={sectionNav}>
      <Tabs id={tabId} value={tab} onChange={(value) => {
        tabFocus.current = true
        navigate(integrationPath(group, value))
      }} label={t('integrations.title')} className="resource-directory-tabs"
        items={tabs.map((value) => ({ value, label: t(`integrations.${value}`) }))} />
      {tabs.filter((value) => value !== tab).map((value) => <div key={value} hidden id={`${tabId}-panel-${value}`}
        role="tabpanel" aria-labelledby={`${tabId}-tab-${value}`} />)}
    </div>,
  }
  const feedback = { loading: index.isPending, error: index.error, onRetry: () => void index.refetch() }
  const occupiedInboundConnections = index.data?.occupiedInboundConnectionIds ?? []
  return tab === 'connections' ? <Connections id={id} endpoints={data.endpoints} bindings={data.bindings}
    occupiedInboundConnections={occupiedInboundConnections} sections={sections} {...feedback} /> :
    tab === 'runs' ? <Runs id={id} sections={sections} /> :
      <Triggers id={id} bindings={data.bindings} endpoints={data.endpoints}
        occupiedInboundConnections={occupiedInboundConnections} sections={sections} {...feedback} />
}

function triggerOwner(binding: ChannelBinding, locale: string, fallbackName: string): BindingTarget {
  const { ownerType, ownerId, ownerName, ownerNames } = binding
  return { ownerType, ownerId, name: localizedText(ownerNames, '', locale) || ownerName || fallbackName }
}

function ownerPath(group: string, binding: ChannelBinding) {
  return spaceHref(group, binding.ownerType === 'agent' ? `/agents/${binding.ownerId}` : `/c/${binding.ownerId}`)
}

function Triggers({ id, bindings, endpoints, occupiedInboundConnections, sections, loading, error, onRetry }: {
  id?: string; bindings: ChannelBinding[]; endpoints: IntegrationEndpoint[]; sections: DirectorySection
  occupiedInboundConnections: string[]
} & IndexFeedback) {
  const space = useSpace()
  const group = space.homeKey
  const canManage = space.personal || space.canManage
  const { t, locale, errorText } = useI18n()
  const cache = useQueryClient()
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const [search, setSearch] = useState('')
  const { field, clearSearch } = useDirectorySearch(search, setSearch)
  const [kind, setKind] = useState<TriggerKind | ''>('')
  const [choosing, setChoosing] = useState(false)
  const [createTarget, setCreateTarget] = useState<BindingTarget>()
  const [testId, setTestId] = useState<string>()
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const drawerActions = useHeadSlot()
  const drawerFooter = useHeadSlot()
  const navigation = useUnsavedNavigation(dirty)
  const creating = !id && params.get('draft') === '1' ? createTarget : undefined
  const editing = canManage && !!id && params.get('edit') === '1'
  const requestedKind = params.get('create')
  const requestedConnection = workspaceRouteID(params.get('connectionId') ?? undefined)
  const fromConnection = !id && (requestedKind === 'wecom' || requestedKind === 'webhook') && !!requestedConnection
  const clearSource = () => {
    if (fromConnection) setParams((current) => {
      const next = new URLSearchParams(current)
      next.delete('create')
      next.delete('connectionId')
      return next
    }, { replace: true })
  }
  const label = t('integrations.triggers')
  const term = search.trim().toLocaleLowerCase(locale)
  const ownerId = workspaceRouteID(params.get('ownerId') ?? undefined)
  const ownerType = params.get('ownerType')
  const ownerOf = (binding: ChannelBinding) => triggerOwner(binding, locale, t(`integrations.target.${binding.ownerType}`))
  const filtered = bindings.filter((binding) => binding.kind !== 'send' && (!kind || binding.kind === kind) &&
    (!ownerId || (binding.ownerId === ownerId && binding.ownerType === ownerType)) &&
    [binding.name, ownerOf(binding).name].some((value) => value.toLocaleLowerCase(locale).includes(term)))
  const selected = bindings.find((binding) => binding.id === id && binding.kind !== 'send')
  const target = creating ?? (selected ? ownerOf(selected) : undefined)
  const connectors = useQuery({ queryKey: ['connectors', group, 'list'], queryFn: () => api.listConnectors(group), refetchInterval: 10000 })
  const connectorItems = connectors.data?.items ?? []
  const listHref = integrationPath(group, 'triggers')
  const triggerHref = (ref?: string, edit = false) => {
    const query = new URLSearchParams()
    if (ownerId && ownerType) {
      query.set('ownerType', ownerType)
      query.set('ownerId', params.get('ownerId') ?? ownerId)
    }
    if (edit) query.set('edit', '1')
    return integrationPath(group, 'triggers', ref) + (query.size ? `?${query}` : '')
  }
  const closeDetail = () => navigate(triggerHref(), { replace: true })
  const closeEditor = () => navigate(triggerHref(id), { replace: true })
  const refresh = () => cache.invalidateQueries({ queryKey: integrationKeys.index(group) })
  const showTargetPicker = choosing || fromConnection && !creating
  const hasEditor = canManage && target && (editing || creating)
  const initialSource: { kind: TriggerKind; connectionId?: string } | undefined = fromConnection
    ? { kind: requestedKind, connectionId: requestedConnection } : kind ? { kind } : undefined
  return <>
    <WorkPane directoryIndex detailSelected={false} className="configuration-page integration-page"
      label={label} listHref={listHref} open onOpenChange={() => {}}
      head={<h1 className="wb-page-title">{t('integrations.title')}</h1>}
      panel={<div className="resource-directory resource-directory-tabbed">
        <DirectorySectionContent section={sections}>
          <DirectoryToolbar {...field} placeholder={t('integrations.searchTriggers')}
            controls={<div className="integration-trigger-tools">
              <Menu label={t('integrations.filterTriggerKind')}
                trigger={<IconButton label={t('integrations.filterTriggerKind')} className="trigger-kind-filter" data-filtered={Boolean(kind || ownerId) || undefined}><FunnelIcon size={16} /></IconButton>}
                items={[
                  ...(['', ...triggerKinds] as const).map((value) => ({ label: t(value ? `integrations.${value}` : 'integrations.allTriggerKinds'),
                    checked: kind === value, onSelect: () => setKind(value) })),
                  ...(ownerId ? [{ label: t('integrations.clearTarget'), onSelect: () => navigate(listHref) }] : []),
                ]} />
              {canManage && <Button size="sm" variant="primary" iconLabel={t('integrations.newTrigger')} icon={<PlusIcon size={16} />}
                onClick={() => setChoosing(true)} />}
            </div>} />
          <DirectoryResults onClearSearch={clearSearch} columns={{ name: t('integrations.triggerName'), detail: t('integrations.target'), meta: t('drawer.status') }}
            pending={loading} error={error ? errorText(error) : undefined} onRetry={onRetry}
            empty={filtered.length ? undefined : t(term || kind || ownerId ? 'common.nothingMatches' : 'integrations.noTriggers')}>
            {filtered.map((binding) => {
              const Kind = iconOf[binding.kind]
              const owner = ownerOf(binding)
              const connector = connectorItems.find((item) => item.id === binding.connectionId)
              return <ResourceDirectoryLink key={binding.id} current={id === binding.id} href={triggerHref(binding.id)}
                name={binding.name} icon={<Kind size={16} />} detail={owner.name} meta={<TriggerStatus state={triggerConnectionState(binding, connector)} />}
                title={binding.name} />
            })}
          </DirectoryResults>
        </DirectorySectionContent>
      </div>}>{null}</WorkPane>
    <Drawer open={Boolean(id || creating)} onClose={closeDetail} busy={saving}
      className="configuration-drawer integration-drawer" title={creating ? t('integrations.newTrigger') : selected?.name || label}
      headerActions={canManage && selected && !hasEditor && <div ref={drawerActions.ref} className="integration-drawer-slot" />}
      footer={hasEditor && <div ref={drawerFooter.ref} className="integration-drawer-slot" />}>
      {hasEditor ? <BindingEditor key={creating ? 'new-trigger' : selected?.id} owner={target}
        binding={creating ? undefined : selected} kinds={triggerKinds} connectors={connectorItems} endpoints={endpoints}
        inbound={{ occupied: occupiedInboundConnections, bindings }} initialSource={initialSource}
        onChangeTarget={creating ? () => setChoosing(true) : undefined}
        trigger={{ footer: drawerFooter.node, onDirtyChange: setDirty, onSavingChange: setSaving }}
        manageConnections={integrationPath(group, 'connections')}
        onClose={closeEditor} onSave={async (input) => {
          press(creating ? 'trigger.create' : 'trigger.update')
          const result = await api.saveChannel(group, input, creating ? undefined : selected?.id)
          await refresh()
          navigation.afterSave(triggerHref(result.binding.id), { replace: true })
        }} /> : selected && target ? <TriggerReader key={selected.id} owner={target} binding={selected} connectors={connectorItems} endpoints={endpoints}
          actions={drawerActions.node} onEdit={() => navigate(triggerHref(id, true), { replace: true })} onTest={() => setTestId(selected.id)}
          ownerHref={selected.ownerName || selected.ownerNames ? ownerPath(group, selected) : undefined} onDelete={async () => {
            press('trigger.delete')
            await api.deleteChannel(group, selected.id)
            await refresh()
            closeDetail()
          }} /> : id && <div className="wb-blank" role={loading ? 'status' : 'alert'}>
        {loading ? <Spinner /> : <>
          <p>{error ? errorText(error) : t('integrations.triggerUnavailable')}</p>
          {error && <Button onClick={onRetry}>{t('common.retry')}</Button>}
        </>}
      </div>}
    </Drawer>
    <DiscardChangesDialog {...navigation.discardPrompt} />
    {canManage && showTargetPicker && <ChooseTriggerAgent
      onClose={() => { setChoosing(false); if (!creating) clearSource() }} onSelect={(owner) => {
        setChoosing(false)
        setCreateTarget(owner)
        if (!creating) setParams((current) => {
          const next = new URLSearchParams(current)
          next.set('draft', '1')
          return next
        }, { replace: true })
      }} />}
    {canManage && selected && testId === selected.id && <TestChannelDialog binding={selected} onClose={() => setTestId(undefined)} onRun={(run) => {
      setTestId(undefined)
      void cache.invalidateQueries({ queryKey: integrationKeys.runs(group) })
      navigate(integrationPath(group, 'runs', run.id))
    }} />}
  </>
}

function ChooseTriggerAgent({ onClose, onSelect }: {
  onClose: () => void; onSelect: (owner: BindingTarget) => void
}) {
  const { homeKey: group } = useSpace()
  const { t, locale, errorText } = useI18n()
  const [search, setSearch] = useState('')
  const query = useDirectoryQuery(search)
  const searchResult = useInfiniteQuery({
    queryKey: ['integration-target-search', group, 'agent', query],
    queryFn: ({ pageParam }) => api.listAgents({ home: group, q: query || undefined, page: pageParam, pageSize: 25 }), initialPageParam: 1, getNextPageParam: nextPage,
  })
  const targets = useLoaded(searchResult.data).filter((agent) => group || agent.access === 'owner').map((agent) => ({
    ownerType: 'agent' as const, ownerId: agent.id, name: localizedText(agent.name, agent.defaultLocale, locale), icon: <AgentGlyph icon={agent.icon} size={16} />,
  }))
  const { field, clearSearch } = useDirectorySearch(search, setSearch)
  return <Modal open title={t('integrations.chooseTriggerTarget')}
    initialFocusRef={field.inputRef} onClose={onClose}
    footer={<Button onClick={onClose}>{t('common.cancel')}</Button>}>
    <div className="dialog-stack">
      <div className="integration-target-results">
        <DirectoryToolbar {...field} placeholder={t('agents.search')} />
        <DirectoryResults onClearSearch={clearSearch} pending={query !== search.trim() || searchResult.isPending}
          error={searchResult.error ? errorText(searchResult.error) : undefined}
          empty={targets.length || searchResult.hasNextPage ? undefined : t(search.trim() ? 'common.nothingMatches' : 'integrations.noTriggerTargets')}
          onRetry={() => void searchResult.refetch()}>
          {query === search.trim() && targets.map(({ icon, ...target }) => <button type="button" key={target.ownerId}
            className="integration-related-row" onClick={() => onSelect(target)} title={target.name}>
            {icon}<span>{target.name}</span><ChevronRightIcon size={15} />
          </button>)}
          {searchResult.hasNextPage && query === search.trim() && <LoadMore fetching={searchResult.isFetchingNextPage} onReach={() => void searchResult.fetchNextPage()} />}
        </DirectoryResults>
      </div>
    </div>
  </Modal>
}

function Runs({ id, sections }: { id?: string; sections: DirectorySection }) {
  const { homeKey: group } = useSpace()
  const { t, locale, errorText } = useI18n()
  const navigate = useNavigate()
  const [search, setSearch] = useState('')
  const term = useDirectoryQuery(search)
  const history = useInfiniteQuery({ queryKey: [...integrationKeys.runs(group), term], initialPageParam: 1,
    queryFn: ({ pageParam }) => api.channelRuns(group, term, pageParam), getNextPageParam: nextPage,
    refetchInterval: (query) => !term && (query.state.data?.pages.length ?? 0) <= 1 ? 5000 : false })
  const visible = useLoaded(history.data)
  const settled = term === search.trim()
  const date = new Intl.DateTimeFormat(locale, { dateStyle: 'short', timeStyle: 'medium' })
  const compactDate = new Intl.DateTimeFormat(locale, { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' })
  const label = t('integrations.runs')
  const listHref = integrationPath(group, 'runs')
  return <><WorkPane directoryIndex detailSelected={false} className="configuration-page integration-page run-history-page"
      label={label} listHref={listHref} open onOpenChange={() => {}}
      head={<h1 className="wb-page-title">{t('integrations.title')}</h1>}
      panel={<ResourceDirectory section={sections} columns={{ name: t('integrations.source'), time: t('integrations.time'), detail: t('integrations.agentExecution'), meta: t('integrations.delivery') }}
        placeholder={t('integrations.searchRuns')} search={search} onSearch={setSearch}
        pending={!settled || history.isPending} error={history.error ? errorText(history.error) : undefined} onRetry={() => void history.refetch()}
        empty={visible.length ? undefined : t(term ? 'common.nothingMatches' : 'integrations.noRuns')}>
        {settled && visible.map((run) => {
          const status = runState(run.status)
          const RunIcon = run.kind === 'workbench' ? WorkbenchIcon : iconOf[run.kind] ?? ConnectorIcon
          const created = new Date(run.createdAt)
          const when = date.format(created)
          return <ResourceDirectoryLink key={run.id} current={id === run.id} name={run.name} icon={<RunIcon size={16} />}
            href={integrationPath(group, 'runs', run.id)} detail={status ? t(status) : run.status}
            tag={run.test ? t('integrations.dryRun') : undefined} time={<time dateTime={run.createdAt}>
              <span className="run-time-full">{when}</span><span className="run-time-compact">{compactDate.format(created)}</span>
            </time>}
            meta={<><span className="run-delivery-label">{t('integrations.delivery')}</span>
              {t(deliveryState(run.test ? 'test' : run.deliveryStatus))}</>} title={`${run.name} · ${when}`} />
        })}
        {settled && history.hasNextPage && <LoadMore fetching={history.isFetchingNextPage} onReach={() => void history.fetchNextPage()} />}
      </ResourceDirectory>}>{null}</WorkPane>
    {id && <RunInspector key={id} id={id} onClose={() => navigate(listHref, { replace: true })} />}
  </>
}

function Connections({ id, endpoints, bindings, occupiedInboundConnections, sections, loading, error, onRetry }: {
  id?: string; endpoints: IntegrationEndpoint[]; bindings: ChannelBinding[]; sections: DirectorySection
  occupiedInboundConnections: string[]
} & IndexFeedback) {
  const space = useSpace()
  const group = space.homeKey
  const canManage = space.personal || space.canManage
  const { t, errorText } = useI18n()
  const navigate = useNavigate()
  const [deleteEndpoint, setDeleteEndpoint] = useState(false)
  const [create, setCreate] = useState(false)
  const endpoint = endpoints.find((item) => item.id === id)
  const linked = (connector: Connector | IntegrationEndpoint) => error
    ? <p className="wb-pane-empty" role="alert">{errorText(error)} <Button size="sm" onClick={onRetry}>{t('workbench.loadRetry')}</Button></p>
    : <ConnectionBindings connector={connector} bindings={bindings.filter((binding) => binding.connectionId === connector.id)}
      inboundOccupied={occupiedInboundConnections.includes(connector.id)} loading={loading} />
  return <>
    <ConnectorsPage id={id} route={(ref) => integrationPath(group, 'connections', ref)}
      sections={sections} endpointRows={endpoints} endpointPending={loading} endpointError={error} onRetryEndpoints={onRetry} selectedEndpoint={endpoint}
      onCreateEndpoint={canManage ? () => setCreate(true) : undefined}
      endpointAction={canManage && endpoint && <Menu label={t('workbench.moreActions')} items={[{
        label: t('integrations.deleteEndpoint'), icon: <TrashIcon size={15} />, tone: 'danger', onSelect: () => setDeleteEndpoint(true),
      }]} />}
      endpointDetail={endpoint && <EndpointDetails key={endpoint.id} endpoint={endpoint} confirm={deleteEndpoint}
        setConfirm={setDeleteEndpoint}>{linked(endpoint)}</EndpointDetails>}
      connectorDetails={linked} />
    {canManage && create && <CreateEndpoint onClose={() => setCreate(false)} onCreated={(item) => navigate(integrationPath(group, 'connections', item.id))} />}
  </>
}

function ConnectionBindings({ connector, bindings, inboundOccupied, loading }: {
  connector: Connector | IntegrationEndpoint; bindings: ChannelBinding[]; inboundOccupied: boolean; loading: boolean
}) {
  const { homeKey: group, personal, canManage } = useSpace()
  const { t, locale } = useI18n()
  const usage = (direction: 'in' | 'out') => bindings.filter((binding) => direction === 'in' ? binding.kind !== 'send' : binding.kind === 'send')
  const kind = 'kind' in connector ? connector.kind : 'inbound_webhook'
  const directions: Array<'in' | 'out'> = kind === 'wecom' ? ['in', 'out'] : kind === 'inbound_webhook' ? ['in'] : ['out']
  return <div className="integration-connection-usage">
    {directions.map((direction) => {
      const uses = usage(direction)
      const reply = direction === 'in' ? uses.find((binding) => binding.kind === 'wecom') : undefined
      return <section key={direction} className="integration-section">
        <div className="integration-section-heading">
          <div className="heading-with-info">
            <h2>{t(direction === 'in' ? 'integrations.inboundTrigger' : 'integrations.outboundChannels')}</h2>
            {direction === 'in' && <InfoTip label={t('externalTools.agentTitle')}>{t('externalTools.triggerNotice')}</InfoTip>}
            {direction === 'out' && <InfoTip label={t('integrations.outboundChannels')}>{t('integrations.outboundEntryHint')}</InfoTip>}
          </div>
          {(personal || canManage) && direction === 'in' && !loading && !inboundOccupied && !uses.length &&
            <Link className="btn btn-secondary btn-sm" to={newInboundTriggerPath(group, kind === 'wecom' ? 'wecom' : 'webhook', connector.id)}>
              <PlusIcon size={14} />{t('integrations.newTrigger')}
            </Link>}
        </div>
        {loading ? <div className="integration-usage-status" role="status"><Spinner /></div> :
          uses.length ? <div className="integration-related">{uses.map((binding) => {
            const owner = triggerOwner(binding, locale, t(`integrations.target.${binding.ownerType}`))
            const ownerKnown = binding.ownerName || binding.ownerNames
            const href = binding.kind === 'send' ? (ownerKnown ? ownerPath(group, binding) + '?settings=outbound' : undefined) : integrationPath(group, 'triggers', binding.id)
            const name = binding.name
            const label = t('integrations.connectionUsage', { name, target: owner.name })
            const children = <><ConnectorIcon size={15} /><span>{name}</span><span>{owner.name}</span></>
            return href ? <Link className="integration-related-row" key={binding.id} to={href} title={label}>
              {children}<ChevronRightIcon size={15} />
            </Link> : <div className="integration-related-row" key={binding.id} title={label}>{children}</div>
          })}</div> : <p className="integration-usage-note">{t(direction === 'in'
            ? inboundOccupied ? 'integrations.inboundConnectionOccupied' : 'integrations.noInboundUsage'
            : 'integrations.noOutboundUsage')}</p>}
        {reply && !loading && <p className="integration-usage-note">{t('integrations.connectionReplyMode', { mode: t(wecomReplyLabels[wecomReplyMode(reply)]) })}</p>}
      </section>
    })}
  </div>
}

function endpointURL(id: string) {
  return new URL(`/api/inbound/webhooks/${encodeURIComponent(id)}`, window.location.origin).href
}

function CopyValue({ label, value, help }: { label: string; value: string; help?: string }) {
  const { t } = useI18n()
  const [copied, setCopied] = useState(false)
  return <Field label={label} help={help}>
    <div className="integration-copy"><Input readOnly value={value} onFocus={(event) => event.currentTarget.select()} />
      <IconButton label={copied ? t('integrations.copied') : t('integrations.copy')} onClick={async () => setCopied(await copyText(value))}>
        {copied ? <CheckIcon size={16} /> : <CopyIcon size={16} />}
      </IconButton>
    </div>
  </Field>
}

function EndpointDetails({ endpoint, children, confirm, setConfirm }: {
  endpoint: IntegrationEndpoint; children: React.ReactNode; confirm: boolean; setConfirm: (value: boolean) => void
}) {
  const { homeKey: group } = useSpace()
  const { t, errorText } = useI18n()
  const cache = useQueryClient()
  const navigate = useNavigate()
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  return <div className="integration-endpoint">
    <CopyValue label={t('integrations.endpointUrl')} value={endpointURL(endpoint.id)} help={t('integrations.webhookHelp')} />
    {children}
    <Modal open={confirm} title={t('integrations.deleteEndpoint')} description={t('integrations.deleteEndpointConfirm', { name: endpoint.name })}
      onClose={() => setConfirm(false)} busy={saving} footer={<>
        <Button onClick={() => setConfirm(false)}>{t('common.cancel')}</Button>
        <Button variant="danger" loading={saving} onClick={async () => {
          setSaving(true)
          try { await api.deleteIntegrationEndpoint(group, endpoint.id); setConfirm(false); await cache.invalidateQueries({ queryKey: integrationKeys.index(group) }); navigate(integrationPath(group, 'connections')) }
          catch (err) { setError(errorText(err)) }
          finally { setSaving(false) }
        }}>{t('common.delete')}</Button>
      </>}>{error && <p role="alert" className="automation-error">{error}</p>}</Modal>
  </div>
}

function CreateEndpoint({ onClose, onCreated }: { onClose: () => void; onCreated: (endpoint: IntegrationEndpoint) => void }) {
  const { homeKey: group } = useSpace()
  const { t, errorText } = useI18n()
  const cache = useQueryClient()
  const [name, setName] = useState('')
  const [created, setCreated] = useState<{ endpoint: IntegrationEndpoint; secret: string }>()
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const nameInput = useRef<HTMLInputElement>(null)
  const close = () => { if (created) onCreated(created.endpoint); onClose() }
  return <Modal open size="sm" title={t(created ? 'integrations.endpointCreated' : 'integrations.newEndpoint')} help={t('externalTools.triggerNotice')}
    initialFocusRef={nameInput} onClose={close} busy={saving} footer={created ? <Button variant="primary" onClick={close}>{t('integrations.done')}</Button> : <>
    <Button onClick={close}>{t('common.cancel')}</Button>
    <Button type="submit" form="integration-endpoint-create" variant="primary" loading={saving}>{t('common.save')}</Button>
  </>}>
    {created ? <div className="integration-editor">
      <p role="status">{t('integrations.secretOnce')}</p>
      <CopyValue label={t('integrations.endpointUrl')} value={endpointURL(created.endpoint.id)} help={t('integrations.webhookHelp')} />
      <CopyValue label={t('integrations.signingSecret')} value={created.secret} />
    </div> : <form id="integration-endpoint-create" onSubmit={async (event) => {
      event.preventDefault()
      setError('')
      setSaving(true)
      try { setCreated(await api.createIntegrationEndpoint(group, name.trim())); await cache.invalidateQueries({ queryKey: integrationKeys.index(group) }) }
      catch (err) { setError(errorText(err)) }
      finally { setSaving(false) }
    }}><Field label={t('integrations.endpointName')} error={error}><Input ref={nameInput} value={name} required maxLength={120} onChange={(e) => setName(e.target.value)} /></Field></form>}
  </Modal>
}
