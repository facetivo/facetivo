import { useId, useState } from 'react'
import { PlusIcon, TrashIcon } from '@console/components/icons'
import { Button, Drawer, Field, IconButton, Input, Select } from '@console/components/ui'
import { useI18n } from '@console/i18n'
import type { Locale } from '@console/i18n/locales'
import type { DatasetColumn } from '@console/types'
import { ContentLanguageTabs } from './ContentLanguageTabs'
import { epochUnits, childFieldPath, fieldPath, fieldType, fieldRoleLabels, fieldTypeLabels, fieldUsageLabels, formatExtras, schemaChildren, timeEncoding, timeFormat } from '../fields/fieldMetadata'
import { FieldTreeName, fieldNodeMatches, fieldTypeLabel } from '../fields/DatasetFieldTree'
import { ZonePicker } from './ZonePicker'
import { nameProblem, timeProblem } from '../../../lib/validation'
import './column-table.css'

// Source types come from discovery; schema comes from discovery or import, not the calculated-column picker.
const DATA_TYPES = Object.entries(fieldTypeLabels).map(([value, label]) => ({ value, label }))

// A map is printed as the shape it is, `map<text,number>`: "Map" alone says nothing about what a
// lookup returns, and that is what decides whether the column may be summed or shown.
const isMap = (dataType: string) => dataType === 'map' || dataType.startsWith('map<')

// The three aggregate states: their flags are decided by the kind, not by the form.
const STATE_TYPES = new Set(['bitmap', 'hll', 'percentile'])

const FLAGS = [
  { key: 'temporal', label: fieldUsageLabels.temporal, short: 'datasets.flagTemporalShort' },
  { key: 'filterable', label: fieldUsageLabels.filterable, short: 'datasets.flagFilterableShort' },
  { key: 'dimension', label: fieldUsageLabels.dimension, short: 'datasets.flagDimensionShort' },
  { key: 'aggregatable', label: fieldUsageLabels.aggregatable, short: 'datasets.flagAggregatableShort' },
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
  id: string
  parent?: string
  steps: Step[]
  path: string
  role?: Exclude<Step, number>
  schema: boolean
}
const hasSchema = (column: DatasetColumn) => column.dataType === 'struct' || column.dataType === 'map' ||
  column.fields !== undefined || Boolean(column.element || column.key || column.value)

const missingSchema = (column: DatasetColumn) => (column.dataType === 'struct' && !column.fields?.length) ||
  (column.dataType === 'array' && !column.element) ||
  (column.dataType === 'map' && (!column.key || !column.value))

