import { useId, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Field, Input, Menu, Modal, Select, Spinner } from '@console/components/ui'
import { LocalizedTextField, trimLocalizedValue } from '@console/components/LocalizedContent'
import { FunnelIcon, MoreIcon } from '@console/components/icons'
import { fieldDisplayName } from '@console/components/dataset/fields/fieldMetadata'
import { useI18n, type MessageKey } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { DashboardFilter, DashboardSection, DatasetShape, FilterOp } from '@console/types'
import { outputLabel } from '../../../chart-spec/model/text'
import { DEFAULT_RULES, type FilterValues } from '../model/dashboard'
import { useColumnValues } from '../model/useColumnValues'
import { DashboardFilterValues } from './DashboardFilterValues'
import { ConfigurationDrawer } from '../../../components/ConfigurationDrawer'

const DEFAULT_LABELS: Record<(typeof DEFAULT_RULES)[number], MessageKey> = {
  last7d: 'dashboards.defaultLast7', last30d: 'dashboards.defaultLast30',
  mtd: 'dashboards.defaultMtd', today: 'dashboards.defaultToday',
}
const OP_LABELS: Record<FilterOp, MessageKey> = {
  in: 'dashboards.opIn', not_in: 'dashboards.opNotIn', eq: 'dashboards.opEq', ne: 'dashboards.opNe',
  gt: 'dashboards.opGt', gte: 'dashboards.opGte', lt: 'dashboards.opLt', lte: 'dashboards.opLte',
  contains: 'dashboards.opContains', range: 'dashboards.opRange',
}
const OPERATORS: Record<DashboardFilter['kind'], FilterOp[]> = {
  date: ['range'], enum: ['in', 'not_in', 'eq'], text: ['contains', 'eq', 'ne'],
  number: ['eq', 'ne', 'gt', 'gte', 'lt', 'lte'],
}

type Column = DatasetShape['columns'][number]
function kindsOf(column: Column): DashboardFilter['kind'][] {
  if (column.type === 'time') return []
  if (column.time || ['date', 'datetime', 'instant'].includes(column.type)) return ['date']
  if (column.type === 'number') return ['number']
  if (column.type === 'text') return column.show ? ['enum', 'text'] : ['text']
  if (column.type === 'boolean' && column.show) return ['enum']
  return []
}

