import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import type { Dataset, DatasetColumn } from '@console/types'
import { workbenchApi as api } from '@console/lib/api'
import { I18nProvider } from '@console/i18n'
import { DatasetsPage } from './DatasetsPage'
import { DatasetSQLPage } from './DatasetSQLPage'

vi.mock('../../state/space', () => ({ useSpace: () => ({ homeKey: 'team', href: (path: string) => `/s/team${path}` }) }))
vi.mock('@console/components/sql/SQLWorkbench', () => ({
  SQLWorkbench: ({ target, openRun }: { target: React.ReactNode; openRun: (id: string) => void }) =>
    <><h1>SQL workspace</h1>{target}<button type="button" onClick={() => openRun('run-1')}>Open a run</button></>,
}))
const column = (name: string): DatasetColumn => ({ name, labels: { en: name }, description: { en: `${name} description` }, dataType: 'number', nativeType: 'numeric', expression: '', dimension: true, filterable: true, aggregatable: true, temporal: false, format: {}, position: 0 })
const dataset: Dataset = {
  id: 'orders', slug: 'orders', name: 'Orders', groupId: 'team', dataSourceId: 'source', dataSourceSlug: 'source', dataSourceName: 'Warehouse',
  kind: 'physical', schema: 'public', table: 'orders', statement: '', description: 'Order facts', defaultLocale: 'en', enabled: true, restricted: false,
  version: 1, columnCount: 2, measureCount: 1, columns: [column('Amount'), column('Cost')], measures: [{ name: 'Revenue', expression: 'SUM(amount)', labels: {}, description: {}, position: 0 }], createdAt: '', updatedAt: '',
  canQuery: true, provenance: { groupName: 'Team', owned: true },
}
const second = { ...dataset, id: 'customers', slug: 'customers', name: 'Customers' }

beforeEach(() => {
  localStorage.clear()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 })
  vi.spyOn(api, 'listDatasetDomains').mockResolvedValue({ items: [], standaloneCount: 2 })
  vi.spyOn(api, 'listDatasets').mockImplementation(async ({ q }) => ({ items: q ? [] : [dataset, second], total: q ? 0 : 2, page: 1, pageSize: 20 }))
  vi.spyOn(api, 'dataset').mockImplementation(async (id) => ({ dataset: id === second.id ? second : dataset }))
  vi.spyOn(api, 'datasetShape').mockResolvedValue({ dataset: {
    name: 'Orders', slug: 'orders', defaultLocale: 'en', columns: [], measures: [],
  } })
})

function mount(path = '/s/team/datasets') {
  const router = createMemoryRouter([
    { path: '/s/team/datasets', element: <DatasetsPage /> },
    { path: '/s/team/datasets/:id', element: <DatasetsPage /> },
    { path: '/s/team/datasets/sql', element: <DatasetSQLPage /> },
  ], { initialEntries: [path] })
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><I18nProvider><RouterProvider router={router} /></I18nProvider></QueryClientProvider>)
  return router
}

it('includes standalone datasets in the full catalog and offers a standalone filter', async () => {
  const inCommerce = { ...second, domainId: 'commerce', domainName: 'Commerce' }
  vi.mocked(api.listDatasetDomains).mockResolvedValue({ items: [{ id: 'commerce', name: 'Commerce', datasetCount: 1, description: '' }], standaloneCount: 1 })
  vi.mocked(api.listDatasets).mockImplementation(async ({ domainId }) => {
    const items = domainId === '' ? [dataset] : domainId === 'commerce' ? [inCommerce] : [inCommerce, dataset]
    return { items, total: items.length, page: 1, pageSize: 20 }
  })
  mount()
  const filters = await screen.findByRole('navigation', { name: 'Dataset filters' })
  expect(within(filters).getByRole('button', { name: 'All datasets' })).toHaveAttribute('aria-pressed', 'true')
  expect(await screen.findByRole('button', { name: /^Orders/ })).toBeVisible()
  expect(screen.getByRole('button', { name: /^Customers/ })).toBeVisible()

  fireEvent.click(within(filters).getByRole('button', { name: /^Standalone datasets/ }))
  await waitFor(() => expect(api.listDatasets).toHaveBeenLastCalledWith(expect.objectContaining({ domainId: '' })))
  expect(await screen.findByRole('button', { name: /^Orders/ })).toBeVisible()
  expect(screen.queryByRole('button', { name: /^Customers/ })).toBeNull()
})

