import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { createPortal } from 'react-dom'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api, ApiError } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import type { MessageKey } from '@console/i18n/locales'
import { localizedText } from '@console/lib/text'
import { Button, Field, InfoTip, Input, Modal, Select, Textarea } from '@console/components/ui'
import { CodeField } from '@console/components/editor/CodeField'
import { CheckIcon, ChevronDownIcon, ConnectorIcon, PlusIcon, SendIcon, WeComIcon, WebhookIcon, WorkbenchIcon } from '@console/components/icons'
import type { Connector, ConnectorInput, IMConnectorSettings } from '@console/types'
import { DiscardChangesDialog } from '../../components/DiscardChangesDialog'
import { useSpace } from '../../state/space'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { useHeadSlot, usePaneOpen, useUnsavedNavigation, WorkPane } from '../shell/Pane'
import { ResourceDirectory, ResourceDirectoryLink } from '../../components/ResourceDirectory'
import '../configuration.css'

type ConnectorKind = ConnectorInput['kind']
type ChannelId = 'wecom' | 'custom_webhook'
type ChannelChoice = { id: ChannelId; icon: typeof ConnectorIcon; title: MessageKey; kinds: readonly ConnectorKind[] }
type KindChoice = { kind: ConnectorKind; icon: typeof ConnectorIcon; title: MessageKey; choiceTitle: MessageKey }

const channels: readonly ChannelChoice[] = [
  { id: 'wecom', icon: WeComIcon, title: 'connector.channel.wecom', kinds: ['wecom', 'wecom_webhook'] },
  { id: 'custom_webhook', icon: WebhookIcon, title: 'connector.channel.customWebhook', kinds: ['custom_webhook'] },
]
const connectionTypes: readonly KindChoice[] = [
  { kind: 'wecom', icon: WorkbenchIcon, title: 'connector.kind.bot', choiceTitle: 'connector.kind.botChoice' },
  { kind: 'wecom_webhook', icon: SendIcon, title: 'connector.kind.webhook', choiceTitle: 'connector.kind.webhookChoice' },
  { kind: 'custom_webhook', icon: WebhookIcon, title: 'connector.kind.customWebhook', choiceTitle: 'connector.kind.customWebhookChoice' },
]

const blankIM = (): IMConnectorSettings => ({ botId: '', agentId: '', allowedUsers: [], allowedChats: [], mentionName: '' })
const blank = (): ConnectorInput => ({ category: 'im', kind: 'wecom', name: '', enabled: true, im: blankIM(), secret: '', webhookUrl: '' })

type ConnectorDraft = {
  draft: ConnectorInput
  channelId: ChannelId | null
  selectedKind: ConnectorKind | null
  usersText: string
  headersText: string
}

function draftOf(current?: Connector): ConnectorDraft {
  return {
    draft: current ? {
      category: current.category,
      kind: current.kind,
      name: current.name,
      enabled: current.enabled,
      im: current.im ? {
        botId: current.im.botId,
        agentId: current.im.agentId,
        allowedUsers: [...current.im.allowedUsers],
        allowedChats: [...current.im.allowedChats],
        mentionName: current.im.mentionName,
      } : blankIM(),
      secret: '',
      webhookUrl: '',
    } : blank(),
    channelId: current ? channels.find((channel) => channel.kinds.includes(current.kind))?.id ?? null : null,
    selectedKind: current?.kind ?? null,
    usersText: (current?.im?.allowedUsers ?? []).join('\n'),
    headersText: '',
  }
}

function QueryFeedback({ pending, error, onRetry }: {
  pending: boolean
  error?: unknown
  onRetry: () => void
}) {
  const { t, errorText } = useI18n()
  if (error) return <div className="automation-error" role="alert">
    <p>{errorText(error)}</p>
    <Button type="button" onClick={onRetry}>{t('workbench.loadRetry')}</Button>
  </div>
  return pending ? <p className="automation-hint" role="status">{t('workbench.resourcesWait')}</p> : null
}

