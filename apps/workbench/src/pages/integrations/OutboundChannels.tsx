import { useId, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, IconButton, InfoTip, Menu, Modal, type MenuItem } from '@console/components/ui'
import { AlertIcon, ArrowUpRightIcon, ConnectorIcon, MoreIcon, PencilIcon, PlusIcon, RefreshIcon, StopIcon, TrashIcon, WebhookIcon, WeComIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { ChannelBinding, ChannelBindingInput, Connector } from '@console/types'
import { useSpace } from '../../state/space'
import { BindingEditor, type BindingTarget } from './BindingEditor'
import { integrationKeys, integrationPath, outboundConnectionState } from './integrationsModel'
import './integrations.css'

type DraftConversation = { agentId?: string; persist: () => Promise<string>; onSaved: () => void }

function sameDestination(one: ChannelBinding, other: ChannelBinding) {
  return one.connectionId === other.connectionId && one.recipient?.chatType === other.recipient?.chatType &&
    one.recipient?.chatId === other.recipient?.chatId
}

export function OutboundChannels({ owner, onClose, agentHref, draft }: {
  owner: BindingTarget; onClose: () => void; agentHref?: string; draft?: DraftConversation
}) {
  const space = useSpace()
  const group = space.homeKey
  const { t, locale, errorText } = useI18n()
  const cache = useQueryClient()
  const canEdit = owner.ownerType === 'conversation' || space.personal || space.canManage
  const key = integrationKeys.outbound(group, draft ? 'draft' : owner.ownerType, draft?.agentId ?? owner.ownerId)
  const configuration = useQuery({ queryKey: key, queryFn: () => draft ? api.draftOutboundChannels(group, draft.agentId) : api.outboundChannels(group, owner.ownerType, owner.ownerId) })
  const [editor, setEditor] = useState<ChannelBinding | null>()
  const saving = useRef(false)
  const [override, setOverride] = useState<ChannelBinding>()
  const [deleting, setDeleting] = useState<ChannelBinding>()
  const manageConnections = integrationPath(group, 'connections')
  const connections = configuration.data?.connections ?? []
  const needsConnection = canEdit && configuration.isSuccess && connections.length === 0
  const bindings = configuration.data?.bindings ?? []
  const inherited = configuration.data?.inherited ?? []
  const overridden = configuration.data?.overridden ?? []
  const configured = bindings.filter((binding) => !overridden.some((source) => sameDestination(binding, source)))
  const defaults = [...inherited, ...overridden].sort((one, other) => one.name.localeCompare(other.name, locale))
  const connectionFor = (binding: ChannelBinding) => connections.find((connection) => connection.id === binding.connectionId)
  const listChanged = () => Promise.all([
    cache.invalidateQueries({ queryKey: ['outbound-channels', group] }),
    cache.invalidateQueries({ queryKey: integrationKeys.index(group) }),
  ])
  const remove = useMutation({
    mutationFn: (id: string) => api.deleteChannel(group, id),
    onSuccess: async () => { await listChanged(); setDeleting(undefined) },
  })
  const save = async (input: ChannelBindingInput, id?: string) => {
    if (saving.current) return
    saving.current = true
    try {
      const ownerId = draft ? await draft.persist() : owner.ownerId
      await api.saveChannel(group, { ...input, ownerType: owner.ownerType, ownerId }, id)
      await listChanged()
      if (draft) draft.onSaved()
    } finally { saving.current = false }
  }
  const mute = useMutation({
    mutationFn: (binding: ChannelBinding) => save({ kind: 'send', ownerType: 'conversation', ownerId: owner.ownerId,
      name: binding.name, connectionId: binding.connectionId, recipient: binding.recipient,
      outboundInstructions: binding.outboundInstructions, enabled: false }),
  })
  const restored = deleting && overridden.find((binding) => sameDestination(deleting, binding))
  const confirmRemoval = (binding: ChannelBinding) => {
    remove.reset()
    setDeleting(binding)
  }
  const editAction = (binding: ChannelBinding): MenuItem => ({
    label: t('common.edit'), icon: <PencilIcon size={14} />, onSelect: () => setEditor(binding),
  })
  const closeEditor = () => { setEditor(undefined); setOverride(undefined) }
  if (canEdit && (editor !== undefined || override)) return <BindingEditor owner={owner} binding={editor ?? undefined} override={override}
    kinds={['send']} connectors={connections} endpoints={[]} onClose={closeEditor} manageConnections={manageConnections}
    onSave={async (input) => { await save(input, editor?.id); closeEditor() }} />

  return <>
    <Modal open size="sm" title={t('integrations.outboundChannels')} busy={mute.isPending} onClose={onClose}>
      <div className="dialog-stack">
        {(!needsConnection || configured.length > 0) && <div className="outbound-channel-heading">
          <h3>{t(owner.ownerType === 'conversation' ? 'integrations.conversationOutbound' : 'integrations.agentOutbound')}</h3>
          {canEdit && connections.length > 0 && <Button size="sm" variant="secondary" icon={<PlusIcon size={15} />}
            iconLabel={t('integrations.addOutbound')} onClick={() => setEditor(null)} />}
        </div>}
        {configuration.isPending && <p className="field-hint" role="status">{t('workbench.resourcesWait')}</p>}
        {configuration.isError && <div className="dialog-stack" role="alert">
          <p className="field-error">{errorText(configuration.error)}</p>
          <div><Button size="sm" onClick={() => void configuration.refetch()}>{t('common.retry')}</Button></div>
        </div>}
        {needsConnection ? <div className="outbound-channel-empty">
          <p className="field-hint">{t(space.personal || space.canManage ? 'integrations.noSendConnections' : 'integrations.requestConnection')}</p>
          {(space.personal || space.canManage) && <a className="btn btn-secondary btn-sm" href={manageConnections} target="_blank" rel="noreferrer">
            {t('integrations.configureConnection')}<ArrowUpRightIcon size={14} aria-hidden="true" />
          </a>}
        </div> : null}
        {configuration.data && !needsConnection && !configured.length && <p className="field-hint">{t(defaults.length ? 'integrations.noConversationOutbound'
          : canEdit ? 'integrations.noOutbound' : 'integrations.noConfiguredOutbound')}</p>}
        {configured.length > 0 && <ul className="outbound-channel-list">
          {configured.map((binding) => <ChannelRow key={binding.id} binding={binding} connection={connectionFor(binding)}
            onEdit={canEdit ? () => setEditor(binding) : undefined}
            actions={canEdit ? [editAction(binding), { label: t('integrations.unbind'), icon: <TrashIcon size={14} />,
              tone: 'danger', onSelect: () => confirmRemoval(binding) }] : []} />)}
        </ul>}
        {mute.error && <p role="alert" className="field-error">{errorText(mute.error)}</p>}
        {(defaults.length > 0 || Boolean((agentHref || draft?.agentId) && configuration.data)) && <section className="outbound-channel-inherited">
          <div className="outbound-channel-heading">
            <div className="heading-with-info">
              <h3>{t('integrations.inheritedOutbound')}</h3>
              <InfoTip label={t('integrations.inheritedOutbound')}>{t('integrations.inheritedOutboundHelp')}</InfoTip>
            </div>
            {agentHref && <Link className="btn btn-ghost btn-sm" to={agentHref}>{t('integrations.openAgent')}</Link>}
          </div>
          {!defaults.length && <p className="field-hint">{t('integrations.noInheritedOutbound')}</p>}
          {defaults.length > 0 && <ul className="outbound-channel-list">
            {defaults.map((source) => {
              const local = bindings.find((binding) => sameDestination(binding, source))
              const binding = local ?? source
              return <ChannelRow key={source.id} binding={binding} connection={connectionFor(binding)}
                note={local ? t(local.enabled ? 'integrations.overriddenHere' : 'integrations.disabledHere') : undefined}
                defaultName={local && local.name !== source.name ? source.name : undefined}
                onEdit={local && canEdit ? () => setEditor(local) : undefined}
                actions={!canEdit ? [] : local ? [editAction(local), {
                  label: t('integrations.restoreInherited'), icon: <RefreshIcon size={14} />, onSelect: () => confirmRemoval(local),
                }] : [{
                  label: t('integrations.overrideHere'), icon: <PencilIcon size={14} />,
                  disabled: mute.isPending, onSelect: () => { mute.reset(); setOverride(source) },
                }, {
                  label: t('integrations.disableHere'), icon: <StopIcon size={14} />,
                  disabled: mute.isPending, onSelect: () => mute.mutate(source),
                }]} />
            })}
          </ul>}
        </section>}
      </div>
    </Modal>
    <Modal open={canEdit && Boolean(deleting)} size="sm" title={t(restored ? 'integrations.restoreInherited' : 'integrations.unbind')} busy={remove.isPending}
      onClose={() => setDeleting(undefined)} footer={<>
        <Button variant="ghost" disabled={remove.isPending} onClick={() => setDeleting(undefined)}>{t('common.cancel')}</Button>
        <Button variant={restored ? 'primary' : 'danger'} loading={remove.isPending} onClick={() => deleting && remove.mutate(deleting.id)}>
          {t(restored ? 'integrations.restoreInherited' : 'integrations.unbind')}
        </Button>
      </>}>
      {deleting && <p>{restored
        ? t('integrations.restoreInheritedConfirm', { name: deleting.name, inherited: restored.name })
        : t('integrations.unbindConfirm', { name: deleting.name })}</p>}
      {remove.error && <p role="alert" className="field-error">{errorText(remove.error)}</p>}
    </Modal>
  </>
}

function ChannelRow({ binding, connection, note, defaultName, onEdit, actions }: {
  binding: ChannelBinding; connection?: Connector; note?: string; defaultName?: string; onEdit?: () => void; actions: MenuItem[]
}) {
  const { t } = useI18n()
  const descriptionId = useId()
  const Icon = connection?.kind.startsWith('wecom') ? WeComIcon : connection ? WebhookIcon : ConnectorIcon
  const statusKey = binding.enabled ? outboundConnectionState(connection) : note ? undefined : 'integrations.disabled'
  const status = statusKey && t(statusKey)
  const recipient = binding.recipient && t(binding.recipient.chatType === 'group' ? 'integrations.groupRecipient' : 'integrations.singleRecipient', { name: binding.recipient.chatId })
  const title = [binding.name, connection?.name !== binding.name && connection?.name, recipient].filter(Boolean).join('\n')
  const label = t('integrations.channelActions', { name: binding.name })
  const noteId = note ? `${descriptionId}-note` : undefined
  const defaultLabel = defaultName ? t('integrations.originalOutbound', { name: defaultName }) : undefined
  const content = <>
    <span className="outbound-channel-name"><Icon size={16} aria-hidden="true" /><span title={title}>{binding.name}</span></span>
    {note && <span className="outbound-channel-note" id={noteId} title={defaultLabel ?? note}>{note}</span>}
    {status && <span className="outbound-channel-status" title={status}>
      {binding.enabled ? <AlertIcon size={14} aria-hidden="true" /> : <StopIcon size={14} aria-hidden="true" />}
    </span>}
    <span id={descriptionId} className="wb-visually-hidden">{[connection?.name, recipient, status, defaultLabel].filter(Boolean).join(' · ')}</span>
  </>
  return <li>
    {onEdit ? <button type="button" className="outbound-channel-row" aria-label={t('integrations.editOutboundNamed', { name: binding.name })}
      aria-describedby={noteId ? `${descriptionId} ${noteId}` : descriptionId} onClick={onEdit}>{content}</button>
      : <div className="outbound-channel-row">{content}</div>}
    {actions.length > 0 && <Menu label={label} panelWidth={248}
      trigger={<IconButton label={label}><MoreIcon size={16} /></IconButton>} items={actions} />}
  </li>
}
