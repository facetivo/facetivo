import { useId, useRef, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Field, Input, Menu, Select, Spinner } from '@console/components/ui'
import { LocalizedTextField, trimLocalizedValue } from '@console/components/LocalizedContent'
import { ChevronDownIcon, FunnelIcon, MoreIcon, RefreshIcon } from '@console/components/icons'
import { filterValueLabel } from '@console/components/dataset/fields/conditions'
import { fieldDisplayName } from '@console/components/dataset/fields/fieldMetadata'
import { useI18n, type MessageKey } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { DashboardFilter, DashboardPanel, DashboardSection, DatasetShape, FilterOp } from '@console/types'
import { momentInput } from '../../../chart-spec/model/field'
import { outputLabel } from '../../../chart-spec/model/text'
import { groupFilterOp, groupFilterValues, groupWeekStart, type FilterValues } from '../model/dashboard'
import { dayNames, matchingWeekRule, parseSpan, presets, units, weekdays, weekend } from '../model/calendar'
import { FilterPopover } from './FilterPopover'
import { DateDefault, DateFilter, validDateDefault } from './DateFilter'
import { DashboardFilterValues } from './DashboardFilterValues'
import { ConfigurationDrawer } from '../../../components/ConfigurationDrawer'

const OP_LABELS: Record<FilterOp, MessageKey> = {
  in: 'dashboards.opIn', not_in: 'dashboards.opNotIn', eq: 'dashboards.opEq', ne: 'dashboards.opNe',
  gt: 'dashboards.opGt', gte: 'dashboards.opGte', lt: 'dashboards.opLt', lte: 'dashboards.opLte',
  contains: 'dashboards.opContains', range: 'dashboards.opRange',
}
const OPERATORS: Record<DashboardFilter['kind'], FilterOp[]> = {
  date: ['range'], enum: ['in', 'not_in', 'eq'], text: ['contains', 'eq', 'ne'],
  number: ['eq', 'ne', 'gt', 'gte', 'lt', 'lte'],
}

const comparisonMark: Partial<Record<FilterOp, string>> = { gt: '>', gte: '≥', lt: '<', lte: '≤', eq: '=', ne: '≠' }

type Column = DatasetShape['columns'][number]
function compactDates(from: string, to: string) {
  if (!from || !to || from === to) return (from || to || '').replace('T', ' ')
  if (from.slice(0, 5) === to.slice(0, 5) && /^\d{4}-/.test(from)) {
    if (from.length === 10 && to.length === 10) return from.slice(5) + ' – ' + to.slice(5)
    if (from.slice(0, 10) === to.slice(0, 10)) return from.slice(5, 10) + ' ' + from.slice(11, 16) + '–' + to.slice(11, 16)
  }
  if (from.length <= 8 && to.length <= 8) return from + '–' + to
}

function kindsOf(column: Column): DashboardFilter['kind'][] {
  if (column.time || ['date', 'datetime', 'instant', 'time'].includes(column.type)) return ['date']
  if (column.type === 'number') return ['number']
  if (column.type === 'text') return column.show ? ['enum', 'text'] : ['text']
  if (column.type === 'boolean' && column.show) return ['enum']
  return []
}

