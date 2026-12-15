import { useRef, useState, type ReactNode } from 'react'
import { Button, Field, Input, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { DashboardFilter } from '@console/types'
import type { MomentInput } from '../../../chart-spec/model/field'
import { DayPicker, RecentInput } from '../CalendarInputs'
import { dateValues, parseSpan, presets, resolveRange } from '../model/calendar'

interface DateSelection {
  values: string[]
  rule?: string
}

function invalidRange({ values: [from, to], rule }: DateSelection) {
  return Boolean((from && to && (to.length === 10 ? from.slice(0, 10) : from) > to) || (rule && !resolveRange(rule)))
}

function RangeFields({ picker, selection, weekStart, name, onChange, showDays }: {
  picker: MomentInput
  selection: DateSelection
  weekStart?: string
  name?: string
  showDays: boolean
  onChange: (next: DateSelection) => void
}) {
  const { t } = useI18n()
  const { rule = '', values: [from = '', to = '', ...days] } = selection
  const relative = picker !== 'time' && Boolean(rule)
  const [editing, setEditing] = useState(false)
  const custom = rule.startsWith('last') && (editing || !Object.hasOwn(presets, rule))
  // Retain the other range when switching tabs. Weekdays belong to neither tab.
  const absoluteDates = useRef(relative ? [from, to] : undefined)
  const lastRule = useRef(rule || 'last7d')
  const choose = (next: string) => onChange({ rule: next, values: dateValues(resolveRange(next, new Date(), weekStart), days) })
  const switchMode = (next: boolean) => {
    if (next === relative) return
    if (next) {
      absoluteDates.current = [from, to]
      choose(lastRule.current)
    } else {
      lastRule.current = rule
      onChange({ values: dateValues(absoluteDates.current ?? null, days) })
    }
  }
  const bound = (index: number, value: string) => {
    // A calendar preset covers the entire final day. Keep it as a day until
    // the user picks a more precise bound.
    const dateOnly = picker === 'datetime-local' && /^\d{4}-\d{2}-\d{2}$/.test(value)
    const visible = dateOnly ? value + (index ? 'T23:59:59' : 'T00:00:00') : value.replace(' ', 'T')
    return <Field label={t(index ? 'dashboards.to' : 'dashboards.from')}>
      <Input type={picker} value={visible} step={picker === 'date' ? undefined : 1}
        onChange={(event) => {
          const next = [from, to]
          next[index] = event.target.value
          setEditing(false)
          onChange({ values: dateValues(next, days) })
        }} />
    </Field>
  }
  return <>
    {name || picker !== 'time' ? <div className="wb-range-title">
      {name ? <div className="wb-dashboard-dimension-name" title={name}>{name}</div> : null}
      {picker !== 'time' ? <div className="segmented" role="group" aria-label={t('dashboards.calendarRange')}>
        <button type="button" aria-pressed={!relative} onClick={() => switchMode(false)}>{t('dashboards.absoluteTime')}</button>
        <button type="button" aria-pressed={relative} onClick={() => switchMode(true)}>{t('dashboards.relativeTime')}</button>
      </div> : null}
    </div> : null}
    {relative ? <>
      <div className="wb-range-relative">
        <Select className="wb-calendar-select" aria-label={t('dashboards.quickRange')} value={custom ? 'custom' : rule}
          onChange={(event) => {
            const next = event.target.value
            setEditing(next === 'custom')
            choose(next === 'custom' ? rule.startsWith('last') ? rule : 'last7d' : next)
          }}>
          <option value="custom">{t('dashboards.relativeRange')}</option>
          {Object.entries(presets).map(([key, title]) => <option key={key} value={key}>{t(title)}</option>)}
        </Select>
        {custom ? <RecentInput hideLabel hours={picker === 'datetime-local'} span={rule.slice(4)}
          onChange={(next) => choose('last' + next)} /> : null}
      </div>
      {from && to ? <output className="field-hint wb-range-preview">
        {from === to ? from : t('dashboards.recentPreview', { from: from.replace('T', ' '), to: to.replace('T', ' ') })}
      </output> : null}
    </> : <>
      <div className="wb-group-filter-dates" data-precision={picker}>{bound(0, from)}{bound(1, to)}</div>
      {invalidRange(selection) ? <p role="alert" className="field-error">
        {t(picker === 'date' ? 'dashboards.rangeDatesInvalid' : 'dashboards.rangeTimesInvalid')}
      </p> : null}
    </>}
    {picker !== 'time' && (showDays || days.length > 0) ? <DayPicker value={days} weekStart={weekStart} compact
      onChange={(next) => onChange({ rule: rule || undefined, values: dateValues([from, to], next) })} /> : null}
  </>
}

export function DateFilter({ name, value, initialRule, showDays, onApply, weekStart, picker = 'date', header, relativeHint }: {
  name?: string
  header?: ReactNode
  relativeHint?: string
  value: string[]
  initialRule?: string
  weekStart?: string
  picker?: MomentInput
  showDays: boolean
  onApply: (values: string[], rule?: string) => void
}) {
  const { t } = useI18n()
  const [selection, setSelection] = useState<DateSelection>({ values: value, rule: initialRule })
  const disabled = invalidRange(selection)
  return <form className="wb-dashboard-filter-form" onSubmit={(event) => {
    event.preventDefault()
    event.stopPropagation()
    if (!disabled) onApply(selection.values, selection.rule || undefined)
  }}>
    <div className="wb-dashboard-dimension-content">
      {header}
      <RangeFields picker={picker} name={name} selection={selection} showDays={showDays} weekStart={weekStart} onChange={setSelection} />
      {relativeHint && selection.rule ? <span className="field-hint">{relativeHint}</span> : null}
    </div>
    <div className="wb-dashboard-dimension-actions">
      <Button type="button" size="sm" variant="ghost" disabled={!selection.values.length && !selection.rule} onClick={() => onApply([])}>{t('common.clear')}</Button>
      <Button type="submit" size="sm" variant="primary" disabled={disabled}>{t('dashboards.apply')}</Button>
    </div>
  </form>
}

export function DateDefault({ filter, picker, showDays, weekStart, onChange }: {
  picker: MomentInput
  filter: DashboardFilter
  weekStart?: string
  showDays: boolean
  onChange: (next: DashboardFilter) => void
}) {
  const { t } = useI18n()
  const rule = filter.default
  const range = resolveRange(rule, new Date(), weekStart)
  return <div className="wb-date-default">
    <RangeFields picker={picker} name={t('dashboards.filterDefault')} showDays={showDays} weekStart={weekStart}
      selection={{ rule: typeof rule === 'string' ? rule : undefined, values: dateValues(range, filter.weekdays) }}
      onChange={({ values, rule }) => {
        const [from, to, ...weekdays] = values
        onChange({ ...filter, default: rule || (from || to ? [from, to] : undefined), weekdays: weekdays.length ? weekdays : undefined })
      }} />
  </div>
}

export function validDateDefault(filter: DashboardFilter | null | undefined) {
  const rule = filter?.default
  if (filter?.kind !== 'date' || !rule) return true
  if (Array.isArray(rule)) return !invalidRange({ values: rule })
  return rule.startsWith('last') ? parseSpan(rule.slice(4))?.valid && Boolean(resolveRange(rule)) : Boolean(resolveRange(rule))
}
