import { useEffect, useRef } from 'react'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider, useNavigate, useSearchParams } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { Dashboard, DashboardDraft, DashboardPanel } from '@console/types'
import type { ChartChrome, ChartDisplayData } from '../../../chart-spec/render/ChartCard'
import { DashboardGrid } from './DashboardGrid'
import { ApiError } from '@console/lib/api'
import { DashboardPage } from './DashboardPage'
import { dashboardDrafts } from '../../../state/dashboardDraft'
import { dashboardDraftQueryKey } from '../model/dashboard'

const mocks = vi.hoisted(() => ({ dashboard: vi.fn(), draft: vi.fn(), save: vi.fn(), publish: vi.fn(), discard: vi.fn(), list: vi.fn(), folders: vi.fn(), shape: vi.fn(), values: vi.fn(),
  versions: vi.fn(), version: vi.fn(), restore: vi.fn(),
  datasets: vi.fn(), chart: vi.fn(), displayData: new Map<string, ChartDisplayData>(), phone: false, userId: 'owner' }))
vi.mock('@console/lib/analytics', () => ({ press: () => {} }))
vi.mock('@console/state/auth', () => ({ useAuth: () => ({ user: { id: mocks.userId } }) }))
vi.mock('@console/lib/api', async (original) => ({ ...(await original<typeof import('@console/lib/api')>()), workbenchApi: {
  dashboard: mocks.dashboard, dashboardDraft: mocks.draft, saveDashboardDraft: mocks.save,
  discardDashboardDraft: mocks.discard,
  dashboardVersions: mocks.versions, dashboardVersion: mocks.version, restoreDashboardVersion: mocks.restore,
  publishDashboardDraft: mocks.publish, listDashboards: mocks.list, listFolders: mocks.folders,
  datasetShape: mocks.shape, listColumnValues: mocks.values, listDatasets: mocks.datasets,
} }))
vi.mock('../../../state/space', () => ({ useSpace: () => ({ homeKey: '', href: (path: string) => `/s/me${path}` }) }))
vi.mock('../../shell/Shell', () => ({ useShell: () => ({ phone: mocks.phone }) }))
vi.mock('@console/i18n', async (original) => ({ ...(await original<typeof import('@console/i18n')>()),
  useI18n: () => ({
    locale: 'en',
    t: (key: string) => key,
    dateTime: (value: string) => value,
    fieldText: (error: unknown) => error instanceof ApiError ? error.fields : {},
    errorText: (error: unknown) => error instanceof Error ? error.message : String(error),
  }),
}))
vi.mock('../../shell/Pane', async (original) => ({
  ...(await original<typeof import('../../shell/Pane')>()),
  WorkPane: ({ head, action, listAction, panel, children }: Record<string, React.ReactNode>) => <main>{head}{action}{listAction}{panel}{children}</main>,
  PageHead: ({ children, action }: { children: React.ReactNode; action?: React.ReactNode }) => <header>{children}{action}</header>,
}))
vi.mock('@console/state/toast', () => ({ useToast: () => ({ push: vi.fn() }) }))
vi.mock('../../../chart-spec/render/ChartCard', () => ({ default: function ChartCardMock(props: {
  panel: { title: string }; onChrome: (chrome: ChartChrome) => void
}) {
  mocks.chart(props)
  const report = useRef(props.onChrome)
  report.current = props.onChrome
  const displayData = mocks.displayData.get(props.panel.title)
  useEffect(() => {
    if (displayData) report.current({ displayData, rowCount: displayData.rows.length, hasSql: false, sqlOpen: false,
      refreshing: false, canRefresh: false, refresh: () => {}, toggleSql: () => {} })
  }, [displayData])
  return <div>Chart body</div>
} }))

const board: Dashboard = { id: 'test', slug: 'test', name: 'Original', description: 'Original description',
  version: 3, createdBy: 'owner', createdAt: '2026-11-01', updatedAt: '2026-11-01', canEdit: true,
  body: { grid: { columns: 12, rowHeight: 32, gap: 12 }, panels: [] } }

function ExploreProbe() {
  const navigate = useNavigate()
  const [search] = useSearchParams()
  return <><span>{dashboardDrafts.get('', 'test')?.name}</span><button onClick={() => navigate(`/s/me/dashboard/test?${search}`)}>Return</button></>
}
function mount(path = '/s/me/dashboard/test', options: { embedded?: boolean; client?: QueryClient } = {}) {
  const router = createMemoryRouter([
    { path: '/s/me/dashboard', element: <DashboardPage /> },
    { path: '/s/me/dashboard/:id', element: <DashboardPage /> },
    { path: '/s/me/dashboard/:id/explore', element: <ExploreProbe /> },
    { path: '/s/me/c/chat', element: options.embedded ? <DashboardPage boardId={board.id} embedded /> : null },
  ], { initialEntries: [path] })
  render(<QueryClientProvider client={options.client ?? new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RouterProvider router={router} /></QueryClientProvider>)
  return router
}

async function nameEditor(user: ReturnType<typeof userEvent.setup>) {
  const editLabels = /^(common\.edit|dashboards\.resumeDraft)$/
  await waitFor(() => {
    const edit = screen.queryByRole('button', { name: editLabels })
    const name = screen.queryByRole('textbox', { name: 'dashboards.name' })
    expect(Boolean(edit || name)).toBe(true)
  })
  const edit = screen.queryByRole('button', { name: editLabels })
  if (edit) await user.click(edit)
  return screen.findByRole('textbox', { name: 'dashboards.name' })
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  mocks.displayData.clear()
  mocks.phone = false
  mocks.userId = 'owner'
  dashboardDrafts.clear('', 'test')
  mocks.dashboard.mockResolvedValue({ dashboard: board })
  mocks.list.mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 })
  mocks.folders.mockResolvedValue({ items: [], total: 0 })
  mocks.draft.mockResolvedValue({ draft: null })
  mocks.save.mockImplementation(async (dashboardId, payload) => ({
    draft: { ...payload, dashboardId, version: payload.expectedDraftVersion + 1, updatedAt: board.updatedAt },
  }))
  mocks.publish.mockResolvedValue({ dashboard: { ...board, version: 4 } })
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', columns: [{ name: 'region', filter: true, show: true }] } })
  mocks.datasets.mockResolvedValue({ items: [{ slug: 'orders', name: 'Orders' }], total: 1 })
  mocks.values.mockResolvedValue({ rows: [['east'], ['west']] })
})

