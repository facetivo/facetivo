import { useEffect, useRef } from 'react'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider, useNavigate } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import type { Dashboard, DashboardPanel } from '@console/types'
import type { ChartChrome } from '../../../chart-spec/render/ChartCard'
import { DashboardGrid } from './DashboardGrid'
import { ApiError } from '@console/lib/api'
import { DashboardPage } from './DashboardPage'
import { dashboardDrafts } from '../../../state/dashboardDraft'

const mocks = vi.hoisted(() => ({ dashboard: vi.fn(), update: vi.fn(), list: vi.fn(), folders: vi.fn(), shape: vi.fn(), values: vi.fn() }))
vi.mock('@console/lib/analytics', () => ({ press: () => {} }))
vi.mock('@console/lib/api', async (original) => ({ ...(await original<typeof import('@console/lib/api')>()), workbenchApi: {
  dashboard: mocks.dashboard, updateDashboard: mocks.update, listDashboards: mocks.list, listFolders: mocks.folders,
  datasetShape: mocks.shape, listColumnValues: mocks.values,
} }))
vi.mock('../../../state/space', () => ({ useSpace: () => ({ homeKey: '', href: (path: string) => `/s/me${path}` }) }))
vi.mock('@console/i18n', async (original) => ({ ...(await original<typeof import('@console/i18n')>()),
  useI18n: () => ({ locale: 'en', t: (key: string, args?: { count?: number }) => key === 'dashboards.panelCount' ? `${args?.count} panels` : key }),
}))
vi.mock('../../shell/Pane', async (original) => ({
  ...(await original<typeof import('../../shell/Pane')>()),
  WorkPane: ({ head, action, listAction, panel, children }: Record<string, React.ReactNode>) => <main>{head}{action}{listAction}{panel}{children}</main>,
  PageHead: ({ children }: { children: React.ReactNode }) => <header>{children}</header>,
  ResourceLanding: ({ title, children }: { title: string; children: React.ReactNode }) => <section><h2>{title}</h2>{children}</section>,
}))
vi.mock('./DashboardsPanel', () => ({ default: () => <aside /> }))
vi.mock('../../../chart-spec/render/ChartCard', () => ({ default: () => <div>Chart body</div> }))

const board: Dashboard = { id: 'test', slug: 'test', name: 'Original', description: 'Original description',
  version: 3, createdBy: 'owner', createdAt: '2026-11-01', updatedAt: '2026-11-01',
  body: { grid: { columns: 12, rowHeight: 32, gap: 12 }, panels: [], filterRows: [{ filters: [] }], links: [] } }

function ExploreProbe() {
  const navigate = useNavigate()
  return <><span>{dashboardDrafts.get('', 'test')?.name}</span><button onClick={() => navigate('/s/me/dashboard/test')}>Return</button></>
}
function mount(path = '/s/me/dashboard/test') {
  const router = createMemoryRouter([
    { path: '/s/me/dashboard', element: <DashboardPage /> },
    { path: '/s/me/dashboard/:id', element: <DashboardPage /> },
    { path: '/s/me/dashboard/:id/explore', element: <ExploreProbe /> },
  ], { initialEntries: [path] })
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RouterProvider router={router} /></QueryClientProvider>)
  return router
}

async function nameEditor(user: ReturnType<typeof userEvent.setup>) {
  await waitFor(() => {
    const edit = screen.queryByRole('button', { name: 'common.edit' })
    const name = screen.queryByRole('textbox', { name: 'dashboards.name' })
    expect(Boolean(edit || name)).toBe(true)
  })
  const edit = screen.queryByRole('button', { name: 'common.edit' })
  if (edit) await user.click(edit)
  return screen.findByRole('textbox', { name: 'dashboards.name' })
}

