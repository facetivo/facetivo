import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider, useNavigate } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import type { Dashboard } from '@console/types'
import { ApiError } from '@console/lib/api'
import { DashboardPage } from './DashboardPage'
import { dashboardDrafts } from '../../state/dashboardDraft'

const mocks = vi.hoisted(() => ({ dashboard: vi.fn(), update: vi.fn(), list: vi.fn(), folders: vi.fn() }))
vi.mock('@console/lib/analytics', () => ({ press: () => {} }))
vi.mock('@console/lib/api', async (original) => ({ ...(await original<typeof import('@console/lib/api')>()), api: {
  dashboard: mocks.dashboard, updateDashboard: mocks.update, listDashboards: mocks.list, listFolders: mocks.folders,
} }))
vi.mock('../../state/space', () => ({ useSpace: () => ({ homeKey: '', href: (path: string) => `/s/me${path}` }) }))
vi.mock('@console/i18n', async (original) => ({ ...(await original<typeof import('@console/i18n')>()),
  useI18n: () => ({ locale: 'en', t: (key: string) => key }),
}))
vi.mock('../shell/Pane', () => ({
  WorkPane: ({ head, action, panel, children }: Record<string, React.ReactNode>) => <main>{head}{action}{panel}{children}</main>,
  PageHead: ({ children }: { children: React.ReactNode }) => <header>{children}</header>,
}))
vi.mock('./DashboardsPanel', () => ({ default: () => <aside /> }))

const board: Dashboard = { id: 'test', slug: 'test', name: 'Original', description: 'Original description',
  version: 3, createdBy: 'owner', createdAt: '2026-11-01', updatedAt: '2026-11-01',
  body: { grid: { columns: 12, rowHeight: 32, gap: 12 }, panels: [], filterRows: [{ filters: [] }], links: [] } }

function ExploreProbe() {
  const navigate = useNavigate()
  return <><span>{dashboardDrafts.get('', 'test')?.name}</span><button onClick={() => navigate('/s/me/dashboard/test')}>Return</button></>
}
function mount() {
  const router = createMemoryRouter([
    { path: '/s/me/dashboard/:id', element: <DashboardPage /> },
    { path: '/s/me/dashboard/:id/explore', element: <ExploreProbe /> },
  ], { initialEntries: ['/s/me/dashboard/test'] })
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RouterProvider router={router} /></QueryClientProvider>)
  return router
}

beforeEach(() => {
  dashboardDrafts.clear('', 'test')
  mocks.dashboard.mockResolvedValue({ dashboard: board })
  mocks.list.mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 })
  mocks.folders.mockResolvedValue({ items: [], total: 0 })
  mocks.update.mockResolvedValue({ dashboard: { ...board, version: 4 } })
})

it('preserves name/description/body/baseVersion when returning from Explore to Dashboard editing', async () => {
  dashboardDrafts.set('', 'test', { name: 'Planned', description: 'Planned description', body: board.body, baseVersion: 2 })
  const user = userEvent.setup()
  mount()
  const name = await screen.findByRole('textbox', { name: 'dashboards.name' })
  expect((name as HTMLInputElement).value).toBe('Planned')
  await user.clear(name)
  await user.type(name, 'Edited')
  await user.click(screen.getByRole('button', { name: 'dashboards.addPanel' }))
  await user.click(await screen.findByRole('button', { name: 'Return' }))
  expect((await screen.findByRole('textbox', { name: 'dashboards.name' }) as HTMLInputElement).value).toBe('Edited')
  expect(dashboardDrafts.get('', 'test')).toMatchObject({ name: 'Edited', description: 'Planned description', baseVersion: 2, body: board.body })
})

it('saves only the snapshot at click time and keeps edits made while awaiting the response dirty', async () => {
  let resolve!: (value: { dashboard: Dashboard }) => void
  mocks.update.mockImplementation(() => new Promise<{ dashboard: Dashboard }>((done) => { resolve = done }))
  const user = userEvent.setup()
  mount()
  const name = await screen.findByRole('textbox', { name: 'dashboards.name' })
  await user.clear(name)
  await user.type(name, 'Snapshot')
  await user.click(screen.getByRole('button', { name: 'dashboards.save' }))
  await waitFor(() => expect(mocks.update).toHaveBeenCalledTimes(1))
  expect(mocks.update.mock.calls[0][1]).toMatchObject({ name: 'Snapshot', expectedVersion: 3 })
  await user.type(name, ' newer')
  await act(async () => resolve({ dashboard: { ...board, name: 'Snapshot', version: 4 } }))
  await waitFor(() => expect(dashboardDrafts.get('', 'test')?.baseVersion).toBe(4))
  expect(dashboardDrafts.get('', 'test')?.name).toBe('Snapshot newer')
  expect((screen.getByRole('button', { name: 'dashboards.save' }) as HTMLButtonElement).disabled).toBe(false)
})

it('failed saves display errors and preserve the complete draft instead of marking it clean', async () => {
  mocks.update.mockRejectedValue(new Error('Save was refused'))
  const user = userEvent.setup()
  mount()
  const name = await screen.findByRole('textbox', { name: 'dashboards.name' })
  await user.type(name, ' changed')
  await user.click(screen.getByRole('button', { name: 'dashboards.save' }))
  expect(await screen.findByRole('alert')).toHaveProperty('textContent', 'Save was refused')
  expect(dashboardDrafts.get('', 'test')).toMatchObject({ name: 'Original changed', baseVersion: 3 })
})

it('version conflicts show the conflict and failure reason while preserving the original baseVersion', async () => {
  mocks.update.mockRejectedValue(new ApiError(409, { code: 'conflict', message: 'Version changed' }))
  const user = userEvent.setup()
  mount()
  const name = await screen.findByRole('textbox', { name: 'dashboards.name' })
  await user.type(name, ' changed')
  await user.click(screen.getByRole('button', { name: 'dashboards.save' }))
  expect(await screen.findByRole('button', { name: 'dashboards.conflict' })).toBeTruthy()
  expect(screen.getByRole('alert').textContent).toBe('Version changed')
  expect(dashboardDrafts.get('', 'test')?.baseVersion).toBe(3)
})

it('failed loading preserves PageHead and provides retry instead of remaining pending forever', async () => {
  mocks.dashboard.mockRejectedValue(new Error('Dashboard request failed'))
  mount()
  expect(await screen.findByRole('button', { name: 'common.retry' })).toBeTruthy()
  expect(screen.getByRole('heading', { name: 'dashboards.title' })).toBeTruthy()
})
