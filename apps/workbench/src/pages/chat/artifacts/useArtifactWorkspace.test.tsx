import type { ReactNode } from 'react'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { artifactBudget, useArtifactWorkspace } from './useArtifactWorkspace'

function setup(scope = 'account:home', route: string | null = 'beyond-first-page') {
  vi.spyOn(api, 'listDocuments').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 100 })
  vi.spyOn(api, 'getDocument').mockImplementation(async (id) => ({ document: { id, title: `Details ${id}`, groupId: 'home' } }) as Awaited<ReturnType<typeof api.getDocument>>)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}><I18nProvider>{children}</I18nProvider></QueryClientProvider>
  const setSearch = vi.fn()
  const setNarrow = vi.fn()
  const collapse = vi.fn()
  const props = { scope, homeKey: 'home', route, narrow: false, setNarrow, setSearch, shellWidth: 1280, railWidth: 248, historyWidth: 320, collapse }
  return { ...renderHook((input) => useArtifactWorkspace(input), { wrapper, initialProps: props }), props, setSearch, setNarrow, collapse }
}

it('desktop artifact deep links create and activate tabs with titles from ID-based details, not the first page', async () => {
  const view = setup()
  await waitFor(() => expect(view.result.current.openTab?.docId).toBe('beyond-first-page'))
  await waitFor(() => expect(view.result.current.strip[0]?.label).toBe('Details beyond-first-page'))
  expect(view.result.current.pages).toEqual([])
  expect(api.getDocument).toHaveBeenCalledWith('beyond-first-page')
  view.rerender({ ...view.props, route: 'second' })
  await waitFor(() => expect(view.result.current.openTab?.docId).toBe('second'))
  const first = view.result.current.tabs[0]
  act(() => view.result.current.setActiveTab(first.id))
  const update = view.setSearch.mock.calls.at(-1)![0]
  expect(update(new URLSearchParams('other=keep')).get('artifact')).toBe('beyond-first-page')
  expect(update(new URLSearchParams('other=keep')).get('other')).toBe('keep')
})

it('routes without artifacts collapse the panel, while closing tabs selects neighbors and synchronizes the route', async () => {
  const view = setup()
  await waitFor(() => expect(view.result.current.openTab).not.toBeNull())
  act(() => view.result.current.openArtifact('next'))
  act(() => view.result.current.closeTab(view.result.current.openTab!.id))
  expect(view.result.current.openTab?.docId).toBe('beyond-first-page')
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
  expect(JSON.parse(localStorage.getItem('facetivo.artifact:first:home')!).tabs[0].docId).toBe('beyond-first-page')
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
