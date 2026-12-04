import { useId, useLayoutEffect, useRef, useState } from 'react'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Drawer, Field, IconButton, Input, Modal, Select, Spinner, Tabs } from '@console/components/ui'
import { ChevronRightIcon, ClockIcon, ConnectorIcon, CopyIcon, PlusIcon, TrashIcon, WebhookIcon, WeComIcon, WorkbenchIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { localizedText } from '@console/lib/text'
import type { ChannelBinding, ChannelKind, ChannelRun, Connector, IntegrationEndpoint } from '@console/types'
import AgentGlyph from '../../components/agents/AgentGlyph'
import { type DirectorySection, DirectoryResults, DirectorySectionContent, DirectoryToolbar, ResourceDirectory, ResourceDirectoryLink } from '../../components/ResourceDirectory'
import LoadMore from '../../components/LoadMore'
import { nextPage, useDirectoryQuery, useLoaded } from '../../paging'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { spaceHref, useSpace } from '../../state/space'
import { ConnectorsPage } from '../connectors/ConnectorsPage'
import { WorkPane } from '../shell/Pane'
import { BindingEditor, type BindingTarget } from './BindingEditor'
import { ChannelInspector, RunInspector, TestChannelDialog } from './IntegrationInspectors'
import { deliveryState, integrationKeys, integrationPath, integrationTabs as tabs, newInboundTriggerPath, runState, triggerConnectionState } from './integrationsModel'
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
  const tab = tabs.find((item) => item === segment) ?? 'connections'
  const id = workspaceRouteID(ref)
  const navigate = useNavigate()
  const tabId = useId()
  const tabFocus = useRef(false)
  const sectionNav = useRef<HTMLDivElement>(null)
  const index = useQuery({ queryKey: integrationKeys.index(group), queryFn: () => api.integrations(group), enabled: tab !== 'runs', refetchInterval: 5000 })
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
  if (segment === 'agents' || segment === 'conversations') {
    const ownerType = segment === 'agents' ? 'agent' : 'conversation'
    return <Navigate replace to={{ pathname: integrationPath(group, 'triggers'),
      search: id ? new URLSearchParams({ ownerType, ownerId: ref ?? id }).toString() : '' }} />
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
  const [kind, setKind] = useState<TriggerKind | ''>('')
  const [choosing, setChoosing] = useState(false)
  const [creating, setCreating] = useState<BindingTarget>()
  const [editing, setEditing] = useState(false)
  const [testing, setTesting] = useState(false)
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
  const closeDetail = () => { setEditing(false); setTesting(false); navigate(listHref) }
  const refresh = () => cache.invalidateQueries({ queryKey: integrationKeys.index(group) })
  const showTargetPicker = choosing || fromConnection && !creating
  const initialSource: { kind: TriggerKind; connectionId?: string } | undefined = fromConnection
    ? { kind: requestedKind, connectionId: requestedConnection } : kind ? { kind } : undefined
  return <>
    <WorkPane directoryIndex detailSelected={false} className="configuration-page integration-page"
      label={label} listHref={listHref} open onOpenChange={() => {}}
      head={<h1 className="wb-page-title">{t('integrations.title')}</h1>}
      panel={<div className="resource-directory resource-directory-tabbed">
        <DirectorySectionContent section={sections}>
          <DirectoryToolbar value={search} onChange={setSearch} placeholder={t('integrations.searchTriggers')}
            controls={<div className="integration-trigger-tools">
              <Select aria-label={t('integrations.filterTriggerKind')} value={kind}
                onChange={(event) => setKind(event.target.value as TriggerKind | '')}>
                <option value="">{t('integrations.allTriggerKinds')}</option>
                {triggerKinds.map((value) => <option key={value} value={value}>{t(`integrations.${value}`)}</option>)}
              </Select>
              {ownerId && <Button size="sm" onClick={() => navigate(listHref)}>{t('integrations.clearTarget')}</Button>}
              {canManage && <Button size="sm" variant="primary" iconLabel={t('integrations.newTrigger')} icon={<PlusIcon size={16} />}
                onClick={() => setChoosing(true)} />}
            </div>} />
          <DirectoryResults columns={{ name: t('integrations.triggerName'), detail: t('integrations.target'), meta: t('drawer.status') }}
            pending={loading} error={error ? errorText(error) : undefined} onRetry={onRetry}
            empty={filtered.length ? undefined : t(term || kind || ownerId ? 'common.nothingMatches' : 'integrations.noTriggers')}>
            {filtered.map((binding) => {
              const Kind = iconOf[binding.kind]
              const owner = ownerOf(binding)
              const connector = connectorItems.find((item) => item.id === binding.connectionId)
              const status = t(triggerConnectionState(binding, connector))
              return <ResourceDirectoryLink key={binding.id} current={id === binding.id} href={integrationPath(group, 'triggers', binding.id)}
                name={binding.name} icon={<Kind size={16} />} detail={owner.name} meta={status}
                title={binding.name} />
            })}
          </DirectoryResults>
        </DirectorySectionContent>
      </div>}>{null}</WorkPane>
    {canManage && target && (editing || creating) && <BindingEditor key={creating ? 'new-trigger' : selected?.id} owner={target}
      binding={creating ? undefined : selected} kinds={triggerKinds} connectors={connectorItems} endpoints={endpoints}
      inbound={{ occupied: occupiedInboundConnections, bindings }}
      initialSource={initialSource}
      onChangeTarget={creating ? () => setChoosing(true) : undefined}
      manageConnections={integrationPath(group, 'connections')}
      onClose={() => { setCreating(undefined); setEditing(false); clearSource() }} onSave={async (input) => {
        const result = await api.saveChannel(group, input, creating ? undefined : selected?.id)
        await refresh()
        setCreating(undefined)
        setEditing(false)
        navigate(integrationPath(group, 'triggers', result.binding.id))
      }} />}
    {canManage && showTargetPicker && <ChooseTriggerAgent
      onClose={() => { setChoosing(false); if (!creating) clearSource() }} onSelect={(owner) => {
        setChoosing(false)
        setCreating(owner)
      }} />}
    {selected && target && !editing && !testing && <ChannelInspector owner={target} binding={selected} connectors={connectorItems} endpoints={endpoints}
      onClose={closeDetail} onEdit={() => setEditing(true)} onTest={() => setTesting(true)}
      ownerHref={selected.ownerName || selected.ownerNames ? ownerPath(group, selected) : undefined} onDelete={async () => {
        await api.deleteChannel(group, selected.id)
        await refresh()
        closeDetail()
      }} />}
    {canManage && selected && testing && <TestChannelDialog binding={selected} onClose={() => setTesting(false)} onRun={(run) => {
      setTesting(false)
      void cache.invalidateQueries({ queryKey: integrationKeys.runs(group) })
      navigate(integrationPath(group, 'runs', run.id))
    }} />}
    {id && !loading && !error && !selected && <Modal open title={t('integrations.triggerUnavailable')}
      onClose={closeDetail} footer={<Button onClick={closeDetail}>{t('common.close')}</Button>} />}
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
  const searchRef = useRef<HTMLInputElement>(null)
  return <Modal open title={t('integrations.chooseTriggerTarget')}
    initialFocusRef={searchRef} onClose={onClose}
    footer={<Button onClick={onClose}>{t('common.cancel')}</Button>}>
    <div className="dialog-stack">
      <Field label={t('agents.search')}>
        <Input ref={searchRef} value={search} onChange={(event) => setSearch(event.target.value)} />
      </Field>
      <div className="integration-target-results">
        <DirectoryResults pending={query !== search.trim() || searchResult.isPending}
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
  const date = new Intl.DateTimeFormat(locale, { dateStyle: 'short', timeStyle: 'short' })
  const label = t('integrations.runs')
  return <>
    <WorkPane directoryIndex detailSelected={false} className="configuration-page integration-page"
      label={label} listHref={integrationPath(group, 'runs')} open onOpenChange={() => {}}
      head={<h1 className="wb-page-title">{t('integrations.title')}</h1>}
      panel={<ResourceDirectory section={sections} columns={{ name: t('integrations.source'), time: t('integrations.time'), detail: t('integrations.agentExecution'), meta: t('integrations.delivery') }}
        placeholder={t('integrations.searchRuns')} search={search} onSearch={setSearch}
        pending={!settled || history.isPending} error={history.error ? errorText(history.error) : undefined} onRetry={() => void history.refetch()}
        empty={visible.length ? undefined : t(term ? 'common.nothingMatches' : 'integrations.noRuns')}>
        {settled && visible.map((run) => {
          const status = runState(run.status)
          const RunIcon = run.kind === 'workbench' ? WorkbenchIcon : iconOf[run.kind] ?? ConnectorIcon
          const when = date.format(new Date(run.createdAt))
          return <ResourceDirectoryLink key={run.id} current={id === run.id} name={run.name} icon={<RunIcon size={16} />}
            href={integrationPath(group, 'runs', run.id)} detail={status ? t(status) : run.status}
            tag={run.test ? t('integrations.dryRun') : undefined} time={when}
            meta={<><span className="integration-run-compact-state">{status ? t(status) : run.status} / </span>{t(deliveryState(run.test ? 'test' : run.deliveryStatus))}</>} title={`${run.name} · ${when}`} />
        })}
        {settled && history.hasNextPage && <LoadMore fetching={history.isFetchingNextPage} onReach={() => void history.fetchNextPage()} />}
      </ResourceDirectory>}>{null}</WorkPane>
    {id && <RunInspector key={id} id={id} onClose={() => navigate(integrationPath(group, 'runs'))} />}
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
      endpointAction={canManage && endpoint && <IconButton label={t('common.delete')} onClick={() => setDeleteEndpoint(true)}><TrashIcon size={16} /></IconButton>}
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
  const usage = (direction: 'in' | 'out') => bindings.filter((binding) => direction === 'in' ? binding.kind !== 'send' :
    binding.kind === 'send' || binding.kind === 'wecom' && binding.outboundEnabled)
  const kind = 'kind' in connector ? connector.kind : 'inbound_webhook'
  const directions: Array<'in' | 'out'> = kind === 'wecom' ? ['in', 'out'] : kind === 'inbound_webhook' ? ['in'] : ['out']
  return <div className="integration-connection-usage">
    {directions.map((direction) => {
      const uses = usage(direction)
      return <section key={direction} className="integration-section">
        <div className="integration-section-heading">
          <h2>{t(direction === 'in' ? 'integrations.inboundTrigger' : 'integrations.outboundChannels')}</h2>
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
            const name = direction === 'out' && binding.kind === 'wecom' ? t('integrations.sameChatReply', { name: binding.name }) : binding.name
            const label = t('integrations.connectionUsage', { name, target: owner.name })
            const children = <><ConnectorIcon size={15} /><span>{name}</span><span>{owner.name}</span></>
            return href ? <Link className="integration-related-row" key={binding.id} to={href} title={label}>
              {children}<ChevronRightIcon size={15} />
            </Link> : <div className="integration-related-row" key={binding.id} title={label}>{children}</div>
          })}</div> : <p className="wb-pane-empty">{t(direction === 'in'
            ? inboundOccupied ? 'integrations.inboundConnectionOccupied' : 'integrations.noInboundUsage'
            : 'integrations.noOutboundUsage')}
            {direction === 'out' && <> {t('integrations.outboundEntryHint')}</>}
          </p>}
      </section>
    })}
  </div>
}

