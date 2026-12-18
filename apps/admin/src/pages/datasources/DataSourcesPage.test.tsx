import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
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
vi.mock('@console/components/sql/SQLEditor', () => ({ default: () => <textarea aria-label="SQL editor" /> }))

afterEach(() => {
  vi.unstubAllGlobals()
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
