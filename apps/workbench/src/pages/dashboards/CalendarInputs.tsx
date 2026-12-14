import { useState } from 'react'
import { Field, Input, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { dayNames, days, parseSpan, unitLimit, units, weekdays, weekend, type TimeUnit } from './model/calendar'
import './calendar.css'

export function WeekStart({ value = '1', field, onChange }: {
  value?: string
  field?: string
  onChange: (next: string) => void
}) {
  const { t } = useI18n()
  const label = field ? t('dashboards.weekOfField', { name: field }) : t('dashboards.weekStart')
  return <Select className="wb-calendar-select" aria-label={label} title={label} value={value} onChange={(event) => onChange(event.target.value)}>
    {days.map((day) => <option key={day} value={day}>
      {field ? t('dashboards.weekBegins', { day: t(dayNames[day]) }) : t(dayNames[day])}
    </option>)}
  </Select>
}

export function RecentInput({ span, hours, onChange, hideLabel }: {
  span: string
  hours?: boolean
  hideLabel?: boolean
  onChange: (next: string) => void
}) {
  const { t } = useI18n()
  const { unit, count, valid } = parseSpan(span) ?? { unit: 'd', count: '', valid: false }
  return <div className="wb-filter-recent">
    {!hideLabel ? <span>{t('dashboards.recent')}</span> : null}
    <Input type="number" min={1} max={unitLimit[unit]} step={1} inputMode="numeric"
      aria-label={t('dashboards.recentCount')} value={count} invalid={Boolean(span && !valid)}
      onChange={(event) => onChange(event.target.value + unit)} />
    <Select className="wb-calendar-select" aria-label={t('dashboards.recentUnit')} value={unit}
      onChange={(event) => onChange((count || '1') + event.target.value)}>
      {(Object.keys(units) as TimeUnit[]).filter((key) => key !== 'h' || hours).map((key) =>
        <option key={key} value={key}>{t(units[key])}</option>)}
    </Select>
    {span && !valid ? <span className="field-error" role="alert">{t('dashboards.relativeError', { max: unitLimit[unit] })}</span> : null}
  </div>
}

export function DayPicker({ value, weekStart = '1', onChange, compact }: {
  value: readonly string[]
  compact?: boolean
  weekStart?: string
  onChange: (next: string[]) => void
}) {
  const { t } = useI18n()
  const start = days.findIndex((day) => day === weekStart)
  const order = start > 0 ? [...days.slice(start), ...days.slice(0, start)] : days
  const choices = value.length === days.length ? [] : value
  const [editing, setEditing] = useState(() => choices.length > 0 && choices.join() !== weekdays.join() && choices.join() !== weekend.join())
  const mode = editing ? 'custom' : !choices.length ? 'all' : choices.join() === weekdays.join() ? 'weekdays'
    : choices.join() === weekend.join() ? 'weekend' : 'custom'
  const control = <Select className="wb-calendar-select" value={mode}
    onChange={(event) => {
      const next = event.target.value
      setEditing(next === 'custom')
      if (next !== 'custom') onChange(next === 'weekdays' ? [...weekdays] : next === 'weekend' ? [...weekend] : [])
    }}>
    <option value="all">{t('dashboards.weekAll')}</option>
    <option value="weekdays">{t('dashboards.weekDaysOnly')}</option>
    <option value="weekend">{t('dashboards.weekendOnly')}</option>
    <option value="custom">{t('dashboards.customWeek')}</option>
  </Select>
  return <div className="wb-calendar-days" data-compact={compact || undefined}>
    <Field label={t('dashboards.weekDays')}>{control}</Field>
    {mode === 'custom' ? <div className="wb-calendar-week" role="group" aria-label={t('dashboards.weekFilter')}>
      {order.map((day) => <button type="button" key={day} aria-pressed={choices.includes(day)}
        onClick={() => {
          const next = choices.includes(day) ? choices.filter((one) => one !== day) : [...choices, day].sort()
          const all = !next.length || next.length === days.length
          if (all) setEditing(false)
          onChange(all ? [] : next)
        }}>{t(dayNames[day])}</button>)}
    </div> : null}
  </div>
}
