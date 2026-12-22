import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { ToastProvider } from '@console/state/toast'
import type { DataSource } from '@console/types'
import { DataSourcesPage } from './DataSourcesPage'
import { DataSourceSQLPage } from './DataSourceSQLPage'

const access = vi.hoisted(() => ({ canQuery: true }))
vi.mock('@console/state/auth', () => ({
  useAuth: () => ({ can: (permission: string) => permission !== 'data:datasources:query' || access.canQuery }),
}))
vi.mock('@console/components/sql/SQLEditor', () => ({
  default: ({ value, onChange }: { value: string; onChange: (sql: string) => void }) =>
    <textarea aria-label="SQL editor" value={value} onChange={event => onChange(event.target.value)} />,
}))

afterEach(() => {
  vi.unstubAllGlobals()
  document.documentElement.style.removeProperty('--layout-column-count')
  localStorage.clear()
})

const source: DataSource = {
  id: 'source/warehouse', slug: 'warehouse', name: 'Warehouse', engine: 'postgresql', host: 'localhost',
  port: 5432, database: 'warehouse', catalog: '', username: 'reader', params: {}, enabled: true,
  restricted: false, version: 1, passwordHint: '', hasPassword: false, createdAt: '', updatedAt: '',
}

function mount(canQuery = true) {
  access.canQuery = canQuery
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  localStorage.setItem('facetivo.locale', 'en')
  vi.spyOn(api, 'listDataSources').mockResolvedValue({ items: [source], total: 1, page: 1, pageSize: 20 })
  vi.spyOn(api, 'dialects').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'dataSource').mockResolvedValue({ dataSource: source })
  vi.spyOn(api, 'sqlCatalog').mockResolvedValue({ items: [] })
  const router = createMemoryRouter([
    { path: '/datasources', element: <DataSourcesPage /> },
    { path: '/datasources/:dataSourceId/sql', element: <DataSourceSQLPage /> },
  ], { initialEntries: ['/datasources?q=warehouse&page=2'] })
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <I18nProvider><ToastProvider><RouterProvider router={router} /></ToastProvider></I18nProvider>
  </QueryClientProvider>)
  return router
}

it('links to the SQL editor without executing and preserves the return filters', async () => {
  const submit = vi.spyOn(api, 'submitSQLRun')
  const router = mount()
  const openSql = await screen.findByRole('link', { name: /Open SQL editor · Warehouse/ })
  expect(openSql).toHaveTextContent('SQL')
  expect(openSql).toHaveAttribute('href', '/datasources/source%2Fwarehouse/sql')
  const user = userEvent.setup()
  await user.click(openSql)
  expect(await screen.findByRole('textbox', { name: 'SQL editor' })).toBeVisible()
  expect(router.state.location.pathname).toBe('/datasources/source%2Fwarehouse/sql')
  expect(router.state.location.state).toEqual({ dataSourceListSearch: 'q=warehouse&page=2' })
  expect(submit).not.toHaveBeenCalled()
  await user.click(screen.getByRole('link', { name: 'Back to datasources' }))
  expect(await screen.findByRole('link', { name: /Open SQL editor · Warehouse/ })).toHaveFocus()
  expect(router.state.location.search).toBe('?q=warehouse&page=2')
})

it('hides the SQL entry when the connection cannot be queried', async () => {
  mount(false)
  await screen.findByText('Warehouse')
  expect(screen.queryByRole('link', { name: /Open SQL editor/ })).not.toBeInTheDocument()
})