export function ConnectorsPage() {
  const { t, locale, errorText } = useI18n()
  const connectorId = workspaceRouteID(useParams().connectorId)
  const navigate = useNavigate()
  const space = useSpace()
  const [open, setOpen] = usePaneOpen('connectors')
  const [search, setSearch] = useState('')
  const head = useHeadSlot()
  const connectors = useQuery({ queryKey: ['connectors', 'list'], queryFn: api.listConnectors, refetchInterval: 10000 })
  const items = connectors.data?.items ?? []
  const term = search.trim().toLocaleLowerCase(locale)
  const matches = items.filter((connector) => connector.name.toLocaleLowerCase(locale).includes(term))

  return <WorkPane directoryIndex className="configuration-page configuration-connectors" label={t('connector.title')}
    listHref={space.href('/connectors')} open={open} onOpenChange={setOpen}
    headSlot={head} head={connectorId ? null : <h1 className="wb-page-title">{t('connector.title')}</h1>}
    listAction={connectorId !== 'new' ? <Button variant={connectorId ? 'secondary' : 'primary'} size="sm" iconLabel={t('connector.new')} icon={<PlusIcon size={16} />}
      onClick={() => navigate(space.href('/connectors/new'))} /> : null}
    panel={<ResourceDirectory columns={{ name: t('connector.name'), detail: t('connector.kind'), meta: t('drawer.status') }}
      placeholder={t('connector.search')}
      search={search} onSearch={setSearch} pending={connectors.isPending}
      error={connectors.isError ? errorText(connectors.error) : undefined} onRetry={() => void connectors.refetch()}
      empty={!matches.length ? t(items.length ? 'common.nothingMatches' : 'connector.empty') : undefined}>
      {matches.map((connector) => {
        const kind = connectionTypes.find((item) => item.kind === connector.kind)
        const Icon = kind?.icon ?? ConnectorIcon
        const status = t(`connector.status.${connector.status}`)
        return <ResourceDirectoryLink key={connector.id} href={space.href(`/connectors/${encodeURIComponent(connector.id)}`)}
          current={connector.id === connectorId} name={connector.name} icon={<Icon size={16} />}
          detail={t(kind?.title ?? 'connector.kind')} meta={<span className="connector-directory-status" data-status={connector.status}>{status}</span>}
          title={`${connector.name} · ${status}`} />
      })}
    </ResourceDirectory>}>
    {connectorId ? <div className="automation-main">
      <ConnectorEditor key={`${space.key}:${connectorId}`} connectorId={connectorId} headSlot={head.node} />
    </div> : null}
  </WorkPane>
}

