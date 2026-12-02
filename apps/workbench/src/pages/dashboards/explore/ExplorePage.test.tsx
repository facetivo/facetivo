import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import type { Dashboard } from '@console/types'
import type { ComponentProps } from 'react'
import type ChartCard from '../../../chart-spec/render/ChartCard'
import { dashboardDrafts } from '../../../state/dashboardDraft'
import { buildQuestion, emptyForm, figure } from '../model/dashboard'
import { ExplorePage } from './ExplorePage'

const mocks = vi.hoisted(() => ({ dashboard: vi.fn(), datasets: vi.fn(), domains: vi.fn(), shape: vi.fn(), values: vi.fn(), statement: vi.fn(), chart: vi.fn(), phone: false,
  width: 1440, observers: new Set<(entries: Array<{ contentRect: { width: number } }>) => void>(),
}))
vi.mock('@console/lib/analytics', () => ({ press: () => {} }))
vi.mock('@console/lib/api', () => ({ workbenchApi: {
  dashboard: mocks.dashboard, listDatasets: mocks.datasets, listDatasetDomains: mocks.domains, datasetShape: mocks.shape,
  listColumnValues: mocks.values, askStatement: mocks.statement,
} }))
vi.mock('@console/i18n', () => ({ useI18n: () => ({ locale: 'en', t: (key: string) => key, fieldText: () => ({}) }) }))
vi.mock('../../../state/space', () => ({ useSpace: () => ({ homeKey: '', href: (path: string) => `/s/me${path}` }) }))
vi.mock('../../shell/Shell', () => ({ useShell: () => ({ phone: mocks.phone }) }))
vi.mock('./SqlEditor', () => ({ default: ({ value, label, onChange }: { value: string; label: string; onChange: (value: string) => void }) =>
  <textarea aria-label={label} value={value} onChange={(event) => onChange(event.target.value)} /> }))
vi.mock('../../../chart-spec/render/ChartCard', () => ({
  default: (props: ComponentProps<typeof ChartCard>) => { mocks.chart(props); return <div data-testid="preview-result">Preview</div> },
  validateAnswer: (answer: unknown) => answer,
}))

const form = { ...emptyForm('orders'), title: 'Regional totals', rows: ['region'], measures: ['sum:amount'],
  filters: [{ field: 'region', op: 'eq' as const, values: ['east'] }] }
const board: Dashboard = { id: 'explore-test', slug: 'explore-test', name: 'Board', description: '',
  version: 3, createdBy: 'owner', createdAt: '2026-11-01', updatedAt: '2026-11-01',
  body: { grid: { columns: 12, rowHeight: 32, gap: 12 }, panels: [{ id: 'panel', title: form.title, dataset: form.dataset, question: buildQuestion(form), viz: figure(form), filters: form.filters, x: 0, y: 0, w: 6, h: 7 }],
    filterRows: [{ filters: [] }], links: [] } }

function mount(panel = true) {
  const router = createMemoryRouter([
    { path: '/s/me/dashboard/:id/explore/:panelId?', element: <ExplorePage /> },
    { path: '/s/me/dashboard/:id', element: <h1>Dashboard draft</h1> },
  ], { initialEntries: [`/s/me/dashboard/explore-test/explore${panel ? '/panel' : ''}`] })
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RouterProvider router={router} /></QueryClientProvider>)
}

