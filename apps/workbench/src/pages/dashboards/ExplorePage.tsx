import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { createPortal } from 'react-dom'
import { useBeforeUnload, useNavigate, useParams } from 'react-router-dom'
import { useQueries, useQuery } from '@tanstack/react-query'
import { workbenchApi as api } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { press } from '@console/lib/analytics'
import type { MessageKey } from '@console/i18n/locales'
import { SLOTS, type PanelUnit } from '../../chart-spec/spec'
import { useSpace } from '../../state/space'
import { dashboardDrafts } from '../../state/dashboardDraft'
import { PageHead, useUnsavedNavigation, usePaneOpen, useContainerWidth, usePanelResize, PanelResize, PANEL_HANDLE_WIDTH } from '../shell/Pane'
import { useShell } from '../shell/Shell'
import { Button, Combobox, Field, Input, Modal, Select, Spinner } from '@console/components/ui'
import {
  CheckIcon,
  ChevronDownIcon,
  NotePenIcon,
  MaximizeIcon,
  PanelLeftIcon,
  PanelRightIcon,
  PencilIcon,
  RefreshIcon,
  SchemaIcon,
} from '@console/components/icons'
import type { DashboardPanel, DatasetAnswer, DatasetShape, PanelFilter } from '@console/types'
import ChartCard, { validateAnswer } from '../../chart-spec/ChartCard'
import { KindIcon } from '../../chart-spec/kinds'
import { fieldLabelsOf, pickText } from '../../chart-spec/text'
import SqlEditor from './SqlEditor'
import './dashboard-content.css'
import {filterRowsOf, filtersOf,
  answerKeys,
  asChartPanel,
  parseDashboardBody,
  parseDashboard,
  buildQuestion,
  defaultsOf,
  displaySlots,
  emptyForm,
  figure,
  formReady,
  hasStyle,
  measureBase,
  measureFn,
  measureKey,
  nextRow,
  panelFilters,
  readPanelForm,
  type PanelForm,
  editorSlots,
} from './dashboard'
import { CompareSection, CURRENCIES, FieldsSection, StyleSection } from './PanelSettings'


// What a moment can be rounded to. The words are the platform's; each engine writes them its own
// way, which is the whole reason `bucket` exists as a function and not as a format string.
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
}

/**
 * The control a moment wants: a date, a date and a time, or a time of day. The native inputs size
 * themselves from what they hold, which a fixed width cannot.
 */
function momentInput(type?: string) {
  if (type === 'datetime' || type === 'instant') return 'datetime-local'
  if (type === 'time') return 'time'
  return 'date'
}

/**
 * The box one condition is edited in. It hangs under the row instead of growing out of it: the row is
 * one line among lines, and the controls are three fields — the two are not the same amount of room,
 * and a row that changes width when it is opened moves everything beside it.
 */
function ConditionBox({
  at,
  one,
  left,
  top,
  columns,
  choices,
  label,
  t,
  onChange,
  onRemove,
  onClose,
}: {
  at: number
  one: PanelFilter
  left: number
  top: number
  columns: DatasetShape['columns']
  choices: string[]
  label: (one?: { labels?: Record<string, string>; name: string }) => string
  t: (key: MessageKey) => string
  onChange: (next: Partial<PanelFilter>) => void
  onRemove: () => void
  onClose: () => void
}) {
  const field = columns.find((two) => two.name === one.field)
  // A moment compared with a typed string is a string comparison: the value for a time is a date, and
  // a span of them is two.
  const value = field?.time ? (
    one.op === 'last' ? (
      <Select
        aria-label={t('dashboards.lastSpan')}
        value={one.values[0] ?? 'now-7d'}
        onChange={(event) => onChange({ values: [event.target.value] })}
      >
        {LAST_SPANS.map((span) => (
          <option key={span} value={`now-${span}`}>
            {t(LAST_SPAN_TEXT[span] ?? 'dashboards.lastDays')}
          </option>
        ))}
      </Select>
    ) : (
      <div className="wb-explore-condition-box-span">
        <input
          type={momentInput(field.type)}
          aria-label={t('dashboards.from')}
          value={one.values[0] ?? ''}
          onChange={(event) => onChange({ values: [event.target.value, one.values[1] ?? ''] })}
        />
        {/* A span has two ends; `less than` has one, and a second box beside it would be a box with
            nothing to say. */}
        {one.op === 'range' ? (
          <>
            <span className="wb-explore-condition-box-dash">–</span>
            <input
              type={momentInput(field.type)}
              aria-label={t('dashboards.to')}
              value={one.values[1] ?? ''}
              onChange={(event) => onChange({ values: [one.values[0] ?? '', event.target.value] })}
            />
          </>
        ) : null}
      </div>
    )
  ) : (
    <Input
      type={field?.type === 'number' ? 'number' : 'text'}
      value={one.values[0] ?? ''}
      placeholder={t('dashboards.conditionValue')}
      list={choices.length > 0 ? `wb-cond-${at}` : undefined}
      onChange={(event) => onChange({ values: [event.target.value] })}
    />
  )

  return createPortal(
    <div
      className="wb-explore-condition-box"
      style={{ left: Math.max(8, Math.min(left, window.innerWidth - 16 * 16 - 12)), top }}
      role="dialog"
    >
      <Field label={t('dashboards.filterColumn')}>
        <Select
          value={one.field}
          onChange={(event) => {
            const next = event.target.value
            // A moment is asked about as a span: arriving at a time column with `=` still chosen
            // leaves one date box asking for a single instant nobody wants.
            const nextField = columns.find((two) => two.name === next)
            onChange({ field: next, values: [], op: opsFor(nextField)[0] })
          }}
        >
          {columns
            .filter((two) => two.filter)
            .map((two) => (
              <option key={two.name} value={two.name}>
                {label(two)}
              </option>
            ))}
        </Select>
      </Field>
      <Field label={t('dashboards.filterOp')}>
        <Select
          value={one.op}
          onChange={(event) => onChange({ op: event.target.value as PanelFilter['op'] })}
        >
          {opsFor(field).map((op) => (
            <option key={op} value={op}>
              {t(OP_TEXT[op])}
            </option>
          ))}
        </Select>
      </Field>
      <Field label={t('dashboards.conditionValue')}>{value}</Field>
      {choices.length > 0 ? (
        <datalist id={`wb-cond-${at}`}>
          {choices.map((one) => (
            <option key={one} value={one} />
          ))}
        </datalist>
      ) : null}
      <div className="wb-explore-condition-box-actions">
        <Button size="sm" variant="ghost" onClick={onRemove}>
          {t('dashboards.remove')}
        </Button>
        <Button size="sm" variant="primary" onClick={onClose}>
          {t('dashboards.done')}
        </Button>
      </div>
    </div>,
    document.body,
  )
}

/**
 * What can be asked of a column, by what it holds: a number is compared by size, a moment by span or by
 * size, and anything else by being one of a set or by containing something.
 */