beforeEach(() => {
  dashboardDrafts.clear('', 'test')
  mocks.dashboard.mockResolvedValue({ dashboard: board })
  mocks.list.mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 })
  mocks.folders.mockResolvedValue({ items: [], total: 0 })
  mocks.update.mockResolvedValue({ dashboard: { ...board, version: 4 } })
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', columns: [{ name: 'region', filter: true, show: true }] } })
  mocks.values.mockResolvedValue({ rows: [['east'], ['west']] })
})

it('preserves name/description/body/baseVersion when returning from Explore to Dashboard editing', async () => {
  dashboardDrafts.set('', 'test', { name: 'Planned', description: 'Planned description', body: board.body, baseVersion: 2 })
  const user = userEvent.setup()
  mount()
  const name = await nameEditor(user)
  expect((name as HTMLInputElement).value).toBe('Planned')
  await user.clear(name)
  await user.type(name, 'Edited')
  await user.click(screen.getByRole('button', { name: 'dashboards.addPanel' }))
  await user.click(await screen.findByRole('menuitem', { name: 'dashboards.addDataPanel' }))
  await user.click(await screen.findByRole('button', { name: 'Return' }))
  expect((await screen.findByRole('textbox', { name: 'dashboards.name' }) as HTMLInputElement).value).toBe('Edited')
  expect(dashboardDrafts.get('', 'test')).toMatchObject({ name: 'Edited', description: 'Planned description', baseVersion: 2, body: board.body })
})

it('saves only the snapshot at click time and keeps edits made while awaiting the response dirty', async () => {
  let resolve!: (value: { dashboard: Dashboard }) => void
  mocks.update.mockImplementation(() => new Promise<{ dashboard: Dashboard }>((done) => { resolve = done }))
  const user = userEvent.setup()
  mount()
  const name = await nameEditor(user)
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
  const name = await nameEditor(user)
  await user.type(name, ' changed')
  await user.click(screen.getByRole('button', { name: 'dashboards.save' }))
  expect(await screen.findByRole('alert')).toHaveProperty('textContent', 'Save was refused')
  expect(dashboardDrafts.get('', 'test')).toMatchObject({ name: 'Original changed', baseVersion: 3 })
})

it('version conflicts show the conflict and failure reason while preserving the original baseVersion', async () => {
  mocks.update.mockRejectedValue(new ApiError(409, { code: 'conflict', message: 'Version changed' }))
  const user = userEvent.setup()
  mount()
  const name = await nameEditor(user)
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

const panel: DashboardPanel = { id: 'panel', title: 'Actual panel', sql: 'select 1',
  x: 0, y: 0, w: 6, h: 7, viz: { kind: 'number' } }

it('shows names, panel counts and timestamps from the current space and opens the selected dashboard', async () => {
  mocks.list.mockResolvedValue({ items: [{ ...board, panelCount: 2 }], total: 1, page: 1, pageSize: 20 })
  const user = userEvent.setup()
  const router = mount('/s/me/dashboard')
  const row = await screen.findByRole('listitem')
  expect(within(row).getByText('Original')).toBeTruthy()
  expect(within(row).getByText('2 panels')).toBeTruthy()
  expect(row.querySelector('time')?.getAttribute('dateTime')).toBe(board.updatedAt)
  expect(mocks.dashboard).not.toHaveBeenCalled()
  expect(mocks.list).toHaveBeenCalledWith({ group: '', page: 1, pageSize: 20 })
  await user.click(within(row).getByRole('button'))
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/dashboard/test'))
  expect(await screen.findByRole('heading', { name: board.name })).toBeTruthy()
})

it('keeps filter values in reading mode and preserves dirty drafts and saving after leaving configuration', async () => {
  const withFilters: Dashboard = { ...board, body: { ...board.body, panels: [panel], filterRows: [
    { filters: [{ id: 'region', slot: { field: 'region' }, kind: 'text', op: 'eq' }] }, { filters: [] },
  ] } }
  mocks.dashboard.mockResolvedValue({ dashboard: withFilters })
  const user = userEvent.setup()
  const router = mount()
  const value = await screen.findByRole('textbox', { name: 'region' })
  expect(screen.queryByRole('button', { name: 'dashboards.removePanel' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'dashboards.removeFilter' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'dashboards.filterDefault' })).toBeNull()
  expect(screen.queryByRole('textbox', { name: 'dashboards.filterField' })).toBeNull()
  expect(document.querySelectorAll('.wb-dashboard-filter-row')).toHaveLength(1)
  await user.type(value, 'east')
  expect(router.state.location.search).toContain('east')
  expect(dashboardDrafts.get('', 'test')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'common.edit' }))
  expect(screen.getByRole('button', { name: 'dashboards.editPanel' })).toBeTruthy()
  expect(screen.getByRole('button', { name: 'dashboards.removeFilter' })).toBeTruthy()
  expect(screen.getByRole('button', { name: 'dashboards.filterDefault' })).toBeTruthy()
  const field = screen.getByRole('textbox', { name: 'dashboards.filterField' })
  expect(document.querySelectorAll('.wb-dashboard-filter-row')).toHaveLength(2)
  await user.clear(field)
  await user.type(field, 'country')
  expect(dashboardDrafts.get('', 'test')?.body.filterRows?.[0].filters[0].slot.field).toBe('country')
  await user.click(screen.getByRole('button', { name: 'dashboards.done' }))
  expect(screen.queryByRole('button', { name: 'dashboards.removePanel' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'dashboards.removeFilter' })).toBeNull()
  expect(screen.getByText('dashboards.unsaved')).toBeTruthy()
  expect((screen.getByRole('button', { name: 'dashboards.save' }) as HTMLButtonElement).disabled).toBe(false)
  expect(dashboardDrafts.get('', 'test')?.body.panels).toEqual([panel])
  expect(mocks.update).not.toHaveBeenCalled()
})

