import { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useBeforeUnload, useBlocker, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api, ApiError } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import type { MessageKey } from '@console/i18n'
import { Button, EmptyState, Field, Input, Menu, Modal, Select, Spinner } from '@console/components/ui'
import type {
  Dashboard,
  DashboardFilter,
  DashboardFilterRow,
  DashboardLink,
  DashboardPalette,
  DashboardPanel,
  DashboardSection,
  DashboardTheme,
  DatasetShape,
  FilterOp,
} from '@console/types'
import ChartCard from '../../chart-spec/ChartCard'
import type { ChartChrome } from '../../chart-spec/ChartCard'
import { BoardPalette } from '../../chart-spec/palette'
import { ChevronDownIcon, PencilIcon, PlusIcon, TrashIcon } from '@console/components/icons'
import { pickText } from '../../chart-spec/text'
import { press } from '@console/lib/analytics'
import { useSpace } from '../../state/space'
import { nextPage, useLoaded } from '../../paging'
import { PageHead, ResourceLanding, WorkPane } from '../shell/Pane'
import './dashboard-content.css'
import { JsonEditor } from '../../components/JsonEditor'
import { dashboardDrafts } from '../../state/dashboardDraft'
import { DashboardGrid } from './DashboardGrid'
import { captureBoard, saveHtml, savePdf, savePng } from './export'
import { clonePanelForBoard, readPanelClipboard, writePanelClipboard } from './panelClipboard'
import DashboardsPanel from './DashboardsPanel'
import {
  DEFAULT_RULES,
  GRID,
  addressWithDefaults,
  parseDashboard,
  parseDashboardBody,
  asChartPanel,
  defaultsOf,
  filterRowsOf,
  filtersOf,
  panelFilters,
  nextRow,
  packBlocks,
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
/** One column a dashboard filter may start on. */
type FilterColumn = DatasetShape['columns'][number]

interface Draft {
  grid: { columns: number; rowHeight: number; gap: number }
  name: string
  description: string
  panels: DashboardPanel[]
  sections?: DashboardSection[]
  filterRows: DashboardFilterRow[]
  links: DashboardLink[]
  theme?: DashboardTheme
}

function fromBoard(dashboard: Dashboard): Draft {
  return {
    grid: dashboard.body.grid ?? GRID,
    name: dashboard.name,
    description: dashboard.description,
    panels: dashboard.body.panels,
    sections: dashboard.body.sections,
    filterRows: filterRowsOf(dashboard.body),
    links: dashboard.body.links ?? [],
    theme: dashboard.body.theme,
  }
}

/** The body as it is written: the theme only when one was chosen, so a plain board stays plain. */
function bodyOf(draft: Draft) {
  return {
    grid: draft.grid,
    panels: draft.panels,
    ...(draft.sections && draft.sections.length > 0 ? { sections: draft.sections } : {}),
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
    queryKey: ['dashboard', space.homeKey, id],
    queryFn: async () => {
      const result = await api.dashboard(id)
      if ((result.dashboard.groupId ?? '') !== space.homeKey) throw new Error(t('dashboards.notFound'))
      return { dashboard: parseDashboard(result.dashboard) }
    },
    // The index is this page with nothing chosen: no dashboard to read, and no request to make.
    enabled: id !== '',
    refetchOnWindowFocus: false,
    staleTime: 30_000,
  })
  const dashboard = dashboardQuery.data?.dashboard

  const [draft, setDraft] = useState<Draft | null>(null)
  const [editingLayout, setEditingLayout] = useState(false)
  // Editing a board is what makes its filters editable: one mode, no second switch inside it.
  const configuringFilters = editingLayout
  const [conflict, setConflict] = useState(false)
  /** Something in the draft is not on the dashboard yet. */
  const [dirty, setDirty] = useState(false)
  /** A version on the server that this page has not adopted: somebody else saved. */
  const [remote, setRemote] = useState<number | null>(null)
  /** The panel somebody just removed, and where it was: enough to put it back. */
  const [dropped, setDropped] = useState<{ panel: DashboardPanel; at: number; links: DashboardLink[]; mutedIds: string[] } | null>(null)
  const [droppedAt, setDroppedAt] = useState(0)
  const [saving, setSaving] = useState(false)
  const [exporting, setExporting] = useState<'' | 'png' | 'pdf' | 'html'>('')
  const [exportProblem, setExportProblem] = useState('')
  const version = useRef(0)
  const hydrated = useRef<string | null>(null)
  const identity = `${space.homeKey}:${id}`
  const currentIdentity = useRef(identity)
  currentIdentity.current = identity
  const [saveProblem, setSaveProblem] = useState('')
  const [deleting, setDeleting] = useState(false)
  const [deleteProblem, setDeleteProblem] = useState('')
  const [reloadOpen, setReloadOpen] = useState(false)
  const [reloading, setReloading] = useState(false)
  const acceptedNavigation = useRef(false)
  const blocker = useBlocker(({ currentLocation, nextLocation }) => dirty && !acceptedNavigation.current &&
    currentLocation.pathname !== nextLocation.pathname &&
    !nextLocation.pathname.startsWith(`${space.href(`/dashboard/${id}/explore`)}`))
  useBeforeUnload((event) => {
    if (!dirty) return
    event.preventDefault()
    event.returnValue = ''
  })

  useEffect(() => {
    setDraft(null)
    setEditingLayout(false)
    setDirty(false)
    setConflict(false)
    setRemote(null)
    setDropped(null)
    setDrill([])
    setSaveProblem('')
    setDeleteProblem('')
    hydrated.current = null
    acceptedNavigation.current = false
  }, [identity])

  // Hydrated once per dashboard, and again whenever the server is **ahead** of what this page last
  // wrote: that is somebody else's save — a panel edited in the workspace, another tab — and the
  // page has to show it. A save of our own records its version, so it never re-hydrates itself.
  useEffect(() => {
    if (!dashboard) return
    const otherDashboard = hydrated.current !== identity
    if (otherDashboard) {
      hydrated.current = identity
      const planned = dashboardDrafts.get(space.homeKey, dashboard.id)
      version.current = planned?.baseVersion ?? dashboard.version
      setDraft(fromBoard(planned ? { ...dashboard, name: planned.name, description: planned.description, body: planned.body } : dashboard))
      setDirty(planned !== null)
      setEditingLayout(planned !== null)
      setRemote(planned && planned.baseVersion !== dashboard.version ? dashboard.version : null)
      return
    }
    // Another writer's save arrives as a notice, never as a replacement: this tab may be holding
    // work that is not on the dashboard, and adopting silently is how it would be lost.
    if (dashboard.version !== version.current) setRemote(dashboard.version)
  }, [dashboard, identity, space.homeKey])

  const write = async (next: Draft) => {
    if (saving || !next.name.trim()) return
    const revision = dashboardDrafts.get(space.homeKey, id)?.revision ?? 0
    const requestedVersion = version.current
    setSaveProblem('')
    setSaving(true)
    try {
      const result = await api.updateDashboard(id, {
        name: next.name.trim(),
        description: next.description,
        body: bodyOf(next),
        expectedVersion: requestedVersion,
      })
      result.dashboard = parseDashboard(result.dashboard)
      const clean = dashboardDrafts.saved(space.homeKey, id, revision, result.dashboard.version)
      queryClient.setQueryData(['dashboard', space.homeKey, id], result)
      void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
      if (currentIdentity.current !== identity) return
      version.current = result.dashboard.version
      setConflict(false)
      setDirty(!clean)
      setRemote(null)
    } catch (error) {
      // A layout somebody else changed is not a value to overwrite: the page says so and waits.
      if (currentIdentity.current !== identity) return
      if (error instanceof ApiError && error.status === 409) setConflict(true)
      setSaveProblem(error instanceof ApiError && Object.keys(error.fields).length
        ? Object.values(error.fields).join('; ') : error instanceof Error ? error.message : String(error))
    } finally {
      setSaving(false)
    }
  }

  // The board as one file. The page is read from what is on screen, so the export carries the
  // current draft even before it is saved.
  const exportBoard = async (format: 'png' | 'pdf' | 'html') => {
    const element = document.querySelector<HTMLElement>('.wb-dashboard-flow')
    if (!element) return
    setExporting(format)
    setExportProblem('')
    try {
      // A board still reading its answers is not the board somebody asked to export: wait for the
      // panels to settle, but do not hold the export hostage to one that never answers.
      const deadline = Date.now() + 15_000
      while (document.querySelector('[data-reading]') && Date.now() < deadline) {
        await new Promise((resolve) => setTimeout(resolve, 120))
      }
      // A chart is loaded on demand: the answer can be here while its canvas is still arriving.
      const drawDeadline = Date.now() + 5_000
      while (
        Date.now() < drawDeadline &&
        [...document.querySelectorAll('.wb-chart-canvas')].some((host) => !host.querySelector('canvas') || !host.hasAttribute('data-drawn'))
      ) {
        await new Promise((resolve) => setTimeout(resolve, 80))
      }
      await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)))
      await new Promise((resolve) => setTimeout(resolve, 250))
      const title = draft?.name.trim() || 'dashboard'
      const board = await captureBoard(element, draft?.name.trim() ?? '')
      if (!board) throw new Error('The board could not be drawn.')
      const base = title.replace(/[\\/:*?"<>|]+/g, '-')
      if (format === 'png') savePng(board, `${base}.png`)
      else if (format === 'pdf') savePdf(board, `${base}.pdf`, element.scrollWidth)
      else saveHtml(board, `${base}.html`, title)
    } catch {
      setExportProblem(t('dashboards.exportFailed'))
    } finally {
      setExporting('')
    }
  }

  const openSection = (section?: DashboardSection) => {
    setSectionTitle(section?.title ?? '')
    setSectionEditing(section ?? 'new')
  }

  const saveSection = () => {
    if (!draft || sectionEditing === null) return
    const title = sectionTitle.trim()
    if (!title) return
    const sections = draft.sections ?? []
    const next =
      sectionEditing === 'new'
        ? [...sections, { id: `sec-${newID()}`, title, y: nextRow(panels) }]
        : sections.map((one) => (one.id === sectionEditing.id ? { ...one, title } : one))
    commit({ ...draft, sections: next })
    setSectionEditing(null)
  }

  const toggleSection = (section: DashboardSection) => {
    if (!draft) return
    commit({
      ...draft,
      sections: (draft.sections ?? []).map((one) =>
        one.id === section.id ? { ...one, collapsed: !one.collapsed } : one,
      ),
    })
  }

  const deleteSection = (section: DashboardSection) => {
    if (!draft) return
    const sections = (draft.sections ?? []).filter((one) => one.id !== section.id)
    const panels = draft.panels.map((panel) =>
      panel.section === section.id ? { ...panel, section: undefined } : panel,
    )
    commit({ ...draft, sections, panels: packBlocks(panels, sections, GRID.columns) })
  }

  const moveToSection = (panel: DashboardPanel, sectionId: string) => {
    if (!draft) return
    const target = draft.sections?.find((one) => one.id === sectionId)
    const firstInTarget = target && !draft.panels.some((one) => one.id !== panel.id && one.section === sectionId)
    const panels = draft.panels.map((one) =>
      one.id === panel.id ? { ...one, section: sectionId || undefined } : one,
    )
    const sections = firstInTarget
      ? (draft.sections ?? []).map((one) => (one.id === sectionId ? { ...one, y: panel.y } : one))
      : draft.sections
    commit({ ...draft, sections, panels: packBlocks(panels, sections, GRID.columns, panel.id) })
  }

  // Copying a panel has two meanings, and the author picks one: a duplicate here, or a definition
  // kept in this browser for another board to paste.
  const copyPanel = (panel: DashboardPanel) => {
    if (!draft || draft.panels.length >= 60) return
    press('panel.copy')
    const duplicate = clonePanelForBoard(panel, nextRow(draft.panels), t('dashboards.panelCopySuffix'))
    commit({ ...draft, panels: [...draft.panels, duplicate] })
  }

  const copyPanelToAnotherBoard = (panel: DashboardPanel) => {
    const stored = writePanelClipboard(panel)
    if (!stored) return
    setPanelClipboard(stored)
    press('panel.copy')
    setPanelNote(t('dashboards.panelCopiedForBoard'))
    window.setTimeout(() => setPanelNote(''), 2400)
  }

  const pastePanel = () => {
    const source = panelClipboard ?? readPanelClipboard()
    if (!draft || !source || draft.panels.length >= 60) return
    press('panel.paste')
    commit({ ...draft, panels: [...draft.panels, clonePanelForBoard(source, nextRow(draft.panels))] })
  }

  // An edit is an edit, not a request. The draft lives in this tab until somebody presses Save, so a
  // drag is one unsaved layout rather than twenty writes nobody asked for.
  const commit = (next: Draft) => {
    dashboardDrafts.set(space.homeKey, id, { name: next.name, description: next.description,
      body: bodyOf(next), baseVersion: version.current })
    setDraft(next)
    setDirty(true)
    setSaveProblem('')
  }

  const discard = () => {
    if (!dashboard) return
    // Discarding drops the plan as well, or the next visit would open on it again.
    dashboardDrafts.clear(space.homeKey, id)
    version.current = dashboard.version
    setDraft(fromBoard(dashboard))
    setDirty(false)
    setConflict(false)
    setRemote(null)
    setSaveProblem('')
  }

  // The offer to undo lasts a few seconds; after that the removal is what the page holds.
  useEffect(() => {
    if (!dropped) return
    const id = window.setTimeout(() => setDropped(null), 8000)
    return () => window.clearTimeout(id)
  }, [dropped, droppedAt])

  // Validate the complete structure of JSON files and text before allowing data into the draft or renderer.
  const applyJson = (text: string) => {
    if (!draft) return
    try {
      const body = parseDashboardBody(JSON.parse(text))
      setJsonProblem('')
      commit({
        ...draft,
        grid: body.grid ?? GRID,
        panels: body.panels,
        sections: body.sections,
        filterRows: filterRowsOf(body),
        links: body.links ?? [],
        theme: body.theme ?? draft.theme,
      })
    } catch (error) {
      setJsonProblem(error instanceof Error ? error.message : String(error))
    }
  }

  const filters = useMemo(() => filtersOf(draft?.filterRows ?? []), [draft?.filterRows])
  const palette = draft?.theme?.palette ?? 'default'
  const rows = draft?.filterRows.length ?? 1
  const panels = useMemo(() => draft?.panels ?? [], [draft?.panels])

  const boardSections = draft?.sections ?? []
  const ungrouped = panels.filter((panel) => !panel.section)
  const renderBoardPanel = (panel: DashboardPanel, report: (chrome: ChartChrome | null) => void) => (
    <ChartCard
      panel={asChartPanel(panel)}
      filters={panelFilters(panel, [...filters, ...drillFilters], values)}
      onPick={panel.sql ? undefined : (label) => pick(panel, label)}
      onChrome={report}
      captionless={Boolean(pickText(panel.title, locale, panel.defaultLocale))}
      bare
    />
  )

  const sectionBlocks = [
    ...(ungrouped.length > 0
      ? [{
          key: 'ungrouped',
          section: null as DashboardSection | null,
          panels: ungrouped,
          minY: Math.min(...ungrouped.map((panel) => panel.y)),
          minX: Math.min(...ungrouped.map((panel) => panel.x)),
          maxX: Math.max(...ungrouped.map((panel) => panel.x + panel.w - 1)),
        }]
      : []),
    ...boardSections.map((section) => {
      const panels = draftPanelsForSection(section.id)
      return {
        key: section.id,
        section,
        panels,
        minY: section.y ?? (panels.length > 0 ? Math.min(...panels.map((panel) => panel.y)) : Number.POSITIVE_INFINITY),
        minX: panels.length > 0 ? Math.min(...panels.map((panel) => panel.x)) : 0,
        maxX: panels.length > 0 ? Math.max(...panels.map((panel) => panel.x + panel.w - 1)) : 11,
      }
    }),
  ].sort((left, right) => left.minY - right.minY || (left.section ? (right.section ? 0 : -1) : right.section ? 1 : 0))

  function draftPanelsForSection(sectionId: string): DashboardPanel[] {
    return panels.filter((panel) => panel.section === sectionId)
  }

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
  const hasDraft = Boolean(draft)
  // The address is read when defaults change, not when a reader changes a value: putting params in
  // the effect's dependencies would write the defaults back over a value somebody just cleared.
  const address = useRef({ params, filters })
  address.current = { params, filters }
  useEffect(() => {
    if (!hasDraft) return
    const next = addressWithDefaults(address.current.params, address.current.filters)
    if (next) setParams(next, { replace: true })
  }, [dashboard?.id, defaultsPrint, hasDraft, setParams])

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
      queryKey: ['dataset-shape', space.homeKey, one],
      queryFn: () => api.datasetShape(one, { group: space.homeKey }),
      staleTime: Infinity,
    })),
  })
  const shapes = new Map<string, DatasetShape>()
  for (const result of shapeQueries) {
    if (result.data) shapes.set(result.data.dataset.slug, result.data.dataset)
  }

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
        queryKey: ['dataset-values', space.homeKey, slug, one.slot.field],
        queryFn: () => api.listColumnValues(slug, one.slot.field, space.homeKey),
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
    if (panel.sql) return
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
    await api.createFolder({ name, parentId, groupId: space.homeKey || null })
    void queryClient.invalidateQueries({ queryKey: ['dashboard-folders'] })
  }

  const deleteFolder = async (folderId: string) => {
    await api.deleteFolder(folderId)
    void queryClient.invalidateQueries({ queryKey: ['dashboard-folders'] })
    // The dashboards inside did not move: the schema set their folder to null.
    void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
  }

  const createDashboard = async (folderId: string | null) => {
    press('dashboard.create')
    const created = await api.createDashboard({
      name: t('dashboards.untitled'),
      folderId,
      groupId: space.homeKey || null,
      description: '',
      body: { grid: GRID, panels: [], filterRows: [{ filters: [] }], links: [] },
    })
    void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
    navigate(space.href(`/dashboard/${created.dashboard.id}`))
  }

  const removeDashboard = async () => {
    if (deleting) return
    press('dashboard.delete')
    setDeleting(true)
    setDeleteProblem('')
    try {
      await api.deleteDashboard(id, version.current)
      dashboardDrafts.clear(space.homeKey, id)
      setDirty(false)
      setConfirming(false)
      void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
      // Deletion was explicitly confirmed, so navigation no longer retains the deleted draft.
      hydrated.current = null
      acceptedNavigation.current = true
      setDraft(null)
      navigate(space.href('/dashboard'))
    } catch (error) {
      setDeleteProblem(error instanceof Error ? error.message : String(error))
      if (error instanceof ApiError && error.status === 409) setConflict(true)
    } finally {
      setDeleting(false)
    }
  }

  const reload = async () => {
    if (reloading) return
    setReloading(true)
    try {
      const fresh = await dashboardQuery.refetch({ throwOnError: true })
      if (!fresh.data) return
      version.current = fresh.data.dashboard.version
      dashboardDrafts.clear(space.homeKey, id)
      setDraft(fromBoard(fresh.data.dashboard))
      setConflict(false)
      setDirty(false)
      setRemote(null)
      setSaveProblem('')
      setReloadOpen(false)
    } catch (error) {
      setSaveProblem(error instanceof Error ? error.message : String(error))
    } finally { setReloading(false) }
  }

  const place = (moved: DashboardPanel) => {
    if (!draft) return
    // A section has its own grid and its own rows. Settling across the whole board would push
    // panels in other sections around even though they do not share coordinates.
    const scope = draft.panels.filter((panel) =>
      moved.section ? panel.section === moved.section : !panel.section,
    )
    const settled = new Map(settle(scope, moved, GRID.columns).map((panel) => [panel.id, panel]))
    commit({ ...draft, panels: draft.panels.map((panel) => settled.get(panel.id) ?? panel) })
  }

  // Undo restores the removed panel, links and exclusions in the unsaved draft.
  const drop = (panel: DashboardPanel) => {
    if (!draft) return
    // Removing a panel is an edit to the board, and the board is the screen being counted: an
    // affordance somebody uses is worth one event, a stream of every click is not.
    press('panel.remove')
    const at = draft.panels.findIndex((one) => one.id === panel.id)
    setDropped({ panel, at, links: draft.links.filter((one) => one.from.panel === panel.id),
      mutedIds: filters.filter((one) => one.muted?.includes(panel.id)).map((one) => one.id) })
    setDroppedAt(Date.now())
    commit({ ...draft, panels: repack(draft.panels.filter((one) => one.id !== panel.id)),
      links: draft.links.filter((one) => one.from.panel !== panel.id),
      filterRows: draft.filterRows.map((row) => ({ filters: row.filters.map((one) => ({ ...one, muted: one.muted?.filter((id) => id !== panel.id) })) })) })
  }

  const undoDrop = () => {
    if (!draft || !dropped) return
    const panels = [...draft.panels]
    panels.splice(Math.min(dropped.at, panels.length), 0, dropped.panel)
    commit({ ...draft, panels: repack(panels), links: [...draft.links, ...dropped.links.filter((one) => filters.some((filter) => filter.id === one.to.filter))],
      filterRows: draft.filterRows.map((row) => ({ filters: row.filters.map((one) => dropped.mutedIds.includes(one.id)
        ? { ...one, muted: [...(one.muted ?? []), dropped.panel.id] } : one) })) })
    setDropped(null)
  }

  // A panel is made and edited in the workspace, not in a dialog over the dashboard: a statement and the
  // drawing it becomes do not fit in a column.
  const openAdd = () => navigate(space.href(`/dashboard/${id}/explore`))
  const openPanel = (panel: DashboardPanel) => {
    press('panel.edit')
    if (panel.viz.kind === 'text') {
      openText(panel)
      return
    }
    navigate(space.href(`/dashboard/${id}/explore/${panel.id}`))
  }

  const openText = (panel?: DashboardPanel) => {
    setTextForm(
      panel
        ? {
            title: pickText(panel.title, locale, panel.defaultLocale) ?? '',
            text: panel.viz.text ?? '',
            fill: panel.viz.textStyle?.fill ?? '',
            color: panel.viz.textStyle?.color ?? '',
            size: panel.viz.textStyle?.size ?? 16,
            weight: panel.viz.textStyle?.weight ?? 'normal',
            align: panel.viz.textStyle?.align ?? 'left',
          }
        : { title: '', text: '', fill: '', color: '', size: 16, weight: 'normal', align: 'left' },
    )
    const size = panel?.viz.textStyle?.size ?? 16
    setTextSizeText(String(size))
    setTextEditing(panel ?? 'new')
  }

  const saveText = () => {
    if (!draft || textEditing === null) return
    const base =
      textEditing === 'new'
        ? { id: newID(), x: 0, y: nextRow(panels), w: 6, h: 5 }
        : textEditing
    const size = Math.min(48, Math.max(10, Math.round(Number(textSizeText) || textForm.size)))
    const textStyle = {
      ...(textForm.fill ? { fill: textForm.fill } : {}),
      ...(textForm.color ? { color: textForm.color } : {}),
      ...(size !== 16 ? { size } : {}),
      ...(textForm.weight !== 'normal' ? { weight: textForm.weight } : {}),
      ...(textForm.align !== 'left' ? { align: textForm.align } : {}),
    }
    const built: DashboardPanel = {
      ...base,
      title: textForm.title.trim(),
      viz: {
        ...(textEditing === 'new' ? {} : textEditing.viz),
        kind: 'text',
        text: textForm.text,
        ...(Object.keys(textStyle).length > 0 ? { textStyle } : {}),
      },
    }
    commit({
      ...draft,
      panels:
        textEditing === 'new'
          ? [...draft.panels, built]
          : draft.panels.map((one) => (one.id === built.id ? built : one)),
    })
    setTextEditing(null)
  }

  // A dashboard has two things of its own to edit — what it is called and what it is for.
  const [settings, setSettings] = useState(false)
  // A text panel is written in place: no dataset, no query, just the author's words and their look.
  const [textEditing, setTextEditing] = useState<DashboardPanel | 'new' | null>(null)
  const [textForm, setTextForm] = useState({
    title: '',
    text: '',
    fill: '',
    color: '',
    size: 16,
    weight: 'normal' as 'normal' | 'medium' | 'bold',
    align: 'left' as 'left' | 'center' | 'right',
  })
  const [textSizeText, setTextSizeText] = useState('16')
  const [sectionEditing, setSectionEditing] = useState<DashboardSection | 'new' | null>(null)
  const [sectionDeleting, setSectionDeleting] = useState<DashboardSection | null>(null)
  const [sectionTitle, setSectionTitle] = useState('')
  const [panelClipboard, setPanelClipboard] = useState<DashboardPanel | null>(readPanelClipboard)
  const [panelNote, setPanelNote] = useState('')
  // The body as text, for editing somewhere else and pasting back. Held here rather than derived so
  // that a half-typed document survives re-renders.
  const [jsonOpen, setJsonOpen] = useState(false)
  const [json, setJson] = useState('')
  const [jsonProblem, setJsonProblem] = useState('')

  // Opening the dialog writes the body out once, so the box is never a stale copy of the draft.
  const jsonDraft = useRef(draft)
  jsonDraft.current = draft
  useEffect(() => {
    const current = jsonDraft.current
    if (!jsonOpen || !current) return
    setJson(JSON.stringify(bodyOf(current), null, 2))
    setJsonProblem('')
  }, [jsonOpen])
  const [confirming, setConfirming] = useState(false)
  const [paneOpen, setPaneOpen] = useState(true)
  const [creatingDashboard, setCreatingDashboard] = useState(false)
  const [createProblem, setCreateProblem] = useState('')
  const listQuery = useInfiniteQuery({
    queryKey: ['dashboards', space.homeKey],
    queryFn: ({ pageParam }) => api.listDashboards({ group: space.homeKey, page: pageParam, pageSize: PAGE_SIZE }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
    staleTime: 30_000,
  })
  const boards = useLoaded(listQuery.data)
  const boardTotal = listQuery.data?.pages.at(-1)?.total ?? 0
  const foldersQuery = useQuery({
    queryKey: ['dashboard-folders', space.homeKey],
    queryFn: () => api.listFolders({ group: space.homeKey }),
    staleTime: 30_000,
  })

  // Adding a filter puts a row on the dashboard; the row is where its column, operator and value are
  // chosen. It starts on the first column the dashboard can actually filter, so the row is usable the
  // moment it appears — and a dashboard of statements, which declares nothing, starts on an empty one.
  // The columns a filter can start on, in declaration order. A key is filterable but its values are
  // not a list anybody may read, so only a column that is both shown and filterable is offered.
  const filterColumns = [
    ...new Map(
      [...shapes.values()]
        .flatMap((shape) => shape.columns)
        .filter((one) => one.filter && one.show)
        .map((one) => [one.name, one]),
    ).values(),
  ]

  const makeFilter = (chosen?: FilterColumn): DashboardFilter => {
    // A new filter starts on a column no filter is asking about yet, so Add filter does not keep
    // putting the same date on the board; when every column is taken, the first one is the fallback.
    const column =
      chosen ??
      filterColumns.find((one) => !filters.some((filter) => filter.slot.field === one.name)) ??
      filterColumns[0]
    return {
      id: newID(),
      slot: { field: column?.name ?? '' },
      kind: column ? kindOf(column.type) : 'text',
      op: OPS[column ? kindOf(column.type) : 'text'][0].value,
      ...(column ? { name: pickText(column.labels, locale) ?? column.name } : {}),
    }
  }

  // One entry for a global filter: it lands on the last line and is editable where it appears.
  const addFilterEntry = (chosen?: FilterColumn) => {
    if (!draft || filters.length >= 12) return
    const rows = draft.filterRows.length > 0 ? draft.filterRows : [{ filters: [] }]
    const at = rows.length - 1
    if (rows[at].filters.length >= 12) return
    const filter = makeFilter(chosen)
    press('dashboard.filter.add')
    commit({
      ...draft,
      filterRows: rows.map((one, index) => (index === at ? { filters: [...one.filters, filter] } : one)),
    })
  }

  // A line somebody added and left empty is theirs to keep: the count is stored, not derived from
  // what happens to sit on it.
  const addFilterRow = () => {
    if (!draft || draft.filterRows.length >= 8 || filters.length >= 12) return
    press('dashboard.filter.add')
    // A new line starts with a filter of its own: an empty line with only a delete button was a
    // place to put nothing.
    commit({ ...draft, filterRows: [...draft.filterRows, { filters: [makeFilter()] }] })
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
    press('dashboard.filter.remove')
    const removed = new Set(draft.filterRows[row]?.filters.map((one) => one.id))
    commit({ ...draft, filterRows: draft.filterRows.filter((_, at) => at !== row), links: draft.links.filter((one) => !removed.has(one.to.filter)) })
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
    const without = draft.filterRows.map((row) => ({
      filters: row.filters.filter((one) => one.id !== id),
    }))
    // A line whose last filter is gone goes with it; the last remaining line stays as the place a
    // filter will be added to.
    const filterRows =
      without.length > 1 ? without.filter((row) => row.filters.length > 0) : without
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
      loading={listQuery.isPending || foldersQuery.isPending}
      error={listQuery.error ?? foldersQuery.error}
      onRetry={() => { void listQuery.refetch(); void foldersQuery.refetch() }}
      fetching={listQuery.isFetchingNextPage}
      hasMore={Boolean(listQuery.hasNextPage)}
      onLoadMore={() => void listQuery.fetchNextPage()}
      activeId={id === '' ? null : id}
      onSelect={(next) => navigate(space.href(`/dashboard/${next}`))}
      onNew={createDashboard}
      onNewFolder={createFolder}
      onDeleteFolder={deleteFolder}
      onMove={moveDashboard}
    />
  )

  if (id === '') {
    return (
      <WorkPane
        label={t('dashboards.title')}
        listHref={space.href('/dashboard')}
        open={paneOpen}
        onOpenChange={setPaneOpen}
        className="wb-dashboard wb-dashboard-content wb-dashboard-index"
        head={<h1 className="wb-page-title">{t('dashboards.title')}</h1>}
        panel={panelNode}
      >
        <ResourceLanding title={t('dashboards.title')} description={t('dashboards.newHint')}
          action={<Button size="sm" variant="primary" loading={creatingDashboard} disabled={creatingDashboard} onClick={async () => {
            setCreateProblem('')
            setCreatingDashboard(true)
            try { await createDashboard(null) }
            catch (error) { setCreateProblem(error instanceof Error ? error.message : String(error)) }
            finally { setCreatingDashboard(false) }
          }}>{t('dashboards.new')}</Button>}>
          {createProblem ? <p className="field-error" role="alert">{createProblem}</p> : null}
          {listQuery.isPending ? <div className="panel-loading"><Spinner /></div> : listQuery.isError ? (
            <div><p className="field-error" role="alert">{listQuery.error.message}</p>
              <Button size="sm" onClick={() => void listQuery.refetch()}>{t('common.retry')}</Button></div>
          ) : boards.length === 0 ? (
            <EmptyState title={t('dashboards.emptyTitle')} description={t('dashboards.emptyHint')} />
          ) : (
            <div className="wb-dashboard-overview" role="list">
              {boards.map((one) => <div key={one.id} role="listitem">
                <button type="button" className="wb-dashboard-overview-row" title={one.description || one.name} onClick={() => navigate(space.href(`/dashboard/${one.id}`))}>
                  <span className="wb-dashboard-overview-name"><strong>{one.name}</strong></span>
                  <span className="wb-dashboard-overview-count">{t('dashboards.panelCount', { count: one.panelCount })}</span>
                  <time dateTime={one.updatedAt} title={one.updatedAt}>{new Date(one.updatedAt).toLocaleDateString(locale)}</time>
                </button>
              </div>)}
              {listQuery.hasNextPage ? <Button size="sm" loading={listQuery.isFetchingNextPage} onClick={() => void listQuery.fetchNextPage()}>{t('common.loadMore')}</Button> : null}
            </div>
          )}
        </ResourceLanding>
      </WorkPane>
    )
  }

  // A disabled query is pending forever: the index is not waiting for anything.
  if (id !== '' && dashboardQuery.isPending) {
    return (
      <main className="wb-main">
        <PageHead><h1 className="wb-page-title">{t('dashboards.title')}</h1></PageHead>
        <div className="panel-loading"><Spinner /></div>
      </main>
    )
  }

  if (!dashboard || !draft) {
    return (
      <main className="wb-main">
        <PageHead><h1 className="wb-page-title">{t('dashboards.title')}</h1></PageHead>
        <div className="content">
          <p className="field-error">{dashboardQuery.error instanceof Error ? dashboardQuery.error.message : t('dashboards.notFound')}</p>
          <Button onClick={() => void dashboardQuery.refetch()}>{t('common.retry')}</Button>
          <Button variant="ghost" onClick={() => navigate(space.href('/dashboard'))}>{t('dashboards.back')}</Button>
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
      className="wb-dashboard wb-dashboard-content"
      panel={panelNode}
      head={
        <div className="wb-dashboard-heading">
          {editingLayout ? <input
            className="wb-dashboard-name"
            value={draft.name}
            aria-label={t('dashboards.name')}
            maxLength={120}
            onChange={(event) => commit({ ...draft, name: event.target.value })}
          /> : <h1 className="wb-page-title" title={draft.name}>{draft.name}</h1>}
          {dirty ? <span className="wb-dashboard-dirty" role="status">{t('dashboards.unsaved')}</span> : null}
        </div>
      }
      action={
        <div className="wb-dashboard-actions">
          {editingLayout ? (
            <Menu
              label={t('dashboards.addPanel')}
              triggerClassName="wb-dashboard-export"
              trigger={
                <Button size="sm" variant="secondary" disabled={panels.length >= 60}>
                  <PlusIcon size={13} /> {t('dashboards.addPanel')}
                </Button>
              }
              items={[
                { label: t('dashboards.addDataPanel'), onSelect: openAdd },
                { label: t('dashboards.addTextPanel'), onSelect: () => openText() },
                ...(panelClipboard ? [{ label: t('dashboards.pastePanel'), onSelect: pastePanel }] : []),
              ]}
            />
          ) : null}
          {editingLayout ? (
            <Menu
              label={t('dashboards.addFilter')}
              triggerClassName="wb-dashboard-export"
              trigger={
                <Button size="sm" variant="secondary" disabled={filters.length >= 12}>
                  <PlusIcon size={13} /> {t('dashboards.addFilter')}
                </Button>
              }
              items={
                filterColumns.length > 0
                  ? filterColumns.map((column) => ({
                      label: pickText(column.labels, locale) ?? column.name,
                      onSelect: () => addFilterEntry(column),
                    }))
                  : [{ label: t('dashboards.addFilter'), onSelect: () => addFilterEntry() }]
              }
            />
          ) : null}
          <Button size="sm" variant={dirty || editingLayout ? 'ghost' : 'primary'} aria-pressed={editingLayout}
            onClick={() => { setEditingLayout((current) => !current); setOpenPicker(''); setMoving('') }}>
            {t(editingLayout ? 'dashboards.done' : 'common.edit')}
          </Button>
          {dirty ? <Button
            size="sm"
            variant="primary"
            disabled={saving || !draft.name.trim()}
            onClick={() => void write(draft)}
          >
            {t('dashboards.save')}
          </Button> : null}
          <Menu
            label={t('dashboards.export')}
            triggerClassName="wb-dashboard-export"
            // The progress is said on the button, not as a line in the board: a line would push the
            // board down while it is being captured and put a gap at the top of the picture.
            trigger={<Button size="sm" variant="ghost">{t(exporting ? 'dashboards.exporting' : 'dashboards.export')}</Button>}
            items={[
              { label: t('dashboards.exportImage'), disabled: exporting !== '', onSelect: () => void exportBoard('png') },
              { label: t('dashboards.exportPdf'), disabled: exporting !== '', onSelect: () => void exportBoard('pdf') },
              { label: t('dashboards.exportHtml'), disabled: exporting !== '', onSelect: () => void exportBoard('html') },
            ]}
          />
          {/* What a row of dots means everywhere else: the rest of the things this page can do,
              not one of them. */}
          <Menu
            label={t('dashboards.more')}
            panelWidth={190}
            trigger={
              <span className="wb-dashboard-settings" title={t('dashboards.more')}>⋯</span>
            }
            items={[
              { label: t('dashboards.menuSettings'), onSelect: () => setSettings(true) },
              ...(dirty ? [{ label: t('dashboards.discard'), disabled: saving, onSelect: discard }] : []),
              { label: t('dashboards.menuJson'), onSelect: () => setJsonOpen(true) },
              { label: t('dashboards.menuDelete'), tone: 'danger', onSelect: () => setConfirming(true) },
            ]}
          />
          </div>
        }
      >

      <div className="wb-dashboard-flow" data-editing={editingLayout || undefined} data-filter-config={configuringFilters || undefined}>
      {panelNote ? <div className="wb-dashboard-inline-status" role="status">{panelNote}</div> : null}
      {exportProblem ? <div className="wb-dashboard-inline-status" role="status">{exportProblem}</div> : null}
      {conflict || saving ? <div className="wb-dashboard-inline-status" role="status">
        {conflict ? <button type="button" className="wb-dashboard-reload" onClick={() => { if (dirty) setReloadOpen(true); else void reload() }}>{t('dashboards.conflict')}</button> : t('dashboards.saving')}
      </div> : null}
      {remote !== null ? <div className="wb-dashboard-inline-status" role="status">
        <span>{t('dashboards.remoteTitle')} · {t(dirty ? 'dashboards.remoteWithEdits' : 'dashboards.remoteClean')}</span>
        <Button size="sm" onClick={() => { if (dirty) setReloadOpen(true); else void reload() }}>{t('dashboards.refresh')}</Button>
        <Button size="sm" variant="ghost" onClick={() => setRemote(null)}>{t('dashboards.later')}</Button>
      </div> : null}
      {saveProblem ? <p className="field-error" role="alert">{saveProblem}</p> : null}
      {draft.description ? <p className="wb-dashboard-description">{draft.description}</p> : null}
      {panels.some((panel) => panel.sql) ? <p className="field-hint">{t('dashboards.sqlFiltersUnavailable')}</p> : null}
      {editingLayout ? <div className="wb-dashboard-layout-tools">
        <span>{t('dashboards.panelCount', { count: panels.length })}</span>
        <Button size="sm" variant="ghost" onClick={() => openSection()}>
          <PlusIcon size={13} /> {t('dashboards.newSection')}
        </Button>
      </div> : null}
      {filters.length > 0 || configuringFilters ? <div id="wb-dashboard-filter-controls" className="wb-dashboard-filters" aria-label={t('dashboards.mobileConfig')}>
        {(draft?.filterRows ?? []).map((filterRow, row) => (
          !configuringFilters && filterRow.filters.length === 0 ? null :
          <div
            className="wb-dashboard-filter-row"
            role="group"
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
                role="group"
                key={filter.id}
                data-kind={filter.kind}
                draggable={configuringFilters}
                onDragStart={() => setMoving(filter.id)}
                onDragEnd={() => setMoving('')}
              >
              <div className="wb-dashboard-filter-top">
                {!configuringFilters ? <span className="wb-dashboard-filter-label" title={filter.slot.field}>
                  {pickText(filter.name, locale) ?? pickText(named?.labels, locale) ?? filter.slot.field}
                  {op ? <span className="wb-dashboard-filter-comparison">{t(op.key)}</span> : null}
                </span> : columns.length > 0 ? (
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
                {configuringFilters && ops.length > 1 && op ? (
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
                {configuringFilters ? <button
                  type="button"
                  className="wb-dashboard-filter-drop"
                  aria-label={t('dashboards.removeFilter')}
                  title={t('dashboards.removeFilter')}
                  onClick={() => dropFilter(filter.id)}
                >
                  <TrashIcon size={12} />
                </button> : null}
              </div>
            </div>
              )
            })}
            {/* A line with conditions on it offers only "add": deleting the line is what an empty
                line offers, so no row ever shows two ways to delete something side by side. */}
            {configuringFilters && row === rows - 1 ? (
              <button type="button" className="wb-dashboard-filter-newrow" disabled={rows >= 8} onClick={addFilterRow}>
                + {t('dashboards.addFilterRow')}
              </button>
            ) : null}
            {configuringFilters && rows > 1 && filterRow.filters.length === 0 ? (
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
      </div> : null}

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
            {sectionBlocks.map((block) =>
              block.section ? (
                <section
                  key={block.key}
                  className="wb-dashboard-section"
                  data-collapsed={block.section.collapsed ? '' : undefined}
                >
                  <header
                    className="wb-dashboard-section-head"
                    style={{
                      marginLeft: `${(block.minX / 12) * 100}%`,
                      width: `${((block.maxX - block.minX + 1) / 12) * 100}%`,
                    }}
                  >
                    <button
                      type="button"
                      className="wb-dashboard-section-toggle"
                      aria-expanded={!block.section.collapsed}
                      aria-label={block.section.collapsed ? t('dashboards.expandSection') : t('dashboards.collapseSection')}
                      onClick={() => toggleSection(block.section as DashboardSection)}
                    >
                      <ChevronDownIcon size={14} />
                    </button>
                    <span className="wb-dashboard-section-title">{block.section.title}</span>
                    <span className="wb-dashboard-section-count">{block.panels.length}</span>
                    {editingLayout ? (
                      <>
                        <button
                          type="button"
                          className="wb-dashboard-card-act"
                          aria-label={t('dashboards.renameSection')}
                          title={t('dashboards.renameSection')}
                          onClick={() => openSection(block.section as DashboardSection)}
                        >
                          <PencilIcon size={13} />
                        </button>
                        <button
                          type="button"
                          className="wb-dashboard-card-act"
                          aria-label={t('dashboards.deleteSection')}
                          title={t('dashboards.deleteSection')}
                          onClick={() => setSectionDeleting(block.section as DashboardSection)}
                        >
                          <TrashIcon size={13} />
                        </button>
                      </>
                    ) : null}
                  </header>
                  {!block.section.collapsed ? (
                    <>
                      <DashboardGrid
                        panels={block.panels}
                        grid={draft.grid}
                        editable={editingLayout}
                        yOffset={block.minY}
                        sections={boardSections}
                        onPlace={place}
                        onOpen={openPanel}
                        onRemove={drop}
                        onDuplicate={copyPanel}
                        onCopy={copyPanelToAnotherBoard}
                        onMoveToSection={moveToSection}
                        renderPanel={renderBoardPanel}
                      />
                      <span className="wb-dashboard-section-rule" aria-hidden="true" />
                    </>
                  ) : null}
                </section>
              ) : (
                <DashboardGrid
                  key={block.key}
                  panels={block.panels}
                  grid={draft.grid}
                  editable={editingLayout}
                  yOffset={block.minY}
                  sections={boardSections}
                  onPlace={place}
                  onOpen={openPanel}
                  onRemove={drop}
                  onDuplicate={copyPanel}
                  onCopy={copyPanelToAnotherBoard}
                  onMoveToSection={moveToSection}
                  renderPanel={renderBoardPanel}
                />
              ),
            )}
          </BoardPalette.Provider>
        </div>
      )}


      {/* A removal is a save that already happened: the only honest offer is to write it back. */}
      {dropped ? (
        <div className="wb-dashboard-undo" role="status">
          <span>{t('dashboards.panelRemoved')}</span>
          <Button size="sm" variant="ghost" onClick={undoDrop}>
            {t('dashboards.undo')}
          </Button>
        </div>
      ) : null}

      </div>

      <Modal open={reloadOpen} busy={reloading} onClose={() => { if (!reloading) setReloadOpen(false) }} title={t('dashboards.discardConfirm')} size="sm"
        footer={<><Button disabled={reloading} onClick={() => setReloadOpen(false)}>{t('dashboards.keepEditing')}</Button><Button variant="danger" loading={reloading} onClick={() => void reload()}>{t('common.retry')}</Button></>}>
        <p>{draft?.name}</p>{saveProblem ? <p className="field-error" role="alert">{saveProblem}</p> : null}
      </Modal>
      <Modal open={blocker.state === 'blocked'} onClose={() => blocker.state === 'blocked' && blocker.reset()}
        title={t('dashboards.unsavedTitle')} description={t('dashboards.unsavedHint')}
        footer={<>
          <Button onClick={() => blocker.state === 'blocked' && blocker.reset()}>{t('dashboards.keepEditing')}</Button>
          <Button variant="primary" onClick={() => blocker.state === 'blocked' && blocker.proceed()}>{t('dashboards.leaveDraft')}</Button>
        </>}><span /></Modal>
      <Modal
        open={sectionDeleting !== null}
        onClose={() => setSectionDeleting(null)}
        title={t('dashboards.deleteSection')}
        description={sectionDeleting?.title}
        size="sm"
        footer={
          <>
            <Button onClick={() => setSectionDeleting(null)}>{t('common.cancel')}</Button>
            <Button
              variant="danger"
              onClick={() => {
                if (sectionDeleting) deleteSection(sectionDeleting)
                setSectionDeleting(null)
              }}
            >
              {t('common.delete')}
            </Button>
          </>
        }
      >
        <p className="field-hint">{t('dashboards.deleteSectionHint')}</p>
      </Modal>
      <Modal
        open={sectionEditing !== null}
        onClose={() => setSectionEditing(null)}
        title={t(sectionEditing === 'new' ? 'dashboards.newSection' : 'dashboards.renameSection')}
        size="sm"
        footer={
          <>
            <Button onClick={() => setSectionEditing(null)}>{t('common.cancel')}</Button>
            <Button variant="primary" onClick={saveSection}>{t('common.save')}</Button>
          </>
        }
      >
        <Field label={t('dashboards.sectionName')}>
          <Input
            value={sectionTitle}
            maxLength={120}
            autoFocus
            onChange={(event) => setSectionTitle(event.target.value)}
          />
        </Field>
      </Modal>
      <Modal
        open={textEditing !== null}
        onClose={() => setTextEditing(null)}
        title={t('dashboards.textPanel')}
        size="md"
        footer={
          <>
            <Button onClick={() => setTextEditing(null)}>{t('common.cancel')}</Button>
            <Button variant="primary" onClick={saveText}>{t('common.save')}</Button>
          </>
        }
      >
        <div className="dialog-stack">
          <Field label={t('dashboards.title')}>
            <Input
              value={textForm.title}
              maxLength={120}
              onChange={(event) => setTextForm((current) => ({ ...current, title: event.target.value }))}
            />
          </Field>
          <Field label={t('dashboards.textContent')}>
            <textarea
              className="input wb-text-area"
              rows={8}
              value={textForm.text}
              placeholder={t('dashboards.textDefault')}
              onChange={(event) => setTextForm((current) => ({ ...current, text: event.target.value }))}
            />
          </Field>
          <div className="wb-pair">
            <Field label={t('dashboards.textFill')}>
              <div className="wb-text-color">
                <input
                  type="color"
                  aria-label={t('dashboards.textFill')}
                  value={textForm.fill || '#ffffff'}
                  onChange={(event) => setTextForm((current) => ({ ...current, fill: event.target.value }))}
                />
                <button type="button" className="btn btn-ghost btn-sm" onClick={() => setTextForm((current) => ({ ...current, fill: '' }))}>
                  {t('dashboards.headerDefault')}
                </button>
              </div>
            </Field>
            <Field label={t('dashboards.textColor')}>
              <div className="wb-text-color">
                <input
                  type="color"
                  aria-label={t('dashboards.textColor')}
                  value={textForm.color || '#111827'}
                  onChange={(event) => setTextForm((current) => ({ ...current, color: event.target.value }))}
                />
                <button type="button" className="btn btn-ghost btn-sm" onClick={() => setTextForm((current) => ({ ...current, color: '' }))}>
                  {t('dashboards.headerDefault')}
                </button>
              </div>
            </Field>
          </div>
          <div className="wb-pair">
            <Field label={t('dashboards.textSize')}>
              <Input
                type="text"
                inputMode="numeric"
                aria-label={`${t('dashboards.textSize')} 10–48`}
                value={textSizeText}
                onChange={(event) => {
                  const raw = event.target.value
                  setTextSizeText(raw)
                  const next = Number(raw)
                  // Typing is not clamped in the middle: "24" is 2 then 4, not 2 then 104.
                  if (raw !== '' && Number.isFinite(next) && next >= 10 && next <= 48) {
                    setTextForm((current) => ({ ...current, size: Math.round(next) }))
                  }
                }}
                onBlur={() => {
                  const next = Math.min(48, Math.max(10, Math.round(Number(textSizeText) || 16)))
                  setTextSizeText(String(next))
                  setTextForm((current) => ({ ...current, size: next }))
                }}
              />
            </Field>
            <Field label={t('dashboards.textWeight')}>
              <Select
                value={textForm.weight}
                onChange={(event) => setTextForm((current) => ({ ...current, weight: event.target.value as typeof current.weight }))}
              >
                <option value="normal">{t('dashboards.textWeightNormal')}</option>
                <option value="medium">{t('dashboards.textWeightMedium')}</option>
                <option value="bold">{t('dashboards.textWeightBold')}</option>
              </Select>
            </Field>
          </div>
          <Field label={t('dashboards.textAlign')}>
            <Select
              value={textForm.align}
              onChange={(event) => setTextForm((current) => ({ ...current, align: event.target.value as typeof current.align }))}
            >
              <option value="left">{t('dashboards.textAlignLeft')}</option>
              <option value="center">{t('dashboards.textAlignCenter')}</option>
              <option value="right">{t('dashboards.textAlignRight')}</option>
            </Select>
          </Field>
        </div>
      </Modal>
      <Modal
        open={confirming}
        onClose={() => { if (!deleting) setConfirming(false) }}
        title={t('dashboards.delete')}
        description={t('dashboards.deleteHint', { name: draft?.name ?? '', count: draft?.panels.length ?? 0 })}
        footer={
          <Button variant="danger" disabled={deleting} onClick={() => void removeDashboard()}>
            {t('common.delete')}
          </Button>
        }
      >
        <p className="field-hint">{t('dashboards.deleteNote')}</p>
        {deleteProblem ? <p className="field-error" role="alert">{deleteProblem}</p> : null}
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
