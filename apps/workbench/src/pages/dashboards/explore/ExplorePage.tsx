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
import { PageHead, useUnsavedNavigation, usePaneOpen, useContainerWidth, usePanelResize, PanelResize, PanelSearch, PANEL_HANDLE_WIDTH } from '../../shell/Pane'
import { useShell } from '../../shell/Shell'
import { ConfigurationDrawer } from '../../../components/ConfigurationDrawer'
import { Button, Combobox, Field, IconButton, InfoTip, Input, Menu, Modal, Select, Spinner, type MenuItem } from '@console/components/ui'
import { languageValue, LocalizedTextField, trimLocalizedValue } from '@console/components/LocalizedContent'
import {
  EyeIcon,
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
} from '@console/components/icons'
import type { DashboardPanel, DatasetDefinition, DatasetShape, DatasetMeasure, PanelFilter } from '@console/types'
import { definitionReference, fieldDescription, fieldDisplayName, fieldTooltip, fieldUsageLabels, measureFromShape, type DatasetFieldNode } from '@console/components/dataset/fields/fieldMetadata'
import { DatasetFieldDrawer, DatasetFieldTree, fieldNodeMatches } from '@console/components/dataset/fields/DatasetFieldTree'
import ChartCard from '../../../chart-spec/render/ChartCard'
import { ChartKindPreview } from '../../../chart-spec/render/ChartKindPreview'
import { fieldLabelsOf, outputLabel, pickText, type Localized } from '../../../chart-spec/model/text'
import { arrayParents, EXPANDED_COUNT, fieldParents, fieldPathLabel, fieldPathOf, isScalarField, mapKeySuffix, mapKeysOf } from '../../../chart-spec/model/field'
import { useDashboardDatasets } from '../model/datasets'
import '../board/dashboard-content.css'
import {
  answerKeys,
  arrayGrainChange,
  asChartPanel,
  parseDashboardBody,
  parseDashboard,
  buildQuestion,
  DISTINCT_COUNT,
  defaultsOf,
  dimensionKey,
  displaySlots,
  emptyForm,
  figure,
  formReady,
  hasStyle,
  measureBase,
  measureFn,
  measureKey,
  panelPosition,
  groupConditions,
  readFilters,
  readPanelForm,
  supportsElementGrain,
  type PanelForm,
  editorSlots,
} from '../model/dashboard'
import { CompareSection, CURRENCIES, FieldsSection, StyleSection } from './PanelSettings'
import { buildFieldCatalog, catalogColumns, COLUMN_ROLES, fieldsForRole, type CatalogField, type ColumnRole } from './panelFields'
import { MapKeyEditor } from './MapKeyEditor'


// What a moment can be rounded to. The words are the platform's; each engine writes them its own
// way, which is the whole reason `bucket` exists as a function and not as a format string.
const AGGREGATE_LABELS: Record<string, MessageKey> = {
  col: 'dashboards.aggregateRaw',
  count: 'dashboards.aggregateCount',
  [DISTINCT_COUNT]: 'dashboards.aggregateCountDistinct',
  sum: 'dashboards.aggregateSum',
  avg: 'dashboards.aggregateAvg',
  max: 'dashboards.aggregateMax',
  min: 'dashboards.aggregateMin',
  percentile: 'dashboards.aggregateP90',
}

// How a moment is stored decides what it can be cut into: a string can be sliced to a day or a
// month but a week is not a substring of anything, and a date has no hours. The server refuses the
// rest; offering them here would be offering a refusal.
const GRAIN_CHOICES: Record<string, string[]> = {
  date: ['day', 'week', 'month', 'quarter', 'year'],
  datetime: ['hour', 'day', 'week', 'month', 'quarter', 'year'],
  instant: ['hour', 'day', 'week', 'month', 'quarter', 'year'],
  time: ['minute', 'hour'],
  text: ['day', 'month', 'year'],
  number: ['hour', 'day', 'week', 'month', 'quarter', 'year'],
}

const GRAINS = {
  '': 'dashboards.grainRaw',
  minute: 'dashboards.grainMinute',
  hour: 'dashboards.grainHour',
  day: 'dashboards.grainDay',
  week: 'dashboards.grainWeek',
  month: 'dashboards.grainMonth',
  quarter: 'dashboards.grainQuarter',
  year: 'dashboards.grainYear',
} as const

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
  range: 'dashboards.opRange',
  contains: 'dashboards.opContains',
  not_contains: 'dashboards.opNotContains',
  has_element: 'dashboards.arrayMembership',
}

const ARRAY_WARNING_PREF = 'wb.dashboard.skip-multiple-array-warning'

/**
 * The control a moment wants: a date, a date and a time, or a time of day. The native inputs size
 * themselves from what they hold, which a fixed width cannot.
 */
function momentInput(type?: string) {
  if (type === 'datetime' || type === 'instant') return 'datetime-local'
  if (type === 'time') return 'time'
  return 'date'
}

