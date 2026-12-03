import { newID } from '@console/lib/id'
import { useEffect, useRef, useState } from 'react'
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import type { SetURLSearchParams } from 'react-router-dom'
import { useI18n } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import type { ArtifactTab } from '../../../components/artifacts/ArtifactsPanel'

export interface OpenTab { id: string; docId: string | null }
export const MIN_ARTIFACT_WIDTH = 400
export const MIN_CHAT_WIDTH = 360
const RESIZE_WIDTH = 6
const KEY = (scope: string) => `facetivo.artifact:${scope}`
interface Workspace { scope: string; tabs: OpenTab[]; active: string | null; open: boolean }

function readWorkspace(scope: string): Workspace {
  try {
    const saved = JSON.parse(localStorage.getItem(KEY(scope)) || 'null')
    const value: unknown = Array.isArray(saved) ? saved : saved?.tabs
    const tabs = Array.isArray(value) ? value.filter((tab): tab is OpenTab =>
      Boolean(tab) && typeof tab.id === 'string' && (typeof tab.docId === 'string' || tab.docId === null)) : []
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
  const dragEnd = useRef<(() => void) | null>(null)
  const previousRoute = useRef<string | null>(null)
  const previousScope = useRef(scope)
  if (previousScope.current !== scope) { previousScope.current = scope; previousRoute.current = null }
  const budget = artifactBudget(shellWidth, railWidth, historyWidth)
  const documents = useQuery({
    queryKey: ['documents', 'artifact-picker', homeKey, scope],
    queryFn: async () => {
      const first = await api.listDocuments({ group: homeKey, pageSize: 100 })
      const items = [...first.items]
      for (let page = 2; items.length < first.total; page++) {
        const next = await api.listDocuments({ group: homeKey, pageSize: 100, page })
        if (!next.items.length) break
        items.push(...next.items)
      }
      return { ...first, items }
    },
    enabled: open || route !== null,
  })
  const pages = documents.data?.items ?? []
  const ids = [...new Set(tabs.flatMap((tab) => tab.docId ? [tab.docId] : []))]
  const details = useQueries({ queries: ids.map((id) => ({
    queryKey: ['document', id, scope], queryFn: () => api.getDocument(id),
    enabled: open || route !== null,
  })) })
  const openTab = tabs.find((tab) => tab.id === activeTab) ?? tabs[0] ?? null
  const strip: ArtifactTab[] = tabs.map((tab) => {
    if (!tab.docId) return { id: tab.id, label: null }
    const detail = details[ids.indexOf(tab.docId)]
    const document = detail?.data?.document
    const label = document && (document.groupId ?? '') === homeKey ? document.title
      : detail?.isPending ? t('artifacts.document') : t('artifacts.documentUnavailable')
    return { id: tab.id, label }
  })
  const updateRoute = (docId: string | null) => setSearch((previous) => {
    const next = new URLSearchParams(previous)
    if (docId === null) next.delete('artifact'); else next.set('artifact', docId)
    return next
  })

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
    if (route !== null) {
      setWorkspace((previous) => {
        const state = previous.scope === scope ? previous : readWorkspace(scope)
        const docId = route || null
        const tab = state.tabs.find((one) => one.id === state.active && one.docId === docId)
          ?? state.tabs.find((one) => one.docId === docId) ?? { id: newID(), docId }
        return { ...state, open: true, active: tab.id,
          tabs: state.tabs.some((one) => one.id === tab.id) ? state.tabs : [...state.tabs, tab] }
      })
    } else if (previousRoute.current !== null) {
      setWorkspace((previous) => ({ ...previous, open: false }))
    }
    previousRoute.current = route
  }, [route, scope])

  const openArtifact = (docId: string) => {
    setWorkspace((previous) => {
      const tab = previous.tabs.find((one) => one.docId === docId) ?? { id: newID(), docId }
      return { ...previous, open: true, active: tab.id, tabs: previous.tabs.some((one) => one.id === tab.id)
        ? previous.tabs : [...previous.tabs.filter((one) => one.docId !== null), tab] }
    })
    updateRoute(docId)
    void queryClient.invalidateQueries({ queryKey: ['documents', 'artifact-picker', homeKey, scope] })
  }
  const setActiveTab = (id: string) => {
    const tab = tabs.find((one) => one.id === id)
    if (!tab) return
    setWorkspace((previous) => ({ ...previous, active: id }))
    updateRoute(tab.docId ?? '')
  }
  const newTab = () => {
    const tab = { id: newID(), docId: null }
    setWorkspace((previous) => ({ ...previous, tabs: [...previous.tabs, tab], active: tab.id, open: true }))
    updateRoute('')
  }
  const closeTab = (id: string) => {
    const index = tabs.findIndex((tab) => tab.id === id)
    const next = tabs.filter((tab) => tab.id !== id)
    const selected = activeTab !== id ? openTab : tabs[index + 1] ?? tabs[index - 1] ?? null
    setWorkspace((previous) => ({ ...previous, tabs: next, active: selected?.id ?? null, open: next.length > 0 }))
    updateRoute(next.length ? selected?.docId ?? '' : null)
    if (!next.length) collapse()
  }
  const close = () => {
    setWorkspace((previous) => ({ ...previous, open: false }))
    collapse()
    updateRoute(null)
  }
  const setOpen = (value: boolean) => {
    if (!value) { close(); return }
    setWorkspace((previous) => ({ ...previous, open: true }))
    updateRoute(openTab?.docId ?? '')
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
  return { tabs, activeTab, setActiveTab, open, setOpen, width: Math.min(width, budget.limit), openTab, strip, pages, documents,
    hideHistory: open && budget.hideHistory, openArtifact, newTab, closeTab, close, resize, resizeKey }
}
