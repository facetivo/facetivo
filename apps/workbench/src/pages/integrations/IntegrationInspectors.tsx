import { useState } from 'react'
import { press } from '@console/lib/analytics'
import { createPortal } from 'react-dom'
import { Link } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Drawer, Field, IconButton, Menu, Modal, Select, Spinner, Textarea } from '@console/components/ui'
import { ArrowUpRightIcon, ChevronDownIcon, ChevronRightIcon, PencilIcon, PlayIcon, RobotIcon, TrashIcon } from '@console/components/icons'
import { CodeField } from '@console/components/editor/CodeField'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n/locales'
import type { ChannelBinding, ChannelRun, Connector, IntegrationEndpoint } from '@console/types'
import { spaceHref, useSpace } from '../../state/space'
import type { BindingTarget } from './BindingEditor'
import { deliveryState, integrationKeys, integrationPath, runState, triggerConnectionState, variableLabels, wecomChatFilter, wecomReplyLabels, wecomReplyMode } from './integrationsModel'
import { formatScheduleDate, ScheduleRunList } from './ScheduleFields'
import { scheduleDraft } from './schedule'
import { TriggerValue } from './TriggerValue'

function Readout({ label, children }: { label: string; children: React.ReactNode }) {
  return <div className="integration-fact"><dt>{label}</dt><dd>{children}</dd></div>
}

function RunTextSection({ label, value }: { label: string; value: string }) {
  return <section className="integration-run-section"><h2>{label}</h2><p className="integration-run-text">{value}</p></section>
}

function StatusMark({ tone, children }: { tone: 'active' | 'idle' | 'issue' | 'pending'; children: string }) {
  return <span className="integration-status" title={children} data-tone={tone}><span aria-hidden="true" /><span>{children}</span></span>
}

export function TriggerStatus({ state }: { state: MessageKey }) {
  const { t } = useI18n()
  const tone = state === 'integrations.active' ? 'active' : state === 'integrations.disabled' ? 'idle' : 'issue'
  return <StatusMark tone={tone}>{t(state)}</StatusMark>
}

function TriggerSchedule({ schedule, nextRuns = [], enabled }: {
  schedule: NonNullable<ChannelBinding['schedule']>; nextRuns?: string[]; enabled: boolean
}) {
  const { t, locale } = useI18n()
  const { frequency, time, days, dayOfMonth } = scheduleDraft(schedule)
  const timeLabel = new Intl.DateTimeFormat(locale, { timeStyle: 'short', timeZone: 'UTC' })
    .format(new Date(`2000-01-01T${time}:00Z`))
  const weekday = new Intl.DateTimeFormat(locale, { weekday: 'short', timeZone: 'UTC' })
  const weekdays = new Intl.ListFormat(locale).format([1, 2, 3, 4, 5, 6, 0]
    .filter((day) => days.includes(day)).map((day) => weekday.format(new Date(Date.UTC(2000, 0, 2 + day)))))
  const showRuns = frequency !== 'once' && nextRuns.length > 0
  return <div className="integration-form-grid">
    <TriggerValue label={t('integrations.frequency')}>{t(`integrations.${frequency}`)}</TriggerValue>
    <TriggerValue label={t('integrations.timezone')}>{schedule.timezone}</TriggerValue>
    {frequency === 'weekly' && <TriggerValue label={t('integrations.weekdays')} wide>{weekdays}</TriggerValue>}
    {frequency === 'monthly' && <TriggerValue label={t('integrations.monthDay')}>{dayOfMonth}</TriggerValue>}
    {['daily', 'weekly', 'monthly'].includes(frequency) && <TriggerValue label={t('integrations.runTime')}>{timeLabel}</TriggerValue>}
    {frequency === 'once' && <TriggerValue label={t('integrations.runAt')}>
      {schedule.runAt ? formatScheduleDate(schedule.runAt, locale, schedule.timezone) : undefined}
    </TriggerValue>}
    {frequency === 'cron' && <TriggerValue label={t('integrations.cron')} wide><code>{schedule.cron}</code></TriggerValue>}
    {showRuns && <div className="trigger-upcoming integration-span">
      <h3>{t(enabled ? 'integrations.nextRuns' : 'integrations.schedulePreview')}</h3>
      <ScheduleRunList runs={nextRuns} timezone={schedule.timezone} />
    </div>}
  </div>
}

