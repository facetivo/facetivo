// The settings column of the panel editor, past the picture's slots: what each column is called and
// how it writes its numbers, how it compares with earlier periods, and how the table is dressed.
//
// Every control here says what it does by what it is — a name, a choice of words, a colour — so
// nothing in this column carries a sentence explaining it.

import { useState, type ReactNode } from 'react'
import { Button, Drawer, Field, InfoTip, Input, Select, Toggle } from '@console/components/ui'
import { CalendarIcon, ChevronRightIcon, CloseIcon, PlusIcon } from '@console/components/icons'
import type { MessageKey } from '@console/i18n'
import type { Locale } from '@console/i18n/locales'
import type {
  CompareGood,
  ConditionalIcon,
  ConditionalIconRule,
  PanelCompare,
  PanelFilter,
  QueryFilter,
  PanelConditional,
  PanelFieldFormat,
  PanelHeaderStyle,
  PanelReference,
  PanelTableStyle,
  PanelTone,
  PanelTotals,
} from '@console/types'
import type { ChartKind } from '../../../chart-spec/model/spec'
import { GRAINS } from '../../../chart-spec/model/field'
import { comparisonName, offsetUnits } from '../../../chart-spec/model/compare'
import { HEADER_FILLS, HEADER_INKS } from '../../../chart-spec/model/header'
import type { Localized } from '../../../chart-spec/model/text'
import { displaySlots, type PanelDisplay } from '../model/dashboard'
import { LocalizedTextField } from '@console/components/LocalizedContent'

type T = (key: MessageKey, params?: Record<string, string | number>) => string

/** A choice of a few words, side by side: the words are the control. */
export function Seg<V extends string>({
  value,
  options,
  onChange,
  label,
}: {
  value: V
  options: { value: V; text: string }[]
  onChange: (value: V) => void
  label: string
}) {
  return (
    <div className="wb-seg" role="radiogroup" aria-label={label}>
      {options.map((one, index) => (
        <button
          key={one.value}
          type="button"
          role="radio"
          tabIndex={one.value === value ? 0 : -1}
          onKeyDown={(event) => {
            const step = ['ArrowLeft', 'ArrowUp'].includes(event.key) ? -1 : ['ArrowRight', 'ArrowDown'].includes(event.key) ? 1 : 0
            if (!step) return
            event.preventDefault()
            const next = (index + step + options.length) % options.length
            event.currentTarget.parentElement?.querySelectorAll('button')[next]?.focus()
            onChange(options[next].value)
          }}
          aria-checked={one.value === value}
          data-on={one.value === value ? '' : undefined}
          onClick={() => onChange(one.value)}
        >
          {one.text}
        </button>
      ))}
    </div>
  )
}

function Switch({ on, onChange, label }: { on: boolean; onChange: (on: boolean) => void; label: string }) {
  return <Toggle checked={on} onChange={onChange} label={label} />
}

/** One setting on a line: its name on the left, its control on the right. */
function Row({ name, children }: { name: string; children: ReactNode }) {
  return (
    <div className="wb-set">
      <span className="wb-set-name" title={name}>{name}</span>
      <span className="wb-set-control">{children}</span>
    </div>
  )
}

/** A titled group of settings. */
export function Group({ title, children, action, help }: { title: string; children: ReactNode; action?: ReactNode; help?: string }) {
  return (
    <section className="wb-set-group">
      <header className="wb-set-group-head">
        <h3 className="heading-with-info">{title}{help ? <InfoTip label={title}>{help}</InfoTip> : null}</h3>
        {action}
      </header>
      {children}
    </section>
  )
}

const TONES: PanelTone[] = ['accent', 'success', 'warning', 'danger', 'muted']
const TONE_TEXT: Record<PanelTone, MessageKey> = {
  accent: 'dashboards.toneAccent',
  success: 'dashboards.toneSuccess',
  warning: 'dashboards.toneWarning',
  danger: 'dashboards.toneDanger',
  muted: 'dashboards.toneMuted',
}

/** A colour chosen by meaning, or written by hand: swatches, then a box for the author's own. */
function ToneChoice({
  tone,
  color,
  onChange,
  t,
  label,
  custom: allowCustom = true,
}: {
  tone?: PanelTone
  color?: string
  onChange: (next: { tone?: PanelTone; color?: string }) => void
  t: T
  label: string
  /** Whether an author's own colour is offered. A line across a chart keeps to the meanings. */
  custom?: boolean
}) {
  const [custom, setCustom] = useState(Boolean(color))
  return (
    <span className="wb-tones" role="radiogroup" aria-label={label}>
      {TONES.map((one) => (
        <button
          key={one}
          type="button"
          role="radio"
          className="wb-tone"
          aria-checked={!custom && (tone ?? 'accent') === one}
          aria-label={t(TONE_TEXT[one])}
          title={t(TONE_TEXT[one])}
          data-on={!custom && (tone ?? 'accent') === one ? '' : undefined}
          style={{ background: `rgb(var(--wb-tone-${one}))` }}
          onClick={() => {
            setCustom(false)
            onChange({ tone: one, color: undefined })
          }}
        />
      ))}
      {allowCustom ? (
        <label className="wb-tone wb-tone-custom" data-on={custom ? '' : undefined} title={t('dashboards.toneCustom')}>
          <input
            type="color"
            aria-label={t('dashboards.toneCustom')}
            value={color ?? '#2563eb'}
            onChange={(event) => {
              setCustom(true)
              onChange({ tone, color: event.target.value })
            }}
          />
        </label>
      ) : null}
    </span>
  )
}