beforeEach(() => {
  mocks.phone = false
  mocks.width = 1440
  mocks.observers.clear()
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 })
  vi.stubGlobal('PointerEvent', class extends MouseEvent { pointerId = 1 })
  vi.stubGlobal('ResizeObserver', class {
    constructor(private callback: (entries: Array<{ contentRect: { width: number } }>) => void) {}
    observe() { mocks.observers.add(this.callback); this.callback([{ contentRect: { width: mocks.width } }]) }
    disconnect() { mocks.observers.delete(this.callback) }
  })
  dashboardDrafts.clear('', board.id)
  dashboardDrafts.clearPanel('', board.id, 'panel')
  dashboardDrafts.clearPanel('', board.id, 'new')
  mocks.dashboard.mockResolvedValue({ dashboard: board })
  mocks.datasets.mockResolvedValue({ items: [{ slug: 'orders', name: 'Orders', canQuery: true }, { slug: 'denied', name: 'Denied', canQuery: false }], total: 2 })
  mocks.domains.mockResolvedValue({ items: [{ id: 'commerce', name: 'Commerce', datasetCount: 1 }], standaloneCount: 0 })
  mocks.shape.mockResolvedValue({ dataset: { slug: 'orders', name: 'Orders', defaultLocale: 'en', measures: [], columns: [
    { name: 'region', type: 'text', show: true, filter: true, aggregate: false, time: false },
    { name: 'amount', type: 'number', show: true, filter: true, aggregate: true, time: false },
  ] } })
  mocks.values.mockResolvedValue({ rows: [['east'], ['west']] })
  mocks.statement.mockResolvedValue({ columns: ['amount'], rows: [[1]] })
})

it('switches configuration tabs with the keyboard while preserving the title draft', async () => {
  const user = userEvent.setup()
  mount()
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.mobileConfig' })
  const chart = within(tabs).getByRole('tab', { name: 'dashboards.tabChart' })
  await user.click(chart)
  expect(screen.getByRole('button', { name: 'dashboards.chartBar' })).toBeTruthy()
  await user.keyboard('{ArrowRight}')
  expect(within(tabs).getByRole('tab', { name: 'dashboards.tabContent' }).getAttribute('aria-selected')).toBe('true')
  const title = screen.getByPlaceholderText('dashboards.panelTitlePlaceholder')
  await user.clear(title)
  await user.type(title, 'New panel title')
  await user.click(chart)
  expect(within(tabs).getByRole('tab', { name: 'dashboards.tabChart' }).getAttribute('aria-selected')).toBe('true')
  await user.keyboard('{End}')
  expect(within(tabs).getByRole('tab', { name: 'dashboards.tabStyle' }).getAttribute('aria-selected')).toBe('true')
  await user.click(within(tabs).getByRole('tab', { name: 'dashboards.tabContent' }))
  expect((screen.getByPlaceholderText('dashboards.panelTitlePlaceholder') as HTMLInputElement).value).toBe('New panel title')
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.title).toBe('New panel title')
})

it('applies edited preview conditions only on manual refresh', async () => {
  const user = userEvent.setup()
  mount()
  await screen.findByTestId('preview-result')
  const condition = await screen.findByRole('button', { name: 'region dashboards.opEq east' })
  condition.focus()
  await user.keyboard('{Enter}')
  const dialog = screen.getByRole('dialog', { name: 'dashboards.editCondition' })
  expect(within(dialog).getByRole('combobox', { name: 'dashboards.filterColumn' })).toHaveFocus()
  const value = within(dialog).getByPlaceholderText('dashboards.conditionValue')
  await user.clear(value)
  await user.type(value, 'west')
  const before = mocks.chart.mock.calls.at(-1)?.[0]
  expect(JSON.stringify(before.filters)).toContain('east')
  expect(JSON.stringify(before.filters)).not.toContain('west')
  await user.click(within(dialog).getByRole('button', { name: 'dashboards.done' }))
  expect(condition).toHaveFocus()
  await user.click(screen.getByRole('button', { name: 'dashboards.refreshPreview' }))
  const after = mocks.chart.mock.calls.at(-1)?.[0]
  expect(JSON.stringify(after.filters)).toContain('west')
  expect(after.refreshKey).toBe(1)
  expect(mocks.statement).not.toHaveBeenCalled()
})

