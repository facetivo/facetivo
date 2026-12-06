import type { ReactNode } from 'react'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { artifactBudget, useArtifactWorkspace } from './useArtifactWorkspace'
import { artifactAddress } from './artifactReference'
import { dashboardDraftQueryKey, GRID } from '../../dashboards/model/dashboard'

const boardId = '12345678-1234-4123-8123-123456789abc'

function setup(scope = 'account:home', route: string | null = 'beyond-first-page') {
  vi.spyOn(api, 'listDocuments').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 100 })
  vi.spyOn(api, 'getDocument').mockImplementation(async (id) => ({ document: { id, title: `Details ${id}`, groupId: 'home' } }) as Awaited<ReturnType<typeof api.getDocument>>)
  vi.spyOn(api, 'listDashboards').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 100 })
  vi.spyOn(api, 'dashboard').mockImplementation(async (id) => ({ dashboard: { id, name: 'Sales dashboard', groupId: 'home', canEdit: true } }) as Awaited<ReturnType<typeof api.dashboard>>)
  vi.spyOn(api, 'dashboardDraft').mockResolvedValue({ draft: null })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}><I18nProvider>{children}</I18nProvider></QueryClientProvider>
  const setSearch = vi.fn()
  const setNarrow = vi.fn()
  const collapse = vi.fn()
  const props = { scope, homeKey: 'home', route, narrow: false, setNarrow, setSearch, shellWidth: 1280, railWidth: 248, historyWidth: 320, collapse }
  return { ...renderHook((input) => useArtifactWorkspace(input), { wrapper, initialProps: props }), props, setSearch, setNarrow, collapse, client }
}

it('desktop artifact deep links create and activate tabs with titles from ID-based details, not the first page', async () => {
  const view = setup()
  await waitFor(() => expect(view.result.current.openTab?.artifact).toEqual({ kind: 'document', id: 'beyond-first-page' }))
  await waitFor(() => expect(view.result.current.strip[0]?.label).toBe('Details beyond-first-page'))
  expect(api.listDocuments).not.toHaveBeenCalled()
  expect(api.getDocument).toHaveBeenCalledWith('beyond-first-page')
  view.rerender({ ...view.props, route: 'second' })
  await waitFor(() => expect(view.result.current.openTab?.artifact?.id).toBe('second'))
  const first = view.result.current.tabs[0]
  act(() => view.result.current.setActiveTab(first.id))
  const update = view.setSearch.mock.calls.at(-1)![0]
  expect(update(new URLSearchParams('other=keep')).get('artifact')).toBe('beyond-first-page')
  expect(update(new URLSearchParams('other=keep')).get('other')).toBe('keep')
})

it('routes without artifacts collapse the panel, while closing tabs selects neighbors and synchronizes the route', async () => {
  const view = setup()
  await waitFor(() => expect(view.result.current.openTab).not.toBeNull())
  act(() => view.result.current.openArtifact({ kind: 'document', id: 'next' }))
  expect(view.result.current.openTab?.artifact?.id).toBe('beyond-first-page')
  view.rerender({ ...view.props, route: 'next' })
  await waitFor(() => expect(view.result.current.openTab?.artifact?.id).toBe('next'))
  act(() => view.result.current.closeTab(view.result.current.openTab!.id))
  view.rerender({ ...view.props, route: 'beyond-first-page' })
  await waitFor(() => expect(view.result.current.openTab?.artifact?.id).toBe('beyond-first-page'))
  expect(view.result.current.tabs).toHaveLength(1)
  view.rerender({ ...view.props, route: null })
  await waitFor(() => expect(view.result.current.open).toBe(false))
  act(() => view.result.current.closeTab(view.result.current.tabs[0].id))
  expect(view.collapse).toHaveBeenCalledOnce()
  expect(view.result.current.tabs).toEqual([])
})