/** A row of preset colours. The first swatch is "no colour of its own", which clears the choice. */
function PresetSwatches({
  label,
  colors,
  value,
  onChange,
  t,
  custom = false,
}: {
  label: string
  colors: readonly string[]
  value?: string
  onChange: (next: string | undefined) => void
  t: T
  /** Offer a colour of the author's own after the presets. */
  custom?: boolean
}) {
  return (
    <span className="wb-tones" role="radiogroup" aria-label={label}>
      {colors.map((color) => (
        <button
          key={color || 'default'}
          type="button"
          role="radio"
          className={color ? 'wb-tone' : 'wb-tone wb-tone-none'}
          aria-checked={(value ?? '') === color}
          aria-label={color || t('dashboards.headerDefault')}
          title={color || t('dashboards.headerDefault')}
          data-on={(value ?? '') === color ? '' : undefined}
          style={color ? { background: color } : undefined}
          onClick={() => onChange(color || undefined)}
        />
      ))}
      {custom ? (
        <label className="wb-tone wb-tone-custom" title={t('dashboards.toneCustom')}>
          <input
            type="color"
            aria-label={t('dashboards.toneCustom')}
            value={value ?? '#f3f4f6'}
            onChange={(event) => onChange(event.target.value)}
          />
        </label>
      ) : null}
    </span>
  )
}

const UNITS: { value: NonNullable<PanelFieldFormat['unit']>; key: MessageKey }[] = [
  { value: 'none', key: 'dashboards.formatPlain' },
  { value: 'short', key: 'dashboards.formatShort' },
  { value: 'currency', key: 'dashboards.formatCurrency' },
  { value: 'percent', key: 'dashboards.formatPercent' },
  { value: 'bytes', key: 'dashboards.formatBytes' },
  { value: 'duration', key: 'dashboards.formatDuration' },
  { value: 'scientific', key: 'dashboards.formatScientific' },
]

export const CURRENCIES = ['CNY', 'USD', 'EUR', 'JPY', 'HKD', 'SGD', 'GBP']