it('opens an inline inspector instead of a blocking modal and keeps the directory usable', async () => {
  const router = mount()
  fireEvent.click(await screen.findByRole('button', { name: /^Orders/ }))
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  expect(router.state.location.pathname).toBe('/s/team/datasets/orders')
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(await within(inspector).findByRole('tab', { name: 'Columns 2' })).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByRole('region', { name: 'Dataset directory' })).toBeVisible()
  fireEvent.click(within(inspector).getByRole('button', { name: 'Next dataset' }))
  await waitFor(() => expect(within(inspector).getByRole('heading', { name: 'Customers' })).toBeVisible())
  fireEvent.click(within(inspector).getByRole('button', { name: 'Close' }))
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Dataset' })).toBeNull())
  expect(screen.getByRole('button', { name: /^Customers/ })).toHaveFocus()
})

it('filters declared fields locally and expands their meaning without issuing data queries', async () => {
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  await within(inspector).findByRole('tab', { name: 'Columns 2' })
  fireEvent.change(within(inspector).getByRole('textbox', { name: 'Find a field…' }), { target: { value: 'Amount' } })
  expect(within(inspector).queryByRole('button', { name: 'Cost' })).toBeNull()
  expect(within(inspector).queryByText('Filterable', { exact: false })).toBeNull()
  fireEvent.click(within(inspector).getByRole('button', { name: 'Amount' }))
  expect(within(inspector).getByText('Amount description')).toBeVisible()
  expect(within(inspector).getByText('dimension · Filterable · aggregatable')).toBeVisible()
  within(inspector).getByRole('button', { name: 'Clear' }).focus()
  fireEvent.click(within(inspector).getByRole('button', { name: 'Clear' }))
  expect(within(inspector).getByRole('textbox', { name: 'Find a field…' })).toHaveFocus()
  expect(within(inspector).getByRole('button', { name: 'Cost' })).toBeVisible()
  fireEvent.click(within(inspector).getByRole('tab', { name: 'Measures 1' }))
  expect(within(inspector).getByText('SUM(amount)')).toBeVisible()
  expect(api.dataset).toHaveBeenCalledTimes(1)
})

it('finds a measure by its displayed label', async () => {
  vi.mocked(api.dataset).mockResolvedValue({ dataset: {
    ...dataset, measures: [{ ...dataset.measures[0], labels: { en: 'Gross sales' } }],
  } })
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  fireEvent.click(await within(inspector).findByRole('tab', { name: 'Measures 1' }))
  fireEvent.change(within(inspector).getByRole('textbox', { name: 'Find a field…' }), { target: { value: 'gross sales' } })
  expect(within(inspector).getByRole('button', { name: 'Gross sales' })).toBeVisible()
})

it.each([
  { width: 1440, useDirectory: false, expected: { dataset: 'orders', domainId: 'commerce' } },
  { width: 390, useDirectory: true, expected: { domainId: 'commerce' } },
])('opens SQL once with the visible dataset context at $width pixels', async ({ width, useDirectory, expected }) => {
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: width })
  vi.mocked(api.dataset).mockResolvedValue({ dataset: { ...dataset, domainId: 'commerce', domainName: 'Commerce' } })
  vi.mocked(api.listDatasetDomains).mockResolvedValue({ items: [{ id: 'commerce', name: 'Commerce', datasetCount: 1, description: '' }], standaloneCount: 1 })
  const router = mount('/s/team/datasets/orders')
  await screen.findByRole('heading', { name: 'Orders' })
  if (useDirectory) {
    fireEvent.click(screen.getByRole('button', { name: 'Back to Datasets' }))
    fireEvent.click(await screen.findByRole('button', { name: /^Commerce/ }))
  }
  fireEvent.click(screen.getByRole('button', { name: 'SQL query' }))
  await screen.findByRole('heading', { name: 'SQL workspace' })
  expect(Object.fromEntries(new URLSearchParams(router.state.location.search))).toEqual(expected)
})