afterEach(() => vi.unstubAllGlobals())

it('shows the changed settings and write actions immediately when applied from reading mode', async () => {
  const user = userEvent.setup()
  mount()
  await user.click(await screen.findByRole('button', { name: 'dashboards.more' }))
  await user.click(screen.getByRole('menuitem', { name: 'dashboards.menuSettings' }))
  const drawer = within(screen.getByRole('dialog'))
  const description = drawer.getByRole('textbox', { name: 'dashboards.description' })
  await user.clear(description)
  await user.type(description, 'Edited description')
  await user.click(drawer.getByRole('button', { name: 'dashboards.apply' }))
  expect(await screen.findByText('Edited description')).toBeVisible()
  expect(screen.getByRole('button', { name: 'dashboards.saveDraft' })).toBeEnabled()
  expect(screen.getByRole('button', { name: 'dashboards.publish' })).toBeEnabled()
})

it('previews an earlier dashboard layout without querying its chart and restores the published version', async () => {
  const original = { version: 2, name: 'Previous layout', createdAt: board.createdAt }
  const latest = { version: 3, name: board.name, createdAt: board.updatedAt }
  const panel: DashboardPanel = { id: 'historic', x: 0, y: 0, w: 6, h: 4, title: 'Earlier sales', dataset: 'orders',
    question: { select: [{ key: 'sales', expr: { kind: 'column', name: 'sales' } }] }, viz: { kind: 'number' } }
  const body = { ...board.body, panels: [panel] }
  mocks.versions.mockResolvedValue({ items: [latest, original], currentVersion: 3 })
  mocks.version.mockImplementation(async (_id, version) => ({ version: version === 2
    ? { ...original, description: 'Earlier description', body }
    : { ...latest, description: board.description, body: board.body },
  }))
  mocks.restore.mockResolvedValue({ dashboard: { ...board, name: original.name, version: 4 } })
  const user = userEvent.setup()
  mount()
  await user.click(await screen.findByRole('button', { name: 'dashboards.more' }))
  await user.click(await screen.findByRole('menuitem', { name: 'history.title' }))
  const history = within(screen.getByRole('dialog', { name: 'history.title' }))
  await user.click(await history.findByRole('button', { name: /Previous layout/ }))
  expect(await history.findByText('Earlier sales')).toBeVisible()
  expect(history.getByText('dashboards.chartNumber')).toBeVisible()
  expect(mocks.chart).not.toHaveBeenCalled()
  await user.click(history.getByRole('button', { name: 'history.configuration' }))
  expect(history.getByText(/"description": "Earlier description"/)).toBeVisible()
  await user.click(history.getByRole('button', { name: 'history.restore' }))
  expect(mocks.restore).not.toHaveBeenCalled()
  await user.click(history.getByRole('button', { name: 'history.restore' }))
  await waitFor(() => expect(mocks.restore).toHaveBeenCalledExactlyOnceWith('test', 2, 3))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(screen.getByRole('heading', { name: original.name })).toBeVisible()
})

it('lets a collaborator edit a dashboard while reserving deletion for its creator or the workspace creator', async () => {
  mocks.userId = 'collaborator'
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, published: true, canEdit: true } })
  const user = userEvent.setup()
  mount()
  expect(await screen.findByRole('button', { name: 'common.edit' })).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'dashboards.more' }))
  expect(await screen.findByRole('menuitem', { name: 'dashboards.menuSettings' })).toBeVisible()
  expect(screen.queryByRole('menuitem', { name: 'dashboards.menuDelete' })).not.toBeInTheDocument()
})

it('preserves name/description/body/baseVersion when returning from Explore to Dashboard editing', async () => {
  dashboardDrafts.set('', 'test', { name: 'Planned', description: 'Planned description', body: board.body, baseVersion: 2 })
  const user = userEvent.setup()
  mount()
  const name = await nameEditor(user)
  expect((name as HTMLInputElement).value).toBe('Planned')
  await user.clear(name)
  await user.type(name, 'Edited')
  await user.click(screen.getByRole('button', { name: 'dashboards.addToBoard' }))
  await user.click(await screen.findByRole('menuitem', { name: 'dashboards.addDataPanel' }))
  await user.click(await screen.findByRole('button', { name: 'Return' }))
  expect((await screen.findByRole('textbox', { name: 'dashboards.name' }) as HTMLInputElement).value).toBe('Edited')
  expect(dashboardDrafts.get('', 'test')).toMatchObject({ name: 'Edited', description: 'Planned description', baseVersion: 2, body: board.body })
})

