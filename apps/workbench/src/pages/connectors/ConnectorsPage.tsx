import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n/locales'
import { localizedText } from '@console/lib/text'
import { Button, Field, Input, Select } from '@console/components/ui'
import { CheckIcon, ChevronDownIcon, ConnectorIcon, PlusIcon, SendIcon, WeComIcon, WebhookIcon, WorkbenchIcon } from '@console/components/icons'
import type { IMConnectorInput } from '@console/types'
import { useShell } from '../shell/Shell'

type ConnectorKind = IMConnectorInput['kind']
type ChannelId = 'wecom' | 'custom_webhook'
type ConnectorChoice = { icon: typeof ConnectorIcon; title: MessageKey; description: MessageKey }
type ChannelChoice = ConnectorChoice & { id: ChannelId; kinds: readonly ConnectorKind[] }
type KindChoice = ConnectorChoice & { kind: ConnectorKind }

const channels: readonly ChannelChoice[] = [
  { id: 'wecom', kinds: ['wecom', 'wecom_webhook'], icon: WeComIcon, title: 'connector.channel.wecom', description: 'connector.channel.wecomHint' },
  { id: 'custom_webhook', kinds: ['custom_webhook'], icon: WebhookIcon, title: 'connector.channel.customWebhook', description: 'connector.channel.customWebhookHint' },
]
const connectionTypes: readonly KindChoice[] = [
  { kind: 'wecom', icon: WorkbenchIcon, title: 'connector.kind.bot', description: 'connector.kind.botHint' },
  { kind: 'wecom_webhook', icon: SendIcon, title: 'connector.kind.webhook', description: 'connector.kind.webhookHint' },
  { kind: 'custom_webhook', icon: WebhookIcon, title: 'connector.kind.customWebhook', description: 'connector.kind.customWebhookHint' },
]

const blank = (): IMConnectorInput => ({ kind: 'wecom', name: '', botId: '', secret: '', webhookUrl: '', agentId: '', allowedUsers: [], allowedChats: [], mentionName: '', enabled: true })