function ConditionEditor({
  one,
  columns,
  choices,
  label,
  t,
  onChange,
  onRemove,
  onSave,
  onClose,
}: {
  one: PanelFilter
  columns: DatasetShape['columns']
  choices: string[]
  label: (name: string) => string
  t: ReturnType<typeof useI18n>['t']
  onChange: (next: Partial<PanelFilter>) => void
  onRemove?: () => void
  onSave: () => void
  onClose: () => void
}) {
  const valuesId = useId()
  const [initial] = useState(one)
  const [entry, setEntry] = useState('')
  const columnSelect = useRef<HTMLSelectElement>(null)
  const field = columns.find((two) => two.name === one.field)
  const valueField = field?.type === 'array' ? field.element : field
  const range = one.op === 'range'
  const relative = one.op === 'last'
  const multiple = one.op === 'in' || one.op === 'not_in'
  const addValue = () => {
    const item = entry.trim()
    if (!item) return
    if (!one.values.includes(item)) onChange({ values: [...one.values, item] })
    setEntry('')
  }
  const valid = Boolean(field && one.values.some((item) => item !== '') &&
    (!range || !one.values[0] || !one.values[1] || one.values[0] <= one.values[1]))
  const value = relative ? (
    <Select value={one.values[0] ?? 'now-7d'} onChange={(event) => onChange({ values: [event.target.value] })}>
      {LAST_SPANS.map((span) => (
        <option key={span} value={`now-${span}`}>{t(LAST_SPAN_TEXT[span] ?? 'dashboards.lastDays')}</option>
      ))}
    </Select>
  ) : field?.type === 'array' && valueField?.type === 'boolean' ? (
    <Select value={one.values[0] ?? ''} onChange={(event) => onChange({ values: [event.target.value] })}>
      <option value="">{t('dashboards.conditionValue')}</option>
      <option value="true">true</option><option value="false">false</option>
    </Select>
  ) : valueField?.time || ['date', 'datetime', 'instant', 'time'].includes(valueField?.type ?? '') ? (
    <Input type={momentInput(valueField?.type)} value={one.values[0] ?? ''}
      onChange={(event) => onChange({ values: range ? [event.target.value, one.values[1] ?? ''] : [event.target.value] })} />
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

  return <ConfigurationDrawer onClose={onClose} title={t(onRemove ? 'dashboards.editCondition' : 'dashboards.addCondition')}
    initialFocusRef={columnSelect} dirty={Boolean(entry.trim()) || JSON.stringify(one) !== JSON.stringify(initial)}
    canSave={valid && !(multiple && entry.trim())} saveLabel={t('dashboards.apply')} onSave={onSave}
    secondaryAction={onRemove ? <Button type="button" variant="ghost" onClick={onRemove}>{t('dashboards.removeCondition')}</Button> : null}>
      <Field label={t('dashboards.filterColumn')}>
        <Select
          ref={columnSelect}
          value={one.field}
          onChange={(event) => {
            const next = event.target.value
            // A moment is asked about as a span: arriving at a time column with `=` still chosen
            // leaves one date box asking for a single instant nobody wants.
            const nextField = columns.find((two) => two.name === next)
            setEntry('')
            onChange({ field: next, values: [], op: opsFor(nextField)[0] })
          }}
        >
          {!field ? <option value={one.field}>{one.field}</option> : null}
          {columns.map((two) => (
              <option key={two.name} value={two.name}>
                {label(two.name)}
              </option>
            ))}
        </Select>
      </Field>
      <Field label={t('dashboards.filterOp')}>
        <Select
          value={one.op}
          onChange={(event) => {
            const op = event.target.value as PanelFilter['op']
            setEntry('')
            const values = op === 'last' ? ['now-7d']
              : one.op === 'last' ? []
                : op === 'in' || op === 'not_in' ? one.values : one.values.slice(0, op === 'range' ? 2 : 1)
            onChange({ op, values })
          }}
        >
          {opsFor(field).map((op) => (
            <option key={op} value={op}>
              {t(OP_TEXT[op])}
            </option>
          ))}
        </Select>
      </Field>
      {range ? <div className="wb-explore-condition-range">
        <Field label={t('dashboards.from')}>{value}</Field>
        <Field label={t('dashboards.to')}>
          <Input type={momentInput(field?.type)} value={one.values[1] ?? ''}
            onChange={(event) => onChange({ values: [one.values[0] ?? '', event.target.value] })} />
        </Field>
      </div> : multiple ? <>
        <div className="wb-explore-condition-entry">
          <Field label={t('dashboards.conditionValue')}>{value}</Field>
          <Button size="sm" type="button" disabled={!entry.trim()} onClick={addValue}>{t('dashboards.add')}</Button>
        </div>
        {one.values.length !== 0 ? <div className="wb-explore-condition-values">
          {one.values.map((item) => <div className="wb-explore-condition-row" key={item}>
            <span className="wb-explore-condition-summary" title={item}>{item}</span>
            <button type="button" className="wb-explore-chip-drop"
              aria-label={t('dashboards.removeConditionValue', { value: item })}
              onClick={() => onChange({ values: one.values.filter((value) => value !== item) })}>×</button>
          </div>)}
        </div> : null}
      </> : <Field label={t(relative ? 'dashboards.lastSpan' : 'dashboards.conditionValue')}>{value}</Field>}
      {choices.length > 0 ? (
        <datalist id={valuesId}>
          {choices.map((one) => (
            <option key={one} value={one} />
          ))}
        </datalist>
      ) : null}
  </ConfigurationDrawer>
}

/**
 * What can be asked of a column, by what it holds: a number is compared by size, a moment by span or by
 * size, and anything else by being one of a set or by containing something.
 */
function opsFor(field?: { time?: boolean; type?: string }): PanelFilter['op'][] {
  if (field?.type === 'array') return ['has_element']
  // A moment is a span or a bound; a number is a value or a bound; anything else is a value, a set, or
  // something it contains.
  // A moment is asked about as a span, a bound, or a span that moves: "the last seven days" is not
  // a date and cannot be typed as one.
  if (field?.type === 'time') return ['range', 'gt', 'gte', 'lt', 'lte']
  if (field?.time || ['date', 'datetime', 'instant'].includes(field?.type ?? '')) return ['range', 'last', 'gt', 'gte', 'lt', 'lte']
  if (field?.type === 'boolean') return ['eq', 'ne', 'in', 'not_in']
  if (field?.type === 'number') return ['eq', 'ne', 'gt', 'gte', 'lt', 'lte', 'in', 'not_in']
  return ['eq', 'ne', 'in', 'not_in', 'contains', 'not_contains']
}

// The spans a condition offers. A number and a unit is two controls for one decision, and "the last
// seven days" is a phrase people already have.
const LAST_SPANS = ['1h', '24h', '7d', '4w', '3m', '12m']

const LAST_SPAN_TEXT: Record<string, MessageKey> = {
  '1h': 'dashboards.lastHour',
  '24h': 'dashboards.lastDay',
  '7d': 'dashboards.lastWeek',
  '4w': 'dashboards.lastMonth',
  '3m': 'dashboards.lastQuarter',
  '12m': 'dashboards.lastYear',
}

function newID(): string {
  return Math.random().toString(36).slice(2, 10)
}

type FieldGroup = ColumnRole | 'measure' | 'definitions'

const fieldGroupIcons = { dimension: SchemaIcon, filterable: FunnelIcon, aggregatable: PulseIcon, measure: StarIcon, definitions: NotePenIcon }

function FieldSection({ kind, label, count, expanded, onToggle, children }: {
  kind: FieldGroup; label: string; count: number; expanded: boolean; onToggle: () => void; children: ReactNode
}) {
  const titleId = useId()
  if (!count) return null
  const Icon = fieldGroupIcons[kind]
  return <section className="wb-explore-field-section" role="group" aria-labelledby={titleId}>
    <h2 className="wb-explore-group-heading">
      <button type="button" className="wb-explore-group" aria-expanded={expanded} onClick={onToggle}>
        <Icon size={15} />
        <span id={titleId} className="wb-explore-group-label">{label}</span>
        <span className="wb-explore-count">{count}</span>
        <ChevronDownIcon size={13} />
      </button>
    </h2>
    {expanded ? <div className="wb-explore-list">{children}</div> : null}
  </section>
}

/**
 * The workspace a panel is made in.
 *
 * Three columns, because the three questions are different: what there is to read on the left, what
 * is being asked in the middle, and how it is drawn on the right. A form that asked all three in one
 * stack of dropdowns made a person scroll to compare a field with the picture it produced.
 */
export function ExplorePage() {
  const chartTypeId = useId()
  const renameId = useId()
  const renameInput = useRef<HTMLInputElement>(null)
  const [renaming, setRenaming] = useState<{ key: string; trigger: string; original: string; name?: Localized }>()
  const { homeKey } = useSpace()
  const { id: boardRef = '', panelId } = useParams()
  const id = workspaceRouteID(boardRef)
  const { t, locale } = useI18n()
  const space = useSpace()
  const navigate = useNavigate()

  const dashboardQuery = useQuery({ queryKey: ['dashboard', homeKey, id], queryFn: async () => {
    const result = await api.dashboard(id)
    if ((result.dashboard.groupId ?? '') !== homeKey) throw new Error(t('dashboards.notFound'))
    return { dashboard: parseDashboard(result.dashboard) }
  } })
  const dashboard = dashboardQuery.data?.dashboard
  // A panel is applied to a plan, not to the store, and the plan outlives this page. Reading the
  // stored body instead made a panel added a minute ago look like a panel that does not exist — so
  // editing it started over and asked for its dataset again.
  const boardDraft = dashboard ? dashboardDrafts.get(homeKey, dashboard.id) : null
  const body = boardDraft?.body ?? dashboard?.body ?? null
  const editing = body?.panels.find((one) => one.id === panelId)

  const [params] = useSearchParams()
  const sectionId = editing?.section ?? (!panelId ? params.get('section') ?? '' : '')
  const section = body?.sections?.find((one) => one.id === sectionId)
  const draftKey = panelId ?? (sectionId ? `new:${sectionId}` : 'new')
  const address = `${homeKey}:${id}:${draftKey}`
  const boardParams = new URLSearchParams(params)
  boardParams.delete('section')
  const returnToBoard = space.href(`/dashboard/${id}${boardParams.size ? `?${boardParams}` : ''}`)

  const [form, setForm] = useState<PanelForm | null>(null)
  const [needle, setNeedle] = useState('')
  const mapPickerId = useId()
  const [pendingMap, setPendingMap] = useState<{
    scope: string; path: string; role: ColumnRole; type: string; list: boolean; anchor: HTMLButtonElement
  }>()
  const [mapPaths, setMapPaths] = useState<{ scope: string; paths: string[] }>({ scope: '', paths: [] })
  const [pendingArray, setPendingArray] = useState<{ path: string; role: ColumnRole; warn: boolean; remember: boolean }>()
  const [fieldDetails, setFieldDetails] = useState<{ dataset?: string; root?: DatasetFieldNode; node?: DatasetFieldNode; measure?: DatasetMeasure; definition?: DatasetDefinition }>()
  const [problem, setProblem] = useState('')
  const [sourceOpen, setSourceOpen] = useState(false)
  const [sourceDraft, setSourceDraft] = useState('')
  const { phone } = useShell()
  const [mobileTab, setMobileTab] = useState<'fields' | 'preview' | 'config'>('preview')
  const { ref: mainRef, width: containerWidth } = useContainerWidth<HTMLElement>()
  const [fieldsOpen, setFieldsOpen] = usePaneOpen('explore.fields', true)
  const [configOpen, setConfigOpen] = usePaneOpen('explore.config', true)
  const [focused, setFocused] = useState(false)
  const compact = phone || containerWidth < 900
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
  const dirty = form !== null && baseline.current !== '' && JSON.stringify(form) !== baseline.current
  const navigation = useUnsavedNavigation(dirty)
  useBeforeUnload((event) => {
    if (!boardDraft) return
    event.preventDefault()
    event.returnValue = ''
  })

  useEffect(() => {
    if (!form || openedAddress.current !== address) return
    if (dirty) dashboardDrafts.setPanel(homeKey, id, draftKey, { form, baseVersion: openedVersion.current })
    else dashboardDrafts.clearPanel(homeKey, id, draftKey)
  }, [form, homeKey, id, draftKey, address, dirty])

  useEffect(() => {
    if (!dashboard || !body || (panelId && !editing) || (sectionId && !section)) return
    if (openedAddress.current === address) return
    openedAddress.current = address
    const original = editing ? readPanelForm(editing) : emptyForm()
    if (section) original.dataset = section.dataset
    baseline.current = JSON.stringify(original)
    const restored = dashboardDrafts.getPanel(homeKey, id, draftKey)
    openedVersion.current = restored?.baseVersion ?? boardDraft?.baseVersion ?? dashboard.version
    const opened = restored?.form ?? original
    const resolved = section ? { ...opened, dataset: section.dataset, timezone: '' } : opened
    setForm(resolved)
    setEditingCondition(null)
    setPendingArray(undefined)
    setRenaming(undefined)
    setSourceDraft(resolved.dataset)
    setSourceOpen(!section && !resolved.dataset)
    setProblem('')
  }, [dashboard, body, editing, section, sectionId, homeKey, id, panelId, draftKey, address, boardDraft?.baseVersion])

  const datasetsQuery = useDashboardDatasets(homeKey, sourceOpen)
  const datasets = datasetsQuery.data ?? []
  const shapeQuery = useQuery({
    queryKey: ['dataset-shape', homeKey, form?.dataset ?? '', 'metadata'],
    queryFn: () => api.datasetShape(form!.dataset, { group: homeKey, expressions: true }),
    enabled: Boolean(form?.dataset),
    staleTime: Infinity,
  })
  const shape = shapeQuery.data?.dataset
  const arraySupported = Boolean(shapeQuery.data?.sqlFeatures?.some((one) => one.name === 'UNNEST'))
  const membershipSupported = Boolean(shapeQuery.data?.sqlFunctions?.some((one) => one.name === 'array_contains'))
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
    keys: mapKeys, mapSupported: Boolean(shape?.mapLookup), arraySupported, membershipSupported, expanded: expandArrays ?? [],
  }), [shape, mapKeys, arraySupported, membershipSupported, expandArrays])
  const columns = useMemo(() => catalogColumns(catalog, membershipSupported), [catalog, membershipSupported])
  const fieldsByName = useMemo(() => new Map(columns.map((column) => [column.name, column])), [columns])
  const filterableColumns = columns.filter((column) => column.filter && (isScalarField(column.type) || column.type === 'array'))

  // A column can be offered as both a dimension and an aggregate, such as Group by quantity and Sum of quantity.
  const aggregateOnly = shape?.resultMode === 'aggregate'
  const dimensions = columns.filter((one) => one.show && one.type !== 'array')
  const measures = shape?.measures ?? []
  const dataDefinitions = shape?.dataDefinitions ?? []
  // Nothing until the panel is known: drawing every slot first and narrowing after is a page that
  // rearranges itself in front of the reader.
  const slots = form ? editorSlots(form.kind) : null
  // A column the dataset says may be added up is a number even when nobody declared a measure for
  // it: `sum(quantity)` is a real question, and the dataset already answered "yes, it may".
  // A number that may be added up is a measure whether or not it is also a point in time.
  const summable = columns.filter((one) => one.aggregate && one.type === 'number' && (!elementGrain || arrayParents(one.name).length))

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
      return `${name} ${op} ${t(LAST_SPAN_TEXT[span] ?? 'dashboards.lastDays')}`
    }
    return `${name} ${op} ${one.values.join(', ')}`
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
  const [folded, setFolded] = useState<{ scope: string; groups: Partial<Record<FieldGroup, boolean>> }>({ scope: '', groups: {} })
  const [branches, setBranches] = useState<{ scope: string; open: Record<string, boolean> }>({ scope: '', open: {} })
  const foldOf = (key: FieldGroup) => folded.scope === foldScope && Boolean(folded.groups[key])
  const toggleFold = (key: FieldGroup) => setFolded((current) => ({
    scope: foldScope,
    groups: { ...(current.scope === foldScope ? current.groups : {}), [key]: !foldOf(key) },
  }))

  const [tab, setTab] = useState<'chart' | 'content' | 'style'>('chart')

  // How a field gets into a slot, in order of how deliberate it is: the plus opens the list a slot
  // can hold, the drag puts it exactly where it is dropped, and a click on the left is the shortcut
  // to the side, which is where most fields belong.
  const [dragging, setDragging] = useState<{ name: string; kind: 'dimension' | 'measure' | 'filterable' } | null>(
    null,
  )

  const conditionField = filterableColumns.find((one) => one.name === editingCondition?.filter.field)
  const conditionValues = useQuery({
    queryKey: ['dataset-values', homeKey, form?.dataset ?? '', conditionField?.name ?? ''],
    queryFn: () => api.listColumnValues(form!.dataset, conditionField!.name, homeKey),
    enabled: Boolean(form?.dataset && conditionField?.show &&
      ['text', 'boolean'].includes(conditionField.type) && !conditionField.time && !arrayParents(conditionField.name).length),
    staleTime: 60_000,
  })
  const choices = (conditionValues.data?.rows ?? [])
    .flatMap(([value]) => value == null || value === '' ? [] : [String(value)])

  const addCondition = (field?: string, trigger = addConditionButton.current) => {
    const chosen = field ? filterableColumns.find((one) => one.name === field) : filterableColumns[0]
    if (!form || !chosen) return
    trigger?.focus({ preventScroll: true })
    setEditingCondition({ filter: { field: chosen.name, op: opsFor(chosen)[0], values: [] } })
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
  const fieldLabel = useCallback((name: string) => fieldPathLabel(shape, name, label), [shape, label])
  const displayedDetails = fieldDetails?.dataset === form?.dataset ? fieldDetails : undefined

  const patch = (next: Partial<PanelForm>) => setForm((current) => (current ? { ...current, ...next } : current))

  // A dimension clicked on the left lands in the rows: the side is what a question is usually cut by,
  // and the chip's menu moves it across once it is there. Clicking it again takes it out.
  const pickDimension = (name: string) => {
    if (!form) return
    // A level may carry a grain (`ordered_at@month`), so what is down the side is compared by the
    // column it names, not by the whole string.
    const same = (one: string) => one.split('@')[0] === name
    if (form.rows.some(same)) return patch({ rows: form.rows.filter((one) => !same(one)) })
    if (form.columns.some(same)) {
      return patch({ columns: form.columns.filter((one) => !same(one)) })
    }
    patch({ rows: [...form.rows, name] })
  }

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
    if (where === 'rows') return patch({ rows: next })
    patch({ columns: next })
  }

  const placeDimension = (name: string, where: 'rows' | 'columns') => {
    if (!form || !dimensions.some((one) => one.name === name)) return
    const same = (one: string) => one.split('@')[0] === name
    if (where === 'columns') {
      // Nothing can be cut by a column before something names a row, so the first field dropped on
      // `Columns` goes down the side — which is what it would have been anyway.
      if (form.rows.length === 0) {
        return patch({ rows: [name], columns: form.columns.filter((one) => !same(one)) })
      }
      if (form.rows.length <= 1 && same(form.rows[0])) return
    }
    patch({
      rows:
        where === 'rows'
          ? [...form.rows.filter((one) => !same(one)), name]
          : form.rows.filter((one) => !same(one)),
      columns:
        where === 'columns'
          ? [...form.columns.filter((one) => !same(one)), name]
          : form.columns.filter((one) => !same(one)),
    })
  }

  const rawChart = form?.kind === 'scatter' || form?.kind === 'histogram'
  const acceptsMetricDefinition = !elementGrain && !rawChart && form?.kind !== 'boxplot'
  const oneMeasure = form?.kind === 'number' || form?.kind === 'histogram' || Boolean(form && SLOTS[form.kind].series === 1)

  const placeMeasure = (spec: string) => {
    if (!form) return
    // Counting works on any column, so that is what a field lands as; the fold it should have is a
    // choice, and the chip's menu is where it is made. Picking `sum` for somebody because their column
    // happens to hold numbers is a guess, and a wrong one for an id.
    //
    // A declared measure is already a fold under a name: `impressions` is not a column to count, it is
    // `sum(impressions)` written down, and wrapping it again asks for a column nobody has.
    const declared = measures.some((one) => one.name === spec) || spec.startsWith('@')
    const field = fieldOf(measureBase(spec))
    if (rawChart && (!field?.show || field.type !== 'number')) return
    const count = elementGrain && !arrayParents(spec).length ? DISTINCT_COUNT : 'count'
    const folded = rawChart ? `col:${measureBase(spec)}` : declared || spec.includes(':') ? spec : `${count}:${spec}`
    if (form.measures.includes(folded)) return
    pickMeasure(folded)
  }

  const pickMeasure = (name: string) => {
    if (!form) return
    if (name.startsWith('@') && !acceptsMetricDefinition) return
    if (elementGrain && !supportsElementGrain(name)) return
    if (form.kind === 'scatter' || form.kind === 'histogram') name = `col:${measureBase(name)}`
    // A scatter plots columns, so the column is what goes in — `sum:amount` would be one point.
    if (form.measures.includes(name)) {
      const rest = form.measures.filter((one) => one !== name)
      return patch({ measures: rest.length > 0 ? rest : [''] })
    }
    // One number for the kinds that draw one: picking a second replaces the first rather than doing
    // nothing, which is what a click that seems ignored is.
    if (oneMeasure) return patch({ measures: [name] })
    if (form.measures.filter(Boolean).length >= 4) return
    patch({ measures: [...form.measures.filter(Boolean), name] })
  }

  const selectedKind = (kind: PanelForm['kind']) => {
    setForm((current) => {
      if (!current || kind === current.kind) return current
      const isRaw = (value: PanelForm['kind']) => value === 'scatter' || value === 'histogram'
      const keep = isRaw(current.kind) === isRaw(kind)
      const single = kind === 'number' || kind === 'histogram' || SLOTS[kind].series === 1
      const compatible = keep ? current.measures.filter((spec) => kind !== 'boxplot' ||
        !spec.startsWith('@') && (!current.expandArrays?.length || arrayParents(measureBase(spec)).length)) : []
      const measures = single ? compatible.slice(0, 1) : compatible
      return { ...current, kind, measures, rightAxis: keep && !single ? current.rightAxis : [] }
    })
  }

  const openSource = () => {
    if (!form || section) return
    setSourceDraft(form.dataset)
    setSourceOpen(true)
  }

  const applySource = () => {
    if (!form || section || !sourceDraft) return
    if (sourceDraft !== form.dataset) {
      const next = emptyForm(sourceDraft)
      setForm({ ...next, title: form.title, defaultLocale: form.defaultLocale })
      setNeedle('')
      setPendingMap(undefined)
      setPendingArray(undefined)
    }
    setSourceOpen(false)
  }

  const expandedCountLabel = t((expandArrays?.length ?? 0) > 1 ? 'dashboards.expandedRowCount' : 'dashboards.elementCount')
  const measureLabel = (spec: string) => spec === EXPANDED_COUNT ? expandedCountLabel
    : label(measures.find((one) => one.name === measureBase(spec))) || fieldLabel(measureBase(spec))

  const setMeasureFn = (at: number, fn: string) => {
    if (!form) return
    const base = measureBase(form.measures[at])
    const next = [...form.measures]
    next[at] = fn ? `${fn}:${base}` : base
    patch({ measures: next })
  }

  const onRight = (value: PanelForm, at: number) =>
    value.rightAxis.includes(measureKey(value.measures[at]))

  const toggleAxis = (at: number) => {
    if (!form) return
    const key = measureKey(form.measures[at])
    patch({
      rightAxis: form.rightAxis.includes(key)
        ? form.rightAxis.filter((one) => one !== key)
        : [...form.rightAxis, key],
    })
  }

  const question = useMemo(() => form ? buildQuestion(form) : undefined, [form])
  const ready = form !== null && formReady(form)
  const styled = form !== null && hasStyle(form.kind)
  const shownTab = tab === 'style' && !styled ? 'chart' : tab
  const keysOfAnswer = useMemo(() => form ? answerKeys(form) : [], [form])
  const declaredLabels = useMemo(() => fieldLabelsOf(shape, question), [shape, question])
  const shownName = (key: string, fallback = key) =>
    outputLabel(form?.labels?.[key], declaredLabels[key], locale, form?.defaultLocale, shape?.defaultLocale) ?? fallback
  const defaultFieldName = (key: string, language: Locale, own?: Localized, fallback = key) =>
    outputLabel(own, declaredLabels[key], language, form?.defaultLocale, shape?.defaultLocale) ?? fallback
  // One boxplot slot produces several percentiles. The median carries its label.
  const boxplotLabelKey = form?.kind === 'boxplot'
    ? question?.select.find(({ expr }) => expr.fn === 'percentile' && expr.args?.[1]?.value === '0.5')?.key : undefined
  const selectedMeasureKey = (spec: string) => boxplotLabelKey ?? measureKey(spec)
  const chipID = (slot: 'rows' | 'columns' | 'measures', spec: string) => `${renameId}-${slot}-${encodeURIComponent(spec)}`
  const renameOption = (key: string, trigger: string, fallback: string): MenuItem => ({
    label: t('dashboards.renameField'), icon: <PencilIcon size={13} />,
    onSelect: () => setRenaming({ key, trigger, original: fallback, name: form?.labels?.[key] }),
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
    if (entry.expr.kind === 'definition' || entry.expr.kind === 'call' && entry.expr.fn !== 'date_trunc') return true
    if (measures.some((one) => one.name === entry.expr?.name)) return true
    const group = question?.group ?? []
    const grouped = group.some(
      (at) => question?.select[at - 1]?.key === key,
    )
    return !grouped && fieldOf(fieldPathOf(entry.expr) ?? '')?.type === 'number'
  }
  const numericKeys = keysOfAnswer.filter(isNumeric)
  const compareTimes = filterableColumns.filter((one) => one.time && !arrayParents(one.name).length)
    .map((one) => ({ value: one.name, text: fieldLabel(one.name) }))
  const patchDisplay = (next: Partial<PanelForm['display']>) =>
    setForm((current) => (current ? { ...current, display: { ...current.display, ...next } } : current))

  // The preview is the panel itself, drawn by the same card a dashboard draws. It is rebuilt only
  // when what it asks has changed: a new object per render makes the card re-ask for the same answer,
  // which on a warehouse is a query nobody typed.
  const preview: DashboardPanel | null = useMemo(
    () =>
      form && ready
      ? {
          id: 'preview',
          x: 0,
          y: 0,
          w: 12,
          h: 8,
          dataset: form.dataset,
          question,
          viz: figure(form),
          title: trimLocalizedValue(form.title),
          filters: form.filters,
          ...(form.timezone ? { timezone: form.timezone } : {}),
          ...(form.format ? { format: form.format } : {}),
          ...(form.labels ? { labels: form.labels } : {}),
          ...(form.defaultLocale ? { defaultLocale: form.defaultLocale } : {}),
        }
      : null,
    [form, ready, question],
  )

  const previewFilters = useMemo(() => {
    const filters = section?.filters ?? []
    return groupConditions(filters, { ...defaultsOf(filters), ...readFilters(params, filters) })
  }, [section, params])

  // Nothing is awaited here: applying a panel is a write to memory and a route change, so there is no
  // moment in between for the button to say it is working on it.
  const apply = () => {
    if (!dashboard || !body || !form || !ready || (sectionId && !section)) return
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
        question: buildQuestion(form),
        viz: figure(form),
        // A panel nobody named has no name: the columns it happens to read are not a title, and a
        // string assembled out of them is one nobody can find later. It shows as untitled and can
        // be renamed from the panel's own pencil.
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
        baseVersion: boardDraft?.baseVersion ?? openedVersion.current,
      })
      dashboardDrafts.clearPanel(homeKey, id, draftKey)
      navigation.afterSave(returnToBoard)
    } catch (error) {
      setProblem(error instanceof Error ? error.message : String(error))
    }
  }

  if (dashboardQuery.isError || dashboard && ((panelId && !editing) || (sectionId && !section))) {
    return <main className="wb-main">
      <PageHead><h1 className="wb-page-title">{t('dashboards.exploreEdit')}</h1></PageHead>
      <div className="content"><p className="field-error">{dashboardQuery.error instanceof Error ? dashboardQuery.error.message : t('dashboards.notFound')}</p>
        <Button onClick={() => void dashboardQuery.refetch()}>{t('common.retry')}</Button>
        <Button variant="ghost" onClick={() => navigate(returnToBoard)}>{t('dashboards.back')}</Button>
      </div>
    </main>
  }
  if (dashboardQuery.isPending || !dashboard || !form || openedAddress.current !== address) {
    return <main className="wb-main">
      <PageHead><h1 className="wb-page-title">{t('dashboards.exploreNew')}</h1></PageHead>
      <div className="panel-loading"><Spinner /></div>
    </main>
  }

  const kinds: [Exclude<PanelForm['kind'], 'text'>, string][] = [
    ['bar', t('dashboards.chartBar')],
    ['line', t('dashboards.chartLine')],
    ['area', t('dashboards.chartArea')],
    ['pie', t('dashboards.chartPie')],
    ['sunburst', t('dashboards.chartSunburst')],
    ['funnel', t('dashboards.chartFunnel')],
    ['radar', t('dashboards.chartRadar')],
    ['heatmap', t('dashboards.chartHeatmap')],
    ['pivot', t('dashboards.chartPivot')],
    ['waterfall', t('dashboards.chartWaterfall')],
    ['sankey', t('dashboards.chartSankey')],
    ['boxplot', t('dashboards.chartBoxplot')],
    ['gauge', t('dashboards.chartGauge')],
    ['scatter', t('dashboards.chartScatter')],
    ['histogram', t('dashboards.chartHistogram')],
    ['divergingBar', t('dashboards.chartDiverging')],
    ['table', t('dashboards.chartTable')],
    ['number', t('dashboards.chartNumber')],
  ]
  // What the source can feed: a grid needs two things to cross, a scatter two raw numbers, a
  // histogram or a box one raw number, an axis one thing to name a row by. Before the source is
  // known nothing is greyed.
  // A raw number is one a reader may see row by row: shown, and a number. The platform refuses raw
  // values of any other column, so a kind that reads them is only offered where one exists.
  const rawNumbers = dimensions.filter((one) => one.type === 'number')
  const summed = summable.length
  const namers = dimensions.length
  const kindFits = (kind: PanelForm['kind']) => {
    if (!shape) return true
    if (kind === 'heatmap' || kind === 'sankey' || kind === 'pivot') return namers >= 2
    if (kind === 'scatter') return !aggregateOnly && rawNumbers.length >= 2
    if (kind === 'histogram') return !aggregateOnly && rawNumbers.length >= 1
    if (kind === 'boxplot') return summed >= 1
    if (SLOTS[kind].x) return namers >= 1
    return true
  }
  const needleLower = needle.trim().toLocaleLowerCase(locale)
  const localeOfFields = shape?.defaultLocale ?? 'en'
  const matches = (...values: string[]) => values.some((value) => value.toLocaleLowerCase(locale).includes(needleLower))
  const showExpandedCount = elementGrain && !rawChart && form.kind !== 'boxplot' && matches(expandedCountLabel)
  const columnGroups = COLUMN_ROLES.map((role) => ({
    role,
    columns: fieldsForRole(catalog, role, (field) => field.key ? matches(field.key.value, field.path)
      : fieldNodeMatches(field.node, needle, localeOfFields, locale, t)),
  }))
  const matchingMeasures = measures.filter((one) =>
    matches(one.name, label(one), fieldDescription(one.descriptions ?? one.description, localeOfFields, locale)))
  const matchingDefinitions = dataDefinitions.filter((one) => matches(definitionReference(one), one.description, one.expression))
  const kept = <T extends { name: string; labels?: Record<string, string> }>(list: T[]) =>
    needleLower ? list.filter((one) => matches(one.name, label(one))) : list

  const hasDefinition = (definition: DatasetDefinition) => definition.kind === 'metric'
    ? form.measures.includes(definitionReference(definition))
    : form.definitionFilters?.some((ref) => ref.name === definition.name && ref.version === definition.version) ?? false

  const toggleDefinition = (definition: DatasetDefinition) => {
    if (definition.kind === 'metric') {
      pickMeasure(definitionReference(definition))
      return
    }
    const previous = form.definitionFilters ?? []
    patch({ definitionFilters: hasDefinition(definition)
      ? previous.filter((ref) => ref.name !== definition.name || ref.version !== definition.version)
      : [...previous, { name: definition.name, version: definition.version }] })
  }

  const fieldDetailsButton = (name: string, inspect: () => void) =>
    <IconButton type="button" label={t('datasets.openColumnProperties', { name })} onClick={inspect}>
      <EyeIcon size={13} />
    </IconButton>

  const selectedPaths = {
    filterable: form.filters.map((one) => one.field),
    dimension: rawChart ? form.measures.map(measureBase) : [...form.rows, ...form.columns].map((one) => one.split('@')[0]),
    aggregatable: form.measures.filter((one) => measureFn(one) && measureFn(one) !== 'col').map(measureBase),
  }
  const toggleBranch = (key: string, open: boolean) => setBranches((current) => ({ scope: foldScope,
    open: { ...(current.scope === foldScope ? current.open : {}), [key]: open },
  }))
  const applyArrayChange = (path: string, role: ColumnRole) => {
    const change = arrayGrainChange(form, path)
    patch(change.next)
    if (!change.removing) toggleBranch(`${role}:${path}`, true)
    setPendingArray(undefined)
  }
  const requestArrayChange = (path: string, role: ColumnRole) => {
    const change = arrayGrainChange(form, path)
    let skipWarning = false
    try { skipWarning = localStorage.getItem(ARRAY_WARNING_PREF) === '1' } catch { /* storage is optional */ }
    const warn = change.multiplies && !skipWarning
    if (warn || change.dropsSelections) setPendingArray({ path, role, warn, remember: false })
    else applyArrayChange(path, role)
  }
  const arrayChange = pendingArray ? arrayGrainChange(form, pendingArray.path) : undefined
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
          {children.length ? <button type="button" className="wb-explore-field wb-explore-field-branch"
            aria-expanded={opened} title={title} onClick={() => toggleBranch(key, !opened)}>
            <ChevronDownIcon size={12} />
            <span className="wb-explore-field-name">{name}</span>
          </button> : <span className="wb-explore-field wb-explore-map-label" title={title}>
            <span className="wb-explore-field-name">{name}</span>
          </span>}
          {lookup && inScope ? <IconButton type="button" label={t('dashboards.mapAddKeysFor', { name: fieldLabel(path) })}
            aria-haspopup="dialog" aria-expanded={picking} aria-controls={picking ? mapPickerId : undefined}
            onClick={(event) => setPendingMap(picking ? undefined : {
              scope: mapScope, path, role, type: lookup.type, list: lookup.list, anchor: event.currentTarget,
            })}>
            <KeyIcon size={14} />
          </IconButton> : null}
          {array?.expandable && inScope ? <button type="button" className="wb-explore-array-action"
            aria-label={t(array.expanded ? 'dashboards.arrayStopFor' : 'dashboards.arrayAnalyzeFor', { name: fieldLabel(path) })}
            title={t(array.expanded ? 'dashboards.arrayStopFor' : 'dashboards.arrayAnalyzeFor', { name: fieldLabel(path) })}
            aria-pressed={array.expanded} onClick={() => requestArrayChange(path, role)}>
            {t(array.expanded ? 'dashboards.arrayExpanded' : 'dashboards.arrayAnalyze')}
          </button> : null}
          {role === 'filterable' && array?.membership && inScope ? <IconButton type="button"
            label={t('dashboards.arrayMembershipFor', { name: fieldLabel(path) })} aria-haspopup="dialog"
            onClick={(event) => addCondition(path, event.currentTarget)}><FunnelIcon size={13} /></IconButton> : null}
          {fieldDetailsButton(mapKey ? fieldLabel(path) : path, inspect)}
        </div>
        {opened ? children.map((child) => renderColumn(child, role)) : null}
      </div>
    }
    const kind = role === 'aggregatable' || (rawChart && role === 'dimension') ? 'measure' : role
    const atElement = arrayParents(path).length > 0
    const spec = `${rawChart ? 'col' : elementGrain && !atElement ? DISTINCT_COUNT : column.type === 'number' ? 'sum' : 'count'}:${path}`
    const canUse = inScope && fieldsByName.has(path) && (kind === 'filterable' ? column.filter && isScalarField(column.type)
      : kind === 'dimension' ? Boolean(slots?.rows && column.show)
      : rawChart ? role === 'dimension' && column.show && column.type === 'number'
      : column.aggregate && (form.kind !== 'boxplot' || !elementGrain || atElement))
    const active = selectedPaths[role].includes(path)
    return <div className="wb-explore-field-row" key={path} style={inset}>
      <button type="button" className="wb-explore-field" title={title}
        aria-pressed={canUse && kind !== 'filterable' ? active : undefined}
        aria-haspopup={!canUse || kind === 'filterable' ? 'dialog' : undefined}
        data-on={canUse && active ? '' : undefined} draggable={canUse}
        onDragStart={() => setDragging({ kind, name: kind === 'measure' ? spec : path })}
        onDragEnd={() => setDragging(null)}
        onClick={(event) => {
          if (!canUse) inspect()
          else if (kind === 'filterable') addCondition(path, event.currentTarget)
          else if (kind === 'dimension') pickDimension(path)
          else pickMeasure(spec)
        }}>
        <span className="wb-explore-field-name">{name}</span>
        {!canUse ? <EyeIcon size={13} /> : null}
      </button>
      {canUse ? fieldDetailsButton(mapKey ? fieldLabel(path) : path, inspect) : null}
    </div>
  }

  const addable = (where: 'rows' | 'columns' | 'measures'): MenuItem[] => {
    if (where !== 'measures') {
      const taken = new Set([...form.rows, ...form.columns].map((value) => value.split('@')[0]))
      return kept(dimensions).filter((one) => !taken.has(one.name))
        .map((one) => ({ label: fieldLabel(one.name), onSelect: () => placeDimension(one.name, where) }))
    }
    if (!oneMeasure && form.measures.filter(Boolean).length >= 4) return []
    if (rawChart) {
      return kept(rawNumbers).filter((one) => !form.measures.some((spec) => measureBase(spec) === one.name))
        .map((one) => ({ label: fieldLabel(one.name), onSelect: () => pickMeasure(`col:${one.name}`) }))
    }
    const taken = new Set(form.measures.filter(Boolean))
    return [
      ...(elementGrain && form.kind !== 'boxplot' && !taken.has(EXPANDED_COUNT)
        ? [{ label: expandedCountLabel, onSelect: () => pickMeasure(EXPANDED_COUNT) }] : []),
      ...kept(elementGrain ? [] : measures).filter((one) => !taken.has(one.name))
        .map((one) => ({ label: label(one), onSelect: () => pickMeasure(one.name) })),
      ...matchingDefinitions.filter((one) => acceptsMetricDefinition && one.kind === 'metric' && !taken.has(definitionReference(one)))
        .map((one) => ({ label: definitionReference(one), onSelect: () => toggleDefinition(one) })),
      ...kept(summable).filter((one) => !taken.has(`sum:${one.name}`))
        .map((one) => ({ label: `${t('dashboards.aggregateSum')} · ${fieldLabel(one.name)}`, onSelect: () => pickMeasure(`sum:${one.name}`) })),
    ]
  }

  const addFieldButton = (where: 'rows' | 'columns' | 'measures') => {
    const items = addable(where)
    if (!items.length) return null
    const hint = t(where === 'rows' ? 'dashboards.addRowHint' : where === 'columns' ? 'dashboards.addColumnHint' : 'dashboards.addMeasureHint')
    return <Menu label={hint} items={items.map((item) => ({ ...item, title: item.label }))} panelWidth={280} panelClassName="wb-explore-fields-menu"
      trigger={<button type="button" className="wb-explore-add" title={hint}>+</button>} />
  }

  const measureOptions = (name: string, at: number): MenuItem[] => {
    const options: MenuItem[] = []
    const column = fieldOf(measureBase(name))
    if (column && !rawChart) {
      const available: [string, MessageKey][] = []
      if (!aggregateOnly && column.show && form.rows.length + form.columns.length === 0) {
        available.push(['col', 'dashboards.aggregateRaw'])
      }
      const elementColumn = !elementGrain || arrayParents(column.name).length > 0
      if (column.show || column.aggregate) {
        if (elementColumn) available.push(['count', 'dashboards.aggregateCount'])
        available.push([DISTINCT_COUNT, 'dashboards.aggregateCountDistinct'])
      }
      if (elementColumn && column.aggregate && column.type === 'number') available.push(
        ['sum', 'dashboards.aggregateSum'], ['avg', 'dashboards.aggregateAvg'], ['max', 'dashboards.aggregateMax'],
        ['min', 'dashboards.aggregateMin'], ['percentile', 'dashboards.aggregateP90'],
      )
      options.push(...available.map(([fn, key]) => ({ label: t(key), checked: measureFn(name) === fn, onSelect: () => setMeasureFn(at, fn) })))
    }
    if (form.measures.filter(Boolean).length > 1 && (form.kind === 'bar' || form.kind === 'line' || form.kind === 'area')) {
      options.push({ label: t(onRight(form, at) ? 'dashboards.axisLeft' : 'dashboards.axisRight'), onSelect: () => toggleAxis(at) })
    }
    return options
  }

  // One axis of the sheet: the side, or the top. Both are chips of the same kind; the menu on a chip
  // is where its grain is chosen and where it moves across.
  const axisSlot = (where: 'rows' | 'columns') => (
    <div
      className="wb-explore-slot"
      role="group"
      data-drop={dragging?.kind === 'dimension' && dimensions.some((one) => one.name === dragging.name) ? '' : undefined}
      onDragOver={(event) => {
        if (dragging?.kind !== 'dimension' || !dimensions.some((one) => one.name === dragging.name)) return
        event.preventDefault()
        event.dataTransfer.dropEffect = 'copy'
      }}
      onDrop={(event) => {
        event.preventDefault()
        if (dragging?.kind === 'dimension') placeDimension(dragging.name, where)
        setDragging(null)
      }}
    >
      <span
        className="wb-explore-slot-name"
        title={where === 'columns' ? t('dashboards.columnsHint') : undefined}
      >
        {t(where === 'rows' ? 'dashboards.rows' : 'dashboards.columns')}
      </span>
      <div className="wb-explore-chips">
        {form[where].map((name, at) => {
          const [column, grain] = name.split('@')
          const field = fieldOf(column)
          const key = dimensionKey(name)
          const trigger = chipID(where, name)
          const original = fieldLabel(column)
          const nameOf = shownName(key, original)
          const choices: MenuItem[] = [renameOption(key, trigger, original)]
          if (field?.time) choices.push(...['', ...(GRAIN_CHOICES[field.type] ?? [])].map((unit) => ({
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
              <button
                type="button"
                className="wb-explore-chip-drop"
                aria-label={t('dashboards.remove')}
                onClick={() => pickDimension(name)}
              >
                ×
              </button>
            </span>
          )
        })}
        {addFieldButton(where)}
      </div>
    </div>
  )

  const source = <div className="wb-explore-dataset">
    {section ? <>
      <span title={section.title}>{section.title}</span>
      <strong title={form.dataset}>{shape?.name ?? form.dataset}</strong>
    </> : <Button size="sm" variant="secondary" onClick={openSource} title={t('dashboards.editSource')}>
      <SchemaIcon size={14} /><span>{shape?.name ?? (form.dataset || t('dashboards.groupChooseDataset'))}</span>
      <PencilIcon size={13} />
    </Button>}
  </div>

  return (
    <main ref={mainRef} className="wb-main wb-explore wb-explore-content" data-focus={focused || undefined}
      data-resizing={fieldsResize.resizing || configResize.resizing || undefined}
      style={{ '--explore-fields-width': `${fieldsResize.width}px`, '--explore-config-width': `${configResize.width}px` } as CSSProperties}>
      <PageHead toggle={<button type="button" className="wb-pane-switch" aria-label={t('dashboards.back')}
        onClick={() => navigate(returnToBoard)}><ChevronLeftIcon size={17} /></button>}
        action={<div className="wb-dashboard-actions wb-explore-actions">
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
          <Button size="sm" variant="primary" disabled={!ready} onClick={apply}>{t('dashboards.savePanel')}</Button>
        </div>}>
        <div className="wb-dashboard-heading"><h1 className="wb-explore-title">{editing ? t('dashboards.exploreEdit') : t('dashboards.exploreNew')}</h1>
          {compact ? null : source}
          {dirty ? <span className="wb-dashboard-dirty" role="status">{t('dashboards.unsaved')}</span> : null}</div>
      </PageHead>
      {problem ? <p className="field-error" role="alert">{problem}</p> : null}
      <Modal open={navigation.blocker.state === 'blocked'} onClose={navigation.cancel}
        title={t('dashboards.unsavedTitle')} description={t('dashboards.unsavedHint')}
        footer={<>
          <Button onClick={navigation.cancel}>{t('dashboards.keepEditing')}</Button>
          <Button variant="primary" onClick={navigation.discard}>{t('dashboards.leaveDraft')}</Button>
        </>}><span /></Modal>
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

          {columnGroups.map(({ role, columns }) => (
            <FieldSection key={role} kind={role} label={t(fieldUsageLabels[role])}
              count={columns.reduce((total, field) => total + field.count, role === 'aggregatable' && showExpandedCount ? 1 : 0)}
              expanded={!foldOf(role)} onToggle={() => toggleFold(role)}>
              {role === 'aggregatable' && showExpandedCount ?
                <div className="wb-explore-field-row">
                  <button type="button" className="wb-explore-field" aria-pressed={form.measures.includes(EXPANDED_COUNT)}
                    data-on={form.measures.includes(EXPANDED_COUNT) ? '' : undefined} onClick={() => pickMeasure(EXPANDED_COUNT)}>
                    <span className="wb-explore-field-name">{expandedCountLabel}</span>
                  </button>
                </div> : null}
              {columns.map((field) => renderColumn(field, role))}
            </FieldSection>
          ))}
          <FieldSection kind="measure" label={t('datasets.tabMeasures')} count={matchingMeasures.length}
            expanded={!foldOf('measure')} onToggle={() => toggleFold('measure')}>
            {matchingMeasures.map(one => <div className="wb-explore-field-row" key={one.name}>
              <button type="button" className="wb-explore-field" title={fieldTooltip(label(one), one.name)}
                data-on={form.measures.includes(one.name) ? '' : undefined} draggable={!rawChart && !elementGrain} disabled={rawChart || elementGrain}
                onDragStart={() => setDragging({ name: one.name, kind: 'measure' })}
                onDragEnd={() => setDragging(null)} onClick={() => pickMeasure(one.name)}>
                <span className="wb-explore-field-name">{label(one)}</span>
              </button>{fieldDetailsButton(one.name, () => setFieldDetails({ dataset: form.dataset, measure: measureFromShape(one) }))}
            </div>)}
          </FieldSection>
          <FieldSection kind="definitions" label={t('datasets.dataDefinitions')} count={matchingDefinitions.length}
            expanded={!foldOf('definitions')} onToggle={() => toggleFold('definitions')}>
            {matchingDefinitions.map((definition) => {
              const reference = definitionReference(definition)
              const apply = definition.kind === 'filter' || acceptsMetricDefinition
              const inspect = () => setFieldDetails({ dataset: form.dataset, definition })
              return <div className="wb-explore-field-row" key={reference}>
                <button type="button" className="wb-explore-field" title={reference}
                  aria-pressed={apply ? hasDefinition(definition) : undefined}
                  data-on={apply && hasDefinition(definition) ? '' : undefined}
                  onClick={apply ? () => toggleDefinition(definition) : inspect}>
                  <span className="wb-explore-field-name">{reference}</span>
                </button>
                {apply ? <IconButton type="button" label={t('datasets.openColumnProperties', { name: reference })} onClick={inspect}>
                  <EyeIcon size={13} />
                </IconButton> : null}
              </div>
            })}
          </FieldSection>
          {shape && columnGroups.every((group) => !group.columns.length) && !matchingMeasures.length && !matchingDefinitions.length
            ? <p className="wb-explore-empty">{t('common.nothingMatches')}</p> : null}
        </aside>
        {displayedDetails ? <DatasetFieldDrawer node={displayedDetails.node} measure={displayedDetails.measure} definition={displayedDetails.definition}
          defaultLocale={shape?.defaultLocale ?? 'en'} onClose={() => setFieldDetails(undefined)}>
          {displayedDetails.definition && (displayedDetails.definition.kind === 'filter' || acceptsMetricDefinition) ? (
            <Button size="sm" type="button" onClick={() => {
              toggleDefinition(displayedDetails.definition!)
              setFieldDetails(undefined)
            }}>{t(hasDefinition(displayedDetails.definition) ? 'dashboards.remove' : 'dashboards.add')}</Button>
          ) : null}
          {!elementGrain && !rawChart && displayedDetails.node?.depth === 0 && displayedDetails.node.column.dimension && displayedDetails.node.column.aggregatable ?
            <Button type="button" size="sm" onClick={() => {
              pickMeasure(`count:${displayedDetails.node!.column.name}`)
              setFieldDetails(undefined)
            }}>{t('datasets.fieldAddCount')}</Button> : null}
          {displayedDetails.root?.children.length ? <DatasetFieldTree nodes={[displayedDetails.root]} defaultLocale={localeOfFields} search={needle}
            onSelect={node => setFieldDetails({ ...displayedDetails, node })} /> : null}
        </DatasetFieldDrawer> : null}


        {!compact && fieldsVisible ? <PanelResize resize={fieldsResize} label={t('dashboards.mobileFields')} /> : null}

        <section id="wb-explore-preview" className="wb-explore-canvas" role={singlePane ? 'tabpanel' : undefined}
          aria-label={singlePane ? undefined : t('dashboards.mobilePreview')} aria-labelledby={singlePane ? 'wb-explore-mobile-preview' : undefined}
          hidden={!previewVisible} inert={!previewVisible}>
          <div className="wb-explore-slots">
            {elementGrain ? <div className="wb-explore-slot wb-explore-array-grain">
              <span className="wb-explore-slot-name">{t('dashboards.arrayGrain')}</span>
              <div className="wb-explore-chips">
                {expandArrays?.map((path) => <span key={path} className="wb-explore-chip">
                  <span className="wb-explore-chip-label" title={fieldLabel(path)}>{fieldLabel(path)}[]</span>
                  <button type="button" className="wb-explore-chip-drop"
                    aria-label={t('dashboards.arrayStopFor', { name: fieldLabel(path) })}
                    onClick={() => requestArrayChange(path, 'dimension')}>×</button>
                </span>)}
              </div>
            </div> : null}
            {/* Only the slots this kind reads: a pie has no second dimension, a number has no
                axis, and a field put there would never reach the picture. */}
            {slots?.rows ? axisSlot('rows') : null}
            {slots?.columns ? axisSlot('columns') : null}
            <div
              className="wb-explore-slot"
              role="group"
              hidden={!slots?.measures}
              data-drop={dragging && dragging.kind !== 'filterable' ? '' : undefined}
              onDragOver={(event) => {
                // A column may be dropped here to be counted, so the browser has to be told this is a
                // target: without preventDefault on dragover there is no drop at all, and the drag
                // simply ends where it started.
                if (dragging?.kind !== 'measure' && dragging?.kind !== 'dimension') return
                event.preventDefault()
                event.dataTransfer.dropEffect = 'copy'
              }}
              onDrop={(event) => {
                event.preventDefault()
                // A column dropped on the numbers is counted by it: `count(channel)` is an ordinary
                // question, and which slot a field went to is what makes it one or the other.
                if (dragging && dragging.kind !== 'filterable') placeMeasure(dragging.name)
                setDragging(null)
              }}
            >
              <span className="wb-explore-slot-name">{t('dashboards.measure')}</span>
              <div className="wb-explore-chips">
                {form.measures.filter(Boolean).map((name, at) => {
                  const key = selectedMeasureKey(name)
                  const trigger = chipID('measures', name)
                  const original = measureLabel(name)
                  const number = shownName(key, original)
                  const options = [renameOption(key, trigger, original), ...measureOptions(name, at)]
                  const aggregate = AGGREGATE_LABELS[measureFn(name)]
                  const operation = aggregate ? `${t(aggregate)} · ${original}` : original
                  const customized = number !== (pickText(declaredLabels[key], locale, shape?.defaultLocale) ?? original)
                  const summary = <span className="wb-explore-chip-label" title={fieldTooltip(customized ? number : operation, customized ? operation : measureBase(name))}>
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
                    <Menu label={customized ? number : original} items={options}
                      trigger={<button id={trigger} type="button" className="wb-explore-chip-pick-main"><ChevronDownIcon size={11} />{summary}</button>} />
                    <button
                      type="button"
                      className="wb-explore-chip-drop"
                      aria-label={t('dashboards.removeMeasure')}
                      onClick={() => pickMeasure(name)}
                    >
                      ×
                    </button>
                  </span>
                  )
                })}
                {addFieldButton('measures')}
              </div>
              {/* The count only earns its place where the kind caps it: three numbers on a bar
                  chart is not a number anybody needs to be told. */}
              {form.kind === 'pie' || form.kind === 'sunburst' ? (
                <span className="wb-explore-slot-count">
                  {Math.min(form.measures.filter(Boolean).length, 1)} / 1
                </span>
              ) : null}
            </div>
            <div
              className="wb-explore-slot wb-explore-slot-rows"
              aria-label={t('dashboards.conditions')}
              role="group"
              data-drop={dragging?.kind === 'filterable' ? '' : undefined}
              onDragOver={(event) => {
                if (dragging?.kind !== 'filterable') return
                event.preventDefault()
                event.dataTransfer.dropEffect = 'copy'
              }}
              onDrop={(event) => {
                event.preventDefault()
                if (dragging?.kind === 'filterable') addCondition(dragging.name)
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
                      ×
                    </button>
                  </div>
                })}
                {form.definitionFilters?.map((ref) => {
                  const reference = definitionReference(ref)
                  const definition = dataDefinitions.find((one) => one.name === ref.name && one.version === ref.version)
                  return <div className="wb-explore-condition-row" key={reference}>
                    {definition ? <button type="button" className="wb-explore-condition-summary" aria-haspopup="dialog"
                      title={reference} onClick={() => setFieldDetails({ dataset: form.dataset, definition })}>{reference}</button>
                      : <span className="wb-explore-condition-summary" title={reference}>{reference}</span>}
                    <button type="button" className="wb-explore-chip-drop"
                      aria-label={t('dashboards.removeConditionValue', { value: reference })}
                      onClick={() => patch({ definitionFilters: form.definitionFilters?.filter((one) =>
                        one.name !== ref.name || one.version !== ref.version) })}>×</button>
                  </div>
                })}
                <button
                  ref={addConditionButton}
                  type="button"
                  className="wb-explore-add"
                  aria-label={t('dashboards.addCondition')}
                  aria-haspopup="dialog"
                  disabled={filterableColumns.length === 0}
                  title={t('dashboards.addCondition')}
                  onClick={() => addCondition()}
                >
                  +
                </button>
              </div>
            </div>
          </div>

          <div className="wb-explore-preview">
            {preview ? (
              <ChartCard panel={asChartPanel(preview)} filters={previewFilters} fixedFilters={preview.filters} />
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
          {/* Three kinds of setting, named rather than drawn: what the picture is, what it is
              called and compared with, and how it is dressed. */}
          <div className="wb-explore-tabs" role="tablist" aria-label={t('dashboards.mobileConfig')}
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
                data-on={shownTab === value ? '' : undefined}
                disabled={value === 'style' && !styled}
                onClick={() => setTab(value)}
              >
                {t(key)}
              </button>
            ))}
          </div>

          <div id="wb-explore-config-panel" role="tabpanel" aria-labelledby={`wb-explore-config-${shownTab}-tab`}>
          {shownTab === 'chart' ? (
            <>
              <section className="wb-explore-chart-types">
                <div className="wb-explore-chart-types-head">
                  <h2 id={chartTypeId}>{t('dashboards.chartType')}</h2>
                  <span id={`${chartTypeId}-hint`}>{t('dashboards.chartTypeSamples')}</span>
                </div>
                <div className="wb-explore-chart-gallery" role="radiogroup" aria-labelledby={chartTypeId} aria-describedby={`${chartTypeId}-hint`}>
                  {kinds.map(([kind, label]) => (
                    <label key={kind} className="wb-explore-chart-choice" title={label}>
                      <input type="radio" name={chartTypeId} value={kind} checked={form.kind === kind}
                        disabled={form.kind !== kind && !kindFits(kind)} onChange={() => selectedKind(kind)} />
                      <span className="wb-explore-chart-choice-content">
                        <ChartKindPreview kind={kind} />
                        <span>{label}</span>
                      </span>
                    </label>
                  ))}
                </div>
              </section>
              {/* A grouped answer has an order, and the useful one is usually a number's rather
                  than the axis's: "the biggest regions first" is a question about the answer. */}
              {form.rows.length > 0 ? (
                <>
                  <Field label={t('dashboards.order')}>
                    <div className="wb-explore-pair">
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
                            {t('dashboards.orderByMeasure', { name: shownName(selectedMeasureKey(spec), measureLabel(spec)) })}
                          </option>
                        ))}
                      </Select>
                      <Select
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
                </>
              ) : null}

              {SLOTS[form.kind].stack && form.columns.length > 0 ? (
                <Field label={t('dashboards.stack')}>
                  <Select
                    value={form.stack ?? 'grouped'}
                    onChange={(event) => patch({ stack: event.target.value as PanelForm['stack'] })}
                  >
                    <option value="grouped">{t('dashboards.stackGrouped')}</option>
                    <option value="stacked">{t('dashboards.stackStacked')}</option>
                    <option value="percent">{t('dashboards.stackPercent')}</option>
                  </Select>
                </Field>
              ) : null}

              {/* How the panel writes its numbers down: the same figure is a different size in a
                  summary and in a detail list, so this belongs to the panel. A column of its own
                  overrides it under Content. */}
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

              <details className="wb-explore-advanced">
                <summary>{t('dashboards.more')}</summary>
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
              </details>
            </>
          ) : shownTab === 'content' ? (
            <>
              <LocalizedTextField label={t('dashboards.panelTitle')} value={form.title} maxLength={120}
                hint={t('contentLanguage.titleHint')}
                placeholder={(language) => (!languageValue(form.title, language).trim() && pickText(form.title, language, form.defaultLocale)) ||
                  t('dashboards.panelTitlePlaceholder')}
                onChange={(title) => patch({ title })} />

              <FieldsSection
                keys={keysOfAnswer}
                shown={shownName}
                defaultName={(key, language) => defaultFieldName(key, language, form.labels?.[key])}
                numeric={isNumeric}
                labels={form.labels}
                fields={form.display.fields}
                onLabels={(labels) => patch({ labels })}
                onFields={(fields) => patchDisplay({ fields })}
                t={t}
              />

              {displaySlots(form.kind).compare ? (
                <CompareSection
                  compare={form.display.compare}
                  times={compareTimes}
                  metrics={numericKeys.map((key) => ({ key, text: shownName(key) }))}
                  grain={false}
                  onChange={(compare) => patchDisplay({ compare })}
                  t={t}
                />
              ) : null}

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
          ) : (
            <StyleSection
              kind={form.kind}
              display={form.display}
              keys={keysOfAnswer}
              numericKeys={numericKeys}
              shown={shownName}
              twoAxes={form.rightAxis.length > 0}
              onChange={(display) => patch({ display })}
              t={t}
            />
          )}
          </div>
        </aside>

      </div>

      {editingCondition ? <ConditionEditor
        one={editingCondition.filter}
        columns={filterableColumns}
        choices={choices}
        label={fieldLabel}
        t={t}
        onChange={(next) => setEditingCondition((current) =>
          current ? { ...current, filter: { ...current.filter, ...next } } : current)}
        onRemove={editingCondition.at === undefined ? undefined : () => removeCondition(editingCondition.at!)}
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

      <Modal open={sourceOpen && !section} onClose={() => setSourceOpen(false)} size="sm"
        title={t('dashboards.dataset')} description={form.dataset ? t('dashboards.sourceHint') : undefined}
        footer={<>
          <Button onClick={() => setSourceOpen(false)}>{t('common.cancel')}</Button>
          <Button variant="primary" disabled={!sourceDraft} onClick={applySource}>{t('dashboards.apply')}</Button>
        </>}>
        <div className="dialog-stack">
          {datasetsQuery.isPending ? <Spinner /> : datasetsQuery.isError ? <>
            <p className="field-error" role="alert">{datasetsQuery.error.message}</p>
            <Button size="sm" onClick={() => void datasetsQuery.refetch()}>{t('common.retry')}</Button>
          </> : <Combobox aria-label={t('dashboards.dataset')} value={sourceDraft}
            onChange={setSourceDraft} placeholder={t('dashboards.dataset')}
            options={datasets.map((one) => ({ value: one.slug, label: one.name, keywords: one.slug }))} />}
        </div>
      </Modal>
    </main>
  )
}
