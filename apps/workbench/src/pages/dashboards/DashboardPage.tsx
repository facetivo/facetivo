import { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n'
import { Button, EmptyState, Field, Input, Menu, Modal, Spinner } from '@console/components/ui'
import type {
  Dashboard,
  DashboardFilter,
  DashboardFilterRow,
  DashboardLink,
  DashboardPalette,
  DashboardPanel,
  DashboardTheme,
  DatasetShape,
  FilterOp,
} from '@console/types'
import ChartCard from '../../chart-spec/ChartCard'
import { BoardPalette } from '../../chart-spec/palette'
import { ChevronDownIcon, CloseIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { pickText } from '../../chart-spec/text'
import { useSpace } from '../../state/space'
import { nextPage, useLoaded } from '../../paging'
import { WorkPane } from '../shell/Pane'
import { JsonEditor } from '../../components/JsonEditor'
import { dashboardDrafts } from '../../state/dashboardDraft'
import { DashboardGrid } from './DashboardGrid'
import DashboardsPanel from './DashboardsPanel'
import {
  DEFAULT_RULES,
  GRID,
  addressWithDefaults,
  asChartPanel,
  defaultsOf,
  filterRowsOf,
  filtersOf,
  panelFilters,
  repack,
  readFilters,
  settle,
  writeFilters,
} from './dashboard'

/** The control a column's values want: a range for a moment, a list for everything else. */
const kindOf = (type: string): DashboardFilter['kind'] => {
  if (type === 'date' || type === 'datetime' || type === 'instant' || type === 'time') return 'date'
  // A number is not a set to pick from: it is compared by size, and its control is a box to type in.
  if (type === 'number') return 'number'
  return 'enum'
}

/** What a filter of each kind can say. One speaks for itself and gets no picker. */
const OPS: Record<DashboardFilter['kind'], { value: FilterOp; key: MessageKey }[]> = {
  enum: [
    { value: 'in', key: 'dashboards.opIn' },
    { value: 'not_in', key: 'dashboards.opNotIn' },
    { value: 'eq', key: 'dashboards.opEq' },
  ],
  text: [
    { value: 'contains', key: 'dashboards.opContains' },
    { value: 'eq', key: 'dashboards.opEq' },
    { value: 'ne', key: 'dashboards.opNe' },
    { value: 'in', key: 'dashboards.opIn' },
    { value: 'not_in', key: 'dashboards.opNotIn' },
  ],
  number: [
    { value: 'eq', key: 'dashboards.opEq' },
    { value: 'ne', key: 'dashboards.opNe' },
    { value: 'gt', key: 'dashboards.opGt' },
    { value: 'gte', key: 'dashboards.opGte' },
    { value: 'lt', key: 'dashboards.opLt' },
    { value: 'lte', key: 'dashboards.opLte' },
  ],
  date: [{ value: 'range', key: 'dashboards.opRange' }],
}

/** How many dashboards the column holds before its bottom asks for the next page. */
const PAGE_SIZE = 20

interface Draft {
  name: string
  description: string
  panels: DashboardPanel[]
  filterRows: DashboardFilterRow[]
  links: DashboardLink[]
  theme?: DashboardTheme
}

function fromBoard(dashboard: Dashboard): Draft {
  return {
    name: dashboard.name,
    description: dashboard.description,
    panels: dashboard.body.panels,
    filterRows: filterRowsOf(dashboard.body),
    links: dashboard.body.links ?? [],
    theme: dashboard.body.theme,
  }
}

/** The body as it is written: the theme only when one was chosen, so a plain board stays plain. */
function bodyOf(draft: Draft) {
  return {
    grid: GRID,
    panels: draft.panels,
    filterRows: draft.filterRows,
    links: draft.links,
    ...(draft.theme?.palette && draft.theme.palette !== 'default' ? { theme: draft.theme } : {}),
  }
}

const PALETTES: { value: DashboardPalette; key: MessageKey }[] = [
  { value: 'default', key: 'dashboards.paletteDefault' },
  { value: 'warm', key: 'dashboards.paletteWarm' },
  { value: 'cool', key: 'dashboards.paletteCool' },
  { value: 'mono', key: 'dashboards.paletteMono' },
]

const DEFAULT_TEXT: Record<(typeof DEFAULT_RULES)[number], MessageKey> = {
  last7d: 'dashboards.defaultLast7',
  last30d: 'dashboards.defaultLast30',
  mtd: 'dashboards.defaultMtd',
  today: 'dashboards.defaultToday',
}

function newID(): string {
  return Math.random().toString(36).slice(2, 10)
}

/**
 * One dashboard, as a page.
 *
 * The layout is saved as it changes and the filters are not saved at all: a filter's value lives in
 * the address, which is what makes a dashboard with its filters set a link somebody can send. Nothing
 * here holds a value the address does not.
 *
 * A filter names a column rather than a dataset, and it is offered to every panel: whether it
 * applies is decided where the answer is, because a statement that does not read the column is the
 * only thing that can say so.
 */
export function DashboardPage() {
  const { id = '' } = useParams()
  const { t, locale } = useI18n()
  const space = useSpace()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [params, setParams] = useSearchParams()

  const dashboardQuery = useQuery({
    queryKey: ['dashboard', id],
    queryFn: () => api.dashboard(id),
    // The index is this page with nothing chosen: no dashboard to read, and no request to make.
    enabled: id !== '',
    // Whoever else has this open may save; this page hears about it within a few seconds. Cheap: one
    // read of one dashboard, and only while the page is open.
    refetchInterval: 10_000,
    refetchIntervalInBackground: false,
    // Fresh for as long as the poll: a page opened straight after a save already has the answer, and
    // asking again for what was just written is a request whose only effect is latency.
    staleTime: 10_000,
  })
  const dashboard = dashboardQuery.data?.dashboard

  const [draft, setDraft] = useState<Draft | null>(null)
  const [conflict, setConflict] = useState(false)
  /** Something in the draft is not on the dashboard yet. */
  const [dirty, setDirty] = useState(false)
  /** A version on the server that this page has not adopted: somebody else saved. */
  const [remote, setRemote] = useState<number | null>(null)
  /** The panel somebody just removed, and where it was: enough to put it back. */
  const [dropped, setDropped] = useState<{ panel: DashboardPanel; at: number } | null>(null)
  const [droppedAt, setDroppedAt] = useState(0)
  const [saving, setSaving] = useState(false)
  const version = useRef(0)
  const hydrated = useRef<string | null>(null)

  // Hydrated once per dashboard, and again whenever the server is **ahead** of what this page last
  // wrote: that is somebody else's save — a panel edited in the workspace, another tab — and the
  // page has to show it. A save of our own records its version, so it never re-hydrates itself.
  useEffect(() => {
    if (!dashboard) return
    const otherDashboard = hydrated.current !== dashboard.id
    if (otherDashboard) {
      hydrated.current = dashboard.id
      version.current = dashboard.version
      // A panel edited on its own page leaves a plan here: the dashboard opens on that plan, unsaved,
      // so the reader sees the whole thing before it is anybody else's.
      const planned = dashboardDrafts.get(dashboard.id)
      setDraft(fromBoard(planned ? { ...dashboard, body: planned } : dashboard))
      setDirty(planned !== null)
      setRemote(null)
      return
    }
    // Another writer's save arrives as a notice, never as a replacement: this tab may be holding
    // work that is not on the dashboard, and adopting silently is how it would be lost.
    if (dashboard.version !== version.current) setRemote(dashboard.version)
  }, [dashboard])

  const write = async (next: Draft) => {
    setSaving(true)
    try {
      const result = await api.updateDashboard(id, {
        name: next.name.trim(),
        description: next.description,
        body: bodyOf(next),
        expectedVersion: version.current,
      })
      version.current = result.dashboard.version
      // What was planned is now what is stored: the plan has nothing left to say.
      dashboardDrafts.clear(id)
      setConflict(false)
      setDirty(false)
      setRemote(null)
      void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
    } catch (error) {
      // A layout somebody else changed is not a value to overwrite: the page says so and waits.
      if (error instanceof ApiError && error.status === 409) setConflict(true)
    } finally {
      setSaving(false)
    }
  }

  // An edit is an edit, not a request. The draft lives in this tab until somebody presses Save, so a
  // drag is one unsaved layout rather than twenty writes nobody asked for.
  const commit = (next: Draft) => {
    setDraft(next)
    setDirty(true)
  }

  const discard = () => {
    if (!dashboard) return
    // Discarding drops the plan as well, or the next visit would open on it again.
    dashboardDrafts.clear(id)
    setDraft(fromBoard(dashboard))
    setDirty(false)
    setConflict(false)
  }

  // The offer to undo lasts a few seconds; after that the removal is what the page holds.
  useEffect(() => {
    if (!dropped) return
    const id = window.setTimeout(() => setDropped(null), 8000)
    return () => window.clearTimeout(id)
  }, [dropped, droppedAt])

  // Parsing is the whole validation a text box can do: the shape is checked by whoever wrote the
  // dashboard, on save. A body that is not JSON is not worth sending anywhere.
  const applyJson = (text: string) => {
    if (!draft) return
    try {
      const body = JSON.parse(text) as { panels?: unknown; filterRows?: unknown; links?: unknown; theme?: unknown }
      if (!body || !Array.isArray(body.panels)) {
        setJsonProblem(t('dashboards.jsonShape'))
        return
      }
      setJsonProblem('')
      commit({
        ...draft,
        panels: body.panels as Draft['panels'],
        filterRows: (body.filterRows as Draft['filterRows']) ?? draft.filterRows,
        links: (body.links as Draft['links']) ?? draft.links,
        theme: (body.theme as Draft['theme']) ?? draft.theme,
      })
    } catch (error) {
      setJsonProblem(error instanceof Error ? error.message : String(error))
    }
  }

  const filters = draft ? filtersOf(draft.filterRows) : []
  const palette = draft?.theme?.palette ?? 'default'
  const rows = draft?.filterRows.length ?? 1
  const panels = draft?.panels ?? []
  const links = draft?.links ?? []

  // A drill is a condition somebody clicked their way into. It is deliberately not in the address:
  // looking one level deeper is a thing one reader is doing, and a link somebody sent is not that.
  const [drill, setDrill] = useState<{ id: string; field: string; value: string }[]>([])

  // The drill is folded in as one more filter for the length of one render, so there is one
  // compiler: what narrows a panel is a list of conditions, and where they came from is not the
  // panel's business.
  const drillFilters: DashboardFilter[] = drill.map((one) => ({
    id: one.id,
    slot: { field: one.field },
    kind: 'text',
    op: 'eq',
  }))

  // What the address says, with the dashboard's own defaults underneath it. The address wins because a
  // link that already chose a week must not be re-chosen by the page.
  const values = useMemo(() => {
    const declared = readFilters(params, filters)
    const merged = { ...defaultsOf(filters), ...declared }
    for (const one of drill) merged[one.id] = [one.value]
    return merged
  }, [params, filters, drill])

  // A board opened without values in its address gets its defaults written there, as values: the
  // link somebody copies a minute later is this period, not a rule that means a different week to
  // whoever opens it next week.
  const defaultsPrint = JSON.stringify(filters.map((one) => [one.id, one.kind, one.default ?? null]))
  useEffect(() => {
    if (!draft) return
    const next = addressWithDefaults(params, filters)
    if (next) setParams(next, { replace: true })
    // Only when the board or its defaults change: a reader clearing a value is not undone here.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dashboard?.id, defaultsPrint, Boolean(draft)])

  // What a filter can offer, and what an enum filter can list, both come from the declarations the
  // panels ask through. A statement has no declaration, so a dashboard of statements offers no columns
  // here and a filter over one is typed rather than picked — which is the difference, not a gap.
  const datasetSlugs = useMemo(
    () =>
      [...new Set(panels.map((one) => one.dataset).filter((one): one is string => Boolean(one)))],
    [panels],
  )
  const shapeQueries = useQueries({
    queries: datasetSlugs.map((one) => ({
      queryKey: ['dataset-shape', one],
      queryFn: () => api.datasetShape(one),
      staleTime: Infinity,
    })),
  })
  const shapes = useMemo(() => {
    const map = new Map<string, DatasetShape>()
    for (const result of shapeQueries) {
      if (result.data) map.set(result.data.dataset.slug, result.data.dataset)
    }
    return map
    // The queries array is rebuilt on every render; the shapes it produced are what matter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [shapeQueries.map((one) => one.data?.dataset.slug).join('|')])

  // The declaration that can answer "what values does this column hold" — the first one that has
  // the column. A filter names a column, not a dataset; this is only where its choices come from.
  const holderOf = (field: string) => {
    for (const [slug, shape] of shapes) {
      if (shape.columns.some((one) => one.name === field)) return slug
    }
    return ''
  }

  // A list of values needs a column whose values may be shown: `order_id` is filterable and not a
  // dimension, so grouping by it is a question the server refuses — and asking it would leave a 422
  // in the log for a dropdown that has nothing to list anyway.
  const listable = (field: string) =>
    [...shapes.values()].some((shape) =>
      shape.columns.some((one) => one.name === field && one.filter && one.show),
    )
  const enumFilters = filters.filter(
    (one) => one.kind === 'enum' && holderOf(one.slot.field) && listable(one.slot.field),
  )
  const enumQueries = useQueries({
    queries: enumFilters.map((one) => {
      const slug = holderOf(one.slot.field)
      return {
        queryKey: ['dataset-values', slug, one.slot.field],
        queryFn: () => api.listColumnValues(slug, one.slot.field),
        staleTime: 60_000,
      }
    }),
  })
  const enumValues = new Map<string, string[]>()
  enumFilters.forEach((one, at) => {
    enumValues.set(
      one.id,
      (enumQueries[at]?.data?.rows ?? [])
        .map((row) => (row[0] === null ? '' : String(row[0])))
        .filter((value) => value !== ''),
    )
  })

  // Which dropdown is open, by filter id: one at a time, and only ever one.
  const [openPicker, setOpenPicker] = useState('')
  // Where the open list hangs. A line scrolls sideways, and anything absolutely positioned inside a
  // scroller is clipped by it — the list is drawn at the window instead, from the trigger's corner.
  const [anchor, setAnchor] = useState<{ left: number; top: number } | null>(null)
  // Which condition is in the air: the line it is dropped on is the line it moves to.
  const [moving, setMoving] = useState('')

  // A dropdown closes when the pointer goes elsewhere or the keyboard says so. Picking a value is
  // not the only way out of one: "none" is a legitimate answer, and a panel that only closes on a
  // choice is a panel you cannot back out of.
  useEffect(() => {
    if (!openPicker) return
    const away = (event: MouseEvent) => {
      const target = event.target as HTMLElement | null
      if (target?.closest('.wb-dashboard-picker, .wb-dashboard-picker-panel')) return
      setOpenPicker('')
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpenPicker('')
    }
    document.addEventListener('mousedown', away)
    document.addEventListener('keydown', escape)
    return () => {
      document.removeEventListener('mousedown', away)
      document.removeEventListener('keydown', escape)
    }
  }, [openPicker])

  const putValue = (id: string, next: string[]) => {
    setParams(writeFilters({ ...values, [id]: next }, filters), { replace: true })
  }

  // A click is one of two things, and never both: a wired panel sets the filter it was wired to,
  // and a panel that was not wired narrows itself for this reader until they clear it.
  const pick = (panel: DashboardPanel, label: string) => {
    const link = links.find((one) => one.from.panel === panel.id)
    if (link) {
      putValue(link.to.filter, [label])
      return
    }
    // A drill reads the axis: pointing at a bar is pointing at one value of the column the bars are
    // named after.
    const field = typeof panel.viz.x === 'string' ? panel.viz.x : ''
    if (!field) return
    setDrill((current) => [
      ...current.filter((one) => one.field !== field),
      { id: `drill-${current.length}-${Date.now().toString(36)}`, field, value: label },
    ])
  }

  const moveDashboard = async (dashboardId: string, folderId: string | null) => {
    await api.moveDashboard(dashboardId, folderId)
    void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
  }

  const createFolder = async (name: string, parentId: string | null) => {
    await api.createFolder({ name, parentId })
    void queryClient.invalidateQueries({ queryKey: ['dashboard-folders'] })
  }

  const deleteFolder = async (folderId: string) => {
    await api.deleteFolder(folderId)
    void queryClient.invalidateQueries({ queryKey: ['dashboard-folders'] })
    // The dashboards inside did not move: the schema set their folder to null.
    void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
  }

  const createDashboard = async (folderId: string | null) => {
    const created = await api.createDashboard({
      name: t('dashboards.untitled'),
      folderId,
      description: '',
      body: { grid: GRID, panels: [], filterRows: [{ filters: [] }], links: [] },
    })
    void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
    navigate(space.href(`/dashboard/${created.dashboard.id}`))
  }

  const removeDashboard = async () => {
    try {
      await api.deleteDashboard(id, version.current)
      void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
      navigate(space.href('/dashboards'))
    } catch {
      setConfirming(false)
      setConflict(true)
    }
  }

  const reload = async () => {
    const fresh = await api.dashboard(id)
    version.current = fresh.dashboard.version
    setDraft(fromBoard(fresh.dashboard))
    setConflict(false)
    setDirty(false)
    setRemote(null)
  }

  const place = (moved: DashboardPanel) => {
    if (!draft) return
    commit({ ...draft, panels: settle(draft.panels, moved, GRID.columns) })
  }

  // A removed panel keeps its place and its drawing for a few seconds: the save has already gone out,
  // and a card somebody removed by accident is the one mistake an auto-saving page has to be able to
  // take back. Undo is another save, not a different mode.
  const drop = (panel: DashboardPanel) => {
    if (!draft) return
    const at = draft.panels.findIndex((one) => one.id === panel.id)
    setDropped({ panel, at })
    setDroppedAt(Date.now())
    commit({ ...draft, panels: repack(draft.panels.filter((one) => one.id !== panel.id)) })
  }

  const undoDrop = () => {
    if (!draft || !dropped) return
    const panels = [...draft.panels]
    panels.splice(Math.min(dropped.at, panels.length), 0, dropped.panel)
    commit({ ...draft, panels: repack(panels) })
    setDropped(null)
  }

  // A panel is made and edited in the workspace, not in a dialog over the dashboard: a statement and the
  // drawing it becomes do not fit in a column.
  const openAdd = () => navigate(space.href(`/dashboard/${id}/explore`))
  const openPanel = (panel: DashboardPanel) =>
    navigate(space.href(`/dashboard/${id}/explore/${panel.id}`))

  // A dashboard has two things of its own to edit — what it is called and what it is for.
  const [settings, setSettings] = useState(false)
  // The body as text, for editing somewhere else and pasting back. Held here rather than derived so
  // that a half-typed document survives re-renders.
  const [jsonOpen, setJsonOpen] = useState(false)
  const [json, setJson] = useState('')
  const [jsonProblem, setJsonProblem] = useState('')

  // Opening the dialog writes the body out once, so the box is never a stale copy of the draft.
  useEffect(() => {
    if (!jsonOpen || !draft) return
    setJson(JSON.stringify(bodyOf(draft), null, 2))
    setJsonProblem('')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [jsonOpen])
  const [confirming, setConfirming] = useState(false)
  const [paneOpen, setPaneOpen] = useState(true)
  const listQuery = useInfiniteQuery({
    queryKey: ['dashboards'],
    queryFn: ({ pageParam }) => api.listDashboards({ page: pageParam, pageSize: PAGE_SIZE }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
    staleTime: 30_000,
  })
  const boards = useLoaded(listQuery.data)
  const boardTotal = listQuery.data?.pages.at(-1)?.total ?? 0
  const foldersQuery = useQuery({
    queryKey: ['dashboard-folders'],
    queryFn: () => api.listFolders(),
    staleTime: 30_000,
  })

  // Adding a filter puts a row on the dashboard; the row is where its column, operator and value are
  // chosen. It starts on the first column the dashboard can actually filter, so the row is usable the
  // moment it appears — and a dashboard of statements, which declares nothing, starts on an empty one.
  const addFilterInline = (row: number) => {
    if (!draft) return
    // A column that can be filtered and shown: a key is filterable but its values are not a list
    // anybody may read, so a filter starting on one would have nothing to offer.
    const column = [...shapes.values()]
      .flatMap((shape) => shape.columns)
      .find((one) => one.filter && one.show)
    const filter: DashboardFilter = {
      id: newID(),
      slot: { field: column?.name ?? '' },
      kind: column ? kindOf(column.type) : 'text',
      op: column && kindOf(column.type) === 'date' ? 'range' : 'in',
      ...(column ? { name: pickText(column.labels, locale) ?? column.name } : {}),
    }
    commit({
      ...draft,
      filterRows: draft.filterRows.map((one, at) =>
        at === row ? { filters: [...one.filters, filter] } : one,
      ),
    })
  }

  // A line somebody added and left empty is theirs to keep: the count is stored, not derived from
  // what happens to sit on it.
  const addFilterRow = () => {
    if (!draft) return
    commit({ ...draft, filterRows: [...draft.filterRows, { filters: [] }] })
  }

  // Moving a condition is taking it off one line and putting it on another; nothing about the
  // condition changes, which is why it carries no line of its own.
  const moveFilterToRow = (filter: DashboardFilter, row: number) => {
    if (!draft || row < 0 || row >= draft.filterRows.length) return
    const filterRows = draft.filterRows.map((one) => ({
      filters: one.filters.filter((two) => two.id !== filter.id),
    }))
    filterRows[row] = { filters: [...filterRows[row].filters, filter] }
    commit({ ...draft, filterRows })
  }

  const dropFilterRow = (row: number) => {
    if (!draft || draft.filterRows.length <= 1) return
    commit({ ...draft, filterRows: draft.filterRows.filter((_, at) => at !== row) })
  }

  // A filter is edited where it is read: changing the column resets the value, because the old
  // value belongs to a column that is no longer being asked about.
  const patchFilter = (id: string, patch: Partial<DashboardFilter>) => {
    if (!draft) return
    const filterRows = draft.filterRows.map((row) => ({
      filters: row.filters.map((one) => (one.id === id ? { ...one, ...patch } : one)),
    }))
    if (patch.slot) {
      const kept = { ...values }
      delete kept[id]
      setParams(writeFilters(kept, filtersOf(filterRows)), { replace: true })
    }
    commit({ ...draft, filterRows })
  }

  const dropFilter = (id: string) => {
    if (!draft) return
    const filterRows = draft.filterRows.map((row) => ({
      filters: row.filters.filter((one) => one.id !== id),
    }))
    const rest = filtersOf(filterRows)
    const kept = { ...values }
    delete kept[id]
    setParams(writeFilters(kept, rest), { replace: true })
    // A filter that is gone takes its wiring with it, or a click would set nothing and say so.
    commit({ ...draft, filterRows, links: draft.links.filter((one) => one.to.filter !== id) })
  }

  // What a filter opens with, said as the default itself: a rule by its name, a value by the value.
  const defaultText = (filter: DashboardFilter) => {
    const rule = filter.default
    if (!rule || (Array.isArray(rule) && rule.length === 0)) return t('dashboards.filterDefault')
    if (typeof rule === 'string' && (DEFAULT_RULES as readonly string[]).includes(rule)) {
      return t(DEFAULT_TEXT[rule as (typeof DEFAULT_RULES)[number]])
    }
    if (Array.isArray(rule)) {
      return filter.kind === 'date' ? `${rule[0] ?? ''} – ${rule[1] ?? ''}` : rule.join(', ')
    }
    return rule
  }
  const defaultFromHeld = (filter: DashboardFilter, held: string[]): string | string[] => {
    if (filter.kind === 'date' || filter.kind === 'enum') return held
    return held[0] ?? ''
  }
  const isCurrentDefault = (filter: DashboardFilter, held: string[]) =>
    JSON.stringify(filter.default ?? null) === JSON.stringify(defaultFromHeld(filter, held))
  const setDefault = (filter: DashboardFilter, value: string | string[] | undefined) => {
    if (!draft) return
    const filterRows = draft.filterRows.map((row) => ({
      filters: row.filters.map((one) => {
        if (one.id !== filter.id) return one
        const next = { ...one }
        if (value === undefined || (Array.isArray(value) && value.length === 0) || value === '') delete next.default
        else next.default = value
        return next
      }),
    }))
    // A rule chosen now is what the board shows now: the address takes the period it resolves to.
    if (value !== undefined) {
      const resolved = defaultsOf([{ ...filter, default: value }])[filter.id]
      if (resolved) setParams(writeFilters({ ...values, [filter.id]: resolved }, filtersOf(filterRows)), { replace: true })
    }
    commit({ ...draft, filterRows })
  }

  const panelNode = (
    <DashboardsPanel
      items={boards}
      total={boardTotal}
      folders={foldersQuery.data?.items ?? []}
      loading={listQuery.isPending}
      fetching={listQuery.isFetchingNextPage}
      hasMore={Boolean(listQuery.hasNextPage)}
      onLoadMore={() => void listQuery.fetchNextPage()}
      activeId={id === '' ? null : id}
      onSelect={(next) => navigate(space.href(`/dashboard/${next}`))}
      onNew={(folderId) => void createDashboard(folderId)}
      onNewFolder={(name, parentId) => void createFolder(name, parentId)}
      onDeleteFolder={(folderId) => void deleteFolder(folderId)}
      onMove={(dashboardId, folderId) => void moveDashboard(dashboardId, folderId)}
    />
  )

  if (id === '') {
    return (
      <WorkPane
        label={t('dashboards.title')}
        listHref={space.href('/dashboard')}
        open={paneOpen}
        onOpenChange={setPaneOpen}
        className="wb-dashboard"
        head={<h1 className="wb-page-title">{t('dashboards.title')}</h1>}
        panel={panelNode}
      >
        {/* Nothing chosen is two different situations: none to choose, or one of several. */}
        {boardTotal === 0 ? (
          <EmptyState title={t('dashboards.emptyTitle')} description={t('dashboards.emptyHint')} />
        ) : (
          <EmptyState title={t('dashboards.pickOne')} description={t('dashboards.pickOneHint')} />
        )}
      </WorkPane>
    )
  }

  // A disabled query is pending forever: the index is not waiting for anything.
  if (id !== '' && dashboardQuery.isPending) {
    return (
      <main className="wb-main">
        <div className="panel-loading">
          <Spinner />
        </div>
      </main>
    )
  }

  if (!dashboard || !draft) {
    return (
      <main className="wb-main">
        <div className="content">
          <p className="field-error">{t('dashboards.notFound')}</p>
        </div>
      </main>
    )
  }

  return (
    <WorkPane
      label={t('dashboards.title')}
      listHref={space.href('/dashboard')}
      open={paneOpen}
      onOpenChange={setPaneOpen}
      className="wb-dashboard"
      panel={panelNode}
      head={
        <input
          className="wb-dashboard-name"
          value={draft.name}
          aria-label={t('dashboards.name')}
          maxLength={120}
          onChange={(event) => commit({ ...draft, name: event.target.value })}
        />
      }
      action={
        <div className="wb-dashboard-actions">
          <div className="wb-dashboard-group">
            {/* A filter is added in the bar it lands in — the `+` at the end of a line — not from
                here. One action, one door. */}
            <Button size="sm" variant={dirty ? 'secondary' : 'primary'} onClick={openAdd}>
              {t('dashboards.addPanel')}
            </Button>
          </div>
          <div className="wb-dashboard-group">
            <Button size="sm" variant="ghost" disabled={!dirty || saving} onClick={discard}>
              {t('dashboards.discard')}
            </Button>
            <Button
              size="sm"
              variant="primary"
              disabled={!dirty || saving}
              onClick={() => draft && void write(draft)}
            >
              {t('dashboards.save')}
            </Button>
          </div>
          {/* Only the two states a reader has to know about: a save in flight, and one that was
              refused. "Saved" is not news, and saying it puts a word between the buttons that looks
              like a third one. */}
          {conflict || saving ? (
            <span className="wb-dashboard-status">
              {conflict ? (
                <button type="button" className="wb-dashboard-reload" onClick={() => void reload()}>
                  {t('dashboards.conflict')}
                </button>
              ) : (
                t('dashboards.saving')
              )}
            </span>
          ) : null}
          {/* What a row of dots means everywhere else: the rest of the things this page can do,
              not one of them. */}
          <Menu
            label={t('dashboards.more')}
            panelWidth={190}
            trigger={
              <button
                type="button"
                className="wb-dashboard-settings"
                aria-label={t('dashboards.more')}
                title={t('dashboards.more')}
              >
                ⋯
              </button>
            }
            items={[
              { label: t('dashboards.menuSettings'), onSelect: () => setSettings(true) },
              { label: t('dashboards.menuJson'), onSelect: () => setJsonOpen(true) },
              { label: t('dashboards.menuDelete'), tone: 'danger', onSelect: () => setConfirming(true) },
            ]}
          />
          </div>
        }
      >

      <div className="wb-dashboard-filters">
        {(draft?.filterRows ?? []).map((filterRow, row) => (
          <div
            className="wb-dashboard-filter-row"
            key={row}
            data-drop={moving && filterRow.filters.every((one) => one.id !== moving) ? '' : undefined}
            onDragOver={(event) => {
              if (!moving) return
              event.preventDefault()
              event.dataTransfer.dropEffect = 'move'
            }}
            onDrop={(event) => {
              if (!moving) return
              event.preventDefault()
              const carried = filters.find((one) => one.id === moving)
              if (carried) moveFilterToRow(carried, row)
              setMoving('')
            }}
          >
            {filterRow.filters.map((filter) => {
          // The columns the panels can be narrowed by, in the order the declarations list them. Two
          // datasets may both call a column `region`; a filter names a column, so it appears once —
          // what it widens to is decided when a panel runs.
          const columns = [...shapes.values()]
            .flatMap((shape) => shape.columns)
            // A column that may be compared and may be shown: a key is filterable, but a filter on
            // it offers a list of ids nobody may read, and a condition on ids is not a question.
            .filter((one) => one.filter && one.show)
            .filter((one, at, all) => all.findIndex((two) => two.name === one.name) === at)
          const ops = OPS[filter.kind] ?? []
          const held = values[filter.id] ?? []
          const named = columns.find((one) => one.name === filter.slot.field)
          const op = ops.find((one) => one.value === (filter.op ?? ops[0]?.value)) ?? ops[0]
          return (
              <div
                className="wb-dashboard-filter"
                key={filter.id}
                data-kind={filter.kind}
                draggable
                onDragStart={() => setMoving(filter.id)}
                onDragEnd={() => setMoving('')}
              >
              <div className="wb-dashboard-filter-top">
                {columns.length > 0 ? (
                  <Menu
                    label={t('dashboards.filterColumn')}
                    panelWidth={200}
                    panelClassName="wb-filter-menu"
                    trigger={
                      <span className="wb-filter-trigger">
                        <span className="wb-filter-name">
                          {pickText(named?.labels, locale) ?? filter.slot.field}
                        </span>
                        <ChevronDownIcon size={11} />
                      </span>
                    }
                    items={columns.map((one) => ({
                      label: pickText(one.labels, locale) ?? one.name,
                      checked: one.name === filter.slot.field,
                      onSelect: () =>
                        patchFilter(filter.id, {
                          slot: { field: one.name },
                          name: pickText(one.labels, locale) ?? one.name,
                          kind: kindOf(one.type),
                          op: OPS[kindOf(one.type)][0].value,
                        }),
                    }))}
                  />
                ) : (
                  // A dashboard of statements declares nothing, so there is no list to choose from: the
                  // column is typed, and the server says whether the statement reads it.
                  <input
                    className="wb-dashboard-filter-input"
                    aria-label={t('dashboards.filterField')}
                    placeholder={t('dashboards.filterFieldPlaceholder')}
                    value={filter.slot.field}
                    onChange={(event) =>
                      patchFilter(filter.id, { slot: { field: event.target.value } })
                    }
                  />
                )}
                {ops.length > 1 && op ? (
                  <Menu
                    label={t('dashboards.filterOp')}
                    panelWidth={168}
                    panelClassName="wb-filter-menu"
                    trigger={
                      <span className="wb-filter-trigger wb-filter-op">
                        <span className="wb-filter-name">{t(op.key)}</span>
                        <ChevronDownIcon size={11} />
                      </span>
                    }
                    items={ops.map((one) => ({
                      label: t(one.key),
                      checked: one.value === op.value,
                      onSelect: () => patchFilter(filter.id, { op: one.value }),
                    }))}
                  />
                ) : null}
                {/* What the board opens with. The trigger is the default itself once there is one;
                    a rule is resolved on every open, a value is kept as it was chosen. */}
                <Menu
                  label={t('dashboards.filterDefault')}
                  panelWidth={180}
                  panelClassName="wb-filter-menu"
                  trigger={
                    <span className="wb-filter-trigger wb-filter-default" data-set={filter.default ? '' : undefined}>
                      <span className="wb-filter-name">{defaultText(filter)}</span>
                      <ChevronDownIcon size={11} />
                    </span>
                  }
                  items={[
                    ...(filter.kind === 'date'
                      ? DEFAULT_RULES.map((rule) => ({
                          label: t(DEFAULT_TEXT[rule]),
                          checked: filter.default === rule,
                          onSelect: () => setDefault(filter, rule),
                        }))
                      : []),
                    ...(held.some((one) => one !== '')
                      ? [
                          {
                            label: t('dashboards.defaultCurrent'),
                            checked: isCurrentDefault(filter, held),
                            onSelect: () => setDefault(filter, defaultFromHeld(filter, held)),
                          },
                        ]
                      : []),
                    {
                      label: t('dashboards.defaultNone'),
                      checked: !filter.default,
                      onSelect: () => setDefault(filter, undefined),
                    },
                  ]}
                />
              </div>
              <div className="wb-dashboard-filter-value-row">
                {filter.kind === 'date' ? (
                  <>
                    <input
                      type="date"
                      className="wb-dashboard-filter-input"
                      aria-label={t('dashboards.from')}
                      value={held[0] ?? ''}
                      onChange={(event) => putValue(filter.id, [event.target.value, held[1] ?? ''])}
                    />
                    <span className="wb-dashboard-filter-dash">–</span>
                    <input
                      type="date"
                      className="wb-dashboard-filter-input"
                      aria-label={t('dashboards.to')}
                      value={held[1] ?? ''}
                      onChange={(event) => putValue(filter.id, [held[0] ?? '', event.target.value])}
                    />
                  </>
                ) : filter.kind === 'number' ? (
                  <input
                    type="number"
                    className="wb-dashboard-filter-input"
                    aria-label={t('dashboards.conditionValue')}
                    value={held[0] ?? ''}
                    onChange={(event) => putValue(filter.id, [event.target.value])}
                  />
                ) : filter.kind === 'enum' ? (
                  // A list of what the column actually holds. Nothing picked and everything picked
                  // mean the same thing — no condition — so the address is allowed to say neither.
                  <div className="wb-dashboard-picker">
                    <button
                      type="button"
                      className="wb-dashboard-filter-input wb-dashboard-picker-open"
                      aria-expanded={openPicker === filter.id}
                      onClick={(event) => {
                        if (openPicker === filter.id) {
                          setOpenPicker('')
                          return
                        }
                        const rect = event.currentTarget.getBoundingClientRect()
                        setAnchor({ left: rect.left, top: rect.bottom + 4 })
                        setOpenPicker(filter.id)
                      }}
                      // Pointing at the value is asking what it holds: the list opens where the click
                      // would have opened it, so a reader can look without committing to a click.
                      onMouseEnter={(event) => {
                        if (openPicker === filter.id) return
                        const rect = event.currentTarget.getBoundingClientRect()
                        setAnchor({ left: rect.left, top: rect.bottom + 4 })
                        setOpenPicker(filter.id)
                      }}
                    >
                      {held.length === 1
                        ? held[0]
                        : held.length > 1
                          ? t('dashboards.filterPicked', { count: held.length })
                          : t('dashboards.filterAll')}
                    </button>
                    {openPicker === filter.id && anchor
                      ? createPortal(
                      <div
                        className="wb-dashboard-picker-panel"
                        style={{ left: anchor.left, top: anchor.top }}
                      >
                        {(enumValues.get(filter.id) ?? []).length === 0 ? (
                          <p className="field-hint">{t('dashboards.filterNoValues')}</p>
                        ) : null}
                        {(enumValues.get(filter.id) ?? []).map((value) => {
                          const on = held.includes(value)
                          return (
                            <label className="dashboard-field" key={value}>
                              <input
                                type="checkbox"
                                checked={on}
                                onChange={() =>
                                  putValue(
                                    filter.id,
                                    on ? held.filter((one) => one !== value) : [...held, value],
                                  )
                                }
                              />
                              {value}
                            </label>
                          )
                        })}
                      </div>,
                      document.body,
                    )
                      : null}
                  </div>
                ) : (
                  <input
                    type="text"
                    className="wb-dashboard-filter-input"
                    aria-label={filter.slot.field}
                    value={held[0] ?? ''}
                    placeholder={t('dashboards.any')}
                    onChange={(event) => putValue(filter.id, [event.target.value])}
                  />
                )}
                <button
                  type="button"
                  className="wb-dashboard-filter-drop"
                  aria-label={t('dashboards.removeFilter')}
                  title={t('dashboards.removeFilter')}
                  onClick={() => dropFilter(filter.id)}
                >
                  <CloseIcon size={13} />
                </button>
              </div>
            </div>
              )
            })}
            <button
              type="button"
              className="wb-dashboard-filter-add"
              aria-label={t('dashboards.addFilter')}
              title={t('dashboards.addFilter')}
              onClick={() => addFilterInline(row)}
            >
              <PlusIcon size={13} />
            </button>
            {/* A line with conditions on it offers only "add": deleting the line is what an empty
                line offers, so no row ever shows two ways to delete something side by side. */}
            {row === rows - 1 ? (
              <button type="button" className="wb-dashboard-filter-newrow" onClick={addFilterRow}>
                + {t('dashboards.addFilterRow')}
              </button>
            ) : null}
            {rows > 1 && filterRow.filters.length === 0 ? (
              <button
                type="button"
                className="wb-dashboard-filter-row-drop"
                aria-label={t('dashboards.removeFilterRow')}
                title={t('dashboards.removeFilterRow')}
                onClick={() => dropFilterRow(row)}
              >
                <TrashIcon size={13} />
              </button>
            ) : null}
          </div>
        ))}
      </div>

      {drill.length > 0 ? (
        <div className="wb-dashboard-drill">
          <span className="wb-dashboard-filter-name">{t('dashboards.drill')}</span>
          {drill.map((one) => (
            <button
              key={one.id}
              type="button"
              className="wb-dashboard-drill-chip"
              onClick={() => setDrill((current) => current.filter((two) => two.id !== one.id))}
            >
              {one.field} = {one.value} ×
            </button>
          ))}
          <button type="button" className="wb-dashboard-reload" onClick={() => setDrill([])}>
            {t('dashboards.drillClear')}
          </button>
        </div>
      ) : null}

      {panels.length === 0 ? (
        <p className="wb-dashboard-empty">{t('dashboards.emptyBoardHint')}</p>
      ) : (
        // The board's palette is set on the board, so every chart on it reads the same colours and
        // nothing outside it changes.
        <div className="wb-dashboard-board" data-palette={palette}>
          <BoardPalette.Provider value={palette}>
            <DashboardGrid
              panels={panels}
              grid={dashboard.body.grid ?? GRID}
              editable
              onPlace={place}
              onOpen={openPanel}
              onRemove={drop}
              renderPanel={(panel, report) => (
                <ChartCard
                  panel={asChartPanel(panel)}
                  filters={panelFilters(panel, [...filters, ...drillFilters], values)}
                  onPick={(label) => pick(panel, label)}
                  onChrome={report}
                  // The card's header already names the panel; a lone figure under it would repeat it.
                  captionless={Boolean(pickText(panel.title, locale, panel.defaultLocale))}
                  bare
                />
              )}
            />
          </BoardPalette.Provider>
        </div>
      )}

      {/* Somebody else saved. A page that adopted it would throw away whatever this tab is holding,
          so it says so and waits. */}
      {remote !== null ? (
        <div className="wb-notice" role="status">
          <p className="wb-notice-title">{t('dashboards.remoteTitle')}</p>
          <p className="wb-notice-body">
            {dirty ? t('dashboards.remoteWithEdits') : t('dashboards.remoteClean')}
          </p>
          <div className="wb-notice-actions">
            <Button size="sm" variant="primary" onClick={() => void reload()}>
              {t('dashboards.refresh')}
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setRemote(null)}>
              {t('dashboards.later')}
            </Button>
          </div>
        </div>
      ) : null}

      {/* A removal is a save that already happened: the only honest offer is to write it back. */}
      {dropped ? (
        <div className="wb-dashboard-undo" role="status">
          <span>{t('dashboards.panelRemoved')}</span>
          <Button size="sm" variant="ghost" onClick={undoDrop}>
            {t('dashboards.undo')}
          </Button>
        </div>
      ) : null}

      <Modal
        open={confirming}
        onClose={() => setConfirming(false)}
        title={t('dashboards.delete')}
        description={t('dashboards.deleteHint', { name: draft?.name ?? '', count: draft?.panels.length ?? 0 })}
        footer={
          <Button variant="danger" onClick={() => void removeDashboard()}>
            {t('common.delete')}
          </Button>
        }
      >
        <p className="field-hint">{t('dashboards.deleteNote')}</p>
      </Modal>

      <Modal
        open={settings}
        onClose={() => {
          setSettings(false)
          setJsonProblem('')
        }}
        title={t('dashboards.settings')}
        footer={
          <Button variant="primary" onClick={() => setSettings(false)}>
            {t('dashboards.apply')}
          </Button>
        }
      >
        <div className="dialog-stack">
          <Field label={t('dashboards.name')}>
            <Input
              value={draft.name}
              maxLength={120}
              onChange={(event) => commit({ ...draft, name: event.target.value })}
            />
          </Field>
          <Field label={t('dashboards.description')}>
            <Input
              value={draft.description}
              maxLength={500}
              onChange={(event) => commit({ ...draft, description: event.target.value })}
            />
          </Field>
          <Field label={t('dashboards.palette')}>
            {/* Four swatches each: the colours are the choice. */}
            <div className="wb-palettes" role="radiogroup" aria-label={t('dashboards.palette')}>
              {PALETTES.map((one) => (
                <button
                  key={one.value}
                  type="button"
                  role="radio"
                  className="wb-palette"
                  data-palette={one.value}
                  aria-checked={palette === one.value}
                  data-on={palette === one.value ? '' : undefined}
                  onClick={() =>
                    commit({ ...draft, theme: one.value === 'default' ? undefined : { palette: one.value } })
                  }
                >
                  <span className="wb-palette-swatches" aria-hidden="true">
                    {[1, 2, 3, 4].map((at) => (
                      <i key={at} style={{ background: `rgb(var(--chart-series-${at}))` }} />
                    ))}
                  </span>
                  {t(one.key)}
                </button>
              ))}
            </div>
          </Field>
        </div>
      </Modal>

      <Modal
        open={jsonOpen}
        size="lg"
        onClose={() => {
          setJsonOpen(false)
          setJsonProblem('')
        }}
        title={t('dashboards.menuJson')}
        description={t('dashboards.jsonHint')}
        footer={
          <Button variant="primary" onClick={() => setJsonOpen(false)}>
            {t('dashboards.done')}
          </Button>
        }
      >
        <div className="dialog-stack">
          {/* The body as text, in a dialog of its own: pasting one replaces every panel, which is
              not a setting and does not belong in a form about a name. */}
          <div className="wb-json">
            <div className="wb-json-head">
              <span className="wb-json-actions">
                <Button
                  size="sm"
                  onClick={() => {
                    const blob = new Blob(
                      [
                        JSON.stringify(bodyOf(draft), null, 2),
                      ],
                      { type: 'application/json' },
                    )
                    const url = URL.createObjectURL(blob)
                    const link = document.createElement('a')
                    link.href = url
                    link.download = `${draft.name || 'dashboard'}.json`
                    link.click()
                    URL.revokeObjectURL(url)
                  }}
                >
                  {t('dashboards.jsonDownload')}
                </Button>
                <label className="btn btn-secondary btn-sm">
                  {t('dashboards.jsonLoad')}
                  <input
                    type="file"
                    accept="application/json,.json"
                    hidden
                    onChange={async (event) => {
                      const file = event.target.files?.[0]
                      event.target.value = ''
                      if (!file) return
                      const text = await file.text()
                      setJson(text)
                      applyJson(text)
                    }}
                  />
                </label>
                <Button size="sm" variant="primary" onClick={() => applyJson(json)}>
                  {t('dashboards.jsonApply')}
                </Button>
              </span>
            </div>
            <JsonEditor
              value={json}
              onChange={(next) => {
                setJson(next)
                setJsonProblem('')
              }}
            />
            {jsonProblem ? <p className="wb-json-problem">{jsonProblem}</p> : null}
          </div>
        </div>
      </Modal>
    </WorkPane>
  )
}