export function GroupFilters({ section, panels, weekStarts, home, editing, collapsed, defaults, values, onValue, onReset, onChange, onEditingChange, children }: {
  section: DashboardSection
  panels: DashboardPanel[]
  weekStarts: ReadonlyMap<string, string>
  home: string
  editing: boolean
  collapsed: boolean
  defaults: FilterValues
  values: FilterValues
  onValue: (id: string, value: string[]) => void
  onReset: () => void
  onChange: (filters: DashboardFilter[]) => void
  onEditingChange: (open: boolean) => void
  children: (slots: { addFilter: ReactNode; filterBar: ReactNode }) => ReactNode
}) {
  const { t, locale, errorText } = useI18n()
  const filters = section.filters ?? []
  const conditions = section.definitionFilters ?? []
  const changed = (id: string) => JSON.stringify(values[id] ?? []) !== JSON.stringify(defaults[id] ?? [])
  const [selectedId, setSelectedId] = useState<string>()
  const selected = filters.find((item) => item.id === selectedId)
  const [rules, setRules] = useState<Record<string, { rule?: string; dates: string[] }>>({})
  const activeRule = (filter: DashboardFilter) => {
    const applied = rules[filter.id]
    const matches = (dates: string[]) => dates.every((date, i) => date === values[filter.id]?.[i])
    if (applied && applied.dates.length && matches(applied.dates)) {
      return matchingWeekRule(applied.rule, applied.dates, weekStarts.get(filter.id))
    }
    if (typeof filter.default !== 'string') return
    const dates = defaults[filter.id]?.slice(0, 2)
    return dates && matches(dates) ? matchingWeekRule(filter.default, dates, weekStarts.get(filter.id)) : undefined
  }
  const anchor = useRef<HTMLButtonElement | null>(null)
  const close = () => setSelectedId(undefined)
  const [editor, setEditor] = useState<{ id: string; original?: DashboardFilter; draft?: DashboardFilter } | null>(null)
  const popupId = useId()
  const openEditor = (next: typeof editor) => {
    setEditor(next)
    onEditingChange(next !== null)
  }
  const changeDefinition = (draft: DashboardFilter) => setEditor((current) => current && { ...current, draft })
  const adding = editor !== null && !editor.original
  const [input, setInput] = useState<string[]>([])
  const shapeQuery = useQuery({
    queryKey: ['dataset-shape', home, section.dataset, 'metadata'],
    queryFn: () => api.datasetShape(section.dataset, { group: home, expressions: true }),
    enabled: !collapsed && (adding || filters.length !== 0 || conditions.length !== 0),
    staleTime: 60_000,
  })
  const shape = shapeQuery.data?.dataset
  const columns = (shape?.columns ?? []).filter((column) => column.filter && kindsOf(column).length > 0)
  const firstColumn = columns.find((column) => !filters.some((filter) => filter.slot.field === column.name)) ?? columns[0]
  const firstKind = firstColumn && kindsOf(firstColumn)[0]
  const starter: DashboardFilter | null = adding && firstKind ? {
    id: editor.id, slot: { field: firstColumn.name }, kind: firstKind, op: OPERATORS[firstKind][0],
  } : null
  const baseline = editor?.original ?? starter
  const defined = editor?.draft ?? baseline
  const definitionDirty = defined !== baseline && JSON.stringify(defined) !== JSON.stringify(baseline)
  const label = (column: Column) => fieldDisplayName(column, shape?.defaultLocale ?? 'en', locale)
  const nameOf = (filter: DashboardFilter) => {
    const column = columns.find((one) => one.name === filter.slot.field)
    return outputLabel(filter.name, column?.labels, locale, shape?.defaultLocale, shape?.defaultLocale) ?? filter.slot.field
  }
  const operator = (filter: DashboardFilter, compact = false) => {
    const op = groupFilterOp(filter)
    if (op === 'range' || op === 'in') return ''
    if (op === 'not_in') return t('dashboards.exclude')
    return compact ? comparisonMark[op] ?? t(OP_LABELS[op]) : t(OP_LABELS[op])
  }
  const inputLabel = (filter: DashboardFilter) => [nameOf(filter), operator(filter)].filter(Boolean).join(' · ')
  const apply = (next: string[], rule?: string) => {
    if (!selected) return
    if (selected.kind === 'date') setRules((current) => ({ ...current, [selected.id]: { rule, dates: next.slice(0, 2) } }))
    onValue(selected.id, next)
    anchor.current?.focus({ preventScroll: true })
    close()
  }
  const definitionColumn = columns.find((one) => one.name === defined?.slot.field)
  const selectedColumn = columns.find((one) => one.name === selected?.slot.field)
  const canFilterDays = (column?: Column) => Boolean(column?.time && column.type !== 'text' && column.type !== 'time' &&
    ['date_diff', 'date_trunc'].every((name) => shapeQuery.data?.sqlFunctions?.some((fn) => fn.name === name)))
  const addFilter = editing && !collapsed && filters.length < 12 ? <Button type="button" size="sm" variant="ghost"
    iconLabel={t('dashboards.addFilter')} icon={<FunnelIcon size={16} />} aria-haspopup="dialog"
    onClick={() => openEditor({ id: Math.random().toString(36).slice(2, 10) })} /> : null
  const filterBar = filters.length || conditions.length ? <div className="wb-group-filters" role="group" aria-label={t('dashboards.groupFilters')}
    data-reading={shapeQuery.isFetching || undefined}>
    {conditions.map(({ name }) => {
      const item = shape?.dataDefinitions?.find((one) => one.name === name)
      const display = item ? fieldDisplayName(item, shape?.defaultLocale ?? 'en', locale) : '@' + name
      return <span className="wb-group-condition" key={name} title={item?.description || display}>
        {t('dashboards.groupCondition')} · {display}
      </span>
    })}
    {filters.map((filter) => {
      const held = groupFilterValues(filter, values[filter.id] ?? [])
      const [from, to] = held
      const relation = operator(filter, true)
      const describe = (value: string) => [relation, value].filter(Boolean).join(' ')
      const fieldType = columns.find((one) => one.name === filter.slot.field)?.type
      const range = filter.kind !== 'date' ? held.map((value) => filterValueLabel(value, fieldType, t)).join(', ')
        : from && to ? from === to ? from : `${from} – ${to}`
          : from ? `${t('dashboards.from')} ${from}` : to ? `${t('dashboards.to')} ${to}` : ''
      const date = filter.kind === 'date'
      const open = selectedId === filter.id
      const week = date ? held.slice(2) : []
      const weekText = week.join() === weekdays.join() ? t('dashboards.weekDaysOnly') : week.join() === weekend.join()
        ? t('dashboards.weekendOnly') : week.map((day) => t(dayNames[day])).join(', ')
      const selection = [date ? range.replaceAll(/(\d)T(\d)/g, '$1 $2') : range, weekText].filter(Boolean).join(' · ')
      const summary = selection ? describe(selection) : t('dashboards.filterAll')
      const rule = date ? activeRule(filter) : undefined
      const span = rule?.startsWith('last') && parseSpan(rule.slice(4))
      const relative = rule && Object.hasOwn(presets, rule) ? t(presets[rule as keyof typeof presets])
        : span ? t('dashboards.lookbackLabel', { count: span.count, unit: t(units[span.unit]) }) : ''
      const selectedDays = week.length > 2 && week.join() !== weekdays.join() ? t('dashboards.weekCount', { count: week.length }) : weekText
      const dates = from && to ? compactDates(from, to) ?? t('dashboards.fixedRangeLabel') : range.replace('T', ' ')
      const compact = date ? relative || dates || selectedDays : !selection ? '' : held.length === 1 ? describe(range)
        : t(groupFilterOp(filter) === 'not_in' ? 'dashboards.excludedCount' : 'shared.selected', { count: held.length })
      const currentDefault = date ? rule ?? (range ? held.slice(0, 2) : undefined) : filter.kind === 'enum' ? held : held[0]
      const setDefault = (value?: DashboardFilter['default'], selectedDays?: string[]) =>
        onChange(filters.map((one) => one.id === filter.id ? { ...one, default: value, weekdays: selectedDays?.length ? selectedDays : undefined } : one))
      return <div className="wb-group-filter" data-kind={filter.kind} data-changed={changed(filter.id) || undefined} key={filter.id}>
        <button type="button" className="wb-group-filter-value" data-active={Boolean(selection) || undefined} aria-haspopup="dialog"
          aria-expanded={open} aria-controls={open ? popupId : undefined}
          aria-label={`${nameOf(filter)} · ${summary}`} title={`${nameOf(filter)} · ${summary}`}
          onClick={(event) => {
            anchor.current = event.currentTarget
            setSelectedId(open ? undefined : filter.id)
            setInput(held)
          }}>
          <span>{nameOf(filter)}</span>
          {compact ? <strong>{compact}</strong> : null}
          {week.length && range ? <span className="wb-group-filter-count" aria-hidden="true">+1</span> : null}
          <ChevronDownIcon size={13} />
        </button>
        {editing ? <Menu label={t('dashboards.groupFilterSettings', { name: nameOf(filter) })}
          triggerClassName="wb-group-filter-edit"
          trigger={<Button size="sm" variant="ghost" iconLabel={t('dashboards.groupFilterSettings', { name: nameOf(filter) })}
            icon={<MoreIcon size={15} />} />}
          items={[
            { label: t('dashboards.groupEditFilter'), onSelect: () => openEditor({ id: filter.id, original: filter }) },
            ...(selection && (JSON.stringify(currentDefault) !== JSON.stringify(filter.default) || week.join() !== (filter.weekdays ?? []).join())
              ? [{ label: t(rule ? 'dashboards.defaultRelative' : 'dashboards.defaultCurrent'), onSelect: () => setDefault(currentDefault, week) }] : []),
            ...(filter.default != null || filter.weekdays?.length ? [{ label: t('dashboards.defaultNone'), onSelect: () => setDefault() }] : []),
            { label: t('dashboards.removeFilter'), tone: 'danger', onSelect: () => onChange(filters.filter((one) => one.id !== filter.id)) },
          ]} /> : null}
      </div>
    })}
    {filters.some(({ id }) => changed(id)) ?
      <Button type="button" size="sm" variant="ghost" iconLabel={t('dashboards.resetGroupFilters')} icon={<RefreshIcon size={15} />}
        onClick={() => { setRules({}); onReset() }} /> : null}
  </div> : null
  return <>
    {children({ addFilter, filterBar })}
    {!collapsed && selected ? <FilterPopover key={selected.id} anchor={anchor} id={popupId} label={inputLabel(selected)}
      calendar={selected.kind === 'date'} onClose={close}>
      {selected.kind === 'enum' ? <DashboardFilterValues label={operator(selected) ? inputLabel(selected) : undefined}
        selected={groupFilterValues(selected, values[selected.id] ?? [])}
        home={home} dataset={section.dataset} field={selected.slot.field} fieldType={selectedColumn?.type}
        multiple={selected.op !== 'eq' && selected.op !== 'ne'} onApply={apply} /> : selected.kind === 'date' ? <DateFilter name={nameOf(selected)} value={input} initialRule={activeRule(selected)}
        picker={momentInput(selectedColumn)} weekStart={weekStarts.get(selected.id)} showDays={canFilterDays(selectedColumn)} onApply={apply} /> :
        <form className="wb-dashboard-filter-form" onSubmit={(event) => {
          event.preventDefault()
          apply(input.map((value) => value.trim()))
        }}>
          <div className="wb-dashboard-dimension-content">
            <Field label={inputLabel(selected)}>
              <Input data-autofocus type={selected.kind === 'number' ? 'number' : 'text'} step={selected.kind === 'number' ? 'any' : undefined}
                value={input[0] ?? ''} onChange={(event) => setInput([event.target.value])} />
            </Field>
          </div>
          <div className="wb-dashboard-dimension-actions">
            <Button size="sm" type="button" variant="ghost" onClick={() => apply([])}>{t('common.clear')}</Button>
            <Button size="sm" variant="primary" type="submit">{t('dashboards.apply')}</Button>
          </div>
        </form>}
    </FilterPopover> : null}
    {editing && editor ? <ConfigurationDrawer size="md"
      title={t(adding ? 'dashboards.addFilter' : 'dashboards.groupEditFilter')}
      onClose={() => openEditor(null)} dirty={definitionDirty} canSave={Boolean(definitionColumn && validDateDefault(defined))} saveLabel={t('dashboards.apply')}
      onSave={defined ? () => {
        if (!definitionColumn) return
        const updated = { ...defined, name: trimLocalizedValue(defined.name) }
        onChange(adding ? [...filters, updated] : filters.map((one) => one.id === defined.id ? updated : one))
        openEditor(null)
      } : undefined}>
      {defined ? <>
        <Field label={t('dashboards.filterColumn')}>
          <Select data-autofocus value={defined.slot.field} onChange={(event) => {
            const column = columns.find((one) => one.name === event.target.value)
            if (!column) return
            const kind = kindsOf(column)[0]
            changeDefinition({ id: defined.id, name: defined.name, slot: { field: column.name }, kind, op: OPERATORS[kind][0] })
          }}>
            {!definitionColumn ? <option value={defined.slot.field}>{defined.slot.field}</option> : null}
            {columns.map((one) => <option key={one.name} value={one.name}>{label(one)}</option>)}
          </Select>
        </Field>
        <LocalizedTextField label={t('dashboards.filterName')} value={defined.name} maxLength={120}
          hint={t('contentLanguage.chartLabelHint')}
          placeholder={(language) => outputLabel(defined.name, definitionColumn?.labels, language,
            shape?.defaultLocale, shape?.defaultLocale) ?? defined.slot.field}
          onChange={(name) => changeDefinition({ ...defined, name })} />
        {(definitionColumn ? kindsOf(definitionColumn).length : 0) > 1 ? <Field label={t('dashboards.filterKind')}>
          <Select value={defined.kind} onChange={(event) => {
            const kind = event.target.value as DashboardFilter['kind']
            changeDefinition({ ...defined, kind, op: OPERATORS[kind][0], default: undefined })
          }}>
            <option value="enum">{t('dashboards.groupSelectValues')}</option>
            <option value="text">{t('dashboards.groupEnterText')}</option>
          </Select>
        </Field> : null}
        {OPERATORS[defined.kind].length > 1 ? <Field label={t('dashboards.filterOp')}>
          <Select value={defined.op ?? OPERATORS[defined.kind][0]} onChange={(event) => changeDefinition({ ...defined, op: event.target.value as FilterOp })}>
            {OPERATORS[defined.kind].map((op) => <option key={op} value={op}>{t(OP_LABELS[op])}</option>)}
          </Select>
        </Field> : null}
        {defined.kind === 'date' ? <DateDefault key={defined.slot.field} weekStart={groupWeekStart(panels, section.id, defined.slot.field)}
          picker={momentInput(definitionColumn)} filter={defined} onChange={changeDefinition} showDays={canFilterDays(definitionColumn)} /> : null}
      </> : shapeQuery.isPending ? <Spinner /> : shapeQuery.isError ? <div className="dialog-stack">
        <p className="field-error" role="alert">{errorText(shapeQuery.error)}</p>
        <Button size="sm" onClick={() => void shapeQuery.refetch()}>{t('common.retry')}</Button>
      </div> : <p className="field-hint">{t('dashboards.groupNoFilterFields')}</p>}
    </ConfigurationDrawer> : null}
  </>
}