it('account and space switches do not persist old tabs into the new scope', async () => {
  const view = setup('first:home')
  await waitFor(() => expect(view.result.current.tabs.length).toBe(1))
  view.rerender({ ...view.props, scope: 'second:home', route: null })
  expect(view.result.current.tabs).toEqual([])
  expect(JSON.parse(localStorage.getItem('facetivo.artifact:second:home')!).tabs).toEqual([])
  expect(JSON.parse(localStorage.getItem('facetivo.artifact:first:home')!).tabs[0].artifact.id).toBe('beyond-first-page')
})

it('uses typed dashboard deep links and keeps old document tabs', async () => {
  const scope = 'typed:home'
  const legacy = { id: 'doc-tab', docId: 'saved-doc' }
  localStorage.setItem(`facetivo.artifact:${scope}`, JSON.stringify({ tabs: [legacy], active: legacy.id, open: true }))
  const artifact = { kind: 'dashboard', id: boardId } as const
  const address = artifactAddress(artifact)
  const view = setup(scope, address)
  await waitFor(() => expect(view.result.current.openTab?.artifact).toEqual({ kind: 'dashboard', id: boardId }))
  await waitFor(() => expect(view.result.current.strip.map(({ label }) => label)).toEqual(['Details saved-doc', 'Sales dashboard']))
  expect(api.getDocument).not.toHaveBeenCalledWith(boardId)
  expect(api.dashboard).toHaveBeenCalledWith(boardId)
  vi.mocked(api.dashboardDraft).mockResolvedValue({ draft: { dashboardId: boardId, name: 'Revised sales draft', description: '',
    body: { grid: GRID, panels: [] }, version: 2, baseVersion: 1, updatedAt: '2026-01-01T00:00:00Z' } })
  await act(async () => { await view.client.invalidateQueries({ queryKey: dashboardDraftQueryKey(boardId) }) })
  await waitFor(() => expect(view.result.current.strip.map(({ label }) => label)).toEqual(['Details saved-doc', 'Revised sales draft']))
  act(() => view.result.current.setActiveTab(legacy.id))
  const filteredBoard = new URLSearchParams({ artifact: address, dashboardEditor: 'dataset', dashboardPanel: 'chart', 'f.region': 'North', other: 'keep' })
  const documentRoute = view.setSearch.mock.calls.at(-1)![0](filteredBoard)
  expect(Object.fromEntries(documentRoute)).toEqual({ artifact: 'saved-doc', other: 'keep' })
  view.rerender({ ...view.props, route: 'saved-doc' })
  act(() => view.result.current.openArtifact(artifact))
  expect(view.result.current.tabs).toHaveLength(2)
  expect(Object.fromEntries(view.setSearch.mock.calls.at(-1)![0](documentRoute))).toEqual({ artifact: address, other: 'keep', 'f.region': 'North' })
  expect(address).toMatch(/^dashboard:[A-Za-z0-9_-]{22}$/)
  view.rerender({ ...view.props, route: address })
  view.unmount()
  const reloaded = setup(scope, address)
  await waitFor(() => expect(reloaded.result.current.openTab?.artifact).toEqual(artifact))
  expect(reloaded.result.current.tabs.map((tab) => tab.artifact)).toEqual([{ kind: 'document', id: 'saved-doc' }, artifact])
})

it('labels unavailable artifact tabs without exposing their ID', async () => {
  const view = setup('account:home', null)
  vi.mocked(api.getDocument).mockRejectedValueOnce(new Error('Document unavailable'))
  view.rerender({ ...view.props, route: 'inaccessible-id' })
  await waitFor(() => expect(view.result.current.strip[0]?.label).toBe('Document unavailable'))
})

it('space budgets subtract history width, temporarily hide history when needed and use artifact routes in narrow containers', () => {
  expect(artifactBudget(1280, 248, 320)).toMatchObject({ narrow: false, hideHistory: true, limit: 666 })
  expect(artifactBudget(1600, 248, 320)).toMatchObject({ narrow: false, hideHistory: false, limit: 666 })
  expect(artifactBudget(950, 248, 320).narrow).toBe(true)
})
