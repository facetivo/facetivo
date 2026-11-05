import { ChevronRightIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { Button, Field, IconButton, Input, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n'
import type { Locale } from '@console/i18n/locales'
import type { DatasetColumn } from '@console/types'
import { ContentLanguageTabs } from './ContentLanguageTabs'
import { nameProblem, timeProblem } from '../../lib/validation'

// The twelve kinds a column may be. A physical column's is read from the engine and shown; a
// calculated one is picked here, because an expression has no catalogue to be read from and the
// platform only needs to know what the result *is*, not how it is stored.
const DATA_TYPES = [
  { value: 'text', label: 'datasets.typeText' },
  { value: 'number', label: 'datasets.typeNumber' },
  { value: 'boolean', label: 'datasets.typeBoolean' },
  { value: 'date', label: 'datasets.typeDate' },
  { value: 'time', label: 'datasets.typeTime' },
  { value: 'datetime', label: 'datasets.typeDatetime' },
  { value: 'array', label: 'datasets.typeArray' },
  { value: 'json', label: 'datasets.typeJson' },
  { value: 'bitmap', label: 'datasets.typeBitmap' },
  { value: 'hll', label: 'datasets.typeHll' },
  { value: 'percentile', label: 'datasets.typePercentile' },
  { value: 'other', label: 'datasets.typeOther' },
] as const

// A normalised map carries its key and value kinds in the classification itself. It is not one of
// the twelve kinds a form may pick — only the engine can say what a map holds.
const typeLabel = (dataType: string): MessageKey =>
  DATA_TYPES.find((one) => one.value === dataType)?.label ?? 'datasets.typeOther'

// A map is printed as the shape it is, `map<text,number>`: "Map" alone says nothing about what a
// lookup returns, and that is what decides whether the column may be summed or shown.
const isMap = (dataType: string) => dataType.startsWith('map<')

// The three aggregate states: their flags are decided by the kind, not by the form.
const STATE_TYPES = new Set(['bitmap', 'hll', 'percentile'])

const FLAGS = [
  { key: 'temporal', label: 'datasets.flagTemporal' },
  { key: 'filterable', label: 'datasets.flagFilterable' },
  { key: 'joinable', label: 'datasets.flagJoinable' },
  { key: 'dimension', label: 'datasets.flagDimension' },
  { key: 'aggregatable', label: 'datasets.flagAggregatable' },
] as const

// The kind answers "is this a time" when it can. The flag is only a question for the kinds that do
// not carry it — a text of '2026-10-21' or a number of 20261021.
const isMomentType = (dataType: string) =>
  dataType === 'date' || dataType === 'time' || dataType === 'datetime'

// A layout whose fields run out of time order cannot be compared as stored: '31/12/2026' sorts
// after '01/01/2027', so a range filter returns the wrong rows.
const FIELD_ORDER: { rank: number; tokens: string[] }[] = [
  { rank: 0, tokens: ['2006', '06'] },
  { rank: 1, tokens: ['01'] },
  { rank: 2, tokens: ['02'] },
  { rank: 3, tokens: ['15', '03'] },
  { rank: 4, tokens: ['04'] },
  { rank: 5, tokens: ['05'] },
]

const inTimeOrder = (layout: string) => {
  const found = FIELD_ORDER.map((field) => {
    const at = Math.min(
      ...field.tokens.map((token) => {
        const index = layout.indexOf(token)
        return index < 0 ? Number.POSITIVE_INFINITY : index
      }),
    )
    return { rank: field.rank, at }
  }).filter((field) => Number.isFinite(field.at))

  const order = found.sort((left, right) => left.at - right.at).map((field) => field.rank)
  return order.every((rank, index) => index === 0 || order[index - 1] <= rank)
}

// An offset is two numbers — hours with a sign, minutes — stored as one string: +08:00.
const hoursOf = (tz: unknown) => {
  const text = typeof tz === 'string' ? tz.replace(/^[+-]/, '') : ''
  if (!text) return ''
  const [hours = ''] = text.split(':')
  return `${typeof tz === 'string' && tz.startsWith('-') ? '-' : '+'}${hours}`
}

const minutesOf = (tz: unknown) => {
  const text = typeof tz === 'string' ? tz.replace(/^[+-]/, '') : ''
  const parts = text.split(':')
  return parts.length > 1 ? parts[1] : ''
}

const setOffset = (
  index: number,
  hours: string,
  minutes: string,
  format: Record<string, unknown> | undefined,
  onChange: (index: number, patch: Partial<DatasetColumn>) => void,
) => {
  const digits = hours.replace(/[^0-9]/g, '').slice(0, 2)
  const mins = minutes.replace(/[^0-9]/g, '').slice(0, 2)
  if (!digits && !mins) {
    onChange(index, { format: { ...format, tz: '' } })
    return
  }
  const sign = hours.trim().startsWith('-') ? '-' : '+'
  onChange(index, {
    format: { ...format, tz: `${sign}${digits.padStart(2, '0')}:${mins.padStart(2, '0')}` },
  })
}

type Row = DatasetColumn & { derived?: boolean }

/**
 * A dataset's columns.
 *
 * Rows summarize names, types and five flags; details show expressions, labels and formats.
 * Join permission remains independent of temporal flags.
 */
export function ColumnTable({
  columns,
  expanded,
  reading,
  canReadSource,
  contentLocale,
  defaultLocale,
  onChange,
  onContentLocale,
  onExpand,
  onRead,
  onAdd,
  onRemove,
}: {
  columns: Row[]
  expanded: number | null
  reading: boolean
  canReadSource: boolean
  contentLocale: Locale
  defaultLocale: Locale
  onChange: (index: number, patch: Partial<DatasetColumn>) => void
  onContentLocale: (next: Locale) => void
  onExpand: (index: number | null) => void
  onRead: () => void
  onAdd: () => void
  onRemove: (index: number) => void
}) {
  const { t } = useI18n()

  return (
    <>
      <div className="dataset-toolbar">
        <span className="muted">{columns.length === 0 ? t('datasets.readHint') : null}</span>
        <span className="dataset-toolbar-actions">
          <Button
            variant="ghost"
            size="sm"
            loading={reading}
            disabled={!canReadSource}
            onClick={onRead}
          >
            {reading ? t('datasets.readingColumns') : t('datasets.readColumns')}
          </Button>
        </span>
      </div>

      <div className="table-card dataset-grid">
        <div className="table-scroll">
          <table className="table table-columns">
            <thead>
              <tr>
                <th>{t('datasets.name')}</th>
                <th>{t('datasets.columnType')}</th>
                {FLAGS.map((flag) => (
                  <th key={flag.key} className="col-flag">
                    {t(flag.label)}
                  </th>
                ))}
                <th className="col-action" />
              </tr>
            </thead>
            <tbody>
              {columns.map((column, index) => {
                const impliedTime = isMomentType(column.dataType)
                const timeIssue = timeProblem(column)
                const nameIssue = column.derived && column.name.trim()
                  ? nameProblem(column.name, columns.some(
                      (other) => other !== column && other.name.trim().toLowerCase() === column.name.trim().toLowerCase(),
                    ))
                  : ''
                return [
                  <tr key={index} data-open={expanded === index}>
                    <td>
                      <div className="cell-row">
                        <button
                          type="button"
                          className="row-expand"
                          aria-expanded={expanded === index}
                          aria-label={t('datasets.columnProperties')}
                          onClick={() => onExpand(expanded === index ? null : index)}
                        >
                          <ChevronRightIcon size={13} />
                        </button>
                        {column.derived ? (
                          <input
                            className={`cell-input${nameIssue ? ' cell-input-invalid' : ''}`}
                            autoFocus={!column.name && index === columns.length - 1}
                            value={column.name}
                            placeholder="column"
                            title={nameIssue ? t(nameIssue) : undefined}
                            onChange={(event) => onChange(index, { name: event.target.value })}
                            spellCheck={false}
                          />
                        ) : (
                          <span className="cell-static">{column.name}</span>
                        )}
                      </div>
                    </td>
                    <td>
                      <div className="cell-row">
                        {/* What may be done with the column, not how it is stored. A calculated
                            column picks its kind here; a source column's is the engine's answer. */}
                        {column.derived ? (
                          <select
                            className="cell-select"
                            value={column.dataType}
                            aria-label={t('datasets.dataType')}
                            onChange={(event) => onChange(index, { dataType: event.target.value })}
                          >
                            {DATA_TYPES.map((one) => (
                              <option key={one.value} value={one.value}>
                                {t(one.label)}
                              </option>
                            ))}
                          </select>
                        ) : isMap(column.dataType) ? (
                          <span className="cell-static mono" title={column.dataType}>
                            {column.dataType}
                          </span>
                        ) : (
                          <span className="cell-static">{t(typeLabel(column.dataType))}</span>
                        )}
                      </div>
                    </td>
                    {FLAGS.map((flag) => {
                      const isTime = flag.key === 'temporal'
                      const impliedByTime = flag.key !== 'joinable' && !isTime && column.temporal
                      // A set is merged by a declared measure, not by ticking a flag: letting the
                      // box be ticked and then clearing it on save is a silent change to what was
                      // asked. Show why it is closed instead.
                      const stateRefused =
                        STATE_TYPES.has(column.dataType) &&
                        (flag.key === 'temporal' ||
                          flag.key === 'dimension' ||
                          flag.key === 'aggregatable' ||
                          (flag.key === 'filterable' && column.dataType !== 'bitmap'))
                      // A map's flags are decided by what a lookup releases. Show them, but do not
                      // offer them to be edited: a tick here would be cleared on save.
                      const mapKind = column.dataType.startsWith('map<')
                      const locked = stateRefused || mapKind || (isTime ? impliedTime : impliedByTime)
                      const on = stateRefused
                        ? false
                        : mapKind
                          ? Boolean(column[flag.key])
                          : isTime
                            ? column.temporal || impliedTime
                            : Boolean(column[flag.key]) || impliedByTime
                      return (
                        <td key={flag.key} className="col-flag">
                          <input
                            type="checkbox"
                            className="flag-box"
                            checked={on}
                            disabled={locked}
                            aria-label={t(flag.label)}
                            title={
                              mapKind
                                ? t('datasets.mapFlagLocked')
                                : stateRefused
                                  ? t('datasets.stateFlagLocked')
                                : isTime && impliedTime
                                  ? t('datasets.temporalByType')
                                  : impliedByTime
                                    ? t('datasets.temporalImplies')
                                    : undefined
                            }
                            onChange={() =>
                              onChange(
                                index,
                                isTime
                                  ? column.temporal
                                    ? { temporal: false, format: {} }
                                    : {
                                        temporal: true,
                                        filterable: true,
                                        dimension: true,
                                        aggregatable: true,
                                      }
                                  : { [flag.key]: !column[flag.key] },
                              )
                            }
                          />
                        </td>
                      )
                    })}
                    <td className="col-action">
                      <IconButton
                        label={t('datasets.remove')}
                        onClick={() => onRemove(index)}
                      >
                        <TrashIcon size={13} />
                      </IconButton>
                    </td>
                  </tr>,

                  expanded === index ? (
                    <tr key={`detail-${index}`} className="row-detail">
                      <td colSpan={FLAGS.length + 3}>
                        <div className="row-detail-grid">
                          <Field label={t('datasets.tags')} htmlFor={`tags-${index}`}>
                            <Input
                              id={`tags-${index}`}
                              value={(column.tags ?? []).join(', ')}
                              placeholder="currency, pii"
                              onChange={(event) =>
                                onChange(index, {
                                  tags: event.target.value
                                    .split(',')
                                    .map((tag) => tag.trim())
                                    .filter(Boolean),
                                })
                              }
                              spellCheck={false}
                            />
                          </Field>

                          {/* The kind is edited in the row above; this is the fact it came from —
                              the engine's own word, which a calculated column has none of. */}
                          <Field label={t('datasets.nativeType')}>
                            <span className="cell-static mono">
                              {column.derived ? '—' : column.nativeType}
                            </span>
                          </Field>

                          {/* A map's keys are a permission of their own: looking up one value
                              does not let a reader learn what the keys are called. Offered only
                              where there are keys to list. */}
                          {column.dataType.startsWith('map<') ? (
                            <div className="span-2">
                              <Field
                                label={t('datasets.allowMapKeys')}
                                hint={t('datasets.allowMapKeysHint')}
                              >
                                <label className="cell-row">
                                  <input
                                    type="checkbox"
                                    className="flag-box"
                                    checked={Boolean(column.allowMapKeys)}
                                    onChange={(event) =>
                                      onChange(index, { allowMapKeys: event.target.checked })
                                    }
                                  />
                                  <span className="cell-static">
                                    {t('datasets.allowMapKeysLabel')}
                                  </span>
                                </label>
                              </Field>
                            </div>
                          ) : null}

                          {/* Which language the name and the description below are written in.
                              Below the tags and the type because those read the same in every
                              language; everything under this line does not. */}
                          <ContentLanguageTabs
                            value={contentLocale}
                            defaultLocale={defaultLocale}
                            onChange={onContentLocale}
                            written={(language) =>
                              Boolean(
                                column.labels?.[language]?.trim() ||
                                  column.description?.[language]?.trim(),
                              )
                            }
                          />

                          {/* What a reader sees over the column. Empty means "print the name
                              above", which is why the placeholder is that name, not an example. */}
                          <Field
                            label={t('datasets.displayName')}
                            htmlFor={`label-${contentLocale}-${index}`}
                          >
                            <Input
                              id={`label-${contentLocale}-${index}`}
                              value={column.labels?.[contentLocale] ?? ''}
                              placeholder={column.name}
                              onChange={(event) =>
                                onChange(index, {
                                  labels: {
                                    ...column.labels,
                                    [contentLocale]: event.target.value,
                                  },
                                })
                              }
                              spellCheck={false}
                            />
                          </Field>

                          <div className="span-2">
                            <Field
                              label={t('datasets.columnDescription')}
                              htmlFor={`description-${contentLocale}-${index}`}
                            >
                              <textarea
                                id={`description-${contentLocale}-${index}`}
                                className="text-area"
                                rows={2}
                                value={column.description?.[contentLocale] ?? ''}
                                onChange={(event) =>
                                  onChange(index, {
                                    description: {
                                      ...column.description,
                                      [contentLocale]: event.target.value,
                                    },
                                  })
                                }
                                spellCheck={false}
                              />
                            </Field>
                          </div>

                          {column.temporal && !impliedTime ? (
                            <>
                              {/* Three fields on one line, not one per half-row: the two that hold
                                  a few characters get a quarter each, the layout gets the rest. */}
                              <div className="time-fields">
                                <Field
                                  label={t('datasets.timeEncoding')}
                                  htmlFor={`kind-${index}`}
                                >
                                  <Select
                                    id={`kind-${index}`}
                                    value={String(column.format?.kind ?? 'layout')}
                                    onChange={(event) =>
                                      onChange(index, {
                                        format: { ...column.format, kind: event.target.value },
                                      })
                                    }
                                  >
                                    <option value="layout">{t('datasets.timeKindLayout')}</option>
                                    <option value="epoch">{t('datasets.timeKindEpoch')}</option>
                                  </Select>
                                </Field>

                                <Field label={t('datasets.timeZone')} htmlFor={`tz-${index}`}>
                                  <span className="input-affix">
                                    <span className="affix">UTC</span>
                                    <input
                                      id={`tz-${index}`}
                                      className="offset-part"
                                      value={hoursOf(column.format?.tz)}
                                      placeholder="+08"
                                      onChange={(event) =>
                                        setOffset(
                                          index,
                                          event.target.value,
                                          minutesOf(column.format?.tz),
                                          column.format,
                                          onChange,
                                        )
                                      }
                                      spellCheck={false}
                                    />
                                    <span className="affix">:</span>
                                    <input
                                      className="offset-part offset-part-minutes"
                                      value={minutesOf(column.format?.tz)}
                                      placeholder="00"
                                      inputMode="numeric"
                                      onChange={(event) =>
                                        setOffset(
                                          index,
                                          hoursOf(column.format?.tz),
                                          event.target.value,
                                          column.format,
                                          onChange,
                                        )
                                      }
                                      spellCheck={false}
                                    />
                                  </span>
                                </Field>

                                {column.format?.kind === 'epoch' ? (
                                  <Field
                                    label={t('datasets.timeEpochUnit')}
                                    htmlFor={`unit-${index}`}
                                  >
                                    <Select
                                      id={`unit-${index}`}
                                      value={String(column.format?.unit ?? 's')}
                                      onChange={(event) =>
                                        onChange(index, {
                                          format: { ...column.format, unit: event.target.value },
                                        })
                                      }
                                    >
                                      {['s', 'ms', 'us', 'ns'].map((unit) => (
                                        <option key={unit} value={unit}>
                                          {unit}
                                        </option>
                                      ))}
                                    </Select>
                                  </Field>
                                ) : (
                                  <Field
                                    label={t('datasets.timeLayout')}
                                    htmlFor={`layout-${index}`}
                                    error={timeIssue ? t(timeIssue) : undefined}
                                  >
                                    <Input
                                      id={`layout-${index}`}
                                      className="mono"
                                      value={String(column.format?.layout ?? '')}
                                      placeholder="2006-01-02 15:04:05"
                                      onChange={(event) =>
                                        onChange(index, {
                                          format: { ...column.format, layout: event.target.value },
                                        })
                                      }
                                      spellCheck={false}
                                    />
                                  </Field>
                                )}
                              </div>

                              {String(column.format?.layout ?? '') &&
                              column.format?.kind !== 'epoch' &&
                              !inTimeOrder(String(column.format?.layout)) ? (
                                <p className="form-warning">{t('datasets.timeOrderWarning')}</p>
                              ) : null}

                            </>
                          ) : null}

                          {/* Last, and only on a calculated column: a source column is the table's
                              own, and an expression on it would be a different column wearing its
                              name. Kept at the end so the fields above sit in the same place on
                              every kind of row. */}
                          {column.derived ? (
                            <div className="span-2">
                              <Field
                                label={t('datasets.columnExpression')}
                                htmlFor={`expression-${index}`}
                              >
                                <Input
                                  id={`expression-${index}`}
                                  className="mono"
                                  value={column.expression}
                                  placeholder="amount * fx_rate"
                                  onChange={(event) =>
                                    onChange(index, { expression: event.target.value })
                                  }
                                  spellCheck={false}
                                />
                              </Field>
                            </div>
                          ) : null}
                        </div>
                      </td>
                    </tr>
                  ) : null,
                ]
              })}

              <tr>
                <td colSpan={FLAGS.length + 3} className="table-add-cell">
                  <button type="button" className="table-add" onClick={onAdd}>
                    <PlusIcon size={13} />
                    {t('datasets.addCalculated')}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </>
  )
}
