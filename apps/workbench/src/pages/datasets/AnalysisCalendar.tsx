import { useId, useRef, useState } from 'react'
import { CalendarIcon, ChevronDownIcon, CloseIcon } from '@console/components/icons'
import { IconButton, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { DateFilter } from '../dashboards/board/DateFilter'
import { FilterPopover } from '../dashboards/board/FilterPopover'
import { dayNames, matchingWeekRule, weekdays, weekend } from '../dashboards/model/calendar'
import type { AnalysisChoice, AnalysisPeriod, analysisFields } from './analysis'

type Calendar = ReturnType<typeof analysisFields>['calendars'][number]

export function AnalysisCalendar({ calendars, choice, onChange }: {
  calendars: Calendar[]
  choice: AnalysisChoice
  onChange: (choice: AnalysisChoice) => void
}) {
  const { t } = useI18n()
  const id = useId()
  const anchor = useRef<HTMLButtonElement | null>(null)
  const [editing, setEditing] = useState<{ field: string; existing?: AnalysisPeriod }>()
  const periods = choice.periods ?? []
  const available = calendars.filter((one) => !periods.some((period) => period.field === one.value))
  const suggested = available.find((one) => one.value === choice.dimension) ?? available[0]
  const field = calendars.find((one) => one.value === editing?.field)
  const weekStart = choice.grain === 'week' && choice.dimension === field?.value ? choice.weekStart : undefined
  const close = () => setEditing(undefined)
  const toggle = (trigger: HTMLButtonElement, column: Calendar, existing?: AnalysisPeriod) => {
    if (editing && trigger === anchor.current) return close()
    anchor.current = trigger
    setEditing({ field: column.value, existing })
  }
  const remove = (item: AnalysisPeriod) => onChange({ ...choice, periods: periods.filter((period) => period !== item) })
  const summary = ([from, to, ...days]: string[]) => {
    const range = from && to ? (from === to ? from : from + ' – ' + to)
      : from ? t('dashboards.from') + ' ' + from : to ? t('dashboards.to') + ' ' + to : ''
    const mask = days.join() === weekdays.join() ? t('dashboards.weekDaysOnly')
      : days.join() === weekend.join() ? t('dashboards.weekendOnly') : days.map((one) => t(dayNames[one])).join(', ')
    return [range.replaceAll('T', ' '), mask].filter(Boolean).join(' · ')
  }
  return <>
    {periods.map((period) => {
      const item = calendars.find((one) => one.value === period.field)
      const name = item?.label ?? period.field
      const title = name + ' · ' + summary(period.values)
      return <div className="wb-analysis-saved-condition wb-analysis-calendar" key={period.field}>
        <button type="button" disabled={!item} title={title} aria-haspopup="dialog" aria-expanded={editing?.existing === period}
          aria-controls={editing?.existing === period ? id : undefined} onClick={(event) => item && toggle(event.currentTarget, item, period)}>
          <CalendarIcon size={14} /><span>{title}</span>
        </button>
        <IconButton label={t('dashboards.removeConditionValue', { value: name })} onClick={() => remove(period)}>
          <CloseIcon size={13} />
        </IconButton>
      </div>
    })}
    {suggested ? <button type="button" className="wb-analysis-calendar" aria-haspopup="dialog"
      aria-expanded={Boolean(editing && !editing.existing)} aria-controls={editing && !editing.existing ? id : undefined}
      onClick={(event) => toggle(event.currentTarget, suggested)}>
      <CalendarIcon size={15} /><span>{available.length === 1 ? suggested.label : t('dashboards.compareAddRange')}</span>
      <ChevronDownIcon size={14} />
    </button> : null}
    {editing && field ? <FilterPopover id={id} anchor={anchor} label={field.label} calendar onClose={close}>
      <DateFilter key={field.value} name={!editing.existing && available.length > 1 ? undefined : field.label}
        header={!editing.existing && available.length > 1 ?
          <Select aria-label={t('dashboards.compareTime')} value={field.value}
            onChange={(event) => setEditing({ field: event.target.value })}>
            {available.map((one) => <option value={one.value} key={one.value}>{one.label}</option>)}
          </Select> : undefined}
        picker={field.type === 'date' ? 'date' : field.type === 'time' ? 'time' : 'datetime-local'}
        showDays={field.weekdays} weekStart={weekStart}
        value={editing.existing?.values ?? []} relativeHint={t('datasets.analysisDateHint')}
        initialRule={editing.existing && matchingWeekRule(editing.existing.rule, editing.existing.values, weekStart)}
        onApply={(values, rule) => {
          const next = { field: field.value, values, rule }
          if (values.length) onChange({ ...choice, periods: editing.existing
            ? periods.map((item) => item === editing.existing ? next : item) : [...periods, next] })
          else if (editing.existing) remove(editing.existing)
          anchor.current?.focus({ preventScroll: true })
          close()
        }} />
    </FilterPopover> : null}
  </>
}
