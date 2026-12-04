import { useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, IconButton, InfoTip, Modal } from '@console/components/ui'
import { ChevronRightIcon, ConnectorIcon, PencilIcon, PlusIcon, StopIcon, TrashIcon, WebhookIcon, WeComIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { ChannelBinding, ChannelBindingInput, Connector } from '@console/types'
import { useSpace } from '../../state/space'
import { BindingEditor, type BindingTarget } from './BindingEditor'
import { integrationKeys, integrationPath } from './integrationsModel'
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
  const { t, errorText } = useI18n()
  const cache = useQueryClient()
  const canEdit = owner.ownerType === 'conversation' || space.personal || space.canManage
  const key = ['outbound-channels', group, draft ? 'draft' : owner.ownerType, draft?.agentId ?? owner.ownerId] as const
  const configuration = useQuery({ queryKey: key, queryFn: () => draft ? api.draftOutboundChannels(group, draft.agentId) : api.outboundChannels(group, owner.ownerType, owner.ownerId) })
  const [editor, setEditor] = useState<ChannelBinding | null>()
  const saving = useRef(false)
  const [override, setOverride] = useState<ChannelBinding>()
  const [deleting, setDeleting] = useState<ChannelBinding>()
  const manageConnections = integrationPath(group, 'connections')
  const connections = configuration.data?.connections ?? []
  const bindings = configuration.data?.bindings ?? []
  const inherited = configuration.data?.inherited ?? []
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
  const restored = deleting && configuration.data?.overridden?.find((binding) => sameDestination(deleting, binding))
  const closeEditor = () => { setEditor(undefined); setOverride(undefined) }
  if (canEdit && (editor !== undefined || override)) return <BindingEditor owner={owner} binding={editor ?? undefined} override={override}
    kinds={['send']} connectors={connections} endpoints={[]} onClose={closeEditor} manageConnections={manageConnections}
    onSave={async (input) => { await save(input, editor?.id); closeEditor() }} />

  return <>
    <Modal open size="sm" title={t('integrations.outboundChannels')} busy={mute.isPending} onClose={onClose}>
      <div className="dialog-stack">
        <div className="outbound-channel-heading">
          <h3>{t(owner.ownerType === 'conversation' ? 'integrations.conversationOutbound' : 'integrations.agentOutbound')}</h3>
          {canEdit && configuration.data && <Button size="sm" variant="secondary" icon={<PlusIcon size={15} />}
            iconLabel={t('integrations.addOutbound')} onClick={() => setEditor(null)} />}
        </div>
        {configuration.isPending && <p className="field-hint" role="status">{t('workbench.resourcesWait')}</p>}
        {configuration.isError && <div className="dialog-stack" role="alert">
          <p className="field-error">{errorText(configuration.error)}</p>
          <div><Button size="sm" onClick={() => void configuration.refetch()}>{t('common.retry')}</Button></div>
        </div>}
        {Boolean(configuration.data && !bindings.length) && <p className="field-hint">{t(canEdit ? 'integrations.noOutbound' : 'integrations.noConfiguredOutbound')}</p>}
        {bindings.length > 0 && <ul className="outbound-channel-list">
          {bindings.map((binding) => <li key={binding.id}>
            {canEdit ? <><button type="button" className="outbound-channel-row"
              aria-label={t('integrations.editOutboundNamed', { name: binding.name })} onClick={() => setEditor(binding)}>
              <ChannelRow binding={binding} connection={connections.find((connection) => connection.id === binding.connectionId)} />
              <ChevronRightIcon size={14} />
            </button>
            <IconButton label={t('integrations.unbindNamed', { name: binding.name })} onClick={() => {
              remove.reset()
              setDeleting(binding)
            }}><TrashIcon size={14} /></IconButton></> : <div className="outbound-channel-row">
              <ChannelRow binding={binding} connection={connections.find((connection) => connection.id === binding.connectionId)} />
            </div>}
          </li>)}
        </ul>}
        {mute.error && <p role="alert" className="field-error">{errorText(mute.error)}</p>}
        {(inherited.length > 0 || Boolean((agentHref || draft?.agentId) && configuration.data)) && <section className="outbound-channel-inherited">
          <div className="outbound-channel-heading">
            <div className="heading-with-info">
              <h3>{t('integrations.inheritedOutbound')}</h3>
              <InfoTip label={t('integrations.inheritedOutbound')}>{t('integrations.inheritedOutboundHelp')}</InfoTip>
            </div>
            {agentHref && <Link className="btn btn-ghost btn-sm" to={agentHref}>{t('integrations.openAgent')}</Link>}
          </div>
          {!inherited.length && <p className="field-hint">{t(configuration.data?.overridden?.length
            ? 'integrations.allInheritedOverridden' : 'integrations.noInheritedOutbound')}</p>}
          {inherited.length > 0 && <ul className="outbound-channel-list">
            {inherited.map((binding) => <li key={binding.id}>
              <div className="outbound-channel-row">
                <ChannelRow binding={binding} connection={connections.find((connection) => connection.id === binding.connectionId)} />
              </div>
              <IconButton label={t('integrations.overrideOutboundNamed', { name: binding.name })} disabled={mute.isPending}
                onClick={() => { mute.reset(); setOverride(binding) }}><PencilIcon size={14} /></IconButton>
              <IconButton label={t('integrations.disableInheritedNamed', { name: binding.name })} disabled={mute.isPending}
                onClick={() => mute.mutate(binding)}><StopIcon size={14} /></IconButton>
            </li>)}
          </ul>}
        </section>}
      </div>
    </Modal>
    <Modal open={canEdit && Boolean(deleting)} size="sm" title={t('integrations.unbind')} busy={remove.isPending}
      onClose={() => setDeleting(undefined)} footer={<>
        <Button variant="ghost" disabled={remove.isPending} onClick={() => setDeleting(undefined)}>{t('common.cancel')}</Button>
        <Button variant="danger" loading={remove.isPending} onClick={() => deleting && remove.mutate(deleting.id)}>{t('integrations.unbind')}</Button>
      </>}>
      {deleting && <p>{restored
        ? t('integrations.restoreInheritedConfirm', { name: deleting.name, inherited: restored.name })
        : t('integrations.unbindConfirm', { name: deleting.name })}</p>}
      {remove.error && <p role="alert" className="field-error">{errorText(remove.error)}</p>}
    </Modal>
  </>
}

