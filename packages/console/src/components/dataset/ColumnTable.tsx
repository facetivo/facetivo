import { useState } from 'react'
import { ChevronRightIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { Button, Field, IconButton, Input, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n'
import type { Locale } from '@console/i18n/locales'
import type { DatasetColumn } from '@console/types'
import { ContentLanguageTabs } from './ContentLanguageTabs'
import { ZonePicker } from './ZonePicker'
import { nameProblem, timeProblem } from '../../lib/validation'

// Source types come from discovery; schema comes from discovery or import, not the calculated-column picker.
const DATA_TYPES = [
  { value: 'text', label: 'datasets.typeText' },
  { value: 'number', label: 'datasets.typeNumber' },
  { value: 'boolean', label: 'datasets.typeBoolean' },
  { value: 'date', label: 'datasets.typeDate' },
  { value: 'time', label: 'datasets.typeTime' },
  { value: 'datetime', label: 'datasets.typeDatetime' },
  { value: 'instant', label: 'datasets.typeInstant' },
  { value: 'struct', label: 'datasets.typeStruct' },
  { value: 'array', label: 'datasets.typeArray' },
  { value: 'map', label: 'datasets.typeMap' },
  { value: 'json', label: 'datasets.typeJson' },
  { value: 'bitmap', label: 'datasets.typeBitmap' },
  { value: 'hll', label: 'datasets.typeHll' },
  { value: 'percentile', label: 'datasets.typePercentile' },
  { value: 'other', label: 'datasets.typeOther' },
] as const

// Preserve legacy map<...> classifications; new schemas use map with key/value nodes.
const typeLabel = (dataType: string): MessageKey =>
  DATA_TYPES.find((one) => one.value === dataType)?.label ?? 'datasets.typeOther'

// A map is printed as the shape it is, `map<text,number>`: "Map" alone says nothing about what a
// lookup returns, and that is what decides whether the column may be summed or shown.
const isMap = (dataType: string) => dataType === 'map' || dataType.startsWith('map<')

// The three aggregate states: their flags are decided by the kind, not by the form.
const STATE_TYPES = new Set(['bitmap', 'hll', 'percentile'])

const FLAGS = [
  { key: 'temporal', label: 'datasets.flagTemporal' },
  { key: 'filterable', label: 'datasets.flagFilterable' },
  { key: 'dimension', label: 'datasets.flagDimension' },
  { key: 'aggregatable', label: 'datasets.flagAggregatable' },
] as const

// The kind answers "is this a time" when it can. The flag is only a question for the kinds that do
// not carry it — a text of '2026-10-21' or a number of 20261021.
const isMomentType = (dataType: string) =>
  dataType === 'date' || dataType === 'time' || dataType === 'datetime' || dataType === 'instant'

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

// A reading is written by one clock, and a clock is named: `Asia/Shanghai`, `UTC`. An offset is not
// a name — the engines take one as POSIX and shift the sign — so the field asks for the name.
type Row = DatasetColumn & { derived?: boolean }
type Step = number | 'element' | 'key' | 'value'
type TreeRow = {
  column: Row
  index: number
  steps: Step[]
  path: string
  role?: Exclude<Step, number>
  schema: boolean
}
const ROLE_LABELS = {
  element: 'datasets.schemaElement', key: 'datasets.schemaKey', value: 'datasets.schemaValue',
} as const

const hasSchema = (column: DatasetColumn) => column.dataType === 'struct' || column.dataType === 'map' ||
  column.fields !== undefined || Boolean(column.element || column.key || column.value)

const sourcePath = (name: string, parent = '') => /^[A-Za-z_][A-Za-z0-9_]*$/.test(name)
  ? parent ? `${parent}.${name}` : name
  : `${parent}[${JSON.stringify(name)}]`

function treeRows(columns: Row[]): TreeRow[] {
  const rows: TreeRow[] = []
  const visit = (column: Row, index: number, steps: Step[], path: string, schema: boolean, role?: TreeRow['role']) => {
    rows.push({ column: steps.length ? { ...column, derived: false } : column, index, steps, path, role, schema })
    column.fields?.forEach((field, at) => visit(field, index, [...steps, at], sourcePath(field.name, path), true))
    for (const childRole of ['element', 'key', 'value'] as const) {
      const child = column[childRole]
      if (child) visit(child, index, [...steps, childRole], `${path}${childRole === 'element' ? '[]' : `{${childRole}}`}`, true, childRole)
    }
  }
  columns.forEach((column, index) => visit(column, index, [], sourcePath(column.name), hasSchema(column)))
  return rows
}

// Paths locate tree nodes, not SQL names or aliases; callbacks keep the top-level index and patch.
function patchNode(column: DatasetColumn, steps: Step[], patch: Partial<DatasetColumn>): DatasetColumn {
  if (!steps.length) return { ...column, ...patch }
  const [step, ...rest] = steps
  if (typeof step === 'number') {
    return { ...column, fields: column.fields!.map((field, at) => at === step ? patchNode(field, rest, patch) : field) }
  }
  return { ...column, [step]: patchNode(column[step]!, rest, patch) }
}

/**
 * A dataset's columns.
 *
 * Rows summarize names, types and five flags; details show expressions, labels and formats.
 * Join permission remains independent of temporal flags.
 */
export function ColumnTable({
  columns,
  disabled = false,
  expanded,
  reading,
  canReadSource,
  hint,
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
  disabled?: boolean
  expanded: number | null
  reading: boolean
  canReadSource: boolean
  /** What to say when there are no columns yet; the source's own sentence is only true of a source. */
  hint?: string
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
  const [nestedExpanded, setNestedExpanded] = useState<string | null>(null)
  const rows = treeRows(columns)

  return (
    <>
      <div className="dataset-toolbar">
        <span className="muted">{columns.length === 0 ? hint ?? t('datasets.readHint') : null}</span>
        <span className="dataset-toolbar-actions">
          {/* Nothing to read from: a hint of its own means the columns come from somewhere else. */}
          {hint === undefined ? (
            <Button
              variant="ghost"
              size="sm"
              loading={reading}
              disabled={disabled || !canReadSource}
              onClick={onRead}
            >
              {reading ? t('datasets.readingColumns') : t('datasets.readColumns')}
            </Button>
          ) : null}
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
              {rows.map(({ column, index, steps, path, role, schema }) => {
                const rowId = [index, ...steps].join('-')
                const openRow = expanded === index && (steps.length
                  ? nestedExpanded === rowId
                  : !rows.some((row) => row.steps.length && [row.index, ...row.steps].join('-') === nestedExpanded && row.index === index))
                const change = (patch: Partial<DatasetColumn>) =>
                  onChange(index, steps.length ? patchNode(columns[index], steps, patch) : patch)
                const rowName = role ? t(ROLE_LABELS[role]) : column.name
                const unknownShape = (column.dataType === 'struct' && !column.fields?.length) ||
                  (column.dataType === 'array' && !column.element) ||
                  (isMap(column.dataType) && (!column.key || !column.value))
                // A container is never shown or aggregated itself; its children carry those
                // declarations, so a box here would offer something the compiler refuses. A
                // legacy `map<…>` has no children to move them to and keeps its own locked boxes.
                const containerFlags = !role && (column.dataType === 'struct' || column.dataType === 'array' ||
                  (column.dataType === 'map' && Boolean(column.key || column.value)))
                const containerHint = column.dataType === 'struct'
                  ? t('datasets.schemaFlagsOnFields')
                  : column.dataType === 'array'
                    ? t('datasets.schemaFlagsOnElement')
                    : t('datasets.schemaFlagsOnValue')
                const impliedTime = isMomentType(column.dataType)
                const timeIssue = timeProblem(column)
                const nameIssue = column.derived && column.name.trim()
                  ? nameProblem(column.name, columns.some(
                      (other) => other !== column && other.name.trim().toLowerCase() === column.name.trim().toLowerCase(),
                    ))
                  : ''
                return [
                  <tr key={rowId} data-open={openRow} data-column-path={path} data-schema-role={role}>
                    <td>
                      <div className="cell-row" style={steps.length ? { paddingInlineStart: steps.length * 16 } : undefined}>
                        <button
                          type="button"
                          className="row-expand"
                          aria-expanded={openRow}
                          aria-label={t('datasets.columnProperties')}
                          onClick={() => {
                            setNestedExpanded(steps.length && !openRow ? rowId : null)
                            onExpand(openRow ? null : index)
                          }}
                        >
                          <ChevronRightIcon size={13} />
                        </button>
                        {column.derived ? (
                          <input
                            disabled={disabled}
                            className={`cell-input${nameIssue ? ' cell-input-invalid' : ''}`}
                            autoFocus={!column.name && index === columns.length - 1}
                            value={column.name}
                            placeholder="column"
                            title={nameIssue ? t(nameIssue) : undefined}
                            onChange={(event) => change({ name: event.target.value })}
                            spellCheck={false}
                          />
                        ) : (
                          <span className="cell-static" title={path}>
                            {role ? <span className="schema-role">{rowName}</span> : rowName}
                            {role && column.name ? ` ${column.name}` : null}
                          </span>
                        )}
                      </div>
                    </td>
                    <td>
                      <div className="cell-row">
                        {/* What may be done with the column, not how it is stored. A calculated
                            column picks its kind here; a source column's is the engine's answer. */}
                        {column.derived ? (
                          <select disabled={disabled}
                            className="cell-select"
                            value={column.dataType}
                            aria-label={t('datasets.dataType')}
                            onChange={(event) => change({ dataType: event.target.value })}
                          >
                            {DATA_TYPES.filter((one) => one.value === column.dataType || (one.value !== 'struct' && one.value !== 'map')).map((one) => (
                              <option key={one.value} value={one.value}>
                                {t(one.label)}
                              </option>
                            ))}
                          </select>
                        ) : column.dataType.startsWith('map<') ? (
                          <span className="cell-static mono" title={column.dataType}>
                            {column.dataType}
                          </span>
                        ) : (
                          <span className="cell-static">{t(typeLabel(column.dataType))}</span>
                        )}
                      </div>
                    </td>
                    {containerFlags ? (
                      <td colSpan={FLAGS.length} className="col-flag">
                        <span className="schema-role">{containerHint}</span>
                      </td>
                    ) : FLAGS.map((flag) => {
                      const isTime = flag.key === 'temporal'
                      // A dimension brings comparison with it: the save path sets it, so the box
                      // says so rather than coming back ticked after an unticked one was sent.
                      const impliedByDimension = !schema && column.dimension && flag.key === 'filterable'
                      const impliedByTime = !schema && !isTime && column.temporal
                      const implied = impliedByTime || impliedByDimension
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
                      const mapKind = !schema && column.dataType.startsWith('map<')
                      // A map key declares its type and nothing else, so its usage is not a choice.
                      const locked = role === 'key' || stateRefused ||
                        (!schema && (mapKind || (isTime ? impliedTime : implied)))
                      const hint = role === 'key'
                        ? t('datasets.schemaKeyFlags')
                        : schema
                          ? undefined
                          : mapKind
                            ? t('datasets.mapFlagLocked')
                            : stateRefused
                              ? t('datasets.stateFlagLocked')
                              : isTime && impliedTime
                                ? t('datasets.temporalByType')
                                : impliedByTime
                                  ? t('datasets.temporalImplies')
                                  : undefined
                      const on = schema ? Boolean(column[flag.key]) : stateRefused
                        ? false
                        : mapKind
                          ? Boolean(column[flag.key])
                          : isTime
                            ? column.temporal || impliedTime
                            : Boolean(column[flag.key]) || implied
                      return (
                        <td key={flag.key} className="col-flag">
                          <input
                            type="checkbox"
                            className="flag-box"
                            checked={on}
                            disabled={disabled || locked}
                            aria-label={t(flag.label)}
                            title={hint}
                            onChange={() =>
                              change(
                                schema
                                  ? { [flag.key]: !column[flag.key] }
                                  : isTime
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
                      {!steps.length ? (
                        <IconButton
                          label={t('datasets.remove')}
                          onClick={() => onRemove(index)}
                          disabled={disabled}
                        >
                          <TrashIcon size={13} />
                        </IconButton>
                      ) : null}
                    </td>
                  </tr>,

                  openRow ? (
                    <tr key={`detail-${rowId}`} className="row-detail" data-column-detail={path}>
                      <td colSpan={FLAGS.length + 3}>
                        <div className="row-detail-grid">
                          {schema || steps.length ? (
                            <div className="span-2">
                              <Field label={t('datasets.schemaPath')}>
                                <span className="schema-path mono">{path}</span>
                              </Field>
                            </div>
                          ) : null}
                          {unknownShape ? <p className="muted">{t('datasets.schemaUnknown')}</p> : null}
                          {/* A container is read by its name and its description; tags and the
                              engine's own word describe what it holds, which its fields say one by
                              one. Offering them here asks for the same thing twice. */}
                          {role !== 'key' && !containerFlags ? <Field label={t('datasets.tags')} htmlFor={`tags-${rowId}`}>
                            <Input disabled={disabled}
                              id={`tags-${rowId}`}
                              value={(column.tags ?? []).join(', ')}
                              placeholder="currency, pii"
                              onChange={(event) =>
                                change({
                                  tags: event.target.value
                                    .split(',')
                                    .map((tag) => tag.trim())
                                    .filter(Boolean),
                                })
                              }
                              spellCheck={false}
                            />
                          </Field> : null}

                          {/* The kind is edited in the row above; this is the fact it came from —
                              the engine's own word, which a calculated column has none of. */}
                          {containerFlags ? null : (
                            <Field label={t('datasets.nativeType')}>
                              <span className="cell-static mono">
                                {column.derived ? '—' : column.nativeType}
                              </span>
                            </Field>
                          )}

                          {role !== 'key' ? <>
                          {/* A map's keys are a permission of their own: looking up one value
                              does not let a reader learn what the keys are called. Offered only
                              where there are keys to list. */}
                          {isMap(column.dataType) ? (
                            <div className="span-2">
                              <Field
                                label={t('datasets.allowMapKeys')}
                                hint={t('datasets.allowMapKeysHint')}
                              >
                                <label className="cell-row">
                                  <input
                                    type="checkbox"
                                    className="flag-box"
                                    disabled={disabled}
                                    checked={Boolean(column.allowMapKeys)}
                                    onChange={(event) =>
                                      change({ allowMapKeys: event.target.checked })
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
                            htmlFor={`label-${contentLocale}-${rowId}`}
                          >
                            <Input disabled={disabled}
                              id={`label-${contentLocale}-${rowId}`}
                              value={column.labels?.[contentLocale] ?? ''}
                              placeholder={rowName}
                              onChange={(event) =>
                                change({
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
                              htmlFor={`description-${contentLocale}-${rowId}`}
                            >
                              <textarea disabled={disabled}
                                id={`description-${contentLocale}-${rowId}`}
                                className="text-area"
                                rows={2}
                                value={column.description?.[contentLocale] ?? ''}
                                onChange={(event) =>
                                  change({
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
                              {/* Two fields on one line, not one per half-row: the encoding holds a
                                  few characters, the layout takes the rest. */}
                              <div className="time-fields">
                                <Field
                                  label={t('datasets.timeEncoding')}
                                  htmlFor={`kind-${rowId}`}
                                >
                                  <Select disabled={disabled}
                                    id={`kind-${rowId}`}
                                    value={String(column.format?.kind ?? 'layout')}
                                    onChange={(event) =>
                                      change({
                                        format: { ...column.format, kind: event.target.value },
                                      })
                                    }
                                  >
                                    <option value="layout">{t('datasets.timeKindLayout')}</option>
                                    <option value="epoch">{t('datasets.timeKindEpoch')}</option>
                                  </Select>
                                </Field>

                                {column.format?.kind === 'epoch' ? (
                                  <Field
                                    label={t('datasets.timeEpochUnit')}
                                    htmlFor={`unit-${rowId}`}
                                  >
                                    <Select disabled={disabled}
                                      id={`unit-${rowId}`}
                                      value={String(column.format?.unit ?? 's')}
                                      onChange={(event) =>
                                        change({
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
                                    htmlFor={`layout-${rowId}`}
                                    error={timeIssue ? t(timeIssue) : undefined}
                                  >
                                    <Input disabled={disabled}
                                      id={`layout-${rowId}`}
                                      className="mono"
                                      value={String(column.format?.layout ?? '')}
                                      placeholder="2006-01-02 15:04:05"
                                      onChange={(event) =>
                                        change({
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
                                htmlFor={`expression-${rowId}`}
                              >
                                <Input disabled={disabled}
                                  id={`expression-${rowId}`}
                                  className="mono"
                                  value={column.expression}
                                  placeholder="amount * fx_rate"
                                  onChange={(event) =>
                                    change({ expression: event.target.value })
                                  }
                                  spellCheck={false}
                                />
                              </Field>
                            </div>
                          ) : null}

                          {/* A reading is the one moment that is not self-contained: the value says
                              nothing about which clock wrote it, so this is where somebody says.
                              An instant carries its own zone and a day or a time of day has no
                              clock to place, so neither is offered the field. */}
                          {column.dataType === 'datetime' ? (
                            <Field label={t('datasets.timeZone')} htmlFor={`tz-${rowId}`}>
                              {disabled ? (
                                <Input id={`tz-${rowId}`} className="mono" value={String(column.format?.tz ?? '')} disabled />
                              ) : (
                                <ZonePicker
                                  id={`tz-${rowId}`}
                                  value={String(column.format?.tz ?? '')}
                                  invalid={Boolean(timeIssue)}
                                  onChange={(zone) => change({ format: { ...column.format, tz: zone } })}
                                />
                              )}
                            </Field>
                          ) : null}
                          </> : null}
                        </div>
                      </td>
                    </tr>
                  ) : null,
                ]
              })}

              <tr>
                <td colSpan={FLAGS.length + 3} className="table-add-cell">
                  <button type="button" className="table-add" onClick={onAdd} disabled={disabled}>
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