function ConnectorEditor({ connectorId, headSlot }: { connectorId: string; headSlot?: HTMLElement | null }) {
  const { t, locale, errorText, fieldText } = useI18n()
  const navigate = useNavigate()
  const space = useSpace()
  const queryClient = useQueryClient()
  const [createdId, setCreatedId] = useState<string>()
  const editingId = connectorId === 'new' ? createdId : connectorId
  const detailKey = ['connectors', 'detail', editingId]
  const detail = useQuery({
    queryKey: detailKey,
    // The server currently supports only list reads; separate queries and caches prevent list polling from resetting details.
    queryFn: async () => {
      const result = await api.listConnectors()
      const connector = result.items.find((item) => item.id === editingId)
      if (!connector) throw new ApiError(404, { code: 'not_found', message: t('error.notFound') })
      return connector
    },
    enabled: !!editingId,
    refetchInterval: 10000,
  })
  const current = detail.data
  const [editor, setEditor] = useState<ConnectorDraft>(draftOf)
  const [baseline, setBaseline] = useState(() => JSON.stringify(draftOf()))
  const snapshot = JSON.stringify(editor)
  const dirty = snapshot !== baseline
  const navigation = useUnsavedNavigation(dirty)
  const latestSnapshot = useRef(snapshot)
  latestSnapshot.current = snapshot
  const dirtyRef = useRef(dirty)
  dirtyRef.current = dirty
  const initialized = useRef(false)
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  const [groupExpanded, setGroupExpanded] = useState(false)
  const [accessExpanded, setAccessExpanded] = useState(connectorId === 'new')
  const [headersExpanded, setHeadersExpanded] = useState(false)
  const [error, setError] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [saving, setSaving] = useState(false)
  const savingRef = useRef(false)
  const [deleteTarget, setDeleteTarget] = useState<Connector | null>(null)
  const [deleting, setDeleting] = useState(false)
  const deletingRef = useRef(false)
  const [deleteError, setDeleteError] = useState('')
  useEffect(() => {
    if (!current || savingRef.current || (initialized.current && dirtyRef.current)) return
    const next = draftOf(current)
    initialized.current = true
    setEditor(next)
    setBaseline(JSON.stringify(next))
    setGroupExpanded(!!current.im && (!!current.im.mentionName || current.im.allowedChats.length > 0))
    setAccessExpanded(!!current.im && !current.im.allowedUsers.length)
  }, [current])
  const { draft, channelId, selectedKind, usersText, headersText } = editor
  const selectedChannel = channels.find((channel) => channel.id === channelId)
  const patch = <K extends keyof ConnectorInput>(key: K, value: ConnectorInput[K]) =>
    setEditor((previous) => ({ ...previous, draft: { ...previous.draft, [key]: value } }))
  const patchIM = <K extends keyof IMConnectorSettings>(key: K, value: IMConnectorSettings[K]) =>
    setEditor((previous) => ({ ...previous, draft: { ...previous.draft, im: { ...previous.draft.im, [key]: value } } }))
  const chooseConnection = (channel: ChannelChoice, kind: ConnectorKind | null) => {
    if (editingId || savingRef.current || (channelId === channel.id && selectedKind === kind)) return
    const next = draftOf()
    next.channelId = channel.id
    next.selectedKind = kind
    if (kind) next.draft.kind = kind
    setEditor(next)
    setGroupExpanded(false)
    setError('')
    setFields({})
  }
  const visibleKind = current?.kind ?? selectedKind
  const destinations = useQuery({
    queryKey: ['connectors', editingId, 'destinations'],
    queryFn: () => api.listConnectorDestinations(editingId!),
    enabled: !!editingId && visibleKind === 'wecom',
    refetchInterval: 10000,
  })
  const [agentSearch, setAgentSearch] = useState('')
  const [agentQuery, setAgentQuery] = useState('')
  const [agentPage, setAgentPage] = useState(1)
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setAgentQuery(agentSearch.trim())
      setAgentPage(1)
    }, 240)
    return () => window.clearTimeout(timer)
  }, [agentSearch])
  const agents = useQuery({
    queryKey: ['agents', 'connector-options', locale, agentQuery, agentPage],
    queryFn: () => api.listAgents({ q: agentQuery, page: agentPage, pageSize: 20 }),
    enabled: visibleKind === 'wecom',
  })
  const agentItems = agents.data?.items ?? []
  const needsSelectedAgent = visibleKind === 'wecom' && !!draft.im.agentId && !agentItems.some((agent) => agent.id === draft.im.agentId)
  const selectedAgent = useQuery({
    queryKey: ['agents', 'connector-selected', draft.im.agentId, locale],
    queryFn: () => api.getAgent(draft.im.agentId),
    enabled: needsSelectedAgent,
  })
  const save = async (event: FormEvent) => {
    event.preventDefault()
    if (savingRef.current || deletingRef.current || !visibleKind) return
    const submitted = editor
    const submittedSnapshot = JSON.stringify(submitted)
    const payload: ConnectorInput = {
      ...submitted.draft,
      im: {
        ...submitted.draft.im,
        allowedUsers: submitted.usersText.split(/[\s,，]+/).map((value) => value.trim()).filter(Boolean),
      },
    }
    setError('')
    setFields({})
    if (payload.kind === 'custom_webhook' && submitted.headersText.trim()) {
      try {
        const parsed: unknown = JSON.parse(submitted.headersText)
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed) ||
          !Object.values(parsed).every((value) => typeof value === 'string')) throw new Error()
        payload.headers = parsed as Record<string, string>
      } catch {
        setHeadersExpanded(true)
        setFields({ headers: t('connector.customHeadersError') })
        return
      }
    }
    savingRef.current = true
    setSaving(true)
    try {
      press('connector.create')
      const saved = editingId ? await api.updateConnector(editingId, payload) : await api.createConnector(payload)
      await queryClient.cancelQueries({ queryKey: ['connectors', 'detail', saved.connector.id] })
      queryClient.setQueryData(['connectors', 'detail', saved.connector.id], saved.connector)
      void queryClient.invalidateQueries({ queryKey: ['connectors', 'list'] })
      if (!mounted.current) return
      initialized.current = true
      if (!editingId) setCreatedId(saved.connector.id)
      const stillDirty = latestSnapshot.current !== submittedSnapshot
      if (stillDirty) {
        setBaseline(submittedSnapshot)
      } else {
        const next = draftOf(saved.connector)
        setEditor(next)
        setBaseline(JSON.stringify(next))
        if (connectorId === 'new') {
          navigation.afterSave(space.href(`/connectors/${encodeURIComponent(saved.connector.id)}`), { replace: true })
        }
      }
    } catch (err) {
      if (mounted.current) {
        const nextFields = fieldText(err)
        setFields(nextFields)
        setError(errorText(err))
        if (nextFields.allowedUsers || nextFields.mentionName || nextFields.allowedChats) setAccessExpanded(true)
        if (nextFields.mentionName || nextFields.allowedChats) setGroupExpanded(true)
        if (nextFields.headers) setHeadersExpanded(true)
      }
    } finally {
      savingRef.current = false
      if (mounted.current) setSaving(false)
    }
  }
  const closeDelete = () => {
    if (deletingRef.current) return
    setDeleteTarget(null)
    setDeleteError('')
  }
  const remove = async () => {
    if (!deleteTarget || deletingRef.current || savingRef.current) return
    const target = deleteTarget
    deletingRef.current = true
    setDeleting(true)
    setDeleteError('')
    press('connector.delete')
    try {
      await api.deleteConnector(target.id)
      void queryClient.invalidateQueries({ queryKey: ['connectors', 'list'] })
      if (mounted.current) navigation.afterSave(space.href('/connectors'))
    } catch (err) {
      if (mounted.current) setDeleteError(errorText(err))
    } finally {
      deletingRef.current = false
      if (mounted.current) setDeleting(false)
    }
  }

  const head = <header className="configuration-resource-head configuration-connector-head">
    <h1 className="wb-resource-title" title={draft.name.trim() || current?.name}>{draft.name.trim() || current?.name || t(editingId ? 'connector.title' : 'connector.new')}</h1>
    {current ? <span className="configuration-inline-meta">{t(connectionTypes.find((option) => option.kind === current.kind)?.title ?? 'connector.title')}</span> : null}
    {dirty ? <span className="configuration-dirty connector-dirty" title={t('agents.unsaved')} role="status">
      <span className="wb-visually-hidden">{t('agents.unsaved')}</span>
    </span> : null}
    <Button type="submit" form="connector-settings" variant="primary" size="sm" loading={saving} disabled={deleting || !visibleKind}>{t('common.save')}</Button>
  </header>

  return <>
    {headSlot ? createPortal(head, headSlot) : head}
    <QueryFeedback pending={!!editingId && detail.isPending} error={detail.error} onRetry={() => void detail.refetch()} />
    {(!editingId || current) && <div className="automation-content connector-content">
        {current && <div className={`automation-connection automation-connection-${current.status}`} role="status">
          <strong>{t(`connector.status.${current.status}`)}</strong>
          {current.lastError && <span>{current.lastError}</span>}
        </div>}
        <form id="connector-settings" className="automation-form" onSubmit={save}>
          {!current && <section className="connector-section" aria-labelledby="connector-channel-heading">
            <h2 id="connector-channel-heading" className="connector-section-title">{t('connector.channel')}</h2>
            <div className="connector-channel-grid" role="group" aria-label={t('connector.channel')}>
              {channels.map((channel) => {
                const Icon = channel.icon
                const selected = channelId === channel.id
                return <button key={channel.id} className={`connector-choice${selected ? ' connector-choice-selected' : ''}`}
                  type="button" disabled={saving} aria-pressed={selected}
                  onClick={() => { if (!selected) chooseConnection(channel, channel.kinds.length === 1 ? channel.kinds[0] : null) }}>
                  <span className="connector-choice-icon"><Icon size={18} /></span>
                  {selected && <span className="connector-choice-check"><CheckIcon size={12} /></span>}
                  <span className="connector-choice-title">{t(channel.title)}</span>
                </button>
              })}
            </div>
          </section>}
          {!current && selectedChannel && selectedChannel.kinds.length > 1 && <section className="connector-section" aria-labelledby="connector-type-heading">
            <h2 id="connector-type-heading" className="connector-section-title">{t('connector.kind')}</h2>
            <div className="connector-type-grid" role="group" aria-label={t('connector.kind')}>
              {connectionTypes.filter((option) => selectedChannel.kinds.includes(option.kind)).map((option) => {
                const Icon = option.icon
                const selected = visibleKind === option.kind
                return <button key={option.kind} className={`connector-choice${selected ? ' connector-choice-selected' : ''}`}
                  type="button" disabled={saving} aria-pressed={selected} onClick={() => chooseConnection(selectedChannel, option.kind)}>
                  <span className="connector-choice-icon"><Icon size={18} /></span>
                  {selected && <span className="connector-choice-check"><CheckIcon size={12} /></span>}
                  <span className="connector-choice-title">{t(option.choiceTitle)}</span>
                </button>
              })}
            </div>
          </section>}
          {visibleKind && <section id="connector-configuration" className="connector-section connector-config" aria-labelledby="connector-config-heading">
            <h2 id="connector-config-heading" className="connector-section-title">{t('connector.configuration')}</h2>
            <Field label={t('connector.name')} htmlFor="connector-name" error={fields.name}>
              <Input id="connector-name" required maxLength={120} value={draft.name}
                onChange={(e) => patch('name', e.target.value)} placeholder={t('connector.namePlaceholder')} />
            </Field>
          {draft.kind === 'wecom' ? <>
            <div className="connector-core-row">
            <Field label={t('connector.botId')} htmlFor="connector-bot-id" error={fields.botId}>
              <Input id="connector-bot-id" required value={draft.im.botId} onChange={(e) => patchIM('botId', e.target.value)} autoComplete="off" /></Field>
            <Field label={t('connector.secret')} htmlFor="connector-secret" error={fields.secret} help={current ? t('connector.secretKeep') : undefined}>
              <Input id="connector-secret" type="password" required={!current} value={draft.secret} onChange={(e) => patch('secret', e.target.value)} autoComplete="new-password" /></Field>
            </div>
            <a className="automation-link" href="https://developer.work.weixin.qq.com/document/path/101463" target="_blank" rel="noopener noreferrer">{t('connector.wecomDocs')}</a>
            <div className="connector-core-row">
            <Field label={t('agents.searchLabel')} htmlFor="connector-agent-search">
              <Input id="connector-agent-search" value={agentSearch} onChange={(event) => setAgentSearch(event.target.value)} placeholder={t('agents.search')} />
            </Field>
            <Field label={t('connector.agent')} htmlFor="connector-agent" error={fields.agentId}>
              <Select id="connector-agent" required value={draft.im.agentId} onChange={(e) => patchIM('agentId', e.target.value)}>
                <option value="">{t('connector.pickAgent')}</option>
                {draft.im.agentId && !agentItems.some((agent) => agent.id === draft.im.agentId) &&
                  <option value={draft.im.agentId}>
                    {selectedAgent.data ? localizedText(selectedAgent.data.agent.name, selectedAgent.data.agent.defaultLocale, locale) :
                      selectedAgent.isFetching ? t('docs.loading') : t('connector.agentUnavailable')}
                  </option>}
                {agentItems.map((agent) => <option key={agent.id} value={agent.id}>{localizedText(agent.name, agent.defaultLocale, locale)}</option>)}
              </Select>
            </Field>
            </div>
            <QueryFeedback pending={agents.isPending} error={agents.error} onRetry={() => void agents.refetch()} />
            {agents.isSuccess && !agents.isFetching && agents.data.total === 0 && agentQuery ?
              <p className="field-hint" role="status">{t('agents.emptyFiltered')}</p> : null}
            {needsSelectedAgent && <QueryFeedback pending={selectedAgent.isFetching} error={selectedAgent.error} onRetry={() => void selectedAgent.refetch()} />}
            {(agentPage > 1 || agents.data && agents.data.total > agents.data.pageSize) && <div className="automation-actions">
              <Button type="button" disabled={agentPage === 1 || agents.isFetching}
                onClick={() => setAgentPage((page) => page - 1)}>{t('pagination.previous')}</Button>
              <Button type="button" disabled={!agents.data || agentPage * agents.data.pageSize >= agents.data.total || agents.isFetching}
                onClick={() => setAgentPage((page) => page + 1)}>{t('pagination.next')}</Button>
            </div>}
            {agents.isSuccess && agents.data.total === 0 && !agentQuery && <a className="automation-link" href={space.href('/agents/new')} onClick={(event) => {
              event.preventDefault()
              press('connector.createAgent')
              navigate(space.href('/agents/new'))
            }}>{t('connector.createAgent')}</a>}
            <details className="configuration-disclosure connector-access" open={accessExpanded}
              onToggle={(event) => setAccessExpanded(event.currentTarget.open)}>
              <summary className="configuration-summary"><span>{t('connector.allow')}</span>
                <ChevronDownIcon size={14} />
              </summary>
            <Field label={t('connector.allow')} hideLabel htmlFor="connector-allowed" error={fields.allowedUsers} hint={t('connector.allowHint')}>
              <Textarea id="connector-allowed" className="automation-textarea" required rows={2} onInvalid={(event) => {
                const section = event.currentTarget.closest('details')
                if (section) section.open = true
                setAccessExpanded(true)
              }}
                aria-invalid={!!fields.allowedUsers} value={usersText}
                onChange={(e) => setEditor((previous) => ({ ...previous, usersText: e.target.value }))}
                placeholder="zhangsan\nlisi" />
            </Field>
            <div className="connector-group-settings">
              <div className="heading-with-info">
                <button type="button" className="connector-group-toggle" aria-expanded={groupExpanded} aria-controls="connector-group-fields" onClick={() => setGroupExpanded((expanded) => !expanded)}>
                  {t('connector.groupAccess')} <ChevronDownIcon size={14} />
                </button>
                {!current ? <InfoTip label={t('connector.groupAccess')}>{t('connector.groupHint')}</InfoTip> : null}
              </div>
              <div id="connector-group-fields" className="connector-group-fields" hidden={!groupExpanded}>
                <Field label={t('connector.mentionName')} htmlFor="connector-mention" error={fields.mentionName} help={t('connector.mentionHint')}>
                  <Input id="connector-mention" value={draft.im.mentionName} onChange={(e) => patchIM('mentionName', e.target.value)} placeholder={t('connector.mentionPlaceholder')} /></Field>
                {current && <Field label={t('connector.approvedGroups')} error={fields.allowedChats}>
                  <QueryFeedback pending={destinations.isPending} error={destinations.error} onRetry={() => void destinations.refetch()} />
                  <div className="automation-choices">
                    {[...new Set([
                      ...(destinations.data?.items ?? []).filter((destination) => destination.chatType === 'group').map((destination) => destination.chatId),
                      ...draft.im.allowedChats,
                    ])].map((chatId) => <label key={chatId} className="automation-check">
                      <input type="checkbox" checked={draft.im.allowedChats.includes(chatId)} onChange={(event) => patchIM('allowedChats', event.target.checked
                        ? [...draft.im.allowedChats, chatId]
                        : draft.im.allowedChats.filter((id) => id !== chatId))} />{chatId}
                    </label>)}
                    {destinations.isSuccess && !destinations.data.items.some((destination) => destination.chatType === 'group') && !draft.im.allowedChats.length &&
                      <span className="automation-hint">{t('connector.noGroups')}</span>}
                  </div>
                </Field>}
              </div>
            </div>
            </details>
          </> : draft.kind === 'wecom_webhook' ? <>
            <Field label={t('connector.webhookUrl')} htmlFor="connector-webhook-url" error={fields.webhookUrl} help={current ? t('connector.webhookKeep') : undefined}>
              <Input id="connector-webhook-url" type="password" required={!current} value={draft.webhookUrl} onChange={(e) => patch('webhookUrl', e.target.value)}
                autoComplete="new-password" placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…" /></Field>
            <a className="automation-link" href="https://open.work.weixin.qq.com/help2/pc/14931" target="_blank" rel="noopener noreferrer">{t('connector.webhookDocs')}</a>
          </> : <>
            <Field label={t('connector.customUrl')} htmlFor="connector-custom-url" error={fields.webhookUrl} help={current ? t('connector.customUrlKeep') : t('connector.customUrlHint')}>
              <Input id="connector-custom-url" type="password" required={!current} maxLength={2048} value={draft.webhookUrl}
                onChange={(e) => patch('webhookUrl', e.target.value)} autoComplete="new-password" placeholder="https://hooks.example.com/facetivo" /></Field>
            <details className="configuration-disclosure connector-headers" open={headersExpanded}
              onToggle={(event) => setHeadersExpanded(event.currentTarget.open)}>
              <summary className="configuration-summary"><span>{t('connector.customHeaders')}</span><ChevronDownIcon size={14} /></summary>
              {headersExpanded ? <div className="field">
                <CodeField id="connector-custom-headers" label={t('connector.customHeaders')} language="json" height="7.5rem"
                  invalid={Boolean(fields.headers)} descriptionId={fields.headers || current ? 'connector-headers-description' : undefined}
                  value={headersText} readOnly={saving}
                  onChange={(value) => {
                    setEditor((previous) => ({ ...previous, headersText: value }))
                    if (fields.headers) setFields((previous) => ({ ...previous, headers: '' }))
                  }}
                  placeholder='{"Authorization":"Bearer …"}' />
                {fields.headers || current ? <p id="connector-headers-description" role={fields.headers ? 'alert' : undefined}
                  className={fields.headers ? 'field-error' : 'field-hint'}>
                  {fields.headers || t('connector.customHeadersKeep')}
                </p> : null}
              </div> : null}
            </details>
          </>}
          <label className="automation-check">
            <input type="checkbox" checked={draft.enabled} onChange={(e) => patch('enabled', e.target.checked)} />
            {t(draft.kind === 'wecom' ? 'connector.enabled' : 'connector.webhookEnabled')}
          </label>
          {error && <p className="automation-error" role="alert">{error}</p>}
            <div className="automation-actions connector-danger-actions">
              {current && <Button type="button" variant="danger" disabled={saving || deleting} onClick={() => {
                setDeleteTarget(current)
                setDeleteError('')
              }}>{t('common.delete')}</Button>}</div>
          </section>}
        </form>
      </div>}
    <DiscardChangesDialog {...navigation.discardPrompt} />
    <Modal open={!!deleteTarget} onClose={closeDelete} title={t('common.delete')} size="sm" busy={deleting}
      footer={<>
        <Button type="button" disabled={deleting} onClick={closeDelete}>{t('common.cancel')}</Button>
        <Button type="button" variant="danger" loading={deleting} onClick={() => void remove()}>{t('common.delete')}</Button>
      </>}>
      <p>{t('connector.deleteConfirm')}</p>
      <p className="ag-modal-name">{deleteTarget?.name}</p>
      {deleteError && <p className="automation-error" role="alert">{deleteError}</p>}
    </Modal>
  </>
}