it('applies a panel to its section and keeps the dashboard draft version', async () => {
  const user = userEvent.setup()
  const section = { id: 'sales', title: 'Sales' }
  dashboardDrafts.set('', board.id, {
    name: 'Draft board', description: '',
    body: { ...board.body, sections: [section], panels: [{ ...board.body.panels[0], section: section.id }] },
    baseVersion: 2,
  })
  mount()
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.mobileConfig' })
  await user.click(within(tabs).getByRole('tab', { name: 'dashboards.tabContent' }))
  const title = screen.getByPlaceholderText('dashboards.panelTitlePlaceholder')
  await user.clear(title)
  await user.type(title, 'Updated totals')
  await user.click(screen.getByRole('button', { name: 'dashboards.savePanel' }))

  await screen.findByRole('heading', { name: 'Dashboard draft' })
  expect(dashboardDrafts.getPanel('', board.id, 'panel')).toBeNull()
  expect(dashboardDrafts.get('', board.id)).toMatchObject({
    name: 'Draft board', baseVersion: 2,
    body: { sections: [section], panels: [{ id: 'panel', section: section.id, title: 'Updated totals' }] },
  })
})

it('supports arrows and Home/End for tabs in a 1024px container and keeps hidden panels out of interaction', async () => {
  mocks.width = 1024
  const user = userEvent.setup()
  mount()
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.exploreEdit' })
  const preview = within(tabs).getByRole('tab', { name: 'dashboards.mobilePreview' })
  await user.click(preview)
  await user.keyboard('{Home}')
  expect(within(tabs).getByRole('tab', { name: 'dashboards.mobileFields' }).getAttribute('aria-selected')).toBe('true')
  expect(document.getElementById('wb-explore-preview')?.hidden).toBe(true)
  expect(document.getElementById('wb-explore-preview')?.hasAttribute('inert')).toBe(true)
  expect(document.getElementById('wb-explore-fields')?.hidden).toBe(false)
  await user.keyboard('{End}')
  expect(within(tabs).getByRole('tab', { name: 'dashboards.mobileConfig' }).getAttribute('aria-selected')).toBe('true')
  expect(document.getElementById('wb-explore-fields')?.hidden).toBe(true)
  expect(document.getElementById('wb-explore-config')?.hidden).toBe(false)
  expect(screen.getByRole('tablist', { name: 'dashboards.mobileConfig' })).toBeTruthy()
})

it('resizes both side panels and restores their visibility, widths and title draft after canvas focus', async () => {
  const user = userEvent.setup()
  mount()
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.mobileConfig' })
  await user.click(within(tabs).getByRole('tab', { name: 'dashboards.tabContent' }))
  const title = screen.getByPlaceholderText('dashboards.panelTitlePlaceholder')
  await user.clear(title)
  await user.type(title, 'Canvas draft')
  const fields = screen.getByRole('separator', { name: 'dashboards.mobileFields' })
  const config = screen.getByRole('separator', { name: 'dashboards.mobileConfig' })
  fireEvent.keyDown(fields, { key: 'ArrowRight' })
  fireEvent.keyDown(config, { key: 'ArrowLeft' })
  expect(fields).toHaveAttribute('aria-valuenow', '236')
  expect(config).toHaveAttribute('aria-valuenow', '296')
  fireEvent.pointerDown(fields, { button: 0, clientX: 100 })
  fireEvent.pointerMove(window, { clientX: 140 })
  fireEvent.pointerUp(window)
  fireEvent.pointerDown(config, { button: 0, clientX: 300 })
  fireEvent.pointerMove(window, { clientX: 260 })
  fireEvent.pointerUp(window)
  expect(fields).toHaveAttribute('aria-valuenow', '276')
  expect(config).toHaveAttribute('aria-valuenow', '336')
  const preview = screen.getByTestId('preview-result')
  await user.click(screen.getByRole('button', { name: 'dashboards.mobileFields' }))
  expect(document.getElementById('wb-explore-fields')).toHaveAttribute('hidden')
  expect(document.getElementById('wb-explore-fields')).toHaveAttribute('inert')
  await user.click(screen.getByRole('button', { name: 'dashboards.focusCanvas' }))
  expect(screen.getByRole('button', { name: 'dashboards.exitFocusCanvas' })).toHaveAttribute('aria-pressed', 'true')
  expect(screen.queryByRole('separator')).toBeNull()
  expect(document.getElementById('wb-explore-config')).toHaveAttribute('inert')
  expect(screen.getByTestId('preview-result')).toBe(preview)
  expect(localStorage.getItem('wb.pane.explore.fields')).toBe('0')
  expect(localStorage.getItem('wb.pane.explore.config')).toBe('1')
  await user.click(screen.getByRole('button', { name: 'dashboards.exitFocusCanvas' }))
  expect(screen.getByRole('button', { name: 'dashboards.mobileFields' })).toHaveAttribute('aria-expanded', 'false')
  expect(screen.getByRole('button', { name: 'dashboards.mobileConfig' })).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByPlaceholderText('dashboards.panelTitlePlaceholder')).toBe(title)
  expect(title).toHaveValue('Canvas draft')
  expect(dashboardDrafts.getPanel('', board.id, 'panel')?.form.title).toBe('Canvas draft')
  await user.click(screen.getByRole('button', { name: 'dashboards.mobileFields' }))
  expect(screen.getByRole('separator', { name: 'dashboards.mobileFields' })).toHaveAttribute('aria-valuenow', '276')
  expect(screen.getByRole('separator', { name: 'dashboards.mobileConfig' })).toHaveAttribute('aria-valuenow', '336')
  fireEvent.doubleClick(screen.getByRole('separator', { name: 'dashboards.mobileConfig' }))
  expect(screen.getByRole('separator', { name: 'dashboards.mobileConfig' })).toHaveAttribute('aria-valuenow', '280')
})