it('returns from a SQL run to the same dataset and directory filters', async () => {
  vi.mocked(api.listDatasetDomains).mockResolvedValue({ items: [{ id: 'commerce', name: 'Commerce', datasetCount: 1, description: '' }], standaloneCount: 1 })
  const router = mount('/s/team/datasets/orders')
  await screen.findByRole('heading', { name: 'Orders' })
  fireEvent.click(await screen.findByRole('button', { name: /^Commerce/ }))
  fireEvent.change(screen.getByRole('textbox', { name: 'Search datasets' }), { target: { value: 'today' } })
  fireEvent.click(screen.getByRole('button', { name: 'SQL query' }))
  fireEvent.click(await screen.findByRole('button', { name: 'Open a run' }))
  expect(new URLSearchParams(router.state.location.search).get('run')).toBe('run-1')
  fireEvent.click(screen.getByRole('link', { name: 'Back to datasets' }))
  expect(await screen.findByRole('heading', { name: 'Orders' })).toBeVisible()
  expect(screen.getByRole('textbox', { name: 'Search datasets' })).toHaveValue('today')
  expect(await screen.findByRole('button', { name: /^Commerce/ })).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByRole('button', { name: 'SQL query' })).toHaveFocus()
})

it('server-side directory search does not unmount the selected dataset inspector', async () => {
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  await within(inspector).findByRole('heading', { name: 'Orders' })
  fireEvent.change(screen.getByRole('textbox', { name: 'Search datasets' }), { target: { value: 'missing' } })
  await waitFor(() => expect(api.listDatasets).toHaveBeenLastCalledWith(expect.objectContaining({ home: 'team', q: 'missing' })))
  expect(within(inspector).getByRole('heading', { name: 'Orders' })).toBeVisible()
  expect(within(inspector).getByRole('button', { name: 'Next dataset' })).toBeDisabled()
})

it('resizes and collapses the directory without replacing the selected field inspector', async () => {
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  const search = await within(inspector).findByRole('textbox', { name: 'Find a field…' })
  fireEvent.change(search, { target: { value: 'Amount' } })
  const separator = screen.getByRole('separator', { name: 'Resize Dataset directory' })
  expect(separator).toHaveAttribute('aria-valuenow', '320')
  fireEvent.keyDown(separator, { key: 'ArrowRight' })
  expect(separator).toHaveAttribute('aria-valuenow', '336')
  fireEvent.click(screen.getByRole('button', { name: 'Hide Datasets' }))
  expect(screen.queryByRole('region', { name: 'Dataset directory' })).toBeNull()
  expect(search).toHaveValue('Amount')
  fireEvent.click(screen.getByRole('button', { name: 'Show Datasets' }))
  expect(screen.getByRole('separator')).toHaveAttribute('aria-valuenow', '336')
  expect(within(inspector).getByRole('textbox', { name: 'Find a field…' })).toBe(search)
})

it('returns to the directory on narrow screens without unmounting field state', async () => {
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 390 })
  const router = mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  const search = await within(inspector).findByRole('textbox', { name: 'Find a field…' })
  fireEvent.change(search, { target: { value: 'Amount' } })
  fireEvent.click(screen.getByRole('button', { name: 'Back to Datasets' }))
  expect(router.state.location.pathname).toBe('/s/team/datasets/orders')
  expect(inspector).toHaveAttribute('hidden')
  expect(screen.getByRole('region', { name: 'Dataset directory' })).not.toHaveAttribute('hidden')
  fireEvent.click(screen.getByRole('button', { name: 'Back to content' }))
  expect(inspector).not.toHaveAttribute('hidden')
  expect(search).toHaveValue('Amount')
  expect(api.dataset).toHaveBeenCalledTimes(1)
})

it('field copy reports success only after clipboard confirmation', async () => {
  const write = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: write } })
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  const copy = await within(inspector).findByRole('button', { name: 'Copy dataset reference' })
  fireEvent.click(copy)
  await waitFor(() => expect(write).toHaveBeenCalledWith('orders'))
  expect(copy).toHaveAttribute('aria-label', 'Copied')
})