it('returns to the board editor without edits and previews changes without saving or publishing', async () => {
  const user = userEvent.setup()
  mount()
  await nameEditor(user)
  await user.click(screen.getByRole('button', { name: 'dashboards.addToBoard' }))
  await user.click(screen.getByRole('menuitem', { name: 'dashboards.addDataPanel' }))
  await user.click(await screen.findByRole('button', { name: 'Return' }))
  const name = await screen.findByRole('textbox', { name: 'dashboards.name' })
  await user.clear(name)
  await user.type(name, 'Draft name')
  await user.click(screen.getByRole('button', { name: 'dashboards.previewDraft' }))
  expect(screen.getByRole('heading', { name: 'Draft name' })).toBeVisible()
  expect(screen.getByText('dashboards.previewingUnsavedDraft')).toBeVisible()
  expect(screen.queryByRole('textbox', { name: 'dashboards.name' })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'dashboards.viewPublished' }))
  expect(screen.getByRole('heading', { name: 'Original' })).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'dashboards.resumeDraft' }))
  expect(screen.getByRole('textbox', { name: 'dashboards.name' })).toHaveValue('Draft name')
  expect(mocks.publish).not.toHaveBeenCalled()
  expect(mocks.save).not.toHaveBeenCalled()
})

it('offers a desktop edit link when an unpublished dashboard opens on a phone', async () => {
  mocks.phone = true
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, published: false } })
  mocks.draft.mockResolvedValue({ draft: { ...board, dashboardId: board.id, name: 'Mobile draft', baseVersion: board.version, version: 6 } })
  mount('/s/me/dashboard/test?q=operations')
  expect(await screen.findByRole('heading', { name: 'Mobile draft' })).toBeVisible()
  expect(screen.getByText('dashboards.unpublishedMobileEdit')).toBeVisible()
  expect(screen.getByRole('button', { name: 'workbench.copyEditLink' })).toBeEnabled()
})

it('shows the published dashboard and explains the fallback when a preview has no draft', async () => {
  mount('/s/me/dashboard/test?dashboardMode=preview')
  expect(await screen.findByText('dashboards.previewUnavailable')).toBeVisible()
  expect(screen.getByRole('heading', { name: board.name })).toBeVisible()
  expect(screen.queryByText('dashboards.previewingDraft')).toBeNull()
  expect(screen.getByRole('button', { name: 'common.edit' })).toBeEnabled()
})

it('reverts local changes before offering to delete the shared draft', async () => {
  const user = userEvent.setup()
  mocks.draft.mockResolvedValue({ draft: { ...board, dashboardId: board.id, name: 'Saved draft', baseVersion: board.version, version: 6 } })
  mocks.discard.mockReset().mockRejectedValueOnce(new Error('Discard failed')).mockImplementationOnce(async () => {
    mocks.draft.mockResolvedValue({ draft: null })
  })
  const router = mount('/s/me/dashboard/test?dashboardMode=preview')
  await screen.findByRole('heading', { name: 'Saved draft' })
  await user.click(screen.getByRole('button', { name: 'dashboards.continueEditing' }))
  await user.type(screen.getByRole('textbox', { name: 'dashboards.name' }), ' in this tab')
  await user.click(screen.getByRole('button', { name: 'dashboards.revertLocal' }))
  const local = within(screen.getByRole('dialog', { name: 'dashboards.revertLocalTitle' }))
  expect(local.getByText('dashboards.revertToSharedHint')).toBeVisible()
  await user.click(local.getByRole('button', { name: 'dashboards.revertLocal' }))
  expect(mocks.discard).not.toHaveBeenCalled()
  expect(screen.getByRole('textbox', { name: 'dashboards.name' })).toHaveValue('Saved draft')
  await user.click(screen.getByRole('button', { name: 'dashboards.discardSharedDraft' }))
  const dialog = within(screen.getByRole('dialog', { name: 'dashboards.discardSharedDraftTitle' }))
  await user.click(dialog.getByRole('button', { name: 'dashboards.discardSharedDraft' }))
  expect(await dialog.findByRole('alert')).toHaveTextContent('Discard failed')
  await user.click(dialog.getByRole('button', { name: 'dashboards.discardSharedDraft' }))
  expect(await screen.findByRole('heading', { name: 'Original' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'dashboards.resumeDraft' })).toBeNull()
  expect(mocks.discard).toHaveBeenLastCalledWith(board.id, 6)
  expect(new URLSearchParams(router.state.location.search).has('dashboardMode')).toBe(false)
})