function opsFor(field?: { time?: boolean; type?: string }): PanelFilter['op'][] {
  // A moment is a span or a bound; a number is a value or a bound; anything else is a value, a set, or
  // something it contains.
  // A moment is asked about as a span, a bound, or a span that moves: "the last seven days" is not
  // a date and cannot be typed as one.
  if (field?.time) return ['range', 'last', 'gt', 'gte', 'lt', 'lte']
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

/**
 * The workspace a panel is made in.
 *
 * Three columns, because the three questions are different: what there is to read on the left, what
 * is being asked in the middle, and how it is drawn on the right. A form that asked all three in one
 * stack of dropdowns made a person scroll to compare a field with the picture it produced.
 */
export function ExplorePage() {
  const { homeKey } = useSpace()
  const { id = '', panelId } = useParams()
  const { t, locale, fieldText } = useI18n()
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

  const [form, setForm] = useState<PanelForm | null>(null)
  const [link, setLink] = useState('')
  const [needle, setNeedle] = useState('')
  const [problem, setProblem] = useState('')
  const [sourceMode, setSourceMode] = useState<'choose' | 'dataset' | 'sql' | null>(null)
  const [draftSQL, setDraftSQL] = useState('')
  const [sourceDraft, setSourceDraft] = useState<{ dataset: string; domainId: string } | null>(null)
  const { phone } = useShell()
  const [mobileTab, setMobileTab] = useState<'fields' | 'preview' | 'config'>('preview')
  const { ref: mainRef, width: containerWidth } = useContainerWidth<HTMLElement>()
  const [fieldsOpen, setFieldsOpen] = usePaneOpen('explore.fields', true)
  const [configOpen, setConfigOpen] = usePaneOpen('explore.config', true)
  const [focused, setFocused] = useState(false)
  const compact = phone || containerWidth < 1100
  const singlePane = compact && !focused
  const fieldsVisible = !focused && (compact ? mobileTab === 'fields' : fieldsOpen)
  const configVisible = !focused && (compact ? mobileTab === 'config' : configOpen)
  const previewVisible = focused || !compact || mobileTab === 'preview'
  const [configWidth, setConfigWidth] = useState(280)
  const fieldsResize = usePanelResize({
    storageKey: 'wb.pane.width:explore.fields', initialWidth: 220, minWidth: 180, maxWidth: 340,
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
  const [refreshKey, setRefreshKey] = useState(0)
  const openedAddress = useRef('')
  const baseline = useRef('')
  const openedVersion = useRef(0)
  const formPrint = JSON.stringify({ form, link })
  const sourceDirty = form !== null && sourceMode !== null && sourceMode !== 'choose' &&
    ((sourceDraft?.domainId ?? '') !== (form.domainId ?? '') ||
      (sourceMode === 'sql' ? draftSQL !== form.sql : (sourceDraft?.dataset ?? '') !== form.dataset))
  const dirty = form !== null && baseline.current !== '' && (formPrint !== baseline.current || sourceDirty)
  const navigation = useUnsavedNavigation(dirty)
  useBeforeUnload((event) => {
    if (!boardDraft) return
    event.preventDefault()
    event.returnValue = ''
  })

  useEffect(() => {
    if (!form || openedAddress.current !== `${homeKey}:${id}:${panelId ?? 'new'}`) return
    if (dirty) dashboardDrafts.setPanel(homeKey, id, panelId ?? 'new', { form, link, baseVersion: openedVersion.current,
      ...(sourceMode ? { source: { mode: sourceMode, sql: draftSQL, dataset: sourceDraft?.dataset ?? '', domainId: sourceDraft?.domainId } } : {}) })
    else dashboardDrafts.clearPanel(homeKey, id, panelId ?? 'new')
  }, [form, link, homeKey, id, panelId, dirty, sourceMode, draftSQL, sourceDraft])

  // Which step of the source dialog is open. The choice comes first and is a choice rather than a
  // default: a panel asks either through a declared dataset — where the columns, their names and what
  // they may be used for are already written down — or through a statement it writes itself, which is
  // checked like any other but has nothing declared behind it. Starting in one of them would be the
  // platform deciding that for whoever is asking.

  // Opened once per address: a refetch after a save must not throw away what is being typed.
  useEffect(() => {
    if (!dashboard || !body || panelId && !editing) return
    const address = `${homeKey}:${id}:${panelId ?? 'new'}`
    if (openedAddress.current === address) return
    openedAddress.current = address
    const original = editing ? readPanelForm(editing) : emptyForm('')
    const originalLink = editing ? body.links?.find((one) => one.from.panel === editing.id)?.to.filter ?? '' : ''
    baseline.current = JSON.stringify({ form: original, link: originalLink })
    const restored = dashboardDrafts.getPanel(homeKey, id, panelId ?? 'new')
    openedVersion.current = restored?.baseVersion ?? boardDraft?.baseVersion ?? dashboard.version
    const opened = restored?.form ?? original
    setForm(opened)
    setApplied(opened.filters)
    setEditingCondition(null)
    setLink(restored?.link ?? originalLink)
    setSourceDraft({ dataset: restored?.source?.dataset ?? opened.dataset, domainId: restored?.source?.domainId ?? opened.domainId ?? '' })
    setDraftSQL(restored?.source?.sql ?? opened.sql)
    setSourceMode(restored?.source?.mode ?? (!editing && !restored ? 'choose' : null))
    setProblem('')
  }, [dashboard, body, editing, homeKey, id, panelId, boardDraft?.baseVersion])

  const datasetsQuery = useQuery({
    queryKey: ['datasets', homeKey],
    queryFn: async () => {
      const first = await api.listDatasets({ home: homeKey, pageSize: 100 })
      const items = [...first.items]
      for (let page = 2; items.length < first.total; page++) {
        const next = await api.listDatasets({ home: homeKey, pageSize: 100, page })
        if (!next.items.length) break
        items.push(...next.items)
      }
      return { ...first, items }
    },
    staleTime: 60_000,
  })
  const datasets = (datasetsQuery.data?.items ?? []).filter((one) => one.canQuery !== false)


  // The columns a panel can name come from one of two places, and nothing else on this page has to
  // know which: a declared dataset answers with what it says about itself, and a statement answers
  // with the columns it returned. The second is a reading of the answer, not a declaration — it is
  // enough to offer a field, and it is never what authorization is decided on.
  const domainsQuery = useQuery({
    queryKey: ['dataset-domains', 'workbench', homeKey],
    queryFn: () => api.listDatasetDomains(homeKey),
    enabled: sourceMode === 'sql' || sourceMode === 'dataset',
    staleTime: 60_000,
  })
  const draftDomain = sourceDraft?.domainId ?? ''
  const sourceDatasets = draftDomain ? datasets.filter((one) => one.domainId === draftDomain) : datasets
  const shapeQuery = useQuery({
    queryKey: ['dataset-shape', homeKey, form?.dataset ?? ''],
    queryFn: () => api.datasetShape(form!.dataset, { group: homeKey }),
    enabled: form?.mode === 'dataset' && Boolean(form?.dataset),
    staleTime: Infinity,
  })
  const statement = form?.mode === 'sql' ? form.sql.trim() : ''
  const answerQuery = useQuery({
    queryKey: ['chart', homeKey, JSON.stringify({ panel: { sql: statement, domainId: form?.domainId || undefined }, filters: [] })],
    queryFn: async () => validateAnswer(await api.askStatement(statement, homeKey, form?.domainId || undefined)),
    enabled: statement !== '',
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnMount: false,
    refetchOnReconnect: false,
  })
  const answerFields = fieldText(answerQuery.error)
  const shape: DatasetShape | undefined =
    form?.mode === 'sql' ? shapeOfAnswer(answerQuery.data) : shapeQuery.data?.dataset

  // A number that may be added up is a measure, so it is listed there and not among the things
  // that name a row.
  // Anything a value can be shown from names a row — a date and a timestamp included, which were
  // missing here while the only thing that needed one was a chart nobody could build yet.
  // A column that may be shown is a dimension here, even when it may also be added up: `quantity`
  // grouped by and `sum(quantity)` are two different questions about the same column, and a list
  // that hid it from one of them would be answering the platform's question instead of the reader's.
  const dimensions = (shape?.columns ?? []).filter((one) => one.show)
  const measures = shape?.measures ?? []
  // Nothing until the panel is known: drawing every slot first and narrowing after is a page that
  // rearranges itself in front of the reader.
  const slots = form ? editorSlots(form.kind) : null
  // A column the dataset says may be added up is a number even when nobody declared a measure for
  // it: `sum(quantity)` is a real question, and the dataset already answered "yes, it may".
  // A number that may be added up is a measure whether or not it is also a point in time.
  const summable = (shape?.columns ?? []).filter((one) => one.aggregate)
  // Every other column. It cannot name a row and cannot be added up, but `count(order_no)` is a
  // question about it — and on a table of 277 columns, most of them are here.
  const others = (shape?.columns ?? []).filter((one) => !one.show && !one.aggregate)

  const conditionSummary = (one: PanelFilter) => {
    const field = fieldOf(one.field)
    const name = label(field) || one.field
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
    return `${name} ${op} ${end(one.values[0])}`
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

  // Which condition is open for editing, and where its box hangs. A condition reads as one line —
  // `created_at last 7 days` — and the controls that change it live in a dropdown under that line:
  // the row keeps the room a reader needs, the box takes the room an editor needs, and neither one
  // pushes the other out of place.
  const [editingCondition, setEditingCondition] = useState<{ at: number; left: number; top: number } | null>(
    null,
  )
  const conditionSlot = useRef<HTMLDivElement>(null)
  const [openingNew, setOpeningNew] = useState(false)

  // A group folds. A search opens every group, because a result nobody can see is not a result.
  // The conditions the preview is actually asking with. Editing a condition changes the draft, not
  // this — a filter typed into a box is not a request, and a query per keystroke is how a warehouse
  // gets loaded by somebody who has not asked anything yet.
  const [applied, setApplied] = useState<PanelFilter[]>([])
  const [folded, setFolded] = useState<Record<string, boolean>>({})
  const foldOf = (key: string) => Boolean(folded[key]) && needle.trim() === ''
  const toggleFold = (key: string) => setFolded((current) => ({ ...current, [key]: !current[key] }))

  // Which chip has its menu open. A chip is a thing with options, not a delete button.
  const [menu, setMenu] = useState<
    { kind: 'measure'; at: number } | { kind: 'dimension'; where: 'rows' | 'columns'; at: number } | null
  >(null)
  const [tab, setTab] = useState<'chart' | 'content' | 'style'>('chart')

  // How a field gets into a slot, in order of how deliberate it is: the plus opens the list a slot
  // can hold, the drag puts it exactly where it is dropped, and a click on the left is the shortcut
  // to the side, which is where most fields belong.
  const [dragging, setDragging] = useState<{ name: string; kind: 'dimension' | 'measure' } | null>(
    null,
  )
  const [adding, setAdding] = useState<'rows' | 'columns' | 'measures' | null>(null)

  // Every condition is a row of its own: the column, the operator and the value live where the
  // condition is read, and a row with no value simply contributes nothing.
  const conditionValues = useQueries({
    queries: (form?.filters ?? []).map((one) => {
      const field = shape?.columns.find((two) => two.name === one.field)
      return {
        queryKey: ['dataset-values', homeKey, form?.dataset ?? '', one.field, form?.domainId],
        queryFn: () => api.listColumnValues(form!.dataset, one.field, homeKey, form?.domainId),
        // A moment or a number has too many values to be worth listing, and a statement has no
        // declared column to list them from.
        enabled:
          form?.mode === 'dataset' &&
          Boolean(form.dataset && one.field) &&
          ['text', 'boolean'].includes(field?.type ?? ''),
        staleTime: 60_000,
      }
    }),
  })
  const choicesFor = (at: number) =>
    (conditionValues[at]?.data?.rows ?? [])
      .map((row) => (row[0] === null ? '' : String(row[0])))
      .filter((value) => value !== '')

  const addCondition = (field?: string) => {
    if (!form) return
    // A column dropped here has to be one the dataset lets a condition read: the others cannot be
    // compared, and a condition nobody can fill in is worse than not dropping it.
    const chosen = field
      ? (shape?.columns ?? []).find((one) => one.name === field && one.filter)?.name
      : (shape?.columns ?? []).find((one) => one.filter)?.name
    if (!chosen) return
    // A moment is a span: arriving with `=` would ask for one instant and hide the second date.
    const op = fieldOf(chosen)?.time ? 'range' : 'eq'
    patch({ filters: [...form.filters, { field: chosen, op, values: [] }] })
    // Nothing about it has been chosen yet, so its box opens: a row reading `created_at between —`
    // claims a condition somebody has not written.
    // The row does not exist until this renders, so the box is placed on the frame after it: a box
    // hung from a row nobody has measured opens in the wrong place, or over the row it edits.
    setOpeningNew(true)
  }

  const fieldOf = (name: string) => (shape?.columns ?? []).find((one) => one.name === name)

  const setCondition = (at: number, next: Partial<PanelFilter>) => {
    if (!form) return
    patch({ filters: form.filters.map((one, index) => (index === at ? { ...one, ...next } : one)) })
  }

  // A field is read under its display name, in the reader's language, then the dataset's, then
  // whichever language wrote one — the same order a chart's header uses. A field nobody named is
  // printed under the machine name it is asked with.
  const label = useCallback(
    (one?: { labels?: Record<string, string>; name: string }) =>
      pickText(one?.labels, locale, shape?.defaultLocale) ?? one?.name ?? '',
    [locale, shape?.defaultLocale],
  )

  // A chip's menu closes on a click elsewhere or on Escape, like any other menu: the only way out
  // of one should not be picking something from it.
  useEffect(() => {
    if (!menu && !adding) return
    const away = (event: MouseEvent) => {
      const target = event.target as HTMLElement | null
      if (
        target?.closest('.wb-explore-menu') ||
        target?.closest('.wb-explore-chip-pick') ||
        target?.closest('.wb-explore-add')
      ) {
        return
      }
      setMenu(null)
      setAdding(null)
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      setMenu(null)
      setAdding(null)
    }
    document.addEventListener('mousedown', away)
    document.addEventListener('keydown', escape)
    return () => {
      document.removeEventListener('mousedown', away)
      document.removeEventListener('keydown', escape)
    }
  }, [menu, adding])

  // A condition somebody just added opens its box under the row it now has.
  useEffect(() => {
    if (!openingNew) return
    setOpeningNew(false)
    const rows = conditionSlot.current?.querySelectorAll('.wb-explore-condition-row') ?? []
    const last = rows[rows.length - 1]?.getBoundingClientRect()
    if (!last) return
    setEditingCondition({ at: rows.length - 1, left: last.left, top: last.bottom + 4 })
  }, [openingNew])

  // The box under a condition closes the same way, and also when the page moves under it: it is
  // placed where the row was when it opened, and a row that scrolled away is not the row it edits.
  useEffect(() => {
    if (!editingCondition) return
    const close = () => setEditingCondition(null)
    const away = (event: MouseEvent) => {
      const target = event.target as HTMLElement | null
      if (target?.closest('.wb-explore-condition-box') || target?.closest('.wb-explore-condition-row')) {
        return
      }
      close()
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') close()
    }
    document.addEventListener('mousedown', away)
    document.addEventListener('keydown', escape)
    document.addEventListener('scroll', close, true)
    window.addEventListener('resize', close)
    return () => {
      document.removeEventListener('mousedown', away)
      document.removeEventListener('keydown', escape)
      document.removeEventListener('scroll', close, true)
      window.removeEventListener('resize', close)
    }
  }, [editingCondition])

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
    patch({
      rows: [...form.rows, name],
    })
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
    if (!form) return
    if (where === 'columns') {
      // Nothing can be cut by a column before something names a row, so the first field dropped on
      // `Columns` goes down the side — which is what it would have been anyway.
      if (form.rows.length === 0) {
        return patch({ rows: [name], columns: form.columns.filter((one) => one !== name) })
      }
      if (form.rows.length <= 1 && form.rows[0] === name) return
    }
    const same = (one: string) => one.split('@')[0] === name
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

  const placeMeasure = (spec: string) => {
    if (!form) return
    // Counting works on any column, so that is what a field lands as; the fold it should have is a
    // choice, and the chip's menu is where it is made. Picking `sum` for somebody because their column
    // happens to hold numbers is a guess, and a wrong one for an id.
    //
    // A declared measure is already a fold under a name: `impressions` is not a column to count, it is
    // `sum(impressions)` written down, and wrapping it again asks for a column nobody has.
    const declared = (shape?.measures ?? []).some((one) => one.name === spec)
    const folded = form.mode === 'sql' ? spec : form.kind === 'scatter' ? `col:${measureBase(spec)}` : declared || spec.includes(':') ? spec : `count:${spec}`
    if (form.measures.includes(folded)) return
    pickMeasure(folded)
  }

  const pickMeasure = (name: string) => {
    if (!form) return
    if (form.mode === 'sql') name = measureBase(name)
    else if (form.kind === 'scatter') name = `col:${measureBase(name)}`
    // A scatter plots columns, so the column is what goes in — `sum:amount` would be one point.
      if (form.measures.includes(name)) {
      const rest = form.measures.filter((one) => one !== name)
      return patch({ measures: rest.length > 0 ? rest : [''] })
    }
    // One number for the kinds that draw one: picking a second replaces the first rather than doing
    // nothing, which is what a click that seems ignored is.
    const single = SLOTS[form.kind].series === 1
    if (single) return patch({ measures: [name] })
    if (form.measures.filter(Boolean).length >= 4) return
    patch({ measures: [...form.measures.filter(Boolean), name] })
  }

  // A join is written where the rest of the panel is configured, and it is the one thing here that
  // is not a single choice: a table, two keys, and what to bring back.
  // A source change is structural — another table, another join — so it is edited as a draft and
  // applied once. That gives the preview one honest moment instead of one per keystroke.
  const openSource = () => {
    if (!form) return
    setSourceDraft({ dataset: form.dataset, domainId: form.domainId ?? '' })
    setDraftSQL(form.sql)
    // A panel that already asks one way opens on that way; a new one is asked which.
    setSourceMode(form.mode === 'dataset' && form.dataset ? 'dataset' : form.mode)
  }

  const closeSource = () => {
    setSourceMode(null)
    setSourceDraft(null)
  }

  const patchDraft = (next: Partial<{ dataset: string; domainId: string }>) =>
    setSourceDraft((current) => (current ? { ...current, ...next } : current))

  const applySource = () => {
    if (!form) return
    if (sourceMode === 'sql') {
      if (draftSQL.trim() === '') return
      // A statement has no declared columns to keep: what was chosen by name may not be in the
      // answer, and a panel naming columns it does not have is a card that says so.
      patch({
        mode: 'sql',
        sql: draftSQL.trim(),
        domainId: draftDomain || undefined,
        dataset: '',
        rows: [],
        columns: [],
        measures: [''],
        filters: [],
        rightAxis: [],
      })
      setApplied([])
      setLink('')
      closeSource()
      return
    }
    if (!sourceDraft) return
    const changed = sourceDraft.dataset !== form.dataset
    patch({
      mode: 'dataset',
      sql: '',
      dataset: sourceDraft.dataset,
      domainId: draftDomain || undefined,
      // Another dataset means the columns named so far are not there any more.
      ...(changed ? { rows: [], columns: [], measures: [''], filters: [], rightAxis: [] } : {}),
    })
    closeSource()
  }

  const measureLabel = (spec: string) =>
    label(measures.find((one) => one.name === measureBase(spec))) ||
    label(shape?.columns.find((one) => one.name === measureBase(spec))) ||
    measureBase(spec)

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

  // A statement is already a question; only a panel over a dataset has a tree to build. Building one
  // for a statement would be a second opinion about what it reads.
  const question = useMemo(
    () => (form && form.mode === 'dataset' ? buildQuestion(form) : {}),
    [form],
  )
  const ready = form !== null && formReady(form)
  // A kind with nothing to dress greys its Style tab; one that was open falls back to the chart.
  const styled = form !== null && hasStyle(form.kind)
  const shownTab = tab === 'style' && !styled ? 'chart' : tab

  // The keys the answer will carry: a dataset panel's are the question's own, a statement's are the
  // columns it returned. Fields, rules and comparisons all name these.
  const keysOfAnswer = useMemo(
    () => (form ? answerKeys(form, answerQuery.data?.columns ?? []) : []),
    [form, answerQuery.data?.columns],
  )
  // A declared name for a key — a dataset's own label, or the one a bucket or an aggregate reads under.
  const declaredLabels = useMemo(
    () => (form?.mode === 'dataset' ? fieldLabelsOf(shape, question) : {}),
    [form?.mode, shape, question],
  )
  const shownName = (key: string) =>
    pickText(form?.labels?.[key], locale, form?.defaultLocale) ??
    pickText(declaredLabels[key], locale, shape?.defaultLocale) ??
    key
  const isNumeric = (key: string) => {
    if (!form) return false
    if (form.mode === 'sql') return shape?.columns.find((one) => one.name === key)?.type === 'number'
    const entry = ((question.select as { key: string; expr?: { kind?: string; name?: string } }[] | undefined) ?? []).find(
      (one) => one.key === key,
    )
    if (!entry?.expr) return false
    if (entry.expr.kind === 'call') return true
    if (measures.some((one) => one.name === entry.expr?.name)) return true
    const group = (question.group as number[] | undefined) ?? []
    const grouped = group.some(
      (at) => (question.select as { key: string }[] | undefined)?.[at - 1]?.key === key,
    )
    return !grouped && shape?.columns.find((one) => one.name === entry.expr?.name)?.type === 'number'
  }
  const numericKeys = keysOfAnswer.filter(isNumeric)
  // What a period can be read on: a declared time column, or a column of a statement's answer whose
  // values are dates.
  const compareTimes = useMemo(() => {
    if (!form) return []
    if (form.mode === 'dataset') {
      return (shape?.columns ?? [])
        .filter((one) => one.time && one.filter)
        .map((one) => ({ value: one.name, text: label(one) }))
    }
    const answer = answerQuery.data
    if (!answer) return []
    return answer.columns
      .filter((_, at) => {
        const values = answer.rows.map((row) => row[at]).filter((one) => one !== null && one !== '')
        return values.length > 0 && values.every((one) => /^\d{4}-\d{2}-\d{2}/.test(String(one)))
      })
      .map((name) => ({ value: name, text: name }))
  }, [form, label, shape, answerQuery.data])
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
          ...(form.mode === 'sql'
            ? { sql: form.sql.trim() }
            : { dataset: form.dataset, question }),
          ...(form.domainId ? { domainId: form.domainId } : {}),
          viz: figure(form),
          // A stored title may be written once per language; the preview shows the reader's one
          // until the author types a replacement.
          title:
            form.title.trim() ||
            (typeof form.storedTitle === 'string' ? form.storedTitle : pickText(form.storedTitle, locale)) ||
            '',
          filters: applied,
          ...(form.timezone ? { timezone: form.timezone } : {}),
          ...(form.format ? { format: form.format } : {}),
          ...(form.labels ? { labels: form.labels } : {}),
          ...(form.defaultLocale ? { defaultLocale: form.defaultLocale } : {}),
          ...(form.timezone ? { timezone: form.timezone } : {}),
        }
      : null,
    [form, ready, question, applied, locale],
  )

  // The narrowing the preview asks with, in the same shape the card expects, built once per panel
  // rather than once per render — a new array is a new question as far as the card can tell. A
  // comparison needs a period: the board's date filters are where a period comes from, so the
  // preview reads them at their defaults.
  const boardFilters = useMemo(() => filtersOf(filterRowsOf(body ?? {})), [body])
  const previewFilters = useMemo(
    () => (preview ? panelFilters(preview, boardFilters, defaultsOf(boardFilters)) : []),
    [preview, boardFilters],
  )

  // Nothing is awaited here: applying a panel is a write to memory and a route change, so there is no
  // moment in between for the button to say it is working on it.
  const apply = () => {
    if (!dashboard || !body || !form || !ready) return
    setProblem('')
    try {
      // The panel's own id, not the dashboard's: the two are both called `id` in this page's scope,
      // and using the wrong one saved a panel onto a dashboard that does not exist.
      press(editing ? 'panel.update' : 'panel.create')
      const panelID = editing?.id ?? newID()
      // A title written per language stays as it was unless the box was edited: the box shows one
      // language, and saving that one string would throw the others away.
      const stored = form.storedTitle
      const title =
        stored !== undefined && typeof stored !== 'string' && form.title === (typeof stored === 'string' ? stored : '')
          ? stored
          : form.title.trim()
      const built: DashboardPanel = {
        id: panelID,
        x: editing?.x ?? 0,
        y: editing?.y ?? nextRow(body.panels),
        w: editing?.w ?? (form.kind === 'number' ? 3 : 6),
        // A table starts near the height of the rows it usually shows; a card that opened twice as
        // tall as its answer read as a table with something missing. A drawing keeps the taller
        // default, where the height is the picture.
        h: editing?.h ?? (form.kind === 'number' ? 4 : form.kind === 'table' ? 6 : 7),
        ...(form.mode === 'sql'
          ? { sql: form.sql.trim() }
          : { dataset: form.dataset, question: buildQuestion(form) }),
        ...(form.domainId ? { domainId: form.domainId } : {}),
        viz: figure(form),
        // A panel nobody named has no name: the columns it happens to read are not a title, and a
        // string assembled out of them is one nobody can find later. It shows as untitled and can
        // be renamed from the panel's own pencil.
        title,
        filters: form.filters,
        ...(form.format ? { format: form.format } : {}),
        ...(form.timezone ? { timezone: form.timezone } : {}),
        // What each column is called is the panel's own, and it was dropped on every edit before.
        ...(form.labels ? { labels: form.labels } : {}),
        ...(form.defaultLocale ? { defaultLocale: form.defaultLocale } : {}),
      }
      const panels = editing
        ? body.panels.map((one) => (one.id === editing.id ? built : one))
        : [...body.panels, built]
      const links = (body.links ?? [])
        .filter((one) => one.from.panel !== panelID)
        .concat(
          link && form.mode === 'dataset' && form.rows.length + form.columns.length > 0
            ? [
                {
                  from: { panel: panelID, field: [...form.rows, ...form.columns][0] },
                  to: { filter: link },
                },
              ]
            : [],
        )
      // A panel is applied to the dashboard, not saved to it: the reader goes back and looks at the
      // whole thing before deciding, and until then nothing in the database has changed.
      const updatedBody = parseDashboardBody({
        ...body,
        panels,
        filterRows: filterRowsOf(body),
        links,
      })
      dashboardDrafts.set(space.homeKey, id, {
        name: boardDraft?.name ?? dashboard.name,
        description: boardDraft?.description ?? dashboard.description,
        body: updatedBody,
        baseVersion: dashboard.version,
      })
      navigate(space.href(`/dashboard/${id}`))
    } catch (error) {
      setProblem(error instanceof Error ? error.message : String(error))
    }
  }

  if (dashboardQuery.isError || dashboard && panelId && !editing) {
    return <main className="wb-main">
      <PageHead><h1 className="wb-page-title">{t('dashboards.exploreEdit')}</h1></PageHead>
      <div className="content"><p className="field-error">{dashboardQuery.error instanceof Error ? dashboardQuery.error.message : t('dashboards.notFound')}</p>
        <Button onClick={() => void dashboardQuery.refetch()}>{t('common.retry')}</Button>
        <Button variant="ghost" onClick={() => navigate(space.href(`/dashboard/${id}`))}>{t('dashboards.back')}</Button>
      </div>
    </main>
  }
  if (dashboardQuery.isPending || !dashboard || !form || openedAddress.current !== `${homeKey}:${id}:${panelId ?? 'new'}`) {
    return <main className="wb-main">
      <PageHead><h1 className="wb-page-title">{t('dashboards.exploreNew')}</h1></PageHead>
      <div className="panel-loading"><Spinner /></div>
    </main>
  }

  // What each drawing is called. The shape is the label; whether a kind fits this source is said by
  // the button being greyed, not by a sentence.
  const kinds: [PanelForm['kind'], string][] = [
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
  const rawNumbers = (shape?.columns ?? []).filter((one) => one.show && one.type === 'number')
  const summed = (shape?.columns ?? []).filter((one) => one.aggregate).length
  const namers = (shape?.columns ?? []).filter((one) =>
    form.mode === 'sql' ? one.show && one.type !== 'number' : one.show,
  ).length
  const kindFits = (kind: PanelForm['kind']) => {
    if (!shape) return true
    if (kind === 'heatmap' || kind === 'sankey' || kind === 'pivot') return namers >= 2
    if (kind === 'scatter') return rawNumbers.length >= 2
    if (kind === 'histogram') return rawNumbers.length >= 1
    if (kind === 'boxplot') return summed >= 1
    if (SLOTS[kind].x) return namers >= 1
    return true
  }
  const needleLower = needle.trim().toLowerCase()
  const kept = <T extends { name: string; labels?: Record<string, string> }>(list: T[]) =>
    needleLower
      ? list.filter((one) => `${one.name} ${label(one)}`.toLowerCase().includes(needleLower))
      : list

  // What a slot would take, filtered and with what is already there taken out: the list a plus
  // opens is the same list as the left column, narrowed to what the slot can hold.

  const addable = (where: 'rows' | 'columns' | 'measures') => {
    // A histogram bins a column's own values, so what it can take is a number the dataset lets a
    // reader see row by row — a fold would be one value to cut into bins.
    if (where === 'measures' && form?.kind === 'histogram') {
      return kept(rawNumbers)
        .filter((one) => !form.measures.some((spec) => measureBase(spec) === one.name))
        .map((one) => ({ key: one.name, label: label(one), spec: `col:${one.name}` }))
    }
    if (where === 'measures') {
      // The kind decides how many numbers it can hold, and a plus that opens a list of things it
      // will refuse is worse than one that says there is nothing to add.
      if (!form) return []
      if (SLOTS[form.kind].series !== 1 && form.measures.filter(Boolean).length >= 4) return []
      const taken = new Set((form?.measures ?? []).filter(Boolean))
      return [
        ...kept(measures)
          .filter((one) => !taken.has(one.name))
          .map((one) => ({ key: one.name, label: label(one), spec: one.name })),
        ...kept(summable)
          .filter((one) => !taken.has(`sum:${one.name}`))
          .map((one) => ({ key: `sum:${one.name}`, label: label(one), spec: one.name })),
      ]
    }
    const taken = new Set(
      [...(form?.rows ?? []), ...(form?.columns ?? [])].map((one) => one.split('@')[0]),
    )
    return kept(dimensions)
      .filter((one) => !taken.has(one.name))
      .map((one) => ({ key: one.name, label: label(one), spec: one.name }))
  }

  const addField = (where: 'rows' | 'columns' | 'measures', spec: string) => {
    if (where === 'measures') placeMeasure(spec)
    else placeDimension(spec, where)
    setAdding(null)
  }

  // One axis of the sheet: the side, or the top. Both are chips of the same kind; the menu on a chip
  // is where its grain is chosen and where it moves across.
  const axisSlot = (where: 'rows' | 'columns') => (
    <div
      className="wb-explore-slot"
      role="group"
      data-drop={dragging?.kind === 'dimension' ? '' : undefined}
      onDragOver={(event) => {
        if (dragging?.kind !== 'dimension') return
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
          const field = shape?.columns.find((one) => one.name === column)
          const open = menu?.kind === 'dimension' && menu.where === where && menu.at === at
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
              <button
                type="button"
                className="wb-explore-chip-pick-main"
                aria-expanded={open}
                onClick={() => setMenu(open ? null : { kind: 'dimension', where, at })}
              >
                <ChevronDownIcon size={11} />
                {label(field) || column}
                {grain ? ` · ${t(GRAINS[grain as keyof typeof GRAINS] ?? 'dashboards.grainRaw')}` : ''}
              </button>
              {open ? (
                <div className="wb-explore-menu" role="menu">
                  {field?.time ? (
                    <>
                      <p className="wb-explore-menu-label">{t('dashboards.grain')}</p>
                      {['', ...(GRAIN_CHOICES[field.type] ?? [])].map((unit) => (
                        <button
                          key={unit || 'raw'}
                          type="button"
                          className="wb-explore-menuitem"
                          data-on={(grain ?? '') === unit ? '' : undefined}
                          onClick={() => {
                            setGrain(where, at, unit)
                            setMenu(null)
                          }}
                        >
                          {t(GRAINS[unit as keyof typeof GRAINS] ?? 'dashboards.grainRaw')}
                          {(grain ?? '') === unit ? <CheckIcon size={11} /> : null}
                        </button>
                      ))}
                    </>
                  ) : null}
                  <button
                    type="button"
                    className="wb-explore-menuitem"
                    onClick={() => {
                      moveDimension(name, where === 'rows' ? 'columns' : 'rows')
                      setMenu(null)
                    }}
                  >
                    {t(where === 'rows' ? 'dashboards.moveToColumns' : 'dashboards.moveToRows')}
                  </button>
                  <button
                    type="button"
                    className="wb-explore-menuitem"
                    onClick={() => {
                      pickDimension(name)
                      setMenu(null)
                    }}
                  >
                    {t('dashboards.remove')}
                  </button>
                </div>
              ) : null}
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
        <button
          type="button"
          className="wb-explore-add"
          aria-label={t('dashboards.addField')}
          title={t(where === 'rows' ? 'dashboards.addRowHint' : 'dashboards.addColumnHint')}
          aria-expanded={adding === where}
          onClick={() => setAdding(adding === where ? null : where)}
        >
          +
        </button>
        {adding === where ? (
          <div className="wb-explore-menu wb-explore-add-menu" role="menu">
            {addable(where).length === 0 ? (
              <p className="wb-explore-menu-label">{t('dashboards.noMoreFields')}</p>
            ) : null}
            {addable(where).map((one) => (
              <button
                key={one.key}
                type="button"
                className="wb-explore-menuitem"
                onClick={() => addField(where, one.spec)}
              >
                {one.label}
              </button>
            ))}
          </div>
        ) : null}
      </div>
    </div>
  )

  return (
    <main ref={mainRef} className="wb-main wb-explore wb-explore-content" data-focus={focused || undefined}
      data-resizing={fieldsResize.resizing || configResize.resizing || undefined}
      style={{ '--explore-fields-width': `${fieldsResize.width}px`, '--explore-config-width': `${configResize.width}px` } as CSSProperties}>
      <PageHead toggle={<button type="button" className="wb-dashboard-back" aria-label={t('dashboards.back')}
        onClick={() => navigate(space.href(`/dashboard/${id}`))}>←</button>}
        action={<div className="wb-dashboard-actions wb-explore-actions">
          {!compact ? <>
            <button type="button" className="wb-pane-switch" aria-label={t('dashboards.mobileFields')} title={t('dashboards.mobileFields')}
              aria-expanded={fieldsVisible} aria-controls="wb-explore-fields" disabled={focused} onClick={() => setFieldsOpen(!fieldsOpen)}>
              <PanelLeftIcon size={17} />
            </button>
            <button type="button" className="wb-pane-switch" aria-label={t('dashboards.mobileConfig')} title={t('dashboards.mobileConfig')}
              aria-expanded={configVisible} aria-controls="wb-explore-config" disabled={focused} onClick={() => setConfigOpen(!configOpen)}>
              <PanelRightIcon size={17} />
            </button>
          </> : null}
          <button type="button" className="wb-pane-switch" aria-label={t(focused ? 'dashboards.exitFocusCanvas' : 'dashboards.focusCanvas')}
            title={t(focused ? 'dashboards.exitFocusCanvas' : 'dashboards.focusCanvas')} aria-pressed={focused} aria-controls="wb-explore-preview"
            onClick={() => setFocused(!focused)}><MaximizeIcon size={17} /></button>
          <Button size="sm" onClick={() => navigate(space.href(`/dashboard/${id}`))}>{t('common.cancel')}</Button>
          <Button size="sm" variant="primary" disabled={!ready} onClick={apply}>{t('dashboards.savePanel')}</Button>
        </div>}>
        <div className="wb-dashboard-heading"><h1 className="wb-explore-title">{editing ? t('dashboards.exploreEdit') : t('dashboards.exploreNew')}</h1>
          {dirty ? <span className="wb-dashboard-dirty" role="status">{t('dashboards.unsaved')}</span> : null}</div>
      </PageHead>
      {problem ? <p className="field-error" role="alert">{problem}</p> : null}
      <Modal open={navigation.blocker.state === 'blocked'} onClose={navigation.cancel}
        title={t('dashboards.unsavedTitle')} description={t('dashboards.unsavedHint')}
        footer={<>
          <Button onClick={navigation.cancel}>{t('dashboards.keepEditing')}</Button>
          <Button variant="primary" onClick={navigation.discard}>{t('dashboards.leaveDraft')}</Button>
        </>}><span /></Modal>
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
          onClick={() => setMobileTab(value)}>{t(value === 'fields' ? 'dashboards.mobileFields' : value === 'preview' ? 'dashboards.mobilePreview' : 'dashboards.mobileConfig')}</button>)}
      </div> : null}
      <div className="wb-explore-body" data-mobile-tab={singlePane ? mobileTab : undefined}>
        <aside id="wb-explore-fields" className="wb-explore-fields" role={singlePane ? 'tabpanel' : undefined}
          aria-label={singlePane ? undefined : t('dashboards.mobileFields')} aria-labelledby={singlePane ? 'wb-explore-mobile-fields' : undefined}
          hidden={!fieldsVisible} inert={!fieldsVisible}>
          {/* The source is the head of this column, not a row in the middle: the fields below it are
              the ones it declares, and where they come from is what a reader asks first. It replaces
              the plain title that used to sit here, so the column does not get taller. */}
          <button
            type="button"
            className="wb-explore-source"
            onClick={openSource}
            title={t('dashboards.editSource')}
          >
            <span className="wb-explore-source-name">
              {form.mode === 'sql'
                ? t('dashboards.sourceSQL')
                : (datasets.find((one) => one.slug === form.dataset)?.name ?? form.dataset) ||
                  t('dashboards.sourceNone')}
            </span>
            <span className="wb-explore-source-meta">
              {form.mode === 'sql'
                ? t('dashboards.columnCount', { count: shape?.columns.length ?? 0 })
                : t('dashboards.sourceTable')}
            </span>
            <PencilIcon size={12} />
          </button>
          {datasetsQuery.isError || shapeQuery.isError || answerQuery.isError ? <div className="content">
            <p className="field-error" role="alert">
              {answerFields['from.dataset'] ?? answerFields.domainId ?? (datasetsQuery.error ?? shapeQuery.error ?? answerQuery.error)?.message}
            </p>
            <Button size="sm" onClick={() => {
              if (datasetsQuery.isError) void datasetsQuery.refetch()
              if (shapeQuery.isError) void shapeQuery.refetch()
              if (answerQuery.isError) void answerQuery.refetch()
            }}>{t('common.retry')}</Button>
          </div> : null}
          <div className="wb-explore-search">
            <Input
              value={needle}
              placeholder={t('dashboards.searchFields')}
              onChange={(event) => setNeedle(event.target.value)}
            />
          </div>

          {/* Two groups, because a field's meaning is not obvious from its name: this one names a
              thing, that one is a number somebody may add up. Which slot accepts it is still decided
              at the slot — a column dragged onto the numbers is counted. */}
          <button
            type="button"
            className="wb-explore-group"
            aria-expanded={!foldOf('dimension')}
            onClick={() => toggleFold('dimension')}
          >
            <ChevronDownIcon size={12} className={foldOf('dimension') ? '' : 'is-open'} />
            {t('dashboards.dimension')}
            <span className="wb-explore-count">{kept(dimensions).length}</span>
          </button>
          {foldOf('dimension') ? null : (
          <div className="wb-explore-list">
            {kept(dimensions).map((one) => {
              const on = form.rows.includes(one.name) || form.columns.includes(one.name)
              return (
                <button
                  key={one.name}
                  type="button"
                  className="wb-explore-field"
                  data-on={on ? '' : undefined}
                  title={t('dashboards.fieldDragHint')}
                  draggable
                  onDragStart={() => setDragging({ name: one.name, kind: 'dimension' })}
                  onDragEnd={() => setDragging(null)}
                  onClick={() => pickDimension(one.name)}
                >
                  <span className="wb-explore-field-name">{label(one)}</span>
                  <span className="wb-explore-field-type">
                    {one.time ? t('dashboards.fieldTime') : one.type}
                  </span>
                </button>
              )
            })}
            {kept(dimensions).length === 0 ? (
              <p className="wb-explore-empty">{t('dashboards.noFields')}</p>
            ) : null}
          </div>
          )}

          {/* A column that may be folded is not a measure: a measure is already folded, and folding it
              again is not a question anybody can ask. Two lists, because they answer differently. */}
          <button
            type="button"
            className="wb-explore-group"
            aria-expanded={!foldOf('aggregatable')}
            onClick={() => toggleFold('aggregatable')}
          >
            <ChevronDownIcon size={12} className={foldOf('aggregatable') ? '' : 'is-open'} />
            {t('dashboards.aggregatable')}
            <span className="wb-explore-count">{kept(summable).length}</span>
          </button>
          {foldOf('aggregatable') ? null : (
          <div className="wb-explore-list">
            {kept(summable).map((one) => (
              <button
                key={`agg-${one.name}`}
                type="button"
                className="wb-explore-field"
                data-on={form.measures.some((spec) => spec.endsWith(`:${one.name}`)) ? '' : undefined}
                title={t('dashboards.measureColumnHint')}
                draggable
                onDragStart={() => setDragging({ name: one.name, kind: 'dimension' })}
                onDragEnd={() => setDragging(null)}
                onClick={() => pickMeasure(`count:${one.name}`)}
              >
                <span className="wb-explore-field-name">{label(one)}</span>
                <span className="wb-explore-field-type">{one.type}</span>
              </button>
            ))}
            {kept(summable).length === 0 ? (
              <p className="wb-explore-empty">{t('dashboards.noMeasures')}</p>
            ) : null}
          </div>
          )}

          <button
            type="button"
            className="wb-explore-group"
            aria-expanded={!foldOf('measure')}
            onClick={() => toggleFold('measure')}
          >
            <ChevronDownIcon size={12} className={foldOf('measure') ? '' : 'is-open'} />
            {t('dashboards.measure')}
            <span className="wb-explore-count">{kept(measures).length}</span>
          </button>
          {foldOf('measure') ? null : (
          <div className="wb-explore-list">
            {kept(measures).map((one) => (
              <button
                key={one.name}
                type="button"
                className="wb-explore-field"
                data-on={form.measures.includes(one.name) ? '' : undefined}
                title={t('dashboards.measureDragHint')}
                draggable
                onDragStart={() => setDragging({ name: one.name, kind: 'measure' })}
                onDragEnd={() => setDragging(null)}
                onClick={() => pickMeasure(one.name)}
              >
                <span className="wb-explore-field-name">{label(one)}</span>
                <span className="wb-explore-field-type">#</span>
              </button>
            ))}
            {kept(measures).length === 0 ? (
              <p className="wb-explore-empty">{t('dashboards.noMeasures')}</p>
            ) : null}
          </div>
          )}

          {/* Everything nobody described. On a wide table this is most of it, and counting a row by
              any of these is a question that needs no declaration. */}
          <button
            type="button"
            className="wb-explore-group"
            aria-expanded={!foldOf('other')}
            onClick={() => toggleFold('other')}
          >
            <ChevronDownIcon size={12} className={foldOf('other') ? '' : 'is-open'} />
            {t('dashboards.otherColumns')}
            <span className="wb-explore-count">{kept(others).length}</span>
          </button>
          {foldOf('other') ? null : (
          <div className="wb-explore-list">
            {kept(others).map((one) => (
              <button
                key={`other-${one.name}`}
                type="button"
                className="wb-explore-field"
                data-on={form.measures.some((spec) => spec.endsWith(`:${one.name}`)) ? '' : undefined}
                title={t('dashboards.countColumnHint')}
                onClick={() => pickMeasure(`count:${one.name}`)}
              >
                <span className="wb-explore-field-name">{label(one)}</span>
                <span className="wb-explore-field-type">{one.type}</span>
              </button>
            ))}
          </div>
          )}
        </aside>

        {!compact && fieldsVisible ? <PanelResize resize={fieldsResize} label={t('dashboards.mobileFields')} /> : null}

        <section id="wb-explore-preview" className="wb-explore-canvas" role={singlePane ? 'tabpanel' : undefined}
          aria-label={singlePane ? undefined : t('dashboards.mobilePreview')} aria-labelledby={singlePane ? 'wb-explore-mobile-preview' : undefined}
          hidden={!previewVisible} inert={!previewVisible}>
          <div className="wb-explore-slots">
            {/* Only the slots this kind reads: a pie has no second dimension, a number has no
                axis, and a field put there would never reach the picture. */}
            {slots?.rows ? axisSlot('rows') : null}
            {slots?.columns ? axisSlot('columns') : null}
            <div
              className="wb-explore-slot"
              role="group"
              hidden={!slots?.measures}
              data-drop={dragging ? '' : undefined}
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
                if (dragging?.kind === 'measure') placeMeasure(dragging.name)
                else if (dragging?.kind === 'dimension') placeMeasure(dragging.name)
                setDragging(null)
              }}
            >
              <span className="wb-explore-slot-name">{t('dashboards.measure')}</span>
              <div className="wb-explore-chips">
                {form.measures.filter(Boolean).map((name, at) => (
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
                    <button
                      type="button"
                      className="wb-explore-chip-pick-main"
                      aria-expanded={menu?.kind === 'measure' && menu.at === at}
                      onClick={() =>
                        setMenu(
                          menu?.kind === 'measure' && menu.at === at ? null : { kind: 'measure', at },
                        )
                      }
                    >
                      <ChevronDownIcon size={11} />
                      {measureFn(name) ? `${measureFn(name)} · ` : ''}
                      {measureLabel(name)}
                    </button>
                    {menu?.kind === 'measure' && menu.at === at ? (
                      <div className="wb-explore-menu" role="menu">
                        {/* A measure a dataset declares is already folded; a column that adds up
                            is not, and that is the one this list is for. */}
                        {form.mode === 'dataset' &&
                        !measures.some((one) => one.name === measureBase(name)) ? (
                          <>
                        <p className="wb-explore-menu-label">{t('dashboards.aggregate')}</p>
                        {[
                          // A value as it stands is a number only when nothing groups the rows:
                          // `amount` beside `group by region` is a column the answer has no single
                          // value for, and the server says so. A scatter reads raw values, so it is
                          // offered exactly where that is what the panel is doing.
                          ...(form.rows.length + form.columns.length === 0
                            ? [
                                ['col', 'dashboards.aggregateRaw'],
                                ['', 'dashboards.aggregateNone'],
                              ]
                            : []),
                          ['count', 'dashboards.aggregateCount'],
                          ['count_distinct', 'dashboards.aggregateCountDistinct'],
                          ['sum', 'dashboards.aggregateSum'],
                          ['avg', 'dashboards.aggregateAvg'],
                          ['max', 'dashboards.aggregateMax'],
                          ['min', 'dashboards.aggregateMin'],
                          ['percentile', 'dashboards.aggregateP90'],
                        ].map(([fn, key]) => (
                          <button
                            key={key}
                            type="button"
                            className="wb-explore-menuitem"
                            data-on={measureFn(name) === fn ? '' : undefined}
                            onClick={() => {
                              setMeasureFn(at, fn)
                              setMenu(null)
                            }}
                          >
                            {t(key as 'dashboards.aggregateNone')}
                            {measureFn(name) === fn ? <CheckIcon size={11} /> : null}
                          </button>
                        ))}
                          </>
                        ) : null}
                        {form.measures.filter(Boolean).length > 1 ? (
                          <>
                            <p className="wb-explore-menu-label">{t('dashboards.axis')}</p>
                            <button
                              type="button"
                              className="wb-explore-menuitem"
                              onClick={() => {
                                toggleAxis(at)
                                setMenu(null)
                              }}
                            >
                              {onRight(form, at) ? t('dashboards.axisRight') : t('dashboards.axisLeft')}
                            </button>
                          </>
                        ) : null}
                        <button
                          type="button"
                          className="wb-explore-menuitem"
                          onClick={() => {
                            pickMeasure(name)
                            setMenu(null)
                          }}
                        >
                          {t('dashboards.remove')}
                        </button>
                      </div>
                    ) : null}
                    <button
                      type="button"
                      className="wb-explore-chip-drop"
                      aria-label={t('dashboards.removeMeasure')}
                      onClick={() => pickMeasure(name)}
                    >
                      ×
                    </button>
                  </span>
                ))}
                <button
                  type="button"
                  className="wb-explore-add"
                  aria-label={t('dashboards.addField')}
                  title={t('dashboards.addMeasureHint')}
                  aria-expanded={adding === 'measures'}
                  onClick={() => setAdding(adding === 'measures' ? null : 'measures')}
                >
                  +
                </button>
                {adding === 'measures' ? (
                  <div className="wb-explore-menu wb-explore-add-menu" role="menu">
                    {addable('measures').length === 0 ? (
                      <p className="wb-explore-menu-label">{t('dashboards.noMoreFields')}</p>
                    ) : null}
                    {addable('measures').map((one) => (
                      <button
                        key={one.key}
                        type="button"
                        className="wb-explore-menuitem"
                        onClick={() => addField('measures', one.spec)}
                      >
                        {one.label}
                      </button>
                    ))}
                  </div>
                ) : null}
              </div>
              {/* The count only earns its place where the kind caps it: three numbers on a bar
                  chart is not a number anybody needs to be told. */}
              {form.kind === 'pie' || form.kind === 'sunburst' ? (
                <span className="wb-explore-slot-count">
                  {Math.min(form.measures.filter(Boolean).length, 1)} / 1
                </span>
              ) : null}
            </div>
            {form.mode === 'dataset' ? (
            <div
              className="wb-explore-slot wb-explore-slot-rows"
              role="group"
              ref={conditionSlot}
              data-drop={dragging?.kind === 'dimension' ? '' : undefined}
              onDragOver={(event) => {
                if (dragging?.kind !== 'dimension') return
                event.preventDefault()
                event.dataTransfer.dropEffect = 'copy'
              }}
              onDrop={(event) => {
                event.preventDefault()
                if (dragging?.kind === 'dimension') addCondition(dragging.name)
                setDragging(null)
              }}
            >
              <span className="wb-explore-slot-name">{t('dashboards.conditions')}</span>
              <div className="wb-explore-condition-list">
                {form.filters.map((one, at) => (
                  <div className="wb-explore-condition-row" key={at}>
                    <button
                      type="button"
                      className="wb-explore-condition-summary"
                      aria-expanded={editingCondition?.at === at}
                      onClick={(event) => {
                        if (editingCondition?.at === at) return setEditingCondition(null)
                        // The box hangs where the row is now: the rows below it must not move.
                        const rect = event.currentTarget.parentElement?.getBoundingClientRect()
                        setEditingCondition({
                          at,
                          left: rect?.left ?? 0,
                          top: (rect?.bottom ?? 0) + 4,
                        })
                      }}
                    >
                      {conditionSummary(one)}
                    </button>
                    <button
                      type="button"
                      className="wb-explore-chip-drop"
                      aria-label={t('dashboards.remove')}
                      onClick={() => {
                        // The open row is an index, and removing one shifts every index after it.
                        setEditingCondition(null)
                        patch({ filters: form.filters.filter((_, index) => index !== at) })
                      }}
                    >
                      ×
                    </button>
                  </div>
                ))}
              </div>
              {editingCondition && form.filters[editingCondition.at] ? (
                <ConditionBox
                  at={editingCondition.at}
                  one={form.filters[editingCondition.at]}
                  left={editingCondition.left}
                  top={editingCondition.top}
                  columns={shape?.columns ?? []}
                  choices={choicesFor(editingCondition.at)}
                  label={label}
                  t={t}
                  onChange={(next) => setCondition(editingCondition.at, next)}
                  onRemove={() => {
                    setEditingCondition(null)
                    patch({
                      filters: form.filters.filter((_, index) => index !== editingCondition.at),
                    })
                  }}
                  onClose={() => setEditingCondition(null)}
                />
              ) : null}

              {/* Beside the conditions, not under them: on its own line it reads as one more. */}
              <button
                type="button"
                className="wb-explore-add"
                aria-label={t('dashboards.addCondition')}
                title={t('dashboards.addCondition')}
                onClick={() => addCondition()}
              >
                +
              </button>
            </div>
            ) : null}
          </div>

          <div className="wb-explore-preview">
            {/* The preview asks with the conditions that were applied, not the ones being typed:
                a filter half written is not a question, and a query per keystroke is how a
                warehouse gets loaded by somebody who has not asked anything yet. */}
            <div className="wb-explore-preview-bar">
              <Button
                size="sm"
                variant="ghost"
                aria-label={t('dashboards.refreshPreview')}
                title={t('dashboards.refreshPreview')}
                onClick={() => {
                  setApplied(form.filters)
                  setRefreshKey((key) => key + 1)
                }}
              >
                <RefreshIcon size={14} />
              </Button>
            </div>
            {preview ? (
              <ChartCard panel={asChartPanel(preview)} filters={previewFilters} refreshKey={refreshKey} />
            ) : (
              <p className="wb-explore-placeholder">
                {form.mode === 'sql' && statement === ''
                  ? t('dashboards.statementFirst')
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
                aria-selected={shownTab === value}
                data-on={shownTab === value ? '' : undefined}
                disabled={value === 'style' && !styled}
                onClick={() => setTab(value)}
              >
                {t(key)}
              </button>
            ))}
          </div>

          {shownTab === 'chart' ? (
            <>
              <div className="wb-explore-kinds">
                {kinds.map(([value, text]) => (
                  <button
                    key={value}
                    type="button"
                    className="wb-explore-kind"
                    data-on={form.kind === value ? '' : undefined}
                    aria-label={text}
                    aria-pressed={form.kind === value}
                    title={text}
                    // A kind this source cannot feed is greyed rather than explained: the shape
                    // says what it is, and a disabled shape says it does not fit.
                    disabled={form.kind !== value && !kindFits(value)}
                    onClick={() => patch({ kind: value })}
                  >
                    <KindIcon kind={value} />
                  </button>
                ))}
              </div>

              {/* A grouped answer has an order, and the useful one is usually a number's rather
                  than the axis's: "the biggest regions first" is a question about the answer. */}
              {form.mode === 'dataset' && form.rows.length > 0 ? (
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
                            {t('dashboards.orderByMeasure', { name: measureLabel(spec) })}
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
              <Field label={t('dashboards.panelTitle')}>
                <Input
                  value={form.title}
                  maxLength={120}
                  placeholder={
                    (typeof form.storedTitle === 'object' ? pickText(form.storedTitle, locale) : undefined) ??
                    t('dashboards.panelTitlePlaceholder')
                  }
                  onChange={(event) => patch({ title: event.target.value })}
                />
              </Field>

              <FieldsSection
                keys={keysOfAnswer}
                shown={shownName}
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
                  grain={form.mode === 'sql'}
                  onChange={(compare) => patchDisplay({ compare })}
                  t={t}
                />
              ) : null}

              <Field label={t('dashboards.timezone')}>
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
              </Field>

              <Field label={t('dashboards.link')}>
                <Select value={link} onChange={(event) => setLink(event.target.value)}>
                  <option value="">{t('dashboards.linkNone')}</option>
                  {filtersOf(filterRowsOf(body ?? {})).map((one) => (
                    <option key={one.id} value={one.id}>
                      {pickText(one.name, locale) ?? one.slot.field}
                    </option>
                  ))}
                </Select>
              </Field>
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
        </aside>

      </div>

      <Modal
        open={sourceMode !== null}
        onClose={closeSource}
        size={sourceMode === 'sql' ? 'xl' : 'md'}
        title={t(sourceMode === 'sql' ? 'dashboards.statement' : sourceMode === 'dataset' ? 'dashboards.dataset' : 'dashboards.source')}
        description={sourceMode === 'dataset' ? t('dashboards.sourceHint') : undefined}
        footer={
          sourceMode === 'choose' ? (
            <Button onClick={closeSource}>{t('dashboards.cancel')}</Button>
          ) : (
            <>
              <Button onClick={() => setSourceMode('choose')}>{t('dashboards.sourceBack')}</Button>
              <Button
                variant="primary"
                disabled={sourceMode === 'sql' ? draftSQL.trim() === '' : !sourceDraft?.dataset}
                onClick={applySource}
              >
                {t('dashboards.apply')}
              </Button>
            </>
          )
        }
      >
        {sourceMode === 'sql' || sourceMode === 'dataset' ? (
          <Field label={t('datasets.askDomain')} htmlFor="panel-domain">
            <Select id="panel-domain" value={draftDomain} onChange={(event) => {
              const domainId = event.target.value
              const dataset = sourceDraft?.dataset ?? ''
              const belongsToDomain = datasets.some((one) => one.slug === dataset && one.domainId === domainId)
              patchDraft({ domainId, dataset: !domainId || belongsToDomain ? dataset : '' })
            }}>
              <option value="">{t('datasets.askWithoutDomain')}</option>
              {draftDomain && !domainsQuery.data?.items.some((one) => one.id === draftDomain) ? (
                <option value={draftDomain}>{draftDomain}</option>
              ) : null}
              {domainsQuery.data?.items.map((one) => <option value={one.id} key={one.id}>{one.name}</option>)}
            </Select>
            {domainsQuery.isError ? <Button size="sm" onClick={() => void domainsQuery.refetch()}>{t('common.retry')}</Button> : null}
          </Field>
        ) : null}
        {sourceMode === 'choose' ? (
          /* Two ways to ask, said as two ways rather than as a default and an escape from it. */
          <div className="wb-source-choose wb-explore-source-choose">
            <button
              type="button"
              className="wb-source-choice"
              onClick={() => setSourceMode('dataset')}
            >
              <SchemaIcon size={20} />
              <span className="wb-source-choice-name">{t('dashboards.sourceDataset')}</span>
              <span className="wb-source-choice-hint">{t('dashboards.sourceDatasetHint')}</span>
            </button>
            <button
              type="button"
              className="wb-source-choice"
              onClick={() => setSourceMode('sql')}
            >
              <NotePenIcon size={20} />
              <span className="wb-source-choice-name">{t('dashboards.sourceSQL')}</span>
              <span className="wb-source-choice-hint">{t('dashboards.sourceSQLHint')}</span>
            </button>
          </div>
        ) : sourceMode === 'sql' ? (
          <div className="dialog-stack wb-explore-source-dialog">
              <SqlEditor
                value={draftSQL}
                onChange={setDraftSQL}
                label={t('dashboards.statement')}
                placeholder={t('dashboards.statementPlaceholder')}
                tables={sourceDatasets.map((one) => one.slug)}
                columns={(shapeQuery.data?.dataset.columns ?? []).map((one) => one.name)}
              />
            <details className="wb-explore-advanced"><summary>{t('dashboards.more')}</summary>
              <p className="field-hint">{t('dashboards.statementHint')}</p>
              <p className="field-hint">{t('dashboards.sourceSQLHint')}</p>
            </details>
          </div>
        ) : (
        <div className="dialog-stack wb-explore-source-dialog">
          {/* One table. Anything that needs a second one is a statement, where the join is written
              out and the answer's columns are named — a panel that asked for a chain would be a
              second way of writing the same thing, with its own rules. */}
          {datasetsQuery.isPending ? <Spinner /> : null}
          {datasetsQuery.isError ? <div><p className="field-error" role="alert">{datasetsQuery.error.message}</p>
            <Button size="sm" onClick={() => void datasetsQuery.refetch()}>{t('common.retry')}</Button></div> : null}
            <Combobox
              aria-label={t('dashboards.dataset')}
              value={sourceDraft?.dataset ?? ''}
              onChange={(dataset) => patchDraft({ dataset })}
              placeholder={t('dashboards.dataset')}
              options={sourceDatasets.map((one) => ({
                value: one.slug,
                label: one.name,
                keywords: one.slug,
              }))}
            />
        </div>
        )}
      </Modal>
    </main>
  )
}

/**
 * What a statement's answer offers as fields.
 *
 * A statement declares nothing, so the only thing that knows what it selects is the answer. This
 * reads the columns back and classifies them by what they hold — a number to plot, text to name a row
 * by — which is enough to offer a field. It is never what authorization is decided on: every column
 * here is still checked against the dataset it came from when the panel runs.
 *
 * A time is deliberately not inferred. A grain is a declaration's word — it decides how the engine
 * rounds a moment — and a statement that wants a month writes the month.
 */
function shapeOfAnswer(answer?: DatasetAnswer): DatasetShape | undefined {
  if (!answer) return undefined
  const columns = answer.columns.map((name, at) => {
    const values = answer.rows
      .map((row) => row[at])
      .filter((one) => one !== null && one !== '')
    const numeric = values.length > 0 && values.every((one) => Number.isFinite(Number(one)))
    return {
      name,
      type: numeric ? 'number' : 'text',
      show: true,
      filter: true,
      aggregate: numeric,
      join: false,
      time: false,
    }
  })
  return { slug: '', name: '', defaultLocale: 'en', columns, measures: [] }
}
