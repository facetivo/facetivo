import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Field, Modal, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { ApiError, api } from '@console/lib/api'
import type { Preset } from '@console/types'

export function PresetsDialog({ open, onClose, available, installed, busy, onToggle }: {
  open: boolean
  onClose: () => void
  available: Preset[]
  installed: Preset[]
  busy: boolean
  onToggle: (key: string, installed: boolean) => void
}) {
  const { t } = useI18n()
  return (
    <Modal open={open} onClose={onClose} title={t('presets.title')} size="md">
      <div className="wb-context-list">
        {available.length === 0 ? <p className="wb-pane-empty">{t('presets.emptyTitle')}</p> : null}
        {available.map((preset) => {
          const has = installed.some((one) => one.id === preset.id)
          return <div key={preset.id} className="wb-context-row">
            <span className="wb-row-text">
              <span className="wb-row-title"><span className="wb-row-name">{preset.title}</span></span>
              <span className="wb-row-meta">/{preset.key} · {t(`presets.kind.${preset.kind}`)}</span>
            </span>
            <Button size="sm" variant={has ? 'secondary' : 'primary'} loading={busy}
              onClick={() => onToggle(preset.key, has)}>
              {has ? t('common.delete') : t('common.add')}
            </Button>
          </div>
        })}
      </div>
    </Modal>
  )
}

type ChatType = 'single' | 'group' | 'webhook'

export function ChannelsDialog({ open, onClose, conversationId }: {
  open: boolean
  onClose: () => void
  conversationId: string | null
}) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const [channelId, setChannelId] = useState('')
  const [chatType, setChatType] = useState<ChatType>('webhook')
  const [chatId, setChatId] = useState('')
  const [condition, setCondition] = useState('')
  const [error, setError] = useState('')
  const enabled = open && Boolean(conversationId)

  const channels = useQuery({
    queryKey: ['conversation-channels', conversationId],
    queryFn: () => api.listConversationChannels(conversationId as string),
    enabled,
  })
  const connectors = useQuery({ queryKey: ['connectors'], queryFn: api.listConnectors, enabled })
  const selected = connectors.data?.items.find((one) => one.id === channelId)
  const destinations = useQuery({
    queryKey: ['connectors', channelId, 'destinations'],
    queryFn: () => api.listConnectorDestinations(channelId),
    enabled: enabled && selected?.kind === 'wecom',
  })

  useEffect(() => {
    if (!open) {
      setChannelId('')
      setChatType('webhook')
      setChatId('')
      setCondition('')
      setError('')
    }
  }, [open])

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['conversation-channels', conversationId] })
  }
  const bind = useMutation({
    mutationFn: () => api.bindConversationChannel(conversationId as string, {
      channelId, chatType, chatId, condition: condition.trim(),
    }),
    onSuccess: () => {
      refresh()
      setChatId('')
      setCondition('')
      setError('')
    },
    onError: (err) => setError(err instanceof ApiError
      ? Object.values(err.fields).join(' · ') || err.message : String(err)),
  })
  const remove = useMutation({
    mutationFn: (id: string) => api.deleteConversationChannel(conversationId as string, id),
    onSuccess: refresh,
    onError: (err) => setError(String(err)),
  })

  const chooseConnector = (id: string) => {
    const next = connectors.data?.items.find((one) => one.id === id)
    setChannelId(id)
    setChatType(next?.kind === 'wecom' ? 'single' : 'webhook')
    setChatId('')
  }
  const nameOf = (id: string) => connectors.data?.items.find((one) => one.id === id)?.name ?? id

  return (
    <Modal open={open} onClose={onClose} title={t('channel.title')} size="lg">
      <div className="wb-context-list">
        {(channels.data?.items ?? []).length === 0
          ? <p className="wb-pane-empty">{t('channel.empty')}</p>
          : (channels.data?.items ?? []).map((channel) => <div key={channel.id} className="wb-context-row">
              <span className="wb-row-text">
                <span className="wb-row-title"><span className="wb-row-name">{nameOf(channel.channelId)}</span></span>
                <span className="wb-row-meta">{channel.chatId || channel.chatType} · {channel.condition}</span>
              </span>
              <Button size="sm" variant="ghost" loading={remove.isPending}
                onClick={() => remove.mutate(channel.id)}>{t('common.delete')}</Button>
            </div>)}
      </div>

      <div className="wb-context-form">
        <Field label={t('channel.connector')} htmlFor="channel-connector">
          <Select id="channel-connector" value={channelId} onChange={(event) => chooseConnector(event.target.value)}>
            <option value="">{t('channel.pickConnector')}</option>
            {(connectors.data?.items ?? []).filter((one) => one.enabled).map((one) =>
              <option key={one.id} value={one.id}>{one.name}</option>)}
          </Select>
        </Field>
        {selected?.kind === 'wecom' ? <Field label={t('channel.destination')} htmlFor="channel-destination">
          <Select id="channel-destination" value={chatId ? `${chatType}:${chatId}` : ''} onChange={(event) => {
            const [type, id] = event.target.value.split(':')
            setChatType((type as ChatType) || 'single')
            setChatId(id ?? '')
          }}>
            <option value="">{t('channel.pickDestination')}</option>
            {(destinations.data?.items ?? []).map((one) =>
              <option key={`${one.chatType}:${one.chatId}`} value={`${one.chatType}:${one.chatId}`}>{one.chatId}</option>)}
          </Select>
        </Field> : null}
        <Field label={t('channel.condition')} htmlFor="channel-condition" hint={t('channel.conditionHint')}>
          <textarea id="channel-condition" className="text-area" rows={3} value={condition}
            maxLength={2000} onChange={(event) => setCondition(event.target.value)} />
        </Field>
        {error ? <p className="field-error">{error}</p> : null}
        <div className="automation-actions">
          <Button variant="primary" loading={bind.isPending}
            disabled={!channelId || !condition.trim() || (selected?.kind === 'wecom' && !chatId)}
            onClick={() => bind.mutate()}>{t('channel.bind')}</Button>
        </div>
      </div>
    </Modal>
  )
}
