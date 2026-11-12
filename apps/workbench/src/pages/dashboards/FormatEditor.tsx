import { useState } from 'react'
import { Button, Field, Input, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import { panelNumberFormat, type NumberFormat, type PanelNumberFormat } from '@console/lib/number-format'

/** Edits presentation only. No dataset queries or measure definitions belong here. */
export function FormatEditor({ format, columns, onChange }: {
  format?: PanelNumberFormat
  columns: string[]
  onChange: (format: PanelNumberFormat) => void
}) {
  const { t } = useI18n()
  const [selected, setSelected] = useState('')
  const target = columns.includes(selected) ? selected : ''
  const value = panelNumberFormat(format, target || undefined) ?? {}
  const override = target !== '' && Object.prototype.hasOwnProperty.call(format?.fields ?? {}, target)
  const write = (next: NumberFormat) => {
    if (!target) onChange({ ...next, ...(format?.fields ? { fields: format.fields } : {}) })
    else onChange({ ...format, fields: { ...format?.fields, [target]: next } })
  }
  const patch = (next: Partial<NumberFormat>) => write({ ...value, ...next })
  return <>
    <Field label={t('dashboards.formatTarget')} hint={t('dashboards.formatTargetHint')}>
      <Select value={target} onChange={(event) => setSelected(event.target.value)}>
        <option value="">{t('dashboards.formatDefault')}</option>
        {columns.map((key) => <option key={key} value={key}>{key}</option>)}
      </Select>
    </Field>
    {target ? <Button size="sm" variant="ghost" disabled={!override} onClick={() => {
      const fields = Object.fromEntries(Object.entries(format?.fields ?? {}).filter(([key]) => key !== target))
      onChange({ ...format, fields })
    }}>{t('dashboards.formatInherit')}</Button> : null}
    <Field label={t('dashboards.formatUnit')} hint={t('dashboards.formatUnitHint')}>
      <Select value={value.unit ?? 'none'} onChange={(event) => {
        const { scale: _scale, ...rest } = value
        write({ ...rest, unit: event.target.value as NumberFormat['unit'] })
      }}>
        <option value="none">{t('dashboards.formatPlain')}</option>
        <option value="short">{t('dashboards.formatShort')}</option>
        <option value="currency">{t('dashboards.formatCurrency')}</option>
        <option value="percent">{t('dashboards.formatPercent')}</option>
        <option value="pp">{t('dashboards.formatPP')}</option>
        <option value="bytes">{t('dashboards.formatBytes')}</option>
        <option value="duration">{t('dashboards.formatDuration')}</option>
        <option value="scientific">{t('dashboards.formatScientific')}</option>
      </Select>
    </Field>
    {value.unit === 'currency' ? <Field label={t('dashboards.formatCurrencyCode')}>
      <Select value={value.currency ?? 'USD'} onChange={(event) => patch({ currency: event.target.value })}>
        {['CNY', 'USD', 'EUR', 'JPY', 'HKD', 'SGD', 'GBP'].map((code) => <option key={code} value={code}>{code}</option>)}
      </Select>
    </Field> : null}
    {value.unit === 'bytes' ? <Field label={t('dashboards.formatBytesMode')} hint={t('dashboards.formatBytesModeHint')}>
      <Select value={value.bytesMode ?? 'binary'} onChange={(event) => patch({ bytesMode: event.target.value as 'binary' | 'decimal' })}>
        <option value="binary">{t('dashboards.formatBytesBinary')}</option>
        <option value="decimal">{t('dashboards.formatBytesDecimal')}</option>
      </Select>
    </Field> : null}
    <Field label={t('dashboards.formatDecimals')}>
      <Input type="number" min={0} max={6} value={value.decimals ?? 2}
        onChange={(event) => patch({ decimals: Math.min(6, Math.max(0, Number(event.target.value) || 0)) })} />
    </Field>
    {value.unit === 'percent' || value.unit === 'pp' ? <Field label={t('dashboards.formatScale')}>
      <Select value={value.scale ?? 'percent'} onChange={(event) => patch({ scale: event.target.value as 'ratio' | 'percent' })}>
        <option value="percent">{t('dashboards.formatScalePercent')}</option>
        <option value="ratio">{t('dashboards.formatScaleRatio')}</option>
      </Select>
    </Field> : null}
    <Field label={t('dashboards.formatFixed')}>
      <Select value={value.fixedDecimals ? 'yes' : 'no'} onChange={(event) => patch({ fixedDecimals: event.target.value === 'yes' })}>
        <option value="no">{t('dashboards.formatTrim')}</option>
        <option value="yes">{t('dashboards.formatKeep')}</option>
      </Select>
    </Field>
    <Field label={t('dashboards.formatSign')}>
      <Select value={value.sign ?? 'auto'} onChange={(event) => patch({ sign: event.target.value as 'auto' | 'always' })}>
        <option value="auto">{t('dashboards.formatSignAuto')}</option>
        <option value="always">{t('dashboards.formatSignAlways')}</option>
      </Select>
    </Field>
    <Field label={t('dashboards.formatDirection')}>
      <Select value={value.direction ?? ''} onChange={(event) => {
        const { direction: _direction, ...rest } = value
        write(event.target.value ? { ...rest, direction: event.target.value as 'increaseGood' | 'decreaseGood' } : rest)
      }}>
        <option value="">{t('dashboards.formatNeutral')}</option>
        <option value="increaseGood">{t('dashboards.formatIncreaseGood')}</option>
        <option value="decreaseGood">{t('dashboards.formatDecreaseGood')}</option>
      </Select>
    </Field>
  </>
}