it('preserves the translations of a new dataset filter and keeps existing names', async () => {
  const labels = { en: 'Region', zh: '区域' }
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', defaultLocale: 'zh',
    columns: [{ name: 'region', type: 'text', filter: true, show: true, labels }],
  } })
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, panels: [{
    ...panel, sql: undefined, dataset: 'orders', question: { select: [{ key: 'region', expr: { kind: 'column', name: 'region' } }] },
  }], filterRows: [{ filters: [{ id: 'existing', name: 'Business area', slot: { field: 'region' }, kind: 'text' }] }] } } })
  const user = userEvent.setup()
  mount()
  await user.click(await screen.findByRole('button', { name: 'common.edit' }))
  await user.click(screen.getByRole('button', { name: 'dashboards.addFilter' }))
  await user.click(await screen.findByRole('menuitem', { name: 'Region' }))
  const filters = dashboardDrafts.get('', 'test')?.body.filterRows?.[0].filters
  expect(filters?.map(filter => filter.name)).toEqual(['Business area', labels])
  await user.click(screen.getByRole('button', { name: 'dashboards.done' }))
  expect(screen.getByRole('textbox', { name: 'Business area' })).toBeVisible()
})

it('applies enum values on confirmation and keeps an explicitly cleared default in the URL', async () => {
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, panels: [{
    ...panel, sql: undefined, dataset: 'orders', question: { select: [{ key: 'region', expr: { kind: 'column', name: 'region' } }] },
  }],
    filterRows: [{ filters: [{ id: 'region', name: 'Region', slot: { field: 'region' }, kind: 'enum', op: 'in', default: ['east'] }] }],
  } } })
  const user = userEvent.setup()
  const router = mount()
  const trigger = await screen.findByRole('button', { name: 'Region: east' })
  await user.hover(trigger)
  expect(screen.queryByRole('dialog')).toBeNull()
  trigger.focus()
  await user.keyboard('{Enter}')
  const dialog = screen.getByRole('dialog', { name: 'Region' })
  const west = await within(dialog).findByRole('checkbox', { name: 'west' })
  await user.click(west)
  expect(new URLSearchParams(router.state.location.search).getAll('f.region')).toEqual(['east'])
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()

  await user.click(trigger)
  const reopened = screen.getByRole('dialog', { name: 'Region' })
  expect(within(reopened).getByRole('checkbox', { name: 'west' })).not.toBeChecked()
  await user.click(within(reopened).getByRole('button', { name: 'common.clear' }))
  await user.click(within(reopened).getByRole('button', { name: 'dashboards.apply' }))
  expect(trigger).toHaveAccessibleName('Region: dashboards.filterAll')
  expect(new URLSearchParams(router.state.location.search).getAll('f.region')).toEqual([''])
})

