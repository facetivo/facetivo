import { useQuery } from '@tanstack/react-query'
import { Button, Field, Input, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { useSpace } from '../../state/space'
import { civilInstants, toSchedule, type Frequency, type ScheduleDraft } from './schedule'

const frequencies: Frequency[] = ['daily', 'weekly', 'monthly', 'once', 'cron']
const week = [1, 2, 3, 4, 5, 6, 0]

export function formatScheduleDate(value: string, locale: string, timezone: string) {
  try { return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short', timeZone: timezone }).format(new Date(value)) }
  catch { return value }
}

export function ScheduleRunList({ runs, timezone }: { runs: string[]; timezone: string }) {
  const { locale } = useI18n()
  return <ul className="integration-schedule-runs">{runs.map((run) => <li key={run}>
    <time dateTime={run}>{formatScheduleDate(run, locale, timezone)}</time>
  </li>)}</ul>
}

export function ScheduleFields({ value, change, error }: { value: ScheduleDraft; change: (value: ScheduleDraft) => void; error?: string }) {
  const { homeKey: group } = useSpace()
  const { t, locale, errorText, fieldText } = useI18n()
  const update = <K extends keyof ScheduleDraft>(key: K, item: ScheduleDraft[K]) => change({ ...value, [key]: item, occurrence: key === 'occurrence' ? Number(item) : 0 })
  const zone = value.timezone.trim()
  let zoneValid = Boolean(zone)
  if (zoneValid) {
    try { new Intl.DateTimeFormat(locale, { timeZone: zone }) }
    catch { zoneValid = false }
  }
  const cronInvalid = value.frequency === 'cron' && value.cron.trim().split(/\s+/).length !== 5
  const schedule = zoneValid && !cronInvalid ? toSchedule(value) : undefined
  const preview = useQuery({
    queryKey: ['integration-schedule-preview', group, schedule], enabled: !!schedule,
    queryFn: () => api.previewChannelSchedule(group, schedule!), retry: false, staleTime: 20_000,
  })
  const previewFieldIssue = fieldText(preview.error).schedule
  const instants = value.frequency === 'once' ? civilInstants(value.localRunAt, zone) : []
  const describeDay = (day: number) => new Intl.DateTimeFormat(locale, { weekday: 'short', timeZone: 'UTC' }).format(new Date(Date.UTC(2026, 0, 4 + day)))
  return <div className="integration-form-grid">
    <Field label={t('integrations.frequency')} error={error && value.frequency !== 'cron' ? error : undefined}><Select value={value.frequency} onChange={(e) => {
      const current = toSchedule(value)
      change({ ...value, frequency: e.target.value as Frequency, cron: current?.cron ?? value.cron, occurrence: 0 })
    }}>{frequencies.map((frequency) => <option key={frequency} value={frequency}>{t(`integrations.${frequency}`)}</option>)}</Select></Field>
    <Field label={t('integrations.timezone')} help={t('integrations.timezoneHelp')} validation={zone && !zoneValid ? t('integrations.invalidTimezone') : undefined}><Input required value={value.timezone}
      onChange={(e) => update('timezone', e.target.value)} placeholder="Asia/Shanghai" /></Field>
    {value.frequency === 'weekly' && <fieldset className="integration-span integration-weekdays">
      <legend>{t('integrations.weekdays')}</legend>
      <div>{week.map((day) => <label key={day} className="wb-checkbox integration-day"><input type="checkbox" checked={value.days.includes(day)}
        onChange={(e) => update('days', e.target.checked ? [...value.days, day] : value.days.filter((one) => one !== day))} /><span>{describeDay(day)}</span></label>)}</div>
    </fieldset>}
    {value.frequency === 'monthly' && <Field label={t('integrations.monthDay')}><Select value={value.dayOfMonth} onChange={(e) => update('dayOfMonth', e.target.value)}>
      {Array.from({ length: 31 }, (_, i) => <option key={i} value={i + 1}>{i + 1}</option>)}
    </Select></Field>}
    {['daily', 'weekly', 'monthly'].includes(value.frequency) && <Field label={t('integrations.runTime')}><Input type="time" required value={value.time} onChange={(e) => update('time', e.target.value)} /></Field>}
    {value.frequency === 'once' && <Field label={t('integrations.runAt')} error={value.localRunAt && !instants.length ? t('integrations.invalidLocalTime') : undefined}>
      <Input type="datetime-local" required value={value.localRunAt} onChange={(e) => update('localRunAt', e.target.value)} />
    </Field>}
    {instants.length > 1 && <Field label={t('integrations.timeOccurrence')}><Select value={String(value.occurrence)} onChange={(e) => update('occurrence', Number(e.target.value))}>
      <option value="0">{t('integrations.timeFirst')}</option><option value="1">{t('integrations.timeSecond')}</option>
    </Select></Field>}
    {value.frequency === 'cron' && <div className="integration-span"><Field label={t('integrations.cron')} help={t('integrations.cronHelp')}
      validation={value.cron.trim() && value.cron.trim().split(/\s+/).length !== 5 ? t('integrations.cronFieldCount') : undefined}
      error={error ?? previewFieldIssue}>
      <Input className="mono" required value={value.cron} placeholder="30 9 * * 1,3" spellCheck={false} onChange={(e) => update('cron', e.target.value)} />
    </Field></div>}
    {schedule && !(value.frequency === 'cron' && previewFieldIssue) && <div className="trigger-upcoming integration-span">
      <h3>{t('integrations.schedulePreview')}</h3>
      {preview.isFetching ? <p className="field-hint" role="status">{t('workbench.resourcesWait')}</p>
        : preview.isError ? <div role="alert">
          <p className="field-error">{previewFieldIssue ?? errorText(preview.error)}</p>
          {!previewFieldIssue ? <Button type="button" size="sm" onClick={() => void preview.refetch()}>{t('common.retry')}</Button> : null}
        </div>
        : preview.data?.nextRuns?.length ? <div aria-live="polite"><ScheduleRunList runs={preview.data.nextRuns} timezone={zone} /></div>
        : <p className="field-hint" role="status">{t('integrations.noNextRuns')}</p>}
    </div>}
  </div>
}