function endpointURL(id: string) {
  return new URL(`/api/inbound/webhooks/${encodeURIComponent(id)}`, window.location.origin).href
}

function CopyValue({ label, value }: { label: string; value: string }) {
  const { t } = useI18n()
  const [copied, setCopied] = useState(false)
  return <Field label={label}>
    <div className="integration-copy"><Input readOnly value={value} onFocus={(event) => event.currentTarget.select()} />
      <IconButton label={copied ? t('integrations.copied') : t('integrations.copy')} onClick={async () => {
        try { await navigator.clipboard.writeText(value); setCopied(true) } catch { setCopied(false) }
      }}><CopyIcon size={16} /></IconButton>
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
    <CopyValue label={t('integrations.endpointUrl')} value={endpointURL(endpoint.id)} />
    <details className="configuration-disclosure"><summary className="configuration-summary">{t('integrations.webhook')}</summary><p>{t('integrations.webhookHelp')}</p></details>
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
  const close = () => { if (created) onCreated(created.endpoint); onClose() }
  return <Drawer open title={t('integrations.newEndpoint')} onClose={close} busy={saving} footer={created ? <Button variant="primary" onClick={close}>{t('integrations.done')}</Button> : <>
    <Button onClick={close}>{t('common.cancel')}</Button>
    <Button type="submit" form="integration-endpoint-create" variant="primary" loading={saving}>{t('common.save')}</Button>
  </>}>
    {created ? <div className="integration-editor">
      <p role="status">{t('integrations.secretOnce')}</p>
      <CopyValue label={t('integrations.endpointUrl')} value={endpointURL(created.endpoint.id)} />
      <CopyValue label={t('integrations.signingSecret')} value={created.secret} />
      <p>{t('integrations.webhookHelp')}</p>
    </div> : <form id="integration-endpoint-create" onSubmit={async (event) => {
      event.preventDefault()
      setError('')
      setSaving(true)
      try { setCreated(await api.createIntegrationEndpoint(group, name.trim())); await cache.invalidateQueries({ queryKey: integrationKeys.index(group) }) }
      catch (err) { setError(errorText(err)) }
      finally { setSaving(false) }
    }}><Field label={t('integrations.endpointName')} error={error}><Input value={name} required maxLength={120} onChange={(e) => setName(e.target.value)} /></Field></form>}
  </Drawer>
}