it('keeps the preview and configuration draft mounted across narrow tabs, focus and container expansion', async () => {
  mocks.width = 1024
  const user = userEvent.setup()
  mount()
  const tabs = await screen.findByRole('tablist', { name: 'dashboards.exploreEdit' })
  const preview = screen.getByTestId('preview-result')
  await user.click(within(tabs).getByRole('tab', { name: 'dashboards.mobileConfig' }))
  await user.click(within(screen.getByRole('tablist', { name: 'dashboards.mobileConfig' })).getByRole('tab', { name: 'dashboards.tabContent' }))
  const title = screen.getByPlaceholderText('dashboards.panelTitlePlaceholder')
  await user.clear(title)
  await user.type(title, 'Narrow draft')
  await user.click(screen.getByRole('button', { name: 'dashboards.focusCanvas' }))
  expect(screen.queryByRole('tablist', { name: 'dashboards.exploreEdit' })).toBeNull()
  expect(screen.getByTestId('preview-result')).toBe(preview)
  await user.click(screen.getByRole('button', { name: 'dashboards.exitFocusCanvas' }))
  expect(screen.getByRole('tab', { name: 'dashboards.mobileConfig' })).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByPlaceholderText('dashboards.panelTitlePlaceholder')).toBe(title)
  expect(title).toHaveValue('Narrow draft')
  await user.click(screen.getByRole('tab', { name: 'dashboards.mobileFields' }))
  expect(title.closest('#wb-explore-config')).toHaveAttribute('inert')
  act(() => { mocks.observers.forEach((callback) => callback([{ contentRect: { width: 1440 } }])) })
  expect(screen.queryByRole('tablist', { name: 'dashboards.exploreEdit' })).toBeNull()
  expect(screen.getAllByRole('separator')).toHaveLength(2)
  expect(screen.getByPlaceholderText('dashboards.panelTitlePlaceholder')).toBe(title)
  expect(screen.getByTestId('preview-result')).toBe(preview)
})

it('reserves at least 420px for the canvas and restores constrained widths after focus', async () => {
  mocks.width = 1100
  localStorage.setItem('wb.pane.width:explore.fields', '340')
  localStorage.setItem('wb.pane.width:explore.config', '400')
  const user = userEvent.setup()
  mount()
  await screen.findByTestId('preview-result')
  const widths = () => screen.getAllByRole('separator').map((handle) => Number(handle.getAttribute('aria-valuenow')))
  const before = widths()
  expect(before[0] + before[1] + 16 + 420).toBeLessThanOrEqual(1100)
  await user.click(screen.getByRole('button', { name: 'dashboards.focusCanvas' }))
  await user.click(screen.getByRole('button', { name: 'dashboards.exitFocusCanvas' }))
  expect(widths()).toEqual(before)
  expect(localStorage.getItem('wb.pane.width:explore.fields')).toBe('340')
  expect(localStorage.getItem('wb.pane.width:explore.config')).toBe('400')
})

