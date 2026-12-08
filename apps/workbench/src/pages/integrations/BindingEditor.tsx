import { utf8Length, validateFields } from '@console/lib/validation'
import { useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { Button, Combobox, Field, IconButton, Input, Select, Textarea } from '@console/components/ui'
import type { ChannelBinding, ChannelBindingInput, ChannelContext, ChannelKind, Connector, ConnectorDestination, IntegrationEndpoint } from '@console/types'
import { useSpace } from '../../state/space'
import { ConfigurationModal } from '../../components/ConfigurationDrawer'
import { integrationKeys, integrationPath, outboundConnectionState, wecomReplyLabels, wecomReplyMode } from './integrationsModel'
import { ArrowUpRightIcon, RefreshIcon } from '@console/components/icons'
import { ScheduleFields } from './ScheduleFields'
import { scheduleDraft, toSchedule } from './schedule'

const allKinds: readonly ChannelKind[] = ['schedule', 'wecom', 'webhook', 'send']
const bindingFields = new Set(['name', 'kind', 'connectionId', 'schedule', 'condition', 'conditionValue',
  'input', 'instructions', 'context', 'replyMode', 'outboundInstructions', 'recipient'])
const recipientKey = (recipient?: Pick<ConnectorDestination, 'chatType' | 'chatId'>) =>
  recipient ? `${recipient.chatType}:${recipient.chatId}` : ''
const sourceVariables = {
  schedule: ['scheduledAt'],
  wecom: ['text', 'chatType'],
  webhook: [],
  send: [],
} as const
const variableLabels = {
  scheduledAt: 'integrations.variableScheduledAt',
  text: 'integrations.variableText',
  chatType: 'integrations.variableChatType',
} as const
function variableToken(name: keyof typeof variableLabels) {
  return `{{${name}}}`
}
const initial = (owner: Pick<ChannelBindingInput, 'ownerId' | 'ownerType'>, kind: ChannelKind): ChannelBindingInput => ({
  ...owner, kind, name: '', enabled: true,
  context: 'fresh',
  input: kind === 'wecom' ? variableToken('text') : '',
})
export interface BindingTarget { ownerType: ChannelBindingInput['ownerType']; ownerId: string; name: string }

export function BindingEditor({ owner, binding, connectors, endpoints, kinds = allKinds, onClose, onSave, manageConnections,
  inbound, initialSource, onChangeTarget, override, trigger }: {
  owner: BindingTarget
  binding?: ChannelBinding
  override?: ChannelBinding
  connectors: Connector[]
  endpoints: IntegrationEndpoint[]
  kinds?: readonly ChannelKind[]
  onClose: () => void
  onSave: (input: ChannelBindingInput) => Promise<void>
  manageConnections: string
  inbound?: { occupied: string[]; bindings: ChannelBinding[] }
  initialSource?: { kind: ChannelKind; connectionId?: string }
  onChangeTarget?: () => void
  trigger?: { footer: HTMLElement | null; onDirtyChange: (dirty: boolean) => void; onSavingChange: (saving: boolean) => void }
}) {
  const { homeKey: group, personal, canManage } = useSpace()
  const { t, errorText, fieldText } = useI18n()
  const cache = useQueryClient()
  const [draft, setDraft] = useState<ChannelBindingInput>(() => binding ?? (override && { ...override, ...owner }) ?? {
    ...initial(owner, initialSource?.kind ?? kinds[0] ?? 'schedule'),
    connectionId: initialSource?.connectionId,
  })
  const wecom = draft.kind === 'wecom'
  const scheduled = draft.kind === 'schedule'
  const context = scheduled && draft.context === 'continuous' ? 'continuous' : wecom && draft.context === 'external' ? 'external' : 'fresh'
  const replyMode = wecomReplyMode(draft)
  const [schedule, setSchedule] = useState(() => scheduleDraft(binding?.schedule))
  const [conditionValue, setConditionValue] = useState(() => {
    const value = draft.condition?.equals
    return draft.kind === 'webhook' ? JSON.stringify(value ?? null) : typeof value === 'string' ? value : ''
  })
  const [filter, setFilter] = useState(Boolean(draft.condition))
  const priorKinds = useRef(new Map<ChannelKind, { draft: ChannelBindingInput; filter: boolean; conditionValue: string }>())
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const nameInput = useRef<HTMLInputElement>(null)
  const template = useRef<HTMLTextAreaElement>(null)
  const variables = sourceVariables[draft.kind]
  const signature = JSON.stringify([draft, owner.ownerId, draft.kind === 'schedule' ? schedule : null,
    draft.kind !== 'send' ? [conditionValue, filter] : null])
  const [initialSignature] = useState(signature)
  const dirty = signature !== initialSignature
  const onDirtyChange = trigger?.onDirtyChange
  const onSavingChange = trigger?.onSavingChange
  const triggerEditor = Boolean(trigger)
  const formId = useId()
  const recurringHelpId = useId()
  useEffect(() => { onDirtyChange?.(dirty) }, [dirty, onDirtyChange])
  useEffect(() => { onSavingChange?.(saving) }, [saving, onSavingChange])
  useEffect(() => () => { onDirtyChange?.(false); onSavingChange?.(false) }, [onDirtyChange, onSavingChange])
  useEffect(() => { if (triggerEditor) nameInput.current?.focus({ preventScroll: true }) }, [triggerEditor])
  const update = <K extends keyof ChannelBindingInput>(key: K, value: ChannelBindingInput[K]) => {
    setDraft((current) => ({ ...current, [key]: value }))
  }
  const insertVariable = (name: keyof typeof variableLabels) => {
    const input = template.current
    if (!input) return
    input.setRangeText(variableToken(name), input.selectionStart, input.selectionEnd, 'end')
    update('input', input.value)
    input.focus()
  }
  const connectionHelp = personal || canManage
    ? <a href={manageConnections} target="_blank" rel="noreferrer">{t('integrations.configureConnection')}</a>
    : <span className="field-hint">{t('integrations.requestConnection')}</span>
  const connections: (Connector | IntegrationEndpoint)[] = draft.kind === 'webhook' ? endpoints : connectors.filter((connector) => draft.kind === 'wecom'
    ? connector.kind === 'wecom' : connector.kind === 'custom_webhook' || connector.kind === 'wecom_webhook' || connector.kind === 'wecom')
  const usesInboundConnection = draft.kind === 'webhook' || draft.kind === 'wecom'
  const occupied = new Set(usesInboundConnection ? inbound?.occupied : undefined)
  if (binding?.connectionId) occupied.delete(binding.connectionId)
  const occupiedConnections = connections.filter((connection) => occupied.has(connection.id))
  const selectedOccupied = Boolean(draft.connectionId && occupied.has(draft.connectionId))
  const selectedConnector = connectors.find((connector) => connector.id === draft.connectionId)
  const inboundStatus = usesInboundConnection && selectedConnector
    ? !selectedConnector.enabled ? t('integrations.connectionDisabled')
      : selectedConnector.status !== 'connected' ? t(`connector.status.${selectedConnector.status}`) : undefined
    : undefined
  const missingConnection = usesInboundConnection && Boolean(draft.connectionId && !connections.some((connection) => connection.id === draft.connectionId))
  const bot = draft.kind === 'send' && selectedConnector?.kind === 'wecom' ? selectedConnector : undefined
  const fixedDestination = draft.kind === 'send' && Boolean(binding || override)
  const status = fixedDestination ? outboundConnectionState(selectedConnector) : undefined
  const destinations = useQuery({
    queryKey: ['connectors', group, 'destinations', bot?.id, 'available'], enabled: Boolean(bot) && !fixedDestination,
    queryFn: () => api.listConnectorDestinations(group, bot!.id, 'available'),
  })
  const recipients = destinations.data?.items ?? []
  const recipient = recipients.find((item) => recipientKey(item) === recipientKey(draft.recipient))
  const outboundOnly = kinds.length === 1 && kinds[0] === 'send'
  const save = async () => {
    if (saving) return
    setError('')
    setFields({})
    const { name, enabled, kind } = draft
    const input: ChannelBindingInput = { name: name.trim(), enabled, ownerId: owner.ownerId, ownerType: owner.ownerType, kind }
    if (kind !== 'schedule') input.connectionId = draft.connectionId
    if (kind === 'schedule') {
      input.schedule = toSchedule(schedule)
      if (!input.schedule) {
        setFields({ schedule: t(schedule.frequency === 'weekly' && !schedule.days.length ? 'integrations.dayRequired'
          : schedule.frequency === 'once' ? 'integrations.invalidLocalTime' : 'integrations.scheduleInvalid') })
        return
      }
    }
    if (kind === 'send' || kind === 'wecom') input.outboundInstructions = draft.outboundInstructions?.trim()
    if (kind === 'send') {
      input.recipient = fixedDestination ? (binding ?? override)?.recipient
        : recipient ? { chatType: recipient.chatType, chatId: recipient.chatId } : undefined
    }
    if (kind === 'wecom') {
      input.replyMode = replyMode
      input.allowRecurringReminders = replyMode !== 'off' && draft.allowRecurringReminders === true
    }
    if (kind !== 'send') {
      input.context = context
      input.input = draft.input
      input.instructions = draft.instructions
      if (filter) {
        try {
          input.condition = {
            field: draft.condition?.field.trim() ?? '',
            equals: kind === 'webhook' ? JSON.parse(conditionValue) : conditionValue,
          }
        }
        catch { setFields({ conditionValue: t('integrations.invalidJSON') }); return }
      }
    }
    setSaving(true)
    try { await onSave(input) }
    catch (err) {
      if (err instanceof ApiError && err.code === 'inbound_connection_already_bound') {
        setFields({ connectionId: t('integrations.inboundConnectionConflict') })
        void cache.invalidateQueries({ queryKey: integrationKeys.index(group) })
        return
      }
      const errors = fieldText(err)
      const keys = Object.keys(errors)
      if (keys.length) {
        setFields(errors)
      }
      if (!keys.length || keys.some((field) => !bindingFields.has(field))) {
        setError(errorText(err))
      }
    }
    finally { setSaving(false) }
  }
  const changeKind = (kind: ChannelKind) => {
    priorKinds.current.set(draft.kind, { draft, filter, conditionValue })
    const previous = priorKinds.current.get(kind)
    setDraft({ ...(previous?.draft ?? initial(owner, kind)), name: draft.name, enabled: draft.enabled })
    setFilter(previous?.filter ?? false)
    setConditionValue(previous?.conditionValue ?? (kind === 'webhook' ? 'null' : ''))
    setFields({})
    setError('')
  }
  const chatTypeCondition = draft.kind === 'wecom' && draft.condition?.field === 'chatType'
  const invalidChatType = chatTypeCondition && conditionValue !== '' && conditionValue !== 'group' && conditionValue !== 'single'
  let conditionIssue: string | undefined
  if (filter && draft.kind === 'webhook' && conditionValue.trim()) {
    try {
      const value: unknown = JSON.parse(conditionValue)
      if (value !== null && typeof value === 'object') conditionIssue = t('integrations.filterSingleValue')
    } catch { conditionIssue = t('integrations.invalidJSON') }
  }
  const tooLong = (value: string | undefined, count: number) =>
    utf8Length(value ?? '') > count ? t('validation.maxBytes', { count }) : undefined
  const targetLabel = useId()
  const canCreateOutbound = !outboundOnly || fixedDestination || Boolean(draft.name.trim() && selectedConnector)
  const canSave = canCreateOutbound && !selectedOccupied && !missingConnection && (fixedDestination || !bot || Boolean(recipient))
  const saveLabel = t(binding ? 'common.saveChanges' : 'common.save')
  const fieldsContent = <fieldset className="integration-editor" data-outbound-only={outboundOnly || undefined} disabled={saving}>
        {!outboundOnly && <div className="integration-selected-target" aria-labelledby={targetLabel}>
          <div><span id={targetLabel}>{t(`integrations.target.${owner.ownerType}`)}</span><strong title={owner.name}>{owner.name}</strong></div>
          {onChangeTarget && <Button type="button" variant="ghost" size="sm" onClick={onChangeTarget}>{t('integrations.changeTarget')}</Button>}
        </div>}
        {!outboundOnly ? <p className="field-hint integration-authorization-note">{t('externalTools.triggerNotice')}</p> : null}
        <div className="integration-form-grid" data-outbound-only={outboundOnly || undefined}>
          <Field label={t(outboundOnly ? 'integrations.name' : 'integrations.triggerNameLabel')} error={fields.name} validation={tooLong(draft.name.trim(), 240)}>
            <Input ref={nameInput} value={draft.name} onChange={(e) => update('name', e.target.value)} maxLength={120} required />
          </Field>
          {!outboundOnly && !binding && <Field label={t('integrations.triggerType')} error={fields.kind}><Select value={draft.kind} onChange={(e) => changeKind(e.target.value as ChannelKind)}>
            {kinds.map((kind) => <option key={kind} value={kind}>{t(`integrations.${kind}`)}</option>)}
          </Select></Field>}
          <label className="wb-checkbox integration-span"><input type="checkbox" checked={draft.enabled} onChange={(e) => update('enabled', e.target.checked)} />{t(outboundOnly ? 'integrations.enabled' : 'integrations.enableTrigger')}</label>
        </div>
        {draft.kind === 'schedule' ? <section className="integration-editor-section">
          <h2>{t('integrations.schedule')}</h2><ScheduleFields value={schedule} change={setSchedule} error={fields.schedule} />
        </section> : fixedDestination ? <dl className="outbound-fixed-destination">
          <div>
            <dt>{t('integrations.connection')}</dt>
            <dd>{selectedConnector ? <a className="outbound-connection-link" href={integrationPath(group, 'connections', selectedConnector.id)}
              target="_blank" rel="noreferrer">{selectedConnector.name}<ArrowUpRightIcon size={13} aria-hidden="true" /></a>
              : t('integrations.connectionMissing')}</dd>
            {status && <dd className="field-hint">{t(status)}</dd>}
            {fields.connectionId && <dd className="field-error">{fields.connectionId}</dd>}
          </div>
          {draft.recipient && <div>
            <dt>{t('integrations.recipient')}</dt>
            <dd>{t(draft.recipient.chatType === 'group' ? 'integrations.groupRecipient' : 'integrations.singleRecipient', { name: draft.recipient.chatId })}</dd>
            {fields.recipient && <dd className="field-error">{fields.recipient}</dd>}
          </div>}
        </dl> : <Field label={t('integrations.connection')}
          help={usesInboundConnection ? t('integrations.inboundConnectionLimit') : undefined}
          error={fields.connectionId || (selectedOccupied ? t('integrations.inboundConnectionConflict') : undefined)}>
          <Select value={draft.connectionId ?? ''} required onChange={(e) => {
            const connectionId = e.target.value
            setDraft((current) => ({ ...current, connectionId, recipient: undefined }))
            setFields((current) => ({ ...current, connectionId: '' }))
          }}>
            <option value="">{t('integrations.selectConnection')}</option>
            {missingConnection && <option value={draft.connectionId} disabled>{t('integrations.connectionMissing')}</option>}
            {connections.map((connection) => {
              const reason = occupied.has(connection.id) ? t('integrations.inboundConnectionOccupied')
                : 'enabled' in connection && !connection.enabled ? t('integrations.connectionDisabled')
                  : 'kind' in connection && connection.kind === 'wecom' && connection.status !== 'connected'
                    ? t(`connector.status.${connection.status}`) : undefined
              return <option key={connection.id} value={connection.id} disabled={occupied.has(connection.id)}>
                {reason ? `${connection.name} · ${reason}` : connection.name}
              </option>
            })}
          </Select>
          {inboundStatus && <p className="field-hint">{t('integrations.inboundConnectionWarning', { status: inboundStatus })}
            {' '}<a href={integrationPath(group, 'connections', selectedConnector?.id)} target="_blank" rel="noreferrer">{t('integrations.openConnection')}</a></p>}
          {!connections.length && connectionHelp}
          {draft.kind === 'send' && selectedConnector && <a className="outbound-connection-link"
            href={integrationPath(group, 'connections', selectedConnector.id)} target="_blank" rel="noreferrer">
            {t('integrations.openSelectedConnection')}<ArrowUpRightIcon size={13} /></a>}
          {occupiedConnections.length > 0 && <details className="integration-bound-connections">
            <summary>{t('integrations.occupiedInboundConnections')}</summary>
            <ul>{occupiedConnections.map((connection) => {
              const existing = inbound?.bindings.find((item) => item.kind === draft.kind && item.connectionId === connection.id)
              return <li key={connection.id}>
                <span title={connection.name}>{connection.name}</span>
                {existing ? <a href={integrationPath(group, 'triggers', existing.id)} target="_blank" rel="noreferrer"
                  title={t('integrations.manageInboundTrigger', { name: existing.name })}>{t('integrations.manageInboundTrigger', { name: existing.name })}</a>
                  : <span>{t('integrations.inboundConnectionOccupied')}</span>}
              </li>
            })}</ul>
          </details>}
        </Field>}
        {bot && !fixedDestination && <Field label={t('integrations.recipient')} error={fields.recipient || (destinations.error ? errorText(destinations.error) : undefined)}>
          <div className="outbound-recipient-picker">
            <Combobox value={recipientKey(draft.recipient)} disabled={destinations.isPending}
              placeholder={t(destinations.isPending ? 'workbench.resourcesWait' : recipients.length ? 'integrations.selectRecipient' : 'integrations.noRecipients')}
              options={recipients.map((item) => ({ value: recipientKey(item),
                label: t(item.chatType === 'group' ? 'integrations.groupRecipient' : 'integrations.singleRecipient', { name: item.chatId }) }))}
              onChange={(key) => {
                const item = recipients.find((candidate) => recipientKey(candidate) === key)
                update('recipient', item ? { chatType: item.chatType, chatId: item.chatId } : undefined)
              }} />
            <IconButton type="button" label={t('integrations.refreshRecipients')} disabled={destinations.isFetching}
              onClick={() => void destinations.refetch()}><RefreshIcon size={15} /></IconButton>
          </div>
        </Field>}
        {draft.kind !== 'send' && <>
          <section className="integration-editor-section">
            <label className="wb-checkbox"><input type="checkbox" checked={filter} onChange={(e) => setFilter(e.target.checked)} />{t('integrations.filter')}</label>
            {filter && <div className="integration-form-grid">
              <Field label={t('integrations.filterPath')} error={fields.condition}>
                {variables.length ? <Select required value={draft.condition?.field ?? ''}
                  onChange={(e) => { update('condition', { field: e.target.value, equals: null }); setConditionValue('') }}>
                  <option value="">{t('integrations.selectVariable')}</option>
                  {variables.map((name) => <option key={name} value={name}>{t(variableLabels[name])}</option>)}
                </Select> : <Input required placeholder="type" value={draft.condition?.field ?? ''}
                  onChange={(e) => update('condition', { field: e.target.value, equals: null })} />}
              </Field>
              <Field label={t(chatTypeCondition ? 'integrations.testChatType' : draft.kind === 'webhook' ? 'integrations.filterValueJSON' : 'integrations.filterValue')}
                validation={conditionIssue} error={fields.conditionValue || (invalidChatType ? t('integrations.invalidChatType') : undefined)}>
                {chatTypeCondition ? <Select required value={invalidChatType ? '' : conditionValue}
                  onChange={(e) => { setConditionValue(e.target.value); setFields((current) => ({ ...current, conditionValue: '' })) }}>
                  <option value="">{t('integrations.selectChatType')}</option>
                  <option value="single">{t('integrations.testChatSingle')}</option>
                  <option value="group">{t('integrations.testChatGroup')}</option>
                </Select> : <Input required placeholder={draft.kind === 'webhook' ? '"order.shipped"' : undefined} value={conditionValue}
                  onChange={(e) => setConditionValue(e.target.value)} />}</Field>
            </div>}
          </section>
          <section className="integration-editor-section">
            <h2>{t('integrations.agentInput')}</h2>
            <Field label={t('integrations.input')} help={t(draft.kind === 'webhook' ? 'integrations.webhookInputHelp' : 'integrations.inputHelp')} error={fields.input} validation={tooLong(draft.input, 8000)}>
              <Textarea ref={template} rows={3} value={draft.input ?? ''} onChange={(e) => update('input', e.target.value)} />
              {variables.length > 0 && <div className="integration-template-variables" role="group" aria-label={t('integrations.templateVariables')}>
                {variables.map((name) => {
                  const label = t('integrations.insertVariable', { label: t(variableLabels[name]) })
                  return <Button key={name} type="button" size="sm" aria-label={label} title={label} onClick={() => insertVariable(name)}>
                    <code>{variableToken(name)}</code>
                  </Button>
                })}
              </div>}
            </Field>
            <Field label={t('integrations.instructions')} error={fields.instructions} validation={tooLong(draft.instructions, 8000)}>
              <Textarea rows={2} value={draft.instructions ?? ''} onChange={(e) => update('instructions', e.target.value)} />
            </Field>
            {(wecom || scheduled) && <Field label={t('integrations.context')} error={fields.context}
              help={context === 'continuous' ? t('integrations.scheduleContextHelp') : context === 'external' ? t('integrations.wecomContextHelp') : undefined}>
              <Select value={context} onChange={(event) => update('context', event.target.value as ChannelContext)}>
                <option value="fresh">{t(scheduled ? 'integrations.scheduleFresh' : 'integrations.wecomFresh')}</option>
                <option value={scheduled ? 'continuous' : 'external'}>{t(scheduled ? 'integrations.scheduleContinue' : 'integrations.wecomContinue')}</option>
              </Select>
            </Field>}
          </section>
        </>}
        {(draft.kind === 'wecom' || draft.kind === 'send') && <section className={outboundOnly ? undefined : 'integration-editor-section'}>
          {!outboundOnly && <h2>{t(draft.kind === 'wecom' ? 'integrations.reply' : 'integrations.send')}</h2>}
          {draft.kind === 'wecom' && <Field label={t('integrations.replyMode')} error={fields.replyMode}>
            <Select value={replyMode} onChange={(e) => update('replyMode', e.target.value as keyof typeof wecomReplyLabels)}>
              {Object.entries(wecomReplyLabels).map(([mode, label]) => <option key={mode} value={mode}>{t(label)}</option>)}
            </Select>
          </Field>}
          {(draft.kind === 'send' || (draft.kind === 'wecom' && replyMode === 'tool')) && <Field label={t(draft.kind === 'wecom' ? 'integrations.replyInstructions' : 'integrations.sendInstructions')}
            help={t(draft.kind === 'wecom' ? 'integrations.replyHelp' : 'integrations.sendHelp')} error={fields.outboundInstructions} validation={tooLong(draft.outboundInstructions?.trim(), 4000)}>
            <Textarea rows={3} maxLength={4000} value={draft.outboundInstructions ?? ''} onChange={(e) => update('outboundInstructions', e.target.value)} />
          </Field>}
          {wecom && replyMode !== 'off' && <div>
            <label className="wb-checkbox">
              <input type="checkbox" checked={draft.allowRecurringReminders === true} aria-describedby={recurringHelpId}
                onChange={(event) => update('allowRecurringReminders', event.target.checked)} />
              {t('integrations.allowRecurringReminders')}
            </label>
            <p className="field-hint" id={recurringHelpId}>{t('integrations.recurringRemindersHelp')}</p>
          </div>}
        </section>}
        {error && <p role="alert" className="field-error">{error}</p>}
      </fieldset>
  if (!trigger) return <ConfigurationModal title={t(override ? 'integrations.overrideOutbound' : binding ? 'integrations.editOutbound' : 'integrations.addOutbound')}
    initialFocusRef={nameInput} onClose={onClose} busy={saving} dirty={dirty} canSave={canSave} saveLabel={saveLabel} onSave={() => void save()}>
    {fieldsContent}
  </ConfigurationModal>
  return <>
    {trigger.footer && createPortal(<>
      <Button size="sm" variant="ghost" type="button" disabled={saving} onClick={onClose}>{t('common.cancel')}</Button>
      <Button size="sm" variant="primary" type="submit" form={formId} disabled={!canSave} loading={saving}>{saveLabel}</Button>
    </>, trigger.footer)}
    <form id={formId} className="trigger-editor" noValidate onSubmit={(event) => {
      event.preventDefault()
      if (canSave && validateFields(event.currentTarget)) void save()
    }}>{fieldsContent}</form>
  </>
}
