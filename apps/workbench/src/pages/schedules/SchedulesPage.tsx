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
  name: '', prompt: '', agentId: '', conversationId: '',
  timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai',
  hour: 9, minute: 0, weekdays: [1, 2, 3, 4, 5], cronExpression: '',
  conversationMode: 'new', enabled: true,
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
  const agents = useQuery({ queryKey: ['agents', 'schedule-options'], queryFn: () => api.listAgents({ pageSize: 100 }) })
  const conversations = useQuery({ queryKey: ['conversations', 'schedule-options'],
    queryFn: () => api.listConversations({ limit: 100 }) })
  const current = tasks.data?.items.find((task) => task.id === taskId)
  const [draft, setDraft] = useState<ScheduledTaskInput>(blank)
  const [scheduleMode, setScheduleMode] = useState<'simple' | 'cron'>('simple')
  const [historyOpen, setHistoryOpen] = useState(false)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [running, setRunning] = useState(false)
  const runs = useQuery({
    queryKey: ['scheduled-tasks', current?.id, 'runs'],
    queryFn: () => api.listScheduledTaskRuns(current!.id),
    enabled: !!current, refetchInterval: 5000,
  })

  useEffect(() => {
    setDraft(current ? {
      name: current.name, prompt: current.prompt, agentId: current.agentId,
      conversationId: current.conversationId ?? '',
      timezone: current.timezone,
      hour: current.hour, minute: current.minute, weekdays: current.weekdays,
      cronExpression: current.cronExpression, conversationMode: current.conversationMode,
      enabled: current.enabled,
    } : blank())
    setScheduleMode(current?.cronExpression ? 'cron' : 'simple')
    setHistoryOpen(false)
    setError('')
  }, [current?.id, current?.updatedAt, taskId])

  const patch = <K extends keyof ScheduledTaskInput>(key: K, value: ScheduledTaskInput[K]) =>
    setDraft((p) => ({ ...p, [key]: value }))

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
  const resetConversation = async () => {
    if (!current || !window.confirm(t('schedule.resetConfirm'))) return
    setError('')
    try {
      await api.resetScheduledTaskConversation(current.id)
      await queryClient.invalidateQueries({ queryKey: ['scheduled-tasks'] })
      push('success', t('schedule.saved'))
    } catch (err) { setError(message(err)) }
  }
  const openConversation = (id: string) => navigate(space.href(`/c/${encodeURIComponent(id)}`))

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
            <span className="wb-row-meta">{task.cronExpression || timeValue(task.hour, task.minute)} · {task.nextRunAt ? new Date(task.nextRunAt).toLocaleString(locale) : '—'}</span></span>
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
            {!(draft.conversationMode === 'reuse' && draft.conversationId) ? <Field label={t('schedule.agent')} htmlFor="schedule-agent">
              <Select id="schedule-agent" required value={draft.agentId} onChange={(e) => patch('agentId', e.target.value)}>
                <option value="">{t('schedule.pickAgent')}</option>
                {(agents.data?.items ?? []).map((a) => <option key={a.id} value={a.id}>{localizedText(a.name, a.defaultLocale, locale)}</option>)}
              </Select></Field> : <p className="automation-hint">{t('schedule.conversationAgentHint')}</p>}
            <Field label={t('schedule.conversation')}>
              <div className="automation-mode" role="group" aria-label={t('schedule.conversation')}>
                <button type="button" className={draft.conversationMode === 'new' ? 'selected' : ''}
                  aria-pressed={draft.conversationMode === 'new'}
                  onClick={() => patch('conversationMode', 'new')}>{t('schedule.conversationNew')}</button>
                <button type="button" className={draft.conversationMode === 'reuse' ? 'selected' : ''}
                  aria-pressed={draft.conversationMode === 'reuse'}
                  onClick={() => patch('conversationMode', 'reuse')}>{t('schedule.conversationReuse')}</button>
              </div>
            </Field>
            {draft.conversationMode === 'reuse' ? <>
              <Field label={t('schedule.existingConversation')} htmlFor="schedule-conversation">
                <Select id="schedule-conversation" value={draft.conversationId ?? ''}
                  onChange={(e) => patch('conversationId', e.target.value)}>
                  <option value="">{t('schedule.conversationCreate')}</option>
                  {(conversations.data?.items ?? []).map((conversation) => <option key={conversation.id} value={conversation.id}>
                    {conversation.title || t('schedule.untitledConversation')}</option>)}
                </Select></Field>
              <p className="automation-hint">{draft.conversationId ? t('schedule.conversationBoundHint') : t('schedule.conversationHint')}</p>
            </> : null}
            <div className="automation-mode" role="group" aria-label={t('schedule.title')}>
              <button type="button" className={scheduleMode === 'simple' ? 'selected' : ''} aria-pressed={scheduleMode === 'simple'}
                onClick={() => chooseScheduleMode('simple')}>{t('schedule.simple')}</button>
              <button type="button" className={scheduleMode === 'cron' ? 'selected' : ''} aria-pressed={scheduleMode === 'cron'}
                onClick={() => chooseScheduleMode('cron')}>{t('schedule.cron')}</button>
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
            <label className="automation-check"><input type="checkbox" checked={draft.enabled}
              onChange={(e) => patch('enabled', e.target.checked)} />{t('schedule.enabled')}</label>
            {current?.conversationMode === 'reuse' && (current.conversationId
              ? <div className="automation-actions">
                  <Button type="button" onClick={() => openConversation(current.conversationId!)}>{t('schedule.openConversation')}</Button>
                  {current.agentId && <Button type="button" onClick={resetConversation}>{t('schedule.resetConversation')}</Button>}
                </div>
              : null)}
            {error && <p className="automation-error" role="alert">{error}</p>}
            <div className="automation-actions">
              <Button type="submit" variant="primary" loading={saving}>{t('common.save')}</Button>
              {current && <Button type="button" loading={running} onClick={runNow}>{t('schedule.runNow')}</Button>}
              {current && <Button type="button" variant="danger" onClick={remove}>{t('common.delete')}</Button>}
            </div>
          </section>
        </form>
        {current && <section className="automation-history">
          <div className="automation-history-head">
            <h2>{t('schedule.history')}</h2>
            <button type="button" className="automation-link" aria-expanded={historyOpen}
              onClick={() => setHistoryOpen((open) => !open)}>
              {historyOpen ? t('schedule.historyHide') : t('schedule.historyShow')}
            </button>
          </div>
          {historyOpen && (runs.data?.items ?? []).map((run) => <div key={run.id} className="automation-run">
            <div className="automation-run-head"><strong>{t(`schedule.status.${run.status}`)}</strong>
              <time dateTime={run.startedAt}>{new Date(run.startedAt).toLocaleString(locale)}</time>
              {run.conversationId && <button type="button" className="automation-link"
                onClick={() => openConversation(run.conversationId)}>{t('schedule.openConversation')}</button>}
            </div>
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