it('renames an untitled dashboard from its heading and saves changes to description and palette alongside it', async () => {
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, name: 'Untitled dashboard' } })
  const user = userEvent.setup()
  mount()
  expect(await screen.findByRole('heading', { name: 'Untitled dashboard' })).toBeVisible()
  const name = await nameEditor(user)
  await user.clear(name)
  expect(screen.getByRole('button', { name: 'dashboards.saveDraft' })).toBeDisabled()
  await user.type(name, 'Regional orders')
  await user.click(screen.getByRole('button', { name: 'dashboards.more' }))
  await user.click(await screen.findByRole('menuitem', { name: 'dashboards.menuSettings' }))
  const settings = within(screen.getByRole('dialog', { name: 'dashboards.settings' }))
  expect(settings.queryByRole('textbox', { name: 'dashboards.name' })).not.toBeInTheDocument()
  const description = settings.getByRole('textbox', { name: 'dashboards.description' })
  await user.clear(description)
  await user.type(description, 'Daily regional totals')
  await user.click(settings.getByRole('radio', { name: 'dashboards.paletteCool' }))
  expect(dashboardDrafts.get('', 'test')).toMatchObject({ description: 'Original description' })
  await user.keyboard('{Escape}')
  const discard = within(screen.getByRole('dialog', { name: 'common.discardChangesTitle' }))
  await user.click(discard.getByRole('button', { name: 'common.keepEditing' }))
  expect(description).toHaveValue('Daily regional totals')
  await user.click(settings.getByRole('button', { name: 'dashboards.apply' }))
  expect(mocks.save).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'dashboards.saveDraft' }))
  await waitFor(() => expect(mocks.save).toHaveBeenCalledWith('test', expect.objectContaining({
    name: 'Regional orders', description: 'Daily regional totals', body: expect.objectContaining({ theme: { palette: 'cool' } }),
  })))
})

it('saves only the snapshot at click time and keeps edits made while awaiting the response dirty', async () => {
  let resolve!: (value: { draft: DashboardDraft }) => void
  mocks.save.mockImplementation(() => new Promise<{ draft: DashboardDraft }>((done) => { resolve = done }))
  const user = userEvent.setup()
  mount()
  const name = await nameEditor(user)
  await user.clear(name)
  await user.type(name, 'Snapshot')
  await user.click(screen.getByRole('button', { name: 'dashboards.saveDraft' }))
  await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1))
  expect(mocks.save.mock.calls[0][1]).toMatchObject({ name: 'Snapshot', baseVersion: 3, expectedDraftVersion: 0 })
  await user.type(name, ' newer')
  await act(async () => resolve({ draft: { ...board, dashboardId: board.id, name: 'Snapshot', baseVersion: 3, version: 4 } }))
  await waitFor(() => expect(dashboardDrafts.get('', 'test')?.draftVersion).toBe(4))
  expect(dashboardDrafts.get('', 'test')?.name).toBe('Snapshot newer')
  expect((screen.getByRole('button', { name: 'dashboards.saveDraft' }) as HTMLButtonElement).disabled).toBe(false)
})

it('failed saves display errors and preserve the complete draft instead of marking it clean', async () => {
  mocks.save.mockRejectedValue(new Error('Save was refused'))
  const user = userEvent.setup()
  mount()
  const name = await nameEditor(user)
  await user.type(name, ' changed')
  await user.click(screen.getByRole('button', { name: 'dashboards.saveDraft' }))
  expect(await screen.findByRole('alert')).toHaveProperty('textContent', 'Save was refused')
  expect(dashboardDrafts.get('', 'test')).toMatchObject({ name: 'Original changed', baseVersion: 3 })
})

it('version conflicts show the conflict and failure reason while preserving the original baseVersion', async () => {
  mocks.save.mockRejectedValue(new ApiError(409, { code: 'conflict', message: 'Version changed' }))
  const user = userEvent.setup()
  mount()
  const name = await nameEditor(user)
  await user.type(name, ' changed')
  await user.click(screen.getByRole('button', { name: 'dashboards.saveDraft' }))
  expect(await screen.findByRole('button', { name: 'dashboards.conflict' })).toBeTruthy()
  expect(screen.getByRole('alert').textContent).toBe('Version changed')
  expect(dashboardDrafts.get('', 'test')?.baseVersion).toBe(3)
})

it('edits a dashboard in an artifact, saves the shared draft, and publishes its saved version explicitly', async () => {
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, published: true, canEdit: true } })
  mocks.draft.mockResolvedValue({ draft: {
    dashboardId: board.id, name: 'Agent draft', description: '', body: board.body,
    baseVersion: board.version, version: 6, updatedAt: board.updatedAt,
  } })
  mocks.publish.mockResolvedValue({ dashboard: { ...board, name: 'Human revision', version: 4 } })
  const user = userEvent.setup()
  const router = mount('/s/me/c/chat?artifact=dashboard:test', { embedded: true })
  expect(await screen.findByRole('heading', { name: 'Agent draft' })).toBeVisible()
  expect(mocks.list).not.toHaveBeenCalled()
  const name = await nameEditor(user)
  await user.clear(name)
  await user.type(name, 'Human revision')
  await user.click(screen.getByRole('button', { name: 'dashboards.saveDraft' }))
  await waitFor(() => expect(screen.queryByRole('button', { name: 'dashboards.saveDraft' })).not.toBeInTheDocument())
  expect(mocks.save).toHaveBeenCalledWith(board.id, expect.objectContaining({ name: 'Human revision', baseVersion: 3, expectedDraftVersion: 6 }))
  expect(mocks.publish).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'dashboards.publish' }))
  expect(await screen.findByRole('heading', { name: 'Human revision' })).toBeVisible()
  expect(mocks.publish).toHaveBeenCalledWith(board.id, 7)
  expect(router.state.location.pathname).toBe('/s/me/c/chat')
  expect(router.state.location.search).toBe('?artifact=dashboard:test')
})