it('keeps long names intact when filtering, selecting and inserting catalog entries', async () => {
  const user = userEvent.setup()
  const table = 'ads_marketing_target_revenue_analysis_di'
  const column = 'marketing_conversion_revenue_analysis_result'
  mount()
  vi.mocked(api.sqlCatalog)
    .mockResolvedValueOnce({ items: [{ name: 'public' }] })
    .mockResolvedValueOnce({ items: [{ schema: 'public', name: table }, { schema: 'public', name: 'ads_daily' }] })
    .mockResolvedValueOnce({ items: [{ name: column, type: 'BIGINT' }] })
  await user.click(await screen.findByRole('link', { name: /Open SQL editor/ }))
  const row = await screen.findByRole('button', { name: table })
  await user.type(screen.getByRole('textbox', { name: 'Filter tables' }), 'revenue_analysis')
  expect(screen.queryByRole('button', { name: 'ads_daily' })).not.toBeInTheDocument()
  await user.click(row)
  expect(row).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByRole('heading', { name: table })).toHaveTextContent(table)
  const field = await screen.findByRole('button', { name: column })
  const editor = await screen.findByRole('textbox', { name: 'SQL editor' })
  await user.click(screen.getByRole('button', { name: 'Insert name' }))
  expect(editor).toHaveValue(`"public"."${table}"`)
  await user.clear(editor)
  await user.click(field)
  expect(editor).toHaveValue(`"${column}"`)
})

it('fits both SQL panels to the grid, restoring widths and the draft as space returns', async () => {
  const user = userEvent.setup()
  vi.stubGlobal('innerWidth', 1440)
  document.documentElement.style.setProperty('--layout-column-count', '24')
  let resize: (width: number) => void
  vi.stubGlobal('ResizeObserver', class {
    constructor(private callback: (entries: { contentRect: { width: number } }[]) => void) {}
    observe(element: HTMLElement) {
      if (element.matches('.sql-workbench-body')) resize = width => this.callback([{ contentRect: { width } }])
    }
    disconnect() {}
  })
  mount()
  vi.spyOn(api, 'listSQLRuns').mockResolvedValue({ items: [] })
  await user.click(await screen.findByRole('link', { name: /Open SQL editor/ }))
  const editor = await screen.findByRole('textbox', { name: 'SQL editor' })
  await user.type(editor, 'SELECT 42')
  const catalog = () => screen.getByRole('separator', { name: 'Resize Catalog' })
  const history = () => screen.getByRole('separator', { name: 'Resize My queries' })
  const height = screen.getByRole('separator', { name: 'SQL editor height' })
  expect(height).toHaveAttribute('aria-orientation', 'horizontal')
  expect(catalog()).toHaveAttribute('aria-controls', screen.getByRole('complementary', { name: 'Catalog' }).id)
  fireEvent.pointerDown(catalog(), { button: 0, pointerId: 1, clientX: 540 })
  fireEvent.pointerMove(window, { pointerId: 1, clientX: 666 })
  fireEvent.pointerUp(window, { pointerId: 1 })
  await user.click(screen.getByRole('button', { name: 'My queries' }))
  fireEvent.keyDown(history(), { key: 'ArrowLeft' })
  fireEvent.keyDown(height, { key: 'ArrowUp' })
  expect(catalog()).toHaveAttribute('aria-valuenow', '360')
  expect(history()).toHaveAttribute('aria-valuenow', '300')
  expect(height).toHaveAttribute('aria-valuenow', '40')

  act(() => resize(872))
  expect(catalog()).toHaveAttribute('aria-valuenow', '240')
  expect(history()).toHaveAttribute('aria-valuenow', '240')
  act(() => resize(1072))
  expect(catalog()).toHaveAttribute('aria-valuenow', '360')
  expect(history()).toHaveAttribute('aria-valuenow', '300')
  act(() => resize(712))
  expect(screen.queryByRole('separator', { name: 'Resize Catalog' })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Catalog' }))
  expect(screen.queryByRole('separator', { name: 'Resize My queries' })).toBeNull()
  fireEvent.doubleClick(catalog())
  fireEvent.doubleClick(height)
  expect(catalog()).toHaveAttribute('aria-valuenow', '240')
  expect(height).toHaveAttribute('aria-valuenow', '42')
  act(() => resize(500))
  expect(screen.queryByRole('separator', { name: 'Resize Catalog' })).toBeNull()
  expect(editor).toHaveValue('SELECT 42')
})
