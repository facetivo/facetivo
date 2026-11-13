import { newID } from '@console/lib/id'
import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { SetURLSearchParams } from 'react-router-dom'
import { api } from '@console/lib/api'
import type { ArtifactTab } from '../../components/artifacts/ArtifactsPanel'

export interface OpenTab {
  id: string
  docId: string | null
}

export const MIN_ARTIFACT_WIDTH = 400

// A tab is named by the page it holds, and the tree is what says what a page is called. One page of
// it is a lookup table here rather than a list to scroll: a tab beyond the first hundred keeps its
// id as its name, which is worse to read and never wrong.
const TAB_TITLES = 100

const KEY = (scope: string) => `facetivo.artifact:${scope}`

function readTabs(key: string): OpenTab[] {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(key) || '[]')
    return Array.isArray(value)
      ? value.filter((tab): tab is OpenTab => Boolean(tab) && typeof tab.id === 'string' &&
        (typeof tab.docId === 'string' || tab.docId === null))
      : []
  } catch { return [] }
}

// The artifacts dock: which documents are open beside the conversation, how wide it is, and
// where a phone shows them. It owns its own storage so the page only decides when to show it.
export function useArtifactWorkspace({ scope, homeKey, route, narrow, setNarrow, setSearch,
  shellWidth, railWidth, collapse }: {
  scope: string
  homeKey: string
  route: string | null
  narrow: boolean
  setNarrow: (narrow: boolean) => void
  setSearch: SetURLSearchParams
  shellWidth: number
  railWidth: number
  collapse: () => void
}) {
  const queryClient = useQueryClient()
  const key = KEY(scope)
  const [tabs, setTabs] = useState<OpenTab[]>(() => readTabs(key))
  const [activeTab, setActiveTab] = useState<string | null>(() => readTabs(key)[0]?.id ?? null)
  const [open, setOpen] = useState(() => readTabs(key).length > 0)
  const [width, setWidth] = useState(480)
  const documents = useQuery({
    queryKey: ['documents', 'tab-titles', homeKey],
    queryFn: () => api.listDocuments({ group: homeKey, pageSize: TAB_TITLES }),
    enabled: open || Boolean(route),
  })
  const pages = documents.data?.items ?? []
  const openTab = tabs.find((tab) => tab.id === activeTab) ?? tabs[0] ?? null
  const strip: ArtifactTab[] = tabs.map((tab) => ({
    id: tab.id,
    label: tab.docId ? pages.find((page) => page.id === tab.docId)?.title ?? tab.docId : null,
  }))
  const limit = () => Math.max(MIN_ARTIFACT_WIDTH, (shellWidth - railWidth) * 0.7)

  useEffect(() => {
    try { localStorage.setItem(key, JSON.stringify(tabs)) } catch {}
  }, [tabs, key])

  useEffect(() => {
    const resize = () => {
      setNarrow(window.innerWidth < 768)
      setWidth((current) => Math.min(current, limit()))
    }
    window.addEventListener('resize', resize)
    return () => window.removeEventListener('resize', resize)
  }, [shellWidth, railWidth])

  // A phone shows one thing at a time, so opening a document there is a route change rather
  // than a second column.
  const openArtifact = (docId: string) => {
    setOpen(true)
    const existing = tabs.find((tab) => tab.docId === docId)
    if (existing) setActiveTab(existing.id)
    else {
      const id = newID()
      setTabs((previous) => [...previous.filter((tab) => tab.docId !== null), { id, docId }])
      setActiveTab(id)
    }
    if (narrow) {
      setSearch((previous) => { const next = new URLSearchParams(previous); next.set('artifact', docId); return next })
    }
    void queryClient.invalidateQueries({ queryKey: ['documents'] })
  }
  const newTab = () => {
    const id = newID()
    setTabs((previous) => [...previous, { id, docId: null }])
    setActiveTab(id)
    setOpen(true)
  }
  const closeTab = (id: string) => {
    const next = tabs.filter((tab) => tab.id !== id)
    setTabs(next)
    if (activeTab === id) setActiveTab(next.at(-1)?.id ?? null)
    if (!next.length) { setOpen(false); collapse() }
  }
  const close = () => {
    setOpen(false)
    collapse()
    setSearch((previous) => { const next = new URLSearchParams(previous); next.delete('artifact'); return next }, { replace: true })
  }
  const resize = (event: React.PointerEvent<HTMLDivElement>) => {
    event.preventDefault()
    const start = event.clientX
    const from = width
    const move = (next: PointerEvent) => setWidth(Math.min(limit(), Math.max(MIN_ARTIFACT_WIDTH, from + start - next.clientX)))
    const end = () => { window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', end) }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', end)
  }
  const resizeKey = (delta: number) => setWidth((current) => Math.max(MIN_ARTIFACT_WIDTH, Math.min(limit(), current + delta)))

  return { tabs, activeTab, setActiveTab, open, setOpen, width, openTab, strip, pages, documents,
    openArtifact, newTab, closeTab, close, resize, resizeKey }
}
