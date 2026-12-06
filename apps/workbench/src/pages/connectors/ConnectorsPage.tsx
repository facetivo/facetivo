import { httpURL, utf8Length, validateFields } from '@console/lib/validation'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api, ApiError } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import type { MessageKey } from '@console/i18n/locales'
import { Button, Drawer, Field, IconButton, InfoTip, Input, Menu, Modal, Select } from '@console/components/ui'
import { CodeField } from '@console/components/editor/CodeField'
import { AlertIcon, BookOpenIcon, CheckIcon, ChevronDownIcon, ConnectorIcon, PlusIcon, RefreshIcon, SendIcon, TrashIcon, WeComIcon, WebhookIcon } from '@console/components/icons'
import type { Connector, ConnectorInput, IMConnectorSettings, IntegrationEndpoint } from '@console/types'
import { DiscardChangesDialog } from '../../components/DiscardChangesDialog'
import { useSpace } from '../../state/space'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { useUnsavedNavigation, WorkPane } from '../shell/Pane'
import { type DirectorySection, ResourceDirectory, ResourceDirectoryLink } from '../../components/ResourceDirectory'
import { integrationKeys } from '../integrations/integrationsModel'
import { WeComDebugDialog } from './WeComDebugDialog'
import '../configuration.css'

type ConnectorKind = ConnectorInput['kind']
type KindChoice = { kind: ConnectorKind; icon: typeof ConnectorIcon; title: MessageKey; usage: MessageKey }
type ConnectionTest = { status: 'testing' | 'verified' | 'connected' } | { status: 'failed'; message: string }

const connectionTestErrors: Partial<Record<string, MessageKey>> = {
  wecom_bot_in_use: 'connector.testInUse',
  wecom_disable_before_test: 'connector.testDisableFirst',
  wecom_session_replaced: 'connector.testSessionReplaced',
  wecom_auth_rejected: 'connector.testAuthRejected',
  wecom_subscription_rejected: 'connector.testSubscriptionRejected',
  wecom_test_unavailable: 'connector.testUnavailable',
}

const connectionTypes: readonly KindChoice[] = [
  { kind: 'wecom', icon: WeComIcon, title: 'connector.kind.bot', usage: 'integrations.connectionBidirectional' },
  { kind: 'wecom_webhook', icon: SendIcon, title: 'connector.kind.webhook', usage: 'integrations.connectionOutboundOnly' },
  { kind: 'custom_webhook', icon: WebhookIcon, title: 'connector.kind.customWebhook', usage: 'integrations.connectionOutboundOnly' },
]

const blankIM = (): IMConnectorSettings => ({ botId: '', allowedChats: [] })
const blank = (): ConnectorInput => ({ category: 'im', kind: 'wecom', name: '', enabled: true, im: blankIM(), secret: '', webhookUrl: '' })

type ConnectorDraft = {
  draft: ConnectorInput
  selectedKind: ConnectorKind | null
  headersText: string
}

