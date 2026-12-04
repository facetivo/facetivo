import type { ReactNode } from 'react'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { workbenchApi as api } from '@console/lib/api'
import type { Preset } from '@console/types'
import { usePresets } from './usePresets'

const preset = { id: 'p', key: 'style.v2', title: 'Current space style', enabled: true, groupId: 'home' } as Preset
function setup() {
  vi.spyOn(api, 'effectiveHandbookDefaults').mockResolvedValue({ effective: { guidelineIds: [], briefIds: [] }, briefs: [] })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>
  return renderHook(() => usePresets(null, 'home', 'account:home'), { wrapper })
}

it('resolves dotted commands in the current home beyond the first list page and stages them without installing', async () => {
  vi.spyOn(api, 'listPresets').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 200 })
  const resolve = vi.spyOn(api, 'namedPreset').mockResolvedValue({ preset })
  const install = vi.spyOn(api, 'installPreset')
  const view = setup()
  let result: Awaited<ReturnType<typeof view.result.current.run>>
  await act(async () => { result = await view.result.current.run('/style.v2') })
  expect(resolve).toHaveBeenCalledExactlyOnceWith('style.v2', 'home')
  expect(result!).toMatchObject({ ok: true, title: 'Current space style', action: 'install' })
  expect(install).not.toHaveBeenCalled()
  await act(async () => { expect(await view.result.current.run('/style.v2 following text')).toBeNull() })
})

it('command suggestions traverse current-space pages instead of treating the first page as the complete library', async () => {
  const list = vi.spyOn(api, 'listPresets').mockImplementation(async (query) => ({
    items: query?.page === 2 ? [preset] : [{ ...preset, id: 'first', key: 'first' }], total: 2, page: query?.page ?? 1, pageSize: 1,
  }))
  const view = setup()
  await waitFor(() => expect(view.result.current.available.length).toBe(2))
  expect(list.mock.calls.every(([query]) => query?.home === 'home')).toBe(true)
  expect(list).toHaveBeenCalledWith({ home: 'home', pageSize: 100, page: 2 })
})