export function GroupFilters({ section, home, editing, collapsed, values, onValue, onChange, onEditingChange, children }: {
  section: DashboardSection
  home: string
  editing: boolean
  collapsed: boolean
  values: FilterValues
  onValue: (id: string, value: string[]) => void
  onChange: (filters: DashboardFilter[]) => void
  onEditingChange: (open: boolean) => void
  children: (slots: { addFilter: ReactNode; filterBar: ReactNode }) => ReactNode
}) {
  const { t, locale, errorText } = useI18n()
  const filters = section.filters ?? []
  const [selected, setSelected] = useState<DashboardFilter | null>(null)
  const [editor, setEditor] = useState<{ id: string; original?: DashboardFilter; draft?: DashboardFilter } | null>(null)
  const formId = useId()
  const openEditor = (next: typeof editor) => {
    setEditor(next)
    onEditingChange(next !== null)
  }
  const changeDefinition = (draft: DashboardFilter) => setEditor((current) => current && { ...current, draft })
  const adding = editor !== null && !editor.original
  const [input, setInput] = useState<string[]>([])
  const shapeQuery = useQuery({
    queryKey: ['dataset-shape', home, section.dataset],
    queryFn: () => api.datasetShape(section.dataset, { group: home }),
    enabled: !collapsed && (adding || filters.length !== 0),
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
  const enumQuery = useColumnValues(home, section.dataset, selected?.slot.field ?? '', selected?.kind === 'enum')
  const label = (column: Column) => fieldDisplayName(column, shape?.defaultLocale ?? 'en', locale)
  const nameOf = (filter: DashboardFilter) => {
    const column = columns.find((one) => one.name === filter.slot.field)
    return outputLabel(filter.name, column?.labels, locale, shape?.defaultLocale, shape?.defaultLocale) ?? filter.slot.field
  }
  const apply = (next: string[]) => {
    if (!selected) return
    onValue(selected.id, next)
    setSelected(null)
  }
  const definitionColumn = columns.find((one) => one.name === defined?.slot.field)
  const date = selected?.kind === 'date'
  const invertedRange = date && Boolean(input[0] && input[1] && input[0] > input[1])

  const addFilter = editing && !collapsed && filters.length < 12 ? <Button type="button" size="sm" variant="ghost"
    iconLabel={t('dashboards.addFilter')} icon={<FunnelIcon size={16} />} aria-haspopup="dialog"
    onClick={() => openEditor({ id: Math.random().toString(36).slice(2, 10) })} /> : null
  const filterBar = filters.length > 0 ? <div className="wb-group-filters" role="group" aria-label={t('dashboards.groupFilters')}>
    {filters.map((filter) => {
      const held = values[filter.id] ?? []
      const [from, to] = held
      const selection = filter.kind !== 'date' ? held.join(', ')
        : from && to ? from === to ? from : `${from} – ${to}`
          : from ? `${t('dashboards.from')} ${from}` : to ? `${t('dashboards.to')} ${to}` : ''
      const summary = selection || t('dashboards.filterAll')
      const currentDefault = filter.kind === 'date' || filter.kind === 'enum' ? held : held[0]
      const setDefault = (value?: DashboardFilter['default']) =>
        onChange(filters.map((one) => one.id === filter.id ? { ...one, default: value } : one))
      return <div className="wb-group-filter" data-kind={filter.kind} key={filter.id}>
        <button type="button" className="wb-group-filter-value" data-active={Boolean(selection) || undefined} aria-haspopup="dialog"
          aria-label={`${nameOf(filter)} · ${summary}`} title={`${nameOf(filter)} · ${summary}`}
          onClick={() => { setSelected(filter); setInput(held) }}>
          <span>{nameOf(filter)}</span><strong>{summary}</strong>
        </button>
        {editing ? <Menu label={t('dashboards.groupFilterSettings', { name: nameOf(filter) })}
          triggerClassName="wb-group-filter-edit"
          trigger={<Button size="sm" variant="ghost" iconLabel={t('dashboards.groupFilterSettings', { name: nameOf(filter) })}
            icon={<MoreIcon size={15} />} />}
          items={[
            { label: t('dashboards.groupEditFilter'), onSelect: () => openEditor({ id: filter.id, original: filter }) },
            ...(selection && JSON.stringify(currentDefault) !== JSON.stringify(filter.default)
              ? [{ label: t('dashboards.defaultCurrent'), onSelect: () => setDefault(currentDefault) }] : []),
            ...(filter.default != null ? [{ label: t('dashboards.defaultNone'), onSelect: () => setDefault() }] : []),
            { label: t('dashboards.removeFilter'), tone: 'danger', onSelect: () => onChange(filters.filter((one) => one.id !== filter.id)) },
          ]} /> : null}
      </div>
    })}
  </div> : null
  return <>
    {children({ addFilter, filterBar })}
    {selected?.kind === 'enum' ? <DashboardFilterValues
      key={selected.id} name={nameOf(selected)} selected={values[selected.id] ?? []}
      values={enumQuery.values}
      multiple={selected.op !== 'eq'} loading={enumQuery.isPending}
      error={enumQuery.error?.message} onRetry={() => void (enumQuery.isFetchNextPageError ? enumQuery.fetchNextPage() : enumQuery.refetch())}
      onMore={enumQuery.hasNextPage ? () => void enumQuery.fetchNextPage({ cancelRefetch: false }) : undefined}
      fetchingMore={enumQuery.isFetchingNextPage}
      onApply={apply} onClose={() => setSelected(null)} /> : null}
    {selected && selected.kind !== 'enum' ? <Modal open title={nameOf(selected)} onClose={() => setSelected(null)} size="sm"
      footer={<>
        <Button variant="ghost" onClick={() => apply([])}>{t('common.clear')}</Button>
        <Button variant="primary" type="submit" form={formId} disabled={invertedRange}>{t('dashboards.apply')}</Button>
      </>}>
      <form id={formId} className="dialog-stack" onSubmit={(event) => {
        event.preventDefault()
        if (!invertedRange) apply(input.map((value) => value.trim()))
      }}>
        {date ? <div className="wb-group-filter-dates">
          <Field label={t('dashboards.from')}><Input type="date" value={input[0] ?? ''} onChange={(event) => setInput([event.target.value, input[1] ?? ''])} /></Field>
          <Field label={t('dashboards.to')}><Input type="date" value={input[1] ?? ''} min={input[0] || undefined} onChange={(event) => setInput([input[0] ?? '', event.target.value])} /></Field>
        </div> : <Field label={t('dashboards.conditionValue')}>
          <Input data-autofocus type={selected.kind === 'number' ? 'number' : 'text'} step={selected.kind === 'number' ? 'any' : undefined}
            value={input[0] ?? ''} onChange={(event) => setInput([event.target.value])} />
        </Field>}
      </form>
    </Modal> : null}
    {editing && editor ? <ConfigurationDrawer size="md"
      title={t(adding ? 'dashboards.addFilter' : 'dashboards.groupEditFilter')}
      onClose={() => openEditor(null)} dirty={definitionDirty} canSave={Boolean(definitionColumn)} saveLabel={t('dashboards.apply')}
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
        {defined.kind === 'date' ? <Field label={t('dashboards.filterDefault')}>
          <Select value={typeof defined.default === 'string' ? defined.default : ''} onChange={(event) => changeDefinition({ ...defined, default: event.target.value || undefined })}>
            <option value="">{t('dashboards.filterAll')}</option>
            {DEFAULT_RULES.map((rule) => <option key={rule} value={rule}>{t(DEFAULT_LABELS[rule])}</option>)}
          </Select>
        </Field> : null}
      </> : shapeQuery.isPending ? <Spinner /> : shapeQuery.isError ? <div className="dialog-stack">
        <p className="field-error" role="alert">{errorText(shapeQuery.error)}</p>
        <Button size="sm" onClick={() => void shapeQuery.refetch()}>{t('common.retry')}</Button>
      </div> : <p className="field-hint">{t('dashboards.groupNoFilterFields')}</p>}
    </ConfigurationDrawer> : null}
  </>
}
