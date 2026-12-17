import { lazy, Suspense, useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react'
import { useBeforeUnload, useBlocker, useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { workbenchApi as api, ApiError } from '@console/lib/api'
import { useI18n } from '@console/i18n'
import { useToast } from '@console/state/toast'
import { useAuth } from '@console/state/auth'
import type { MessageKey } from '@console/i18n'
import { Button, Combobox, Field, Input, Menu, Modal, Select, Spinner, Textarea } from '@console/components/ui'
import { CodeField } from '@console/components/editor/CodeField'
import { LocalizedTextField, trimLocalizedValue, type LocalizedValue } from '@console/components/LocalizedContent'
import type {
  Dashboard,
  DashboardDraft,
  DashboardFilter,
  DashboardPalette,
  DashboardPanel,
  DashboardSection,
  DashboardTheme,
  DashboardVersion,
  DashboardVersionSummary,
} from '@console/types'
import { ConfigurationDrawer } from '../../../components/ConfigurationDrawer'
import { MobileEditNotice } from '../../../components/MobileEditNotice'
import ChartCard from '../../../chart-spec/render/ChartCard'
import type { ChartChrome } from '../../../chart-spec/render/ChartCard'
import { BoardPalette } from '../../../chart-spec/render/palette'
import { AlertIcon, CheckIcon, ChevronDownIcon, ClockIcon, CloseIcon, DashboardIcon, DownloadIcon, EyeIcon, GlobeIcon,
  MinimizeIcon, MoreIcon, PencilIcon, PlusIcon, SaveIcon, SettingsIcon, ShareIcon, TrashIcon } from '@console/components/icons'
import { fieldLabelsOf, pickText, structuredChartTitle } from '../../../chart-spec/model/text'
import { press } from '@console/lib/analytics'
import { useSpace } from '../../../state/space'
import { workspaceRouteID } from '../../../routing/workspaceUrl'
import { useDirectoryQuery, nextPage, useLoaded } from '../../../paging'
import { PageHead, useHeadSlot, usePaneOpen, WorkPane } from '../../shell/Pane'
import { useShell } from '../../shell/Shell'
import { copyText } from '../../../clipboard'
import './dashboard-content.css'
import { dashboardDrafts } from '../../../state/dashboardDraft'
import { DashboardGrid } from './DashboardGrid'
import { EditHistoryButtons, useEditHistory } from '../model/useEditHistory'
import { GroupFilters } from './GroupFilters'
import { metricError } from '@console/components/dataset/fields/metricError'
import { fieldDisplayName } from '@console/components/dataset/fields/fieldMetadata'
import { metricRequirements } from '../../datasets/metricRequirements'
import { PrometheusPanel } from './PrometheusPanel'
import { panelMetrics, usePanelRequirements } from '../model/usePanelRequirements'
import { useDashboardDatasets } from '../model/datasets'
import { useDashboardDraft } from '../model/useDashboardDraft'
import { captureBoard, savePng, waitForBoard } from './export'
import DashboardsPanel from './DashboardsPanel'
import VersionHistory from '../../../components/VersionHistory'
import { DashboardVersionPreview } from './DashboardVersionPreview'
import {
  GRID,
  PANEL_LIMIT,
  addressWithDefaults,
  filterChanges,
  parseDashboard,
  parseDashboardBody,
  asChartPanel,
  effectiveConditions,
  dashboardDraftQueryKey,
  dashboardEditorParams,
  datasetOf,
  defaultsOf,
  filterKey,
  weekdayKey,
  groupConditions,
  groupCalendars,
  compactPanels,
  addGroupMembers,
  canJoinGroup,
  firstRow,
  nextRow,
  panelPosition,
  readFilters,
  settle,
  writeFilters,
} from '../model/dashboard'

const PAGE_SIZE = 20
const DatasetEditor = lazy(() => import('../explore/ExplorePage').then(({ ExplorePage }) => ({ default: ExplorePage })))
const PrometheusEditor = lazy(() => import('../explore/PrometheusExplorePage').then(({ PrometheusExplorePage }) => ({ default: PrometheusExplorePage })))

const { editor: panelEditorKey, panel: panelKey, section: sectionKey, mode: modeKey } = dashboardEditorParams

interface Draft {
  grid: { columns: number; rowHeight: number; gap: number }
  name: string
  description: string
  panels: DashboardPanel[]
  sections?: DashboardSection[]
  theme?: DashboardTheme
}

type BoardMode = 'read' | 'edit' | 'preview'

const emptyTextPanel = {
  title: '' as LocalizedValue,
  text: '',
  fill: '',
  color: '',
  size: 16,
  weight: 'normal' as 'normal' | 'medium' | 'bold',
  align: 'left' as 'left' | 'center' | 'right',
}

function fromBoard(dashboard: Pick<Dashboard, 'name' | 'description' | 'body'>): Draft {
  return {
    grid: dashboard.body.grid ?? GRID,
    name: dashboard.name,
    description: dashboard.description,
    panels: dashboard.body.panels,
    sections: dashboard.body.sections,
    theme: dashboard.body.theme,
  }
}

/** The body as it is written: the theme only when one was chosen, so a plain board stays plain. */
function bodyOf(draft: Draft) {
  return {
    grid: draft.grid,
    panels: draft.panels,
    ...(draft.sections && draft.sections.length > 0 ? { sections: draft.sections } : {}),
    ...(draft.theme?.palette && draft.theme.palette !== 'default' ? { theme: draft.theme } : {}),
  }
}

const PALETTES: { value: DashboardPalette; key: MessageKey }[] = [
  { value: 'default', key: 'dashboards.paletteDefault' },
  { value: 'warm', key: 'dashboards.paletteWarm' },
  { value: 'cool', key: 'dashboards.paletteCool' },
  { value: 'mono', key: 'dashboards.paletteMono' },
]

function newID(): string {
  return Math.random().toString(36).slice(2, 10)
}

export function DashboardPage({ boardId, embedded = false, fromExplore = false }: { boardId?: string; embedded?: boolean; fromExplore?: boolean } = {}) {
  const route = useParams().id
  const location = useLocation()
  const { phone } = useShell()
  const id = workspaceRouteID(boardId ?? route ?? '')
  const params = new URLSearchParams(location.search)
  const kind = params.get(panelEditorKey)
  if (embedded && !phone && id && (kind === 'dataset' || kind === 'prometheus')) {
    const panelId = params.get(panelKey) || undefined
    const sectionId = params.get(sectionKey) || undefined
    params.delete(panelEditorKey)
    params.delete(panelKey)
    params.delete(sectionKey)
    const source = { id, panelId, sectionId, returnTo: `${location.pathname}${params.size ? `?${params}` : ''}` }
    return <Suspense fallback={<div className="panel-loading"><Spinner /></div>}>
      {kind === 'prometheus' ? <PrometheusEditor source={source} /> : <DatasetEditor source={source} />}
    </Suspense>
  }
  return <DashboardBoard id={id} embedded={embedded} fromExplore={fromExplore} />
}

function DashboardBoard({ id, embedded, fromExplore }: { id: string; embedded: boolean; fromExplore: boolean }) {
  const { t, locale, errorText, fieldText } = useI18n()
  const { push } = useToast()
  const { user } = useAuth()
  const { phone } = useShell()
  const space = useSpace()
  const location = useLocation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [urlParams, setParams] = useSearchParams()
  // Router navigation may commit after the local history edit. In that render
  // the new filter definitions must not read old values or overwrite an undo
  // with defaults before the URL has caught up.
  const [pendingAddress, setPendingAddress] = useState<{ key: string; query: URLSearchParams }>()
  const params = pendingAddress?.key === location.key ? pendingAddress.query : urlParams
  const replaceAddress = (query: URLSearchParams) => {
    setPendingAddress({ key: location.key, query })
    setParams(query, { replace: true, preventScrollReset: true })
  }
  const search = embedded ? '' : params.get('q') ?? ''
  const directoryPath = space.href('/dashboard')
  const directorySearch = search ? `?${new URLSearchParams({ q: search })}` : ''
  const directoryHref = `${directoryPath}${directorySearch}`
  const dashboardHref = (boardId: string) => `${space.href(`/dashboard/${encodeURIComponent(boardId)}`)}${directorySearch}`
  const setSearch = (value: string) => setParams((current) => {
    const next = new URLSearchParams(current)
    if (value) next.set('q', value)
    else next.delete('q')
    return next
  }, { replace: true, preventScrollReset: true, state: location.state })
  const sectionIdPrefix = useId()
  const dashboardFlow = useRef<HTMLDivElement>(null)

  const dashboardKey = ['dashboard', space.homeKey, id] as const
  const dashboardQuery = useQuery({
    queryKey: dashboardKey,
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
  const canAccessDraft = Boolean(dashboard) && dashboard?.canEdit !== false
  const canAccessVersions = dashboard?.canEdit === true
  const readOnly = phone || dashboard?.canEdit === false
  const canDelete = !readOnly && Boolean(user && dashboard && (dashboard.createdBy === user.id || space.group?.createdBy === user.id))
  const sharedQuery = useDashboardDraft(id, canAccessDraft && (!phone || embedded || dashboard?.published === false), embedded)
  const shared = canAccessDraft ? sharedQuery.data?.draft : undefined
  const sharedReady = !canAccessDraft || (phone && !embedded && dashboard?.published !== false) || sharedQuery.data !== undefined
  const unpublished = dashboard?.published === false
  const baseConflict = Boolean(shared && dashboard && shared.baseVersion !== dashboard.version)

  const history = useEditHistory<Draft | null>(null)
  const { value: draft, reset: setDraft } = history
  // The URL holds reader choices. Keep the affected entries with the open editor's
  // history only, outside the saved draft and its dirty-state comparison.
  const filterHistory = useRef(new WeakMap<Draft, URLSearchParams>())
  const [mode, setMode] = useState<BoardMode>('read')
  const requestedMode = params.get(modeKey)
  const editingLayout = !readOnly && mode === 'edit' && sharedReady
  const [arranging, setArranging] = useState(false)
  const [readingSections, setReadingSections] = useState<Record<string, boolean>>({})
  const [conflict, setConflict] = useState(false)
  /** Something in the draft is not on the dashboard yet. */
  const [dirty, setDirty] = useState(false)
  const previewRequested = !readOnly && mode === 'preview' && sharedReady
  const previewingDraft = previewRequested && Boolean(dirty || shared)
  const showDraft = canAccessDraft && (embedded || unpublished || editingLayout || previewingDraft)
  const visibleBoard = dashboard && !showDraft ? fromBoard(dashboard) : draft
  /** A version on the server that this page has not adopted: somebody else saved. */
  const [remote, setRemote] = useState(false)
  const [removed, setRemoved] = useState<Draft | null>(null)
  const [saving, setSaving] = useState(false)
  const [discardVersion, setDiscardVersion] = useState<number | null>(null)
  const [discardProblem, setDiscardProblem] = useState('')
  const [exporting, setExporting] = useState(false)
  const [exportProblem, setExportProblem] = useState('')
  const version = useRef(0)
  const draftVersion = useRef(0)
  const writing = useRef(false)
  const hydrated = useRef<string | null>(null)
  const identity = `${space.homeKey}:${id}`
  const currentIdentity = useRef(identity)
  currentIdentity.current = identity
  const [saveProblem, setSaveProblem] = useState('')
  const [settings, setSettings] = useState<Pick<Draft, 'description' | 'theme'>>()
  const [textEditing, setTextEditing] = useState<DashboardPanel | 'new' | null>(null)
  const [sectionEditing, setSectionEditing] = useState<DashboardSection | 'new' | null>(null)
  const [sectionDeleting, setSectionDeleting] = useState<DashboardSection | null>(null)
  const [jsonOpen, setJsonOpen] = useState(false)
  const [groupFilterEditing, setGroupFilterEditing] = useState(false)
  const editingSubform = Boolean(settings || textEditing || sectionEditing || sectionDeleting || jsonOpen || groupFilterEditing)
  const [deleting, setDeleting] = useState(false)
  const [historyOpen, setHistoryOpen] = useState(false)
  const [deleteProblem, setDeleteProblem] = useState('')
  const [reloadOpen, setReloadOpen] = useState(false)
  const [reloading, setReloading] = useState(false)
  const acceptedNavigation = useRef(false)
  const routeChanged = (next: typeof location) => next.pathname !== location.pathname ||
    embedded && new URLSearchParams(next.search).get('artifact') !== params.get('artifact')
  const blocker = useBlocker(({ nextLocation }) => !readOnly && dirty && !acceptedNavigation.current && routeChanged(nextLocation) &&
    !nextLocation.pathname.startsWith(`${space.href(`/dashboard/${id}/explore`)}`))
  useBeforeUnload((event) => {
    if (readOnly || !dirty) return
    event.preventDefault()
    event.returnValue = ''
  })

  const changeMode = (next: BoardMode, updated?: URLSearchParams) => {
    setMode(next)
    if (next !== 'edit') setArranging(false)
    const query = updated ?? new URLSearchParams(params)
    if (!embedded || requestedMode) {
      if (next === 'read') query.delete(modeKey)
      else query.set(modeKey, next)
    }
    if (query.toString() !== params.toString()) replaceAddress(query)
  }

  useEffect(() => {
    setDraft(null)
    setMode('read')
    setArranging(false)
    setReadingSections({})
    setDirty(false)
    setConflict(false)
    setRemote(false)
    setSettings(undefined)
    setTextEditing(null)
    setSectionEditing(null)
    setSectionDeleting(null)
    setJsonOpen(false)
    setGroupFilterEditing(false)
    setDiscardVersion(null)
    setDiscardProblem('')
    setHistoryOpen(false)
    setExportProblem('')
    setSaveProblem('')
    setDeleteProblem('')
    hydrated.current = null
    acceptedNavigation.current = false
  }, [identity, setDraft])

  // The local revision takes precedence over live updates until the author saves or reloads it.
  useEffect(() => {
    if (!dashboard) return
    if (!sharedReady) {
      if (!showDraft && hydrated.current !== identity) setDraft(fromBoard(dashboard))
      return
    }
    const incomingBase = shared?.baseVersion ?? dashboard.version
    const incomingVersion = shared?.version ?? 0
    const otherDashboard = hydrated.current !== identity
    if (otherDashboard) {
      hydrated.current = identity
      const planned = !readOnly ? dashboardDrafts.get(space.homeKey, dashboard.id) : null
      version.current = planned?.baseVersion ?? incomingBase
      draftVersion.current = planned?.draftVersion ?? (planned ? 0 : incomingVersion)
      setDraft(fromBoard(planned ?? shared ?? dashboard))
      setDirty(planned !== null)
      setMode(!readOnly && requestedMode === 'preview' ? 'preview'
        : !readOnly && (requestedMode === 'edit' || planned || unpublished && !embedded) ? 'edit' : 'read')
      setRemote(version.current !== incomingBase || draftVersion.current !== incomingVersion)
      return
    }
    if (version.current === incomingBase && draftVersion.current === incomingVersion) return
    if (dirty || editingSubform || writing.current) {
      if (dirty) setRemote(true)
      return
    }
    if (draftVersion.current && !shared) void queryClient.invalidateQueries({ queryKey: ['dashboard', space.homeKey, id] })
    version.current = incomingBase
    draftVersion.current = incomingVersion
    setDraft(fromBoard(shared ?? dashboard))
    setRemote(false)
  }, [dashboard, shared, sharedReady, identity, space.homeKey, id, dirty, editingSubform, queryClient, readOnly, showDraft, unpublished, embedded, requestedMode, setDraft])

  const write = async (next: Draft, publish = false) => {
    if (readOnly || writing.current || !sharedReady || baseConflict || !next.name.trim()) return
    press(publish ? 'dashboard.publish' : 'dashboard.save')
    const revision = dashboardDrafts.get(space.homeKey, id)?.revision ?? 0
    let currentVersion = draftVersion.current
    setSaveProblem('')
    writing.current = true
    setSaving(true)
    try {
      if (dirty) {
        const { draft: saved } = await api.saveDashboardDraft(id, {
          name: next.name.trim(), description: next.description, body: bodyOf(next),
          expectedDraftVersion: currentVersion, baseVersion: version.current,
        })
        saved.body = parseDashboardBody(saved.body)
        currentVersion = saved.version
        const clean = dashboardDrafts.saved(space.homeKey, id, revision, saved.baseVersion, saved.version)
        if (currentIdentity.current === identity) {
          version.current = saved.baseVersion
          draftVersion.current = saved.version
          if (clean) setDraft(fromBoard(saved))
          setDirty(!clean)
          setRemote(false)
          setConflict(false)
        }
        await queryClient.cancelQueries({ queryKey: dashboardDraftQueryKey(id) })
        queryClient.setQueryData(dashboardDraftQueryKey(id), { draft: saved })
        void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
      }
      if (publish && currentVersion > 0) {
        const result = await api.publishDashboardDraft(id, currentVersion)
        result.dashboard = parseDashboard(result.dashboard)
        const clean = dashboardDrafts.saved(space.homeKey, id, revision, result.dashboard.version, 0)
        if (currentIdentity.current === identity) {
          version.current = result.dashboard.version
          draftVersion.current = 0
          if (clean) {
            setDraft(fromBoard(result.dashboard))
            changeMode('read')
          }
          setDirty(!clean)
          setRemote(false)
          setConflict(false)
        }
        await Promise.all([queryClient.cancelQueries({ queryKey: dashboardDraftQueryKey(id) }), queryClient.cancelQueries({ queryKey: dashboardKey })])
        queryClient.setQueryData(dashboardKey, result)
        queryClient.setQueryData(dashboardDraftQueryKey(id), { draft: null })
        void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
      }
    } catch (error) {
      if (currentIdentity.current !== identity) return
      if (error instanceof ApiError && error.status === 409) setConflict(true)
      const fields = Object.entries(fieldText(error))
      const issue = error instanceof ApiError ? metricError(error, { t, locale }) : undefined
      if (issue && error instanceof ApiError) {
        const panel = next.panels.find((one) => one.id === error.details?.panelId)
        const title = panel && (pickText(panel.title, locale, panel.defaultLocale) || panel.id)
        setSaveProblem(title ? title + ' · ' + issue : issue)
        return
      }
      setSaveProblem(fields.length ? fields.map(([path, message]) => `${path} · ${message}`).join(' / ') : errorText(error))
    } finally {
      writing.current = false
      setSaving(false)
    }
  }

  // The board as one file. The page is read from what is on screen, so the export carries the
  // current draft even before it is saved.
  const exportBoard = async () => {
    const element = dashboardFlow.current
    if (!element || exporting) return
    press('dashboard.export')
    setExporting(true)
    setExportProblem('')
    try {
      const ready = await waitForBoard(element)
      if (ready === 'detached' || dashboardFlow.current !== element || currentIdentity.current !== identity) return
      if (ready !== 'ready') {
        setExportProblem(t(ready === 'timeout' ? 'dashboards.exportWaiting' : 'dashboards.exportPanelFailed'))
        return
      }
      const title = element.dataset.title?.trim() || 'dashboard'
      const board = await captureBoard(element, title)
      if (dashboardFlow.current !== element || currentIdentity.current !== identity) return
      if (!board) throw new Error('The board could not be drawn.')
      const base = title.replace(/[\\/:*?"<>|]+/g, '-')
      await savePng(board, `${base}.png`)
    } catch {
      if (currentIdentity.current === identity) setExportProblem(t('dashboards.exportFailed'))
    } finally {
      setExporting(false)
    }
  }

  const openSection = (section?: DashboardSection) => {
    setSectionPanelIds([])
    setSectionTitle(section?.title ?? '')
    const datasets = [...new Set(ungrouped.flatMap((one) => one.dataset && canJoinGroup(one, one.dataset) ? [one.dataset] : []))]
    setSectionDataset(section?.dataset ?? (datasets.length === 1 ? datasets[0] : ''))
    setSectionConditions(section?.definitionFilters?.map((one) => one.name) ?? [])
    setSectionEditing(section ?? 'new')
  }

  const saveSection = () => {
    if (!draft || sectionEditing === null) return
    const title = sectionTitle.trim()
    if (!title || !sectionDataset || groupNeeds.length) return
    const sections = draft.sections ?? []
    if (sectionEditing === 'new' && sections.length >= 20) return
    const definitionFilters = sectionConditions.length ? sectionConditions.map((name) => ({ name })) : undefined
    const group = sectionEditing === 'new'
      ? { id: `sec-${newID()}`, title, dataset: sectionDataset, definitionFilters, y: nextRow(panels) }
      : { ...sectionEditing, title, definitionFilters }
    const next = sectionEditing === 'new' ? [...sections, group] : sections.map((one) => one.id === group.id ? group : one)
    commit({ ...draft, sections: next, panels: addGroupMembers(draft.panels, group, sectionPanelIds) })
    setSectionEditing(null)
  }

  const toggleSection = (section: DashboardSection) => {
    if (!draft) return
    if (!editingLayout) {
      setReadingSections((current) => ({
        ...current,
        [section.id]: !(current[section.id] ?? section.collapsed),
      }))
      return
    }
    setReadingSections(({ [section.id]: _previous, ...rest }) => rest)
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
    const standalone = draft.panels.filter((panel) => !panel.section)
    const panels = draft.panels.map((panel) => {
      if (panel.section !== section.id) return panel
      const moved = { ...panel, ...panelPosition(standalone, panel.w, panel.h, draft.grid.columns),
        section: undefined, dataset: datasetOf(panel, [section]) || undefined }
      standalone.push(moved)
      return moved
    })
    commit({ ...draft, sections, panels })
  }

  const canMove = (panel: DashboardPanel, sectionId: string) => {
    if ((panel.section ?? '') === sectionId) return false
    if (!sectionId) return true
    if (panel.prometheus) return false
    const target = boardSections.find((one) => one.id === sectionId)
    return Boolean(target && (panel.viz.kind === 'text' ||
      (target.dataset === datasetOf(panel, boardSections) && !panel.timezone)))
  }

  const moveToSection = (panel: DashboardPanel, sectionId: string) => {
    if (!draft || !canMove(panel, sectionId)) return
    const dataset = datasetOf(panel, boardSections)
    const members = draft.panels.filter((one) => (one.section ?? '') === sectionId)
    const moved = { ...panel, ...panelPosition(members, panel.w, panel.h, draft.grid.columns),
      section: sectionId || undefined, dataset: sectionId ? undefined : dataset || undefined }
    const remaining = compactPanels(draft.panels, panel.section, { removed: panel.id })
    commit({ ...draft, panels: compactPanels([...remaining, moved], moved.section) })
  }

  const copyPanel = (panel: DashboardPanel) => {
    if (!draft || draft.panels.length >= PANEL_LIMIT) return
    press('panel.copy')
    const peers = draft.panels.filter((one) => one.section === panel.section)
    const suffix = t('dashboards.panelCopySuffix')
    const title = typeof panel.title === 'string' ? `${panel.title} ${suffix}` : panel.title &&
      Object.fromEntries(Object.entries(panel.title).map(([language, text]) => [language, `${text} ${suffix}`]))
    const duplicate = { ...structuredClone(panel), id: newID(), title }
    commit({ ...draft, panels: [...draft.panels, { ...duplicate, ...panelPosition(peers, panel.w, panel.h, draft.grid.columns) }] })
  }

  // An edit is an edit, not a request. The draft lives in this tab until somebody presses Save, so a
  // drag is one unsaved layout rather than twenty writes nobody asked for.
  const storeDraft = (next: Draft) => {
    dashboardDrafts.set(space.homeKey, id, { name: next.name, description: next.description,
      body: bodyOf(next), baseVersion: version.current, draftVersion: draftVersion.current })
    setDirty(true)
    setSaveProblem('')
  }
  const transitionFilters = (next: Draft, restoring: boolean) => {
    if (!draft) return
    const changes = filterChanges(draft.sections, next.sections)
    if (!changes.length) return
    const saved = filterHistory.current.get(draft) ?? new URLSearchParams()
    const target = restoring ? filterHistory.current.get(next) : undefined
    const query = new URLSearchParams(params)
    for (const { id, existed, reset } of changes) {
      for (const key of [filterKey(id), weekdayKey(id)]) {
        const current = params.getAll(key)
        saved.delete(key)
        if (existed) for (const value of current) saved.append(key, value)
        if (!reset && !restoring) continue
        const values = target?.getAll(key) ?? []
        if (current.length === values.length && current.every((value, i) => value === values[i])) continue
        query.delete(key)
        for (const value of values) query.append(key, value)
      }
    }
    filterHistory.current.set(draft, saved)
    if (query.toString() !== params.toString()) return query
  }
  const commit = (next: Draft, options?: { group?: string; editMode?: boolean }) => {
    if (readOnly) return
    if (next.panels.some((panel) => panel.y > 400)) {
      push('error', t('dashboards.placementOverflow'))
      return
    }
    const query = transitionFilters(next, false)
    if (options?.editMode) changeMode('edit', query)
    else if (query) replaceAddress(query)
    history.edit(next, options?.group)
    storeDraft(next)
  }
  const restoreEdit = (next: Draft) => {
    const query = transitionFilters(next, true)
    if (query) replaceAddress(query)
    // A panel applied in another editor is already an unsaved draft when this page opens.
    // Only the current server revision can be considered clean.
    const baseline = shared ?? dashboard
    if (!remote && !conflict && baseline && JSON.stringify(next) === JSON.stringify(fromBoard(baseline))) {
      dashboardDrafts.clear(space.homeKey, id)
      setDirty(false)
      setSaveProblem('')
    } else storeDraft(next)
  }

  useEffect(() => {
    if (!removed) return
    if (removed !== draft) { setRemoved(null); return }
    const timer = window.setTimeout(() => setRemoved(null), 8000)
    return () => window.clearTimeout(timer)
  }, [removed, draft])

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
        theme: body.theme ?? draft.theme,
      }, { editMode: true })
    } catch (error) {
      setJsonProblem(error instanceof Error ? error.message : String(error))
    }
  }

  const filters = useMemo(() => (visibleBoard?.sections ?? []).flatMap((section) => section.filters ?? []), [visibleBoard?.sections])
  const palette = visibleBoard?.theme?.palette ?? 'default'
  const panels = useMemo(() => visibleBoard?.panels ?? [], [visibleBoard?.panels])

  const weekStarts = useMemo(() => groupCalendars(visibleBoard?.sections ?? [], panels), [visibleBoard?.sections, panels])
  const boardSections = visibleBoard?.sections ?? []
  const ungrouped = panels.filter((panel) => !panel.section)
  const blocked = usePanelRequirements(space.homeKey, showDraft && !readOnly ? panels : [], boardSections)
  const renderBoardPanel = (panel: DashboardPanel, report: (chrome: ChartChrome | null) => void) => {
    if (panel.prometheus) return <PrometheusPanel panel={{ ...panel, prometheus: panel.prometheus }} group={space.homeKey} report={report} />
    const issue = blocked.find((one) => one.panel.id === panel.id)
    if (issue) return <p className="wb-chart-note wb-chart-bad wb-panel-required">{issue.message}</p>
    const section = boardSections.find((one) => one.id === panel.section)
    const dataset = datasetOf(panel, boardSections)
    return <ChartCard
      panel={asChartPanel(panel, dataset, section?.definitionFilters)}
      filters={groupConditions(section?.filters ?? [], values)}
      fixedFilters={panel.filters}
      onChrome={report}
      captionless={Boolean(pickText(panel.title, locale, panel.defaultLocale) || panel.question?.select.length)}
      showRowIndex={editingLayout || Boolean(panel.question?.order?.length && panel.question.limit)}
      bare
    />
  }

  const sectionBlocks = [
    ...(ungrouped.length > 0
      ? [{
          key: 'ungrouped',
          section: null as DashboardSection | null,
          panels: ungrouped,
          minY: firstRow(ungrouped),
        }]
      : []),
    ...boardSections.map((section) => {
      const panels = draftPanelsForSection(section.id)
      return {
        key: section.id,
        section,
        panels,
        minY: section.y ?? (panels.length > 0 ? firstRow(panels) : Number.POSITIVE_INFINITY),
      }
    }),
  ].sort((left, right) => left.minY - right.minY || (left.section ? (right.section ? 0 : -1) : right.section ? 1 : 0))

  function draftPanelsForSection(sectionId: string): DashboardPanel[] {
    return panels.filter((panel) => panel.section === sectionId)
  }

  const defaultsPrint = JSON.stringify(filters.map((one) => [one.id, one.kind, one.default, one.weekdays, weekStarts.get(one.id)]))
  // Resolve rolling windows once for the board and its URL. A rerender a second
  // later must not mark an untouched "last N hours" selection as changed.
  const calendar = useMemo(() => ({ identity, now: new Date() }), [identity])
  const [resets, setResets] = useState<Record<string, Date>>({})
  const defaults = useMemo(() => {
    const baseline = defaultsOf(filters, calendar.now, weekStarts)
    for (const filter of filters) {
      const reset = resets[calendar.identity + ':' + filter.id]
      if (reset) Object.assign(baseline, defaultsOf([filter], reset, weekStarts))
    }
    return baseline
  }, [filters, calendar, resets, weekStarts])
  const values = useMemo(() => ({ ...defaults, ...readFilters(params, filters) }), [params, filters, defaults])
  const hasBoard = Boolean(visibleBoard)
  const address = useRef({ params, filters, defaults })
  address.current = { params, filters, defaults }
  useEffect(() => {
    if (!hasBoard) return
    const next = addressWithDefaults(address.current.params, address.current.filters, address.current.defaults)
    if (next) setParams(next, { replace: true })
  }, [dashboard?.id, defaultsPrint, hasBoard, setParams, resets])

  const putValue = (id: string, value: string[]) => {
    const filter = filters.find((one) => one.id === id)
    if (!filter) return
    press('dashboard.filter.apply')
    const next = new URLSearchParams(params)
    next.delete(filterKey(id))
    next.delete(weekdayKey(id))
    for (const [key, entry] of writeFilters({ [id]: value }, [filter])) next.append(key, entry)
    setParams(next, { replace: true })
  }

  const clearFilterValues = (ids: string[]) => {
    if (ids.length === 0) return
    press('dashboard.filter.clear')
    const next = new URLSearchParams(params)
    for (const id of ids) {
      next.delete(filterKey(id))
      next.delete(weekdayKey(id))
    }
    if (next.toString() !== params.toString()) setParams(next, { replace: true })
  }

  const changeGroupFilters = (section: DashboardSection, next: DashboardFilter[]) => {
    if (!draft) return
    const count = section.filters?.length ?? 0
    if (next.length !== count) press(next.length > count ? 'dashboard.filter.add' : 'dashboard.filter.remove')
    commit({ ...draft, sections: boardSections.map((one) => one.id === section.id ? { ...one, filters: next } : one) })
  }

  const moveDashboard = async (dashboardId: string, folderId: string | null) => {
    if (phone) return
    await api.moveDashboard(dashboardId, folderId)
    void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
  }

  const createFolder = async (name: string, parentId: string | null) => {
    if (phone) return
    await api.createFolder({ name, parentId, groupId: space.homeKey || null })
    void queryClient.invalidateQueries({ queryKey: ['dashboard-folders'] })
  }

  const deleteFolder = async (folderId: string) => {
    if (phone) return
    await api.deleteFolder(folderId)
    void queryClient.invalidateQueries({ queryKey: ['dashboard-folders'] })
    // The dashboards inside did not move: the schema set their folder to null.
    void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
  }

  const createDashboard = async (folderId: string | null) => {
    if (phone) return
    press('dashboard.create')
    const created = await api.createDashboardDraft({
      name: t('dashboards.untitled'),
      folderId,
      groupId: space.homeKey || null,
      description: '',
      body: { grid: GRID, panels: [] },
    })
    queryClient.setQueryData(['dashboard', space.homeKey, created.dashboard.id], { dashboard: parseDashboard(created.dashboard) })
    queryClient.setQueryData(dashboardDraftQueryKey(created.dashboard.id), { draft: created.draft })
    void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
    navigate(dashboardHref(created.dashboard.id))
  }

  const leaveRemovedDashboard = () => {
    // The removal was confirmed, so leaving must bypass the unsaved edit guard.
    acceptedNavigation.current = true
    if (embedded) {
      setParams((current) => {
        const next = new URLSearchParams(current)
        for (const key of ['artifact', ...Object.values(dashboardEditorParams)]) next.delete(key)
        for (const key of [...next.keys()]) if (key.startsWith(filterKey(''))) next.delete(key)
        return next
      }, { replace: true })
    } else navigate(directoryHref, { replace: true })
  }

  const removeDashboard = async () => {
    if (!canDelete || deleting) return
    press('dashboard.delete')
    setDeleting(true)
    setDeleteProblem('')
    try {
      await api.deleteDashboard(id, dashboard?.version ?? version.current)
      dashboardDrafts.clear(space.homeKey, id)
      setDirty(false)
      setConfirming(false)
      void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
      hydrated.current = null
      setDraft(null)
      leaveRemovedDashboard()
    } catch (error) {
      setDeleteProblem(error instanceof Error ? error.message : String(error))
      if (error instanceof ApiError && error.status === 409) setConflict(true)
    } finally {
      setDeleting(false)
    }
  }

  const askToDiscardDraft = () => {
    setDiscardProblem('')
    setDiscardVersion(dirty ? 0 : shared?.version ?? null)
  }

  const discardLocal = discardVersion === 0
  const discardSharedChanged = discardVersion !== null && !discardLocal && discardVersion !== shared?.version

  const discardDraft = async () => {
    if (!dashboard || discardVersion === null || discardSharedChanged || readOnly || writing.current) return
    setDiscardProblem('')
    writing.current = true
    setSaving(true)
    try {
      if (discardVersion > 0) {
        await api.discardDashboardDraft(id, discardVersion)
        await queryClient.cancelQueries({ queryKey: dashboardDraftQueryKey(id) })
        queryClient.setQueryData(dashboardDraftQueryKey(id), { draft: null })
        void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
      }
      dashboardDrafts.discard(space.homeKey, id)
      if (currentIdentity.current !== identity) return
      const retainedDraft = discardLocal ? shared : null
      version.current = retainedDraft?.baseVersion ?? dashboard.version
      draftVersion.current = retainedDraft?.version ?? 0
      setDirty(false)
      setConflict(false)
      setRemote(false)
      setSaveProblem('')
      setDiscardVersion(null)
      if (unpublished && discardVersion > 0) {
        leaveRemovedDashboard()
        queryClient.removeQueries({ queryKey: dashboardKey, exact: true })
      } else {
        setDraft(fromBoard(retainedDraft ?? dashboard))
        changeMode(retainedDraft && mode !== 'read' ? mode : 'read')
        void queryClient.invalidateQueries({ queryKey: dashboardKey, exact: true })
        void queryClient.invalidateQueries({ queryKey: dashboardDraftQueryKey(id), exact: true })
      }
    } catch (error) {
      if (currentIdentity.current !== identity) return
      setDiscardProblem(errorText(error))
      if (error instanceof ApiError && error.status === 409) {
        setConflict(true)
        void sharedQuery.refetch()
      }
    } finally {
      writing.current = false
      setSaving(false)
    }
  }

  const reload = async () => {
    if (readOnly || reloading) return
    setReloading(true)
    try {
      const [fresh, persisted] = await Promise.all([
        dashboardQuery.refetch({ throwOnError: true }), sharedQuery.refetch({ throwOnError: true }),
      ])
      if (!fresh.data) return
      const saved = persisted.data?.draft
      version.current = saved?.baseVersion ?? fresh.data.dashboard.version
      draftVersion.current = saved?.version ?? 0
      dashboardDrafts.clear(space.homeKey, id)
      setDraft(fromBoard(saved ?? fresh.data.dashboard))
      setConflict(false)
      setDirty(false)
      setRemote(false)
      setSaveProblem('')
      setReloadOpen(false)
    } catch (error) {
      setSaveProblem(error instanceof Error ? error.message : String(error))
    } finally { setReloading(false) }
  }

  const restoreVersion = async (revision: number, expectedVersion: number) => {
    if (readOnly || !sharedReady || dirty || shared || writing.current || reloading) throw new Error(t('history.draftHint'))
    writing.current = true
    setSaving(true)
    try {
      const result = await api.restoreDashboardVersion(id, revision, expectedVersion)
      result.dashboard = parseDashboard(result.dashboard)
      await Promise.all([queryClient.cancelQueries({ queryKey: dashboardDraftQueryKey(id) }), queryClient.cancelQueries({ queryKey: dashboardKey })])
      const cached = queryClient.getQueryData<{ draft: DashboardDraft | null }>(dashboardDraftQueryKey(id))
      queryClient.setQueryData(dashboardKey, result)
      if (currentIdentity.current === identity) {
        version.current = cached?.draft?.baseVersion ?? result.dashboard.version
        draftVersion.current = cached?.draft?.version ?? 0
        dashboardDrafts.clear(space.homeKey, id)
        setDraft(fromBoard(cached?.draft ?? result.dashboard))
        setDirty(false)
        changeMode('read')
        setConflict(false)
        setRemote(false)
        setSaveProblem('')
        setReadingSections({})
        push('success', t('history.restored'))
      }
      void queryClient.invalidateQueries({ queryKey: dashboardDraftQueryKey(id) })
      void queryClient.invalidateQueries({ queryKey: ['dashboards'] })
    } finally {
      if (currentIdentity.current === identity) setSaving(false)
      writing.current = false
    }
  }

  const place = (moved: DashboardPanel) => {
    if (!draft) return
    const next = settle(draft.panels, moved, draft.grid.columns)
    if (next.every((panel, i) => {
      const before = draft.panels[i]
      return panel.x === before.x && panel.y === before.y && panel.w === before.w && panel.h === before.h
    })) return
    commit({ ...draft, panels: next })
  }

  const drop = (panel: DashboardPanel) => {
    if (!draft) return
    press('panel.remove')
    const next = { ...draft, panels: compactPanels(draft.panels, panel.section, { removed: panel.id }) }
    commit(next)
    setRemoved(next)
  }

  const undoDrop = () => {
    const previous = history.undo()
    if (previous) restoreEdit(previous)
  }

  const exploreHref = (kind: 'dataset' | 'prometheus', panelId?: string, section?: DashboardSection) => {
    const next = new URLSearchParams(params)
    if (embedded) {
      next.set(panelEditorKey, kind)
      if (panelId) next.set(panelKey, panelId)
      if (section) next.set(sectionKey, section.id)
      next.set(modeKey, 'edit')
      return `${location.pathname}?${next}`
    }
    next.delete('section')
    if (section) next.set('section', section.id)
    next.set(modeKey, 'edit')
    return space.href(`/dashboard/${id}/explore${kind === 'prometheus' ? '/prometheus' : ''}${panelId ? `/${panelId}` : ''}${next.size ? `?${next}` : ''}`)
  }
  const openAdd = () => navigate(exploreHref('dataset'))
  const openPrometheus = (panelId?: string) => navigate(exploreHref('prometheus', panelId))
  const openPanel = (panel: DashboardPanel) => {
    press('panel.edit')
    if (panel.prometheus) {
      openPrometheus(panel.id)
      return
    }
    if (panel.viz.kind === 'text') {
      openText(panel)
      return
    }
    navigate(exploreHref('dataset', panel.id))
  }

  const openText = (panel?: DashboardPanel) => {
    const next = panel ? {
      title: panel.title ?? '',
      text: panel.viz.text ?? '',
      fill: panel.viz.textStyle?.fill ?? '',
      color: panel.viz.textStyle?.color ?? '',
      size: panel.viz.textStyle?.size ?? 16,
      weight: panel.viz.textStyle?.weight ?? 'normal',
      align: panel.viz.textStyle?.align ?? 'left',
    } : { ...emptyTextPanel }
    textBaseline.current = next
    setTextForm(next)
    setTextSizeText(String(next.size))
    setTextEditing(panel ?? 'new')
  }

  const saveText = () => {
    if (!draft || textEditing === null) return
    press(textEditing === 'new' ? 'panel.create' : 'panel.update')
    const base =
      textEditing === 'new'
        ? { id: newID(), ...panelPosition(panels.filter((one) => !one.section), 6, 5, draft.grid.columns) }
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
      title: trimLocalizedValue(textForm.title),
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

  // A text panel is written in place: no dataset, no query, just the author's words and their look.
  const [textForm, setTextForm] = useState(emptyTextPanel)
  const textBaseline = useRef(emptyTextPanel)
  const [textSizeText, setTextSizeText] = useState('16')
  const [sectionTitle, setSectionTitle] = useState('')
  const [sectionDataset, setSectionDataset] = useState('')
  const [sectionPanelIds, setSectionPanelIds] = useState<string[]>([])
  const [sectionConditions, setSectionConditions] = useState<string[]>([])
  const datasetsQuery = useDashboardDatasets(space.homeKey, sectionEditing === 'new')
  const boundDataset = sectionEditing ? sectionDataset : ''
  const groupDatasetQuery = useQuery({
    queryKey: ['dataset-shape', space.homeKey, boundDataset, 'metadata'],
    queryFn: () => api.datasetShape(boundDataset, { group: space.homeKey, expressions: true }),
    enabled: Boolean(boundDataset),
    staleTime: 60_000,
  })
  const groupShape = groupDatasetQuery.data?.dataset
  const candidates = boundDataset ? ungrouped.filter((one) => canJoinGroup(one, boundDataset))
    .sort((a, b) => a.y - b.y || a.x - b.x) : []
  const definitions = groupShape?.dataDefinitions ?? []
  const conditionOptions = effectiveConditions(definitions.filter((one) => one.kind === 'filter'), sectionConditions.map((name) => ({ name })))
  const definitionLabel = (name: string) => {
    const item = definitions.find((one) => one.name === name)
    return item ? fieldDisplayName(item, groupShape?.defaultLocale ?? 'en', locale) : '@' + name
  }
  const groupNeeds = sectionEditing
    ? panels.filter((one) => one.question && (sectionPanelIds.includes(one.id) ||
      (sectionEditing !== 'new' && one.section === sectionEditing.id))).flatMap((one) =>
      metricRequirements(definitions, panelMetrics(one), [...sectionConditions, ...effectiveConditions(one.question?.definitionFilters)])) : []
  const addButton = useRef<HTMLButtonElement>(null)
  // The body as text, for editing somewhere else and pasting back. Held here rather than derived so
  // that a half-typed document survives re-renders.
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
  const [paneOpen, setPaneOpen] = usePaneOpen('dashboard')
  const createSlot = useHeadSlot()
  const query = useDirectoryQuery(search)
  const listQuery = useInfiniteQuery({
    queryKey: ['dashboards', space.homeKey, query],
    queryFn: ({ pageParam }) => api.listDashboards({ group: space.homeKey, q: query || undefined, page: pageParam, pageSize: PAGE_SIZE }),
    initialPageParam: 1,
    getNextPageParam: nextPage,
    staleTime: 30_000,
    enabled: !embedded,
  })
  const boards = useLoaded(listQuery.data)
  const foldersQuery = useQuery({
    queryKey: ['dashboard-folders', space.homeKey],
    queryFn: () => api.listFolders({ group: space.homeKey }),
    staleTime: 30_000,
    enabled: !embedded,
  })

  const panelNode = (
    <DashboardsPanel
      readOnly={phone}
      items={boards}
      search={search}
      onSearch={setSearch}
      query={query}
      folders={foldersQuery.data?.items ?? []}
      loading={listQuery.isPending || foldersQuery.isPending}
      error={listQuery.error ?? foldersQuery.error}
      onRetry={() => {
        if (listQuery.isFetchNextPageError) void listQuery.fetchNextPage()
        else if (listQuery.isError) void listQuery.refetch()
        if (foldersQuery.isError) void foldersQuery.refetch()
      }}
      createSlot={createSlot.node}
      fetching={listQuery.isFetchingNextPage}
      hasMore={Boolean(listQuery.hasNextPage) && !listQuery.isError}
      onLoadMore={() => void listQuery.fetchNextPage()}
      activeId={id === '' ? null : id}
      href={dashboardHref}
      onNew={createDashboard}
      onNewFolder={createFolder}
      onDeleteFolder={deleteFolder}
      onMove={moveDashboard}
    />
  )
  const listAction = !phone && !editingLayout ? <div ref={createSlot.ref} /> : null

  const index = id === ''
  const paneProps = {
    label: t('dashboards.title'),
    listHref: directoryPath,
    detailBack: phone && id ? { label: t('dashboards.back'), onClick: () => navigate(directoryHref) } : undefined,
    directoryIndex: true,
    open: paneOpen,
    onOpenChange: setPaneOpen,
    className: `wb-dashboard wb-dashboard-content${index ? ' wb-dashboard-index' : ''}`,
    panel: panelNode,
    listAction,
  }
  const boardPane = (head: ReactNode, action: ReactNode, children: ReactNode) => embedded ?
    <section className="wb-main wb-dashboard wb-dashboard-content wb-dashboard-artifact">
      <PageHead action={action}>{head}</PageHead>
      {children}
    </section> : <WorkPane {...paneProps} head={head} action={action}>{children}</WorkPane>

  if (index || !dashboard || !draft || !visibleBoard || unpublished && !shared) {
    return boardPane(<h1 className="wb-page-title">{t('dashboards.title')}</h1>, null,
      index ? null : dashboardQuery.isPending || (dashboard && !draft && !sharedQuery.isError) ||
        unpublished && sharedQuery.isPending ? <div className="panel-loading"><Spinner /></div> : <div className="content">
        <p className="field-error">{errorText(dashboardQuery.error ?? sharedQuery.error) || t('dashboards.notFound')}</p>
        <Button onClick={() => { void dashboardQuery.refetch(); if (canAccessDraft) void sharedQuery.refetch() }}>{t('common.retry')}</Button>
        {!embedded ? <Button variant="ghost" onClick={() => navigate(directoryHref)}>{t('dashboards.back')}</Button> : null}
      </div>)
  }

  const heading = (
    <div className="wb-dashboard-heading">
      {editingLayout ? <input
        className="wb-resource-title wb-dashboard-name"
        value={draft.name}
        aria-label={t('dashboards.name')}
        maxLength={120}
        onChange={(event) => commit({ ...draft, name: event.target.value }, { group: 'title' })}
      /> : <h1 className="wb-resource-title" title={visibleBoard.name}>{visibleBoard.name}</h1>}
    </div>
  )
  const writeDisabled = saving || !sharedReady || !draft.name.trim() || conflict || remote || baseConflict || blocked.length > 0
  const canDiscardDraft = !readOnly && sharedReady && Boolean(dirty || shared)
  const showWriteActions = canDiscardDraft && (editingLayout || previewingDraft || embedded || unpublished)
  const copyLink = async () => {
    const url = new URL(window.location.href)
    if (fromExplore) {
      url.pathname = space.href(`/dashboard/${encodeURIComponent(id)}`)
      url.searchParams.delete('section')
    }
    url.searchParams.delete(modeKey)
    url.searchParams.delete('q')
    const copied = await copyText(url.href)
    push(copied ? 'success' : 'error', t(copied ? 'workbench.copied' : 'workbench.copyLinkFailed'))
  }
  const actions = (
    <div className="wb-dashboard-actions">
      {!readOnly && !editingLayout && !previewingDraft ? <Button size="sm" variant="ghost" disabled={!sharedReady}
        iconLabel={t(dirty || shared ? 'dashboards.resumeDraft' : 'common.edit')}
        icon={<PencilIcon size={16} />} onClick={() => changeMode('edit')} /> : null}
      <Button size="sm" variant="ghost" loading={exporting}
        iconLabel={t(exporting ? 'dashboards.exporting' : 'dashboards.exportImage')}
        icon={<DownloadIcon size={16} />} onClick={() => void exportBoard()} />
      {readOnly && canAccessVersions ? <Button size="sm" variant="ghost" iconLabel={t('history.title')} icon={<ClockIcon size={16} />}
        onClick={() => setHistoryOpen(true)} /> : null}
      {readOnly || !editingLayout && !previewingDraft && !unpublished ?
        <Button size="sm" variant="ghost" iconLabel={t('workbench.copyLink')} icon={<ShareIcon size={16} />} onClick={copyLink} /> : null}
      {!readOnly ? <Menu
        label={t('dashboards.more')}
        panelWidth={190}
        trigger={<Button size="sm" variant="ghost" iconLabel={t('dashboards.more')} icon={<MoreIcon size={16} />} />}
        items={[
          { label: t('dashboards.menuSettings'), onSelect: () => setSettings({ description: draft.description, theme: draft.theme }) },
          ...(canAccessVersions ? [{ label: t('history.title'), onSelect: () => setHistoryOpen(true) }] : []),
          { label: t('dashboards.menuJson'), onSelect: () => setJsonOpen(true) },
          ...(canDiscardDraft ? [{ label: t(dirty ? 'dashboards.revertLocal' : 'dashboards.discardSharedDraft'),
            disabled: saving, tone: 'danger' as const, onSelect: askToDiscardDraft }] : []),
          ...(canDelete ? [{ label: t('dashboards.menuDelete'), tone: 'danger' as const, onSelect: () => setConfirming(true) }] : []),
        ]}
      /> : null}
      {!phone && !embedded ? <Button size="sm" variant="ghost" iconLabel={t('dashboards.back')}
        icon={<CloseIcon size={16} />} onClick={() => navigate(directoryHref)} /> : null}
    </div>
  )

  const editToolbar = editingLayout || previewingDraft || canDiscardDraft ? <div className="wb-dashboard-edit-toolbar" role="group" aria-label={t('dashboards.editorActions')}>
    <div className="wb-dashboard-edit-tools">
      {editingLayout ? <Menu label={t('dashboards.addToBoard')}
        trigger={<Button ref={addButton} size="sm" variant="ghost" iconLabel={t('dashboards.addToBoard')} icon={<PlusIcon size={16} />} />}
        items={[
          { label: t('dashboards.addDataPanel'), disabled: panels.length >= PANEL_LIMIT, onSelect: openAdd },
          { label: t('prometheus.addPanel'), disabled: panels.length >= PANEL_LIMIT, onSelect: () => openPrometheus() },
          { label: t('dashboards.addTextPanel'), disabled: panels.length >= PANEL_LIMIT, onSelect: () => openText() },
          { label: t('dashboards.newSection'), disabled: boardSections.length >= 20, onSelect: () => openSection() },
        ]} /> : null}
      {editingLayout ? <EditHistoryButtons history={history} root={dashboardFlow} onRestore={restoreEdit}
        disabled={saving || reloading || editingSubform || historyOpen} /> : null}
      {editingLayout && panels.length ? <Button size="sm" className="wb-dashboard-arrange" variant="ghost"
        iconLabel={t(arranging ? 'dashboards.fitCanvas' : 'dashboards.arrangeLayout')}
        icon={arranging ? <MinimizeIcon /> : <DashboardIcon />} aria-pressed={arranging} onClick={() => setArranging(!arranging)} /> : null}
      {previewingDraft ? <>
        <Button size="sm" variant="ghost" iconLabel={t('dashboards.continueEditing')} icon={<PencilIcon />} onClick={() => changeMode('edit')} />
        {!unpublished && !embedded ? <Button size="sm" variant="ghost" iconLabel={t('dashboards.viewPublished')}
          icon={<GlobeIcon />} onClick={() => changeMode('read')} /> : null}
      </> : null}
      {blocked.length ? <span className="wb-dashboard-required" role="alert">
        <Button size="sm" variant="ghost" icon={<AlertIcon size={15} />}
          title={blocked.map(({ title }) => title).join(', ')}
          aria-label={t('dashboards.reviewConditions', { name: blocked[0].title })}
          onClick={() => openPanel(blocked[0].panel)}>
          {t('dashboards.blockedConditions', { count: blocked.length })}
        </Button>
      </span> : <span className="wb-dashboard-draft-label" role="status">
        {t(previewingDraft ? dirty ? 'dashboards.previewingUnsavedDraft' : 'dashboards.previewingDraft' : dirty ? 'dashboards.unsaved' : shared
          ? showDraft ? 'dashboards.boardDraftStatus' : 'dashboards.hasDraft' : 'dashboards.editingBoard')}
      </span>}
    </div>
    <div className="wb-dashboard-save">
      {editingLayout ? <Button size="sm" variant="ghost" icon={dirty || shared || unpublished ? <EyeIcon /> : <CheckIcon />}
        iconLabel={t(dirty || shared || unpublished ? 'dashboards.previewDraft' : 'dashboards.done')}
        onClick={() => changeMode(dirty || shared || unpublished ? 'preview' : 'read')} /> : null}
      {showWriteActions && dirty ? <Button size="sm" variant="ghost" icon={<SaveIcon />} iconLabel={t('dashboards.saveDraft')}
        disabled={writeDisabled} onClick={() => void write(draft)} /> : null}
      {showWriteActions ? <Button size="sm" variant="primary" disabled={writeDisabled} onClick={() => void write(draft, true)}>{t('dashboards.publish')}</Button> : null}
    </div>
  </div> : null

  const editParams = new URLSearchParams(directorySearch)
  editParams.set(modeKey, 'edit')
  const desktopEditHref = `${space.href(`/dashboard/${encodeURIComponent(id)}`)}?${editParams}`
  return boardPane(heading, actions, <div className="wb-content-frame wb-dashboard-workspace">
    {phone && canAccessDraft && (unpublished || fromExplore || requestedMode === 'edit' || requestedMode === 'preview') ? <MobileEditNotice
      href={unpublished && !fromExplore ? desktopEditHref : undefined}
      description={unpublished ? t('dashboards.unpublishedMobileEdit') : undefined} /> : null}
    {editToolbar}
    {exportProblem ? <div className="wb-dashboard-inline-status" role="alert">{exportProblem}</div> : null}
    {previewRequested && !previewingDraft ? <div className="wb-dashboard-inline-status" role="status">
      {t('dashboards.previewUnavailable')}
    </div> : null}
      {historyOpen && canAccessVersions ? <VersionHistory<DashboardVersionSummary, DashboardVersion> key={id}
        kind="dashboard" id={id} currentVersion={dashboard.version}
        canRestore={!readOnly && sharedReady && !saving && !reloading} blockedByDraft={Boolean(dirty || shared || conflict || remote)}
        titleOf={(item) => item.name} listVersions={(before) => api.dashboardVersions(id, before)}
        getVersion={(revision) => api.dashboardVersion(id, revision)} onClose={() => setHistoryOpen(false)}
        onRefresh={() => Promise.all([dashboardQuery.refetch(), sharedQuery.refetch()])} onRestore={restoreVersion}
        sourceLabel="history.configuration" source={(item) => JSON.stringify({ name: item.name, description: item.description, body: item.body }, null, 2)}
        renderPreview={(item) => <DashboardVersionPreview version={item} />}
      /> : null}
      <div className="wb-dashboard-flow" ref={dashboardFlow} data-title={visibleBoard?.name} data-editing={editingLayout || undefined}
        data-arranging={editingLayout && arranging || undefined} data-reading-phone={readOnly || undefined}>
      {!readOnly && (conflict || saving) ? <div className="wb-dashboard-inline-status" role="status">
        {conflict ? <button type="button" className="wb-dashboard-reload" onClick={() => { if (dirty) setReloadOpen(true); else void reload() }}>{t('dashboards.conflict')}</button> : t('dashboards.saving')}
      </div> : null}
      {!readOnly && remote ? <div className="wb-dashboard-inline-status" role="status">
        <span>{t('dashboards.remoteTitle')} · {t(dirty ? 'dashboards.remoteWithEdits' : 'dashboards.remoteClean')}</span>
        <Button size="sm" onClick={() => { if (dirty) setReloadOpen(true); else void reload() }}>{t('dashboards.refresh')}</Button>
      </div> : null}
      {!readOnly && showDraft && baseConflict && shared ? <div className="wb-dashboard-inline-status" role="status">
        <span>{t('dashboards.draftOutdated')}</span>
      </div> : null}
      {!readOnly && !sharedReady && sharedQuery.isError ? <div className="wb-dashboard-inline-status" role="alert">
        <span>{errorText(sharedQuery.error)}</span>
        <Button size="sm" onClick={() => void sharedQuery.refetch()}>{t('common.retry')}</Button>
      </div> : null}
      {!readOnly && !blocked.length && saveProblem ? <p className="field-error" role="alert">{saveProblem}</p> : null}
      {visibleBoard.description ? <p className="wb-dashboard-description">{visibleBoard.description}</p> : null}
      {sectionBlocks.length === 0 ? <section className="wb-dashboard-empty-state">
        <h2>{t('dashboards.emptySection')}</h2>
        {editingLayout ? <p>{t('dashboards.emptyBoardHint')}</p> : null}
        {!readOnly && !previewingDraft && sharedReady ? <Button size="sm" icon={<PlusIcon size={15} />} onClick={openAdd}>
          {t('dashboards.addFirstPanel')}
        </Button> : null}
      </section> : (
        // The board's palette is set on the board, so every chart on it reads the same colours and
        // nothing outside it changes.
        <div className="wb-dashboard-board" data-palette={palette}>
          <BoardPalette.Provider value={palette}>
            {sectionBlocks.map((block) => {
              const section = block.section
              if (!section) return (
                <DashboardGrid
                  key={block.key}
                  panels={block.panels}
                  grid={visibleBoard.grid}
                  editable={editingLayout}
                  yOffset={block.minY}
                  sections={boardSections}
                  onPlace={place}
                  onOpen={openPanel}
                  onRemove={drop}
                  onDuplicate={panels.length < PANEL_LIMIT ? copyPanel : undefined}
                  onMoveToSection={moveToSection}
                  canMoveToSection={canMove}
                  renderPanel={renderBoardPanel}
                />
              )

              const collapsed = (editingLayout ? section.collapsed : readingSections[section.id] ?? section.collapsed) ?? false
              const contentId = `${sectionIdPrefix}-${section.id}`
              return (
                <section
                  key={block.key}
                  className="wb-dashboard-section"
                  data-collapsed={collapsed || undefined}
                >
                  <GroupFilters section={section} panels={block.panels} weekStarts={weekStarts} home={space.homeKey} editing={editingLayout} collapsed={collapsed}
                    onReset={() => {
                      const ids = (section.filters ?? []).map((filter) => filter.id)
                      const now = new Date()
                      setResets((previous) => ({ ...previous, ...Object.fromEntries(ids.map((id) => [identity + ':' + id, now])) }))
                      clearFilterValues(ids)
                    }}
                    defaults={defaults} values={values} onValue={putValue} onChange={(next) => changeGroupFilters(section, next)}
                    onEditingChange={setGroupFilterEditing}>
                    {({ addFilter, filterBar }) => <>
                      <header className="wb-dashboard-section-head">
                        <div className="wb-dashboard-section-heading">
                          <button
                            type="button"
                            className="wb-dashboard-section-toggle"
                            aria-expanded={!collapsed}
                            aria-controls={contentId}
                            title={section.title}
                            onClick={() => toggleSection(section)}
                          >
                            <ChevronDownIcon size={14} />
                            <span className="wb-dashboard-section-title">{section.title}</span>
                          </button>
                          {editingLayout ? <div className="wb-dashboard-section-actions">
                            {addFilter}
                            {!collapsed ? <Button size="sm" variant="ghost" disabled={panels.length >= PANEL_LIMIT}
                              iconLabel={t('dashboards.addDataPanel')} icon={<PlusIcon size={16} />}
                              onClick={() => navigate(exploreHref('dataset', undefined, section))} /> : null}
                            <Button size="sm" variant="ghost" iconLabel={t('dashboards.sectionSettings')}
                              icon={<SettingsIcon size={16} />} onClick={() => openSection(section)} />
                            <Button size="sm" variant="ghost" iconLabel={t('dashboards.deleteSection')}
                              icon={<TrashIcon size={16} />} onClick={() => setSectionDeleting(section)} />
                          </div> : null}
                        </div>
                        {collapsed ? null : filterBar}
                      </header>
                      <div id={contentId} hidden={collapsed}>
                        {!collapsed ? <>
                          {block.panels.length ? <DashboardGrid
                            panels={block.panels}
                            grid={visibleBoard.grid}
                            editable={editingLayout}
                            yOffset={firstRow(block.panels)}
                            sections={boardSections}
                            onPlace={place}
                            onOpen={openPanel}
                            onRemove={drop}
                            onDuplicate={panels.length < PANEL_LIMIT ? copyPanel : undefined}
                            onMoveToSection={moveToSection}
                            canMoveToSection={canMove}
                            renderPanel={renderBoardPanel}
                          /> : <p className="wb-dashboard-section-empty">{t('dashboards.emptySection')}</p>}
                        </> : null}
                      </div>
                    </>}
                  </GroupFilters>
                </section>
              )
            })}
          </BoardPalette.Provider>
        </div>
      )}


      {editingLayout && removed === draft && history.canUndo ? (
        <div className="wb-dashboard-undo" role="status">
          <span>{t('dashboards.panelRemoved')}</span>
          <Button size="sm" variant="ghost" onClick={undoDrop}>
            {t('dashboards.restorePanel')}
          </Button>
        </div>
      ) : null}

      </div>

      {!readOnly ? <>
      <Modal open={discardVersion !== null} busy={saving} onClose={() => { if (!saving) setDiscardVersion(null) }}
        title={t(discardLocal ? 'dashboards.revertLocalTitle' : 'dashboards.discardSharedDraftTitle')}
        description={t(discardLocal ? shared ? 'dashboards.revertToSharedHint' : 'dashboards.revertToPublishedHint'
          : unpublished ? 'dashboards.discardFirstDraftHint' : 'dashboards.discardSharedDraftHint')} size="sm"
        footer={<><Button disabled={saving} onClick={() => setDiscardVersion(null)}>{t('common.cancel')}</Button>
          <Button variant="danger" loading={saving}
            disabled={discardSharedChanged} onClick={() => void discardDraft()}>{t(discardLocal ? 'dashboards.revertLocal' : 'dashboards.discardSharedDraft')}</Button></>}>
        {discardProblem ? <p className="field-error" role="alert">{discardProblem}</p> : null}
        {discardSharedChanged ? <p role="status">{t('dashboards.discardDraftChanged')}</p> : null}
      </Modal>
      <Modal open={reloadOpen} busy={reloading} onClose={() => { if (!reloading) setReloadOpen(false) }} title={t('dashboards.discardConfirm')} size="sm"
        footer={<><Button disabled={reloading} onClick={() => setReloadOpen(false)}>{t('dashboards.keepEditing')}</Button><Button variant="danger" loading={reloading} onClick={() => void reload()}>{t('common.retry')}</Button></>}>
        <p>{draft?.name}</p>{saveProblem ? <p className="field-error" role="alert">{saveProblem}</p> : null}
      </Modal>
      <Modal open={blocker.state === 'blocked'} size="sm" onClose={() => blocker.state === 'blocked' && blocker.reset()}
        title={t('dashboards.unsavedTitle')} description={t('dashboards.unsavedHint')}
        footer={<>
          <Button onClick={() => blocker.state === 'blocked' && blocker.reset()}>{t('dashboards.keepEditing')}</Button>
          <Button variant="primary" onClick={() => blocker.state === 'blocked' && blocker.proceed()}>{t('dashboards.leaveDraft')}</Button>
        </>} />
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
                if (sectionDeleting) {
                  deleteSection(sectionDeleting)
                  requestAnimationFrame(() => addButton.current?.focus({ preventScroll: true }))
                }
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
        title={t(sectionEditing === 'new' ? 'dashboards.newSection' : 'dashboards.sectionSettings')}
        size="md"
        footer={
          <>
            <Button onClick={() => setSectionEditing(null)}>{t('common.cancel')}</Button>
            <Button variant="primary" type="submit" form="dashboard-section-form" disabled={!sectionTitle.trim() || !sectionDataset || Boolean(groupNeeds.length)}>{t('common.save')}</Button>
          </>
        }
      >
        <form className="dialog-stack" id="dashboard-section-form" onSubmit={(event) => { event.preventDefault(); saveSection() }}>
          <Field label={t('dashboards.sectionName')}>
            <Input value={sectionTitle} maxLength={120} data-autofocus onChange={(event) => setSectionTitle(event.target.value)} />
          </Field>
          {sectionEditing === 'new' ? <Field label={t('dashboards.dataset')}>
            {datasetsQuery.isPending ? <Spinner /> : datasetsQuery.isError ? <>
              <p className="field-error" role="alert">{datasetsQuery.error.message}</p>
              <Button size="sm" onClick={() => void datasetsQuery.refetch()}>{t('common.retry')}</Button>
            </> : <Combobox className="wb-dataset-picker" aria-label={t('dashboards.dataset')} value={sectionDataset} onChange={(value) => { setSectionDataset(value); setSectionConditions([]); setSectionPanelIds([]) }}
              placeholder={t('dashboards.dataset')} options={(datasetsQuery.data ?? []).map((one) => ({
                value: one.slug, label: one.name, keywords: one.slug,
              }))} />}
          </Field> : boundDataset ? <dl className="field wb-dashboard-group-dataset">
            <dt className="field-label">{t('dashboards.dataset')}</dt>
            <dd aria-live="polite" aria-busy={groupDatasetQuery.isPending || undefined}>
              {groupDatasetQuery.data?.dataset.name || (groupDatasetQuery.isPending ? <Spinner /> : t('datasets.detailLoadError'))}
            </dd>
          </dl> : null}
          {candidates.length > 0 ? <div className="field" role="group" aria-label={t('dashboards.addGroupMembers')}>
            <span className="field-label">{t('dashboards.addGroupMembers')}</span>
            <div className="wb-group-choice-list">
              {candidates.map((panel) => {
                const labels = fieldLabelsOf(groupShape, panel.question, { semantic: true })
                const title = pickText(panel.title, locale, panel.defaultLocale) ||
                  structuredChartTitle(panel, labels, locale, groupShape?.defaultLocale) || panel.id
                return <label key={panel.id}>
                  <input type="checkbox" checked={sectionPanelIds.includes(panel.id)}
                    onChange={(event) => setSectionPanelIds(event.target.checked
                      ? [...sectionPanelIds, panel.id] : sectionPanelIds.filter((one) => one !== panel.id))} />
                  <span>{title}</span>
                </label>
              })}
            </div>
          </div> : null}
          {boundDataset && groupDatasetQuery.isError ? <div className="field-error" role="alert">
            {errorText(groupDatasetQuery.error)}
            <Button size="sm" onClick={() => void groupDatasetQuery.refetch()}>{t('common.retry')}</Button>
          </div> : null}
          {boundDataset && conditionOptions.length ? <div className="field" role="group" aria-label={t('dashboards.groupConditions')}>
            <span className="field-label">{t('dashboards.groupConditions')}</span>
            <div className="wb-group-choice-list">
              {conditionOptions.map((name) => <label key={name}>
                <input type="checkbox" checked={sectionConditions.includes(name)}
                  onChange={(event) => setSectionConditions(event.target.checked
                    ? [...sectionConditions, name] : sectionConditions.filter((one) => one !== name))} />
                <span title={definitions.find((one) => one.name === name)?.description}>{definitionLabel(name)}</span>
              </label>)}
            </div>
            <span className="field-hint">{t('dashboards.groupConditionsHint')}</span>
            {[...new Set(groupNeeds.map(({ metric, missing, mode }) => t('datasets.chartRequirement', {
              metric: definitionLabel(metric.name), conditions: missing.map(definitionLabel).join(t(mode === 'any' ? 'datasets.conditionsOr' : 'datasets.conditionsAnd')),
            })))].map((message) => <span className="field-error" key={message} role="status">{message}</span>)}
          </div> : null}
        </form>
      </Modal>
      {textEditing !== null ? <ConfigurationDrawer size="lg" title={t('dashboards.textPanel')} onClose={() => setTextEditing(null)}
        dirty={JSON.stringify(textBaseline.current) !== JSON.stringify(textForm) || textSizeText !== String(textBaseline.current.size)}
        onSave={saveText} saveLabel={t('common.save')}>
          <LocalizedTextField key={textEditing === 'new' ? 'new' : textEditing?.id ?? 'closed'}
            label={t('dashboards.panelTitle')} value={textForm.title} maxLength={120} hint={t('contentLanguage.titleHint')}
            placeholder={(language) => pickText(textForm.title, language, textEditing && textEditing !== 'new' ? textEditing.defaultLocale : undefined) ?? ''}
            onChange={(title) => setTextForm((current) => ({ ...current, title }))} />
          <Field label={t('dashboards.textContent')} htmlFor="dashboard-text-content">
            <Textarea id="dashboard-text-content" data-autofocus
              className="wb-text-area"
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
      </ConfigurationDrawer> : null}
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

      {settings ? <ConfigurationDrawer size="lg" title={t('dashboards.settings')}
        onClose={() => setSettings(undefined)} saveLabel={t('dashboards.apply')}
        dirty={settings.description !== draft.description || (settings.theme?.palette ?? 'default') !== (draft.theme?.palette ?? 'default')}
        onSave={() => {
          if (settings.description !== draft.description || (settings.theme?.palette ?? 'default') !== (draft.theme?.palette ?? 'default')) {
            commit({ ...draft, ...settings }, { editMode: true })
          }
          setSettings(undefined)
        }}>
        <Field label={t('dashboards.description')}>
          <Input data-autofocus value={settings.description} maxLength={500}
            onChange={(event) => setSettings({ ...settings, description: event.target.value })} />
        </Field>
        <Field label={t('dashboards.palette')}>
          <div className="wb-palettes" role="radiogroup" aria-label={t('dashboards.palette')}>
            {PALETTES.map((one) => (
              <button key={one.value} type="button" role="radio" className="wb-palette" data-palette={one.value}
                aria-checked={(settings.theme?.palette ?? 'default') === one.value}
                data-on={(settings.theme?.palette ?? 'default') === one.value ? '' : undefined}
                onClick={() => setSettings({ ...settings, theme: one.value === 'default' ? undefined : { palette: one.value } })}>
                <span className="wb-palette-swatches" aria-hidden="true">
                  {[1, 2, 3, 4].map((at) => <i key={at} style={{ background: `rgb(var(--chart-series-${at}))` }} />)}
                </span>
                {t(one.key)}
              </button>
            ))}
          </div>
        </Field>
      </ConfigurationDrawer> : null}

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
            <CodeField language="json" label={t('dashboards.jsonTitle')} height="min(30rem, 58vh)"
              invalid={Boolean(jsonProblem)} descriptionId={jsonProblem ? 'dashboard-json-problem' : undefined}
              value={json}
              onChange={(next) => {
                setJson(next)
                setJsonProblem('')
              }}
            />
            {jsonProblem ? <p className="wb-json-problem" id="dashboard-json-problem" role="alert">{jsonProblem}</p> : null}
          </div>
        </div>
      </Modal>
      </> : null}
    </div>,
  )
}