function ChannelRow({ binding, connection }: { binding: ChannelBinding; connection?: Connector }) {
  const { t } = useI18n()
  const Icon = connection?.kind.startsWith('wecom') ? WeComIcon : connection ? WebhookIcon : ConnectorIcon
  let status = ''
  if (!binding.enabled) status = t('integrations.disabled')
  else if (connection && !connection.enabled) status = t('integrations.connectionDisabled')
  else if (connection?.kind === 'wecom' && connection.status !== 'connected') status = t(`connector.status.${connection.status}`)
  const recipient = binding.recipient && t(binding.recipient.chatType === 'group' ? 'integrations.groupRecipient' : 'integrations.singleRecipient', { name: binding.recipient.chatId })
  const destination = [connection?.name, recipient].filter(Boolean).join(' · ')
  return <>
    <span className="outbound-channel-name"><Icon size={16} /><span title={binding.name}>{binding.name}</span></span>
    <span className="outbound-channel-destination" title={destination} data-has-recipient={Boolean(recipient) || undefined}>
      {connection?.name && <span className="outbound-connection-name">{connection.name}</span>}
      {recipient && <span className="outbound-recipient-name" aria-label={recipient}>
        <span>{recipient}</span><span className="outbound-recipient-compact" aria-hidden="true">{binding.recipient?.chatId}</span>
      </span>}
    </span>
    {status && <span className="outbound-channel-status">{status}</span>}
  </>
}
