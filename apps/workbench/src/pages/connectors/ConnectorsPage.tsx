import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import type { MessageKey } from '@console/i18n/locales'
import { localizedText } from '@console/lib/text'
import { Button, Field, Input, Select } from '@console/components/ui'
import { CheckIcon, ChevronDownIcon, ConnectorIcon, PlusIcon, SendIcon, WeComIcon, WebhookIcon, WorkbenchIcon } from '@console/components/icons'
import type { ConnectorInput, IMConnectorSettings } from '@console/types'
import { useSpace } from '../../state/space'
import { PanelBar, usePaneOpen, WorkPane } from '../shell/Pane'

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

export function ConnectorsPage() {
  const { t, locale } = useI18n()
  const { connectorId } = useParams()
  const navigate = useNavigate()
  const space = useSpace()
  const [open, setOpen] = usePaneOpen('connectors')
  const queryClient = useQueryClient()
  const connectors = useQuery({ queryKey: ['connectors'], queryFn: api.listConnectors, refetchInterval: 10000 })
  const agents = useQuery({ queryKey: ['agents', 'connector-options'], queryFn: () => api.listAgents({ pageSize: 100 }) })
  const current = connectors.data?.items.find((c) => c.id === connectorId)
  const destinations = useQuery({ queryKey: ['connectors', current?.id, 'destinations'],
    queryFn: () => api.listConnectorDestinations(current!.id), enabled: !!current && current.kind === 'wecom', refetchInterval: 10000 })
  const [draft, setDraft] = useState<ConnectorInput>(blank)
  const [channelId, setChannelId] = useState<ChannelId | null>(null)
  const [selectedKind, setSelectedKind] = useState<ConnectorKind | null>(null)
  const [groupExpanded, setGroupExpanded] = useState(false)
  const [usersText, setUsersText] = useState('')
  const [headersText, setHeadersText] = useState('')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  useEffect(() => {
    setDraft(current ? { category: current.category, kind: current.kind, name: current.name, enabled: current.enabled,
      im: current.im ? { botId: current.im.botId, agentId: current.im.agentId, allowedUsers: current.im.allowedUsers,
        allowedChats: current.im.allowedChats, mentionName: current.im.mentionName } : blankIM(),
      secret: '', webhookUrl: current.im?.webhookUrl ?? '' } : blank())
    setChannelId(current ? channels.find((channel) => channel.kinds.includes(current.kind))?.id ?? null : null)
    setSelectedKind(current?.kind ?? null)
    setGroupExpanded(!!current?.im && (!!current.im.mentionName || current.im.allowedChats.length > 0))
    setUsersText((current?.im?.allowedUsers ?? []).join('\n'))
    setHeadersText('')
    setError('')
  }, [current?.id, current?.updatedAt, connectorId])
  const patch = <K extends keyof ConnectorInput>(key: K, value: ConnectorInput[K]) =>
    setDraft((p) => ({ ...p, [key]: value }))
  const patchIM = <K extends keyof IMConnectorSettings>(key: K, value: IMConnectorSettings[K]) =>
    setDraft((p) => ({ ...p, im: { ...p.im, [key]: value } }))
  const chooseChannel = (channel: ChannelChoice) => {
    if (current) return
    setChannelId(channel.id)
    setSelectedKind(null)
    setDraft(blank())
    setGroupExpanded(false)
    setUsersText('')
    setHeadersText('')
    setError('')
  }
  const chooseKind = (kind: ConnectorKind) => {
    if (current || !channels.find((channel) => channel.id === channelId)?.kinds.includes(kind)) return
    setSelectedKind(kind)
    setDraft({ ...blank(), kind })
    setUsersText('')
    setHeadersText('')
    setError('')
  }
  const visibleKind = current?.kind ?? selectedKind
  const save = async (event: FormEvent) => {
    event.preventDefault(); setSaving(true); setError('')
    const payload = { ...draft, im: { ...draft.im, allowedUsers: usersText.split(/[\s,，]+/).map((v) => v.trim()).filter(Boolean) } }
    try {
      if (draft.kind === 'custom_webhook' && headersText.trim()) {
        const parsed: unknown = JSON.parse(headersText)
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed) ||
          !Object.values(parsed).every((v) => typeof v === 'string')) {
          throw new Error(t('connector.customHeadersError'))
        }
        payload.headers = parsed as Record<string, string>
      }
      press('connector.create')
      const saved = current ? await api.updateConnector(current.id, payload) : await api.createConnector(payload)
      await queryClient.invalidateQueries({ queryKey: ['connectors'] })
      navigate(space.href(`/connectors/${saved.connector.id}`), { replace: true })
    } catch (err) { setError(err instanceof ApiError ? Object.values(err.fields).join(' · ') || err.message : String(err)) }
    finally { setSaving(false) }
  }
  const remove = async () => {
    if (!current || !window.confirm(t('connector.deleteConfirm'))) return
    press('connector.delete')
    try { await api.deleteConnector(current.id); await queryClient.invalidateQueries({ queryKey: ['connectors'] }); navigate(space.href('/connectors')) }
    catch (err) { setError(String(err)) }
  }
  const select = (id: string) => navigate(space.href(`/connectors/${encodeURIComponent(id)}`))

  return <WorkPane label={t('connector.title')} listHref={space.href('/connectors')} open={open} onOpenChange={setOpen}
    head={<h1 className="wb-page-title">{t('connector.title')}</h1>}
    panel={<>
      <PanelBar label={t('connector.title')} count={connectors.data?.items.length}
        action={<button className="wb-pane-btn" type="button" aria-label={t('connector.new')} onClick={() => select('new')}><PlusIcon size={16} /></button>} />
      <div className="wb-pane-scroll">
        {(connectors.data?.items ?? []).map((c) => <button key={c.id} type="button" className={`wb-row${c.id === connectorId ? ' wb-row-on' : ''}`} onClick={() => select(c.id)}>
          <span className="wb-row-icon"><ConnectorIcon size={16} /></span>
          <span className="wb-row-text"><span className="wb-row-title"><span className="wb-row-name">{c.name}</span></span>
            <span className="wb-row-meta">{t(c.kind === 'wecom' ? 'connector.kind.bot' : c.kind === 'custom_webhook' ? 'connector.kind.customWebhook' : 'connector.kind.webhook')} · {t(`connector.status.${c.status}`)}</span></span>
        </button>)}
        {!connectors.isPending && !connectors.data?.items.length && <p className="wb-pane-empty">{t('connector.empty')}</p>}
      </div>
    </>}>
    <div className="automation-main">
      {connectorId && (connectorId === 'new' || current) ? <div className="automation-content connector-content" key={connectorId}>
        <div className="automation-heading"><span className="automation-heading-icon"><ConnectorIcon size={22} /></span>
          <div className="connector-heading-title"><h1>{current ? current.name : t('connector.new')}</h1>
            {current && <span className="connector-kind-note">{t(connectionTypes.find((option) => option.kind === current.kind)?.title ?? 'connector.title')}</span>}
          </div></div>
        {current && <div className={`automation-connection automation-connection-${current.status}`} role="status">
          <strong>{t(`connector.status.${current.status}`)}</strong>
          {current.lastError && <span>{current.lastError}</span>}
        </div>}
        <form className="automation-form" onSubmit={save}>
          {!current && <section className="connector-section" aria-labelledby="connector-channel-heading">
            <h2 id="connector-channel-heading" className="connector-section-title">{t('connector.channel')}</h2>
            <div className="connector-channel-grid" role="group" aria-label={t('connector.channel')}>
              {channels.map((channel) => {
                const Icon = channel.icon
                const selected = channelId === channel.id
                return <button key={channel.id} className={`connector-choice${selected ? ' connector-choice-selected' : ''}`}
                  type="button" aria-pressed={selected} onClick={() => chooseChannel(channel)}>
                  <span className="connector-choice-icon"><Icon size={18} /></span>
                  {selected && <span className="connector-choice-check"><CheckIcon size={12} /></span>}
                  <span className="connector-choice-title">{t(channel.title)}</span>
                </button>
              })}
            </div>
          </section>}
          {!current && channelId && <section className="connector-section" aria-labelledby="connector-type-heading">
            <h2 id="connector-type-heading" className="connector-section-title">{t('connector.kind')}</h2>
            <div className="connector-type-grid" role="group" aria-label={t('connector.kind')}>
              {connectionTypes.filter((option) => channels.find((channel) => channel.id === channelId)?.kinds.includes(option.kind)).map((option) => {
                const Icon = option.icon
                const selected = visibleKind === option.kind
                return <button key={option.kind} className={`connector-choice${selected ? ' connector-choice-selected' : ''}`}
                  type="button" aria-pressed={selected} onClick={() => chooseKind(option.kind)}>
                  <span className="connector-choice-icon"><Icon size={18} /></span>
                  {selected && <span className="connector-choice-check"><CheckIcon size={12} /></span>}
                  <span className="connector-choice-title">{t(option.choiceTitle)}</span>
                </button>
              })}
            </div>
          </section>}
          {visibleKind && <section className="connector-section connector-config" aria-label={t('connector.configuration')}>
            <Field label={t('connector.name')} htmlFor="connector-name"><Input id="connector-name" required maxLength={120} value={draft.name} onChange={(e) => patch('name', e.target.value)} placeholder={t('connector.namePlaceholder')} /></Field>
          {draft.kind === 'wecom' ? <>
            <Field label={t('connector.botId')} htmlFor="connector-bot-id">
              <Input id="connector-bot-id" required value={draft.im.botId} onChange={(e) => patchIM('botId', e.target.value)} autoComplete="off" /></Field>
            <Field label={t('connector.secret')} htmlFor="connector-secret" hint={current ? t('connector.secretKeep') : undefined}>
              <Input id="connector-secret" type="password" required={!current} value={draft.secret} onChange={(e) => patch('secret', e.target.value)} autoComplete="new-password" /></Field>
            <a className="automation-link" href="https://developer.work.weixin.qq.com/document/path/101463" target="_blank" rel="noopener noreferrer">{t('connector.wecomDocs')}</a>
            <Field label={t('connector.agent')} htmlFor="connector-agent"><Select id="connector-agent" required value={draft.im.agentId} onChange={(e) => patchIM('agentId', e.target.value)}>
              <option value="">{t('connector.pickAgent')}</option>
              {(agents.data?.items ?? []).map((a) => <option key={a.id} value={a.id}>{localizedText(a.name, a.defaultLocale, locale)}</option>)}
            </Select></Field>
            {agents.data?.items.length === 0 && <a className="automation-link" href={space.href('/agents/new')} onClick={() => press('connector.createAgent')}>{t('connector.createAgent')}</a>}
            <Field label={t('connector.allow')} htmlFor="connector-allowed" hint={t('connector.allowHint')}>
              <textarea id="connector-allowed" className="input automation-textarea" required rows={2} value={usersText} onChange={(e) => setUsersText(e.target.value)} placeholder="zhangsan\nlisi" /></Field>
            <div className="connector-group-settings">
              <button type="button" className="connector-group-toggle" aria-expanded={groupExpanded} aria-controls="connector-group-fields" onClick={() => setGroupExpanded((expanded) => !expanded)}>
                {t('connector.groupAccess')} <ChevronDownIcon size={14} />
              </button>
              <div id="connector-group-fields" className="connector-group-fields" hidden={!groupExpanded}>
                {!current && <p className="automation-hint">{t('connector.groupHint')}</p>}
                <Field label={t('connector.mentionName')} htmlFor="connector-mention" hint={t('connector.mentionHint')}>
                  <Input id="connector-mention" value={draft.im.mentionName} onChange={(e) => patchIM('mentionName', e.target.value)} placeholder={t('connector.mentionPlaceholder')} /></Field>
                {current && <Field label={t('connector.approvedGroups')}>
                  <div className="automation-choices">
                    {(destinations.data?.items ?? []).filter((d) => d.chatType === 'group').map((d) => <label key={d.chatId} className="automation-check">
                      <input type="checkbox" checked={draft.im.allowedChats.includes(d.chatId)} onChange={(e) => patchIM('allowedChats', e.target.checked ? [...draft.im.allowedChats, d.chatId] : draft.im.allowedChats.filter((id) => id !== d.chatId))} />{d.chatId}
                    </label>)}
                    {!destinations.data?.items.some((d) => d.chatType === 'group') && <span className="automation-hint">{t('connector.noGroups')}</span>}
                  </div>
                </Field>}
              </div>
            </div>
          </> : draft.kind === 'wecom_webhook' ? <>
            <Field label={t('connector.webhookUrl')} htmlFor="connector-webhook-url" hint={current ? t('connector.webhookKeep') : undefined}>
              <Input id="connector-webhook-url" type="text" required={!current} value={draft.webhookUrl} onChange={(e) => patch('webhookUrl', e.target.value)}
                autoComplete="off" spellCheck={false} placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…" /></Field>
            <a className="automation-link" href="https://open.work.weixin.qq.com/help2/pc/14931" target="_blank" rel="noopener noreferrer">{t('connector.webhookDocs')}</a>
          </> : <>
            <Field label={t('connector.customUrl')} htmlFor="connector-custom-url" hint={current ? t('connector.customUrlKeep') : t('connector.customUrlHint')}>
              <Input id="connector-custom-url" type="text" required={!current} maxLength={2048} value={draft.webhookUrl}
                onChange={(e) => patch('webhookUrl', e.target.value)} autoComplete="off" spellCheck={false}
                placeholder="https://hooks.example.com/facetivo" /></Field>
            <Field label={t('connector.customHeaders')} htmlFor="connector-custom-headers" hint={current ? t('connector.customHeadersKeep') : undefined}>
              <textarea id="connector-custom-headers" className="input automation-textarea" rows={2} spellCheck={false}
                value={headersText} onChange={(e) => setHeadersText(e.target.value)} placeholder='{"Authorization":"Bearer …"}' /></Field>
          </>}
          <label className="automation-check"><input type="checkbox" checked={draft.enabled} onChange={(e) => patch('enabled', e.target.checked)} />{t(draft.kind === 'wecom' ? 'connector.enabled' : 'connector.webhookEnabled')}</label>
          {error && <p className="automation-error" role="alert">{error}</p>}
            <div className="automation-actions"><Button type="submit" variant="primary" loading={saving}>{t('common.save')}</Button>
              {current && <Button type="button" variant="danger" onClick={remove}>{t('common.delete')}</Button>}</div>
          </section>}
        </form>
      </div> : <div className="ag-empty-main"><span className="ag-empty-glyph"><ConnectorIcon size={26} /></span>
        <h1 className="ag-empty-title">{t('connector.landing')}</h1>
        <Button variant="primary" icon={<PlusIcon size={14} />} onClick={() => select('new')}>{t('connector.new')}</Button>
      </div>}
    </div>
  </WorkPane>
}
