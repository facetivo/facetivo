import { useId, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Navigate, useNavigate, useParams } from 'react-router-dom'
import { Button, Drawer, IconButton, InfoTip, Modal } from '@console/components/ui'
import { CodeIcon, ConnectorIcon, PlusIcon, RefreshIcon, SearchIcon, TrashIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { validateFields } from '@console/lib/validation'
import type { ExternalToolConnection, ExternalToolOperation } from '@console/types'
import { ResourceDirectory, ResourceDirectoryLink } from '../../components/ResourceDirectory'
import { DiscardChangesDialog } from '../../components/DiscardChangesDialog'
import { workspaceRouteID } from '../../routing/workspaceUrl'
import { useSpace } from '../../state/space'
import { PanelSearch, useUnsavedNavigation, WorkPane } from '../shell/Pane'
import { externalToolKeys, externalToolsPath } from './externalToolsModel'
import { externalToolInput, OAuthCallbackURL, ToolConnectionFields } from './ToolConnectionFields'
import { AuthorizationPopupBlocked, requestExternalAuthorization } from './externalAuthorization'
import '../configuration.css'
import './tool-connections.css'

function protocolName(kind: ExternalToolConnection['kind']) {
  return kind === 'mcp' ? 'MCP' : 'OpenAPI'
}

export default function ExternalToolsPage() {
  const { t, errorText, locale } = useI18n()
  const { homeKey, personal, canManage } = useSpace()
  const { id: ref } = useParams()
  const id = workspaceRouteID(ref)
  const navigate = useNavigate()
  const href = (connection?: string) => externalToolsPath(homeKey, connection)
  const manageable = personal || canManage
  const connections = useQuery({ queryKey: externalToolKeys.connections(homeKey), queryFn: () => api.externalToolConnections(homeKey), enabled: manageable })
  const catalog = useQuery({ queryKey: externalToolKeys.catalog(homeKey), queryFn: () => api.externalToolCatalog(homeKey), enabled: !manageable })
  const [search, setSearch] = useState('')
  const label = t('externalTools.title')
  const term = search.trim().toLocaleLowerCase(locale)
  const items = manageable ? connections.data?.items ?? [] : []
  const visible = items.filter((item) => [item.name, protocolName(item.kind)].some((value) => value.toLocaleLowerCase(locale).includes(term)))
  const connection = items.find((item) => item.id === id)
  const creating = id === 'new' && manageable
  const close = () => navigate(href(), { replace: true })
  const available = (catalog.data?.items ?? []).filter((item) => [item.name, item.connectionName].some((value) =>
    value.toLocaleLowerCase(locale).includes(term)))
  const directory = manageable ? connections : catalog
  const actions = manageable ? <Button type="button" size="sm" variant="primary" iconLabel={t('externalTools.new')}
    icon={<PlusIcon size={16} />} onClick={() => navigate(href('new'))} /> : undefined

  if (id === 'new' && !manageable) return <Navigate to={href()} replace />

  return <>
    <WorkPane directoryIndex detailSelected={false} className="configuration-page external-tools-page" label={label}
      listHref={href()} open onOpenChange={() => {}} head={<h1 className="wb-page-title">{label}</h1>}
      panel={<ResourceDirectory search={search} onSearch={setSearch} placeholder={t(manageable ? 'externalTools.search' : 'externalTools.searchOperations')}
        controls={actions} columns={manageable ? { name: t('externalTools.name'), detail: t('externalTools.protocol') } : undefined}
        pending={directory.isPending} error={directory.isError ? errorText(directory.error) : undefined}
        onRetry={() => void directory.refetch()} empty={(manageable ? visible : available).length ? undefined :
          t(term ? 'common.nothingMatches' : manageable ? 'externalTools.empty' : 'externalTools.agentEmpty')}>
        {visible.map((item) => <ResourceDirectoryLink key={item.id} href={href(item.id)} current={id === item.id}
          name={item.name} icon={item.kind === 'mcp' ? <ConnectorIcon size={16} /> : <CodeIcon size={16} />} detail={protocolName(item.kind)} />)}
        {!manageable ? <ul className="external-tool-operation-list external-tool-member-list">
          {available.map((item) => <li className="external-tool-operation external-tool-member-row" key={item.toolName}>
            <ConnectorIcon size={15} aria-hidden="true" /><div className="external-tool-member-name" title={item.name}>{item.name}</div>
            <span className="external-tool-operation-tag" title={item.connectionName}>{item.connectionName}</span>
            {item.interactiveOnly || item.description ? <InfoTip label={item.name}>{[item.description,
              item.interactiveOnly ? t('externalTools.interactiveOnly') : undefined].filter(Boolean).join('\n\n')}</InfoTip> : null}
          </li>)}
        </ul> : null}
      </ResourceDirectory>}>{null}</WorkPane>
    {creating || connection ? <ToolConnectionDrawer key={id} connection={connection} editable={manageable}
      onClose={close} onCreated={(created) => navigate(href(created.id), { replace: true })} /> : id ? <Drawer open title={label} className="configuration-drawer" onClose={close}>
      {manageable && connections.isPending ? <p className="field-hint" role="status">{t('workbench.resourcesWait')}</p> :
        manageable && connections.isError ? <div className="external-tool-error" role="alert">
          <p>{errorText(connections.error)}</p>
          <Button size="sm" loading={connections.isFetching} onClick={() => void connections.refetch()}>{t('common.retry')}</Button>
        </div> : <p role="alert">{t('error.notFound')}</p>}
    </Drawer> : null}
  </>
}

function ToolConnectionDrawer({ connection, editable, onClose, onCreated }: {
  connection?: ExternalToolConnection
  editable: boolean
  onClose: () => void
  onCreated: (created: ExternalToolConnection) => void
}) {
  const { homeKey } = useSpace()
  const { t, errorText, fieldText } = useI18n()
  const cache = useQueryClient()
  const [saved, setSaved] = useState(connection)
  const [input, setInput] = useState(() => externalToolInput(connection))
  const [editing, setEditing] = useState(!connection)
  const [changes, setChanges] = useState<Record<string, boolean>>({})
  const [activity, setActivity] = useState<'save' | 'discover' | 'delete' | 'publish' | 'authorize'>()
  const [failure, setFailure] = useState<{ action: NonNullable<typeof activity>; message: string }>()
  const [fields, setFields] = useState<Record<string, string>>({})
  const [showDelete, setShowDelete] = useState(false)
  const [conflict, setConflict] = useState(false)
  const lock = useRef(false)
  const nameRef = useRef<HTMLInputElement>(null)
  const formId = useId()
  const settingsDirty = editing && JSON.stringify(input) !== JSON.stringify(externalToolInput(saved))
  const changed = Object.keys(changes).length !== 0
  const busy = Boolean(activity)
  const identities = useQuery({ queryKey: externalToolKeys.identities(homeKey), queryFn: () => api.externalToolIdentities(homeKey),
    enabled: editable && editing })
  const navigation = useUnsavedNavigation((settingsDirty || changed) && !busy)
  const operations = saved?.operations ?? []
  const publishList = () => operations.filter((op) => op.supported !== false && (changes[op.id] ?? op.enabled)).map((op) => op.id)

  const adopt = (updated: ExternalToolConnection) => {
    setSaved(updated)
    setInput(externalToolInput(updated))
    setChanges({})
    setConflict(false)
    cache.setQueryData<{ items: ExternalToolConnection[] }>(externalToolKeys.connections(homeKey), (current) => {
      const items = current?.items ?? []
      return { items: items.some((item) => item.id === updated.id) ? items.map((item) => item.id === updated.id ? updated : item) : [...items, updated] }
    })
    void cache.invalidateQueries({ queryKey: externalToolKeys.catalog(homeKey) })
  }
  const perform = async (kind: NonNullable<typeof activity>, task: () => Promise<void>) => {
    if (lock.current) return
    lock.current = true
    setActivity(kind)
    setFailure(undefined)
    setFields({})
    try { await task() }
    catch (problem) {
      const issues = fieldText(problem)
      if (kind === 'save') setFields(issues)
      if (typeof problem === 'object' && problem !== null && 'status' in problem && problem.status === 409) setConflict(true)
      setFailure({ action: kind, message: problem instanceof AuthorizationPopupBlocked ? t('externalTools.popupBlocked') : errorText(problem) })
    } finally {
      lock.current = false
      setActivity(undefined)
    }
  }
  const save = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!validateFields(event.currentTarget)) return
    void perform('save', async () => {
      const { connection: updated } = await api.saveExternalToolConnection(homeKey, {
        ...input, name: input.name.trim(), endpoint: input.endpoint.trim(), spec: input.spec?.trim() || undefined,
      }, saved?.id)
      adopt(updated)
      setEditing(false)
      if (!saved) onCreated(updated)
    })
  }
  const discover = () => {
    if (!saved) return
    void perform('discover', async () => adopt((await api.discoverExternalTools(homeKey, saved.id, saved.version)).connection))
  }
  const publish = () => {
    if (!saved) return
    void perform('publish', async () => adopt((await api.publishExternalTools(homeKey, saved.id, saved.version, publishList())).connection))
  }
  const remove = () => {
    if (!saved) return
    void perform('delete', async () => {
      await api.deleteExternalToolConnection(homeKey, saved.id, saved.version)
      cache.setQueryData<{ items: ExternalToolConnection[] }>(externalToolKeys.connections(homeKey), (current) => ({
        items: (current?.items ?? []).filter((item) => item.id !== saved.id),
      }))
      void cache.invalidateQueries({ queryKey: externalToolKeys.catalog(homeKey) })
      setShowDelete(false)
      onClose()
    })
  }
  const authorize = () => {
    if (!saved) return
    if (!editable) return
    void perform('authorize', async () => {
      await requestExternalAuthorization(() => api.startExternalToolConnectionAuthorization(homeKey, saved.id, saved.version))
      void cache.invalidateQueries({ queryKey: externalToolKeys.authorizations })
    })
  }
  const reload = () => {
    void perform('save', async () => {
      const { items } = await api.externalToolConnections(homeKey)
      const updated = items.find((item) => item.id === saved?.id)
      if (updated) adopt(updated)
      else onClose()
    })
  }
  const toggle = (operation: ExternalToolOperation) => setChanges((current) => {
    const next = { ...current }
    if (Object.hasOwn(next, operation.id)) delete next[operation.id]
    else next[operation.id] = !operation.enabled
    return next
  })

  return <>
    <Drawer open title={saved?.name ?? t('externalTools.new')} className="configuration-drawer external-tool-drawer" busy={busy} onClose={onClose}
      initialFocusRef={saved ? undefined : nameRef}
      headerActions={saved && editable && !editing ? <IconButton label={t('externalTools.delete')} onClick={() => setShowDelete(true)} disabled={busy}>
        <TrashIcon size={15} />
      </IconButton> : undefined}
      footer={editing ? <>
        <Button type="button" variant="ghost" disabled={busy} onClick={() => {
          if (!saved) onClose()
          else { setInput(externalToolInput(saved)); setEditing(false); setFields({}); setFailure(undefined); setConflict(false) }
        }}>{t('common.cancel')}</Button>
        <Button type="submit" form={formId} variant="primary" loading={activity === 'save'} disabled={busy || conflict || !settingsDirty}>{t('common.save')}</Button>
      </> : saved && editable ? <Button type="button" variant="primary" onClick={publish}
        loading={activity === 'publish'} disabled={!changed || busy || conflict}>{t('externalTools.publish')}</Button> : undefined}>
      {failure && failure.action !== 'discover' ? <div className="external-tool-error" role="alert"><p>{failure.message}</p>
        {conflict ? <Button type="button" size="sm" onClick={reload} disabled={busy}>{t('docs.reload')}</Button> : null}
      </div> : null}
      {editing ? <form id={formId} noValidate onSubmit={save} className="external-tool-fields dialog-stack">
        <ToolConnectionFields value={input} change={setInput} saved={saved} errors={fields} identities={identities.data?.items ?? []} oauthAvailable={identities.data?.oauthAvailable}
          loadingIdentities={identities.isFetching && input.auth.mode === 'workload'} callbackBase={identities.data?.oauthCallbackBaseUrl} nameRef={nameRef} />
        {identities.isError && input.auth.mode === 'workload' ? <div role="alert" className="external-tool-error">{errorText(identities.error)}
          <Button size="sm" onClick={() => void identities.refetch()}>{t('common.retry')}</Button></div> : null}
      </form> : saved ? <>
        <section className="external-tool-summary" aria-label={t('externalTools.connectionSettings')}>
          <div><div className="external-tool-summary-type">{protocolName(saved.kind)} · {t(`externalTools.${saved.auth.mode}`)}</div>
            <div className="external-tool-summary-url" title={saved.endpoint}>{saved.endpoint}</div></div>
          {editable ? <Button type="button" size="sm" disabled={busy || changed} onClick={() => { setFailure(undefined); setFields({}); setEditing(true) }}>
            {t('common.edit')}
          </Button> : null}
        </section>
        {saved.callbackUrl ? <div className="external-tool-callback"><OAuthCallbackURL value={saved.callbackUrl} /></div> : null}
        <OperationList operations={operations} changes={changes} toggle={toggle} editable={editable}
          blocked={busy || changed || conflict} oauth={saved.auth.mode === 'oauth'} authorize={authorize}
          discover={saved.kind === 'mcp' ? discover : undefined} activity={activity}
          discoveryError={failure?.action === 'discover' ? failure.message : undefined} reload={conflict ? reload : undefined} />
      </> : null}
    </Drawer>
    <DiscardChangesDialog {...navigation.discardPrompt} />
    {showDelete && saved ? <Modal open title={t('externalTools.delete')} description={t('externalTools.deleteConfirm', { name: saved.name })}
      busy={busy} onClose={() => setShowDelete(false)} footer={<>
        <Button type="button" variant="ghost" disabled={busy} onClick={() => setShowDelete(false)}>{t('common.cancel')}</Button>
        <Button type="button" variant="danger" loading={activity === 'delete'} onClick={remove}>{t('common.delete')}</Button>
      </>} /> : null}
  </>
}