/** A column's name and format, folded to one line until it is opened. */
function FieldRow({
  shown,
  defaultName,
  label,
  format,
  numeric,
  onLabel,
  onFormat,
  t,
}: {
  shown: string
  defaultName: (locale: Locale) => string
  label?: Localized
  format?: PanelFieldFormat
  numeric: boolean
  onLabel: (next: Localized | undefined) => void
  onFormat: (next: PanelFieldFormat | undefined) => void
  t: T
}) {
  const [open, setOpen] = useState(false)
  const patch = (next: Partial<PanelFieldFormat>) => {
    const merged: PanelFieldFormat = { ...format, ...next }
    for (const key of Object.keys(merged) as (keyof PanelFieldFormat)[]) {
      if (merged[key] === undefined || merged[key] === '') delete merged[key]
    }
    onFormat(Object.keys(merged).length > 0 ? merged : undefined)
  }
  const unit = format?.unit ?? 'none'
  const changed = Boolean(label) || Boolean(format && Object.keys(format).length > 0)
  return (
    <div className="wb-field-row">
      <button type="button" className="wb-field-row-head" title={shown}
        aria-haspopup="dialog" onClick={() => setOpen(true)}>
        <span className="wb-field-row-name">{shown}</span>
        {changed ? <span className="wb-field-row-dot" aria-hidden="true" /> : null}
        <ChevronRightIcon size={14} />
      </button>
      {open ? (
        <Drawer open size="md" className="wb-panel-field-drawer" title={shown}
          onClose={() => setOpen(false)}
          footer={changed ? <Button size="sm" variant="ghost" onClick={() => { onLabel(undefined); onFormat(undefined) }}>
            {t('dashboards.fieldReset')}
          </Button> : null}>
          <LocalizedTextField tabs label={t('datasets.displayName')} value={label} placeholder={defaultName} onChange={onLabel} />
          {numeric ? (
            <>
              <div className="wb-pair">
                <Field label={t('dashboards.formatUnit')}>
                  <Select
                    value={format?.unit ?? ''}
                    onChange={(event) =>
                      patch({ unit: (event.target.value || undefined) as PanelFieldFormat['unit'] })
                    }
                  >
                    <option value="">—</option>
                    {UNITS.map((one) => (
                      <option key={one.value} value={one.value}>
                        {t(one.key)}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label={t('dashboards.formatDecimals')}>
                  <Input
                    type="number"
                    min={0}
                    max={6}
                    value={format?.decimals === undefined ? '' : String(format.decimals)}
                    onChange={(event) =>
                      patch({
                        decimals:
                          event.target.value === ''
                            ? undefined
                            : Math.min(6, Math.max(0, Math.round(Number(event.target.value) || 0))),
                      })
                    }
                  />
                </Field>
              </div>
              {unit === 'currency' ? (
                <Field label={t('dashboards.formatCurrencyCode')}>
                  <Select value={format?.currency ?? 'CNY'} onChange={(event) => patch({ currency: event.target.value })}>
                    {CURRENCIES.map((code) => (
                      <option key={code} value={code}>
                        {code}
                      </option>
                    ))}
                  </Select>
                </Field>
              ) : null}
              {unit === 'bytes' ? (
                <Field label={t('dashboards.formatBytesMode')}>
                  <Seg
                    label={t('dashboards.formatBytesMode')}
                    value={format?.bytesMode ?? 'binary'}
                    onChange={(value) => patch({ bytesMode: value })}
                    options={[
                      { value: 'binary', text: t('dashboards.formatBytesBinary') },
                      { value: 'decimal', text: t('dashboards.formatBytesDecimal') },
                    ]}
                  />
                </Field>
              ) : null}
              {unit === 'percent' ? (
                <Field label={t('dashboards.percentScale')}>
                  <Seg
                    label={t('dashboards.percentScale')}
                    value={format?.percentScale ?? 'value'}
                    onChange={(value) => patch({ percentScale: value === 'value' ? undefined : value })}
                    options={[
                      { value: 'value', text: t('dashboards.percentValue') },
                      { value: 'ratio', text: t('dashboards.percentRatio') },
                    ]}
                  />
                </Field>
              ) : null}
              <div className="wb-pair">
                <Field label={t('dashboards.prefix')}>
                  <Input value={format?.prefix ?? ''} maxLength={8} onChange={(event) => patch({ prefix: event.target.value })} />
                </Field>
                <Field label={t('dashboards.suffix')}>
                  <Input value={format?.suffix ?? ''} maxLength={8} onChange={(event) => patch({ suffix: event.target.value })} />
                </Field>
              </div>
              <div className="wb-pair">
                <Field label={t('dashboards.columnAlign')}>
                  <Select
                    value={format?.align ?? 'auto'}
                    onChange={(event) =>
                      patch({ align: event.target.value === 'auto' ? undefined : (event.target.value as PanelFieldFormat['align']) })
                    }
                  >
                    <option value="auto">{t('dashboards.columnAlignAuto')}</option>
                    <option value="left">{t('dashboards.columnAlignLeft')}</option>
                    <option value="center">{t('dashboards.columnAlignCenter')}</option>
                    <option value="right">{t('dashboards.columnAlignRight')}</option>
                  </Select>
                </Field>
                <Field label={t('dashboards.formatSign')}>
                  <Select
                    value={format?.sign ?? 'auto'}
                    onChange={(event) => patch({ sign: event.target.value === 'auto' ? undefined : 'plus' })}
                  >
                    <option value="auto">{t('dashboards.formatSignAuto')}</option>
                    <option value="plus">{t('dashboards.formatSignPlus')}</option>
                  </Select>
                </Field>
              </div>
              <div className="wb-pair">
                <Field label={t('dashboards.formatZero')}>
                  <Select
                    value={format?.zero ?? 'zero'}
                    onChange={(event) =>
                      patch({ zero: event.target.value === 'zero' ? undefined : (event.target.value as PanelFieldFormat['zero']) })
                    }
                  >
                    <option value="zero">{t('dashboards.formatZeroZero')}</option>
                    <option value="dash">{t('dashboards.formatZeroDash')}</option>
                    <option value="blank">{t('dashboards.formatZeroBlank')}</option>
                  </Select>
                </Field>
                <Field label={t('dashboards.formatNegative')}>
                  <Select
                    value={format?.negative ?? 'minus'}
                    onChange={(event) =>
                      patch({
                        negative: event.target.value === 'minus' ? undefined : (event.target.value as PanelFieldFormat['negative']),
                      })
                    }
                  >
                    <option value="minus">{t('dashboards.formatNegativeMinus')}</option>
                    <option value="parentheses">{t('dashboards.formatNegativeParens')}</option>
                  </Select>
                </Field>
              </div>
            </>
          ) : null}
        </Drawer>
      ) : null}
    </div>
  )
}

/** Every column of the answer: its name in each language, and how its numbers are written. */
export function FieldsSection({
  keys,
  shown,
  defaultName,
  numeric,
  labels,
  fields,
  onLabels,
  onFields,
  t,
}: {
  keys: string[]
  shown: (key: string) => string
  defaultName: (key: string, locale: Locale) => string
  numeric: (key: string) => boolean
  labels?: Record<string, Localized>
  fields?: Record<string, PanelFieldFormat>
  onLabels: (next: Record<string, Localized> | undefined) => void
  onFields: (next: Record<string, PanelFieldFormat> | undefined) => void
  t: T
}) {
  if (keys.length === 0) return null
  const put = <V,>(current: Record<string, V> | undefined, key: string, value: V | undefined) => {
    const next = { ...current }
    if (value === undefined) delete next[key]
    else next[key] = value
    return Object.keys(next).length > 0 ? next : undefined
  }
  return (
    <Group title={t('dashboards.fields')}>
      <div className="wb-field-rows">
        {keys.map((key) => (
          <FieldRow
            key={key}
            shown={shown(key)}
            defaultName={(locale) => defaultName(key, locale)}
            label={labels?.[key]}
            format={fields?.[key]}
            numeric={numeric(key)}
            onLabel={(next) => onLabels(put(labels, key, next))}
            onFormat={(next) => onFields(put(fields, key, next))}
            t={t}
          />
        ))}
      </div>
    </Group>
  )
}

const GOOD: { value: CompareGood | 'off'; key: MessageKey }[] = [
  { value: 'up', key: 'dashboards.goodUp' },
  { value: 'down', key: 'dashboards.goodDown' },
  { value: 'neutral', key: 'dashboards.goodNeutral' },
  { value: 'off', key: 'dashboards.goodOff' },
]

/** Commit one change on blur or Enter so typing 12 periods does not also request one period. */
function PeriodCount({ count, label, hint, onChange }: {
  count: number
  label: string
  hint: string
  onChange: (count: number) => void
}) {
  const [text, setText] = useState(String(count))
  const valid = /^[1-9]\d?$|^100$/.test(text)
  return <Input className="wb-compare-count" aria-label={label} title={hint} type="number" min={1} max={100}
    step={1} inputMode="numeric" value={text} invalid={!valid}
    onChange={(event) => setText(event.target.value)}
    onBlur={() => {
      if (valid && Number(text) !== count) onChange(Number(text))
      else setText(String(count))
    }}
    onKeyDown={(event) => {
      if (event.key === 'Enter') {
        event.preventDefault()
        if (valid) event.currentTarget.blur()
        else event.currentTarget.reportValidity()
      }
      if (event.key === 'Escape') {
        event.stopPropagation()
        setText(String(count))
      }
    }} />
}

/** A time comparison changes the reading period. Formatting and direction are local display choices. */
export function CompareSection({ compare, times, metrics, filters, groupFilters, canShowLines, editRange, onChange, t }: {
  compare?: PanelCompare
  times: { value: string; text: string; grain?: string }[]
  metrics: { key: string; text: string }[]
  filters: PanelFilter[]
  groupFilters: QueryFilter[]
  canShowLines: boolean
  editRange: (field: string, at: number) => void
  onChange: (next: PanelCompare | undefined) => void
  t: T
}) {
  const timeField = compare?.timeField || times.find((one) => one.grain)?.value ||
    times.find((one) => filters.some((filter) => filter.field === one.value))?.value || times[0].value
  const time = times.find((one) => one.value === timeField)
  const kinds = compare?.kinds ?? []
  const write = (next: Partial<PanelCompare>) => onChange({
    timeField, kinds, metrics: metrics.map((one) => ({ key: one.key, good: 'up' })),
    ...compare, ...next,
  })
  const activeMetrics = compare?.metrics.filter((item) => metrics.some(({ key }) => item.key === key)) ??
    metrics.map((one) => ({ key: one.key, good: 'up' as const }))
  const setGood = (key: string, good: CompareGood | 'off') => {
    const selected = activeMetrics.filter((one) => one.key !== key)
    if (good !== 'off') selected.push({ key, good })
    write({ metrics: selected })
  }
  const options = offsetUnits(time?.grain)
  const offset = compare?.offset
  const validOffset = !offset || options.includes(offset.unit)
  const at = filters.findIndex((one) => one.field === timeField && ['range', 'last', 'gte', 'gt', 'eq'].includes(one.op))
  const groupBound = groupFilters.some((one) => one.field === timeField && ['gte', 'gt', 'eq'].includes(one.op))
  const hasStart = groupBound || at >= 0 && Boolean(filters[at].values[0])
  const display = compare?.display ?? 'auto'
  const periodLabel = time?.grain ? 'dashboards.comparePreviousBucket' : 'dashboards.compareWindow'

  return <>
    <Group title={t('dashboards.comparePeriods')} help={t(kinds.includes('yoy') && time?.grain === 'week'
      ? 'dashboards.compareWeekHint' : kinds.includes('previous') && !offset ? 'dashboards.compareHow' : 'dashboards.compareEnableHint')}
      action={kinds.length ? <Button type="button" size="sm" variant="ghost" icon={<CloseIcon size={15} />}
        iconLabel={t('dashboards.compareClear')} onClick={() => onChange(undefined)} /> : null}>
      <Field label={t('dashboards.compareTime')}>
        <div className="wb-compare-time">
        <Select aria-label={t('dashboards.compareTime')} value={timeField} onChange={(event) => write({ timeField: event.target.value, offset: undefined })}>
          {!time ? <option disabled value={timeField}>{timeField}</option> : null}
          {times.map((one) => <option key={one.value} value={one.value}>{one.text}</option>)}
        </Select>
        {time ? <Button size="sm" type="button" variant="ghost" icon={<CalendarIcon size={16} />}
          iconLabel={t(at < 0 ? 'dashboards.compareAddRange' : 'dashboards.compareEditRange')}
          onClick={() => editRange(timeField, at)} /> : null}
        </div>
      </Field>
      {!time ? <p className="field-error">{t('dashboards.compareNoTime')}</p>
        : <>
          {groupBound ? <span className="field-hint">{t('dashboards.compareGroup')}</span> : null}
          {!hasStart ? <span className="field-hint">{t('dashboards.compareNoRange')}</span> : null}
        </>}
      {(['yoy', 'previous'] as const).map((kind) => {
        const label = t(kind === 'yoy' ? 'dashboards.compareYoY' : 'dashboards.comparePrevious')
        return <Row key={kind} name={label}>
          <Switch label={label} on={kinds.includes(kind)} onChange={(on) => write({
            kinds: (['yoy', 'previous'] as const).filter((item) => item === kind ? on : kinds.includes(item)),
            metrics: activeMetrics.length ? activeMetrics : metrics.map(({ key }) => ({ key, good: 'up' })),
          })} />
        </Row>
      })}
      {kinds.includes('previous') ? <>
        <Field label={t('dashboards.compareOffset')}>
          <Select value={offset?.unit ?? ''} onChange={(event) => {
            const unit = options.find((one) => one === event.target.value)
            write({ offset: unit ? { unit, count: offset?.count ?? 1 } : undefined })
          }}>
            <option value="">{t('dashboards.compareDefault')} · {t(periodLabel)}</option>
            {!validOffset && offset ? <option value={offset.unit} disabled>{t(GRAINS[offset.unit])}</option> : null}
            {options.map((unit) => <option key={unit} value={unit}>{t(GRAINS[unit])}</option>)}
          </Select>
        </Field>
        {offset && validOffset ? <Row name={t('dashboards.compareCount')}>
          <PeriodCount key={offset.unit + offset.count} label={t('dashboards.compareCount')} count={offset.count}
            hint={comparisonName('previous', offset, t)} onChange={(count) => write({ offset: { ...offset, count } })} />
        </Row> : null}
        {!validOffset ? <p className="field-error" role="alert">{t('dashboards.compareInvalid')}</p> : null}
      </> : null}
    </Group>
    {kinds.length ? <>
      <Group title={t('dashboards.comparePresentation')} help={[
        t('dashboards.compareDisplayHint'), canShowLines && t('dashboards.compareLinesHint'),
      ].filter(Boolean).join(' ')}>
        <Select aria-label={t('dashboards.comparePresentation')} value={display}
          onChange={(event) => write({ display: event.target.value as PanelCompare['display'] })}>
          <option value="auto">{t('dashboards.compareAuto')}</option>
          <option value="relative">{t('dashboards.compareRelative')}</option>
          <option value="difference">{t('dashboards.compareDifference')}</option>
          <option value="baseline">{t('dashboards.compareBaseline')}</option>
        </Select>
        {display !== 'baseline' ? <Row name={t('dashboards.comparePrecision')}>
          <Select aria-label={t('dashboards.comparePrecision')} value={compare?.decimals ?? ''}
            onChange={(event) => write({ decimals: event.target.value ? Number(event.target.value) : undefined })}>
            <option value="">{t('dashboards.compareDefault')}</option>
            {[0, 1, 2, 3, 4].map((n) => <option key={n} value={n}>{n}</option>)}
          </Select>
        </Row> : null}
        {canShowLines ? <Row name={t('dashboards.compareLines')}>
          <Switch label={t('dashboards.compareLines')} on={Boolean(compare?.showLines)} onChange={(showLines) => write({ showLines })} />
        </Row> : null}
      </Group>
      <Group title={t('dashboards.compareMetricSettings')}>
        {metrics.map((one) => <Row key={one.key} name={one.text}>
          <Select aria-label={t('dashboards.compareMetricDirection', { name: one.text })}
            value={activeMetrics.find((item) => item.key === one.key)?.good ?? 'off'}
            onChange={(event) => setGood(one.key, event.target.value as CompareGood | 'off')}>
            {GOOD.map((two) => <option key={two.value} value={two.value}>{t(two.key)}</option>)}
          </Select>
        </Row>)}
        {!activeMetrics.length ? <p className="field-error" role="alert">{t('dashboards.compareNoMetric')}</p> : null}
      </Group>
    </> : null}
  </>
}

const ICONS: ConditionalIcon[] = ['up', 'down', 'flat', 'warn', 'ok']
const ICON_GLYPH: Record<ConditionalIcon, string> = { up: '▲', down: '▼', flat: '–', warn: '!', ok: '✓' }
const OPS: ConditionalIconRule['op'][] = ['gt', 'gte', 'lt', 'lte', 'eq', 'ne']
const OP_GLYPH: Record<ConditionalIconRule['op'], string> = { gt: '>', gte: '≥', lt: '<', lte: '≤', eq: '=', ne: '≠' }

function RuleEditor({
  rule,
  keys,
  shown,
  onChange,
  onRemove,
  t,
}: {
  rule: PanelConditional
  keys: string[]
  shown: (key: string) => string
  onChange: (next: PanelConditional) => void
  onRemove: () => void
  t: T
}) {
  const patch = (next: Partial<PanelConditional>) => onChange({ ...rule, ...next })
  return (
    <div className="wb-rule">
      <div className="wb-rule-head">
        <Select aria-label={t('dashboards.conditionalField')} value={rule.field} onChange={(event) => patch({ field: event.target.value })}>
          {keys.map((key) => (
            <option key={key} value={key}>
              {shown(key)}
            </option>
          ))}
        </Select>
        <Select
          aria-label={t('dashboards.conditional')}
          value={rule.mode}
          onChange={(event) => {
            const mode = event.target.value as PanelConditional['mode']
            onChange(
              mode === 'icons'
                ? { field: rule.field, mode, rules: rule.rules ?? defaultIconRules() }
                : mode === 'scale'
                  ? { field: rule.field, mode, from: 'danger', to: 'success' }
                  : mode === 'sign'
                    ? { field: rule.field, mode, positiveTone: 'success', negativeTone: 'danger', plus: true }
                    : { field: rule.field, mode, tone: 'accent' },
            )
          }}
        >
          <option value="bar">{t('dashboards.modeBar')}</option>
          <option value="scale">{t('dashboards.modeScale')}</option>
          <option value="icons">{t('dashboards.modeIcons')}</option>
          <option value="sign">{t('dashboards.modeSign')}</option>
        </Select>
        <button type="button" className="wb-icon-button" aria-label={t('dashboards.remove')} title={t('dashboards.remove')} onClick={onRemove}>
          <CloseIcon size={12} />
        </button>
      </div>
      {rule.mode === 'bar' ? (
        <Row name={t('dashboards.tone')}>
          <ToneChoice
            label={t('dashboards.tone')}
            tone={rule.tone}
            color={rule.color}
            onChange={(next) => patch(next)}
            t={t}
          />
        </Row>
      ) : null}
      {rule.mode === 'scale' ? (
        <>
          <Row name={t('dashboards.scaleLow')}>
            <ToneChoice
              label={t('dashboards.scaleLow')}
              tone={rule.from ?? 'danger'}
              color={rule.fromColor}
              onChange={(next) => patch({ from: next.tone, fromColor: next.color })}
              t={t}
            />
          </Row>
          <Row name={t('dashboards.scaleHigh')}>
            <ToneChoice
              label={t('dashboards.scaleHigh')}
              tone={rule.to ?? 'success'}
              color={rule.toColor}
              onChange={(next) => patch({ to: next.tone, toColor: next.color })}
              t={t}
            />
          </Row>
          <div className="wb-pair">
            <Field label={t('dashboards.scaleMin')}>
              <Input
                type="number"
                value={rule.min ?? ''}
                placeholder={t('dashboards.scaleAuto')}
                onChange={(event) => patch({ min: event.target.value || undefined })}
              />
            </Field>
            <Field label={t('dashboards.scaleMax')}>
              <Input
                type="number"
                value={rule.max ?? ''}
                placeholder={t('dashboards.scaleAuto')}
                onChange={(event) => patch({ max: event.target.value || undefined })}
              />
            </Field>
          </div>
        </>
      ) : null}
      {rule.mode === 'sign' ? (
        <>
          <Row name={t('dashboards.signPositive')}>
            <ToneChoice
              label={t('dashboards.signPositive')}
              tone={rule.positiveTone ?? 'success'}
              color={rule.positiveColor}
              onChange={(next) => patch({ positiveTone: next.tone, positiveColor: next.color })}
              t={t}
            />
          </Row>
          <Row name={t('dashboards.signNegative')}>
            <ToneChoice
              label={t('dashboards.signNegative')}
              tone={rule.negativeTone ?? 'danger'}
              color={rule.negativeColor}
              onChange={(next) => patch({ negativeTone: next.tone, negativeColor: next.color })}
              t={t}
            />
          </Row>
          <Row name={t('dashboards.signPlus')}>
            <Switch
              on={Boolean(rule.plus)}
              onChange={(on) => patch({ plus: on || undefined })}
              label={t('dashboards.signPlus')}
            />
          </Row>
        </>
      ) : null}
      {rule.mode === 'icons' ? (
        <div className="wb-icon-rules">
          {(rule.rules ?? []).map((one, at) => {
            const setOne = (next: Partial<ConditionalIconRule>) =>
              patch({ rules: (rule.rules ?? []).map((two, index) => (index === at ? { ...two, ...next } : two)) })
            return (
              <div className="wb-icon-rule" key={at}>
                <Select aria-label={t('dashboards.filterOp')} value={one.op} onChange={(event) => setOne({ op: event.target.value as ConditionalIconRule['op'] })}>
                  {OPS.map((op) => (
                    <option key={op} value={op}>
                      {OP_GLYPH[op]}
                    </option>
                  ))}
                </Select>
                <Input aria-label={t('dashboards.conditionValue')} value={one.value} onChange={(event) => setOne({ value: event.target.value })} />
                <Select aria-label={t('dashboards.iconRuleIcon')} value={one.icon} onChange={(event) => setOne({ icon: event.target.value as ConditionalIcon })}>
                  {ICONS.map((icon) => (
                    <option key={icon} value={icon}>
                      {ICON_GLYPH[icon]}
                    </option>
                  ))}
                </Select>
                <Select aria-label={t('dashboards.tone')} value={one.tone ?? ''} onChange={(event) => setOne({ tone: (event.target.value || undefined) as PanelTone | undefined })}>
                  <option value="">—</option>
                  {TONES.map((tone) => (
                    <option key={tone} value={tone}>
                      {t(TONE_TEXT[tone])}
                    </option>
                  ))}
                </Select>
                <button
                  type="button"
                  className="wb-icon-button"
                  aria-label={t('dashboards.remove')}
                  title={t('dashboards.remove')}
                  onClick={() => patch({ rules: (rule.rules ?? []).filter((_, index) => index !== at) })}
                >
                  <CloseIcon size={12} />
                </button>
              </div>
            )
          })}
          <button
            type="button"
            className="wb-add-line"
            onClick={() => patch({ rules: [...(rule.rules ?? []), { op: 'gte', value: '0', icon: 'up' }] })}
          >
            <PlusIcon size={11} />
            {t('dashboards.iconRuleAdd')}
          </button>
        </div>
      ) : null}
    </div>
  )
}

function defaultIconRules(): ConditionalIconRule[] {
  return [
    { op: 'gt', value: '0', icon: 'up', tone: 'success' },
    { op: 'lt', value: '0', icon: 'down', tone: 'danger' },
    { op: 'eq', value: '0', icon: 'flat', tone: 'muted' },
  ]
}

const TOTALS: { value: PanelTotals['fn'] | 'none'; key: MessageKey }[] = [
  { value: 'none', key: 'dashboards.totalsNone' },
  { value: 'sum', key: 'dashboards.totalsSum' },
  { value: 'avg', key: 'dashboards.totalsAvg' },
  { value: 'count', key: 'dashboards.totalsCount' },
]

/** A checklist of columns: what a totals row sums, which columns show a share. */
function Checklist({
  keys,
  shown,
  checked,
  onChange,
}: {
  keys: string[]
  shown: (key: string) => string
  checked: (key: string) => boolean
  onChange: (key: string, on: boolean) => void
}) {
  return (
    <div className="wb-checklist">
      {keys.map((key) => (
        <label key={key} className="wb-check">
          <input type="checkbox" checked={checked(key)} onChange={(event) => onChange(key, event.target.checked)} />
          {shown(key)}
        </label>
      ))}
    </div>
  )
}

/** How the panel is dressed: table style, rules, totals, reference lines, bins. */
export function StyleSection({
  kind,
  display,
  keys,
  numericKeys,
  shown,
  twoAxes,
  percentStack,
  onChange,
  t,
}: {
  kind: ChartKind
  display: PanelDisplay
  keys: string[]
  numericKeys: string[]
  shown: (key: string) => string
  twoAxes: boolean
  percentStack: boolean
  onChange: (next: PanelDisplay) => void
  t: T
}) {
  const slots = displaySlots(kind)
  const style = display.style ?? {}
  const setStyle = (next: Partial<PanelTableStyle>) => onChange({ ...display, style: { ...style, ...next } })
  const rules = display.conditional ?? []
  const setRules = (next: PanelConditional[]) => onChange({ ...display, conditional: next })
  const free = numericKeys.find((key) => !rules.some((one) => one.field === key)) ?? numericKeys[0]
  const totals = display.totals
  const references = display.reference ?? []
  const setReferences = (next: PanelReference[]) => onChange({ ...display, reference: next })
  const header = display.header ?? {}
  const setHeader = (next: Partial<PanelHeaderStyle>) => {
    const merged = { ...header, ...next }
    onChange({ ...display, header: merged.fill || merged.text ? merged : undefined })
  }

  return (
    <>
      <Group title={t('dashboards.sectionHeader')}>
        <div className="wb-set-stack">
          <Row name={t('dashboards.headerFill')}>
            <PresetSwatches
              label={t('dashboards.headerFill')}
              colors={HEADER_FILLS}
              value={header.fill}
              onChange={(fill) => setHeader({ fill })}
              t={t}
            />
          </Row>
          <Row name={t('dashboards.headerInk')}>
            <PresetSwatches
              label={t('dashboards.headerInk')}
              colors={HEADER_INKS}
              value={header.text}
              onChange={(text) => setHeader({ text })}
              t={t}
            />
          </Row>
        </div>
      </Group>

      {slots.values ? (
        <Group title={t('dashboards.showValues')}>
          <Row name={t('dashboards.showValues')}>
            <Switch
              on={Boolean(display.showValues)}
              onChange={(on) => onChange({ ...display, showValues: on || undefined })}
              label={t('dashboards.showValues')}
            />
          </Row>
        </Group>
      ) : null}

      {slots.table ? (
        <Group title={t('dashboards.sectionTable')}>
          <div className="wb-set-stack">
            <Row name={t('dashboards.density')}>
              <Seg
                label={t('dashboards.density')}
                value={style.density ?? 'comfortable'}
                onChange={(value) => setStyle({ density: value })}
                options={[
                  { value: 'compact', text: t('dashboards.densityCompact') },
                  { value: 'comfortable', text: t('dashboards.densityComfortable') },
                ]}
              />
            </Row>
            <Row name={t('dashboards.zebra')}>
              <Switch on={Boolean(style.zebra)} onChange={(on) => setStyle({ zebra: on })} label={t('dashboards.zebra')} />
            </Row>
            <Row name={t('dashboards.borders')}>
              <Seg
                label={t('dashboards.borders')}
                value={style.borders ?? 'rows'}
                onChange={(value) => setStyle({ borders: value })}
                options={[
                  { value: 'rows', text: t('dashboards.bordersRows') },
                  { value: 'grid', text: t('dashboards.bordersGrid') },
                  { value: 'none', text: t('dashboards.bordersNone') },
                ]}
              />
            </Row>
            <Row name={t('dashboards.header')}>
              <Seg
                label={t('dashboards.header')}
                value={style.header ?? 'muted'}
                onChange={(value) => setStyle({ header: value })}
                options={[
                  { value: 'muted', text: t('dashboards.headerMuted') },
                  { value: 'plain', text: t('dashboards.headerPlain') },
                ]}
              />
            </Row>
            <Row name={t('dashboards.tableHeaderFill')}>
              <PresetSwatches
                label={t('dashboards.tableHeaderFill')}
                colors={HEADER_FILLS}
                value={style.headerFill}
                onChange={(fill) => setStyle({ headerFill: fill })}
                t={t}
                custom
              />
            </Row>
            <Row name={t('dashboards.emptyCells')}>
              <Seg
                label={t('dashboards.emptyCells')}
                value={style.empty ?? (kind === 'pivot' ? 'dash' : 'blank')}
                onChange={(value) => setStyle({ empty: value })}
                options={[
                  { value: 'blank', text: t('dashboards.emptyBlank') },
                  { value: 'dash', text: t('dashboards.emptyDash') },
                ]}
              />
            </Row>
            <Row name={t('dashboards.alignNumbers')}>
              <Seg
                label={t('dashboards.alignNumbers')}
                value={style.align ?? 'auto'}
                onChange={(value) => setStyle({ align: value })}
                options={[
                  { value: 'auto', text: t('dashboards.columnAlignAuto') },
                  { value: 'left', text: t('dashboards.columnAlignLeft') },
                ]}
              />
            </Row>
          </div>
        </Group>
      ) : null}

      {slots.conditional ? (
        <Group
          title={t('dashboards.conditional')}
          action={
            free ? (
              <button
                type="button"
                className="wb-icon-button"
                aria-label={t('dashboards.conditionalAdd')}
                title={t('dashboards.conditionalAdd')}
                onClick={() => setRules([...rules, { field: free, mode: 'bar', tone: 'accent' }])}
              >
                <PlusIcon size={12} />
              </button>
            ) : null
          }
        >
          {rules.map((rule, at) => (
            <RuleEditor
              key={at}
              rule={rule}
              keys={keys}
              shown={shown}
              t={t}
              onChange={(next) => setRules(rules.map((one, index) => (index === at ? next : one)))}
              onRemove={() => setRules(rules.filter((_, index) => index !== at))}
            />
          ))}
        </Group>
      ) : null}

      {slots.totals ? (
        <Group title={t('dashboards.totals')}>
          <div className="wb-set-stack">
            <Seg
              label={t('dashboards.totals')}
              value={totals?.fn ?? 'none'}
              onChange={(value) =>
                onChange({ ...display, totals: value === 'none' ? undefined : { ...totals, fn: value } })
              }
              options={TOTALS.map((one) => ({ value: one.value, text: t(one.key) }))}
            />
            {totals && numericKeys.length > 0 ? (
              <>
                <span className="wb-set-label">{t('dashboards.totalsColumns')}</span>
                <Checklist
                  keys={numericKeys}
                  shown={shown}
                  checked={(key) => !totals.columns || totals.columns.includes(key)}
                  onChange={(key, on) => {
                    const current = totals.columns ?? numericKeys
                    const next = on ? [...current, key] : current.filter((one) => one !== key)
                    onChange({
                      ...display,
                      totals: { ...totals, columns: next.length === numericKeys.length ? undefined : next },
                    })
                  }}
                />
                <span className="wb-set-label">{t('dashboards.totalsShares')}</span>
                <Checklist
                  keys={numericKeys}
                  shown={shown}
                  checked={(key) => Boolean(totals.shares?.includes(key))}
                  onChange={(key, on) => {
                    const current = totals.shares ?? []
                    const next = on ? [...current, key] : current.filter((one) => one !== key)
                    onChange({ ...display, totals: { ...totals, shares: next.length > 0 ? next : undefined } })
                  }}
                />
              </>
            ) : null}
          </div>
        </Group>
      ) : null}

      {slots.reference && percentStack && references.length > 0 ?
        <Group title={t('dashboards.reference')}><p className="field-hint">{t('dashboards.referenceHiddenForPercent')}</p></Group> : null}
      {slots.reference && !percentStack ? (
        <Group
          title={t('dashboards.reference')}
          action={
            <button
              type="button"
              className="wb-icon-button"
              aria-label={t('dashboards.referenceAdd')}
              title={t('dashboards.referenceAdd')}
              onClick={() => setReferences([...references, { kind: 'const', value: '', tone: 'danger' }])}
            >
              <PlusIcon size={12} />
            </button>
          }
        >
          {references.map((one, at) => {
            const setOne = (next: Partial<PanelReference>) =>
              setReferences(references.map((two, index) => (index === at ? { ...two, ...next } : two)))
            return (
              <div className="wb-rule" key={at}>
                <div className="wb-rule-head">
                  <Seg
                    label={t('dashboards.reference')}
                    value={one.kind}
                    onChange={(value) => setOne({ kind: value, tone: value === 'avg' ? 'muted' : 'danger' })}
                    options={[
                      { value: 'const', text: t('dashboards.referenceConst') },
                      { value: 'avg', text: t('dashboards.referenceAvg') },
                    ]}
                  />
                  <button
                    type="button"
                    className="wb-icon-button"
                    aria-label={t('dashboards.remove')}
                    title={t('dashboards.remove')}
                    onClick={() => setReferences(references.filter((_, index) => index !== at))}
                  >
                    <CloseIcon size={12} />
                  </button>
                </div>
                <div className="wb-pair">
                  {one.kind === 'const' ? (
                    <Field label={t('dashboards.referenceValue')}>
                      <Input type="number" value={one.value ?? ''} onChange={(event) => setOne({ value: event.target.value })} />
                    </Field>
                  ) : null}
                  <Field label={t('dashboards.referenceLabel')}>
                    <Input value={one.label ?? ''} maxLength={40} onChange={(event) => setOne({ label: event.target.value || undefined })} />
                  </Field>
                </div>
                {twoAxes ? (
                  <Row name={t('dashboards.axis')}>
                    <Seg
                      label={t('dashboards.axis')}
                      value={one.axis ?? 'left'}
                      onChange={(value) => setOne({ axis: value })}
                      options={[
                        { value: 'left', text: t('dashboards.axisLeft') },
                        { value: 'right', text: t('dashboards.axisRight') },
                      ]}
                    />
                  </Row>
                ) : null}
                <Row name={t('dashboards.tone')}>
                  <ToneChoice
                    label={t('dashboards.tone')}
                    tone={one.tone}
                    custom={false}
                    onChange={(next) => setOne({ tone: next.tone ?? one.tone })}
                    t={t}
                  />
                </Row>
              </div>
            )
          })}
        </Group>
      ) : null}

      {slots.bins ? (
        <Group title={t('dashboards.bins')}>
          <Input
            type="number"
            min={2}
            max={50}
            aria-label={t('dashboards.bins')}
            value={String(display.bins ?? 10)}
            onChange={(event) =>
              onChange({ ...display, bins: Math.min(50, Math.max(2, Math.round(Number(event.target.value) || 10))) })
            }
          />
        </Group>
      ) : null}
    </>
  )
}