export function TriggerReader({ owner, ownerHref, binding, connectors, endpoints, actions, onEdit, onTest, onDelete }: {
  owner: BindingTarget; ownerHref?: string; binding: ChannelBinding; connectors: Connector[]; endpoints: IntegrationEndpoint[]
  actions: HTMLElement | null; onEdit: () => void; onTest: () => void; onDelete: () => Promise<void>
}) {
  const space = useSpace()
  const group = space.homeKey
  const canManage = space.personal || space.canManage
  const { t, errorText } = useI18n()
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const connection = [...connectors, ...endpoints].find((item) => item.id === binding.connectionId)
  const connectionState = triggerConnectionState(binding, connectors.find((item) => item.id === binding.connectionId))
  const chatFilter = binding.kind === 'wecom' ? wecomChatFilter(binding.condition) : undefined
  const testBlocked = connectionState === 'integrations.connectionMissing' || chatFilter === 'integrations.invalidChatType'
  const schedule = binding.schedule
  const agentTrigger = binding.ownerType === 'agent'
  const replyMode = wecomReplyMode(binding)
  const targetName = <><RobotIcon size={15} aria-hidden="true" /><span>{owner.name}</span></>
  const condition = binding.condition
  const variableLabel = condition && binding.kind !== 'webhook' && Object.hasOwn(variableLabels, condition.field)
    ? variableLabels[condition.field as keyof typeof variableLabels] : undefined
  const contextLabel = binding.kind === 'wecom'
    ? t(binding.context === 'external' ? 'integrations.wecomContinue' : 'integrations.wecomFresh')
    : t(binding.context === 'continuous' ? 'integrations.scheduleContinue' : 'integrations.scheduleFresh')
  return <>
    {canManage && actions && createPortal(<>
        {agentTrigger && <IconButton label={t('integrations.editBinding')} onClick={onEdit}><PencilIcon size={16} /></IconButton>}
        {agentTrigger && binding.kind !== 'send' && <Button size="sm" iconLabel={t('integrations.test')} icon={<PlayIcon size={15} />}
          disabled={testBlocked} title={testBlocked ? t(chatFilter === 'integrations.invalidChatType' ? chatFilter : 'integrations.inboundConnectionUnavailable') : undefined}
          onClick={onTest} />}
        <Menu label={t('workbench.moreActions')} items={[{ label: t('integrations.deleteTrigger'), icon: <TrashIcon size={15} />,
          tone: 'danger', onSelect: () => { setError(''); setConfirm(true) } }]} />
    </>, actions)}
    <article className="trigger-reader">
      <section className="trigger-section">
        <div className="integration-form-grid">
          <TriggerValue label={t('integrations.triggerNameLabel')} wide>{binding.name}</TriggerValue>
          <TriggerValue label={t('integrations.triggerType')}>{t(`integrations.${binding.kind}`)}</TriggerValue>
          <TriggerValue label={t('drawer.status')}><TriggerStatus state={connectionState} /></TriggerValue>
        </div>
      </section>
      <section className="trigger-section">
        <h2>{t('integrations.source')}</h2>
        {schedule && <TriggerSchedule schedule={schedule} nextRuns={binding.nextRuns} enabled={binding.enabled} />}
        {(binding.kind === 'wecom' || binding.kind === 'webhook') && <TriggerValue label={t('integrations.connection')}>
          {connection ? <Link className="trigger-resource" to={integrationPath(group, 'connections', connection.id)}>
            <span>{connection.name}</span><ChevronRightIcon size={14} aria-hidden="true" />
          </Link> : t('integrations.inboundConnectionUnavailable')}
        </TriggerValue>}
        <div className="trigger-filter-status">
          <span>{t('integrations.filter')}</span>
          <span className="field-hint">{t(condition ? 'integrations.active' : 'integrations.anyEvent')}</span>
        </div>
        {condition && <div className="integration-form-grid">
          <TriggerValue label={t('integrations.filterPath')}>{variableLabel ? t(variableLabel) : condition.field}</TriggerValue>
          <TriggerValue label={t(chatFilter ? 'integrations.testChatType' : binding.kind === 'webhook' ? 'integrations.filterValueJSON' : 'integrations.filterValue')}>
            {chatFilter ? t(chatFilter) : binding.kind === 'webhook' ? <code>{JSON.stringify(condition.equals)}</code> : String(condition.equals ?? '')}
          </TriggerValue>
        </div>}
      </section>
      <section className="trigger-section">
        <h2>{t('integrations.agentInput')}</h2>
        <TriggerValue label={t(`integrations.target.${owner.ownerType}`)} help={t('externalTools.triggerNotice')}>
          {ownerHref ? <Link className="trigger-resource" to={ownerHref}>{targetName}<ChevronRightIcon size={14} aria-hidden="true" /></Link>
            : <span className="trigger-resource">{targetName}</span>}
        </TriggerValue>
        {!agentTrigger ? <p className="field-hint">{t('integrations.agentRequired')}</p>
          : (binding.kind === 'wecom' || binding.kind === 'schedule') && <TriggerValue label={t('integrations.context')}>{contextLabel}</TriggerValue>}
        <TriggerValue label={t('integrations.input')} multiline>{binding.input || undefined}</TriggerValue>
        <TriggerValue label={t('integrations.instructions')} multiline>{binding.instructions || undefined}</TriggerValue>
      </section>
      {binding.kind === 'wecom' && <section className="trigger-section">
        <h2>{t('integrations.reply')}</h2>
        <TriggerValue label={t('integrations.replyMode')}>{t(wecomReplyLabels[replyMode])}</TriggerValue>
        {replyMode === 'tool' && <TriggerValue label={t('integrations.replyInstructions')} multiline>{binding.outboundInstructions || undefined}</TriggerValue>}
      </section>}
    </article>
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
      press('trigger.test')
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
      <p className="integration-test-boundary">{t('integrations.testHelp')} {t(binding.kind === 'schedule'
        ? binding.context === 'continuous' ? 'integrations.testScheduleContinueBoundary' : 'integrations.testScheduleBoundary'
        : binding.kind === 'wecom' ? 'integrations.testWeComBoundary' : 'integrations.testWebhookBoundary')}</p>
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

const pendingStates = ['accepted', 'queued', 'running', 'pending', 'waiting', 'submitted', 'sending']

function runTone(status: string | undefined) {
  if (status === 'completed' || status === 'sent' || status === 'ok') return 'active'
  if (status === 'failed' || status === 'interrupted' || status === 'mixed') return 'issue'
  if (status && pendingStates.includes(status)) return 'pending'
  return 'idle'
}

export function RunInspector({ id, onClose }: { id: string; onClose: () => void }) {
  const { homeKey: group, personal, canManage } = useSpace()
  const { t, locale, errorText } = useI18n()
  const cache = useQueryClient()
  const [retryError, setRetryError] = useState('')
  const [retrying, setRetrying] = useState(false)
  const [delivery, setDelivery] = useState<string>()
  const detail = useQuery({ queryKey: integrationKeys.run(group, id), queryFn: () => api.channelRun(group, id),
    refetchInterval: (query) => pendingStates.includes(query.state.data?.run.status ?? '') ||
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
  const title = run?.name || t('integrations.runDetail')
  const actions = <>
    {thread && <Link className="btn btn-secondary btn-sm run-open-conversation" aria-label={t('integrations.openConversation')}
      title={t('integrations.openConversation')} to={spaceHref(group, `/c/${thread.id}`)}>
      <ArrowUpRightIcon size={15} aria-hidden="true" /><span>{t('integrations.openConversation')}</span>
    </Link>}
    {canRetryRun && <Button size="sm" loading={retrying} onClick={async () => {
      setRetrying(true)
      setRetryError('')
      press('run.retry')
      try { await api.retryChannelRun(group, id); await refresh() }
      catch (err) { setRetryError(errorText(err)) }
      finally { setRetrying(false) }
    }}>{t('integrations.retryRun')}</Button>}
  </>
  return <>
    <Drawer open title={title} onClose={onClose} className="configuration-drawer integration-drawer" headerActions={actions}>
    <article className="integration-run-reader" aria-label={title}>
      {detail.isPending && <div className="wb-blank" role="status"><Spinner /></div>}
      {detail.error && <div role="alert"><p className="field-error">{errorText(detail.error)}</p>
        <Button size="sm" variant="ghost" onClick={() => void detail.refetch()}>{t('common.retry')}</Button>
      </div>}
      {run && <>
        <div className="integration-run-context">
          <time dateTime={run.createdAt}>{new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'medium' }).format(new Date(run.createdAt))}</time>
          {run.test && <span>{t('integrations.dryRun')}</span>}
        </div>
        <dl className="integration-run-states" aria-live="polite">
          <Readout label={t('integrations.agentExecution')}><StatusMark tone={runTone(run.status)}>{status ? t(status) : run.status}</StatusMark></Readout>
          <Readout label={t('integrations.delivery')}><StatusMark tone={runTone(run.test ? 'test' : run.deliveryStatus)}>
            {t(deliveryState(run.test ? 'test' : run.deliveryStatus))}
          </StatusMark></Readout>
        </dl>
        {run.error && <p className="field-error" role="alert">{run.error}</p>}
        {retryError && !delivery && <p className="field-error" role="alert">{retryError}</p>}
        {run.sourceRemoved && <p className="integration-run-hint">{t('integrations.sourceRemoved')}</p>}
        {run.output && <RunTextSection label={t('integrations.agentOutput')} value={run.output} />}
        {!run.sourceRemoved && !run.test && <section className="integration-run-section">
          <h2>{t('integrations.toolCalls')}</h2>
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
              <div><h3>{target ? <span>{target}</span> : <code>{call.name}</code>}</h3>
                <StatusMark tone={call.errorCode === 'delivery_unconfirmed' ? 'idle' : runTone(call.status)}>{result ? t(result) : call.status}</StatusMark></div>
              <p className="integration-run-text">{content}</p>
              {failure && <p className="field-error">{failure}</p>}
              {retries.map((retry) => {
                const state = t(deliveryState(retry.status))
                return <p key={retry.createdAt}>{t('integrations.retryOutcome', { state })}{retry.error && ` · ${retry.error}`}</p>
              })}
              {run.retryableDeliveryIds?.includes(call.id) && <Button size="sm"
                onClick={() => { setRetryError(''); setDelivery(call.id) }}>{t('integrations.retryDelivery')}</Button>}
            </div>
          }) : <p className="integration-run-hint">{t('integrations.noSendCalls')}</p>}
        </section>}
        {run.input && !run.sourceRemoved && <RunTextSection label={t(run.turnId ? 'integrations.modelInput' : 'integrations.preparedInput')} value={run.input} />}
        {run.payload != null && run.kind !== 'workbench' && <details className="configuration-disclosure"><summary className="configuration-summary">{t('integrations.rawEvent')}<ChevronDownIcon size={14} /></summary>
          <pre className="integration-raw">{JSON.stringify(run.payload, null, 2)}</pre></details>}
        {run.channelTools?.length ? <details className="configuration-disclosure"><summary className="configuration-summary">{t('integrations.availableTools')}<ChevronDownIcon size={14} /></summary>
          {run.channelTools.map((tool) => <div className="integration-run-section" key={tool.name}>
            <h3><code>{tool.name}</code></h3><p>{tool.description}</p><pre className="integration-raw">{JSON.stringify(tool.parameters, null, 2)}</pre>
          </div>)}
        </details> : null}
      </>}
    </article>
    </Drawer>
    <Modal size="sm" open={!!delivery} title={t('integrations.retryDelivery')} description={t('integrations.retryDeliveryHelp')}
    busy={retrying} onClose={() => setDelivery(undefined)} footer={<>
      <Button variant="ghost" disabled={retrying} onClick={() => setDelivery(undefined)}>{t('common.cancel')}</Button>
      <Button variant="primary" loading={retrying} onClick={async () => {
        if (!delivery) return
        setRetrying(true)
        setRetryError('')
        press('delivery.retry')
        try { await api.retryChannelDelivery(group, id, delivery); await refresh(); setDelivery(undefined) }
        catch (err) { setRetryError(errorText(err)) }
        finally { setRetrying(false) }
      }}>{t('integrations.retryDelivery')}</Button>
    </>}>{retryError && <p role="alert" className="field-error">{retryError}</p>}</Modal>
  </>
}