function OperationList({ operations, changes, toggle, editable, blocked, oauth, authorize, discover, activity, discoveryError, reload }: {
  operations: ExternalToolOperation[]
  changes: Record<string, boolean>
  toggle: (operation: ExternalToolOperation) => void
  editable: boolean
  blocked: boolean
  oauth: boolean
  authorize: () => void
  discover?: () => void
  activity?: string
  discoveryError?: string
  reload?: () => void
}) {
  const { t, locale } = useI18n()
  const [search, setSearch] = useState('')
  const term = search.trim().toLocaleLowerCase(locale)
  const visible = operations.filter((item) => [item.name, item.description, item.path, item.method].some((value) => value?.toLocaleLowerCase(locale).includes(term)))
  return <section className="external-tool-operations">
    <div className="external-tool-section-head">
      <h3>{t('externalTools.operations')}</h3>
      <div className="external-tool-actions">
        {editable && oauth ? <Button type="button" size="sm" onClick={authorize} disabled={blocked}
          loading={activity === 'authorize'}>{t('externalTools.authorizeConnection')}</Button> : null}
        {editable && discover ? <Button type="button" size="sm" onClick={discover} icon={<RefreshIcon size={14} />}
          loading={activity === 'discover'} disabled={blocked}>
          {t(discoveryError && !reload ? 'externalTools.retryDiscovery' : operations.length ? 'externalTools.rediscover' : 'externalTools.discover')}
        </Button> : null}
      </div>
    </div>
    {discoveryError ? <div className="external-tool-error" role="alert"><p>{discoveryError}</p>
      {reload ? <Button type="button" size="sm" onClick={reload}>{t('docs.reload')}</Button> : null}
    </div> : null}
    {operations.length ? <PanelSearch value={search} onChange={setSearch} placeholder={t('externalTools.searchOperations')} icon={<SearchIcon size={15} />} /> : null}
    {visible.length ? <ul className="external-tool-operation-list">
      {visible.map((item) => <li key={item.id} className="external-tool-operation">
        <label title={item.method && item.path ? `${item.method} ${item.path}` : item.name}>
          <input type="checkbox" checked={changes[item.id] ?? item.enabled} disabled={Boolean(activity) || !editable || item.supported === false}
            onChange={() => toggle(item)} />
          {item.method ? <code>{item.method}</code> : null}
          <span>{item.name}</span>
        </label>
        {item.interactiveOnly && <span className="external-tool-operation-tag" title={t('externalTools.interactiveOnly')}>{t('externalTools.interactiveOnly')}</span>}
        {item.supported === false ? <InfoTip label={t('externalTools.unsupported')}>{t('externalTools.unsupported')}</InfoTip> : item.description ?
          <InfoTip label={item.name}>{item.description}</InfoTip> : null}
      </li>)}
    </ul> : operations.length || !discoveryError ? <p className="field-hint">{t(operations.length ? 'common.nothingMatches' : discover ? 'externalTools.operationsEmpty' : 'externalTools.noImportedOperations')}</p> : null}
  </section>
}