it('adopts Agent revisions while clean and keeps local work isolated when an Agent edits concurrently', async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const serverDraft = (name: string, version: number) => ({
    dashboardId: board.id, name, description: '', body: board.body,
    baseVersion: board.version, version, updatedAt: board.updatedAt,
  })
  mocks.draft.mockResolvedValue({ draft: serverDraft('Agent draft', 6) })
  const user = userEvent.setup()
  mount('/s/me/c/chat?artifact=dashboard:test', { embedded: true, client })
  expect(await screen.findByRole('heading', { name: 'Agent draft' })).toBeVisible()
  act(() => client.setQueryData(dashboardDraftQueryKey(board.id), { draft: serverDraft('Agent revision', 7) }))
  expect(await screen.findByRole('heading', { name: 'Agent revision' })).toBeVisible()
  const name = await nameEditor(user)
  await user.type(name, ' local')
  act(() => client.setQueryData(dashboardDraftQueryKey(board.id), { draft: serverDraft('Another revision', 8) }))
  expect(await screen.findByRole('button', { name: 'dashboards.refresh' })).toBeVisible()
  expect(name).toHaveValue('Agent revision local')
  expect(screen.getByRole('button', { name: 'dashboards.publish' })).toBeDisabled()
  expect(mocks.save).not.toHaveBeenCalled()
})

it('uses only the published dashboard in Artifacts when the viewer cannot edit it', async () => {
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, published: true, canEdit: false } })
  mount('/s/me/c/chat?artifact=dashboard:test', { embedded: true })
  expect(await screen.findByRole('heading', { name: board.name })).toBeVisible()
  expect(mocks.draft).not.toHaveBeenCalled()
  expect(screen.queryByRole('button', { name: 'dashboards.publish' })).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'common.edit' })).not.toBeInTheDocument()
})

it('failed loading preserves PageHead and provides retry instead of remaining pending forever', async () => {
  mocks.dashboard.mockRejectedValue(new Error('Dashboard request failed'))
  mount()
  expect(await screen.findByRole('button', { name: 'common.retry' })).toBeTruthy()
  expect(screen.getByRole('heading', { name: 'dashboards.title' })).toBeTruthy()
})

it('reads the saved dashboard on a phone without applying or clearing an existing layout draft', async () => {
  mocks.phone = true
  dashboardDrafts.set('', board.id, { name: 'Draft name', description: 'Draft description', body: board.body, baseVersion: board.version })
  mount()
  expect(await screen.findByRole('heading', { name: board.name })).toBeVisible()
  expect(screen.queryByText('Draft description')).toBeNull()
  expect(screen.queryByRole('button', { name: 'common.edit' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'dashboards.saveDraft' })).toBeNull()
  expect(screen.getByRole('button', { name: 'dashboards.export' })).toBeVisible()
  expect(screen.getByRole('button', { name: 'workbench.copyLink' })).toBeVisible()
  expect(dashboardDrafts.get('', board.id)?.name).toBe('Draft name')
})

const panel: DashboardPanel = { id: 'panel', title: 'Actual panel', dataset: 'orders',
  question: { select: [{ key: 'region', expr: { kind: 'column', name: 'region' } }] },
  x: 0, y: 0, w: 6, h: 7, viz: { kind: 'number' } }