it('shows available dataset sources directly without exposing datasets lacking query permission', async () => {
  const user = userEvent.setup()
  mount(false)
  const choose = await screen.findByRole('dialog')
  await user.click(within(choose).getByRole('button', { name: /dashboards.sourceDataset/ }))
  const dialog = screen.getByRole('dialog')
  expect(within(dialog).getAllByRole('heading')).toHaveLength(1)
  await user.click(within(dialog).getByRole('combobox', { name: 'dashboards.dataset' }))
  expect(await screen.findByRole('option', { name: 'Orders' })).toBeTruthy()
  expect(screen.queryByRole('option', { name: 'Denied' })).toBeNull()
  await user.click(screen.getByRole('option', { name: 'Orders' }))
  await user.click(within(dialog).getByRole('button', { name: 'dashboards.apply' }))
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(mocks.datasets).toHaveBeenCalledWith({ home: '', pageSize: 100 })
  await waitFor(() => expect(mocks.shape).toHaveBeenCalledWith('orders', { group: '', expressions: true }))
})

it('keeps the source SQL dialog draft while resizing a narrow container without premature execution', async () => {
  mocks.width = 1024
  const user = userEvent.setup()
  mount(false)
  const choose = await screen.findByRole('dialog')
  await user.click(within(choose).getByRole('button', { name: /dashboards.sourceSQL/ }))
  const dialog = screen.getByRole('dialog')
  expect(within(dialog).getAllByRole('heading')).toHaveLength(1)
  const sql = within(dialog).getByRole('textbox', { name: 'dashboards.statement' })
  await user.selectOptions(within(dialog).getByLabelText('datasets.askDomain'), 'commerce')
  await user.type(sql, 'select amount from orders')
  expect(dashboardDrafts.getPanel('', board.id, 'new')?.source).toMatchObject({ sql: 'select amount from orders', domainId: 'commerce' })
  act(() => { mocks.observers.forEach((callback) => callback([{ contentRect: { width: 1440 } }])) })
  expect(screen.getByRole('dialog')).toBe(dialog)
  expect(within(dialog).getByRole('textbox', { name: 'dashboards.statement' })).toBe(sql)
  expect(sql).toHaveValue('select amount from orders')
  act(() => { mocks.observers.forEach((callback) => callback([{ contentRect: { width: 1024 } }])) })
  expect(sql).toHaveValue('select amount from orders')
  expect(mocks.statement).not.toHaveBeenCalled()
  await user.click(within(dialog).getByRole('button', { name: 'dashboards.apply' }))
  await waitFor(() => expect(mocks.statement).toHaveBeenCalledWith('select amount from orders', '', 'commerce'))
  expect(screen.queryByRole('dialog')).toBeNull()
})

it('runs SQL over a standalone dataset with the default empty domain', async () => {
  const user = userEvent.setup()
  mount(false)
  await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /dashboards.sourceSQL/ }))
  const dialog = screen.getByRole('dialog')
  expect(within(dialog).getByLabelText('datasets.askDomain')).toHaveValue('')
  expect(within(dialog).getByRole('option', { name: 'datasets.askWithoutDomain' })).toBeVisible()
  expect(within(dialog).queryByText('datasets.askDomainRequired')).toBeNull()
  const sql = 'select amount from standalone_orders'
  await user.type(within(dialog).getByRole('textbox', { name: 'dashboards.statement' }), sql)
  await user.click(within(dialog).getByRole('button', { name: 'dashboards.apply' }))
  await waitFor(() => expect(mocks.statement).toHaveBeenCalledWith(sql, '', undefined))
})
