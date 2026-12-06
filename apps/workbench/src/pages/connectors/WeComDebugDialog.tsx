import { Fragment, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Field, IconButton, Input, Modal, Spinner } from '@console/components/ui'
import { CheckIcon, CopyIcon, InfoIcon, RobotIcon, SendIcon, WeComIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n/locales'
import { workbenchApi as api } from '@console/lib/api'
import type { Connector, WeComDebugSession } from '@console/types'
import { copyText } from '../../clipboard'

type DebugItem = NonNullable<WeComDebugSession['items']>[number]
const stageKeys = ['callback', 'admission', 'trigger', 'reply_mode', 'dispatch', 'stream_authorization', 'stream_update', 'stream_finish', 'answer']
const outcomeKeys = ['admitted', 'denied', 'unavailable', 'no_trigger', 'invalid_input', 'filtered', 'off', 'tool', 'assistant',
  'failed', 'connection_closed', 'acknowledged', 'rejected', 'ack_timeout', 'ack_interrupted', 'write_failed', 'empty']

const failedOutcomes = new Set(['denied', 'unavailable', 'no_trigger', 'invalid_input', 'failed', 'connection_closed',
  'rejected', 'ack_timeout', 'ack_interrupted', 'write_failed'])

function Diagnostics({ item, formatTime }: { item: DebugItem; formatTime: (date: string) => string }) {
  const { t } = useI18n()
  const agentInput = item.messages?.find((message) => message.role === 'user')?.content
  return <div id={`debug-diagnostics-${item.id}`} className="connector-debug-diagnostics">
    {item.input && agentInput && item.input !== agentInput && <div className="connector-debug-message">
      <strong>{t('connector.debug.role.user')}</strong>
      <p>{agentInput}</p>
    </div>}
    <dl className="connector-debug-ids">
      {([['messageId', item.messageId], ['senderId', item.senderId], ['requestId', item.requestId], ['streamId', item.streamId], ['turnId', item.turnId],
        ['turnStatus', item.turnStatus], ['errorCode', item.errorCode]] as const).filter(([, value]) => value).map(([key, value]) =>
        <div key={key}><dt>{t(`connector.debug.${key}`)}</dt><dd><code>{value}</code></dd></div>)}
    </dl>
    {item.events?.length ? <ul className="connector-debug-events">
      {item.events.map((event, index) => <li key={index}>
        <time dateTime={event.at}>{formatTime(event.at)}</time>
        <span>{stageKeys.includes(event.stage) ? t(`connector.debug.stage.${event.stage}` as MessageKey) : event.stage}</span>
        <span>{outcomeKeys.includes(event.outcome) ? t(`connector.debug.outcome.${event.outcome}` as MessageKey) : event.outcome}
          {event.vendorCode ? ` (${event.vendorCode})` : ''}</span>
        <small>{[event.elapsedMs && `${event.elapsedMs} ms`, event.bytes && `${event.bytes} B`].filter(Boolean).join(' · ')}</small>
      </li>)}
    </ul> : null}
  </div>
}

type TimelineEntry = {
  id: string
  at: string
  role: 'wecom' | 'user' | 'assistant' | 'reply' | 'authorization'
  content?: string
  callback?: DebugItem
}

function timelineEntries(items: DebugItem[], authorizedAt: string | undefined, includeHistory: boolean, hasEarlier: boolean, latest: boolean) {
  const entries: TimelineEntry[] = items.slice().reverse().flatMap((item): TimelineEntry[] => {
    const agentInput = item.messages?.find((message) => message.role === 'user')
    return [{
      id: item.id,
      at: item.receivedAt,
      role: item.input || !agentInput ? 'wecom' : 'user',
      content: item.input || agentInput?.content,
      callback: item,
    }, ...(item.messages ?? []).flatMap((message, index): TimelineEntry[] => message.role === 'user' ? [] : [{
      id: `${item.id}-${index}`,
      at: message.createdAt ?? item.receivedAt,
      role: message.role,
      content: message.content,
    }])]
  })
  const chronology = (entry: TimelineEntry) => Date.parse(entry.at)
  entries.sort((a, b) => chronology(a) - chronology(b))
  if (includeHistory && authorizedAt && entries.length) {
    const granted = Date.parse(authorizedAt)
    const split = entries.findIndex((entry) => chronology(entry) >= granted)
    if (split > 0 || split === 0 && !hasEarlier || split === -1 && latest) {
      entries.splice(split === -1 ? entries.length : split, 0, { id: 'authorization', at: authorizedAt, role: 'authorization' })
    }
  }
  return entries
}

function DebugTimeline({ items, authorizedAt, includeHistory, hasEarlier, latest, formatTime }: {
  items: DebugItem[]
  authorizedAt?: string
  includeHistory: boolean
  hasEarlier: boolean
  latest: boolean
  formatTime: (date: string) => string
}) {
  const { t, locale } = useI18n()
  const [open, setOpen] = useState<string>()
  const day = new Intl.DateTimeFormat(locale, { dateStyle: 'medium' })
  const entries = timelineEntries(items, authorizedAt, includeHistory, hasEarlier, latest)
  const days = entries.map((entry) => day.format(new Date(entry.at)))
  return <ol className="connector-debug-timeline" aria-label={t('connector.debug.timeline')}>
    {entries.map((entry, index) => {
      const item = entry.callback
      const expanded = item?.id !== undefined && open === item.id
      const failure = item?.events?.filter((event) => failedOutcomes.has(event.outcome)).at(-1)
      const Icon = entry.role === 'assistant' ? RobotIcon : entry.role === 'reply' ? SendIcon : WeComIcon
      const roleLabel = entry.role === 'authorization' ? 'connector.debug.authorized'
        : entry.role === 'wecom' ? (entry.content ? 'connector.debug.inboundText' : 'connector.debug.callback')
          : `connector.debug.role.${entry.role}` as const
      return <Fragment key={entry.id}>
        {days[index] !== days[index - 1] && <li className="connector-debug-day">{days[index]}</li>}
        {entry.role === 'authorization' ? <li className="connector-debug-authorized">
          <span>{t(roleLabel)}</span><time dateTime={entry.at}>{formatTime(entry.at)}</time>
        </li> : <li className="connector-debug-entry" data-role={entry.role}>
          <span className="connector-debug-node" aria-hidden="true"><Icon size={15} /></span>
          <div className="connector-debug-message">
            <div className="connector-debug-message-meta">
              <strong>{t(roleLabel)}</strong>
              <time dateTime={entry.at}>{formatTime(entry.at)}</time>
              {failure && <span className="connector-debug-failure">
                {t(`connector.debug.outcome.${failure.outcome}` as MessageKey)}{failure.vendorCode ? ` (${failure.vendorCode})` : ''}
              </span>}
              {item && <IconButton label={t('connector.debug.diagnostics')} aria-expanded={expanded}
                aria-controls={expanded ? `debug-diagnostics-${item.id}` : undefined}
                onClick={() => setOpen(expanded ? undefined : item.id)}><InfoIcon size={15} /></IconButton>}
            </div>
            {entry.content && <p>{entry.content}</p>}
            {item && expanded && <Diagnostics item={item} formatTime={formatTime} />}
          </div>
        </li>}
      </Fragment>
    })}
  </ol>
}

export function WeComDebugDialog({ group, connector, onClose }: { group: string; connector: Connector; onClose: () => void }) {
  const { t, locale, errorText } = useI18n()
  const [command, setCommand] = useState<WeComDebugSession>()
  const [duration, setDuration] = useState('15')
  const [history, setHistory] = useState(false)
  const [copied, setCopied] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [cursors, setCursors] = useState<string[]>([])
  const before = cursors.at(-1)
  const formatter = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', second: '2-digit' })
  const formatTime = (date: string) => formatter.format(new Date(date))
  const view = useQuery({
    queryKey: ['wecom-debug', group, connector.id, command?.id, before],
    queryFn: ({ signal }) => api.wecomDebug(group, connector.id, command?.id, before, signal),
    gcTime: 0,
    refetchInterval: (query) => {
      const status = query.state.data?.session?.status
      return status === 'active' || status === 'waiting' || query.state.status === 'error' ? 1500 : false
    },
    refetchIntervalInBackground: true,
    retry: false,
  })
  const session = view.isError ? undefined : view.data?.session ?? command
  const active = session?.status === 'active'
  const waiting = session?.status === 'waiting'
  const usableCommand = waiting && session?.id === command?.id && command.command
  const starting = !active && !usableCommand && !view.isPending
  const start = async () => {
    setBusy(true)
    setError('')
    setCopied(false)
    try {
      const out = await api.startWeComDebug(group, connector.id, { includeHistory: history, durationMinutes: Number(duration) })
      setCursors([])
      setCommand(out.session)
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }
  const stop = async () => {
    if (!session) return
    setBusy(true)
    setError('')
    try {
      await api.stopWeComDebug(group, connector.id, session.id)
      onClose()
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }
  return <Modal open title={t('connector.debug.title')} size={active ? 'lg' : 'md'} busy={busy} onClose={onClose}
    footer={<>
      {(active || waiting) && <Button variant="secondary" disabled={busy} onClick={() => void stop()}>{t('connector.debug.stop')}</Button>}
      {starting && <Button variant="primary" loading={busy}
        disabled={!connector.enabled || !Number.isInteger(Number(duration)) || Number(duration) < 1 || Number(duration) > 120}
        onClick={() => void start()}>{t('connector.debug.generate')}</Button>}
    </>}>
    {view.isPending && !command && <Spinner />}
    {view.isError && <p role="alert" className="field-error">{errorText(view.error)}</p>}
    {error && <p role="alert" className="field-error">{error}</p>}
    {starting && <div className="connector-debug-settings">
      {session?.status === 'revoked' && <p role="status">{t('connector.debug.revoked')}</p>}
      {session?.status === 'expired' && <p role="status">{t('connector.debug.expired')}</p>}
      {waiting && <p role="status">{t('connector.debug.commandUnavailable')}</p>}
      <Field label={t('connector.debug.duration')}><Input type="number" required step={1} min={1} max={120} value={duration}
        onChange={(e) => setDuration(e.target.value)} /></Field>
      <label className="wb-checkbox"><input type="checkbox" checked={history} onChange={(e) => setHistory(e.target.checked)} />{t('connector.debug.history')}</label>
    </div>}
    {usableCommand && <div className="connector-debug-settings">
      <p role="status">{t('connector.debug.sendCommand', { time: formatTime(session.challengeExpiresAt) })}</p>
      <div className="connector-debug-command"><code>{usableCommand}</code><IconButton label={t('connector.debug.copy')} onClick={async () => {
        setCopied(await copyText(usableCommand))
      }}>{copied ? <CheckIcon size={16} /> : <CopyIcon size={16} />}</IconButton></div>
      <p className="automation-hint">{t('connector.debug.groupCommand')}</p>
    </div>}
    {active && <div className="connector-debug-panel">
      <p role="status">{t('connector.debug.connected', {
        chat: t(session.chatType === 'group' ? 'integrations.testChatGroup' : 'integrations.testChatSingle'),
        time: session.expiresAt ? formatTime(session.expiresAt) : '',
      })} · {t(session.includeHistory ? 'connector.debug.history' : 'connector.debug.afterHandshake')}</p>
      {session.chatId && <dl className="connector-debug-ids"><div><dt>{t('connector.debug.chatId')}</dt><dd><code>{session.chatId}</code></dd></div></dl>}
      {!session.items?.length && <p className="automation-hint">{t('connector.debug.empty')}</p>}
      {session.next && <div className="connector-debug-pagination">
        <Button size="sm" onClick={() => session.next && setCursors([...cursors, session.next])}>{t('connector.debug.older')}</Button>
      </div>}
      {session.items?.length ? <DebugTimeline items={session.items} authorizedAt={session.authorizedAt}
        includeHistory={session.includeHistory} hasEarlier={Boolean(session.next)} latest={!before} formatTime={formatTime} /> : null}
      {before && <div className="connector-debug-pagination">
        <Button size="sm" onClick={() => setCursors(cursors.slice(0, -1))}>{t('connector.debug.newer')}</Button>
      </div>}
    </div>}
  </Modal>
}