it('shows names and timestamps from the current space and opens the selected dashboard', async () => {
  mocks.list.mockResolvedValue({ items: [{ ...board, panelCount: 2 }], total: 1, page: 1, pageSize: 20 })
  const user = userEvent.setup()
  const router = mount('/s/me/dashboard')
  const row = await screen.findByRole('listitem')
  expect(within(row).getByText('Original')).toBeTruthy()
  expect(within(row).queryByText(/panels/i)).toBeNull()
  expect(row.querySelector('time')?.getAttribute('dateTime')).toBe(board.updatedAt)
  expect(mocks.dashboard).not.toHaveBeenCalled()
  expect(mocks.list).toHaveBeenCalledWith({ group: '', page: 1, pageSize: 20 })
  await user.click(within(row).getByRole('link', { name: /^Original/ }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/dashboard/test'))
  expect(await screen.findByRole('heading', { name: board.name })).toBeTruthy()
})

it('keeps matching dashboards in their folder path through search and detail loading', async () => {
  const matched = { ...board, folderId: 'regions', panelCount: 0 }
  const other = { ...board, id: 'other', name: 'Another dashboard', folderId: 'archive', panelCount: 0 }
  const folders = [
    { id: 'operations', name: 'Operations' },
    { id: 'regions', name: 'Regions', parentId: 'operations' },
    { id: 'archive', name: 'Archive' },
  ]
  mocks.folders.mockResolvedValue({ items: folders, total: folders.length })
  mocks.list.mockImplementation(async ({ q }) => ({
    items: q ? [matched] : [matched, other], total: q ? 1 : 2, page: 1, pageSize: 20,
  }))
  let finishLoading!: (value: { dashboard: Dashboard }) => void
  mocks.dashboard.mockImplementationOnce(() => new Promise((resolve) => { finishLoading = resolve }))
  const user = userEvent.setup()
  mount('/s/me/dashboard')
  const operations = await screen.findByRole('button', { name: 'Operations' })
  expect(operations).toHaveAttribute('aria-expanded', 'false')
  const search = screen.getByRole('textbox', { name: 'dashboards.searchPlaceholder' })
  await user.type(search, 'Original')
  const regions = await screen.findByRole('list', { name: 'Regions' })
  const result = within(regions).getByRole('link', { name: /^Original/ })
  expect(screen.queryByRole('button', { name: 'Archive' })).toBeNull()
  await user.click(result)
  await waitFor(() => expect(mocks.dashboard).toHaveBeenCalledWith('test'))
  expect(search).toHaveValue('Original')
  expect(within(regions).getByRole('link', { name: /^Original/ })).toHaveAttribute('aria-current', 'page')
  await act(async () => finishLoading({ dashboard: board }))
  expect(await screen.findByRole('heading', { name: 'Original' })).toBeVisible()
  await user.clear(search)
  expect(await screen.findByRole('button', { name: 'Archive' })).toBeVisible()
  expect(within(screen.getByRole('list', { name: 'Regions' })).getByRole('link', { name: /^Original/ })).toHaveAttribute('aria-current', 'page')
})

it('resolves enum values from the group dataset and applies them only to that group', async () => {
  const group = { id: 'sales', title: 'Sales', dataset: 'orders', filters: [
    { id: 'region', name: 'Region', slot: { field: 'region' }, kind: 'enum' as const, default: ['east'] },
  ] }
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, sections: [group], panels: [
    { ...panel, id: 'grouped', dataset: undefined, section: group.id },
    { ...panel, id: 'standalone', dataset: 'returns' },
  ] } } })
  const user = userEvent.setup()
  const router = mount()
  const trigger = await screen.findByRole('button', { name: 'Region · east' })
  await user.hover(trigger)
  expect(screen.queryByRole('dialog')).toBeNull()
  trigger.focus()
  await user.keyboard('{Enter}')
  const dialog = screen.getByRole('dialog', { name: 'Region' })
  await user.click(await within(dialog).findByRole('checkbox', { name: 'west' }))
  expect(mocks.values).toHaveBeenCalledWith('orders', 'region', '')
  expect(new URLSearchParams(router.state.location.search).getAll('f.region')).toEqual(['east'])
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()

  await user.click(trigger)
  const reopened = screen.getByRole('dialog', { name: 'Region' })
  expect(within(reopened).getByRole('checkbox', { name: 'west' })).not.toBeChecked()
  await user.click(within(reopened).getByRole('checkbox', { name: 'west' }))
  await user.click(within(reopened).getByRole('button', { name: 'dashboards.apply' }))
  expect(mocks.chart).toHaveBeenCalledWith(expect.objectContaining({ panel: expect.objectContaining({ dataset: 'orders' }),
    filters: [{ field: 'region', op: 'in', values: ['east', 'west'] }] }))
  expect(mocks.chart).toHaveBeenCalledWith(expect.objectContaining({ panel: expect.objectContaining({ dataset: 'returns' }), filters: [] }))
  await user.click(trigger)
  const values = screen.getByRole('dialog', { name: 'Region' })
  await user.click(within(values).getByRole('button', { name: 'common.clear' }))
  await user.click(within(values).getByRole('button', { name: 'dashboards.apply' }))
  expect(trigger).toHaveAccessibleName('Region · dashboards.filterAll')
  expect(new URLSearchParams(router.state.location.search).getAll('f.region')).toEqual([''])
  expect(dashboardDrafts.get('', board.id)).toBeNull()
})

it('shows empty sections and keeps reading-mode collapse out of the saved layout', async () => {
  const section = { id: 'quarterly', title: 'Quarterly planning', dataset: 'orders', y: 0 }
  const withSection: Dashboard = { ...board, body: { ...board.body, sections: [section] } }
  mocks.dashboard.mockResolvedValue({ dashboard: withSection })
  const user = userEvent.setup()
  mount()
  const toggle = await screen.findByRole('button', { name: section.title })
  expect(screen.getByText('dashboards.emptySection')).toBeVisible()
  await user.click(toggle)
  expect(toggle).toHaveAttribute('aria-expanded', 'false')
  expect(screen.queryByText('dashboards.emptySection')).toBeNull()
  expect(screen.queryByRole('button', { name: 'dashboards.saveDraft' })).toBeNull()
  expect(dashboardDrafts.get('', board.id)).toBeNull()

  await user.click(screen.getByRole('button', { name: 'common.edit' }))
  expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await user.click(toggle)
  expect(dashboardDrafts.get('', board.id)?.body.sections).toEqual([{ ...section, collapsed: true }])
  await user.click(screen.getByRole('button', { name: 'dashboards.saveDraft' }))
  await waitFor(() => expect(dashboardDrafts.get('', board.id)).toBeNull())
  expect(mocks.save).toHaveBeenCalledWith(board.id, expect.objectContaining({
    body: expect.objectContaining({ sections: [{ ...section, collapsed: true }] }),
  }))
})