function treeRows(columns: Row[]): TreeRow[] {
  const rows: TreeRow[] = []
  const visit = (column: Row, index: number, steps: Step[], path: string, parent?: string, role?: TreeRow['role']) => {
    const id = [index, ...steps].join('-')
    rows.push({ column, index, id, parent, steps, path, role, schema: Boolean(parent) || hasSchema(column) })
    schemaChildren(column).forEach(child => visit(child.column, index, [...steps, child.step], childFieldPath(path, child.column, child.role), id, child.role))
  }
  columns.forEach((column, index) => visit(column, index, [], fieldPath('', column.name)))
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

function ColumnTags({ tags, id, disabled, onChange }: {
  tags: DatasetColumn['tags']; id: string; disabled: boolean; onChange: (tags: string[]) => void
}) {
  const { t } = useI18n()
  const saved = (tags ?? []).join(', ')
  const [draft, setDraft] = useState({ text: saved, normalized: saved })
  return <Field label={t('datasets.tags')} htmlFor={id}>
    <Input disabled={disabled} id={id} value={draft.normalized === saved ? draft.text : saved} spellCheck={false}
      onChange={(event) => {
        const text = event.target.value
        const next = text.split(',').map((tag) => tag.trim()).filter(Boolean)
        setDraft({ text, normalized: next.join(', ') })
        onChange(next)
      }} />
  </Field>
}

type ColumnTableProps = {
  columns: Row[]
  disabled?: boolean
  reading: boolean
  canReadSource: boolean
  hint?: string
  contentLocale: Locale
  defaultLocale: Locale
  onChange: (index: number, patch: Partial<DatasetColumn>) => void
  onContentLocale: (next: Locale) => void
  onRead: () => void
  onAdd: () => void
  onRemove: (index: number) => void
}

export function ColumnTable({
  columns, disabled = false, reading, canReadSource, hint, contentLocale, defaultLocale,
  onChange, onContentLocale, onRead, onAdd, onRemove,
}: ColumnTableProps) {
  const { t, locale } = useI18n()
  const [selection, setSelection] = useState<{ id: string; focus: boolean } | null>(null)
  const [openBranches, setOpenBranches] = useState<Set<string>>(() => new Set())
  const [search, setSearch] = useState('')
  const [searchBranches, setSearchBranches] = useState<Record<string, boolean>>({})
  const rows = treeRows(columns)
  const term = search.trim().toLocaleLowerCase(locale)
  const matches = new Set<string>()
  const matchingChildren = new Set<string>()
  for (let index = rows.length - 1; index >= 0; index--) {
    const row = rows[index]
    if (matches.has(row.id) || fieldNodeMatches(row, term, defaultLocale, locale, t)) {
      matches.add(row.id)
      if (row.parent) {
        matches.add(row.parent)
        matchingChildren.add(row.parent)
      }
    }
  }
  const isExpanded = (id: string) => term ? searchBranches[id] ?? matchingChildren.has(id) : openBranches.has(id)
  const visible = new Set<string>()
  const displayedRows = rows.filter(row => {
    if (!matches.has(row.id) || row.parent && (!visible.has(row.parent) || !isExpanded(row.parent))) return false
    visible.add(row.id)
    return true
  })
  const selected = rows.find((row) => row.id === selection?.id)

  function selectField(id: string) {
    setSelection({ id, focus: false })
  }

  function toggleBranch(id: string) {
    if (term) {
      setSearchBranches(previous => ({ ...previous, [id]: !isExpanded(id) }))
      return
    }
    setOpenBranches((old) => {
      const next = new Set(old)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  function changeField(row: TreeRow, patch: Partial<DatasetColumn>) {
    onChange(row.index, row.steps.length ? patchNode(columns[row.index], row.steps, patch) : patch)
  }

  function removeColumn(index: number) {
    const shift = (id: string) => {
      const [root, ...field] = id.split('-')
      const at = Number(root)
      return at > index ? [at - 1, ...field].join('-') : id
    }
    const isRemoved = (id: string) => id === String(index) || id.startsWith(index + '-')
    setSelection((old) => old && !isRemoved(old.id) ? { ...old, id: shift(old.id) } : null)
    setOpenBranches((old) => new Set([...old].filter((id) => !isRemoved(id)).map(shift)))
    setSearchBranches({})
    onRemove(index)
  }

  return <>
      <div className="dataset-toolbar">
        {columns.length ? <Input className="column-search" aria-label={t('datasets.content.searchFields')}
          placeholder={t('datasets.content.searchFields')} value={search} onChange={event => {
            setSearch(event.target.value)
            setSearchBranches({})
          }} /> : <span className="muted">{hint ?? t('datasets.readHint')}</span>}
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

      <div className="column-browser">
        <table className="table column-tree-table">
          <thead><tr>
            <th scope="col">{t('datasets.name')}</th>
            <th scope="col">{t('datasets.columnType')}</th>
            {FLAGS.map((flag) => <th key={flag.key} scope="col" className="column-tree-flag"
              aria-label={t(flag.label)} title={t(flag.label)}>
              <span className="column-flag-full">{t(flag.label)}</span>
              <span className="column-flag-short" aria-hidden="true">{t(flag.short)}</span>
            </th>)}
            <th scope="col" aria-label={t('common.actions')} />
          </tr></thead>
          <tbody>
            {term && !displayedRows.length ? <tr><td colSpan={7}>{t('common.nothingMatches')}</td></tr> : null}
            {displayedRows.map((row) => {
              const { id, column, path, role, steps } = row
              const rowName = role ? t(fieldRoleLabels[role]) : column.name || t('datasets.addCalculated')
              const type = fieldType(column)
              const active = selected?.id === id
              return <tr key={id} data-selected={active || undefined} data-column-path={path} data-schema-role={role}>
                <td>
                  <FieldTreeName name={rowName} title={rowName} depth={steps.length}
                    branch={matchingChildren.has(id)} expanded={isExpanded(id)}
                    onToggle={() => toggleBranch(id)} onSelect={() => selectField(id)}
                    selected={active} detailsLabel={t('datasets.openColumnProperties', { name: rowName })} />
                </td>
                <td><span className="column-tree-type" title={type}>{fieldTypeLabel(column, t)}</span></td>
                <ColumnFlags row={row} disabled={disabled} change={(patch) => changeField(row, patch)}
                  openProperties={() => selectField(id)} />
                <td>{!steps.length ? <IconButton type="button" label={t('datasets.remove')}
                  onClick={() => removeColumn(row.index)} disabled={disabled}>
                  <TrashIcon size={13} />
                </IconButton> : null}</td>
              </tr>
            })}
          </tbody>
        </table>
        <button type="button" className="table-add" disabled={disabled} onClick={() => {
          setSearch('')
          setSelection({ id: String(columns.length), focus: true })
          onAdd()
        }}>
          <PlusIcon size={13} />{t('datasets.addCalculated')}
        </button>
      </div>
      {selected ? <ColumnProperties key={selected.id} row={selected} columns={columns} disabled={disabled}
        contentLocale={contentLocale} defaultLocale={defaultLocale} onContentLocale={onContentLocale}
        focusName={Boolean(selection?.focus)} onClose={() => setSelection(null)}
        change={(patch) => changeField(selected, patch)} /> : null}
    </>
}

function ColumnFlags({ row, disabled, change, openProperties }: {
  row: TreeRow
  disabled: boolean
  change: (patch: Partial<DatasetColumn>) => void
  openProperties: () => void
}) {
  const { t } = useI18n()
  const { column, role, schema } = row
  const unknownShape = missingSchema(column)
  const container = column.dataType === 'struct' || column.dataType === 'array' || column.dataType === 'map'
  const impliedTime = isMomentType(column.dataType)
  const state = STATE_TYPES.has(column.dataType)
  const legacyMap = !schema && column.dataType.startsWith('map<')
  return FLAGS.map((flag) => {
    const isTime = flag.key === 'temporal'
    const unavailable = role === 'key' || unknownShape || (state && (flag.key !== 'filterable' || column.dataType !== 'bitmap')) ||
      (container && (!role || isTime || flag.key === 'aggregatable' ||
        (flag.key === 'dimension' && column.dataType !== 'array')))
    const implied = !schema && !legacyMap && (isTime ? impliedTime
      : column.temporal || (flag.key === 'filterable' && column.dimension))
    return <td key={flag.key} className="column-tree-flag">
      {unavailable ? null : <input type="checkbox" className="flag-box"
        aria-label={t(flag.label)} checked={Boolean(column[flag.key]) || implied}
        disabled={disabled || legacyMap || implied}
        onChange={() => {
          if (!isTime) {
            change({ [flag.key]: !column[flag.key] })
            return
          }
          const temporal = !column.temporal
          const format = temporal && !impliedTime
            ? timeFormat(column, timeEncoding(column))
            : column.format
          change(!schema && temporal
            ? { temporal, format, filterable: true, dimension: true, aggregatable: true }
            : { temporal, format })
          if (temporal && timeProblem({ ...column, temporal, format })) openProperties()
        }} />}
    </td>
  })
}

function ColumnProperties({ row, columns, disabled, contentLocale, defaultLocale, onContentLocale,
  focusName, onClose, change,
}: Pick<ColumnTableProps, 'columns' | 'contentLocale' | 'defaultLocale' | 'onContentLocale'> & {
  row: TreeRow
  disabled: boolean
  focusName: boolean
  onClose: () => void
  change: (patch: Partial<DatasetColumn>) => void
}) {
  const { t } = useI18n()
  const id = useId()
  const { column, role } = row
  const rowName = role ? t(fieldRoleLabels[role]) : column.name
  const type = fieldType(column)
  const unknownShape = missingSchema(column)
  const container = column.dataType === 'struct' || column.dataType === 'array' || column.dataType === 'map'
  const impliedTime = isMomentType(column.dataType)
  const timeKind = timeEncoding(column)
  const timeInput = column.temporal && !impliedTime && !container
  const timeIssue = timeProblem(column)
  const extraFormat = formatExtras(column.format ?? {})
  const nameIssue = column.derived && column.name.trim()
    ? nameProblem(column.name, columns.some((other) => other !== column &&
      other.name.trim().toLowerCase() === column.name.trim().toLowerCase()))
    : undefined
  return <Drawer open insideDialog onClose={onClose} title={rowName || t('datasets.addCalculated')}
    description={fieldTypeLabel(column, t)}>
    <div className="column-inspector-form">
      {column.derived ? <>
        <Field label={t('datasets.sqlFieldName')}>
          <Input value={column.name} disabled={disabled} data-autofocus={focusName || undefined} invalid={Boolean(nameIssue)}
            onChange={(event) => change({ name: event.target.value })} spellCheck={false} />
        </Field>
        <Field label={t('datasets.columnType')}>
          <Select value={column.dataType} disabled={disabled} onChange={(event) => {
            const dataType = event.target.value
            change(column.temporal && (dataType === 'number' || dataType === 'text')
              ? { dataType, format: timeFormat(column, dataType === 'number' ? 'epoch' : 'layout') }
              : { dataType })
          }}>
            {DATA_TYPES.filter((one) => one.value === column.dataType || (one.value !== 'struct' && one.value !== 'map')).map((one) => (
              <option key={one.value} value={one.value}>{t(one.label)}</option>
            ))}
          </Select>
        </Field>
      </> : (
        <Field label={t(row.steps.length ? 'datasets.schemaPath' : 'datasets.sqlFieldName')}>
          <code className="schema-path">{row.path}</code>
        </Field>
      )}
      {!column.derived && type.includes('<') ? <Field label={t('datasets.columnType')}><code className="schema-path">{type}</code></Field> : null}
      {column.nativeType ? (
        <Field label={t('datasets.nativeType')}>
          <code className="schema-path">{column.nativeType}</code>
        </Field>
      ) : null}
      {role === 'key' ? <p className="muted">{t('datasets.schemaKeyFlags')}</p> : null}
      {Object.keys(extraFormat).length ? <Field label={t('datasets.fieldFormat')}>
        <code className="schema-path">{JSON.stringify(extraFormat)}</code>
      </Field> : null}
      {unknownShape ? <p className="muted">{t('datasets.schemaUnknown')}</p> : null}
      {role !== 'key' ? <>
        {isMap(column.dataType) && !unknownShape ? (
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

        <ColumnTags tags={column.tags} disabled={disabled} id={`tags-${id}`}
          onChange={(tags) => change({ tags })} />

        {timeInput ? (
          <Field label={t('datasets.timeEncoding')} htmlFor={`time-kind-${id}`}>
            <Select disabled={disabled} id={`time-kind-${id}`} value={timeKind}
              onChange={(event) => change({ format: timeFormat(column, event.target.value === 'layout' ? 'layout' : 'epoch') })}>
              <option value="layout">{t('datasets.timeKindLayout')}</option>
              <option value="epoch">{t('datasets.timeKindEpoch')}</option>
            </Select>
          </Field>
        ) : null}

        {timeInput && timeKind === 'epoch' ? (
          <Field label={t('datasets.timeEpochUnit')} htmlFor={`unit-${id}`}
            error={timeIssue ? t(timeIssue) : undefined}>
            <Select disabled={disabled} id={`unit-${id}`} value={String(column.format?.unit ?? '')}
              onChange={(event) => change({ format: { ...timeFormat(column, 'epoch'), unit: event.target.value } })}>
              <option value="" disabled>—</option>
              {epochUnits.map((unit) => <option key={unit} value={unit}>{unit}</option>)}
            </Select>
          </Field>
        ) : null}

        {timeInput && timeKind === 'layout' ? (
          <Field label={t('datasets.timeLayout')} htmlFor={`layout-${id}`}
            error={timeIssue ? t(timeIssue) : undefined}>
            <Input disabled={disabled}
              id={`layout-${id}`}
              className="mono"
              value={String(column.format?.layout ?? '')}
              placeholder="2006-01-02 15:04:05"
              onChange={(event) => change({ format: { ...timeFormat(column, 'layout'), layout: event.target.value } })}
              spellCheck={false}
            />
          </Field>
        ) : null}
        {timeInput && timeKind === 'layout' && typeof column.format?.layout === 'string' &&
          column.format.layout && !inTimeOrder(column.format.layout) ? (
            <p className="form-warning">{t('datasets.timeOrderWarning')}</p>
          ) : null}

        {/* Last, and only on a calculated column: a source column is the table's
            own, and an expression on it would be a different column wearing its
            name. Kept at the end so the fields above sit in the same place on
            every kind of row. */}
        {column.derived ? (
          <div className="span-2">
            <Field
              label={t('datasets.columnExpression')}
              htmlFor={`expression-${id}`}
            >
              <Input disabled={disabled}
                id={`expression-${id}`}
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
        {(column.dataType === 'datetime' || timeInput && typeof column.format?.tz === 'string' && column.format.tz) ? (
          <Field label={t('datasets.timeZone')} htmlFor={`tz-${id}`}>
            {disabled ? (
              <Input id={`tz-${id}`} className="mono" value={String(column.format?.tz ?? '')} disabled />
            ) : (
              <ZonePicker
                id={`tz-${id}`}
                value={String(column.format?.tz ?? '')}
                invalid={Boolean(timeIssue)}
                onChange={(zone) => change({ format: { ...column.format, tz: zone } })}
              />
            )}
          </Field>
        ) : null}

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

        <Field
          label={t('datasets.displayName')}
          htmlFor={`label-${contentLocale}-${id}`}
        >
          <Input disabled={disabled}
            id={`label-${contentLocale}-${id}`}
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
            htmlFor={`description-${contentLocale}-${id}`}
          >
            <textarea disabled={disabled}
              id={`description-${contentLocale}-${id}`}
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
      </> : null}
    </div>
  </Drawer>
}
