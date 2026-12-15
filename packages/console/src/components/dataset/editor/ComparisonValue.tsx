import { useI18n } from '@console/i18n'
import { Field, Input, Select } from '@console/components/ui'
import type { DataType } from '@console/types'
import { comparisonValue } from '../fields/conditions'

export function ComparisonValue({ type, value, onChange, label, disabled }: {
  type: DataType
  value: string
  onChange: (value: string) => void
  label?: string
  disabled?: boolean
}) {
  const { t } = useI18n()
  const input = type === 'datetime' || type === 'instant' ? 'datetime-local' : type === 'date' || type === 'time' ? type : 'text'
  return <Field label={label ?? t('dashboards.filterValue')}
    error={value && !comparisonValue(type, value) ? t('validation.format') : undefined}>
    {type === 'boolean'
      ? <Select value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)}>
        <option value="">{t('dashboards.conditionValue')}</option>
        <option value="true">{t('dashboards.filterTrue')}</option><option value="false">{t('dashboards.filterFalse')}</option>
      </Select>
      : <Input type={input} inputMode={type === 'number' ? 'decimal' : undefined}
        step={input === 'time' || input === 'datetime-local' ? 'any' : undefined}
        value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)} />}
  </Field>
}
