import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Field, IconButton, Modal, Select, Spinner, Textarea } from '@console/components/ui'
import { ChevronDownIcon, PencilIcon, PlayIcon } from '@console/components/icons'
import { CodeField } from '@console/components/editor/CodeField'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import type { ChannelBinding, ChannelRun, Connector, IntegrationEndpoint } from '@console/types'
import { spaceHref, useSpace } from '../../state/space'
import { ConfigurationDrawer } from '../../components/ConfigurationDrawer'
import type { BindingTarget } from './BindingEditor'
import { deliveryState, integrationKeys, integrationPath, runState, triggerConnectionState, wecomChatFilter, wecomReplyLabels, wecomReplyMode } from './integrationsModel'

function Readout({ label, children }: { label: string; children: React.ReactNode }) {
  return <div className="integration-fact"><dt>{label}</dt><dd>{children}</dd></div>
}

function Data({ label, value }: { label: string; value: string }) {
  return <section className="integration-inspector-section"><h3>{label}</h3><p className="integration-run-text">{value}</p></section>
}

export function ChannelInspector({ owner, ownerHref, binding, connectors, endpoints, onClose, onEdit, onTest, onDelete }: {
  owner: BindingTarget; ownerHref?: string; binding: ChannelBinding; connectors: Connector[]; endpoints: IntegrationEndpoint[]
  onClose: () => void; onEdit: () => void; onTest: () => void; onDelete: () => Promise<void>
}) {
  const space = useSpace()
  const group = space.homeKey
  const canManage = space.personal || space.canManage
  const { t, locale, errorText } = useI18n()
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const direction = binding.kind === 'send' ? 'out' : binding.kind === 'wecom' && binding.outboundEnabled ? 'both' : 'in'
  const connection = [...connectors, ...endpoints].find((item) => item.id === binding.connectionId)
  const connectionState = triggerConnectionState(binding, connectors.find((item) => item.id === binding.connectionId))
  const chatFilter = binding.kind === 'wecom' ? wecomChatFilter(binding.condition) : undefined
  const testBlocked = connectionState === 'integrations.connectionMissing' || chatFilter === 'integrations.invalidChatType'
  const schedule = binding.schedule
  const agentTrigger = binding.ownerType === 'agent'
  return <>
    <ConfigurationDrawer title={binding.name} onClose={onClose} footer={canManage && <>
      <Button size="sm" variant="danger" onClick={() => setConfirm(true)}>{t('integrations.deleteTrigger')}</Button>
      <div className="dialog-actions">
        {agentTrigger && <IconButton label={t('integrations.editBinding')} onClick={onEdit}><PencilIcon size={16} /></IconButton>}
        {agentTrigger && binding.kind !== 'send' && <Button size="sm" variant="primary" icon={<PlayIcon size={15} />}
          disabled={testBlocked} title={testBlocked ? t(chatFilter === 'integrations.invalidChatType' ? chatFilter : 'integrations.inboundConnectionUnavailable') : undefined}
          onClick={onTest}>{t('integrations.test')}</Button>}
      </div>
    </>}>
      <dl className="integration-facts">
        <Readout label={t('integrations.target')}>{ownerHref ? <Link to={ownerHref}>{owner.name}</Link> : owner.name}</Readout>
        <Readout label={t('integrations.kind')}>{t(`integrations.${binding.kind}`)}</Readout>
        <Readout label={t('integrations.direction')}>{t(`integrations.${direction}`)}</Readout>
        {binding.kind === 'wecom' && <Readout label={t('integrations.replyMode')}>{t(wecomReplyLabels[wecomReplyMode(binding)])}</Readout>}
        <Readout label={t('drawer.status')}>{t(connectionState)}</Readout>
        {(binding.kind === 'wecom' || binding.kind === 'webhook') && !binding.connectionId &&
          <Readout label={t('integrations.connection')}>{t('integrations.inboundConnectionUnavailable')}</Readout>}
        {connection && <Readout label={t('integrations.connection')}><Link to={integrationPath(group, 'connections', connection.id)}>{connection.name}</Link></Readout>}
        {agentTrigger && <Readout label={t('integrations.context')}>{t(binding.kind === 'wecom'
          ? binding.context === 'external' ? 'integrations.wecomContinue' : 'integrations.wecomFresh' : 'integrations.fresh')}</Readout>}
        {!agentTrigger && <Readout label={t('integrations.context')}>{t('integrations.agentRequired')}</Readout>}
        {schedule && <>
          <Readout label={t('integrations.frequency')}>{schedule.mode === 'once' ? t('integrations.once') : schedule.cron}</Readout>
          <Readout label={t('integrations.timezone')}>{schedule.timezone}</Readout>
          {binding.nextRuns?.length ? <Readout label={t('integrations.nextRuns')}>{binding.nextRuns.map((value) =>
            new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short', timeZone: schedule.timezone }).format(new Date(value))).join(' · ')}</Readout> : null}
        </>}
        {chatFilter ? <Readout label={t('integrations.testChatType')}>{t(chatFilter)}</Readout> :
          binding.condition && <Readout label={t('integrations.filter')}>{binding.condition.field} = {JSON.stringify(binding.condition.equals)}</Readout>}
      </dl>
      {binding.input && <Data label={t('integrations.input')} value={binding.input} />}
      {binding.instructions && <Data label={t('integrations.instructions')} value={binding.instructions} />}
      {binding.outboundInstructions && (binding.kind === 'send' || (binding.kind === 'wecom' && wecomReplyMode(binding) === 'tool')) &&
        <Data label={t(binding.kind === 'wecom' ? 'integrations.replyInstructions' : 'integrations.sendInstructions')} value={binding.outboundInstructions} />}
    </ConfigurationDrawer>
    <Modal open={confirm} size="sm" title={t('integrations.deleteTrigger')} description={t('integrations.deleteTriggerConfirm', { name: binding.name })}
      busy={busy} onClose={() => setConfirm(false)} footer={<>
      <Button variant="ghost" onClick={() => setConfirm(false)}>{t('common.cancel')}</Button>
        <Button variant="danger" loading={busy} onClick={async () => {
          setBusy(true)
          try { await onDelete() } catch (err) { setError(errorText(err)); setBusy(false) }
        }}>{t('integrations.deleteTrigger')}</Button>
      </>}>{error && <p role="alert" className="field-error">{error}</p>}</Modal>
  </>
}

function schemaExample(schema: unknown): unknown {
  if (!schema || typeof schema !== 'object' || Array.isArray(schema)) return null
  const item = schema as Record<string, unknown>
  if (Array.isArray(item.enum) && item.enum.length) return item.enum[0]
  if (item.type === 'object') {
    const properties = (item.properties ?? {}) as Record<string, unknown>
    return Object.fromEntries(Object.entries(properties).map(([name, value]) => [name, schemaExample(value)]))
  }
  if (item.type === 'string') return 'sample'
  if (item.type === 'number' || item.type === 'integer') return 0
  if (item.type === 'boolean') return false
  if (item.type === 'array') return []
  return null
}

export function TestChannelDialog({ binding, onClose, onRun }: { binding: ChannelBinding; onClose: () => void; onRun: (run: ChannelRun) => void }) {
  const { homeKey: group } = useSpace()
  const { t, errorText } = useI18n()
  const [payload, setPayload] = useState(() => JSON.stringify(schemaExample(binding.schema) ?? {}, null, 2))
  const [text, setText] = useState('')
  const [chatType, setChatType] = useState('single')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  return <Modal size={binding.kind === 'webhook' ? 'lg' : 'sm'} open title={t('integrations.test')} onClose={onClose} busy={busy} footer={<>
    <Button variant="ghost" disabled={busy} onClick={onClose}>{t('common.cancel')}</Button>
    <Button type="submit" form="integration-test" variant="primary" loading={busy}>{t('integrations.trigger')}</Button>
  </>}>
    <form id="integration-test" className="dialog-stack" onSubmit={async (event) => {
      event.preventDefault()
      setBusy(true)
      setError('')
      try {
        if (binding.kind === 'schedule') { onRun((await api.testChannel(group, binding.id)).run); return }
        if (binding.kind === 'wecom') { onRun((await api.testChannel(group, binding.id, { text, chatType })).run); return }
        let value: unknown
        try { value = JSON.parse(payload) } catch { setError(t('integrations.invalidJSON')); return }
        if (!value || typeof value !== 'object' || Array.isArray(value)) { setError(t('integrations.invalidObject')); return }
        onRun((await api.testChannel(group, binding.id, value as Record<string, unknown>)).run)
      } catch (err) { setError(errorText(err)) }
      finally { setBusy(false) }
    }}>
      <p className="integration-test-boundary">{t('integrations.testHelp')} {t(binding.kind === 'schedule' ? 'integrations.testScheduleBoundary' : binding.kind === 'wecom' ? 'integrations.testWeComBoundary' : 'integrations.testWebhookBoundary')}</p>
      {binding.kind === 'schedule' ? null : binding.kind === 'wecom' ? <>
        <Field label={t('integrations.testMessage')}>
          <Textarea rows={3} value={text} onChange={(event) => setText(event.target.value)} readOnly={busy} required />
        </Field>
        <Field label={t('integrations.testChatType')}>
          <Select value={chatType} onChange={(event) => setChatType(event.target.value)} disabled={busy}>
            <option value="single">{t('integrations.testChatSingle')}</option>
            <option value="group">{t('integrations.testChatGroup')}</option>
          </Select>
        </Field>
      </> : <Field label={t('integrations.eventPayload')}>
        <CodeField label={t('integrations.eventPayload')} language="json" value={payload} onChange={setPayload} height="min(14rem, 45dvh)" readOnly={busy} />
      </Field>}
      {error && <p role="alert" className="field-error">{error}</p>}
    </form>
  </Modal>
}

function frozenChannelName(run: ChannelRun, channelId?: string): string | undefined {
  if (!channelId) return undefined
  const spec = run.channelTools?.find((tool) => tool.name === 'channel_send')
  const name = spec?.destinationNames?.[channelId]
  if (typeof name === 'string' && name) return name
  for (const line of spec?.description.split('\n') ?? []) {
    // The stored tool description preserves the exact destinations offered before configuration changed.
    const entry = /^- ("(?:[^"\\]|\\.)*") \(channelId "([^"]+)"(?:, up to \d+ UTF-8 bytes)?\)/.exec(line)
    if (entry?.[2] !== channelId) continue
    try { return JSON.parse(entry[1]) as string }
    catch { return undefined }
  }
}

function firstDeliveryError(raw?: string): string | undefined {
  if (!raw) return
  try {
    const parsed = JSON.parse(raw)
    if (typeof parsed?.error === 'string') return parsed.error
  } catch { /* Older results may contain plain text. */ }
  return raw
}

export function RunInspector({ id, onClose }: { id: string; onClose: () => void }) {
  const { homeKey: group, personal, canManage } = useSpace()
  const { t, locale, errorText } = useI18n()
  const cache = useQueryClient()
  const [retryError, setRetryError] = useState('')
  const [retrying, setRetrying] = useState(false)
  const [delivery, setDelivery] = useState<string>()
  const detail = useQuery({ queryKey: integrationKeys.run(group, id), queryFn: () => api.channelRun(group, id),
    refetchInterval: (query) => ['accepted', 'queued', 'running', 'pending', 'waiting', 'submitted'].includes(query.state.data?.run.status ?? '') ||
      query.state.data?.run.deliveryRetries?.some((item) => item.status === 'sending') ? 1200 : false,
  })
  const run = detail.data?.run
  const canRetryRun = run?.canRetry && (personal || canManage)
  const status = run ? runState(run.status) : undefined
  const conversation = useQuery({ queryKey: ['integration-run-conversation', group, run?.conversationId], enabled: !!run?.conversationId,
    queryFn: () => api.getConversation(run!.conversationId!),
  })
  const found = conversation.data?.conversation
  const thread = found && (found.groupId || '') === group ? found : undefined
  const refresh = () => Promise.all([detail.refetch(), cache.invalidateQueries({ queryKey: integrationKeys.runs(group) })])
  return <><ConfigurationDrawer title={t('integrations.runDetail')} onClose={onClose} busy={retrying} footer={run && (thread || canRetryRun) && <>
    {thread && <Link className="btn btn-secondary btn-sm" to={spaceHref(group, `/c/${thread.id}`)}>{t('integrations.openConversation')}</Link>}
    {canRetryRun && <Button size="sm" loading={retrying} onClick={async () => {
      setRetrying(true)
      setRetryError('')
      try { await api.retryChannelRun(group, id); await refresh() }
      catch (err) { setRetryError(errorText(err)) }
      finally { setRetrying(false) }
    }}>{t('integrations.retryRun')}</Button>}
  </>}>
    {detail.isPending && <div className="wb-blank" role="status"><Spinner /></div>}
    {detail.error && <div role="alert"><p className="field-error">{errorText(detail.error)}</p>
      <Button size="sm" variant="ghost" onClick={() => void detail.refetch()}>{t('common.retry')}</Button>
    </div>}
    {run && <>
      <dl className="integration-facts">
        <Readout label={t('integrations.source')}>{run.name}</Readout>
        <Readout label={t('integrations.time')}>{new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'medium' }).format(new Date(run.createdAt))}</Readout>
        <Readout label={t('integrations.agentExecution')}>{status ? t(status) : run.status}</Readout>
        <Readout label={t('integrations.delivery')}>{t(deliveryState(run.test ? 'test' : run.deliveryStatus))}</Readout>
        {run.test && <Readout label={t('integrations.runMode')}>{t('integrations.dryRun')}</Readout>}
      </dl>
      {run.error && <p className="field-error" role="alert">{run.error}</p>}
      {retryError && <p className="field-error" role="alert">{retryError}</p>}
      {run.sourceRemoved && <p className="wb-pane-empty">{t('integrations.sourceRemoved')}</p>}
      {!run.sourceRemoved && !run.test && <section className="integration-inspector-section">
        <h3>{t('integrations.toolCalls')}</h3>
        {run.toolCalls?.length ? run.toolCalls.map((call) => {
          const result = call.errorCode === 'delivery_unconfirmed' ? 'integrations.deliveryUnconfirmed' : runState(call.status)
          const retries = run.deliveryRetries?.filter((item) => item.toolCallId === call.id) ?? []
          let content = call.arguments
          let channelId: string | undefined
          try {
            const args = JSON.parse(call.arguments)
            if (typeof args?.content === 'string') content = args.content
            if (typeof args?.channelId === 'string') channelId = args.channelId
          } catch { /* Invalid arguments remain visible as recorded. */ }
          const target = frozenChannelName(run, channelId) ?? (call.name === 'channel_reply' ? run.name : undefined)
          const failure = call.status === 'failed' ? firstDeliveryError(call.result) : undefined
          return <div className="integration-call" key={call.id}>
            <div><span>{target || <code>{call.name}</code>}</span><span>{result ? t(result) : call.status}</span></div>
            {failure && <p className="field-error">{failure}</p>}
            <p className="integration-run-text">{content}</p>
            {retries.map((retry) => {
              const state = t(deliveryState(retry.status))
              return <p key={retry.createdAt}>{t('integrations.retryOutcome', { state })}{retry.error && ` · ${retry.error}`}</p>
            })}
            {run.retryableDeliveryIds?.includes(call.id) && <Button size="sm"
              onClick={() => { setRetryError(''); setDelivery(call.id) }}>{t('integrations.retryDelivery')}</Button>}
          </div>
        }) : <p>{t('integrations.noSendCalls')}</p>}
      </section>}
      {run.input && !run.sourceRemoved && <Data label={t(run.turnId ? 'integrations.modelInput' : 'integrations.preparedInput')} value={run.input} />}
      {run.output && <Data label={t('integrations.agentOutput')} value={run.output} />}
      {run.payload != null && run.kind !== 'workbench' && <details className="configuration-disclosure"><summary className="configuration-summary">{t('integrations.rawEvent')}<ChevronDownIcon size={14} /></summary>
        <pre className="integration-raw">{JSON.stringify(run.payload, null, 2)}</pre></details>}
      {run.channelTools?.length ? <details className="configuration-disclosure"><summary className="configuration-summary">{t('integrations.availableTools')}<ChevronDownIcon size={14} /></summary>
        {run.channelTools.map((tool) => <div className="integration-inspector-section" key={tool.name}>
          <h3><code>{tool.name}</code></h3><p>{tool.description}</p><pre className="integration-raw">{JSON.stringify(tool.parameters, null, 2)}</pre>
        </div>)}
      </details> : null}
    </>}
  </ConfigurationDrawer>
  <Modal size="sm" open={!!delivery} title={t('integrations.retryDelivery')} description={t('integrations.retryDeliveryHelp')}
    busy={retrying} onClose={() => setDelivery(undefined)} footer={<>
      <Button variant="ghost" disabled={retrying} onClick={() => setDelivery(undefined)}>{t('common.cancel')}</Button>
      <Button variant="primary" loading={retrying} onClick={async () => {
        if (!delivery) return
        setRetrying(true)
        setRetryError('')
        try { await api.retryChannelDelivery(group, id, delivery); await refresh(); setDelivery(undefined) }
        catch (err) { setRetryError(errorText(err)) }
        finally { setRetrying(false) }
      }}>{t('integrations.retryDelivery')}</Button>
    </>}>{retryError && <p role="alert" className="field-error">{retryError}</p>}</Modal>
  </>
}
