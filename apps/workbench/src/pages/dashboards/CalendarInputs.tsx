import { Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { dayNames, days } from './model/calendar'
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
