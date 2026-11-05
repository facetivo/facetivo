import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { useToast } from '@console/state/toast'
import { localizedText } from '@console/lib/text'
import { Button, Field, Input, Select } from '@console/components/ui'
import { ClockIcon, PlusIcon } from '@console/components/icons'
import type { ScheduledTaskInput } from '@console/types'
import { useSpace } from '../../state/space'
import { PanelBar, usePaneOpen, WorkPane } from '../shell/Pane'

const weekOrder = [1, 2, 3, 4, 5, 6, 0]

const blank = (): ScheduledTaskInput => ({
  name: '', prompt: '', agentId: '',
  notifyConnectorId: '', notifyChatType: 'webhook', notifyChatId: '',
  timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai',
  hour: 9, minute: 0, weekdays: [1, 2, 3, 4, 5], cronExpression: '', enabled: true,
})

const timeValue = (hour: number, minute: number) =>
  `${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')}`

// 2024-01-01 is a Monday, and day uses JavaScript's 0=Sunday numbering.
const dayLabel = (day: number, locale: string) =>
  new Intl.DateTimeFormat(locale, { weekday: 'short' }).format(new Date(Date.UTC(2024, 0, day === 0 ? 7 : day)))

export function SchedulesPage() {
  const { t, locale } = useI18n()
  const { push } = useToast()
  const { taskId } = useParams()
  const navigate = useNavigate()
  const space = useSpace()
  const [open, setOpen] = usePaneOpen('schedules')
  const queryClient = useQueryClient()
  const tasks = useQuery({ queryKey: ['scheduled-tasks'], queryFn: api.listScheduledTasks, refetchInterval: 10000 })
  const agents = useQuery({ queryKey: ['agents', 'connector-options'], queryFn: () => api.listAgents({ pageSize: 100 }) })
  const connectors = useQuery({ queryKey: ['connectors'], queryFn: api.listConnectors })
  const current = tasks.data?.items.find((task) => task.id === taskId)
  const [draft, setDraft] = useState<ScheduledTaskInput>(blank)
  const [scheduleMode, setScheduleMode] = useState<'simple' | 'cron'>('simple')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [running, setRunning] = useState(false)
  const selectedConnector = connectors.data?.items.find((c) => c.id === draft.notifyConnectorId)
  const destinations = useQuery({
    queryKey: ['connectors', draft.notifyConnectorId, 'destinations'],
    queryFn: () => api.listConnectorDestinations(draft.notifyConnectorId),
    enabled: selectedConnector?.kind === 'wecom',
  })
  const runs = useQuery({
    queryKey: ['scheduled-tasks', current?.id, 'runs'],
    queryFn: () => api.listScheduledTaskRuns(current!.id),
    enabled: !!current, refetchInterval: 5000,
  })
  useEffect(() => {
    setDraft(current ? {
      name: current.name, prompt: current.prompt, agentId: current.agentId,
      notifyConnectorId: current.notifyConnectorId, notifyChatType: current.notifyChatType,
      notifyChatId: current.notifyChatId, timezone: current.timezone,
      hour: current.hour, minute: current.minute, weekdays: current.weekdays,
      cronExpression: current.cronExpression, enabled: current.enabled,
    } : blank())
    setScheduleMode(current?.cronExpression ? 'cron' : 'simple')
    setError('')
  }, [current?.id, current?.updatedAt, taskId])
  const patch = <K extends keyof ScheduledTaskInput>(key: K, value: ScheduledTaskInput[K]) =>
    setDraft((p) => ({ ...p, [key]: value }))
  const chooseConnector = (id: string) => {
    const kind = connectors.data?.items.find((c) => c.id === id)?.kind
    setDraft((p) => ({ ...p, notifyConnectorId: id,
      notifyChatType: kind === 'wecom' ? 'single' : 'webhook', notifyChatId: '' }))
  }
  const chooseScheduleMode = (mode: 'simple' | 'cron') => {
    setScheduleMode(mode)
    if (mode === 'cron' && !draft.cronExpression.trim()) {
      patch('cronExpression', `${draft.minute} ${draft.hour} * * ${draft.weekdays.length === 7 ? '*' : draft.weekdays.join(',')}`)
    }
  }
  const select = (id: string) => navigate(space.href(`/schedules/${encodeURIComponent(id)}`))
  const message = (err: unknown) => err instanceof ApiError
    ? Object.values(err.fields).join(' · ') || err.message : String(err)
  const save = async (event: FormEvent) => {
    event.preventDefault(); setSaving(true); setError('')
    try {
      const payload: ScheduledTaskInput = { ...draft, cronExpression: scheduleMode === 'cron' ? draft.cronExpression.trim() : '' }
      const result = current ? await api.updateScheduledTask(current.id, payload) : await api.createScheduledTask(payload)
      await queryClient.invalidateQueries({ queryKey: ['scheduled-tasks'] })
      setError('')
      push('success', t('schedule.saved'))
      navigate(space.href(`/schedules/${result.task.id}`), { replace: true })
    } catch (err) { setError(message(err)) }
    finally { setSaving(false) }
  }
  const remove = async () => {
    if (!current || !window.confirm(t('schedule.deleteConfirm'))) return
    try {
      await api.deleteScheduledTask(current.id)
      await queryClient.invalidateQueries({ queryKey: ['scheduled-tasks'] })
      navigate(space.href('/schedules'))
    } catch (err) { setError(message(err)) }
  }
  const runNow = async () => {
    if (!current) return
    setRunning(true); setError('')
    try {
      await api.runScheduledTaskNow(current.id)
      await queryClient.invalidateQueries({ queryKey: ['scheduled-tasks', current.id, 'runs'] })
    } catch (err) { setError(message(err)) }
    finally { setRunning(false) }
  }

  return <WorkPane label={t('schedule.title')} listHref={space.href('/schedules')} open={open} onOpenChange={setOpen}
    head={<h1 className="wb-page-title">{t('schedule.title')}</h1>}
    panel={<>
      <PanelBar label={t('schedule.title')} count={tasks.data?.items.length}
        action={<button className="wb-pane-btn" type="button" aria-label={t('schedule.new')} onClick={() => select('new')}><PlusIcon size={16} /></button>} />
      <div className="wb-pane-scroll">
        {(tasks.data?.items ?? []).map((task) => <button key={task.id} type="button"
          className={`wb-row${task.id === taskId ? ' wb-row-on' : ''}`} onClick={() => select(task.id)}>
          <span className="wb-row-icon"><ClockIcon size={16} /></span>
          <span className="wb-row-text"><span className="wb-row-title"><span className="wb-row-name">{task.name}</span></span>
            <span className="wb-row-meta">{timeValue(task.hour, task.minute)} · {task.nextRunAt ? new Date(task.nextRunAt).toLocaleString(locale) : '—'}</span></span>
        </button>)}
        {!tasks.isPending && !tasks.data?.items.length && <p className="wb-pane-empty">{t('schedule.empty')}</p>}
      </div>
    </>}>
    <div className="automation-main">
      {taskId && (taskId === 'new' || current) ? <div className="automation-content connector-content" key={taskId}>
        <div className="automation-heading"><span className="automation-heading-icon"><ClockIcon size={22} /></span>
          <div className="connector-heading-title"><h1>{current ? current.name : t('schedule.new')}</h1></div></div>
        <form className="automation-form" onSubmit={save} noValidate>
          <section className="connector-section connector-config" aria-label={t('schedule.title')}>
            <Field label={t('schedule.name')} htmlFor="schedule-name">
              <Input id="schedule-name" required maxLength={100} value={draft.name} onChange={(e) => patch('name', e.target.value)} /></Field>
            <Field label={t('schedule.prompt')} htmlFor="schedule-prompt">
              <textarea id="schedule-prompt" className="input automation-textarea" required rows={4} maxLength={4000}
                value={draft.prompt} onChange={(e) => patch('prompt', e.target.value)} /></Field>
            <Field label={t('schedule.agent')} htmlFor="schedule-agent">
              <Select id="schedule-agent" required value={draft.agentId} onChange={(e) => patch('agentId', e.target.value)}>
                <option value="">{t('schedule.pickAgent')}</option>
                {(agents.data?.items ?? []).map((a) => <option key={a.id} value={a.id}>{localizedText(a.name, a.defaultLocale, locale)}</option>)}
              </Select></Field>
            <div className="automation-days" role="group" aria-label={t('schedule.title')}>
              <button type="button" aria-pressed={scheduleMode === 'simple'} onClick={() => chooseScheduleMode('simple')}>{t('schedule.simple')}</button>
              <button type="button" aria-pressed={scheduleMode === 'cron'} onClick={() => chooseScheduleMode('cron')}>{t('schedule.cron')}</button>
            </div>
            {scheduleMode === 'cron' ? <Field label={t('schedule.cronExpression')} htmlFor="schedule-cron">
              <Input id="schedule-cron" required maxLength={256} value={draft.cronExpression}
                onChange={(e) => patch('cronExpression', e.target.value)} placeholder="0 10 * * 1-5" autoComplete="off" />
            </Field> : <>
              <Field label={t('schedule.time')} htmlFor="schedule-time">
                <Input id="schedule-time" type="time" required value={timeValue(draft.hour, draft.minute)}
                  onChange={(e) => {
                    const [hour, minute] = e.target.value.split(':').map(Number)
                    setDraft((p) => ({ ...p, hour, minute }))
                  }} /></Field>
              <Field label={t('schedule.days')}>
                <div className="automation-days" role="group" aria-label={t('schedule.days')}>
                  {weekOrder.map((day) => <button key={day} type="button" aria-pressed={draft.weekdays.includes(day)}
                    onClick={() => patch('weekdays', draft.weekdays.includes(day)
                      ? draft.weekdays.filter((d) => d !== day) : [...draft.weekdays, day])}>{dayLabel(day, locale)}</button>)}
                </div></Field>
            </>}
            <Field label={t('schedule.timezone')} htmlFor="schedule-zone">
              <Input id="schedule-zone" required value={draft.timezone} onChange={(e) => patch('timezone', e.target.value)} /></Field>
            <Field label={t('schedule.connector')} htmlFor="schedule-connector">
              <Select id="schedule-connector" required value={draft.notifyConnectorId} onChange={(e) => chooseConnector(e.target.value)}>
                <option value="">{t('schedule.pickConnector')}</option>
                {(connectors.data?.items ?? []).filter((c) => c.enabled).map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
              </Select></Field>
            {selectedConnector?.kind === 'wecom' && <Field label={t('schedule.destination')} htmlFor="schedule-destination">
              <Select id="schedule-destination" required
                value={draft.notifyChatId ? `${draft.notifyChatType}:${draft.notifyChatId}` : ''}
                onChange={(e) => {
                  const [chatType, chatId] = e.target.value.split(':')
                  setDraft((p) => ({ ...p, notifyChatType: chatType as ScheduledTaskInput['notifyChatType'], notifyChatId: chatId ?? '' }))
                }}>
                <option value="">{t('schedule.pickDestination')}</option>
                {(destinations.data?.items ?? []).map((d) => <option key={`${d.chatType}:${d.chatId}`}
                  value={`${d.chatType}:${d.chatId}`}>{d.chatId}</option>)}
              </Select></Field>}
            <label className="automation-check"><input type="checkbox" checked={draft.enabled}
              onChange={(e) => patch('enabled', e.target.checked)} />{t('schedule.enabled')}</label>
            {error && <p className="automation-error" role="alert">{error}</p>}
            <div className="automation-actions">
              <Button type="submit" variant="primary" loading={saving}>{t('common.save')}</Button>
              {current && <Button type="button" loading={running} onClick={runNow}>{t('schedule.runNow')}</Button>}
              {current && <Button type="button" variant="danger" onClick={remove}>{t('common.delete')}</Button>}
            </div>
          </section>
        </form>
        {current && <section className="automation-history">
          <h2>{t('schedule.history')}</h2>
          {(runs.data?.items ?? []).map((run) => <div key={run.id} className="automation-run">
            <div className="automation-run-head"><strong>{t(`schedule.status.${run.status}`)}</strong>
              <time dateTime={run.startedAt}>{new Date(run.startedAt).toLocaleString(locale)}</time>
              <span>{t(`schedule.delivery.${run.deliveryStatus}`)}</span></div>
            {run.error && <p className="automation-error">{run.error}</p>}
            {run.result && <pre className="automation-result">{run.result}</pre>}
          </div>)}
        </section>}
      </div> : <div className="ag-empty-main"><span className="ag-empty-glyph"><ClockIcon size={26} /></span>
        <h1 className="ag-empty-title">{t('schedule.landing')}</h1>
        <Button variant="primary" icon={<PlusIcon size={14} />} onClick={() => select('new')}>{t('schedule.new')}</Button>
      </div>}
    </div>
  </WorkPane>
}
