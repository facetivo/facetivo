import { newID } from '@console/lib/id'
import { useEffect, useRef, useState } from 'react'
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import type { SetURLSearchParams } from 'react-router-dom'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { collectPages } from '@console/lib/pages'
import type { ArtifactTab } from '../../../components/artifacts/ArtifactsPanel'
import { dashboardEditorParams, filterKey } from '../../dashboards/model/dashboard'
import { dashboardDraftOptions } from '../../dashboards/model/useDashboardDraft'
import { artifactAddress, artifactAt, sameArtifact, type ArtifactReference } from './artifactReference'

interface OpenTab { id: string; artifact: ArtifactReference | null }
export const MIN_ARTIFACT_WIDTH = 400
export const MIN_CHAT_WIDTH = 360
const RESIZE_WIDTH = 6
const KEY = (scope: string) => `facetivo.artifact:${scope}`
export const artifactDashboardKey = (scope: string, id: string) => ['dashboard', 'artifact', scope, id] as const
const dashboardFilterPrefix = filterKey('')
interface Workspace { scope: string; tabs: OpenTab[]; active: string | null; open: boolean }
interface ArtifactTransition {
  scope: string
  address: string | null
  update: (workspace: Workspace) => Workspace
  collapse?: boolean
}

function readWorkspace(scope: string): Workspace {
  try {
    const saved = JSON.parse(localStorage.getItem(KEY(scope)) || 'null')
    const value: unknown = Array.isArray(saved) ? saved : saved?.tabs
    const tabs = Array.isArray(value) ? value.flatMap<OpenTab>((tab) => {
      if (!tab || typeof tab.id !== 'string') return []
      const stored = tab.artifact
      if (stored === null || tab.docId === null) return [{ id: tab.id, artifact: null }]
      const address = typeof stored === 'object' && typeof stored.id === 'string' && ['document', 'dashboard'].includes(stored.kind)
        ? artifactAddress(stored) : typeof tab.docId === 'string' ? tab.docId : null
      const artifact = artifactAt(address)
      return artifact ? [{ id: tab.id, artifact }] : []
    }) : []
    return { scope, tabs, active: tabs.find((tab) => tab.id === saved?.active)?.id ?? tabs[0]?.id ?? null,
      open: typeof saved?.open === 'boolean' ? saved.open : tabs.length > 0 }
  } catch { return { scope, tabs: [], active: null, open: false } }
}

export function artifactBudget(shellWidth: number, railWidth: number, historyWidth: number) {
  const available = Math.max(0, shellWidth - railWidth)
  const narrow = available < MIN_CHAT_WIDTH + MIN_ARTIFACT_WIDTH + RESIZE_WIDTH
  const hideHistory = historyWidth > 0 && available - historyWidth < MIN_CHAT_WIDTH + MIN_ARTIFACT_WIDTH + RESIZE_WIDTH
  const limit = Math.max(MIN_ARTIFACT_WIDTH, available - (hideHistory ? 0 : historyWidth) - MIN_CHAT_WIDTH - RESIZE_WIDTH)
  return { narrow, hideHistory, limit }
}