it('shows a group’s dataset only in settings and keeps it bound when renaming the group', async () => {
  const section = { id: 'quarterly', title: 'Quarterly planning', dataset: 'orders', y: 0 }
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, sections: [section] } } })
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', name: 'Warehouse order facts', columns: [] } })
  const user = userEvent.setup()
  mount()

  const title = await screen.findByRole('button', { name: section.title })
  const group = within(title.closest('section')!)
  expect(screen.queryByText('Warehouse order facts')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'common.edit' }))
  expect(group.queryByText('Warehouse order facts')).toBeNull()
  expect(mocks.datasets).not.toHaveBeenCalled()

  await user.click(group.getByRole('button', { name: 'dashboards.more' }))
  await user.click(await screen.findByRole('menuitem', { name: 'dashboards.sectionSettings' }))
  const settings = within(screen.getByRole('dialog', { name: 'dashboards.sectionSettings' }))
  expect(await settings.findByText('Warehouse order facts')).toBeVisible()
  expect(settings.queryByRole('combobox')).toBeNull()
  const name = settings.getByRole('textbox', { name: 'dashboards.sectionName' })
  await user.clear(name)
  await user.type(name, 'Quarterly performance')
  await user.click(settings.getByRole('button', { name: 'common.save' }))
  expect(group.getByRole('button', { name: 'Quarterly performance' })).toBeVisible()
  expect(screen.queryByText('Warehouse order facts')).toBeNull()
  expect(dashboardDrafts.get('', board.id)?.body.sections).toEqual([{ ...section, title: 'Quarterly performance' }])
})

it('adds a group filter from the header without reserving space for an empty filter row', async () => {
  const section = { id: 'quarterly', title: 'Quarterly planning', dataset: 'orders', y: 0 }
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, sections: [section] } } })
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', columns: [{ name: 'region', type: 'text', filter: true, show: true }] } })
  const user = userEvent.setup()
  mount()

  const heading = await screen.findByRole('button', { name: section.title })
  const header = within(heading.closest('header')!)
  expect(header.queryByRole('button', { name: 'dashboards.addFilter' })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'common.edit' }))
  expect(mocks.shape).not.toHaveBeenCalled()
  expect(screen.queryByRole('group', { name: 'dashboards.groupFilters' })).toBeNull()

  await user.click(header.getByRole('button', { name: 'dashboards.addFilter' }))
  const drawer = within(screen.getByRole('dialog', { name: 'dashboards.addFilter' }))
  expect(await drawer.findByRole('combobox', { name: 'dashboards.filterColumn' })).toHaveValue('region')
  await user.click(drawer.getByRole('button', { name: 'dashboards.apply' }))
  const filters = screen.getByRole('group', { name: 'dashboards.groupFilters' })
  expect(within(filters).getByRole('button', { name: 'region · dashboards.filterAll' })).toBeVisible()
  expect(within(filters).queryByRole('button', { name: 'dashboards.addFilter' })).toBeNull()
  expect(dashboardDrafts.get('', board.id)?.body.sections?.[0].filters)
    .toMatchObject([{ id: expect.stringMatching(/^[a-z0-9]{4,16}$/), slot: { field: 'region' } }])
})

it('keeps each panel’s visible rows independent of the group and fixed query conditions', async () => {
  const section = { id: 'sales', title: 'Sales', dataset: 'orders', y: 0, filters: [
    { id: 'team', slot: { field: 'team' }, kind: 'enum' as const, default: ['retail'] },
  ] }
  const question = { select: [{ key: 'market', expr: { kind: 'column' as const, name: 'region' } }], group: [1], limit: 2 }
  const fixed = [{ field: 'active', op: 'eq' as const, values: ['true'] }]
  const target = { ...panel, id: 'target', section: section.id, dataset: undefined, title: 'Regional orders', question, filters: fixed, viz: { kind: 'table' as const } }
  const sibling = { ...target, id: 'sibling', x: 6, title: 'Other orders' }
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, sections: [section], panels: [target, sibling] } } })
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', defaultLocale: 'en', measures: [], columns: [{ name: 'region', type: 'text', show: true, filter: true }] } })
  const result = { columns: ['market'], headers: ['Region'], rows: [['North'], ['South']] }
  mocks.displayData.set('Regional orders', result)
  mocks.displayData.set('Other orders', result)
  const user = userEvent.setup()
  const router = mount()
  const card = within((await screen.findByText('Regional orders')).closest('section')!)
  const button = await card.findByRole('button', { name: 'dashboards.panelDimensionFilters' })
  const otherButton = within(screen.getByText('Other orders').closest('section')!).getByRole('button', { name: 'dashboards.panelDimensionFilters' })
  expect(mocks.values).not.toHaveBeenCalled()
  await user.click(button)
  let drawer = within(screen.getByRole('dialog', { name: 'dashboards.panelDimensionFilters' }))
  expect(drawer.getByText('Region')).toBeVisible()
  expect(drawer.queryByRole('combobox')).toBeNull()
  expect(drawer.getByRole('checkbox', { name: 'North' })).toHaveFocus()
  expect(screen.getByRole('dialog')).not.toHaveAttribute('aria-modal')
  await user.click(await drawer.findByRole('checkbox', { name: 'South' }))
  await user.keyboard('{Escape}')
  expect(button).toHaveFocus()
  expect(screen.queryByRole('dialog')).toBeNull()
  await user.click(button)
  drawer = within(screen.getByRole('dialog', { name: 'dashboards.panelDimensionFilters' }))
  expect(drawer.getByRole('checkbox', { name: 'South' })).not.toBeChecked()
  await user.click(await drawer.findByRole('checkbox', { name: 'North' }))
  expect(button).not.toHaveAttribute('data-filtered')
  mocks.chart.mockClear()
  await user.click(drawer.getByRole('button', { name: 'dashboards.apply' }))
  const group = { field: 'team', op: 'in', values: ['retail'] }
  expect(mocks.chart).toHaveBeenCalledWith(expect.objectContaining({ panel: expect.objectContaining({ title: target.title }),
    fixedFilters: fixed, filters: [group], displayFilters: { market: ['North'] } }))
  expect(mocks.chart).toHaveBeenCalledWith(expect.objectContaining({ panel: expect.objectContaining({ title: sibling.title }),
    fixedFilters: fixed, filters: [group], displayFilters: undefined }))
  expect(mocks.values).not.toHaveBeenCalled()
  expect(button).toHaveAttribute('data-filtered', 'true')
  expect(otherButton).not.toHaveAttribute('data-filtered')
  expect(button).toHaveFocus()
  expect(dashboardDrafts.get('', board.id)).toBeNull()
  expect(router.state.location.search).not.toContain('North')

  await user.click(button)
  drawer = within(screen.getByRole('dialog', { name: 'dashboards.panelDimensionFilters' }))
  await user.click(drawer.getByRole('button', { name: 'dashboards.panelClearDimensions' }))
  await user.click(drawer.getByRole('button', { name: 'dashboards.apply' }))
  expect(button).not.toHaveAttribute('data-filtered')
  expect(mocks.save).not.toHaveBeenCalled()
})

