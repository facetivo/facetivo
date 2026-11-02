import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { localizedText } from '@console/lib/text'
import { Button, Field, Input, Select } from '@console/components/ui'
import { ClockIcon, PlusIcon } from '@console/components/icons'
import type { ScheduledTaskInput } from '@console/types'
import { useSpace } from '../../state/space'
import { PanelBar, usePaneOpen, WorkPane } from '../shell/Pane'

const days = [0, 1, 2, 3, 4, 5, 6]
const empty = (): ScheduledTaskInput => ({
  name: '', prompt: '', agentId: '', providerId: '', modelId: '', contextWindow: 0,
  reasoningEffort: '', systemPrompt: '', groupId: '', presetKeys: [],
  notifyConnectorId: '', notifyChatType: 'single', notifyChatId: '',
  timezone: (() => { const zone = Intl.DateTimeFormat().resolvedOptions().timeZone; return !zone || zone === 'Etc/Unknown' ? 'UTC' : zone })(),
  hour: 10, minute: 0, weekdays: days, cronExpression: '', enabled: true,
})

export function SchedulesPage() {
  const { t, locale } = useI18n()
  const { taskId } = useParams()
  const navigate = useNavigate()
  const space = useSpace()
  const [open, setOpen] = usePaneOpen('schedules')
  const queryClient = useQueryClient()
  const tasks = useQuery({ queryKey: ['scheduled-tasks'], queryFn: api.listScheduledTasks })
  const agents = useQuery({ queryKey: ['agents'], queryFn: api.listAgents })
  const providers = useQuery({ queryKey: ['providers'], queryFn: () => api.listProviders({ pageSize: 100 }) })
  const groups = useQuery({ queryKey: ['groups', 'mine', 'schedule'], queryFn: () => api.listGroups({ mine: '1', pageSize: 100 }) })
  const presets = useQuery({ queryKey: ['presets'], queryFn: api.listPresets })
  const connectors = useQuery({ queryKey: ['im-connectors'], queryFn: api.listIMConnectors })
  const current = tasks.data?.items.find((one) => one.id === taskId)
  const [draft, setDraft] = useState<ScheduledTaskInput>(empty)
  const [mode, setMode] = useState<'agent' | 'chat'>('agent')
  const [scheduleMode, setScheduleMode] = useState<'simple' | 'cron'>('simple')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [running, setRunning] = useState(false)
  const runs = useQuery({ queryKey: ['scheduled-tasks', taskId, 'runs'], queryFn: () => api.listScheduledTaskRuns(taskId!), enabled: !!current, refetchInterval: 5000 })
  const selectedConnector = connectors.data?.items.find((c) => c.id === draft.notifyConnectorId)
  const destinations = useQuery({ queryKey: ['im-connectors', draft.notifyConnectorId, 'destinations'],
    queryFn: () => api.listIMDestinations(draft.notifyConnectorId), enabled: !!draft.notifyConnectorId && selectedConnector?.kind === 'wecom', refetchInterval: 10000 })
  const availableDestinations = (destinations.data?.items ?? []).filter((d) =>
    d.chatType === draft.notifyChatType && (draft.notifyChatType === 'group' ? selectedConnector?.allowedChats : selectedConnector?.allowedUsers)?.includes(d.chatId))

  useEffect(() => {
    setDraft(current ? { name: current.name, prompt: current.prompt, agentId: current.agentId,
      providerId: current.providerId, modelId: current.modelId, contextWindow: current.contextWindow,
      reasoningEffort: current.reasoningEffort, systemPrompt: current.systemPrompt, groupId: current.groupId,
      presetKeys: current.presetKeys, notifyConnectorId: current.notifyConnectorId,
      notifyChatType: current.notifyChatType, notifyChatId: current.notifyChatId,
      timezone: current.timezone, hour: current.hour,
      minute: current.minute, weekdays: current.weekdays, cronExpression: current.cronExpression, enabled: current.enabled } : empty())
    setMode(current && !current.agentId ? 'chat' : 'agent')
    setScheduleMode(current?.cronExpression ? 'cron' : 'simple')
    setError('')
  }, [current?.id, current?.updatedAt, taskId])

  const patch = <K extends keyof ScheduledTaskInput>(key: K, value: ScheduledTaskInput[K]) =>
    setDraft((prev) => ({ ...prev, [key]: value }))
  const provider = providers.data?.items.find((one) => one.id === draft.providerId)
  const model = provider?.models.find((one) => one.id === draft.modelId)
  const date = (at: string, zone?: string) => {
    try { return new Date(at).toLocaleString(locale === 'zh' ? 'zh-CN' : 'en-US', { timeZone: zone, dateStyle: 'medium', timeStyle: 'short' }) }
    catch { return at }
  }
  const save = async (event: FormEvent) => {
    event.preventDefault(); setSaving(true); setError('')
    try {
      const schedule = { ...draft, cronExpression: scheduleMode === 'cron' ? draft.cronExpression.trim() : '' }
      const payload = mode === 'agent'
        ? { ...schedule, providerId: '', modelId: '', contextWindow: 0, reasoningEffort: '' as const, systemPrompt: '' }
        : { ...schedule, agentId: '' }
      const saved = taskId && taskId !== 'new'
        ? await api.updateScheduledTask(taskId, payload)
        : await api.createScheduledTask(payload)
      await queryClient.invalidateQueries({ queryKey: ['scheduled-tasks'] })
      navigate(space.href(`/schedules/${saved.task.id}`), { replace: true })
    } catch (err) { setError(err instanceof ApiError ? Object.values(err.fields).join(' · ') || err.message : String(err)) }
    finally { setSaving(false) }
  }
  const remove = async () => {
    if (!current || !window.confirm(t('schedule.deleteConfirm'))) return
    try { await api.deleteScheduledTask(current.id); await queryClient.invalidateQueries({ queryKey: ['scheduled-tasks'] }); navigate(space.href('/schedules')) }
    catch (err) { setError(String(err)) }
  }
  const run = async () => {
    if (!current) return
    setRunning(true); setError('')
    try { await api.runScheduledTask(current.id); await queryClient.invalidateQueries({ queryKey: ['scheduled-tasks', current.id, 'runs'] }) }
    catch (err) { setError(err instanceof Error ? err.message : String(err)) }
    finally { setRunning(false) }
  }
  const select = (id: string) => navigate(space.href(`/schedules/${encodeURIComponent(id)}`))

  return <WorkPane label={t('schedule.title')} listHref={space.href('/schedules')} open={open} onOpenChange={setOpen}
    head={<h1 className="wb-page-title">{t('schedule.title')}</h1>}
    panel={<>
      <PanelBar label={t('schedule.title')} count={tasks.data?.items.length}
        action={<button className="wb-pane-btn" type="button" aria-label={t('schedule.new')} onClick={() => select('new')}><PlusIcon size={16} /></button>} />
      <div className="wb-pane-scroll">
        {(tasks.data?.items ?? []).map((task) => <button className={`wb-row${task.id === taskId ? ' wb-row-on' : ''}`}
          type="button" key={task.id} onClick={() => select(task.id)}>
          <span className="wb-row-icon"><ClockIcon size={16} /></span>
          <span className="wb-row-text"><span className="wb-row-title"><span className="wb-row-name">{task.name}</span></span>
            <span className="wb-row-meta">{task.enabled ? task.nextRunAt ? date(task.nextRunAt, task.timezone) : t('schedule.waiting') : t('schedule.paused')}</span>
          </span>
        </button>)}
        {!tasks.isPending && !tasks.data?.items.length && <p className="wb-pane-empty">{t('schedule.empty')}</p>}
      </div>
    </>}>
    <div className="automation-main">
      {taskId && (taskId === 'new' || current) ? <div className="automation-content" key={taskId}>
        <div className="automation-heading"><span className="automation-heading-icon"><ClockIcon size={22} /></span>
          <div><h1>{current ? t('schedule.edit') : t('schedule.new')}</h1><p>{t('schedule.description')}</p></div>
        </div>
        <form onSubmit={save} className="automation-form">
          <Field label={t('schedule.name')} htmlFor="schedule-name"><Input id="schedule-name" required maxLength={120}
            placeholder={t('schedule.namePlaceholder')} value={draft.name} onChange={(e) => patch('name', e.target.value)} /></Field>
          <Field label={t('schedule.prompt')} htmlFor="schedule-prompt" hint={t('schedule.promptHint')}>
            <textarea className="input automation-textarea" id="schedule-prompt" required rows={4} maxLength={16000}
              placeholder={t('schedule.promptPlaceholder')} value={draft.prompt} onChange={(e) => patch('prompt', e.target.value)} /></Field>
          <div className="automation-divider"><span>{t('schedule.runWith')}</span></div>
          <div className="automation-mode" role="group" aria-label={t('schedule.runWith')}>
            <button type="button" className={mode === 'agent' ? 'selected' : ''} onClick={() => setMode('agent')}>{t('schedule.agent')}</button>
            <button type="button" className={mode === 'chat' ? 'selected' : ''} onClick={() => setMode('chat')}>{t('schedule.chat')}</button>
          </div>
          {mode === 'agent' ? <>
            <Field label={t('schedule.agent')} htmlFor="schedule-agent">
              <Select id="schedule-agent" value={draft.agentId} required onChange={(e) => patch('agentId', e.target.value)}>
                <option value="">{t('schedule.pickAgent')}</option>
                {(agents.data?.items ?? []).map((a) => <option key={a.id} value={a.id}>{localizedText(a.name, a.defaultLocale, locale)}</option>)}
              </Select>
            </Field>
            {agents.data?.items.length === 0 && <Link className="automation-link" to={space.href('/agents/new')}>{t('connector.createAgent')}</Link>}
          </> : <>
            <div className="automation-row"><Field label={t('schedule.provider')} htmlFor="schedule-provider">
              <Select id="schedule-provider" required value={draft.providerId} onChange={(e) => setDraft((p) => ({ ...p, providerId: e.target.value, modelId: '', contextWindow: 0, reasoningEffort: '' }))}>
                <option value="">{t('schedule.pickProvider')}</option>
                {(providers.data?.items ?? []).filter((p) => p.enabled).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
              </Select>
            </Field><Field label={t('schedule.model')} htmlFor="schedule-model">
              <Select id="schedule-model" required value={draft.modelId} onChange={(e) => {
                const m = provider?.models.find((one) => one.id === e.target.value)
                setDraft((p) => ({ ...p, modelId: e.target.value, contextWindow: m?.contextWindows[0]?.value ?? 0, reasoningEffort: m?.reasoningEfforts[0] ?? '' }))
              }}><option value="">{t('schedule.pickModel')}</option>
                {(provider?.models ?? []).filter((m) => m.enabled).map((m) => <option key={m.id} value={m.id}>{m.displayName || m.id}</option>)}
              </Select>
            </Field></div>
            <div className="automation-row"><Field label={t('schedule.context')} htmlFor="schedule-context">
              <Select id="schedule-context" value={draft.contextWindow} onChange={(e) => patch('contextWindow', Number(e.target.value))}>
                {(model?.contextWindows ?? []).map((w) => <option key={w.value} value={w.value}>{w.label}</option>)}
              </Select>
            </Field><Field label={t('schedule.effort')} htmlFor="schedule-effort"><Select id="schedule-effort" value={draft.reasoningEffort} onChange={(e) => patch('reasoningEffort', e.target.value as ScheduledTaskInput['reasoningEffort'])}>
              <option value="">{t('schedule.none')}</option>{(model?.reasoningEfforts ?? []).map((v) => <option key={v} value={v}>{v}</option>)}
            </Select></Field></div>
            <Field label={t('schedule.instructions')} htmlFor="schedule-system">
              <textarea className="input automation-textarea" id="schedule-system" rows={2} value={draft.systemPrompt} onChange={(e) => patch('systemPrompt', e.target.value)} /></Field>
          </>}
          <div className="automation-row"><Field label={t('schedule.group')} htmlFor="schedule-group">
            <Select id="schedule-group" value={draft.groupId} onChange={(e) => patch('groupId', e.target.value)}>
              <option value="">{t('schedule.personal')}</option>
              {(groups.data?.items ?? []).map((g) => <option key={g.id} value={g.id}>{g.name}</option>)}
            </Select>
          </Field><Field label={t('schedule.timezone')} htmlFor="schedule-timezone" hint={t('schedule.timezoneHint')}>
            <Input id="schedule-timezone" required value={draft.timezone} onChange={(e) => patch('timezone', e.target.value)} placeholder="Asia/Shanghai" />
          </Field></div>
          {(presets.data?.items ?? []).length > 0 && <Field label={t('schedule.presets')} hint={t('schedule.presetsHint')}>
            <div className="automation-choices">{presets.data!.items.filter((p) => p.enabled).map((p) => <label key={p.key} className="automation-check">
              <input type="checkbox" checked={draft.presetKeys.includes(p.key)} onChange={(e) => patch('presetKeys', e.target.checked ? [...draft.presetKeys, p.key] : draft.presetKeys.filter((key) => key !== p.key))} />{p.title}
            </label>)}</div>
          </Field>}
          <div className="automation-divider"><span>{t('schedule.when')}</span></div>
          <div className="automation-mode" role="group" aria-label={t('schedule.when')}>
            <button type="button" className={scheduleMode === 'simple' ? 'selected' : ''} aria-pressed={scheduleMode === 'simple'} onClick={() => setScheduleMode('simple')}>{t('schedule.simpleSchedule')}</button>
            <button type="button" className={scheduleMode === 'cron' ? 'selected' : ''} aria-pressed={scheduleMode === 'cron'} onClick={() => {
              setScheduleMode('cron')
              setDraft((prev) => ({ ...prev, cronExpression: prev.cronExpression || `${prev.minute} ${prev.hour} * * ${prev.weekdays.length === 7 ? '*' : prev.weekdays.join(',')}` }))
            }}>{t('schedule.cronSchedule')}</button>
          </div>
          {scheduleMode === 'cron' ? <Field label={t('schedule.cronExpression')} htmlFor="schedule-cron" hint={t('schedule.cronHint')}>
            <Input id="schedule-cron" required maxLength={256} value={draft.cronExpression} onChange={(e) => patch('cronExpression', e.target.value)} placeholder="0 10 * * 1-5" autoComplete="off" />
          </Field> : <>
            <div className="automation-days" role="group" aria-label={t('schedule.days')}>
              {days.map((day) => <button key={day} type="button" aria-pressed={draft.weekdays.includes(day)}
                onClick={() => patch('weekdays', draft.weekdays.includes(day) ? draft.weekdays.filter((w) => w !== day) : [...draft.weekdays, day].sort())}>
                {t((`schedule.day${day}`) as 'schedule.day0')}
              </button>)}
            </div>
            <div className="automation-row"><Field label={t('schedule.hour')} htmlFor="schedule-hour"><Input id="schedule-hour" type="number" min={0} max={23} required value={draft.hour} onChange={(e) => patch('hour', Number(e.target.value))} /></Field>
              <Field label={t('schedule.minute')} htmlFor="schedule-minute"><Input id="schedule-minute" type="number" min={0} max={59} required value={draft.minute} onChange={(e) => patch('minute', Number(e.target.value))} /></Field></div>
          </>}
          <div className="automation-divider"><span>{t('schedule.notify')}</span></div>
          <p className="automation-hint">{selectedConnector?.kind === 'custom_webhook' ? t('schedule.customWebhookHint') : selectedConnector?.kind === 'wecom_webhook' ? t('schedule.webhookTargetHint') : t('schedule.notifyHint')}</p>
          <Field label={t('schedule.notifyBot')} htmlFor="schedule-notify-bot">
            <Select id="schedule-notify-bot" value={draft.notifyConnectorId} onChange={(e) => {
              const chosen = connectors.data?.items.find((c) => c.id === e.target.value)
              setDraft((prev) => ({ ...prev, notifyConnectorId: e.target.value, notifyChatId: '', notifyChatType: chosen?.kind === 'wecom_webhook' || chosen?.kind === 'custom_webhook' ? 'webhook' : 'single' }))
            }}>
              <option value="">{t('schedule.noNotify')}</option>
              {(connectors.data?.items ?? []).filter((c) => c.enabled).map((c) => <option key={c.id} value={c.id}>
                {c.name} · {t(c.kind === 'wecom' ? 'connector.kind.bot' : c.kind === 'custom_webhook' ? 'connector.kind.customWebhook' : 'connector.kind.webhook')}
              </option>)}
            </Select>
          </Field>
          {(connectors.data?.items.length ?? 0) === 0 && <Link className="automation-link" to={space.href('/connectors/new')}>{t('schedule.setupConnector')}</Link>}
          {draft.notifyConnectorId && selectedConnector?.kind === 'wecom_webhook' && <p className="automation-warning">{t('schedule.webhookWarning')}</p>}
          {draft.notifyConnectorId && selectedConnector?.kind === 'custom_webhook' && <p className="automation-warning">{t('schedule.customWebhookWarning')}</p>}
          {draft.notifyConnectorId && selectedConnector?.kind === 'wecom' && <div className="automation-row">
            <Field label={t('schedule.notifyType')} htmlFor="schedule-notify-type"><Select id="schedule-notify-type" value={draft.notifyChatType} onChange={(e) => setDraft((prev) => ({ ...prev, notifyChatType: e.target.value as 'single' | 'group', notifyChatId: '' }))}>
              <option value="single">{t('schedule.direct')}</option><option value="group">{t('schedule.groupChat')}</option>
            </Select></Field>
            <Field label={t('schedule.notifyTarget')} htmlFor="schedule-notify-target"><Select id="schedule-notify-target" value={draft.notifyChatId} required onChange={(e) => patch('notifyChatId', e.target.value)}>
              <option value="">{t('schedule.pickTarget')}</option>
              {availableDestinations.map((d) => <option key={`${d.chatType}:${d.chatId}`} value={d.chatId}>{d.chatId}</option>)}
            </Select></Field>
          </div>}
          {draft.notifyConnectorId && selectedConnector?.kind === 'wecom' && availableDestinations.length === 0 && <p className="automation-warning">{t('schedule.noDestinations')}</p>}
          <label className="automation-check"><input type="checkbox" checked={draft.enabled} onChange={(e) => patch('enabled', e.target.checked)} />{t('schedule.enabled')}</label>
          <p className="automation-hint">{t('schedule.unattended')}</p>
          {error && <p className="automation-error" role="alert">{error}</p>}
          <div className="automation-actions"><Button type="submit" variant="primary" loading={saving}>{t('common.save')}</Button>
            {current && <><Button type="button" onClick={run} loading={running}>{t('schedule.runNow')}</Button>
              <Button type="button" variant="danger" onClick={remove}>{t('common.delete')}</Button></>}
          </div>
        </form>
        {current && <section className="automation-history"><h2>{t('schedule.history')}</h2>
          {current.nextRunAt && <p className="automation-hint">{t('schedule.next')}: {date(current.nextRunAt, current.timezone)} ({current.timezone})</p>}
          {!runs.data?.items.length && <p className="automation-hint">{t('schedule.noRuns')}</p>}
          {(runs.data?.items ?? []).map((one) => <article className="automation-run" key={one.id}>
            <div className="automation-run-head"><strong>{t(`schedule.status.${one.status}`)}</strong><time>{date(one.startedAt)}</time>
              {one.conversationId && <Link to={space.href(`/c/${one.conversationId}`)}>{t('schedule.openChat')}</Link>}</div>
            {one.error && <p className="automation-error">{one.error}</p>}
            {one.deliveryStatus !== 'none' && <p className="automation-hint">{t('schedule.delivery')}: {t(`schedule.delivery.${one.deliveryStatus}`)}
              {one.deliveryAttempts > 1 && ` (${one.deliveryAttempts})`}{one.deliveryError && ` · ${one.deliveryError}`}</p>}
            {one.result && <div className="automation-result">{one.result}</div>}
          </article>)}
        </section>}
      </div> : <div className="ag-empty-main"><span className="ag-empty-glyph"><ClockIcon size={26} /></span>
        <h1 className="ag-empty-title">{t('schedule.landing')}</h1><p className="ag-empty-text">{t('schedule.description')}</p>
        <Button variant="primary" icon={<PlusIcon size={14} />} onClick={() => select('new')}>{t('schedule.new')}</Button>
      </div>}
    </div>
  </WorkPane>
}