export function ConnectorsPage() {
  const { t, locale } = useI18n()
  const { connectorId } = useParams()
  const navigate = useNavigate()
  const { toggleNav } = useShell()
  const queryClient = useQueryClient()
  const connectors = useQuery({ queryKey: ['im-connectors'], queryFn: api.listIMConnectors, refetchInterval: 10000 })
  const agents = useQuery({ queryKey: ['agents'], queryFn: api.listAgents })
  const current = connectors.data?.items.find((c) => c.id === connectorId)
  const destinations = useQuery({ queryKey: ['im-connectors', current?.id, 'destinations'],
    queryFn: () => api.listIMDestinations(current!.id), enabled: !!current && current.kind === 'wecom', refetchInterval: 10000 })
  const [draft, setDraft] = useState<IMConnectorInput>(blank)
  const [channelId, setChannelId] = useState<ChannelId | null>(null)
  const [selectedKind, setSelectedKind] = useState<ConnectorKind | null>(null)
  const [usersText, setUsersText] = useState('')
  const [headersText, setHeadersText] = useState('')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  useEffect(() => {
    setDraft(current ? { kind: current.kind, name: current.name, botId: current.botId, secret: '', webhookUrl: '', agentId: current.agentId,
      allowedUsers: current.allowedUsers, allowedChats: current.allowedChats, mentionName: current.mentionName, enabled: current.enabled } : blank())
    setChannelId(current ? channels.find((channel) => channel.kinds.includes(current.kind))?.id ?? null : null)
    setSelectedKind(current?.kind ?? null)
    setUsersText((current?.allowedUsers ?? []).join('\n'))
    setHeadersText('')
    setError('')
  }, [current?.id, current?.updatedAt, connectorId])
  const patch = <K extends keyof IMConnectorInput>(key: K, value: IMConnectorInput[K]) =>
    setDraft((p) => ({ ...p, [key]: value }))
  const chooseChannel = (channel: ChannelChoice) => {
    if (current || !channel.kinds.length) return
    setChannelId(channel.id)
    setSelectedKind(null)
    setDraft(blank())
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
  const selectedChannel = current ? channels.find((channel) => channel.kinds.includes(current.kind))?.id : channelId
  const save = async (event: FormEvent) => {
    event.preventDefault(); setSaving(true); setError('')
    const payload = { ...draft, allowedUsers: usersText.split(/[\s,，]+/).map((v) => v.trim()).filter(Boolean) }
    try {
      if (draft.kind === 'custom_webhook' && headersText.trim()) {
        const parsed: unknown = JSON.parse(headersText)
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed) ||
          !Object.values(parsed).every((v) => typeof v === 'string')) {
          throw new Error(t('connector.customHeadersError'))
        }
        payload.headers = parsed as Record<string, string>
      }
      const saved = current ? await api.updateIMConnector(current.id, payload) : await api.createIMConnector(payload)
      await queryClient.invalidateQueries({ queryKey: ['im-connectors'] })
      navigate(`/connectors/${saved.connector.id}`, { replace: true })
    } catch (err) { setError(err instanceof ApiError ? Object.values(err.fields).join(' · ') || err.message : String(err)) }
    finally { setSaving(false) }
  }
  const remove = async () => {
    if (!current || !window.confirm(t('connector.deleteConfirm'))) return
    try { await api.deleteIMConnector(current.id); await queryClient.invalidateQueries({ queryKey: ['im-connectors'] }); navigate('/connectors') }
    catch (err) { setError(String(err)) }
  }
  const select = (id: string) => { navigate(`/connectors/${id}`); if (window.innerWidth < 768) toggleNav() }

  return <>
    <aside className="wb-panel">
      <div className="wb-section-head">
        <button type="button" className="wb-section-title" onClick={toggleNav}>{t('connector.title')} <ChevronDownIcon size={12} /></button>
        <button className="ag-panel-new" type="button" aria-label={t('connector.new')} onClick={() => select('new')}><PlusIcon size={16} /></button>
      </div>
      <div className="wb-panel-scroll ag-list">
        {(connectors.data?.items ?? []).map((c) => <button key={c.id} type="button" className={`ag-row${c.id === connectorId ? ' ag-row-active' : ''}`} onClick={() => select(c.id)}>
          <span className="ag-row-icon"><ConnectorIcon size={16} /></span>
          <span className="ag-row-text"><span className="ag-row-name">{c.name}</span><span className="ag-row-meta">{t(c.kind === 'wecom' ? 'connector.kind.bot' : c.kind === 'custom_webhook' ? 'connector.kind.customWebhook' : 'connector.kind.webhook')} · {t(`connector.status.${c.status}`)}</span></span>
        </button>)}
        {!connectors.isPending && !connectors.data?.items.length && <p className="wb-nav-empty">{t('connector.empty')}</p>}
      </div>
    </aside>
    <main className="wb-main automation-main">
      {connectorId && (connectorId === 'new' || current) ? <div className="automation-content" key={connectorId}>
        <div className="automation-heading"><span className="automation-heading-icon"><ConnectorIcon size={22} /></span>
          <div><h1>{current ? t('connector.edit') : t('connector.new')}</h1><p>{t('connector.description')}</p></div></div>
        {current && <div className={`automation-connection automation-connection-${current.status}`} role="status">
          <strong>{t(`connector.status.${current.status}`)}</strong>
          {current.lastError && <span>{current.lastError}</span>}
          {current.status === 'connecting' && <span>{t('connector.connectingHint')}</span>}
        </div>}
        <form className="automation-form" onSubmit={save}>
          <section className="connector-section" aria-labelledby="connector-channel-heading">
            <div className="connector-section-heading"><span className="connector-step-number">01</span><div>
              <h2 id="connector-channel-heading">{t('connector.channel')}</h2><p>{t('connector.channelHint')}</p>
            </div></div>
            <div className="connector-channel-grid" role="group" aria-label={t('connector.channel')}>
              {channels.map((channel) => {
                const Icon = channel.icon
                const selected = selectedChannel === channel.id
                return <button key={channel.id} className={`connector-choice${selected ? ' connector-choice-selected' : ''}`}
                  type="button" disabled={!!current} aria-pressed={selected} onClick={() => chooseChannel(channel)}>
                  <span className="connector-choice-icon"><Icon size={23} /></span>
                  {selected && <span className="connector-choice-check"><CheckIcon size={12} /></span>}
                  <span className="connector-choice-title">{t(channel.title)}</span>
                  <span className="connector-choice-description">{t(channel.description)}</span>
                </button>
              })}
            </div>
          </section>
          {selectedChannel && <section className="connector-section" aria-labelledby="connector-type-heading">
            <div className="connector-section-heading"><span className="connector-step-number">02</span><div>
              <h2 id="connector-type-heading">{t('connector.kind')}</h2><p>{t('connector.kindHint')}</p>
            </div></div>
            <div className="connector-type-grid" role="group" aria-label={t('connector.kind')}>
              {connectionTypes.filter((option) => channels.find((channel) => channel.id === selectedChannel)?.kinds.includes(option.kind)).map((option) => {
                const Icon = option.icon
                const selected = visibleKind === option.kind
                return <button key={option.kind} className={`connector-choice connector-type-choice${selected ? ' connector-choice-selected' : ''}`}
                  type="button" disabled={!!current} aria-pressed={selected} onClick={() => chooseKind(option.kind)}>
                  <span className="connector-choice-icon"><Icon size={21} /></span>
                  {selected && <span className="connector-choice-check"><CheckIcon size={12} /></span>}
                  <span className="connector-choice-title">{t(option.title)}</span>
                  <span className="connector-choice-description">{t(option.description)}</span>
                </button>
              })}
            </div>
          </section>}
          {visibleKind && <section className="connector-section connector-config" aria-labelledby="connector-config-heading">
            <div className="connector-section-heading"><span className="connector-step-number">03</span><div>
              <h2 id="connector-config-heading">{t('connector.configuration')}</h2><p>{t('connector.configurationHint')}</p>
            </div></div>
            <Field label={t('connector.name')} htmlFor="connector-name"><Input id="connector-name" required maxLength={120} value={draft.name} onChange={(e) => patch('name', e.target.value)} placeholder={t('connector.namePlaceholder')} /></Field>
          {draft.kind === 'wecom' ? <>
            <Field label={t('connector.botId')} htmlFor="connector-bot-id" hint={t('connector.botIdHint')}>
              <Input id="connector-bot-id" required value={draft.botId} onChange={(e) => patch('botId', e.target.value)} autoComplete="off" /></Field>
            <Field label={t('connector.secret')} htmlFor="connector-secret" hint={current ? t('connector.secretKeep', { hint: current.secretHint }) : t('connector.secretHint')}>
              <Input id="connector-secret" type="password" required={!current} value={draft.secret} onChange={(e) => patch('secret', e.target.value)} autoComplete="new-password" /></Field>
            <a className="automation-link" href="https://developer.work.weixin.qq.com/document/path/101463" target="_blank" rel="noopener noreferrer">{t('connector.wecomDocs')}</a>
            <Field label={t('connector.agent')} htmlFor="connector-agent"><Select id="connector-agent" required value={draft.agentId} onChange={(e) => patch('agentId', e.target.value)}>
              <option value="">{t('connector.pickAgent')}</option>
              {(agents.data?.items ?? []).map((a) => <option key={a.id} value={a.id}>{localizedText(a.name, a.defaultLocale, locale)}</option>)}
            </Select></Field>
            {agents.data?.items.length === 0 && <a className="automation-link" href="/agents/new">{t('connector.createAgent')}</a>}
            <Field label={t('connector.allow')} htmlFor="connector-allowed" hint={t('connector.allowHint')}>
              <textarea id="connector-allowed" className="input automation-textarea" required rows={4} value={usersText} onChange={(e) => setUsersText(e.target.value)} placeholder="zhangsan\nlisi" /></Field>
            <div className="automation-divider"><span>{t('connector.groupAccess')}</span></div>
            <p className="automation-hint">{t('connector.groupHint')}</p>
            <Field label={t('connector.mentionName')} htmlFor="connector-mention" hint={t('connector.mentionHint')}>
              <Input id="connector-mention" value={draft.mentionName} onChange={(e) => patch('mentionName', e.target.value)} placeholder={t('connector.mentionPlaceholder')} /></Field>
            <Field label={t('connector.approvedGroups')}>
              <div className="automation-choices">
                {(destinations.data?.items ?? []).filter((d) => d.chatType === 'group').map((d) => <label key={d.chatId} className="automation-check">
                  <input type="checkbox" checked={draft.allowedChats.includes(d.chatId)} onChange={(e) => patch('allowedChats', e.target.checked ? [...draft.allowedChats, d.chatId] : draft.allowedChats.filter((id) => id !== d.chatId))} />{d.chatId}
                </label>)}
                {current && !destinations.data?.items.some((d) => d.chatType === 'group') && <span className="automation-hint">{t('connector.noGroups')}</span>}
              </div>
            </Field>
            <div className="automation-warning">{t('connector.security')}</div>
          </> : draft.kind === 'wecom_webhook' ? <>
            <Field label={t('connector.webhookUrl')} htmlFor="connector-webhook-url" hint={current ? t('connector.webhookKeep') : t('connector.webhookHint')}>
              <Input id="connector-webhook-url" type="password" required={!current} value={draft.webhookUrl} onChange={(e) => patch('webhookUrl', e.target.value)}
                autoComplete="new-password" placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…" /></Field>
            <a className="automation-link" href="https://open.work.weixin.qq.com/help2/pc/14931" target="_blank" rel="noopener noreferrer">{t('connector.webhookDocs')}</a>
            <div className="automation-warning">{t('connector.webhookLimit')}</div>
          </> : <>
            <Field label={t('connector.customUrl')} htmlFor="connector-custom-url" hint={current ? t('connector.customUrlKeep') : t('connector.customUrlHint')}>
              <Input id="connector-custom-url" type="password" required={!current} maxLength={2048} value={draft.webhookUrl}
                onChange={(e) => patch('webhookUrl', e.target.value)} autoComplete="new-password" placeholder="https://hooks.example.com/facetivo" /></Field>
            <Field label={t('connector.customHeaders')} htmlFor="connector-custom-headers" hint={t('connector.customHeadersHint')}>
              <textarea id="connector-custom-headers" className="input automation-textarea" rows={3} spellCheck={false}
                value={headersText} onChange={(e) => setHeadersText(e.target.value)} placeholder='{"Authorization":"Bearer …"}' /></Field>
            <div className="automation-warning">{t('connector.customFormat')}</div>
          </>}
          <label className="automation-check"><input type="checkbox" checked={draft.enabled} onChange={(e) => patch('enabled', e.target.checked)} />{t(draft.kind === 'wecom' ? 'connector.enabled' : 'connector.webhookEnabled')}</label>
          {error && <p className="automation-error" role="alert">{error}</p>}
            <div className="automation-actions"><Button type="submit" variant="primary" loading={saving}>{t('common.save')}</Button>
              {current && <Button type="button" variant="danger" onClick={remove}>{t('common.delete')}</Button>}</div>
          </section>}
        </form>
      </div> : <div className="ag-empty-main"><span className="ag-empty-glyph"><ConnectorIcon size={26} /></span>
        <h1 className="ag-empty-title">{t('connector.landing')}</h1><p className="ag-empty-text">{t('connector.description')}</p>
        <Button variant="primary" icon={<PlusIcon size={14} />} onClick={() => navigate('/connectors/new')}>{t('connector.new')}</Button>
      </div>}
    </main>
  </>
}