it('keeps values picked from returned rows across dimension switches', async () => {
  const fields = ['sku', 'active', 'region']
  const question = { select: fields.map((name) => ({ key: name, expr: { kind: 'column' as const, name } })), group: [1, 2, 3] }
  const target = { ...panel, title: 'Products', question, viz: { kind: 'table' as const } }
  mocks.dashboard.mockResolvedValue({ dashboard: { ...board, body: { ...board.body, panels: [target] } } })
  const sku = '9007199254740993'
  mocks.displayData.set('Products', { columns: fields, headers: ['Sku', 'Active', 'Region'], rows: [[sku, false, ' New region ']] })
  const user = userEvent.setup()
  mount()
  await user.click(await screen.findByRole('button', { name: 'dashboards.panelDimensionFilters' }))
  const drawer = within(screen.getByRole('dialog', { name: 'dashboards.panelDimensionFilters' }))
  const dimension = drawer.getByRole('combobox', { name: 'dashboards.dimension' })
  await user.click(drawer.getByRole('checkbox', { name: sku }))
  await user.selectOptions(dimension, 'active')
  await user.click(drawer.getByRole('checkbox', { name: 'dashboards.filterFalse' }))
  expect(mocks.values).not.toHaveBeenCalled()
  await user.selectOptions(dimension, 'region')
  await user.click(drawer.getByRole('checkbox', { name: 'New region' }))
  await user.selectOptions(dimension, 'sku')
  expect(drawer.getByRole('checkbox', { name: sku })).toBeChecked()
  mocks.chart.mockClear()
  await user.click(drawer.getByRole('button', { name: 'dashboards.apply' }))
  expect(mocks.chart).toHaveBeenCalledWith(expect.objectContaining({ filters: [],
    displayFilters: { sku: [sku], active: [false], region: [' New region '] } }))
})

function ChromeProbe({ report, refresh }: { report: (chrome: ChartChrome | null) => void; refresh: () => void }) {
  const initial = useRef({ report, refresh })
  useEffect(() => {
    const { report, refresh } = initial.current
    report({ rowCount: 1, elapsedMs: 8, hasSql: true, sqlOpen: false, refreshing: false, canRefresh: true, refresh, toggleSql: () => {} })
  }, [])
  return <div>Live result</div>
}

it('shows card editing controls only in configuration mode and keeps manual refresh in reading mode', async () => {
  const user = userEvent.setup()
  const onPlace = vi.fn(), onOpen = vi.fn(), onRemove = vi.fn(), refresh = vi.fn()
  const renderPanel = (_: DashboardPanel, report: (chrome: ChartChrome | null) => void) => <ChromeProbe report={report} refresh={refresh} />
  const props = { panels: [panel], onPlace, onOpen, onRemove, onDuplicate: vi.fn(), onCopy: vi.fn(), onMoveToSection: vi.fn(), canMoveToSection: () => false, renderPanel }
  const { container, rerender } = render(<DashboardGrid {...props} editable={false} />)
  expect(screen.queryByRole('button', { name: 'dashboards.editPanel' })).toBeNull()
  expect(container.querySelector('.wb-dashboard-card-grip')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'dashboards.panelActions' }))
  expect(screen.getByRole('menuitem', { name: 'workbench.chartSql' })).toBeVisible()
  await user.click(screen.getByRole('menuitem', { name: 'workbench.chartRefresh' }))
  expect(refresh).toHaveBeenCalledTimes(1)
  rerender(<DashboardGrid {...props} editable />)
  expect(container.querySelector('.wb-dashboard-card-grip')).toBeTruthy()
  expect(screen.queryByText('6 × 7')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'dashboards.editPanel' }))
  expect(onOpen).toHaveBeenCalledWith(panel)
  await user.click(screen.getByRole('button', { name: 'dashboards.panelActions' }))
  await user.click(screen.getByRole('menuitem', { name: 'dashboards.removePanel' }))
  expect(onRemove).toHaveBeenCalledWith(panel)
  expect(onPlace).not.toHaveBeenCalled()
})