export function useArtifactWorkspace({ scope, homeKey, route, setNarrow, setSearch,
  shellWidth, railWidth, historyWidth = 0, collapse }: {
  scope: string; homeKey: string; route: string | null
  setNarrow: (narrow: boolean) => void; setSearch: SetURLSearchParams
  shellWidth: number; railWidth: number; historyWidth?: number; collapse: () => void
}) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const [workspace, setWorkspace] = useState(() => readWorkspace(scope))
  const current = workspace.scope === scope ? workspace : readWorkspace(scope)
  if (workspace.scope !== scope) setWorkspace(current)
  const { tabs, active: activeTab, open } = current
  const [width, setWidth] = useState(480)
  const browse = (open || route !== null) && !artifactAt(route)
  const dragEnd = useRef<(() => void) | null>(null)
  const pending = useRef<ArtifactTransition | null>(null)
  const dashboardFilters = useRef(new Map<string, [string, string][]>())
  const collapseRef = useRef(collapse)
  collapseRef.current = collapse
  const previousRoute = useRef<string | null>(null)
  const previousScope = useRef(scope)
  if (previousScope.current !== scope) {
    previousScope.current = scope
    previousRoute.current = null
    pending.current = null
    dashboardFilters.current.clear()
  }
  const budget = artifactBudget(shellWidth, railWidth, historyWidth)
  const documents = useQuery({
    queryKey: ['documents', 'artifact-picker', homeKey, scope],
    queryFn: () => collectPages((page, pageSize) => api.listDocuments({ group: homeKey, pageSize, page })),
    enabled: browse,
  })
  const dashboards = useQuery({
    queryKey: ['dashboards', 'artifact-picker', homeKey, scope],
    queryFn: () => collectPages((page, pageSize) => api.listDashboards({ group: homeKey, pageSize, page })),
    enabled: browse,
  })
  const docIds = tabs.flatMap(({ artifact }) => artifact?.kind === 'document' ? [artifact.id] : [])
  const boardIds = tabs.flatMap(({ artifact }) => artifact?.kind === 'dashboard' ? [artifact.id] : [])
  const docDetails = useQueries({ queries: docIds.map((id) => ({
    queryKey: ['document', id, scope], queryFn: () => api.getDocument(id),
    enabled: open || route !== null,
  })) })
  const boardDetails = useQueries({ queries: boardIds.map((id) => ({
    queryKey: artifactDashboardKey(scope, id), queryFn: () => api.dashboard(id),
    enabled: open || route !== null,
  })) })
  const draftDetails = useQueries({ queries: boardIds.map((id, index) => {
    const board = boardDetails[index]?.data?.dashboard
    return { ...dashboardDraftOptions(id), enabled: (open || route !== null) && (board?.groupId ?? '') === homeKey && board?.canEdit === true }
  }) })
  const openTab = tabs.find((tab) => tab.id === activeTab) ?? tabs[0] ?? null
  const strip: ArtifactTab[] = tabs.map(({ id, artifact }) => {
    if (!artifact) return { id, label: null }
    if (artifact.kind === 'dashboard') {
      const index = boardIds.indexOf(artifact.id)
      const detail = boardDetails[index]
      const dashboard = detail?.data?.dashboard
      const draftName = dashboard?.canEdit === true ? draftDetails[index]?.data?.draft?.name : undefined
      return { id, label: dashboard && (dashboard.groupId ?? '') === homeKey ? draftName || dashboard.name
        : t(detail?.isPending ? 'artifacts.dashboard' : 'artifacts.dashboardUnavailable') }
    }
    const detail = docDetails[docIds.indexOf(artifact.id)]
    const document = detail?.data?.document
    const label = document && (document.groupId ?? '') === homeKey ? document.title
      : detail?.isPending ? t('artifacts.document') : t('artifacts.documentUnavailable')
    return { id, label }
  })
  // An embedded editor can block navigation while it has changes. Keep it mounted until the URL actually moves.
  const changeArtifact = (address: string | null, update: ArtifactTransition['update'], shrink = false) => {
    if (address === route) {
      pending.current = null
      setWorkspace(update)
      if (shrink) collapse()
      return
    }
    pending.current = { scope, address, update, collapse: shrink }
    setSearch((previous) => {
      const next = new URLSearchParams(previous)
      if (address === null) next.delete('artifact'); else next.set('artifact', address)
      const departing = artifactAt(route)
      const arriving = artifactAt(address)
      if (departing?.kind === 'dashboard') {
        dashboardFilters.current.set(departing.id, [...previous].filter(([key]) => key.startsWith(dashboardFilterPrefix)))
      }
      for (const key of new Set(previous.keys())) if (key.startsWith(dashboardFilterPrefix)) next.delete(key)
      for (const key of Object.values(dashboardEditorParams)) next.delete(key)
      if (arriving?.kind === 'dashboard') {
        for (const [key, value] of dashboardFilters.current.get(arriving.id) ?? []) next.append(key, value)
      }
      return next
    })
  }

  useEffect(() => {
    if (workspace.scope !== scope) return
    try { localStorage.setItem(KEY(scope), JSON.stringify(workspace)) } catch {}
  }, [workspace, scope])
  useEffect(() => {
    const resize = () => {
      setNarrow(budget.narrow || window.innerWidth < 768)
      setWidth((value) => Math.min(value, budget.limit))
    }
    resize()
    window.addEventListener('resize', resize)
    return () => window.removeEventListener('resize', resize)
  }, [budget.narrow, budget.limit, setNarrow])
  useEffect(() => () => dragEnd.current?.(), [])
  useEffect(() => {
    const confirmed = pending.current
    pending.current = null
    if (confirmed?.scope === scope && confirmed.address === route) {
      setWorkspace(confirmed.update)
      if (confirmed.collapse) collapseRef.current()
    } else if (route !== null) {
      setWorkspace((previous) => {
        const state = previous.scope === scope ? previous : readWorkspace(scope)
        const artifact = artifactAt(route)
        const tab = state.tabs.find((one) => one.id === state.active && sameArtifact(one.artifact, artifact))
          ?? state.tabs.find((one) => sameArtifact(one.artifact, artifact)) ?? { id: newID(), artifact }
        return { ...state, open: true, active: tab.id,
          tabs: state.tabs.some((one) => one.id === tab.id) ? state.tabs : [...state.tabs, tab] }
      })
    } else if (previousRoute.current !== null) {
      setWorkspace((previous) => ({ ...previous, open: false }))
    }
    previousRoute.current = route
  }, [route, scope])

  const openArtifact = (artifact: ArtifactReference) => {
    changeArtifact(artifactAddress(artifact), (previous) => {
      const tab = previous.tabs.find((one) => sameArtifact(one.artifact, artifact)) ?? { id: newID(), artifact }
      return { ...previous, open: true, active: tab.id, tabs: previous.tabs.some((one) => one.id === tab.id)
        ? previous.tabs : [...previous.tabs.filter((one) => one.artifact !== null), tab] }
    })
    const catalog = artifact.kind === 'dashboard' ? 'dashboards' : 'documents'
    void queryClient.invalidateQueries({ queryKey: [catalog, 'artifact-picker', homeKey, scope] })
  }
  const setActiveTab = (id: string) => {
    const tab = tabs.find((one) => one.id === id)
    if (!tab) return
    changeArtifact(tab.artifact ? artifactAddress(tab.artifact) : '', (previous) => ({ ...previous, active: id }))
  }
  const newTab = () => {
    const tab = { id: newID(), artifact: null }
    changeArtifact('', (previous) => ({ ...previous, tabs: [...previous.tabs, tab], active: tab.id, open: true }))
  }
  const closeTab = (id: string) => {
    const index = tabs.findIndex((tab) => tab.id === id)
    const selected = activeTab !== id ? openTab : tabs[index + 1] ?? tabs[index - 1] ?? null
    const address = selected?.artifact ? artifactAddress(selected.artifact) : selected ? '' : null
    changeArtifact(address, (previous) => ({ ...previous, tabs: previous.tabs.filter((tab) => tab.id !== id),
      active: selected?.id ?? null, open: selected !== null }), selected === null)
  }
  const close = () => {
    changeArtifact(null, (previous) => ({ ...previous, open: false }), true)
  }
  const setOpen = (value: boolean) => {
    if (!value) { close(); return }
    changeArtifact(openTab?.artifact ? artifactAddress(openTab.artifact) : '', (previous) => ({ ...previous, open: true }))
  }
  const resize = (event: React.PointerEvent<HTMLDivElement>) => {
    event.preventDefault()
    dragEnd.current?.()
    const start = event.clientX
    const from = width
    const move = (next: PointerEvent) => setWidth(Math.min(budget.limit, Math.max(MIN_ARTIFACT_WIDTH, from + start - next.clientX)))
    const end = () => { window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', end); dragEnd.current = null }
    dragEnd.current = end
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', end)
  }
  const resizeKey = (delta: number) => setWidth((value) => Math.max(MIN_ARTIFACT_WIDTH, Math.min(budget.limit, value + delta)))
  return { tabs, activeTab, setActiveTab, open, setOpen, width: Math.min(width, budget.limit), openTab, strip, documents, dashboards,
    hideHistory: open && budget.hideHistory, openArtifact, newTab, closeTab, close, resize, resizeKey }
}
