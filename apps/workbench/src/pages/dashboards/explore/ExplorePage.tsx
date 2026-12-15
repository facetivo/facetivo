import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { useBeforeUnload, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import type { Locale, MessageKey } from '@console/i18n/locales'
import { SLOTS, type PanelUnit } from '../../../chart-spec/model/spec'
import { useSpace } from '../../../state/space'
import { workspaceRouteID } from '../../../routing/workspaceUrl'
import { dashboardDrafts } from '../../../state/dashboardDraft'
import { useDashboardDraft, type EmbeddedPanelSource } from '../model/useDashboardDraft'
import { PageHead, useUnsavedNavigation, usePaneOpen, useContainerWidth, usePanelResize, PanelResize, PanelSearch, PANEL_HANDLE_WIDTH } from '../../shell/Pane'
import { ConfigurationDrawer } from '../../../components/ConfigurationDrawer'
import { Button, Combobox, Field, IconButton, InfoTip, Input, Menu, Modal, Select, Spinner, type MenuItem } from '@console/components/ui'
import { languageValue, LocalizedTextField, trimLocalizedValue } from '@console/components/LocalizedContent'
import {
  CheckIcon,
  CloseIcon,
  ChevronLeftIcon,
  SchemaIcon,
  SearchIcon,
  PulseIcon,
  NotePenIcon,
  StarIcon,
  ChevronDownIcon,
  FunnelIcon,
  KeyIcon,
  MaximizeIcon,
  PanelLeftIcon,
  PanelRightIcon,
  PencilIcon,
  PlusIcon,
} from '@console/components/icons'
import type { DashboardPanel, DatasetColumnShape, DatasetDefinitionMetadata, DatasetShape, DatasetMeasure, PanelFilter } from '@console/types'
import { filterValueLabel } from '@console/components/dataset/fields/conditions'
import { fieldDisplayName, fieldTooltip, fieldUsageLabels, measureFromShape, measureMatches, type DatasetFieldNode } from '@console/components/dataset/fields/fieldMetadata'
import { DatasetFieldDrawer, DatasetFieldTree, fieldNodeMatches } from '@console/components/dataset/fields/DatasetFieldTree'
import ChartCard from '../../../chart-spec/render/ChartCard'
import { fieldLabelsOf, outputLabel, pickText, structuredChartTitle, type Localized } from '../../../chart-spec/model/text'
import { GRAIN_CHOICES, GRAINS, arrayParents, dimensionFieldOf, EXPANDED_COUNT, ROW_COUNT, fieldParents, fieldPathLabel, fieldPathOf, isNestedField, isScalarField, mapKeySuffix, mapKeysOf, momentInput } from '../../../chart-spec/model/field'
import { aggregationLabel, countStarOnly, fieldAggregations } from '@console/components/dataset/fields/aggregations'
import { useDashboardDatasets } from '../model/datasets'
import { useColumnValues } from '../model/useColumnValues'
import '../board/dashboard-content.css'
import {
  arrayGrainChange,
  asChartPanel,
  effectiveConditions,
  parseDashboardBody,
  parseDashboard,
  PANEL_LIMIT,
  buildQuestion,
  changeAggregation,
  DISTINCT_COUNT,
  defaultsOf,
  definitionMeasureName,
  dimensionKey,
  distinctSlotKeys,
  displaySlots,
  emptyForm,
  figure,
  formReady,
  hasStyle,
  measureBase,
  measureFn,
  measureKey,
  newDefinitionMeasure,
  panelPosition,
  panelQueryShape,
  panelSlotShape,
  groupConditions,
  groupCalendars,
  readFilters,
  readPanelForm,
  requiresColumns,
  seriesType,
  supportsElementGrain,
  withMeasures,
  type PanelForm,
  editorSlots,
} from '../model/dashboard'
import { SeriesControls } from '../SeriesControls'
import { CompareSection, CURRENCIES, FieldFormats, Group, StyleSection } from './PanelSettings'
import { buildFieldCatalog, catalogColumns, fieldsForRole, unexpandedArrays, type CatalogField, type ColumnRole } from './panelFields'
import { FieldPicker, type FieldChoice, type FieldPickerTarget, type PickerSlot } from './FieldPicker'
import { MapKeyEditor } from './MapKeyEditor'
import { ChartTypes } from './ChartTypes'
import { EditHistoryButtons, useEditHistory } from '../model/useEditHistory'
import { DayPicker, RecentInput, WeekStart } from '../CalendarInputs'
import { dayNames, days, parseSpan, units, weekdays, weekend } from '../model/calendar'
import { MetricConditions } from '../../datasets/MetricConditions'
import { metricRequirements } from '../../datasets/metricRequirements'

const OP_TEXT: Record<PanelFilter['op'], MessageKey> = {
  eq: 'dashboards.opEq',
  ne: 'dashboards.opNe',
  in: 'dashboards.opIn',
  not_in: 'dashboards.opNotIn',
  gt: 'dashboards.opGt',
  gte: 'dashboards.opGte',
  lt: 'dashboards.opLt',
  lte: 'dashboards.opLte',
  last: 'dashboards.opLast',
  weekday: 'dashboards.weekDays',
  range: 'dashboards.opRange',
  contains: 'dashboards.opContains',
  not_contains: 'dashboards.opNotContains',
  has_element: 'dashboards.arrayMembership',
}

const ARRAY_WARNING_PREF = 'wb.dashboard.skip-multiple-array-warning'

const calendarDate = /^\d{4}-\d{2}-\d{2}$/
const timestampOffset = /(?:Z|[+-]\d{2}:\d{2})$/i

function rangeIsOrdered([from, to]: string[]) {
  if (!from || !to || timestampOffset.test(from) || timestampOffset.test(to)) return true
  if (calendarDate.test(to)) return from.slice(0, 10) <= to
  return from.replace(' ', 'T') <= to.replace(' ', 'T')
}

function ConditionEditor({
  one,
  weekStart,
  allowDays,
  columns,
  enumeration,
  saved,
  onUse,
  label,
  t,
  onChange,
  editing,
  onSave,
  onClose,
}: {
  one: PanelFilter
  weekStart?: string
  allowDays: boolean
  columns: DatasetShape['columns']
  enumeration?: { home: string; dataset: string }
  saved: { name: string; label: string; description: string }[]
  onUse: (name: string) => void
  label: (name: string) => string
  t: ReturnType<typeof useI18n>['t']
  onChange: (next: Partial<PanelFilter>) => void
  editing: boolean
  onSave: () => void
  onClose: () => void
}) {
  const valuesId = useId()
  const [initial] = useState(one)
  const [named, setNamed] = useState(!columns.length ? saved[0]?.name : '')
  const definition = saved.find((entry) => entry.name === named)
  const [entry, setEntry] = useState('')
  const columnSelect = useRef<HTMLSelectElement>(null)
  const field = columns.find((two) => two.name === one.field)
  const valueField = field?.type === 'array' ? field.element : field
  const precision = momentInput(valueField)
  const supportsTimeEntry = precision === 'datetime-local'
  const [preciseEntry, setPreciseEntry] = useState<Record<number, boolean>>({})
  const range = one.op === 'range'
  const relative = one.op === 'last'
  const multiple = one.op === 'in' || one.op === 'not_in'
  const { errorText } = useI18n()
  const query = useColumnValues(enumeration?.home ?? '', enumeration?.dataset ?? '', one.field,
    Boolean(enumeration && !definition), multiple ? entry : one.values[0] ?? '')
  const choices = enumeration ? query.values : []
  const changeBound = (index: number, value: string) => {
    const next = range ? [one.values[0] ?? '', one.values[1] ?? ''] : [one.values[0] ?? '']
    next[index] = value
    onChange({ values: next })
  }
  const temporalInput = (index: number, label: string) => {
    const value = one.values[index] ?? ''
    const dayOnly = calendarDate.test(value)
    const nativeTime = valueField?.type === 'datetime' || valueField?.type === 'instant'
    const timed = supportsTimeEntry && (preciseEntry[index] ?? (value ? !dayOnly : nativeTime))
    const inputType = timed && timestampOffset.test(value) ? 'text' : supportsTimeEntry && !timed ? 'date' : precision
    const display = timed && dayOnly ? '' : inputType === 'datetime-local' ? value.replace(' ', 'T') : value
    return <Field label={label} hint={timed && dayOnly ? t('dashboards.filterWholeDayPending', { date: value }) : undefined}>
      <Input type={inputType} value={display} step={inputType === 'datetime-local' || inputType === 'time' ? 'any' : undefined}
        onChange={(event) => changeBound(index, event.target.value)} />
      {supportsTimeEntry ? <label className="wb-explore-condition-time">
        <input type="checkbox" checked={timed} aria-label={`${label} · ${t('dashboards.filterIncludeTime')}`}
          onChange={(event) => {
            const precise = event.target.checked
            setPreciseEntry((current) => ({ ...current, [index]: precise }))
            if (!precise && /^\d{4}-\d{2}-\d{2}[T ]/.test(value)) changeBound(index, value.slice(0, 10))
          }} />
        {t('dashboards.filterIncludeTime')}
      </label> : null}
    </Field>
  }
  const addValue = () => {
    const item = entry.trim()
    if (!item) return
    if (!one.values.includes(item)) onChange({ values: [...one.values, item] })
    setEntry('')
  }
  const span = (one.values[0] ?? '').replace(/^now-/, '')
  const valid = Boolean(field && one.values.some((item) => item !== '') && (!range || rangeIsOrdered(one.values))
    && (!relative || parseSpan(span)?.valid))
  const displayValue = (item: string) => filterValueLabel(item, valueField?.type, t)
  const value = valueField?.type === 'boolean' ? (
    <Select value={multiple ? entry : one.values[0] ?? ''} onChange={({ target }) => multiple ? setEntry(target.value) : onChange({ values: [target.value] })}>
      <option value="">{t('dashboards.conditionValue')}</option>
      {['true', 'false'].map((item) => <option key={item} value={item} disabled={multiple && one.values.includes(item)}>
        {displayValue(item)}
      </option>)}
    </Select>
  ) : (
    <Input type={valueField?.type === 'number' ? 'number' : 'text'} step={valueField?.type === 'number' ? 'any' : undefined}
      value={multiple ? entry : (one.values[0] ?? '')} placeholder={t('dashboards.conditionValue')}
      list={choices.length ? valuesId : undefined}
      onChange={(event) => multiple ? setEntry(event.target.value) : onChange({ values: [event.target.value] })}
      onKeyDown={(event) => {
        if (multiple && event.key === 'Enter' && entry.trim()) {
          event.preventDefault()
          addValue()
        }
      }} />
  )

  return <ConfigurationDrawer size="lg" onClose={onClose} title={t(editing ? 'dashboards.editCondition' : 'dashboards.addCondition')}
    initialFocusRef={columnSelect} dirty={Boolean(named || entry.trim()) || JSON.stringify(one) !== JSON.stringify(initial)}
    canSave={Boolean(definition) || valid && !(multiple && entry.trim())} saveLabel={t('dashboards.apply')}
    onSave={() => definition ? onUse(definition.name) : onSave()}>
      <Field label={t(saved.length ? 'dashboards.conditions' : 'dashboards.filterColumn')}>
        <Select
          ref={columnSelect}
          value={definition ? '@' + definition.name : one.field}
          onChange={(event) => {
            const next = event.target.value
            const selected = saved.find((item) => '@' + item.name === next)
            setNamed(selected?.name ?? '')
            if (selected) return
            // A moment is asked about as a span: arriving at a time column with `=` still chosen
            // leaves one date box asking for a single instant nobody wants.
            const nextField = columns.find((two) => two.name === next)
            setEntry('')
            setPreciseEntry({})
            onChange({ field: next, values: [], op: opsFor(nextField)[0] })
          }}
        >
          {saved.length ? <optgroup label={t('datasets.namedCondition')}>
            {saved.map((item) => <option key={item.name} value={'@' + item.name}>{item.label}</option>)}
          </optgroup> : null}
          {columns.length || one.field ? <optgroup label={t('datasets.manualCondition')}>
            {!field ? <option value={one.field}>{one.field}</option> : null}
            {columns.map((two) => <option key={two.name} value={two.name}>{label(two.name)}</option>)}
          </optgroup> : null}
        </Select>
      </Field>
      {definition ? <>
        {definition.description ? <p>{definition.description}</p> : null}
        <p className="field-hint">{t('datasets.requirementScope')}</p>
      </> : <>
      <div className={relative ? 'wb-explore-recent' : undefined}>
        <Field label={t('dashboards.filterOp')}>
          <Select
            value={one.op}
            onChange={(event) => {
              const op = event.target.value as PanelFilter['op']
              setEntry('')
              const values = op === 'last' ? ['now-7d']
                : op === 'weekday' ? [...weekdays]
                : one.op === 'last' || one.op === 'weekday' ? []
                  : op === 'in' || op === 'not_in' ? one.values : one.values.slice(0, op === 'range' ? 2 : 1)
              onChange({ op, values })
            }}
          >
            {opsFor(field, allowDays || one.op === 'weekday').map((op) => (
              <option key={op} value={op}>
                {t(OP_TEXT[op])}
              </option>
            ))}
          </Select>
        </Field>
        {relative ? <RecentInput hours={supportsTimeEntry || span.endsWith('h')} span={span}
          onChange={(next) => onChange({ values: ['now-' + next] })} /> : null}
      </div>
      {one.op === 'weekday' ? <DayPicker weekStart={weekStart} value={one.values} onChange={(values) => onChange({ values: values.length ? values : [...days] })} />
        : relative ? null : range ? <div className="wb-explore-condition-range">
        {temporalInput(0, t('dashboards.from'))}
        {temporalInput(1, t('dashboards.to'))}
      </div> : multiple ? <>
        <div className="wb-explore-condition-entry">
          <Field label={t('dashboards.conditionValue')}>{value}</Field>
          <Button size="sm" type="button" disabled={!entry.trim()} onClick={addValue}>{t('dashboards.add')}</Button>
        </div>
        {one.values.length !== 0 ? <div className="wb-explore-condition-values">
          {one.values.map((item) => <div className="wb-explore-condition-row" key={item}>
            <span className="wb-explore-condition-summary" title={displayValue(item)}>{displayValue(item)}</span>
            <button type="button" className="wb-explore-chip-drop"
              aria-label={t('dashboards.removeConditionValue', { value: displayValue(item) })}
              onClick={() => onChange({ values: one.values.filter((value) => value !== item) })}>×</button>
          </div>)}
        </div> : null}
      </> : valueField?.time || ['date', 'datetime', 'instant', 'time'].includes(valueField?.type ?? '')
        ? temporalInput(0, t('dashboards.conditionValue'))
        : <Field label={t('dashboards.conditionValue')}>{value}</Field>}
      {enumeration && !query.settling && (query.error || query.hasNextPage) ? <div>
        {query.error ? <p className="field-error" role="alert">{errorText(query.error)}</p> : null}
        <Button size="sm" type="button" loading={query.isFetchingNextPage}
          onClick={() => void (query.hasNextPage ? query.fetchNextPage({ cancelRefetch: false }) : query.refetch())}>
          {t(query.error ? 'common.retry' : 'dashboards.loadMoreValues')}
        </Button>
      </div> : null}
      {choices.length > 0 ? (
        <datalist id={valuesId}>
          {choices.map((one) => (
            <option key={one} value={one} />
          ))}
        </datalist>
      ) : null}
      </>}
  </ConfigurationDrawer>
}

/**
 * What can be asked of a column, by what it holds: a number is compared by size, a moment by span or by
 * size, and anything else by being one of a set or by containing something.
 */
function opsFor(field?: { time?: boolean; type?: string }, allowDays = false): PanelFilter['op'][] {
  if (field?.type === 'array') return ['has_element']
  // A moment is a span or a bound; a number is a value or a bound; anything else is a value, a set, or
  // something it contains.
  // A moment is asked about as a span, a bound, or a span that moves: "the last seven days" is not
  // a date and cannot be typed as one.
  if (field?.type === 'time') return ['range', 'eq', 'ne', 'gt', 'gte', 'lt', 'lte']
  if (field?.time || ['date', 'datetime', 'instant'].includes(field?.type ?? '')) return [
    'range', 'last', ...(allowDays && field?.time && field.type !== 'text' ? ['weekday' as const] : []),
    'eq', 'ne', 'gt', 'gte', 'lt', 'lte',
  ]
  if (field?.type === 'boolean') return ['eq', 'ne', 'in', 'not_in']
  if (field?.type === 'number') return ['eq', 'ne', 'gt', 'gte', 'lt', 'lte', 'in', 'not_in']
  return ['eq', 'ne', 'in', 'not_in', 'contains', 'not_contains']
}

const LAST_SPAN_TEXT: Record<string, MessageKey> = {
  '1h': 'dashboards.lastHour',
  '24h': 'dashboards.lastDay',
  '7d': 'dashboards.lastWeek',
  '14d': 'dashboards.last14',
  '30d': 'dashboards.last30',
  '90d': 'dashboards.last90',
  '6m': 'dashboards.last6Months',
  '4w': 'dashboards.lastMonth',
  '3m': 'dashboards.lastQuarter',
  '12m': 'dashboards.lastYear',
}

function newID(): string {
  return Math.random().toString(36).slice(2, 10)
}

type FieldGroup = ColumnRole | 'measure' | 'definitions'

const fieldGroupIcons = { dimension: SchemaIcon, filterable: FunnelIcon, aggregatable: PulseIcon, measure: StarIcon, definitions: NotePenIcon }

function FieldSection({ kind, label, expanded, onToggle, children }: {
  kind: FieldGroup; label: string; expanded: boolean; onToggle: () => void; children: ReactNode
}) {
  const titleId = useId()
  const listId = `${titleId}-fields`
  const Icon = fieldGroupIcons[kind]
  return <section className="wb-explore-field-section" role="group" aria-labelledby={titleId}>
    <h2 className="wb-explore-group-heading">
      <button type="button" className="wb-explore-group" aria-expanded={expanded} aria-controls={listId} onClick={onToggle}>
        <Icon size={15} />
        <span id={titleId} className="wb-explore-group-label">{label}</span>
        <ChevronDownIcon size={13} />
      </button>
    </h2>
    <div id={listId} className="wb-explore-list" hidden={!expanded}>{children}</div>
  </section>
}

/**
 * The workspace a panel is made in.
 *
 * Three columns, because the three questions are different: what there is to read on the left, what
 * is being asked in the middle, and how it is drawn on the right. A form that asked all three in one
 * stack of dropdowns made a person scroll to compare a field with the picture it produced.
 */
export function ExplorePage({ source: embedded }: { source?: EmbeddedPanelSource } = {}) {
  const columnsSlotId = useId()
  const pickerId = useId()
  const [picker, setPicker] = useState<FieldPickerTarget>()
  const measureButton = useRef<HTMLButtonElement>(null)
  const renameId = useId()
  const renameInput = useRef<HTMLInputElement>(null)
  const [renaming, setRenaming] = useState<{ key: string; trigger: string; original: string; name?: Localized }>()
  const { homeKey } = useSpace()
  const route = useParams()
  const id = workspaceRouteID(embedded?.id ?? route.id ?? '')
  const panelId = embedded ? embedded.panelId : route.panelId
  const { t, locale } = useI18n()
  const space = useSpace()
  const navigate = useNavigate()

  const dashboardQuery = useQuery({ queryKey: ['dashboard', homeKey, id], queryFn: async () => {
    const result = await api.dashboard(id)
    if ((result.dashboard.groupId ?? '') !== homeKey) throw new Error(t('dashboards.notFound'))
    return { dashboard: parseDashboard(result.dashboard) }
  } })
  const dashboard = dashboardQuery.data?.dashboard
  const sharedQuery = useDashboardDraft(id, dashboard?.canEdit === true)
  const shared = dashboard?.canEdit ? sharedQuery.data?.draft : undefined
  // A panel is applied to a plan, not to the store, and the plan outlives this page. Reading the
  // stored body instead made a panel added a minute ago look like a panel that does not exist — so
  // editing it started over and asked for its dataset again.
  const local = dashboard ? dashboardDrafts.get(homeKey, dashboard.id) : null
  const boardDraft = local ?? shared
  const body = boardDraft?.body ?? dashboard?.body ?? null
  const editing = body?.panels.find((one) => one.id === panelId)
  const originalForm = useMemo(() => editing ? readPanelForm(editing) : undefined, [editing])

  const [params] = useSearchParams()
  const sectionId = editing?.section ?? (!panelId ? embedded?.sectionId ?? params.get('section') ?? '' : '')
  const section = body?.sections?.find((one) => one.id === sectionId)
  const draftKey = panelId ?? (sectionId ? `new:${sectionId}` : 'new')
  const address = `${homeKey}:${id}:${draftKey}`
  const boardParams = new URLSearchParams(params)
  boardParams.delete('section')
  const returnToBoard = embedded?.returnTo ?? space.href(`/dashboard/${id}${boardParams.size ? `?${boardParams}` : ''}`)

  const { ref: mainRef, width: containerWidth } = useContainerWidth<HTMLElement>()
  const history = useEditHistory<PanelForm | null>(null)
  const { value: form, edit: setForm, reset: openForm } = history
  const [columnsOpenFor, setColumnsOpenFor] = useState('')
  const [needle, setNeedle] = useState('')
  const mapPickerId = useId()
  const [pendingMap, setPendingMap] = useState<{
    scope: string; path: string; role: ColumnRole; type: string; list: boolean; anchor: HTMLButtonElement
  }>()
  const [mapPaths, setMapPaths] = useState<{ scope: string; paths: string[] }>({ scope: '', paths: [] })
  const [pendingArray, setPendingArray] = useState<{ path: string; role?: ColumnRole; warn: boolean; remember: boolean }>()
  const [fieldDetails, setFieldDetails] = useState<{ dataset?: string; root?: DatasetFieldNode; node?: DatasetFieldNode; measure?: DatasetMeasure; definition?: DatasetDefinitionMetadata }>()
  const [problem, setProblem] = useState('')
  const [sourceOpen, setSourceOpen] = useState(false)
  const [sourceDraft, setSourceDraft] = useState('')
  const [mobileTab, setMobileTab] = useState<'fields' | 'preview' | 'config'>('preview')
  const [fieldsOpen, setFieldsOpen] = usePaneOpen('explore.fields', true)
  const [configOpen, setConfigOpen] = usePaneOpen('explore.config', true)
  const [focused, setFocused] = useState(false)
  const compact = containerWidth < 900
  const singlePane = compact && !focused
  const fieldsVisible = !focused && (compact ? mobileTab === 'fields' : fieldsOpen)
  const configVisible = !focused && (compact ? mobileTab === 'config' : configOpen)
  const previewVisible = focused || !compact || mobileTab === 'preview'
  const [configWidth, setConfigWidth] = useState(280)
  const fieldsResize = usePanelResize({
    storageKey: 'wb.pane.width:explore.fields', initialWidth: 220, minWidth: 180, maxWidth: 520,
    availableWidth: containerWidth - (!compact && configVisible ? configWidth + PANEL_HANDLE_WIDTH : 0),
    contentMinWidth: 420,
  })
  const configResize = usePanelResize({
    storageKey: 'wb.pane.width:explore.config', initialWidth: 280, minWidth: 240, maxWidth: 400,
    availableWidth: containerWidth - (!compact && fieldsVisible ? fieldsResize.width + PANEL_HANDLE_WIDTH : 0),
    contentMinWidth: 420, side: 'right',
  })
  useEffect(() => {
    if (!focused && !compact && configVisible) setConfigWidth(configResize.width)
  }, [focused, compact, configVisible, configResize.width])
  const openedAddress = useRef('')
  const baseline = useRef('')
  const openedVersion = useRef(0)
  const openedDraftVersion = useRef(0)
  const dirty = form !== null && baseline.current !== '' && JSON.stringify(form) !== baseline.current
  const navigation = useUnsavedNavigation(dirty)
  useBeforeUnload((event) => {
    if (!local) return
    event.preventDefault()
    event.returnValue = ''
  })

  useEffect(() => {
    if (!form || openedAddress.current !== address) return
    if (dirty) dashboardDrafts.setPanel(homeKey, id, draftKey, { form, baseVersion: openedVersion.current, draftVersion: openedDraftVersion.current })
    else dashboardDrafts.clearPanel(homeKey, id, draftKey)
  }, [form, homeKey, id, draftKey, address, dirty])

  useEffect(() => {
    if (!dashboard || !body || dashboard.canEdit === false || dashboard.canEdit === true && !sharedQuery.isSuccess ||
      (panelId && !editing) || (sectionId && !section)) return
    if (openedAddress.current === address) return
    openedAddress.current = address
    const original = originalForm ? { ...originalForm } : emptyForm()
    if (section) original.dataset = section.dataset
    baseline.current = JSON.stringify(original)
    const restored = dashboardDrafts.getPanel(homeKey, id, draftKey)
    openedVersion.current = restored?.baseVersion ?? boardDraft?.baseVersion ?? dashboard.version
    openedDraftVersion.current = restored?.draftVersion ?? (local ? local.draftVersion ?? 0 : shared?.version ?? 0)
    const opened = restored?.form ?? original
    const resolved = section ? { ...opened, dataset: section.dataset, timezone: '' } : opened
    openForm(resolved)
    setEditingCondition(null)
    setPendingArray(undefined)
    setRenaming(undefined)
    setPicker(undefined)
    setSourceDraft(resolved.dataset)
    setSourceOpen(!section && !resolved.dataset)
    setProblem('')
  }, [dashboard, body, editing, section, sectionId, homeKey, id, panelId, draftKey, address, boardDraft?.baseVersion,
    shared?.version, sharedQuery.isSuccess, local, originalForm, openForm])

  const datasetsQuery = useDashboardDatasets(homeKey, sourceOpen)
  const datasets = datasetsQuery.data ?? []
  const shapeQuery = useQuery({
    queryKey: ['dataset-shape', homeKey, form?.dataset ?? '', 'metadata'],
    queryFn: () => api.datasetShape(form!.dataset, { group: homeKey, expressions: true }),
    enabled: Boolean(form?.dataset),
  })
  const shape = shapeQuery.data?.dataset
  const membershipSupported = Boolean(shapeQuery.data?.sqlFunctions?.some((one) => one.name === 'array_contains'))
  const timeBucketingSupported = Boolean(shapeQuery.data?.sqlFunctions?.some((one) => one.name === 'date_trunc'))
  const weekStartSupported = ['date_add', 'date_sub'].every((fn) => shapeQuery.data?.sqlFunctions?.some((one) => one.name === fn))
  const percentilesSupported = shapeQuery.data?.sqlFunctions?.some((one) => one.name === 'percentile') ?? true
  const numericFunctions = fieldAggregations(true, shapeQuery.data?.sqlFunctions)
  const countFunctions = fieldAggregations(false, shapeQuery.data?.sqlFunctions)
  const fieldCount = countFunctions.includes('count')
  const elementGrain = Boolean(form?.expandArrays?.length)
  const mapScope = `${address}:${form?.dataset ?? ''}`
  const mapKeys = useMemo(() => {
    const paths = form ? [
      ...form.rows.map((one) => one.split('@')[0]),
      ...form.columns.map((one) => one.split('@')[0]),
      ...form.measures.map(measureBase),
      ...form.filters.map((one) => one.field),
      ...(form.expandArrays ?? []),
      form.display.compare?.timeField ?? '',
    ] : []
    if (mapPaths.scope === mapScope) paths.push(...mapPaths.paths)
    return mapKeysOf(paths)
  }, [form, mapPaths, mapScope])
  const expandArrays = form?.expandArrays
  const catalog = useMemo(() => buildFieldCatalog(shape?.columns ?? [], {
    keys: mapKeys, mapSupported: Boolean(shape?.mapLookup), membershipSupported, expanded: expandArrays ?? [],
  }), [shape, mapKeys, membershipSupported, expandArrays])
  const columns = useMemo(() => catalogColumns(catalog), [catalog])
  const fieldsByName = useMemo(() => new Map(columns.map((column) => [column.name, column])), [columns])
  const filterableColumns = columns.filter((column) => column.filter && (isScalarField(column.type) || column.type === 'array'))

  // A column can be offered as both a dimension and an aggregate, such as Group by quantity and Sum of quantity.
  const aggregateOnly = shape?.resultMode === 'aggregate'
  const countOnly = countStarOnly(shapeQuery.data?.sqlFunctions)
  const dimensions = columns.filter((one) => one.show && one.type !== 'array')
  const measures = shape?.measures ?? []
  const dataDefinitions = shape?.dataDefinitions ?? []
  // Nothing until the panel is known: drawing every slot first and narrowing after is a page that
  // rearranges itself in front of the reader.
  const slots = form ? editorSlots(form.kind) : null
  const methodsFor = (column: DatasetColumnShape) => {
    if (!column.aggregate || !isScalarField(column.type)) return []
    if (elementGrain && !arrayParents(column.name).length) return fieldCount ? [DISTINCT_COUNT] : []
    return column.type === 'number' ? numericFunctions : countFunctions
  }
  const boxplotFields = columns.filter((one) => percentilesSupported && one.aggregate && one.type === 'number' &&
    (!elementGrain || arrayParents(one.name).length))

  const conditionSummary = (one: PanelFilter) => {
    const name = fieldLabel(one.field)
    const op = t(OP_TEXT[one.op])
    // A condition with nothing filled in filters nothing, and a line that reads `amount equals`
    // with nothing after it claims otherwise. The dash says the value is missing.
    const end = (value?: string) => (value ?? '') || '—'
    if (one.op === 'range') {
      const empty = (one.values[0] ?? '') === '' && (one.values[1] ?? '') === ''
      return empty
        ? `${name} ${op} —`
        : `${name} ${op} ${end(one.values[0])} – ${end(one.values[1])}`
    }
    if (one.op === 'last') {
      const span = (one.values[0] ?? 'now-7d').replace('now-', '')
      const parsed = parseSpan(span)
      const label = LAST_SPAN_TEXT[span] ? t(LAST_SPAN_TEXT[span]) : parsed ? `${parsed.count} ${t(units[parsed.unit])}` : span
      return `${name} ${op} ${label}`
    }
    if (one.op === 'weekday') {
      const label = one.values.join() === weekdays.join() ? t('dashboards.weekDaysOnly')
        : one.values.join() === weekend.join() ? t('dashboards.weekendOnly')
          : one.values.length === 7 ? t('dashboards.weekAll') : one.values.map((day) => t(dayNames[day])).join(', ')
      return `${name} · ${label}`
    }
    const column = fieldsByName.get(one.field)
    const type = column?.type === 'array' ? column.element?.type : column?.type
    const values = one.values.map((value) => filterValueLabel(value, type, t))
    return `${name} ${op} ${values.join(', ')}`
  }

  // The chip being dragged within its own slot, and where it would land.
  const [dragChip, setDragChip] = useState<{ where: 'rows' | 'columns' | 'measures'; at: number } | null>(
    null,
  )
  const moveChip = (where: 'rows' | 'columns' | 'measures', from: number, to: number) => {
    if (!form || from === to) return
    const next = form[where].filter(Boolean)
    const [moved] = next.splice(from, 1)
    next.splice(to, 0, moved)
    patch({ [where]: next })
  }

  const [editingCondition, setEditingCondition] = useState<{ at?: number; filter: PanelFilter } | null>(null)
  const addConditionButton = useRef<HTMLButtonElement>(null)

  const foldScope = `${form?.dataset ?? ''}:${needle.trim()}`
  const [fieldSection, setFieldSection] = useState<{ dataset: string; query: string; kind: FieldGroup | null }>()
  const [branches, setBranches] = useState<{ scope: string; open: Record<string, boolean> }>({ scope: '', open: {} })

  const [tab, setTab] = useState<'chart' | 'content' | 'compare' | 'style'>('chart')

  const [dragging, setDragging] = useState<
    { name: string; kind: 'dimension' | 'measure' | 'column' | 'filterable' } | { kind: 'definitionFilter'; definition: DatasetDefinitionMetadata } | null>(
    null,
  )

  const conditionField = filterableColumns.find((one) => one.name === editingCondition?.filter.field)
  const addCondition = (field?: string, trigger = addConditionButton.current) => {
    const chosen = field ? filterableColumns.find((one) => one.name === field) : filterableColumns[0]
    if (!form || !chosen && !availableConditions.length) return
    trigger?.focus({ preventScroll: true })
    setEditingCondition({ filter: { field: chosen?.name ?? '', op: opsFor(chosen)[0], values: [] } })
  }

  const fieldOf = (name: string) => fieldsByName.get(name)

  const saveCondition = () => {
    if (!form || !editingCondition) return
    const { at, filter } = editingCondition
    const filters = at === undefined ? [...form.filters, filter]
      : form.filters.map((one, index) => index === at ? filter : one)
    patch({ filters })
    setEditingCondition(null)
  }

  const removeCondition = (at: number) => {
    if (!form) return
    setEditingCondition(null)
    patch({ filters: form.filters.filter((_, index) => index !== at) })
    requestAnimationFrame(() => addConditionButton.current?.focus({ preventScroll: true }))
  }

  const label = useCallback(
    (one?: { labels?: Record<string, string>; name: string }) =>
      one ? fieldDisplayName(one, shape?.defaultLocale ?? 'en', locale) : '',
    [locale, shape?.defaultLocale],
  )
  const fieldLabel = useCallback((name: string) => {
    const column = fieldsByName.get(name)
    return column && !isNestedField(name) ? label(column) : fieldPathLabel(shape, name, label)
  }, [fieldsByName, shape, label])
  const displayedDetails = fieldDetails?.dataset === form?.dataset ? fieldDetails : undefined

  const patch = (next: Partial<PanelForm>, group?: string) => setForm((current) => {
    if (!current) return current
    const form = { ...current, ...next }
    return next.rows || next.columns || next.measures ? distinctSlotKeys(form, current) : form
  }, group)

  const moveDimension = (name: string, to: 'rows' | 'columns') => {
    if (!form) return
    if (to === 'columns') {
      if (form.rows.length <= 1) return
      return patch({
        rows: form.rows.filter((one) => one !== name),
        columns: [...form.columns.filter((one) => one !== name), name],
      })
    }
    patch({
      columns: form.columns.filter((one) => one !== name),
      rows: [...form.rows.filter((one) => one !== name), name],
    })
  }

  // A grain rewrites the dimension in place: one column, one axis, one of several pictures of it.
  const setGrain = (where: 'rows' | 'columns', at: number, unit: string) => {
    if (!form) return
    const [column] = form[where][at].split('@')
    const next = [...form[where]]
    next[at] = unit ? `${column}@${unit}` : column
    patch({ [where]: next })
  }

  const placeDimension = (name: string, where: 'rows' | 'columns') => {
    if (!form || !dimensions.some((one) => one.name === name)) return
    const same = (one: string) => one.split('@')[0] === name
    if (form[where].some(same)) return
    const level = [...form.rows, ...form.columns].find(same) ?? name
    if (where === 'columns' && form.rows.length === 1 && same(form.rows[0])) return
    patch({
      rows:
        where === 'rows'
          ? [...form.rows.filter((one) => !same(one)), level]
          : form.rows.filter((one) => !same(one)),
      columns:
        where === 'columns'
          ? [...form.columns.filter((one) => !same(one)), level]
          : form.columns.filter((one) => !same(one)),
    })
  }

  const rawChart = form?.kind === 'scatter' || form?.kind === 'histogram'
  const acceptsMetricDefinition = !elementGrain && !rawChart && form?.kind !== 'boxplot'
  const oneMeasure = form?.kind === 'number' || form?.kind === 'histogram' || Boolean(form && SLOTS[form.kind].series === 1)

  const addMeasure = (name: string) => {
    if (!form) return
    const definition = definitionMeasureName(name)
    if (definition && (!acceptsMetricDefinition || form.measures.some((spec) => definitionMeasureName(spec) === definition))) return
    if (elementGrain && !supportsElementGrain(name)) return
    if (form.kind === 'scatter' || form.kind === 'histogram') name = `col:${measureBase(name)}`
    // A scatter plots columns, so the column is what goes in — `sum:amount` would be one point.
    if (form.measures.includes(name)) return
    // One number for the kinds that draw one: picking a second replaces the first rather than doing
    // nothing, which is what a click that seems ignored is.
    if (form.kind === 'boxplot' && !boxplotFields.some((column) => column.name === measureBase(name))) return
    if (oneMeasure) return setForm(withMeasures(form, [name]))
    if (!canAddMeasure) return
    setForm(withMeasures(form, [...form.measures.filter(Boolean), name]))
  }

  const selectedKind = (kind: PanelForm['kind']) => {
    setForm((current) => {
      if (!current || kind === current.kind) return current
      const isRaw = (value: PanelForm['kind']) => value === 'scatter' || value === 'histogram'
      // A box plot specifies a source column, never an aggregation for the next chart.
      const keep = current.kind !== 'boxplot' && isRaw(current.kind) === isRaw(kind)
      const single = kind === 'number' || kind === 'histogram' || SLOTS[kind].series === 1
      const compatible = kind === 'boxplot'
        ? current.measures.filter((spec) => measureFn(spec) && boxplotFields.some((column) => column.name === measureBase(spec)))
          .map((spec) => `col:${measureBase(spec)}`)
        : keep ? current.measures : []
      const measures = single ? compatible.slice(0, 1) : compatible
      return { ...withMeasures(current, measures), kind, seriesTypes: undefined,
        ...(kind === 'boxplot' || !editorSlots(kind).rows ? { order: undefined, limit: undefined } : {}) }
    })
  }

  const openSource = () => {
    if (!form || section) return
    setSourceDraft(form.dataset)
    setSourceOpen(true)
  }

  const cancelSource = () => {
    if (!form?.dataset && !editing) navigate(returnToBoard, { replace: true })
    else setSourceOpen(false)
  }

  const applySource = () => {
    if (!form || section || !sourceDraft) return
    if (sourceDraft !== form.dataset) {
      const next = emptyForm(sourceDraft)
      // The first source opens the editor. Later source switches can be undone.
      const choose = form.dataset ? setForm : openForm
      choose({ ...next, title: form.title, defaultLocale: form.defaultLocale })
      setNeedle('')
      setPendingMap(undefined)
      setPendingArray(undefined)
    }
    setSourceOpen(false)
  }

  const expandedCountLabel = t((expandArrays?.length ?? 0) > 1 ? 'dashboards.expandedRowCount' : 'dashboards.elementCount')
  const rowCountLabel = t('dashboards.rowCount')
  const measureLabel = (spec: string) => {
    if (spec === EXPANDED_COUNT) return expandedCountLabel
    if (spec === ROW_COUNT) return rowCountLabel
    const definition = definitionMeasureName(spec)
    if (definition) return label(dataDefinitions.find((one) => one.name === definition)) || definition
    const name = measureBase(spec)
    return measureFn(spec) ? fieldLabel(name) : label(measures.find((one) => one.name === name)) || fieldLabel(name)
  }

  const onRight = (value: PanelForm, at: number) =>
    value.rightAxis.includes(measureKey(value.measures[at], value.measureAliases))

  const toggleAxis = (at: number) => {
    if (!form) return
    const key = measureKey(form.measures[at], form.measureAliases)
    patch({
      rightAxis: form.rightAxis.includes(key)
        ? form.rightAxis.filter((one) => one !== key)
        : [...form.rightAxis, key],
    })
  }

  const question = useMemo(() => {
    if (!form) return undefined
    const comparable = originalForm && { ...originalForm, dataset: section?.dataset ?? originalForm.dataset }
    return comparable && editing?.question && panelQueryShape(form) === panelQueryShape(comparable) ? editing.question : buildQuestion(form)
  }, [form, originalForm, editing?.question, section?.dataset])
  const viz = useMemo(() => form ? figure(form, originalForm && panelSlotShape(form) === panelSlotShape(originalForm) ? editing?.viz : undefined) : undefined,
    [form, originalForm, editing?.viz])
  const appliedConditions = effectiveConditions(section?.definitionFilters, form?.definitionFilters)
  const required = metricRequirements(dataDefinitions, form?.measures.map(definitionMeasureName) ?? [], appliedConditions)
  const ready = !required.length && form !== null && formReady(form) &&
    (!aggregateOnly || form.kind === 'boxplot' || form.measures.some((spec) => spec && measureFn(spec) !== 'col'))
  const styled = form !== null && hasStyle(form.kind)
  const keysOfAnswer = useMemo(() => question?.select.map(({ key }) => key) ?? [], [question])
  const declaredLabels = useMemo(() => fieldLabelsOf(shape, question), [shape, question])
  const displayLabels = useMemo(() => fieldLabelsOf(shape, question, { semantic: true }), [shape, question])
  const shownName = (key: string, fallback = key) =>
    outputLabel(form?.labels?.[key], declaredLabels[key], locale, form?.defaultLocale, shape?.defaultLocale) ?? fallback
  const outputName = (key: string, language: Locale = locale) =>
    outputLabel(form?.labels?.[key], displayLabels[key], language, form?.defaultLocale, shape?.defaultLocale) ?? key
  const defaultFieldName = (key: string, language: Locale, own?: Localized, fallback = key) =>
    outputLabel(own, declaredLabels[key], language, form?.defaultLocale, shape?.defaultLocale) ?? fallback
  // One boxplot slot produces several percentiles. The median carries its label.
  const boxplotLabelKey = form?.kind === 'boxplot'
    ? question?.select.find(({ expr }) => expr.fn === 'percentile' && expr.args?.[1]?.value === '0.5')?.key : undefined
  const selectedMeasureKey = (spec: string) => boxplotLabelKey ?? measureKey(spec, form?.measureAliases)
  const chipID = (slot: 'rows' | 'columns' | 'measures', spec: string) => `${renameId}-${slot}-${encodeURIComponent(spec)}`
  const renameField = (key: string, trigger: string, fallback: string) =>
    setRenaming({ key, trigger, original: fallback, name: form?.labels?.[key] })
  const renameOption = (key: string, trigger: string, fallback: string): MenuItem => ({
    label: t('dashboards.renameField'),
    onSelect: () => renameField(key, trigger, fallback),
  })
  const closeRename = () => {
    const trigger = renaming?.trigger
    setRenaming(undefined)
    if (trigger) requestAnimationFrame(() => document.getElementById(trigger)?.focus())
  }
  const saveFieldNames = (value: Localized | undefined) => {
    if (!form || !renaming) return
    const key = renaming.key
    if (value !== undefined) {
      patch({ labels: { ...form.labels, [key]: value } })
    } else {
      const next = { ...form.labels }
      delete next[key]
      patch({ labels: Object.keys(next).length > 0 ? next : undefined })
    }
    closeRename()
  }
  const isNumeric = (key: string) => {
    if (!form) return false
    const entry = (question?.select ?? []).find(
      (one) => one.key === key,
    )
    if (!entry?.expr) return false
    if (entry.expr.kind === 'definition' || entry.expr.kind === 'call' && !dimensionFieldOf(entry.expr)) return true
    if (measures.some((one) => one.name === entry.expr?.name)) return true
    const group = question?.group ?? []
    const grouped = group.some(
      (at) => question?.select[at - 1]?.key === key,
    )
    return !grouped && fieldOf(fieldPathOf(entry.expr) ?? '')?.type === 'number'
  }
  const numericKeys = keysOfAnswer.filter(isNumeric)
  const grouped = question?.group?.map((index) => dimensionFieldOf(question.select[index - 1]?.expr)) ?? []
  const compareTimes = filterableColumns.filter((one) => one.time && one.type !== 'time' && !arrayParents(one.name).length)
    .map((one) => {
      const bucket = grouped.find((field) => field?.path === one.name)
      return { value: one.name, text: fieldLabel(one.name), grain: bucket && (bucket.grain || 'day') }
    })
  const canCompare = form && displaySlots(form.kind).compare && compareTimes.length > 0 && numericKeys.length > 0
  const shownTab = (tab === 'style' && !styled || tab === 'compare' && !canCompare) ? 'chart' : tab
  const patchDisplay = (next: Partial<PanelForm['display']>) =>
    setForm((current) => (current ? { ...current, display: { ...current.display, ...next } } : current))

  // The preview is the panel itself, drawn by the same card a dashboard draws. It is rebuilt only
  // when what it asks has changed: a new object per render makes the card re-ask for the same answer,
  // which on a warehouse is a query nobody typed.
  const preview: DashboardPanel | null = useMemo(
    () =>
      form && ready && viz
      ? {
          id: 'preview',
          x: 0,
          y: 0,
          w: 12,
          h: 8,
          dataset: form.dataset,
          question,
          viz,
          title: trimLocalizedValue(form.title),
          filters: form.filters,
          ...(form.timezone ? { timezone: form.timezone } : {}),
          ...(form.format ? { format: form.format } : {}),
          ...(form.labels ? { labels: form.labels } : {}),
          ...(form.defaultLocale ? { defaultLocale: form.defaultLocale } : {}),
        }
      : null,
    [form, ready, question, viz],
  )

  const previewFilters = useMemo(() => {
    const filters = section?.filters ?? []
    const members = (body?.panels ?? []).filter((panel) => panel.id !== editing?.id)
    if (section && preview) members.push({ ...preview, section: section.id })
    const starts = section && groupCalendars([section], members)
    return groupConditions(filters, { ...defaultsOf(filters, new Date(), starts), ...readFilters(params, filters) })
  }, [section, body?.panels, editing?.id, params, preview])

  // Nothing is awaited here: applying a panel is a write to memory and a route change, so there is no
  // moment in between for the button to say it is working on it.
  const apply = () => {
    if (!dashboard || !body || !form || !ready || !viz || (sectionId && !section)) return
    if (!editing && body.panels.length >= PANEL_LIMIT) return setProblem(t('datasets.analysisFull'))
    setProblem('')
    try {
      // The panel's own id, not the dashboard's: the two are both called `id` in this page's scope,
      // and using the wrong one saved a panel onto a dashboard that does not exist.
      press(editing ? 'panel.update' : 'panel.create')
      const panelID = editing?.id ?? newID()
      const members = body.panels.filter((one) => one.section === section?.id)
      const position = editing ?? panelPosition(members, form.kind === 'number' ? 3 : 6,
        form.kind === 'number' ? 4 : form.kind === 'table' ? 6 : 7, body.grid.columns)
      const built: DashboardPanel = {
        id: panelID,
        x: position.x, y: position.y, w: position.w, h: position.h,
        ...(section ? { section: section.id } : { dataset: form.dataset }),
        question,
        viz,
        // The display can derive a title in the reader's language when the author leaves it blank.
        title: trimLocalizedValue(form.title),
        ...(form.filters.length ? { filters: form.filters } : {}),
        ...(form.format ? { format: form.format } : {}),
        ...(form.timezone ? { timezone: form.timezone } : {}),
        // What each column is called is the panel's own, and it was dropped on every edit before.
        ...(form.labels ? { labels: form.labels } : {}),
        ...(form.defaultLocale ? { defaultLocale: form.defaultLocale } : {}),
      }
      const panels = editing
        ? body.panels.map((one) => (one.id === editing.id ? built : one))
        : [...body.panels, built]
      const updatedBody = parseDashboardBody({ ...body, panels })
      dashboardDrafts.set(homeKey, id, {
        name: boardDraft?.name ?? dashboard.name,
        description: boardDraft?.description ?? dashboard.description,
        body: updatedBody,
        baseVersion: openedVersion.current,
        draftVersion: openedDraftVersion.current,
      })
      dashboardDrafts.clearPanel(homeKey, id, draftKey)
      navigation.afterSave(returnToBoard)
    } catch (error) {
      setProblem(error instanceof Error ? error.message : String(error))
    }
  }

  if (dashboardQuery.isError || sharedQuery.isError || dashboard?.canEdit === false ||
      dashboard && (dashboard.canEdit !== true || sharedQuery.isSuccess) && ((panelId && !editing) || (sectionId && !section))) {
    return <main className="wb-main">
      <PageHead><h1 className="wb-page-title">{t('dashboards.exploreEdit')}</h1></PageHead>
      <div className="content"><p className="field-error">{dashboardQuery.error?.message ?? sharedQuery.error?.message ?? t('dashboards.notFound')}</p>
        <Button onClick={() => { void dashboardQuery.refetch(); if (dashboard?.canEdit) void sharedQuery.refetch() }}>{t('common.retry')}</Button>
        <Button variant="ghost" onClick={() => navigate(returnToBoard)}>{t('dashboards.returnToBoard')}</Button>
      </div>
    </main>
  }
  if (dashboardQuery.isPending || !dashboard || !form || openedAddress.current !== address) {
    return <main className="wb-main">
      <PageHead><h1 className="wb-page-title">{t('dashboards.exploreNew')}</h1></PageHead>
      <div className="panel-loading"><Spinner /></div>
    </main>
  }

  // What the source can feed: a grid needs two things to cross, a scatter two raw numbers, a
  // histogram or a box one raw number, an axis one thing to name a row by. Before the source is
  // known nothing is greyed.
  // A raw number is one a reader may see row by row: shown, and a number. The platform refuses raw
  // values of any other column, so a kind that reads them is only offered where one exists.
  const rawNumbers = dimensions.filter((one) => one.type === 'number')
  const namers = dimensions.length
  const kindFits = (kind: PanelForm['kind']) => {
    if (!shape) return true
    if (requiresColumns(kind)) return namers >= 2
    if (kind === 'scatter') return !aggregateOnly && rawNumbers.length >= 2
    if (kind === 'histogram') return !aggregateOnly && rawNumbers.length >= 1
    if (kind === 'boxplot') return boxplotFields.length >= 1
    if (SLOTS[kind].x) return namers >= 1
    return true
  }
  const needleLower = needle.trim().toLocaleLowerCase(locale)
  const localeOfFields = shape?.defaultLocale ?? 'en'
  const matches = (...values: string[]) => values.some((value) => value.toLocaleLowerCase(locale).includes(needleLower))
  const countSpec = elementGrain ? EXPANDED_COUNT : ROW_COUNT
  const countLabel = elementGrain ? expandedCountLabel : rowCountLabel
  const showCount = Boolean(shape) && !rawChart && form.kind !== 'boxplot'
  const columnsFor = (role: ColumnRole) => fieldsForRole(catalog, role, (field) => field.key ? matches(field.key.value, field.path)
    : fieldNodeMatches(field.node, needle, localeOfFields, locale, t))
  const columnGroups = { dimension: columnsFor('dimension'), aggregatable: columnsFor('aggregatable'), filterable: columnsFor('filterable') }
  const matchingMeasures = measures.filter((one) => measureMatches(measureFromShape(one), needleLower, locale))
  const matchingDefinitions = dataDefinitions.filter((one) => matches(one.name, label(one), one.description, one.expression))
  const savedConditions = matchingDefinitions.filter((one) => one.kind === 'filter')
  const localMetrics = matchingDefinitions.filter((one) => one.kind === 'metric')
  const fieldSections: { kind: FieldGroup; label: MessageKey; hasFields: boolean }[] = [
    { kind: 'dimension', label: fieldUsageLabels.dimension, hasFields: columnGroups.dimension.length > 0 },
    { kind: 'aggregatable', label: fieldUsageLabels.aggregatable, hasFields: columnGroups.aggregatable.length > 0 || showCount && matches(countLabel) },
    { kind: 'measure', label: 'datasets.tabMeasures', hasFields: matchingMeasures.length > 0 },
    { kind: 'definitions', label: 'dashboards.fieldGroupDefinitions', hasFields: localMetrics.length > 0 },
    { kind: 'filterable', label: 'dashboards.fieldGroupFilters', hasFields: savedConditions.length > 0 || columnGroups.filterable.length > 0 },
  ]
  const currentFieldSection = fieldSection?.dataset === form.dataset ? fieldSection : undefined
  const expandedFieldGroup = currentFieldSection?.query === needleLower ? currentFieldSection.kind
    : fieldSections.find((group) => group.kind === currentFieldSection?.kind && group.hasFields)?.kind
      ?? fieldSections.find((group) => group.hasFields)?.kind ?? 'dimension'
  const hasDefinition = (definition: DatasetDefinitionMetadata) => definition.kind === 'metric'
    ? form.measures.some((spec) => definitionMeasureName(spec) === definition.name)
    : appliedConditions.includes(definition.name)

  const availableConditions = dataDefinitions.filter((one) => one.kind === 'filter' && !hasDefinition(one))
  const definitionMetricSpec = (name: string) => newDefinitionMeasure(name, new Set([
    ...columns.map((one) => one.name), ...measures.map((one) => one.name), ...keysOfAnswer,
  ]))

  const addDefinition = (definition: DatasetDefinitionMetadata) => {
    if (hasDefinition(definition)) return
    if (definition.kind === 'metric') {
      addMeasure(definitionMetricSpec(definition.name))
      return
    }
    patch({ definitionFilters: [...(form.definitionFilters ?? []), { name: definition.name }] })
  }

  const selectedMeasures = form.measures.filter(Boolean)
  // A box plot, for example, produces five output columns from a single field menu.
  const namedInSlots = new Set([
    ...(slots?.rows ? form.rows : []).map((name) => dimensionKey(name, form.dimensionAliases)),
    ...(slots?.columns ? form.columns : []).map((name) => dimensionKey(name, form.dimensionAliases)),
    ...(slots?.measures ? selectedMeasures : []).map(selectedMeasureKey),
  ])
  const extraOutputs = keysOfAnswer.filter((key) => !namedInSlots.has(key))
  const canAddMeasure = oneMeasure || selectedMeasures.length < (form.kind === 'scatter' ? 2 : countOnly ? 1 : Infinity)

  const selectedSpecs = new Set(selectedMeasures)
  const byColumn = new Map<string, FieldChoice>()
  if (canAddMeasure) {
    if (rawChart || form.kind === 'boxplot') {
      // A box plot has a single source column. buildQuestion generates its five percentiles.
      for (const { name } of rawChart ? rawNumbers : boxplotFields) {
        if (selectedMeasures.some((spec) => measureBase(spec) === name)) continue
        byColumn.set(name, { name, label: fieldLabel(name), onSelect: () => addMeasure(`col:${name}`) })
      }
    } else {
      for (const column of columns) {
        const name = column.name
        const methods = methodsFor(column).filter((fn) => !selectedSpecs.has(`${fn}:${name}`))
        if (!methods.length) continue
        byColumn.set(name, { name, label: fieldLabel(name), group: t('dashboards.aggregateFields'), methods,
          onAggregate: (fn) => addMeasure(`${fn}:${name}`) })
      }
    }
  }
  const chooseColumn = (choice: FieldChoice, anchor: HTMLButtonElement, sidebar = false) => {
    if ('onSelect' in choice) choice.onSelect()
    else setPicker(picker?.anchor === anchor ? undefined : { slot: 'measures', field: choice.name, anchor, sidebar })
  }

  const addFieldAction = (name: string, onAdd?: (trigger: HTMLButtonElement) => void, selected = false, aggregate?: string) => {
    const open = Boolean(aggregate && picker?.sidebar && picker.field === aggregate)
    return onAdd ? <IconButton type="button" className="wb-explore-field-action" label={t('dashboards.addFieldNamed', { name })}
      aria-haspopup={aggregate ? 'dialog' : undefined} aria-expanded={aggregate ? open : undefined} aria-controls={open ? pickerId : undefined}
      onClick={(event) => {
        const trigger = event.currentTarget
        const field = trigger.previousElementSibling
        onAdd(trigger)
        requestAnimationFrame(() => {
          if (!trigger.isConnected && field instanceof HTMLButtonElement) field.focus({ preventScroll: true })
        })
      }}><PlusIcon size={14} /></IconButton>
      : selected ? <span className="wb-explore-field-used" title={t('dashboards.fieldAdded', { name })}>
        <CheckIcon size={14} /><span className="wb-visually-hidden">{t('dashboards.fieldAdded', { name })}</span>
      </span> : null
  }

  const catalogEntry = (name: string, title: string, inspect: () => void, drag: typeof dragging) =>
    <button type="button" className="wb-explore-field" title={title} aria-haspopup="dialog"
      draggable={drag !== null} onDragStart={() => setDragging(drag)} onDragEnd={() => setDragging(null)} onClick={inspect}>
      <span className="wb-explore-field-name">{name}</span>
    </button>

  const selectedPaths = {
    filterable: form.filters.map((one) => one.field),
    dimension: rawChart ? form.measures.map(measureBase) : [...form.rows, ...form.columns].map((one) => one.split('@')[0]),
    aggregatable: form.measures.filter((one) => form.kind === 'boxplot' || measureFn(one) && measureFn(one) !== 'col').map(measureBase),
  }
  const toggleBranch = (key: string, open: boolean) => setBranches((current) => ({ scope: foldScope,
    open: { ...(current.scope === foldScope ? current.open : {}), [key]: open },
  }))
  const applyArrayChange = (path: string, role?: ColumnRole) => {
    const change = arrayGrainChange(form, path)
    setForm(change.next)
    if (!change.removing && role) toggleBranch(`${role}:${path}`, true)
    setPendingArray(undefined)
  }
  const requestArrayChange = (path: string, role?: ColumnRole) => {
    const change = arrayGrainChange(form, path)
    let skipWarning = false
    try { skipWarning = localStorage.getItem(ARRAY_WARNING_PREF) === '1' } catch { /* storage is optional */ }
    const warn = change.multiplies && !skipWarning
    if (warn || change.dropsSelections) setPendingArray({ path, role, warn, remember: false })
    else applyArrayChange(path, role)
  }
  const arrayChange = pendingArray ? arrayGrainChange(form, pendingArray.path) : undefined
  const arrayOptions = unexpandedArrays(catalog).map(({ path }) => ({
    label: fieldLabel(path), onSelect: () => requestArrayChange(path),
  }))
  const renderColumn = ({ path, node, root, column, depth, key: mapKey, children, lookup, array }: CatalogField, role: ColumnRole): ReactNode => {
    const name = mapKey ? `[${mapKey.type === 'text' ? JSON.stringify(mapKey.value) : mapKey.value}]`
      : node.role === 'element' ? t('dashboards.arrayElement') : label(column)
    const inScope = arrayParents(path).every((parent) => expandArrays?.includes(parent))
    const inspect = () => setFieldDetails({ dataset: form.dataset, root, node })
    const title = fieldTooltip(mapKey ? fieldLabel(path) : name, path)
    const inset = { paddingInlineStart: `min(${depth * 20}px, 3.75rem)` }
    if (children.length || lookup || array) {
      const key = `${role}:${path}`
      const picking = pendingMap?.scope === mapScope && pendingMap.path === path && pendingMap.role === role
      const opened = (branches.scope === foldScope ? branches.open[key] : undefined) ??
        Boolean(array?.expanded || needleLower || selectedPaths[role].some((field) => field.startsWith(`${path}.`) || field.startsWith(`${path}[`)))
      return <div key={path} role={mapKey ? 'group' : undefined} aria-label={mapKey ? fieldLabel(path) : undefined}>
        <div className="wb-explore-field-row" style={inset}>
          {children.length ? <IconButton type="button" className="wb-explore-field-branch"
            label={t('datasets.toggleFieldChildren', { name })} aria-expanded={opened} onClick={() => toggleBranch(key, !opened)}>
            <ChevronDownIcon size={12} />
          </IconButton> : null}
          {catalogEntry(name, title, inspect, null)}
          {lookup && inScope ? <IconButton type="button" label={t('dashboards.mapAddKeysFor', { name: fieldLabel(path) })}
            aria-haspopup="dialog" aria-expanded={picking} aria-controls={picking ? mapPickerId : undefined}
            onClick={(event) => setPendingMap(picking ? undefined : {
              scope: mapScope, path, role, type: lookup.type, list: lookup.list, anchor: event.currentTarget,
            })}>
            <KeyIcon size={14} />
          </IconButton> : null}
          {array && inScope && !array.expanded ? <IconButton type="button" className="wb-explore-field-action"
            label={t('dashboards.arrayAnalyzeFor', { name: fieldLabel(path) })} onClick={() => requestArrayChange(path, role)}>
            <PlusIcon size={14} />
          </IconButton> : null}
          {role === 'filterable' && array?.membership && inScope ? <IconButton type="button"
            label={t('dashboards.arrayMembershipFor', { name: fieldLabel(path) })} aria-haspopup="dialog"
            onClick={(event) => addCondition(path, event.currentTarget)}><FunnelIcon size={14} /></IconButton> : null}
        </div>
        {opened ? children.map((child) => renderColumn(child, role)) : null}
      </div>
    }
    const kind = role === 'aggregatable' || (rawChart && role === 'dimension') ? 'column' : role
    const choice = kind === 'column' && (!rawChart || role === 'dimension') ? byColumn.get(path) : undefined
    const canUse = inScope && fieldsByName.has(path) && (kind === 'filterable' ? column.filter && isScalarField(column.type)
      : kind === 'dimension' ? Boolean(slots?.rows && column.show) : Boolean(choice))
    const active = selectedPaths[role].includes(path)
    const canAdd = canUse && (kind === 'filterable' || !active)
    const displayName = mapKey ? fieldLabel(path) : name
    return <div className="wb-explore-field-row" key={path} style={inset}>
      {catalogEntry(name, title, inspect, canUse && (kind !== 'column' || canAdd) ? { kind, name: path } : null)}
      {addFieldAction(displayName, canAdd ? (trigger) => {
        if (kind === 'filterable') addCondition(path, trigger)
        else if (kind === 'dimension') placeDimension(path, 'rows')
        else if (choice) chooseColumn(choice, trigger, true)
      } : undefined, active, choice && 'methods' in choice ? path : undefined)}
    </div>
  }

  const renderFieldGroup = (kind: FieldGroup) => {
    if (kind === 'measure') return matchingMeasures.map((one) => {
      const name = label(one)
      const selected = form.measures.includes(one.name)
      const canAdd = acceptsMetricDefinition && canAddMeasure && !selected
      return <div className="wb-explore-field-row" key={one.name}>
        {catalogEntry(name, fieldTooltip(name, one.name), () => setFieldDetails({ dataset: form.dataset, measure: measureFromShape(one) }),
          canAdd ? { name: one.name, kind: 'measure' } : null)}
        {addFieldAction(name, canAdd ? () => addMeasure(one.name) : undefined, selected)}
      </div>
    })
    const entries = (kind === 'definitions' ? localMetrics : savedConditions).map((definition) => {
      const name = label(definition)
      const selected = hasDefinition(definition)
      const canAdd = !selected && (definition.kind === 'filter' || acceptsMetricDefinition && canAddMeasure)
      return <div className="wb-explore-field-row" key={definition.name}>
        {catalogEntry(name, definition.description || name, () => setFieldDetails({ dataset: form.dataset, definition }),
          canAdd ? definition.kind === 'filter' ? { kind: 'definitionFilter', definition } : { kind: 'measure', name: definitionMetricSpec(definition.name) } : null)}
        {addFieldAction(name, canAdd ? () => addDefinition(definition) : undefined, selected)}
      </div>
    })
    if (kind === 'definitions') return entries
    return <>
      {kind === 'filterable' && entries.length ? <>
        <div className="wb-explore-subheading">{t('datasets.namedCondition')}</div>
        {entries}
        {columnGroups.filterable.length ? <div className="wb-explore-subheading">{t('datasets.manualCondition')}</div> : null}
      </> : null}
      {kind === 'aggregatable' && showCount && matches(countLabel) ?
        <div className="wb-explore-field-row" role="group" aria-label={countLabel}
          draggable={canAddMeasure && !form.measures.includes(countSpec)}
          onDragStart={() => setDragging({ name: countSpec, kind: 'measure' })} onDragEnd={() => setDragging(null)}>
          <span className="wb-explore-field wb-explore-catalog-label">
            <span className="wb-explore-field-name">{countLabel}</span>
          </span>
          {addFieldAction(countLabel, canAddMeasure && !form.measures.includes(countSpec)
            ? () => addMeasure(countSpec) : undefined, form.measures.includes(countSpec))}
        </div> : null}
      {columnGroups[kind].map((field) => renderColumn(field, kind))}
    </>
  }

  const splitDimensions = dimensions.filter((field) =>
    !form.columns.some((column) => column.split('@')[0] === field.name) &&
    (form.rows.length !== 1 || field.name !== form.rows[0].split('@')[0]))
  const addable = (where: PickerSlot): FieldChoice[] => {
    if (where !== 'measures') {
      const taken = new Set([...form.rows, ...form.columns].map((value) => value.split('@')[0]))
      const available = where === 'columns' ? splitDimensions : dimensions.filter((one) => !taken.has(one.name))
      return available.map(({ name }) => ({ name, label: fieldLabel(name), onSelect: () => {
        placeDimension(name, where)
        if (where === 'columns') {
          const level = form.rows.find((row) => row.split('@')[0] === name) ?? name
          requestAnimationFrame(() => document.getElementById(chipID(where, level))?.focus())
        }
      } }))
    }
    if (!canAddMeasure) return []
    const group = t('datasets.tabMeasures')
    return [
      ...(showCount && !selectedSpecs.has(countSpec) ? [{ group, name: countLabel, label: countLabel, onSelect: () => addMeasure(countSpec) }] : []),
      ...(acceptsMetricDefinition ? measures : []).filter((one) => !selectedSpecs.has(one.name))
        .map((one) => ({ group, name: one.name, label: label(one), onSelect: () => addMeasure(one.name) })),
      ...dataDefinitions.filter((one) => acceptsMetricDefinition && one.kind === 'metric' && !hasDefinition(one))
        .map((one) => ({ group: t('dashboards.fieldGroupDefinitions'), name: one.name, label: label(one), onSelect: () => addDefinition(one) })),
      ...byColumn.values(),
    ]
  }

  const fieldChoices = {
    rows: slots?.rows ? addable('rows') : [],
    columns: slots?.columns ? addable('columns') : [],
    measures: slots?.measures ? addable('measures') : [],
  }
  const addFieldButton = (where: PickerSlot, labelled = false) => {
    const items = fieldChoices[where]
    const hint = t(labelled ? 'dashboards.chooseSplitDimension' : where === 'rows' ? 'dashboards.addRowHint'
      : where === 'columns' ? 'dashboards.addColumnHint' : 'dashboards.addMeasureHint')
    if (!items.length) return labelled ? <span className="wb-explore-slot-empty">{t('dashboards.noMoreFields')}</span> : null
    const open = picker?.slot === where && !picker.sidebar
    const props = {
      'aria-label': hint, 'aria-haspopup': 'dialog' as const, 'aria-expanded': open, 'aria-controls': open ? pickerId : undefined,
      onClick: (event: React.MouseEvent<HTMLButtonElement>) => setPicker(open ? undefined : { slot: where, anchor: event.currentTarget }),
    }
    return labelled ? <Button type="button" size="sm" variant="ghost" className="wb-explore-split-button" {...props}>
      <PlusIcon size={14} />{hint}
    </Button> : <button type="button" className="wb-explore-add" title={hint} ref={where === 'measures' ? measureButton : undefined}
      {...props}><PlusIcon size={14} /></button>
  }

  const showSeries = selectedMeasures.length > 1 && (form.kind === 'bar' || form.kind === 'line' || form.kind === 'area')
  const canMix = form.kind === 'line' || form.kind === 'bar' && (!form.columns.length || !form.stack || form.stack === 'grouped')
  const chooseSeries = (key: string, type: 'bar' | 'line') => {
    const types = { ...form.seriesTypes }
    if (type === form.kind) delete types[key]
    else types[key] = type
    patch({ seriesTypes: Object.keys(types).length ? types : undefined })
  }

  const measureOptions = (name: string, at: number) => {
    const options: MenuItem[] = []
    const additions: MenuItem[] = []
    const column = definitionMeasureName(name) ? undefined : fieldOf(measureBase(name))
    if (column && !rawChart && form.kind !== 'boxplot') {
      const available: string[] = []
      if (form.kind === 'table' && !aggregateOnly && column.show && !form.rows.length && !form.columns.length && selectedMeasures.length === 1) available.push('col')
      available.push(...methodsFor(column))
      for (const fn of available) {
        const spec = `${fn}:${column.name}`
        const checked = name === spec
        const disabled = !checked && selectedMeasures.includes(spec)
        const label = aggregationLabel(fn, t)
        options.push({ label, checked, disabled, onSelect: () => setForm(changeAggregation(form, name, fn)) })
        if (!oneMeasure && canAddMeasure && fn !== 'col' && !checked && !disabled) {
          additions.push({ label, onSelect: () => addMeasure(spec) })
        }
      }
    }
    if (showSeries) {
      options.push({ label: t(onRight(form, at) ? 'dashboards.axisLeft' : 'dashboards.axisRight'), onSelect: () => toggleAxis(at) })
    }
    return { options, additions }
  }

  const columnsScope = `${address}:${form.dataset}`
  const hasColumns = form.columns.length > 0
  const canSplit = splitDimensions.length > 0
  const showColumns = Boolean(slots?.columns && (hasColumns || requiresColumns(form.kind) || canSplit && columnsOpenFor === columnsScope))
  const draggedDimension = dragging?.kind === 'dimension' ? dragging.name : undefined
  const canDropDimension = dimensions.some((one) => one.name === draggedDimension)
  const canDropInColumns = canDropDimension && (form.rows.length !== 1 || form.rows[0].split('@')[0] !== draggedDimension)
  const draggedColumn = dragging?.kind === 'dimension' || dragging?.kind === 'column' ? byColumn.get(dragging.name) : undefined
  const canDropMeasure = dragging?.kind === 'measure' || Boolean(draggedColumn)
  const splitControl = slots?.columns && canSplit && !requiresColumns(form.kind) && !hasColumns ?
    <Button size="sm" variant="ghost" className="wb-explore-split-button" data-drop={!showColumns && canDropInColumns || undefined}
      aria-controls={columnsSlotId} aria-expanded={showColumns} title={t('dashboards.columnsHint')}
      onClick={() => setColumnsOpenFor(showColumns ? '' : columnsScope)}
      onDragOver={(event) => {
        if (showColumns || !canDropInColumns) return
        event.preventDefault()
        event.stopPropagation()
        event.dataTransfer.dropEffect = 'copy'
      }}
      onDrop={(event) => {
        if (showColumns || !canDropInColumns || !draggedDimension) return
        event.preventDefault()
        event.stopPropagation()
        placeDimension(draggedDimension, 'columns')
        setDragging(null)
      }}>
      <ChevronDownIcon size={14} />{t('dashboards.splitByDimension')}
    </Button> : null

  // One axis of the sheet: the side, or the top. Both are chips of the same kind; the menu on a chip
  // is where its grain is chosen and where it moves across.
  const axisSlot = (where: 'rows' | 'columns', canDropHere: boolean, labelledBy?: string) => (
    <div
      className="wb-explore-slot"
      role="group"
      aria-labelledby={labelledBy}
      data-drop={canDropHere ? '' : undefined}
      onDragOver={(event) => {
        if (!canDropHere) return
        event.preventDefault()
        event.dataTransfer.dropEffect = 'copy'
      }}
      onDrop={(event) => {
        if (!canDropHere || !draggedDimension) return
        event.preventDefault()
        placeDimension(draggedDimension, where)
        setDragging(null)
      }}
    >
      <span
        className="wb-explore-slot-name"
        id={labelledBy}
        title={where === 'columns' ? t('dashboards.columnsHint') : undefined}
      >
        {t(where === 'rows' ? 'dashboards.rows' : 'dashboards.columns')}
      </span>
      <div className="wb-explore-chips">
        {form[where].map((name, at) => {
          const [column, grain] = name.split('@')
          const field = fieldOf(column)
          const key = dimensionKey(name, form.dimensionAliases)
          const trigger = chipID(where, name)
          const original = fieldLabel(column)
          const nameOf = shownName(key, original)
          const choices: MenuItem[] = [renameOption(key, trigger, original)]
          const grains = field?.time && timeBucketingSupported ? GRAIN_CHOICES[field.type] ?? [] : []
          if (grain || grains.length) choices.push(...['', ...grains].map((unit) => ({
            label: t(GRAINS[unit as keyof typeof GRAINS] ?? 'dashboards.grainRaw'),
            checked: (grain ?? '') === unit,
            onSelect: () => setGrain(where, at, unit),
          })))
          if (where === 'columns' || (slots?.columns && form.rows.length > 1)) {
            choices.push({
              label: t(where === 'rows' ? 'dashboards.moveToColumns' : 'dashboards.moveToRows'),
              onSelect: () => moveDimension(name, where === 'rows' ? 'columns' : 'rows'),
            })
          }
          const summary = <>
            <span className="wb-explore-chip-label" title={fieldTooltip(nameOf, column)}>{nameOf}</span>
            {grain ? <span className="wb-explore-chip-grain">{t(GRAINS[grain as keyof typeof GRAINS] ?? 'dashboards.grainRaw')}</span> : null}
          </>
          return (
            <span
              className="wb-explore-chip wb-explore-chip-pick"
              role="group"
              key={name}
              draggable
              data-dragging={dragChip?.where === where && dragChip.at === at ? '' : undefined}
              onDragStart={() => setDragChip({ where, at })}
              onDragEnd={() => setDragChip(null)}
              onDragOver={(event) => {
                if (dragChip?.where === where) event.preventDefault()
              }}
              onDrop={(event) => {
                if (dragChip?.where !== where) return
                event.preventDefault()
                event.stopPropagation()
                moveChip(where, dragChip.at, at)
                setDragChip(null)
              }}
            >
              <Menu label={nameOf} items={choices}
                trigger={<button id={trigger} type="button" className="wb-explore-chip-pick-main"><ChevronDownIcon size={11} />{summary}</button>} />
              {grain === 'week' && weekStartSupported ? <WeekStart field={nameOf} value={form.weekStarts?.[column]}
                onChange={(day) => {
                  const weekStarts = { ...form.weekStarts, [column]: day }
                  if (day === '1') delete weekStarts[column]
                  patch({ weekStarts: Object.keys(weekStarts).length ? weekStarts : undefined })
                }} /> : null}
              <button
                type="button"
                className="wb-explore-chip-drop"
                aria-label={t('dashboards.remove')}
                onClick={() => patch({ [where]: form[where].filter((one) => one !== name) })}
              >
                <CloseIcon size={12} />
              </button>
            </span>
          )
        })}
        {addFieldButton(where, where === 'columns' && !hasColumns)}
        {where === 'rows' ? splitControl : null}
      </div>
    </div>
  )

  const sourceName = shape?.name ?? datasets.find((entry) => entry.slug === form.dataset)?.name
  const source = <div className="wb-explore-dataset">
    {section ? <>
      <span title={section.title}>{section.title}</span>
      {sourceName ? <strong title={sourceName}>{sourceName}</strong> : null}
    </> : <Button size="sm" variant="secondary" onClick={openSource} title={t('dashboards.editSource')}>
      <SchemaIcon size={14} /><span>{sourceName ?? t(form.dataset ? 'dashboards.dataset' : 'dashboards.groupChooseDataset')}</span>
      <PencilIcon size={13} />
    </Button>}
  </div>

  return (
    <main ref={mainRef} className="wb-main wb-explore wb-explore-content" data-focus={focused || undefined}
      data-resizing={fieldsResize.resizing || configResize.resizing || undefined}
      style={{ '--explore-fields-width': `${fieldsResize.width}px`, '--explore-config-width': `${configResize.width}px` } as CSSProperties}>
      <PageHead toggle={<IconButton label={t('dashboards.returnToBoard')} onClick={() => navigate(returnToBoard)}>
        <ChevronLeftIcon size={16} />
      </IconButton>}
        action={<div className="wb-dashboard-actions wb-explore-actions">
          <EditHistoryButtons history={history} root={mainRef} />
          {!compact ? <>
            <button type="button" className="wb-pane-switch" aria-label={t('dashboards.mobileFields')} title={t('dashboards.mobileFields')}
              aria-expanded={fieldsVisible} aria-controls="wb-explore-fields" disabled={focused} onClick={() => setFieldsOpen(!fieldsOpen)}>
              <PanelLeftIcon size={17} />
            </button>
            <IconButton type="button" label={t('dashboards.mobileConfig')}
              aria-expanded={configVisible} aria-controls="wb-explore-config" disabled={focused}
              onClick={() => setConfigOpen(!configOpen)}><PanelRightIcon size={17} /></IconButton>
          </> : null}
          <button type="button" className="wb-pane-switch" aria-label={t(focused ? 'dashboards.exitFocusCanvas' : 'dashboards.focusCanvas')}
            title={t(focused ? 'dashboards.exitFocusCanvas' : 'dashboards.focusCanvas')} aria-pressed={focused} aria-controls="wb-explore-preview"
            onClick={() => setFocused(!focused)}><MaximizeIcon size={17} /></button>
          {dirty ? <span className="wb-visually-hidden" role="status">{t('dashboards.unsaved')}</span> : null}
          <Button size="sm" variant="primary" disabled={!ready} onClick={apply}>{t('dashboards.savePanel')}</Button>
        </div>}>
        <div className="wb-dashboard-heading"><h1 className="wb-explore-title">{editing ? t('dashboards.exploreEdit') : t('dashboards.exploreNew')}</h1>
          {compact ? null : source}</div>
      </PageHead>
      {problem ? <p className="field-error" role="alert">{problem}</p> : null}
      <Modal open={navigation.blocker.state === 'blocked'} size="sm" onClose={navigation.cancel}
        title={t('dashboards.unsavedTitle')} description={t('dashboards.unsavedHint')}
        footer={<>
          <Button onClick={navigation.cancel}>{t('dashboards.keepEditing')}</Button>
          <Button variant="primary" onClick={navigation.discard}>{t('dashboards.leaveDraft')}</Button>
        </>} />
      {compact ? <div className="wb-explore-toolbar">{source}</div> : null}
      {shapeQuery.isError ? <div className="wb-dashboard-inline-status" role="alert">
        <span>{shapeQuery.error.message}</span>
        <Button size="sm" onClick={() => void shapeQuery.refetch()}>{t('common.retry')}</Button>
      </div> : null}
      {singlePane ? <div className="wb-explore-mobile-tabs" role="tablist" aria-label={t('dashboards.exploreEdit')}
        onKeyDown={(event) => {
          const tabs = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]'))
          const at = tabs.indexOf(event.target as HTMLButtonElement)
          const next = event.key === 'ArrowRight' ? (at + 1) % tabs.length : event.key === 'ArrowLeft' ? (at - 1 + tabs.length) % tabs.length : event.key === 'Home' ? 0 : event.key === 'End' ? tabs.length - 1 : -1
          if (next < 0) return
          event.preventDefault()
          tabs[next].focus()
          tabs[next].click()
        }}>
        {(['fields', 'preview', 'config'] as const).map((value) => <button key={value} id={`wb-explore-mobile-${value}`} type="button" role="tab"
          tabIndex={mobileTab === value ? 0 : -1}
          aria-selected={mobileTab === value} aria-controls={`wb-explore-${value}`} data-on={mobileTab === value ? '' : undefined}
          aria-label={value === 'config' ? t('dashboards.mobileConfig') : undefined}
          onClick={() => setMobileTab(value)}>{t(value === 'fields' ? 'dashboards.mobileFields' : value === 'preview' ? 'dashboards.mobilePreview' : 'nav.settings')}</button>)}
      </div> : null}
      <div className="wb-explore-body" data-mobile-tab={singlePane ? mobileTab : undefined}>
        <aside id="wb-explore-fields" className="wb-explore-fields" role={singlePane ? 'tabpanel' : undefined}
          aria-label={singlePane ? undefined : t('dashboards.mobileFields')} aria-labelledby={singlePane ? 'wb-explore-mobile-fields' : undefined}
          hidden={!fieldsVisible} inert={!fieldsVisible}>
          {aggregateOnly ? <div className="heading-with-info">
            <span className="field-hint">{t('datasets.aggregateOnly')}</span>
            <InfoTip label={t('datasets.aggregateOnly')}>{t('datasets.aggregateOnlyHint')}</InfoTip>
          </div> : null}
          <div className="wb-explore-search">
            <PanelSearch placeholder={t('datasets.content.searchFields')} value={needle} onChange={setNeedle} icon={<SearchIcon size={15} />} />
          </div>

          {fieldSections.map(({ kind, label, hasFields }) => {
            const expanded = expandedFieldGroup === kind
            return <FieldSection key={kind} kind={kind} label={t(label)} expanded={expanded}
              onToggle={() => setFieldSection({ dataset: form.dataset, query: needleLower, kind: expanded ? null : kind })}>
              {expanded && (hasFields ? renderFieldGroup(kind) : shape
                ? <p className="wb-explore-empty">{t(needleLower ? 'common.nothingMatches' : 'dashboards.fieldGroupEmpty')}</p> : null)}
            </FieldSection>
          })}
        </aside>
        {displayedDetails ? <DatasetFieldDrawer node={displayedDetails.node} measure={displayedDetails.measure} definition={displayedDetails.definition} definitions={dataDefinitions}
          defaultLocale={shape?.defaultLocale ?? 'en'} onClose={() => setFieldDetails(undefined)}
          footer={
            displayedDetails.definition && !hasDefinition(displayedDetails.definition) &&
              (displayedDetails.definition.kind === 'filter' || acceptsMetricDefinition && canAddMeasure) ?
              <Button size="sm" type="button" icon={<PlusIcon size={14} />} onClick={() => {
                addDefinition(displayedDetails.definition!)
                setFieldDetails(undefined)
              }}>{t(displayedDetails.definition.kind === 'filter' ? 'datasets.addFixedCondition' : 'dashboards.add')}</Button>
              : displayedDetails.definition?.kind === 'filter' && hasDefinition(displayedDetails.definition)
                ? <span className="field-hint">{t('datasets.conditionActive')}</span>
              : fieldCount && acceptsMetricDefinition && canAddMeasure && displayedDetails.node?.depth === 0 &&
                displayedDetails.node.column.dimension && displayedDetails.node.column.aggregatable &&
                !form.measures.includes(`count:${displayedDetails.node.column.name}`) ?
                <Button type="button" size="sm" icon={<PlusIcon size={14} />} onClick={() => {
                  addMeasure(`count:${displayedDetails.node!.column.name}`)
                  setFieldDetails(undefined)
                }}>{t('datasets.fieldAddCount')}</Button> : null
          }>
          {displayedDetails.root?.children.length ? <section className="dataset-field-property-section">
            <h3>{t('datasets.nestedFields')}</h3>
            <DatasetFieldTree nodes={[displayedDetails.root]} initiallyOpen={displayedDetails.root.path} defaultLocale={localeOfFields} search={needle}
              onSelect={node => setFieldDetails({ ...displayedDetails, node })} />
          </section> : null}
        </DatasetFieldDrawer> : null}


        {!compact && fieldsVisible ? <PanelResize resize={fieldsResize} label={t('dashboards.mobileFields')} /> : null}

        <section id="wb-explore-preview" className="wb-explore-canvas wb-content-frame" role={singlePane ? 'tabpanel' : undefined}
          aria-label={singlePane ? undefined : t('dashboards.mobilePreview')} aria-labelledby={singlePane ? 'wb-explore-mobile-preview' : undefined}
          hidden={!previewVisible} inert={!previewVisible}>
          <div className="wb-explore-slots">
            {elementGrain || arrayOptions.length ? <div className="wb-explore-slot wb-explore-array-grain"
              role="group" aria-label={t('dashboards.arrayGrain')}>
              <span className="wb-explore-slot-name">{t('dashboards.arrayGrain')}</span>
              <div className="wb-explore-chips">
                {expandArrays?.map((path) => <span key={path} className="wb-explore-chip">
                  <span className="wb-explore-chip-label" title={fieldLabel(path)}>{fieldLabel(path)}[]</span>
                  <button type="button" className="wb-explore-chip-drop"
                    aria-label={t('dashboards.arrayStopFor', { name: fieldLabel(path) })}
                    onClick={() => requestArrayChange(path)}><CloseIcon size={12} /></button>
                </span>)}
                {arrayOptions.length ? <Menu label={t('dashboards.arrayChoose')} items={arrayOptions} panelWidth={280}
                  trigger={<Button size="sm" variant="ghost" icon={<PlusIcon size={14} />}>{t('dashboards.arrayChoose')}</Button>} /> : null}
              </div>
            </div> : null}
            {/* Only the slots this kind reads: a pie has no second dimension, a number has no
                axis, and a field put there would never reach the picture. */}
            {slots?.rows ? axisSlot('rows', canDropDimension) : null}
            {slots?.columns ? <div id={columnsSlotId} hidden={!showColumns}>
              {showColumns ? axisSlot('columns', canDropInColumns, `${columnsSlotId}-label`) : null}
            </div> : null}
            <div
              className="wb-explore-slot"
              role="group"
              hidden={!slots?.measures}
              data-drop={canDropMeasure ? '' : undefined}
              onDragOver={(event) => {
                if (!canDropMeasure) return
                event.preventDefault()
                event.dataTransfer.dropEffect = 'copy'
              }}
              onDrop={(event) => {
                if (canDropMeasure) {
                  event.preventDefault()
                  if (dragging?.kind === 'measure') addMeasure(dragging.name)
                  else if (draggedColumn && measureButton.current) chooseColumn(draggedColumn, measureButton.current)
                }
                setDragging(null)
              }}
            >
              <span className="wb-explore-slot-name">{t('dashboards.measure')}</span>
              <div className="wb-explore-chips">
                {selectedMeasures.map((name, at) => {
                  const key = selectedMeasureKey(name)
                  const trigger = chipID('measures', name)
                  const original = measureLabel(name)
                  const number = shownName(key, original)
                  const { options, additions } = measureOptions(name, at)
                  const aggregate = form.kind === 'boxplot' ? '' : aggregationLabel(measureFn(name), t)
                  const operation = aggregate ? `${aggregate} · ${original}` : original
                  const customized = number !== (pickText(declaredLabels[key], locale, shape?.defaultLocale) ?? original)
                  const caption = customized ? number : operation
                  const repeated = selectedMeasures.some((other) => other !== name && measureBase(other) === measureBase(name))
                  const addLabel = t('dashboards.addAggregation', { name: caption })
                  const summary = <span className="wb-explore-chip-label" title={definitionMeasureName(name) ? caption : fieldTooltip(caption, customized ? operation : measureBase(name))}>
                    {customized ? number : operation}
                  </span>
                  return (
                  <span
                    className="wb-explore-chip wb-explore-chip-pick"
                    role="group"
                    key={name}
                    draggable
                    data-dragging={dragChip?.where === 'measures' && dragChip.at === at ? '' : undefined}
                    onDragStart={() => setDragChip({ where: 'measures', at })}
                    onDragEnd={() => setDragChip(null)}
                    onDragOver={(event) => {
                      if (dragChip?.where === 'measures') event.preventDefault()
                    }}
                    onDrop={(event) => {
                      if (dragChip?.where !== 'measures') return
                      event.preventDefault()
                      event.stopPropagation()
                      moveChip('measures', dragChip.at, at)
                      setDragChip(null)
                    }}
                  >
                    <Menu label={customized || repeated ? caption : original} items={[renameOption(key, trigger, original), ...options]}
                      trigger={<button id={trigger} type="button" className="wb-explore-chip-pick-main"><ChevronDownIcon size={11} />{summary}</button>} />
                    {additions.length ? <Menu label={addLabel} items={additions}
                      trigger={<button type="button" className="wb-explore-chip-add" title={addLabel}><PlusIcon size={13} /></button>} /> : null}
                    <button
                      type="button"
                      className="wb-explore-chip-drop"
                      aria-label={t('dashboards.removeMeasure')}
                      onClick={() => setForm(withMeasures(form, selectedMeasures.filter((spec) => spec !== name)))}
                    >
                      <CloseIcon size={12} />
                    </button>
                  </span>
                  )
                })}
                {addFieldButton('measures')}
              </div>
            </div>
            <div
              className="wb-explore-slot"
              aria-label={t('dashboards.conditions')}
              role="group"
              data-drop={dragging?.kind === 'filterable' || dragging?.kind === 'definitionFilter' ? '' : undefined}
              onDragOver={(event) => {
                if (dragging?.kind !== 'filterable' && dragging?.kind !== 'definitionFilter') return
                event.preventDefault()
                event.dataTransfer.dropEffect = 'copy'
              }}
              onDrop={(event) => {
                event.preventDefault()
                if (dragging?.kind === 'filterable') addCondition(dragging.name)
                if (dragging?.kind === 'definitionFilter') addDefinition(dragging.definition)
                setDragging(null)
              }}
            >
              <span className="wb-explore-slot-name">{t('dashboards.conditions')}</span>
              <div className="wb-explore-condition-list">
                {form.filters.map((one, at) => {
                  const summary = conditionSummary(one)
                  return <div className="wb-explore-condition-row" key={at}>
                    <button
                      type="button"
                      className="wb-explore-condition-summary"
                      aria-haspopup="dialog"
                      title={summary}
                      onClick={(event) => {
                        event.currentTarget.focus({ preventScroll: true })
                        setEditingCondition({ at, filter: one })
                      }}
                    >
                      {summary}
                    </button>
                    <button
                      type="button"
                      className="wb-explore-chip-drop"
                      aria-label={t('dashboards.removeCondition')}
                      onClick={() => removeCondition(at)}
                    >
                      <CloseIcon size={12} />
                    </button>
                  </div>
                })}
                {appliedConditions.map((key) => {
                  const definition = dataDefinitions.find((one) => one.name === key)
                  const name = label(definition) || key
                  const local = form.definitionFilters?.some((ref) => ref.name === key)
                  const inherited = section?.definitionFilters?.some((ref) => ref.name === key) ? section : undefined
                  const source = inherited && t(local ? 'dashboards.conditionBoth' : 'dashboards.groupCondition')
                  const users = dataDefinitions.filter((item) => item.requires?.conditions.includes(key) && hasDefinition(item))
                  const usage = users.length ? t('datasets.requiredBy', { metrics: users.map((item) => label(item)).join(', ') }) : definition?.description
                  const help = [name, inherited && t('dashboards.conditionFromGroup', { name: inherited.title }), usage].filter(Boolean).join(' · ')
                  const remove = inherited ? t('dashboards.removeLocalCondition', { value: name, name: inherited.title })
                    : t('dashboards.removeConditionValue', { value: name })
                  return <div className="wb-explore-condition-row" key={key}>
                    {definition ? <button type="button" className="wb-explore-condition-summary" aria-haspopup="dialog"
                      title={help} onClick={() => setFieldDetails({ dataset: form.dataset, definition })}>
                      <FunnelIcon size={12} /> {name}</button>
                      : <span className="wb-explore-condition-summary" title={help}>{name}</span>}
                    {source ? <span className="wb-explore-condition-source" title={help}>{source}</span> : null}
                    {local ? <button type="button" className="wb-explore-chip-drop"
                      aria-label={remove} title={remove}
                      onClick={(event) => {
                        const focus = event.currentTarget.parentElement?.querySelector<HTMLButtonElement>('button.wb-explore-condition-summary')
                        patch({ definitionFilters: form.definitionFilters?.filter((one) => one.name !== key) })
                        requestAnimationFrame(() => (inherited && focus?.isConnected ? focus : addConditionButton.current)?.focus({ preventScroll: true }))
                      }}><CloseIcon size={12} /></button> : null}
                  </div>
                })}
                <button
                  ref={addConditionButton}
                  type="button"
                  className="wb-explore-add"
                  aria-label={t('dashboards.addCondition')}
                  aria-haspopup="dialog"
                  disabled={filterableColumns.length === 0 && !availableConditions.length}
                  title={t('dashboards.addCondition')}
                  onClick={() => addCondition()}
                >
                  <PlusIcon size={14} />
                </button>
              </div>
            </div>
          </div>

          <div className="wb-explore-preview">
            {required.length ? <MetricConditions required={required} definitions={dataDefinitions}
              defaultLocale={shape?.defaultLocale ?? 'en'} add={addDefinition} /> : preview ? (
              <ChartCard panel={asChartPanel(preview, preview.dataset, section?.definitionFilters)} filters={previewFilters} fixedFilters={preview.filters} inspectable />
            ) : (
              <p className="wb-explore-placeholder">
                {!form.dataset ? t('dashboards.groupChooseDataset')
                  : form.kind === 'scatter' && form.measures.filter(Boolean).length < 2
                    ? t('dashboards.scatterNeedsTwo')
                    : t('dashboards.previewHint')}
              </p>
            )}
          </div>
        </section>

        {!compact && configVisible ? <PanelResize resize={configResize} label={t('dashboards.mobileConfig')} /> : null}

        <aside id="wb-explore-config" className="wb-explore-config" role={singlePane ? 'tabpanel' : undefined}
          aria-label={singlePane ? undefined : t('dashboards.mobileConfig')} aria-labelledby={singlePane ? 'wb-explore-mobile-config' : undefined}
          hidden={!configVisible} inert={!configVisible}>
          <div className="tabs wb-explore-tabs" role="tablist" aria-label={t('dashboards.mobileConfig')}
            onKeyDown={(event) => {
              const tabs = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]:not(:disabled)'))
              const at = tabs.indexOf(event.target as HTMLButtonElement)
              const next = event.key === 'ArrowRight' ? (at + 1) % tabs.length : event.key === 'ArrowLeft' ? (at - 1 + tabs.length) % tabs.length : event.key === 'Home' ? 0 : event.key === 'End' ? tabs.length - 1 : -1
              if (next < 0 || at < 0) return
              event.preventDefault()
              tabs[next].focus()
              tabs[next].click()
            }}>
            {(
              [
                ['chart', 'dashboards.tabChart'],
                ['content', 'dashboards.tabContent'],
                ...canCompare ? [['compare', 'dashboards.compareTab'] as const] : [],
                ['style', 'dashboards.tabStyle'],
              ] as const
            ).map(([value, key]) => (
              <button
                key={value}
                type="button"
                role="tab"
                id={`wb-explore-config-${value}-tab`}
                aria-controls="wb-explore-config-panel"
                aria-selected={shownTab === value}
                tabIndex={shownTab === value ? 0 : -1}
                className={shownTab === value ? 'tab tab-active' : 'tab'}
                disabled={value === 'style' && !styled}
                onClick={(event) => {
                  setTab(value)
                  const settings = event.currentTarget.closest('aside')?.querySelector('#wb-explore-config-panel')
                  if (settings) settings.scrollTop = 0
                }}
              >
                {t(key)}
              </button>
            ))}
          </div>

          <div id="wb-explore-config-panel" role="tabpanel" aria-labelledby={`wb-explore-config-${shownTab}-tab`}>
          {shownTab === 'chart' ? (
            <>
              <ChartTypes selected={form.kind} fits={kindFits} onSelect={selectedKind} />
              {showSeries ? <Group title={t('dashboards.series')}>
                {selectedMeasures.map((spec, at) => {
                  const key = selectedMeasureKey(spec)
                  const name = outputName(key)
                  return <div key={key} className="wb-explore-series" role="group" aria-label={name}>
                    <span className="wb-set-name" title={name}>{name}</span>
                    <div className="wb-explore-series-controls">
                      <SeriesControls name={name} type={seriesType(form, key)} axis={onRight(form, at) ? 'right' : 'left'}
                        onType={canMix ? (type) => chooseSeries(key, type) : undefined}
                        onAxis={(axis) => { if ((axis === 'right') !== onRight(form, at)) toggleAxis(at) }} />
                    </div>
                  </div>
                })}
              </Group> : null}
              {/* A grouped answer has an order, and the useful one is usually a number's rather
                  than the axis's: "the biggest regions first" is a question about the answer. */}
              {slots?.rows && form.kind !== 'boxplot' && form.rows.length > 0 ? (
                <Group title={t('dashboards.querySettings')}>
                  <Field label={t('dashboards.order')}>
                    <div className="wb-explore-order">
                      <Select
                        value={form.order?.by ?? ''}
                        onChange={(event) =>
                          patch({
                            order: { by: event.target.value, desc: form.order?.desc ?? false },
                            // A top N is a cut by a number: ordering by the axis again takes it away.
                            ...(event.target.value === '' ? { limit: undefined } : {}),
                          })
                        }
                      >
                        <option value="">{t('dashboards.orderByAxis')}</option>
                        {form.measures.filter(Boolean).map((spec) => (
                          <option key={spec} value={spec}>
                            {t('dashboards.orderByMeasure', { name: outputName(selectedMeasureKey(spec)) })}
                          </option>
                        ))}
                      </Select>
                      <Select
                        aria-label={t('dashboards.orderDirection')}
                        value={form.order?.desc ? 'desc' : 'asc'}
                        onChange={(event) =>
                          patch({
                            order: { by: form.order?.by ?? '', desc: event.target.value === 'desc' },
                          })
                        }
                      >
                        <option value="asc">{t('dashboards.orderAsc')}</option>
                        <option value="desc">{t('dashboards.orderDesc')}</option>
                      </Select>
                    </div>
                  </Field>
                  <Field label={t('dashboards.topN')}>
                    <Input
                      type="number"
                      min={1}
                      max={500}
                      value={form.limit ? String(form.limit) : ''}
                      placeholder={t('dashboards.topNAll')}
                      onChange={(event) => {
                        const raw = event.target.value
                        if (raw === '') return patch({ limit: undefined })
                        const limit = Math.min(500, Math.max(1, Math.round(Number(raw) || 1)))
                        const first = form.measures.find(Boolean)
                        // "The top ten" is ten by a number: with no number chosen yet, the first one
                        // on the panel, biggest first, is what the words mean.
                        patch({
                          limit,
                          ...(!form.order?.by && first ? { order: { by: first, desc: true } } : {}),
                        })
                      }}
                    />
                  </Field>
                  {SLOTS[form.kind].stack && form.columns.length > 0 ? (
                    <Field label={t('dashboards.stack')}>
                      <Select
                        value={form.stack ?? 'grouped'}
                        onChange={(event) => patch({ stack: event.target.value as PanelForm['stack'] })}
                      >
                        <option value="grouped">{t(form.kind === 'area' ? 'dashboards.stackOverlay' : 'dashboards.stackGrouped')}</option>
                        <option value="stacked">{t('dashboards.stackStacked')}</option>
                        <option value="percent">{t('dashboards.stackPercent')}</option>
                      </Select>
                    </Field>
                  ) : null}
                </Group>
              ) : null}

              {/* How the panel writes its numbers down: the same figure is a different size in a
                  summary and in a detail list, so this belongs to the panel. A column of its own
                  overrides it under Content. */}
              <Group title={t('dashboards.numberFormatting')}>
                <Field label={t('dashboards.formatUnit')}>
                  <Select
                    value={form.format?.unit ?? 'none'}
                    onChange={(event) =>
                      patch({ format: { ...form.format, unit: event.target.value as PanelUnit } })
                    }
                  >
                    <option value="none">{t('dashboards.formatPlain')}</option>
                    <option value="short">{t('dashboards.formatShort')}</option>
                    <option value="currency">{t('dashboards.formatCurrency')}</option>
                    <option value="percent">{t('dashboards.formatPercent')}</option>
                    <option value="bytes">{t('dashboards.formatBytes')}</option>
                    <option value="duration">{t('dashboards.formatDuration')}</option>
                    <option value="scientific">{t('dashboards.formatScientific')}</option>
                  </Select>
                </Field>

                {form.format?.unit === 'currency' ? (
                  <Field label={t('dashboards.formatCurrencyCode')}>
                    <Select
                      value={form.format?.currency ?? 'CNY'}
                      onChange={(event) =>
                        patch({ format: { ...form.format, currency: event.target.value } })
                      }
                    >
                      {CURRENCIES.map((code) => (
                        <option key={code} value={code}>
                          {code}
                        </option>
                      ))}
                    </Select>
                  </Field>
                ) : null}

                {form.format?.unit === 'bytes' ? (
                  <Field label={t('dashboards.formatBytesMode')}>
                    <Select
                      value={form.format?.bytesMode ?? 'binary'}
                      onChange={(event) =>
                        patch({ format: { ...form.format, bytesMode: event.target.value as 'binary' | 'decimal' } })
                      }
                    >
                      <option value="binary">{t('dashboards.formatBytesBinary')}</option>
                      <option value="decimal">{t('dashboards.formatBytesDecimal')}</option>
                    </Select>
                  </Field>
                ) : null}

                <Field label={t('dashboards.formatDecimals')}>
                  <Input
                    type="number"
                    min={0}
                    max={6}
                    value={String(form.format?.decimals ?? 2)}
                    onChange={(event) =>
                      patch({
                        format: { ...form.format, decimals: Math.min(6, Math.max(0, Number(event.target.value) || 0)) },
                      })
                    }
                  />
                </Field>
              </Group>
            </>
          ) : shownTab === 'content' ? (
            <>
              <LocalizedTextField tabs label={t('dashboards.panelTitle')} value={form.title} maxLength={120}
                hint={t('contentLanguage.titleHint')}
                placeholder={(language) => (!languageValue(form.title, language).trim() && pickText(form.title, language, form.defaultLocale)) ||
                  (preview && structuredChartTitle(preview, displayLabels, language, shape?.defaultLocale)) ||
                  t('dashboards.panelTitlePlaceholder')}
                onChange={(title) => patch({ title }, 'title')} />

              <FieldFormats keys={numericKeys} shown={outputName} fields={form.display.fields}
                onFields={(fields) => patchDisplay({ fields })} t={t} />

              {extraOutputs.length ? <Group title={t('dashboards.outputNames')}>
                <div className="wb-field-rows">
                  {extraOutputs.map((key) => {
                    const trigger = `${renameId}-output-${encodeURIComponent(key)}`
                    const name = outputName(key)
                    return <div className="wb-field-row" key={key}>
                      <button type="button" id={trigger} className="wb-field-row-head" title={name} aria-haspopup="dialog"
                        onClick={() => renameField(key, trigger, key)}>
                        <span className="wb-field-row-name">{name}</span>
                        <PencilIcon size={14} />
                      </button>
                    </div>
                  })}
                </div>
              </Group> : null}

              {!section ? <Field label={t('dashboards.timezone')}>
                <Select value={form.timezone} onChange={(event) => patch({ timezone: event.target.value })}>
                  <option value="">{t('dashboards.timezoneColumn')}</option>
                  <option value="UTC">UTC</option>
                  <option value="Asia/Shanghai">Asia/Shanghai</option>
                  <option value="Asia/Singapore">Asia/Singapore</option>
                  <option value="Asia/Tokyo">Asia/Tokyo</option>
                  <option value="Europe/London">Europe/London</option>
                  <option value="America/New_York">America/New_York</option>
                  <option value="America/Los_Angeles">America/Los_Angeles</option>
                </Select>
              </Field> : null}

            </>
          ) : shownTab === 'compare' ? (
            <CompareSection compare={form.display.compare} times={compareTimes}
              metrics={numericKeys.map((key) => ({ key, text: outputName(key) }))}
              canShowLines={!viz?.split && ['bar', 'area', 'line'].includes(form.kind)}
              filters={form.filters} groupFilters={previewFilters}
              editRange={(field, at) => at < 0 ? addCondition(field, null) : setEditingCondition({ filter: form.filters[at], at })}
              onChange={(compare) => patchDisplay({ compare })} t={t} />
          ) : (
            <StyleSection
              kind={form.kind}
              display={form.display}
              keys={keysOfAnswer}
              numericKeys={numericKeys}
              shown={outputName}
              twoAxes={form.rightAxis.length > 0}
              percentStack={SLOTS[form.kind].stack && form.columns.length > 0 && form.stack === 'percent'}
              onChange={(display) => patch({ display })}
              t={t}
            />
          )}
          </div>
        </aside>

      </div>

      {picker ? <FieldPicker key={picker.slot} id={pickerId} target={picker} choices={fieldChoices[picker.slot]}
        onClose={() => setPicker(undefined)} /> : null}
      {editingCondition ? <ConditionEditor
        allowDays={Boolean(shapeQuery.data?.sqlFunctions?.some((one) => one.name === 'date_diff'))}
        one={editingCondition.filter}
        weekStart={form.weekStarts?.[editingCondition.filter.field]}
        columns={filterableColumns}
        saved={editingCondition.at === undefined ? availableConditions.map((item) => ({
          name: item.name, label: label(item), description: item.description,
        })) : []}
        onUse={(name) => {
          const item = availableConditions.find((item) => item.name === name)
          if (item) addDefinition(item)
          setEditingCondition(null)
        }}
        enumeration={conditionField?.show && conditionField.type === 'text' && !conditionField.time &&
          !arrayParents(conditionField.name).length ? { home: homeKey, dataset: form.dataset } : undefined}
        label={fieldLabel}
        t={t}
        onChange={(next) => setEditingCondition((current) =>
          current ? { ...current, filter: { ...current.filter, ...next } } : current)}
        editing={editingCondition.at !== undefined}
        onSave={saveCondition}
        onClose={() => setEditingCondition(null)}
      /> : null}

      {fieldsVisible && pendingMap?.scope === mapScope ? <MapKeyEditor key={`${pendingMap.role}:${pendingMap.path}`}
        id={mapPickerId} anchor={pendingMap.anchor} dataset={form.dataset} workspace={homeKey} path={pendingMap.path}
        label={fieldLabel(pendingMap.path)} type={pendingMap.type} list={pendingMap.list} existing={mapKeys.get(pendingMap.path) ?? []}
        onApply={(keys) => {
          const paths = keys.map((key) => pendingMap.path + mapKeySuffix(key))
          setMapPaths((previous) => ({ scope: mapScope, paths: [...new Set([
            ...(previous.scope === mapScope ? previous.paths : []), ...paths,
          ])] }))
          setNeedle('')
          setFieldSection({ dataset: form.dataset, query: '', kind: pendingMap.role })
          const scope = `${form.dataset}:`
          const opened = Object.fromEntries(paths.flatMap((path) => [...fieldParents(path), path]).map((parent) => [`${pendingMap.role}:${parent}`, true]))
          setBranches((previous) => ({ scope, open: { ...(previous.scope === scope ? previous.open : {}), ...opened } }))
          setPendingMap(undefined)
        }} onClose={() => setPendingMap(undefined)} /> : null}

      {renaming ? <Modal open size="sm" onClose={closeRename} initialFocusRef={renameInput} title={t('dashboards.renameField')}
        footer={<>
          {form.labels && Object.hasOwn(form.labels, renaming.key) ?
            <Button variant="ghost" onClick={() => saveFieldNames(undefined)}>{t('dashboards.restoreFieldName')}</Button> : null}
          <Button onClick={closeRename}>{t('common.cancel')}</Button>
          <Button variant="primary" form={renameId} type="submit">{t('dashboards.apply')}</Button>
        </>}>
        <form id={renameId} onSubmit={(event) => {
          event.preventDefault()
          saveFieldNames(trimLocalizedValue(renaming.name))
        }}>
          <LocalizedTextField label={t('datasets.displayName')} value={renaming.name} inputRef={renameInput}
            hint={t('contentLanguage.chartLabelHint')}
            placeholder={(language) => defaultFieldName(renaming.key, language, renaming.name, renaming.original)}
            onChange={(name) => setRenaming({ ...renaming, name })} />
        </form>
      </Modal> : null}

      {pendingArray && arrayChange ? <Modal open size="sm" onClose={() => setPendingArray(undefined)}
        title={t(arrayChange.removing ? 'dashboards.arrayRemoveTitle' : 'dashboards.arrayWarningTitle')}
        description={arrayChange.removing ? t('dashboards.arrayRemoveDetails') : undefined}
        footer={<>
          <Button onClick={() => setPendingArray(undefined)}>{t('common.cancel')}</Button>
          <Button variant="primary" onClick={() => {
            if (pendingArray.warn && pendingArray.remember) {
              try { localStorage.setItem(ARRAY_WARNING_PREF, '1') } catch { /* storage is optional */ }
            }
            applyArrayChange(pendingArray.path, pendingArray.role)
          }}>{t(arrayChange.removing ? 'dashboards.remove' : 'dashboards.arrayWarningContinue')}</Button>
        </>}>
        {!arrayChange.removing ? <div className="dialog-stack wb-explore-array-warning">
          {pendingArray.warn ? <p>{t('dashboards.arrayWarningMultiply')}</p> : null}
          {arrayChange.removed.length ? <p>{t('dashboards.arrayWarningRemove', {
            names: new Intl.ListFormat(locale).format(arrayChange.removed.map((spec) => shownName(selectedMeasureKey(spec), measureLabel(spec)))),
          })}</p> : null}
          {pendingArray.warn ? <label className="wb-explore-array-remember">
            <input type="checkbox" checked={pendingArray.remember}
              onChange={(event) => setPendingArray({ ...pendingArray, remember: event.target.checked })} />
            {t('dashboards.arrayWarningDontShow')}
          </label> : null}
        </div> : null}
      </Modal> : null}

      <Modal open={sourceOpen && !section} onClose={cancelSource} size="md"
        title={t('dashboards.dataset')} description={form.dataset ? t('dashboards.sourceHint') : undefined}
        footer={<>
          <Button onClick={cancelSource}>{t('common.cancel')}</Button>
          <Button variant="primary" disabled={!sourceDraft} onClick={applySource}>{t('dashboards.apply')}</Button>
        </>}>
        <div className="dialog-stack">
          {datasetsQuery.isPending ? <Spinner /> : datasetsQuery.isError ? <>
            <p className="field-error" role="alert">{datasetsQuery.error.message}</p>
            <Button size="sm" onClick={() => void datasetsQuery.refetch()}>{t('common.retry')}</Button>
          </> : <Combobox className="wb-dataset-picker" aria-label={t('dashboards.dataset')} value={sourceDraft}
            onChange={setSourceDraft} placeholder={t('dashboards.dataset')}
            options={datasets.map((one) => ({ value: one.slug, label: one.name, keywords: one.slug }))} />}
        </div>
      </Modal>
    </main>
  )
}