function draftOf(current?: Connector, kind?: ConnectorKind): ConnectorDraft {
  return {
    draft: current ? {
      category: current.category,
      kind: current.kind,
      name: current.name,
      enabled: current.enabled,
      im: current.im ? {
        botId: current.im.botId,
        allowedChats: [...current.im.allowedChats],
      } : blankIM(),
      secret: '',
      webhookUrl: '',
    } : { ...blank(), kind: kind ?? 'wecom' },
    selectedKind: current?.kind ?? kind ?? null,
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

function connectionStatus(connector: Connector) {
  return connector.enabled ? connector.status : 'disabled'
}

function connectionFailed(status: ReturnType<typeof connectionStatus>) {
  return status === 'invalid_credentials' || status === 'replaced' || status === 'error'
}

function ConnectionSummary({ connector, control }: { connector: Connector; control?: ReactNode }) {
  const { t } = useI18n()
  const status = connectionStatus(connector)
  const failed = connectionFailed(status)
  const kind = connectionTypes.find((choice) => choice.kind === connector.kind)
  const help = connector.kind === 'wecom' && control && failed ? t(`connector.recovery.${status}`) : undefined
  return <div className="connector-summary">
    <div>
      {kind && <p className="connector-summary-kind">{t(kind.title)}</p>}
      <div className="connector-health" data-status={status} role="status">
        {failed ? <AlertIcon size={16} /> : <span className="connector-status-dot" aria-hidden="true" />}
        <div>
          <strong>{t(`connector.status.${status}`)}</strong>
          {help && <p>{help}</p>}
          {connector.kind !== 'wecom' && failed && connector.lastError && <p>{connector.lastError}</p>}
        </div>
      </div>
    </div>
    {control}
  </div>
}

export function ConnectorsPage({ id, route, sections, endpointRows = [], endpointPending = false, endpointError, onRetryEndpoints, selectedEndpoint, endpointAction, onCreateEndpoint, endpointDetail, connectorDetails }: {
  id?: string; route?: (id?: string) => string; endpointRows?: IntegrationEndpoint[]; selectedEndpoint?: IntegrationEndpoint
  sections?: DirectorySection; endpointAction?: ReactNode; onCreateEndpoint?: () => void
  endpointDetail?: ReactNode; connectorDetails?: (connector: Connector) => ReactNode
  endpointPending?: boolean; endpointError?: unknown; onRetryEndpoints?: () => void
} = {}) {
  const { t, locale, errorText } = useI18n()
  const { connectorId: routeId } = useParams()
  const connectorId = id ?? workspaceRouteID(routeId)
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const initialKind = connectionTypes.find((item) => item.kind === params.get('kind'))?.kind
  const space = useSpace()
  const canManage = space.personal || space.canManage
  const href = route ?? ((ref?: string) => space.href('/connectors' + (ref ? '/' + encodeURIComponent(ref) : '')))
  const [search, setSearch] = useState('')
  const connectors = useQuery({ queryKey: ['connectors', space.homeKey, 'list'], queryFn: () => api.listConnectors(space.homeKey), refetchInterval: 10000 })
  const items = connectors.data?.items ?? []
  const term = search.trim().toLocaleLowerCase(locale)
  const matches = items.filter((connector) => connector.name.toLocaleLowerCase(locale).includes(term))
  const endpointMatches = endpointRows.filter((endpoint) => endpoint.name.toLocaleLowerCase(locale).includes(term))

  const label = t(route ? 'integrations.connections' : 'connector.title')
  const showNew = (kind?: ConnectorKind) => navigate(href('new') + (kind ? '?' + new URLSearchParams({ kind }) : ''))
  const picker = onCreateEndpoint ? <Menu label={t('integrations.newConnection')} panelWidth={256}
    trigger={<Button variant="primary" size="sm" iconLabel={t('integrations.newConnection')} icon={<PlusIcon size={16} />} />}
    items={[
      ...connectionTypes.map(({ kind, title, icon: Icon, usage }) => ({
        label: kind === 'custom_webhook' ? t('connector.kind.customWebhookOutbound') : t(title),
        title: t(usage), icon: <Icon size={15} />, onSelect: () => showNew(kind),
      })),
      { label: t('integrations.newEndpoint'), icon: <WebhookIcon size={15} />, onSelect: onCreateEndpoint },
    ]} /> : <Button variant="primary" size="sm" iconLabel={t('connector.new')}
    icon={<PlusIcon size={16} />} onClick={() => showNew()} />
  const selectedConnector = items.find((item) => item.id === connectorId)
  const directoryError = connectors.error || endpointError
  const retryDirectory = () => {
    if (connectors.isError) void connectors.refetch()
    if (endpointError) onRetryEndpoints?.()
  }
  const checkingEndpoint = !!connectorId && connectorId !== 'new' && !selectedEndpoint && !selectedConnector && (endpointPending || Boolean(endpointError))
  const newConnection = canManage ? picker : null
  const close = () => navigate(href(), { replace: true })
  if (!canManage && connectorId === 'new') return <Navigate to={href()} replace />
  return <><WorkPane directoryIndex detailSelected={false} className={`configuration-page configuration-connectors${sections ? ' integration-page' : ''}`} label={label}
    listHref={href()} open onOpenChange={() => {}}
    head={<h1 className="wb-page-title">{sections ? t('integrations.title') : label}</h1>}
    listAction={sections ? null : newConnection}
    panel={<ResourceDirectory columns={{ name: t('connector.name'), detail: t('connector.kind'), meta: t('drawer.status') }}
      placeholder={t('connector.search')}
      section={sections} controls={sections ? newConnection : null}
      search={search} onSearch={setSearch} pending={connectors.isPending || endpointPending}
      error={directoryError ? errorText(directoryError) : undefined} onRetry={retryDirectory}
      empty={!matches.length && !endpointMatches.length ? t(items.length || endpointRows.length ? 'common.nothingMatches' : 'connector.empty') : undefined}>
      {matches.map((connector) => {
        const kind = connectionTypes.find((item) => item.kind === connector.kind)
        const Icon = kind?.icon ?? ConnectorIcon
        const tone = connectionStatus(connector)
        const status = t(`connector.status.${tone}`)
        return <ResourceDirectoryLink key={connector.id} href={href(connector.id)}
          current={connector.id === connectorId} name={connector.name} icon={<Icon size={16} />}
          detail={t(kind?.title ?? 'connector.kind')} meta={<span className="connector-directory-status" data-status={tone}>
            {connectionFailed(tone) ? <AlertIcon size={13} /> : <span className="connector-status-dot" aria-hidden="true" />}
            <span>{status}</span>
          </span>}
          title={`${connector.name} · ${status}`} />
      })}
      {endpointMatches.map((endpoint) => <ResourceDirectoryLink key={endpoint.id} href={href(endpoint.id)} current={endpoint.id === connectorId}
        name={endpoint.name} icon={<WebhookIcon size={16} />} detail={t('integrations.webhook')} />)}
    </ResourceDirectory>}>{null}</WorkPane>
    {selectedEndpoint ? <Drawer open title={selectedEndpoint.name} onClose={close} headerActions={endpointAction} className="configuration-drawer integration-drawer">
      {endpointDetail}
    </Drawer> : checkingEndpoint ? <Drawer open title={label} onClose={close} className="configuration-drawer integration-drawer">
      <QueryFeedback pending={endpointPending} error={endpointError} onRetry={retryDirectory} />
    </Drawer> : connectorId && !canManage ? <Drawer open title={selectedConnector?.name || label} onClose={close} className="configuration-drawer integration-drawer configuration-connectors">
      <QueryFeedback pending={connectors.isPending} error={directoryError} onRetry={retryDirectory} />
      {selectedConnector ? <div className="automation-content connector-content">
        <ConnectionSummary connector={selectedConnector} />
        {connectorDetails?.(selectedConnector)}
      </div> : connectors.isSuccess ? <p className="wb-pane-empty">{t('error.notFound')}</p> : null}
    </Drawer> : connectorId ? <ConnectorEditor key={`${space.key}:${connectorId}`} connectorId={connectorId} onClose={close}
        initialKind={connectorId === 'new' ? initialKind : undefined} route={href} connectorDetails={connectorDetails} />
    : null}
  </>
}

function ConnectorEditor({ connectorId, onClose, route, connectorDetails, initialKind }: {
  connectorId: string; onClose: () => void; route: (id?: string) => string; connectorDetails?: (connector: Connector) => ReactNode
  initialKind?: ConnectorKind
}) {
  const { t, errorText, fieldText } = useI18n()
  const { homeKey: group } = useSpace()
  const queryClient = useQueryClient()
  const [createdId, setCreatedId] = useState<string>()
  const editingId = connectorId === 'new' ? createdId : connectorId
  const detailKey = ['connectors', group, 'detail', editingId]
  const detail = useQuery({
    queryKey: detailKey,
    // The server currently supports only list reads; separate queries and caches prevent list polling from resetting details.
    queryFn: async () => {
      const result = await api.listConnectors(group)
      const connector = result.items.find((item) => item.id === editingId)
      if (!connector) throw new ApiError(404, { code: 'not_found', message: t('error.notFound') })
      return connector
    },
    enabled: !!editingId,
    refetchInterval: ({ state: { data } }) => data?.kind === 'wecom' && data.enabled &&
      (data.status === 'disconnected' || data.status === 'connecting') ? 1500 : 10000,
  })
  const current = detail.data
  const [editor, setEditor] = useState(() => draftOf(undefined, initialKind))
  const [baseline, setBaseline] = useState(() => JSON.stringify(draftOf(undefined, initialKind)))
  const kindDrafts = useRef(new Map<ConnectorKind, ConnectorDraft>())
  const snapshot = JSON.stringify(editor)
  const dirty = snapshot !== baseline
  const navigation = useUnsavedNavigation(dirty)
  const latestSnapshot = useRef(snapshot)
  latestSnapshot.current = snapshot
  const dirtyRef = useRef(dirty)
  dirtyRef.current = dirty
  const initialized = useRef(false)
  const mounted = useRef(true)
  const [connectionTest, setConnectionTest] = useState<ConnectionTest>()
  const connectionTestRequest = useRef<AbortController | null>(null)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
      connectionTestRequest.current?.abort()
      connectionTestRequest.current = null
    }
  }, [])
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
  }, [current])
  const { draft, selectedKind, headersText } = editor
  const [debugOpen, setDebugOpen] = useState(false)
  const botId = draft.im.botId.trim()
  const needsBotSecret = !current || botId !== current.im?.botId
  const canTestConnection = Boolean(botId && (!needsBotSecret || draft.secret.trim()))
  const testing = connectionTest?.status === 'testing'
  const showTestHint = current?.status !== 'connected' || needsBotSecret || Boolean(draft.secret)
  const clearConnectionTest = () => {
    connectionTestRequest.current?.abort()
    connectionTestRequest.current = null
    setConnectionTest(undefined)
  }
  const testConnection = async () => {
    if (savingRef.current || deletingRef.current || connectionTestRequest.current || !canTestConnection) return
    const request = new AbortController()
    connectionTestRequest.current = request
    setConnectionTest({ status: 'testing' })
    try {
      const result = await api.testWeComConnection(group, editingId, { botId, secret: draft.secret || undefined }, request.signal)
      if (connectionTestRequest.current === request) setConnectionTest(result)
    } catch (err) {
      if (connectionTestRequest.current !== request) return
      const key = err instanceof ApiError ? connectionTestErrors[err.code] : undefined
      const errors = fieldText(err)
      const message = key ? t(key) : errors.botId || errors.secret ||
        (err instanceof ApiError ? errorText(err) : t('connector.testFailed'))
      setConnectionTest({ status: 'failed', message })
    } finally {
      if (connectionTestRequest.current === request) connectionTestRequest.current = null
    }
  }
  const patch = <K extends keyof ConnectorInput>(key: K, value: ConnectorInput[K]) =>
    setEditor((previous) => ({ ...previous, draft: { ...previous.draft, [key]: value } }))
  const patchIM = <K extends keyof IMConnectorSettings>(key: K, value: IMConnectorSettings[K]) =>
    setEditor((previous) => ({ ...previous, draft: { ...previous.draft, im: { ...previous.draft.im, [key]: value } } }))
  const chooseConnection = (kind: ConnectorKind) => {
    if (editingId || savingRef.current || selectedKind === kind) return
    clearConnectionTest()
    if (selectedKind) kindDrafts.current.set(selectedKind, editor)
    const next = kindDrafts.current.get(kind) ?? draftOf(undefined, kind)
    setEditor({ ...next, draft: { ...next.draft, name: draft.name, enabled: draft.enabled } })
    setError('')
    setFields({})
  }
  const visibleKind = current?.kind ?? selectedKind
  const kindOption = connectionTypes.find((item) => item.kind === visibleKind)
  const destinations = useQuery({
    queryKey: ['connectors', group, 'destinations', editingId],
    queryFn: () => api.listConnectorDestinations(group, editingId!),
    enabled: !!editingId && current?.kind === 'wecom',
    refetchInterval: 10000,
  })
  const webhookURL = httpURL(draft.webhookUrl)
  const wecomKey = webhookURL?.searchParams.get('key') ?? ''
  const webhookIssue = draft.webhookUrl.trim() ? visibleKind === 'wecom_webhook'
    ? (!webhookURL || webhookURL.protocol !== 'https:' || webhookURL.host !== 'qyapi.weixin.qq.com' ||
      webhookURL.pathname !== '/cgi-bin/webhook/send' || webhookURL.username || webhookURL.password || webhookURL.hash ||
      [...webhookURL.searchParams].length !== 1 || utf8Length(wecomKey) < 8 || utf8Length(wecomKey) > 256 ? t('validation.wecomWebhook') : undefined)
    : (!webhookURL || webhookURL.protocol !== 'https:' || webhookURL.username || webhookURL.password || /#/.test(draft.webhookUrl) ||
      (webhookURL.port && webhookURL.port !== '443') ? t('validation.webhookURL') : undefined)
    : undefined
  let headerValues: Record<string, string> | undefined
  let headersIssue: string | undefined
  if (visibleKind === 'custom_webhook' && headersText.trim()) {
    try {
      const parsed: unknown = JSON.parse(headersText)
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed) ||
        !Object.values(parsed).every((value) => typeof value === 'string')) throw new Error()
      headerValues = parsed as Record<string, string>
    } catch {
      headersIssue = t('connector.customHeadersError')
    }
  }
  const save = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (savingRef.current || deletingRef.current || connectionTestRequest.current || !visibleKind) return
    const submitted = editor
    const submittedSnapshot = JSON.stringify(submitted)
    const payload = { ...submitted.draft }
    setError('')
    setFields({})
    if (headersIssue && !headersExpanded) { setHeadersExpanded(true); setFields({ headers: headersIssue }) }
    if (!validateFields(event.currentTarget) || headersIssue) return
    if (headerValues) payload.headers = headerValues
    savingRef.current = true
    setSaving(true)
    try {
      press('connector.create')
      const saved = editingId ? await api.updateConnector(group, editingId, payload) : await api.createConnector(group, payload)
      await queryClient.cancelQueries({ queryKey: ['connectors', group, 'detail', saved.connector.id] })
      queryClient.setQueryData(['connectors', group, 'detail', saved.connector.id], saved.connector)
      void queryClient.invalidateQueries({ queryKey: ['connectors', group, 'list'] })
      if (!mounted.current) return
      clearConnectionTest()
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
          navigation.afterSave(route(saved.connector.id), { replace: true })
        }
      }
    } catch (err) {
      if (mounted.current) {
        const nextFields = fieldText(err)
        setFields(nextFields)
        setError(errorText(err))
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
    if (!deleteTarget || deletingRef.current || savingRef.current || connectionTestRequest.current) return
    const target = deleteTarget
    deletingRef.current = true
    setDeleting(true)
    setDeleteError('')
    press('connector.delete')
    try {
      await api.deleteConnector(group, target.id)
      void queryClient.invalidateQueries({ queryKey: ['connectors', group, 'list'] })
      void queryClient.invalidateQueries({ queryKey: integrationKeys.index(group) })
      void queryClient.invalidateQueries({ queryKey: ['outbound-channels', group] })
      if (mounted.current) navigation.afterSave(route())
    } catch (err) {
      if (mounted.current) setDeleteError(errorText(err))
    } finally {
      deletingRef.current = false
      if (mounted.current) setDeleting(false)
    }
  }

  const actions = <>
    {dirty ? <span className="configuration-dirty connector-dirty" title={t('agents.unsaved')} role="status">
      <span className="wb-visually-hidden">{t('agents.unsaved')}</span>
    </span> : null}
    {current && <Menu label={t('workbench.moreActions')}
      items={[{ label: t('common.delete'), tone: 'danger', icon: <TrashIcon size={15} />, disabled: saving || deleting || testing,
        onSelect: () => { setDeleteTarget(current); setDeleteError('') } }]} />}
  </>
  const enableConnection = <label className="automation-check connector-enable">
    <input type="checkbox" form="connector-settings" checked={draft.enabled} onChange={(e) => patch('enabled', e.target.checked)} />
    {t(draft.kind === 'wecom' ? 'connector.enabled' : 'connector.webhookEnabled')}
  </label>
  const groupChats = [...new Set([
    ...(destinations.data?.items ?? []).filter((destination) => destination.chatType === 'group').map((destination) => destination.chatId),
    ...draft.im.allowedChats,
  ])]

  return <>
    <Drawer open title={current?.name || t(editingId ? 'connector.title' : 'connector.new')} onClose={onClose}
      className="configuration-drawer integration-drawer configuration-connectors" headerActions={actions} closeDisabled={saving || deleting || testing}
      footer={(!editingId || current) && <Button type="submit" form="connector-settings" variant="primary" size="sm"
        loading={saving} disabled={deleting || testing || !visibleKind}>{t('common.save')}</Button>}>
    <QueryFeedback pending={!!editingId && detail.isPending} error={detail.error} onRetry={() => void detail.refetch()} />
    {(!editingId || current) && <div className="automation-content connector-content">
        {current && <>
          <ConnectionSummary connector={current} control={enableConnection} />
          {connectorDetails?.(current)}
        </>}
        <form id="connector-settings" className="automation-form" noValidate onSubmit={save}>
          {!current && !initialKind && <section className="connector-section" aria-labelledby="connector-type-heading">
            <h2 id="connector-type-heading" className="connector-section-title">{t('connector.kind')}</h2>
            <div className="connector-type-grid" role="group" aria-label={t('connector.kind')}>
              {connectionTypes.map((option) => {
                const Icon = option.icon
                const selected = visibleKind === option.kind
                return <button key={option.kind} className={`connector-choice${selected ? ' connector-choice-selected' : ''}`}
                  type="button" disabled={saving} aria-label={t(option.title)} aria-pressed={selected} onClick={() => chooseConnection(option.kind)}>
                  <span className="connector-choice-icon"><Icon size={18} /></span>
                  {selected && <span className="connector-choice-check"><CheckIcon size={12} /></span>}
                  <span className="connector-choice-title">{t(option.title)}<small>{t(option.usage)}</small></span>
                </button>
              })}
            </div>
          </section>}
          {visibleKind && <section id="connector-configuration" className="connector-section connector-config" aria-labelledby="connector-config-heading">
            <div className="heading-with-info">
              <h2 id="connector-config-heading" className="connector-section-title">{t('connector.configuration')}</h2>
              {draft.kind === 'wecom' && <InfoTip label={t('connector.kind.bot')}>{
                [t('integrations.wecomSettingsHelp'), t('integrations.triggerIdentity'), t('externalTools.triggerNotice')].join(' ')
              }</InfoTip>}
              {draft.kind === 'wecom' && <a className="connector-guide" aria-label={t('connector.wecomDocs')} title={t('connector.wecomDocs')}
                href="https://developer.work.weixin.qq.com/document/path/101463" target="_blank" rel="noopener noreferrer"><BookOpenIcon size={16} /></a>}
            </div>
            {!current && initialKind && <Field label={t('connector.kind')} help={kindOption && t(kindOption.usage)}>
              <Select value={visibleKind} disabled={saving} onChange={(event) => chooseConnection(event.target.value as ConnectorKind)}>
                {connectionTypes.map((option) => <option key={option.kind} value={option.kind}>{t(option.title)}</option>)}
              </Select>
            </Field>}
            <Field label={t('connector.name')} htmlFor="connector-name" error={fields.name} validation={utf8Length(draft.name.trim()) > 120 ? t('validation.maxBytes', { count: 120 }) : undefined}>
              <Input id="connector-name" required maxLength={120} value={draft.name}
                onChange={(e) => patch('name', e.target.value)} placeholder={t('connector.namePlaceholder')} />
            </Field>
          {draft.kind === 'wecom' ? <>
            <div className="connector-core-row">
              <Field label={t('connector.botId')} htmlFor="connector-bot-id" error={fields.botId}>
                <Input id="connector-bot-id" required value={draft.im.botId} autoComplete="off"
                  onChange={(event) => { clearConnectionTest(); patchIM('botId', event.target.value) }} />
              </Field>
              <Field label={t('connector.secret')} htmlFor="connector-secret" error={fields.secret}
                hint={current ? t(needsBotSecret ? 'connector.secretForNewBot' : 'connector.secretSaved') : undefined}>
                <Input id="connector-secret" type="password" required={needsBotSecret} value={draft.secret}
                  placeholder={current ? t('connector.secretReplace') : undefined}
                  onChange={(event) => { clearConnectionTest(); patch('secret', event.target.value) }} autoComplete="new-password" />
              </Field>
            </div>
            <div className="connector-test">
              <Button type="button" size="sm" loading={testing}
                disabled={saving || deleting || !canTestConnection}
                aria-describedby={showTestHint ? 'connector-test-hint' : undefined} onClick={() => void testConnection()}>
                {t(testing ? 'connector.testing' : 'connector.test')}
              </Button>
              {current && <Button type="button" size="sm" onClick={() => setDebugOpen(true)}>{t('connector.debug.title')}</Button>}
              <div role="status">
                {(connectionTest?.status === 'verified' || connectionTest?.status === 'connected') &&
                  <p className="connector-test-result"><CheckIcon size={14} />{t(connectionTest.status === 'verified' ? 'connector.testVerified' : 'connector.testConnected')}</p>}
              </div>
              {connectionTest?.status === 'failed' &&
                <p className="connector-test-result connector-test-error" role="alert"><AlertIcon size={14} />{connectionTest.message}</p>}
              {showTestHint && <p id="connector-test-hint" className="automation-hint connector-test-hint">{t('connector.testSingleSession')}</p>}
            </div>
          </> : draft.kind === 'wecom_webhook' ? <>
            <Field label={t('connector.webhookUrl')} htmlFor="connector-webhook-url" error={fields.webhookUrl} validation={webhookIssue} help={current ? t('connector.webhookKeep') : undefined}>
              <Input id="connector-webhook-url" type="password" required={!current} value={draft.webhookUrl} onChange={(e) => patch('webhookUrl', e.target.value)}
                autoComplete="new-password" placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…" /></Field>
            <a className="automation-link" href="https://open.work.weixin.qq.com/help2/pc/14931" target="_blank" rel="noopener noreferrer">{t('connector.webhookDocs')}</a>
          </> : <>
            <Field label={t('connector.customUrl')} htmlFor="connector-custom-url" error={fields.webhookUrl} validation={webhookIssue} help={current ? t('connector.customUrlKeep') : t('connector.customUrlHint')}>
              <Input id="connector-custom-url" type="password" required={!current} maxLength={2048} value={draft.webhookUrl}
                onChange={(e) => patch('webhookUrl', e.target.value)} autoComplete="new-password" placeholder="https://hooks.example.com/facetivo" /></Field>
            <details className="configuration-disclosure connector-headers" open={headersExpanded}
              onToggle={(event) => setHeadersExpanded(event.currentTarget.open)}>
              <summary className="configuration-summary"><span>{t('connector.customHeaders')}</span><ChevronDownIcon size={14} /></summary>
              {headersExpanded ? <Field label={t('connector.customHeaders')} hideLabel htmlFor="connector-custom-headers"
                error={fields.headers} validation={headersIssue} help={current ? t('connector.customHeadersKeep') : undefined}>
                <CodeField id="connector-custom-headers" label={t('connector.customHeaders')} language="json" height="7.5rem"
                  value={headersText} readOnly={saving}
                  onChange={(value) => {
                    setEditor((previous) => ({ ...previous, headersText: value }))
                    if (fields.headers) setFields((previous) => ({ ...previous, headers: '' }))
                  }}
                  placeholder='{"Authorization":"Bearer …"}' />
              </Field> : null}
            </details>
          </>}
          </section>}
          {!!current && draft.kind === 'wecom' && <section className="connector-section connector-chat-access" aria-labelledby="connector-chat-access-heading">
            <div className="heading-with-info">
              <h2 id="connector-chat-access-heading" className="connector-section-title">{t('connector.approvedGroups')}</h2>
              <InfoTip label={t('connector.approvedGroups')}>{t('connector.groupHint')}</InfoTip>
              <IconButton type="button" label={t('connector.refreshGroups')} disabled={destinations.isFetching}
                onClick={() => void destinations.refetch()}><RefreshIcon size={14} /></IconButton>
            </div>
            <QueryFeedback pending={destinations.isPending} error={destinations.error} onRetry={() => void destinations.refetch()} />
            {groupChats.length > 0 ? <div className="connector-chat-list">
              {groupChats.map((chatId) => <label key={chatId} className="automation-check" title={chatId}>
                <input type="checkbox" checked={draft.im.allowedChats.includes(chatId)} onChange={(event) => patchIM('allowedChats', event.target.checked
                  ? [...draft.im.allowedChats, chatId]
                  : draft.im.allowedChats.filter((id) => id !== chatId))} /><span>{chatId}</span>
              </label>)}
            </div> : destinations.isSuccess && <p className="automation-hint">{t('connector.noGroups')}</p>}
            {fields.allowedChats && <p className="field-error" role="alert">{fields.allowedChats}</p>}
          </section>}
          {!current && visibleKind && enableConnection}
          {error && <p className="automation-error" role="alert">{error}</p>}
        </form>
      </div>}
    </Drawer>
    {debugOpen && current?.kind === 'wecom' && <WeComDebugDialog group={group} connector={current} onClose={() => setDebugOpen(false)} />}
    <DiscardChangesDialog {...navigation.discardPrompt} />
    <Modal open={!!deleteTarget} onClose={closeDelete} title={t('common.delete')} size="sm" busy={deleting}
      footer={<>
        <Button type="button" disabled={deleting} onClick={closeDelete}>{t('common.cancel')}</Button>
        <Button type="button" variant="danger" loading={deleting} onClick={() => void remove()}>{t('common.delete')}</Button>
      </>}>
      <p>{t(deleteTarget?.kind === 'wecom' ? 'connector.deleteBotConfirm' : 'connector.deleteConfirm')}</p>
      <p className="ag-modal-name">{deleteTarget?.name}</p>
      {deleteError && <p className="automation-error" role="alert">{deleteError}</p>}
    </Modal>
  </>
}