it('shows empty sections and keeps reading-mode collapse out of the saved layout', async () => {
  const section = { id: 'quarterly', title: 'Quarterly planning', y: 0 }
  const withSection: Dashboard = { ...board, body: { ...board.body, sections: [section] } }
  mocks.dashboard.mockResolvedValue({ dashboard: withSection })
  mocks.update.mockImplementation(async (_, payload) => ({ dashboard: { ...withSection, body: payload.body, version: 4 } }))
  const user = userEvent.setup()
  mount()
  const toggle = await screen.findByRole('button', { name: section.title })
  expect(screen.getByText('dashboards.emptySection')).toBeVisible()
  await user.click(toggle)
  expect(toggle).toHaveAttribute('aria-expanded', 'false')
  expect(screen.queryByText('dashboards.emptySection')).toBeNull()
  expect(screen.queryByRole('button', { name: 'dashboards.save' })).toBeNull()
  expect(dashboardDrafts.get('', board.id)).toBeNull()

  await user.click(screen.getByRole('button', { name: 'common.edit' }))
  expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await user.click(toggle)
  expect(dashboardDrafts.get('', board.id)?.body.sections).toEqual([{ ...section, collapsed: true }])
  await user.click(screen.getByRole('button', { name: 'dashboards.save' }))
  await waitFor(() => expect(dashboardDrafts.get('', board.id)).toBeNull())
  expect(mocks.update).toHaveBeenCalledWith(board.id, expect.objectContaining({
    body: expect.objectContaining({ sections: [{ ...section, collapsed: true }] }),
  }))
})

function ChromeProbe({ report, refresh }: { report: (chrome: ChartChrome | null) => void; refresh: () => void }) {
  const initial = useRef({ report, refresh })
  useEffect(() => {
    const { report, refresh } = initial.current
    report({ rowCount: 1, elapsedMs: 8, hasSql: true, sqlOpen: false, refreshing: false, canRefresh: true, refresh, toggleSql: () => {} })
  }, [])
  return <div>Live result</div>
}

it('shows card editing and sizing only in configuration mode and keeps manual refresh in reading mode', async () => {
  const user = userEvent.setup()
  const onPlace = vi.fn(), onOpen = vi.fn(), onRemove = vi.fn(), refresh = vi.fn()
  const renderPanel = (_: DashboardPanel, report: (chrome: ChartChrome | null) => void) => <ChromeProbe report={report} refresh={refresh} />
  const props = { panels: [panel], onPlace, onOpen, onRemove, onDuplicate: vi.fn(), onCopy: vi.fn(), onMoveToSection: vi.fn(), renderPanel }
  const { container, rerender } = render(<DashboardGrid {...props} editable={false} />)
  expect(screen.queryByRole('button', { name: 'dashboards.editPanel' })).toBeNull()
  expect(container.querySelector('.wb-dashboard-card-grip')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'workbench.chartRefresh' }))
  expect(refresh).toHaveBeenCalledTimes(1)
  rerender(<DashboardGrid {...props} editable />)
  expect(container.querySelector('.wb-dashboard-card-grip')).toBeTruthy()
  expect(screen.getByText('6 × 7')).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'dashboards.editPanel' }))
  expect(onOpen).toHaveBeenCalledWith(panel)
  await user.click(screen.getByRole('button', { name: 'dashboards.removePanel' }))
  expect(onRemove).toHaveBeenCalledWith(panel)
  expect(onPlace).not.toHaveBeenCalled()
})
