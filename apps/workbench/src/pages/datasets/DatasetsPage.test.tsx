/// <reference types="node" />
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import postcss from 'postcss'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import type { Dataset, DatasetColumn } from '@console/types'
import { workbenchApi as api } from '@console/lib/api'
import { I18nProvider } from '@console/i18n'
import { DatasetsPage } from './DatasetsPage'
import { DatasetSQLPage } from './DatasetSQLPage'
import { dashboardDrafts } from '../../state/dashboardDraft'
import { emptyForm } from '../dashboards/model/dashboard'

const access = vi.hoisted(() => ({ canEdit: false }))
vi.mock('../../state/space', () => ({
  useSpace: () => ({ ...access, homeKey: 'team', href: (path: string) => `/s/team${path}` }),
  useSpaceOrNull: () => ({ homeKey: 'team' }),
}))
vi.mock('@console/components/sql/SQLWorkbench', () => ({
  SQLWorkbench: ({ target, backLink, openRun, catalog, scopeNotice, canRun, initialSQL }: {
    initialSQL: string
    backLink?: React.ReactNode; target: React.ReactNode; openRun: (id: string) => void
    catalog: (insert: (text: string) => void) => React.ReactNode; scopeNotice?: React.ReactNode; canRun: boolean
  }) =>
    <>{backLink}<h1>SQL workspace</h1>{target}<button type="button" onClick={() => openRun('run-1')}>Open a run</button>
      <button type="button" disabled={!canRun}>Run</button>{scopeNotice}<pre>{initialSQL}</pre>
      <aside aria-label="SQL catalog">{catalog(() => {})}</aside></>,
}))
const column = (name: string): DatasetColumn => ({ name, labels: { en: name }, description: { en: `${name} description` }, dataType: 'number', nativeType: 'numeric', expression: '', dimension: true, filterable: true, aggregatable: true, temporal: false, format: {}, position: 0 })
const dataset: Dataset = {
  id: 'orders', slug: 'orders', name: 'Orders', dataSourceId: 'source', dataSourceSlug: 'source', dataSourceName: 'Warehouse',
  kind: 'physical', schema: 'public', table: 'orders', statement: '', description: 'Order facts', defaultLocale: 'en', enabled: true, restricted: false,
  version: 1, columnCount: 2, measureCount: 1, columns: [column('Amount'), column('Cost')], measures: [{ name: 'Revenue', expression: 'SUM(amount)', labels: {}, description: {}, position: 0 }], createdAt: '', updatedAt: '',
  canQuery: true,
}
const second = { ...dataset, id: 'customers', slug: 'customers', name: 'Customers' }

beforeEach(() => {
  access.canEdit = false
  dashboardDrafts.discard('team', 'sales')
  localStorage.clear()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 })
  vi.spyOn(api, 'listDatasetDomains').mockResolvedValue({ items: [], standaloneCount: 2 })
  vi.spyOn(api, 'listDatasetCatalog').mockImplementation(async ({ q }) => ({
    sections: q ? [] : [{ domainId: '', domainName: '', items: [dataset, second] }], total: q ? 0 : 2, page: 1, pageSize: 20,
  }))
  vi.spyOn(api, 'listDatasets').mockImplementation(async ({ q }) => ({ items: q ? [] : [dataset, second], total: q ? 0 : 2, page: 1, pageSize: 20 }))
  vi.spyOn(api, 'dataset').mockImplementation(async (id) => ({ dataset: id === second.id ? second : dataset }))
  vi.spyOn(api, 'datasetShape').mockResolvedValue({ dataset: {
    name: 'Orders', slug: 'orders', defaultLocale: 'en', columns: [], measures: [],
  } })
})

function mount(path = '/s/team/datasets') {
  const router = createMemoryRouter([
    { path: '/s/team/dashboard/:id/explore', element: <p>Panel editor</p> },
    { path: '/s/team/datasets', element: <DatasetsPage /> },
    { path: '/s/team/datasets/:id', element: <DatasetsPage /> },
    { path: '/s/team/datasets/sql', element: <DatasetSQLPage /> },
  ], { initialEntries: [path] })
  render(<div className="wb-page-host"><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <I18nProvider><RouterProvider router={router} /></I18nProvider>
  </QueryClientProvider></div>)
  return router
}

function mockMixedCatalog() {
  const standalone = Array.from({ length: 5 }, (_, index) => ({ ...dataset, id: `wide-${index}`, slug: `wide_${index}`, name: `Wide table ${index}` }))
  const commerce = Array.from({ length: 10 }, (_, index) => ({
    ...second, id: `commerce-${index}`, slug: `commerce_${index}`, name: `Commerce table ${index}`, domainId: 'commerce', domainName: 'Commerce',
  }))
  const sections = [
    { domainId: 'commerce', domainName: 'Commerce', items: commerce },
    { domainId: '', domainName: '', items: standalone },
  ]
  const forScope = (domainId?: string) => domainId === undefined ? sections : sections.filter((section) => section.domainId === domainId)
  vi.mocked(api.listDatasetDomains).mockResolvedValue({ items: [{ id: 'commerce', name: 'Commerce', datasetCount: 10, description: '', kind: 'single' }], standaloneCount: 5 })
  vi.mocked(api.listDatasetCatalog).mockImplementation(async ({ domainId }) => {
    const scoped = forScope(domainId)
    return { sections: scoped, total: scoped.reduce((total, section) => total + section.items.length, 0), page: 1, pageSize: 20 }
  })
  vi.mocked(api.listDatasets).mockImplementation(async ({ domainId }) => {
    const items = forScope(domainId).flatMap((section) => section.items)
    return { items, total: items.length, page: 1, pageSize: 40 }
  })
  vi.mocked(api.dataset).mockImplementation(async (id) => ({ dataset: [...commerce, ...standalone].find((item) => item.id === id)! }))
}

it('moves from field details to SQL and restores the selection without running a query', async () => {
  const ask = vi.spyOn(api, 'askPanel')
  const submit = vi.spyOn(api, 'submitSQLRun')
  vi.mocked(api.datasetShape).mockResolvedValue({ dataset: {
    name: 'Orders', slug: 'orders', defaultLocale: 'en', measures: [],
    columns: [{ name: 'Amount', type: 'number', aggregate: true, show: true, filter: false, time: false }],
  } })
  const router = mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  fireEvent.click(await within(inspector).findByRole('button', { name: /^Amount/ }))
  fireEvent.click(await screen.findByRole('button', { name: 'Use as measure' }))
  const sql = 'SELECT SUM("Amount") AS "sum_Amount" FROM "orders"'
  expect(await screen.findByText(sql)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Add to dashboard' })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Open in SQL' }))
  expect(await screen.findByRole('heading', { name: 'SQL workspace' })).toBeVisible()
  expect(await screen.findByText(sql)).toBeVisible()
  await act(() => router.navigate(-1))
  expect(await screen.findByRole('tab', { name: 'Analyze' })).toHaveAttribute('aria-selected', 'true')
  expect(await screen.findByText(sql)).toBeInTheDocument()
  await act(() => router.navigate(1))
  fireEvent.click(await screen.findByRole('link', { name: 'Back to datasets' }))
  expect(await screen.findByRole('tab', { name: 'Analyze' })).toHaveAttribute('aria-selected', 'true')
  expect(await screen.findByText(sql)).toBeInTheDocument()
  expect(ask).not.toHaveBeenCalled()
  expect(submit).not.toHaveBeenCalled()
})

it('has one explicit preview action and does not rerun after adding and removing a condition', async () => {
  vi.mocked(api.datasetShape).mockResolvedValue({ dataset: {
    name: 'Orders', slug: 'orders', defaultLocale: 'en', measures: [],
    columns: [{ name: 'Amount', type: 'number', aggregate: true, show: true, filter: true, time: false }],
  } })
  const ask = vi.spyOn(api, 'askPanel').mockResolvedValue({
    columns: ['row_count'], rows: [[42]], rowCount: 1, elapsedMs: 5, truncated: false,
  })
  mount('/s/team/datasets/orders')
  fireEvent.click(await screen.findByRole('tab', { name: 'Analyze' }))
  const editor = within(await screen.findByRole('region', { name: 'Analyze' }))
  fireEvent.click(await editor.findByRole('button', { name: 'Preview analysis' }))
  expect(await editor.findByText('42')).toBeVisible()
  expect(editor.queryByRole('button', { name: 'Refresh' })).toBeNull()
  fireEvent.click(editor.getByRole('button', { name: 'Refresh preview' }))
  await waitFor(() => expect(ask).toHaveBeenCalledTimes(2))
  fireEvent.click(editor.getByRole('button', { name: 'Add condition' }))
  fireEvent.click(editor.getByRole('button', { name: 'Remove condition' }))
  expect(editor.getByRole('button', { name: 'Preview analysis' })).toBeEnabled()
  expect(editor.queryByText('42')).toBeNull()
  expect(ask).toHaveBeenCalledTimes(2)
})

it('offers direct shard-key conditions and blocks incomplete values before asking', async () => {
  vi.mocked(api.datasetShape).mockResolvedValue({ dataset: {
    name: 'Orders', slug: 'orders', defaultLocale: 'en', measures: [], shardKeys: ['Amount'],
    columns: [{ name: 'Amount', type: 'number', aggregate: true, show: true, filter: true, time: false }],
  } })
  mount('/s/team/datasets/orders')
  fireEvent.click(await screen.findByRole('tab', { name: 'Analyze' }))
  const run = await screen.findByRole('button', { name: 'Preview analysis' })
  expect(run).toBeDisabled()
  fireEvent.click(screen.getByRole('button', { name: 'Set a value for Amount' }))
  const value = screen.getByRole('textbox', { name: 'Value' })
  fireEvent.change(value, { target: { value: '5x' } })
  expect(run).toBeDisabled()
  fireEvent.change(value, { target: { value: '12345' } })
  expect(run).toBeEnabled()
  expect(screen.getByText(/WHERE "Amount" = 12345/)).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Remove condition' }))
  expect(run).toBeDisabled()
})

it('hides query and analysis shortcuts if the dataset can only be inspected', async () => {
  vi.mocked(api.dataset).mockResolvedValue({ dataset: { ...dataset, canQuery: false } })
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  fireEvent.click(await within(inspector).findByRole('button', { name: /^Amount/ }))
  expect(screen.queryByText('Analyze')).toBeNull()
  expect(screen.queryByText('Data definitions')).toBeNull()
  expect(screen.queryByText('Use as measure')).toBeNull()
  expect(api.datasetShape).not.toHaveBeenCalled()
})

it('preserves a new panel already in progress on the chosen dashboard', async () => {
  access.canEdit = true
  const pending = { form: { ...emptyForm('other'), title: 'Unfinished' } }
  dashboardDrafts.setPanel('team', 'sales', 'new', pending)
  vi.spyOn(api, 'listDashboards').mockResolvedValue({ items: [{ id: 'sales', name: 'Sales', groupId: 'team',
    description: '', slug: 'sales', version: 1, panelCount: 1, createdBy: 'owner', updatedAt: '' }], page: 1, total: 1, pageSize: 20 })
  vi.spyOn(api, 'dashboard').mockResolvedValue({ dashboard: {
    id: 'sales', name: 'Sales', groupId: 'team', description: '', slug: 'sales', version: 3, canEdit: true,
    createdBy: 'owner', createdAt: '', updatedAt: '', body: { grid: { columns: 12, rowHeight: 32, gap: 12 }, panels: [],
      sections: [{ id: 'weekly', dataset: 'orders', title: 'Weekly' }] },
  } })
  vi.spyOn(api, 'dashboardDraft').mockResolvedValue({ draft: null })
  const ask = vi.spyOn(api, 'askPanel')
  vi.mocked(api.datasetShape).mockResolvedValue({ dataset: {
    name: 'Orders', slug: 'orders', defaultLocale: 'en', measures: [],
    columns: [{ name: 'Cost', type: 'number', aggregate: true, show: true, filter: false, time: false }],
  } })
  const router = mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  fireEvent.click(await within(inspector).findByRole('button', { name: /^Cost/ }))
  fireEvent.click(await screen.findByRole('button', { name: 'Use as measure' }))
  fireEvent.click(await screen.findByRole('button', { name: 'Add to dashboard' }))
  const dialog = within(screen.getByRole('dialog'))
  fireEvent.change(dialog.getByRole('combobox', { name: 'Choose a dashboard' }), { target: { value: 'existing' } })
  await dialog.findByRole('option', { name: 'Sales' })
  fireEvent.change(dialog.getByRole('combobox', { name: 'Dashboards' }), { target: { value: 'sales' } })
  expect(dialog.getByRole('alert')).toHaveTextContent('unfinished new panel')
  expect(dialog.getByRole('button', { name: 'Open in editor' })).toBeDisabled()
  const group = await dialog.findByRole('combobox', { name: 'Panel group' })
  fireEvent.change(group, { target: { value: 'weekly' } })
  const open = dialog.getByRole('button', { name: 'Open in editor' })
  await waitFor(() => expect(open).toBeEnabled())
  fireEvent.click(open)
  await screen.findByText('Panel editor')
  expect(dashboardDrafts.getPanel('team', 'sales', 'new:weekly')).toMatchObject({ baseVersion: 3, draftVersion: 0 })
  expect(dashboardDrafts.getPanel('team', 'sales', 'new')).toEqual(pending)
  await act(() => router.navigate(-1))
  expect(await screen.findByRole('tab', { name: 'Analyze' })).toHaveAttribute('aria-selected', 'true')
  expect(await screen.findByText('SELECT SUM("Cost") AS "sum_Cost" FROM "orders"')).toBeInTheDocument()
  expect(ask).not.toHaveBeenCalled()
})

it('offers only groups for this dataset and preserves a different group’s work in progress', async () => {
  access.canEdit = true
  const board = { id: 'sales', name: 'Sales', groupId: 'team', description: '', slug: 'sales', version: 1,
    panelCount: 0, createdBy: 'owner', createdAt: '', updatedAt: '', canEdit: true }
  const body = { grid: { columns: 12, rowHeight: 32, gap: 12 }, panels: [] }
  vi.spyOn(api, 'listDashboards').mockResolvedValue({ items: [board], page: 1, total: 1, pageSize: 20 })
  vi.spyOn(api, 'dashboard').mockResolvedValue({ dashboard: { ...board, body } })
  vi.spyOn(api, 'dashboardDraft').mockResolvedValue({ draft: null })
  dashboardDrafts.set('team', 'sales', { name: 'Sales', description: '', baseVersion: 1, body: { ...body, sections: [
    { id: 'weekly', dataset: 'orders', title: 'Weekly' }, { id: 'year', dataset: 'orders', title: 'Annual' },
    { id: 'customers', dataset: 'customers', title: 'Customer groups' },
  ] } })
  const pending = { form: { ...emptyForm('orders'), title: 'Pending' } }
  dashboardDrafts.setPanel('team', 'sales', 'new:year', pending)
  const router = mount('/s/team/datasets/orders')
  fireEvent.click(await screen.findByRole('tab', { name: 'Analyze' }))
  fireEvent.click(await screen.findByRole('button', { name: 'Add to dashboard' }))
  const dialog = within(screen.getByRole('dialog'))
  fireEvent.change(dialog.getByRole('combobox', { name: 'Choose a dashboard' }), { target: { value: 'existing' } })
  await dialog.findByRole('option', { name: 'Sales' })
  fireEvent.change(dialog.getByRole('combobox', { name: 'Dashboards' }), { target: { value: 'sales' } })
  const group = await dialog.findByRole('combobox', { name: 'Panel group' })
  expect(dialog.queryByText('Customer groups')).toBeNull()
  const open = dialog.getByRole('button', { name: 'Open in editor' })
  fireEvent.change(group, { target: { value: 'year' } })
  expect(open).toBeDisabled()
  fireEvent.change(group, { target: { value: 'weekly' } })
  await waitFor(() => expect(open).toBeEnabled())
  fireEvent.click(open)
  expect(await screen.findByText('Panel editor')).toBeVisible()
  expect(router.state.location.search).toBe('?section=weekly')
  expect(dashboardDrafts.getPanel('team', 'sales', 'new:weekly')?.form.dataset).toBe('orders')
  expect(dashboardDrafts.getPanel('team', 'sales', 'new:year')).toEqual(pending)
  expect(dashboardDrafts.getPanel('team', 'sales', 'new')).toBeNull()
})

it('uses the shared directory row and keeps a track for dataset identity at narrow widths', async () => {
  mount()
  const row = await screen.findByRole('link', { name: /^Orders/ })
  const list = row.closest('.wb-dataset-directory-scroll')!
  const search = screen.getByRole('textbox', { name: 'Search datasets' })
  const directory = dirname(fileURLToPath(import.meta.url))
  const css = postcss.parse(readFileSync(resolve(directory, 'datasets-content.css'), 'utf8'))
  const sharedCss = postcss.parse(readFileSync(resolve(directory, '../../components/resource-directory.css'), 'utf8'))
  const stylesheet = document.createElement('style')
  document.head.append(stylesheet)
  try {
    // jsdom has no layout engine. Read the actual catalog rules on the mounted directory.
    stylesheet.textContent = [...css.nodes, ...sharedCss.nodes].filter(node => node.type === 'rule').join('\n')
    const container = css.nodes.find(node => node.type === 'rule' && node.nodes.some(decl =>
      decl.type === 'decl' && decl.prop === 'container' && decl.value === 'dataset-list / inline-size'))
    expect(container?.type === 'rule' && list.matches(container.selector)).toBe(true)
    expect(search.closest('.resource-directory-tools')).toBeInTheDocument()
    expect(getComputedStyle(search.parentElement!).flexGrow).toBe('1')

    expect(row).toHaveClass('wb-directory-entry')
    expect(getComputedStyle(row).gridTemplateColumns).toBe('16px minmax(0px, 1fr) 12px')
    expect(row.children).toHaveLength(3)
    expect(row.children[1]).toHaveTextContent('Orders')
  } finally {
    stylesheet.remove()
  }
})

it('omits redundant domain filters when the directory only has standalone datasets', async () => {
  mount()
  await screen.findByRole('link', { name: /^Orders/ })
  expect(screen.queryByRole('navigation', { name: 'Dataset filters' })).toBeNull()
  expect(screen.queryByRole('combobox', { name: 'Dataset filters' })).toBeNull()
  expect(screen.queryByRole('heading', { name: 'Standalone datasets' })).toBeNull()
})

it.each([['Commerce', 'commerce'], ['Standalone datasets', '']])('toggles the %s filter off without clearing the search', async (name, domainId) => {
  mockMixedCatalog()
  mount()
  const filters = within(await screen.findByRole('navigation', { name: 'Dataset filters' }))
  const search = screen.getByRole('textbox', { name: 'Search datasets' })
  fireEvent.change(search, { target: { value: 'table' } })
  await waitFor(() => expect(api.listDatasetCatalog).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'table' })))
  const toggle = filters.getByRole('button', { name })
  fireEvent.click(toggle)
  await waitFor(() => expect(api.listDatasetCatalog).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'table', domainId })))
  expect(toggle).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(toggle)
  expect(filters.queryByRole('button', { pressed: true })).toBeNull()
  expect(await screen.findAllByRole('link', { name: /^Wide table/ })).toHaveLength(5)
  expect(screen.getAllByRole('link', { name: /^Commerce table/ })).toHaveLength(10)
  expect(search).toHaveValue('table')
})

it('keeps domain filters in the full directory and scopes details to sibling datasets', async () => {
  mockMixedCatalog()
  mount()
  const filters = await screen.findByRole('navigation', { name: 'Dataset filters' })
  const directory = screen.getByRole('region', { name: 'Dataset directory' })
  expect(within(filters).queryByRole('button', { name: 'All datasets' })).toBeNull()
  expect(within(filters).queryByRole('button', { pressed: true })).toBeNull()
  const standaloneGroup = (await within(directory).findByRole('heading', { name: 'Standalone datasets' })).closest('section')!
  expect(within(standaloneGroup).getAllByRole('link', { name: /^Wide table/ })).toHaveLength(5)
  expect(within(standaloneGroup).queryAllByRole('link', { name: /^Commerce table/ })).toHaveLength(0)
  expect(within(directory).getAllByRole('link', { name: /^Commerce table/ })).toHaveLength(10)

  fireEvent.click(within(directory).getByRole('link', { name: /^Commerce table 0/ }))
  expect(await screen.findByRole('region', { name: 'Dataset' })).toBeVisible()
  expect(await screen.findByRole('heading', { level: 1, name: 'Commerce table 0' })).toBeVisible()
  await waitFor(() => expect(api.listDatasetCatalog).toHaveBeenLastCalledWith(expect.objectContaining({ domainId: 'commerce' })))
  expect(within(directory).getByRole('heading', { name: 'Commerce' })).toBeVisible()
  expect(within(directory).queryByRole('navigation', { name: 'Dataset filters' })).toBeNull()
  expect(await within(directory).findAllByRole('link', { name: /^Commerce table/ })).toHaveLength(10)
  expect(within(directory).queryAllByRole('link', { name: /^Wide table/ })).toHaveLength(0)

  fireEvent.click(within(directory).getByRole('link', { name: 'All datasets' }))
  const indexFilters = await screen.findByRole('navigation', { name: 'Dataset filters' })
  fireEvent.click(within(indexFilters).getByRole('button', { name: 'Standalone datasets' }))
  await waitFor(() => expect(api.listDatasetCatalog).toHaveBeenLastCalledWith(expect.objectContaining({ domainId: '' })))
  expect(await within(directory).findAllByRole('link', { name: /^Wide table/ })).toHaveLength(5)
  expect(within(directory).queryAllByRole('link', { name: /^Commerce table/ })).toHaveLength(0)
  expect(screen.queryByRole('region', { name: 'Dataset' })).toBeNull()

  fireEvent.click(within(directory).getByRole('link', { name: /^Wide table 0/ }))
  expect(await screen.findByRole('heading', { level: 1, name: 'Wide table 0' })).toBeVisible()
  expect(within(directory).getByRole('heading', { name: 'Standalone datasets' })).toBeVisible()
  expect(within(directory).queryByRole('navigation', { name: 'Dataset filters' })).toBeNull()
  expect(await within(directory).findAllByRole('link', { name: /^Wide table/ })).toHaveLength(5)
  expect(within(directory).queryAllByRole('link', { name: /^Commerce table/ })).toHaveLength(0)

  fireEvent.click(within(directory).getByRole('link', { name: 'All datasets' }))
  fireEvent.click(await within(directory).findByRole('button', { name: 'Commerce' }))
  expect(await within(directory).findAllByRole('link', { name: /^Commerce table/ })).toHaveLength(10)
  expect(within(directory).queryAllByRole('link', { name: /^Wide table/ })).toHaveLength(0)
})

it('keeps the SQL catalog and field inspector inside the selected scope', async () => {
  mockMixedCatalog()
  vi.mocked(api.datasetShape).mockResolvedValue({ dataset: {
    name: 'Commerce table 0', slug: 'commerce_0', domainId: 'commerce', defaultLocale: 'en', columns: [], measures: [],
  } })
  const router = mount('/s/team/datasets/sql?dataset=commerce_0')
  const scope = await screen.findByRole('combobox', { name: 'Query scope' })
  const catalog = screen.getByRole('complementary', { name: 'SQL catalog' })
  expect(scope).toHaveValue('commerce')
  expect(await within(catalog).findAllByRole('button', { name: /^Commerce table/ })).toHaveLength(10)
  expect(within(catalog).getByRole('region', { name: 'Fields for Commerce table 0' })).toBeVisible()
  expect(within(catalog).queryByRole('heading', { name: 'Commerce table 0' })).toBeNull()

  fireEvent.change(scope, { target: { value: '' } })
  expect(new URLSearchParams(router.state.location.search).get('domainId')).toBe('')
  await waitFor(() => expect(api.listDatasets).toHaveBeenLastCalledWith(expect.objectContaining({ domainId: '' })))
  expect(await within(catalog).findAllByRole('button', { name: /^Wide table/ })).toHaveLength(5)
  expect(within(catalog).queryAllByRole('button', { name: /^Commerce table/ })).toHaveLength(0)
  expect(within(catalog).queryByRole('region', { name: 'Fields for Commerce table 0' })).toBeNull()
})

it('requires an explicit scope choice when a SQL domain link is stale', async () => {
  mockMixedCatalog()
  const domainId = '77000000-8622-4ecc-a51a-960c29e04cdd'
  const router = mount('/s/team/datasets/sql?domainId=' + domainId)
  const scope = await screen.findByRole('combobox', { name: 'Query scope' })
  expect(await within(scope).findByRole('option', { name: 'Unavailable scope' })).toBeDisabled()
  expect(within(scope).queryByRole('option', { name: domainId })).toBeNull()
  expect(scope).toHaveValue(domainId)
  expect(screen.getByRole('button', { name: 'Run' })).toBeDisabled()
  expect(api.listDatasets).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: 'Use standalone datasets' }))
  expect(new URLSearchParams(router.state.location.search).get('domainId')).toBe('')
  await waitFor(() => expect(api.listDatasets).toHaveBeenLastCalledWith(expect.objectContaining({ domainId: '' })))
  expect(scope).toHaveFocus()
})

it('opens an inline inspector instead of a blocking modal and keeps the directory usable', async () => {
  const router = mount()
  fireEvent.click(await screen.findByRole('link', { name: /^Orders/ }))
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  expect(router.state.location.pathname).toBe('/s/team/datasets/orders')
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(await within(inspector).findByRole('tab', { name: 'Columns' })).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByRole('region', { name: 'Dataset directory' })).toBeVisible()
  const next = await screen.findByRole('button', { name: 'Next dataset' })
  await waitFor(() => expect(next).toBeEnabled())
  fireEvent.click(next)
  await waitFor(() => expect(screen.getByRole('heading', { level: 1, name: 'Customers' })).toBeVisible())
  fireEvent.click(screen.getByRole('button', { name: 'Close' }))
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Dataset' })).toBeNull())
  expect(screen.getByRole('link', { name: /^Customers/ })).toHaveFocus()
})

it('filters declared fields locally and expands their meaning without issuing data queries', async () => {
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  await within(inspector).findByRole('tab', { name: 'Columns' })
  fireEvent.change(within(inspector).getByRole('textbox', { name: 'Find a field…' }), { target: { value: 'Amount' } })
  expect(within(inspector).queryByRole('button', { name: 'Cost' })).toBeNull()
  expect(within(inspector).queryByText('Filterable', { exact: false })).toBeNull()
  fireEvent.click(within(inspector).getByRole('button', { name: 'Amount' }))
  const properties = screen.getByRole('dialog', { name: 'Field properties' })
  expect(within(properties).getByText('Amount description')).toBeVisible()
  expect(within(properties).getByText('Supported actions')).toBeVisible()
  expect(within(properties).getAllByRole('listitem').map((item) => item.textContent)).toEqual(['Group rows', 'Filter data', 'Calculate aggregates'])
  fireEvent.click(within(properties).getByRole('button', { name: 'Close' }))
  within(inspector).getByRole('button', { name: 'Clear' }).focus()
  fireEvent.click(within(inspector).getByRole('button', { name: 'Clear' }))
  expect(within(inspector).getByRole('textbox', { name: 'Find a field…' })).toHaveFocus()
  expect(within(inspector).getByRole('button', { name: 'Cost' })).toBeVisible()
  fireEvent.click(within(inspector).getByRole('tab', { name: 'Measures' }))
  fireEvent.click(within(inspector).getByRole('button', { name: 'Revenue' }))
  expect(within(screen.getByRole('dialog')).getByText('SUM(amount)')).toBeVisible()
  expect(api.dataset).toHaveBeenCalledTimes(1)
})

it('shows nested field identity and time metadata without a schema or format dump', async () => {
  const value = { ...column('received_at'), labels: { en: 'Received time' }, temporal: true,
    format: { kind: 'epoch', unit: 'ms' } }
  const payload = { ...column('events'), dataType: 'map', nativeType: 'MAP<VARCHAR, STRUCT<received_at BIGINT>>',
    key: { ...column(''), dataType: 'text' },
    value: { ...column(''), dataType: 'struct', fields: [value] },
  }
  vi.mocked(api.dataset).mockResolvedValue({ dataset: { ...dataset, columns: [payload], columnCount: 1 } })
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  await within(inspector).findByRole('button', { name: 'events' })
  fireEvent.change(within(inspector).getByRole('textbox', { name: 'Find a field…' }), { target: { value: 'received time' } })
  fireEvent.click(within(inspector).getByRole('button', { name: 'Received time' }))
  const details = within(screen.getByRole('dialog', { name: 'Field properties' }))
  expect(screen.getByRole('dialog').querySelector('.dataset-field-reference code')).toHaveTextContent('events{value}.received_at')
  expect(details.getByText('Received time', { selector: 'dd' })).toBeVisible()
  expect(details.getByText('Timestamp unit')).toBeVisible()
  expect(details.getByText('ms')).toBeVisible()
  expect(inspector.querySelector('pre')).toBeNull()
})

it('finds a measure by its displayed label', async () => {
  vi.mocked(api.dataset).mockResolvedValue({ dataset: {
    ...dataset, measures: [{ ...dataset.measures[0], labels: { en: 'Gross sales' } }],
  } })
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  fireEvent.click(await within(inspector).findByRole('tab', { name: 'Measures' }))
  fireEvent.change(within(inspector).getByRole('textbox', { name: 'Find a field…' }), { target: { value: 'gross sales' } })
  expect(within(inspector).getByRole('button', { name: 'Gross sales' })).toBeVisible()
})

it.each([
  { dataset, filter: 'missing', columnsMessage: 'Nothing matches', measuresMessage: 'Nothing matches' },
  {
    dataset: { ...dataset, columns: [], columnCount: 0, measures: [], measureCount: 0 },
    filter: ' ',
    columnsMessage: 'No columns are declared.',
    measuresMessage: 'No measures are declared.',
  },
])('uses the same empty row for field lists with search "$filter"', async ({ dataset, filter, columnsMessage, measuresMessage }) => {
  vi.mocked(api.dataset).mockResolvedValue({ dataset })
  mount('/s/team/datasets/orders')
  const inspector = within(await screen.findByRole('region', { name: 'Dataset' }))
  const search = await inspector.findByRole('textbox', { name: 'Find a field…' })

  fireEvent.change(search, { target: { value: filter } })
  expect(inspector.getByRole('status')).toHaveClass('dataset-field-empty')
  expect(inspector.getByRole('status')).toHaveTextContent(columnsMessage)

  fireEvent.click(inspector.getByRole('tab', { name: 'Measures' }))
  fireEvent.change(search, { target: { value: filter } })
  expect(inspector.getByRole('status')).toHaveClass('dataset-field-empty')
  expect(inspector.getByRole('status')).toHaveTextContent(measuresMessage)
})

it.each([
  { width: 1440, useDirectory: false, expected: { dataset: 'orders', domainId: 'commerce' } },
  { width: 390, useDirectory: true, expected: { domainId: 'commerce' } },
])('opens SQL once with the visible dataset context at $width pixels', async ({ width, useDirectory, expected }) => {
  const submit = vi.spyOn(api, 'submitSQLRun')
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: width })
  vi.mocked(api.dataset).mockResolvedValue({ dataset: { ...dataset, domainId: 'commerce', domainName: 'Commerce' } })
  vi.mocked(api.listDatasetDomains).mockResolvedValue({ items: [{ id: 'commerce', name: 'Commerce', datasetCount: 1, description: '', kind: 'single' }], standaloneCount: 1 })
  const router = mount('/s/team/datasets/orders')
  await screen.findByRole('heading', { name: 'Orders' })
  if (useDirectory) {
    fireEvent.click(screen.getByRole('button', { name: 'Back to Datasets' }))
    expect(within(screen.getByRole('region', { name: 'Dataset directory' })).getByRole('heading', { name: 'Commerce' })).toBeVisible()
  }
  const openSql = screen.getByRole('link', { name: 'SQL query' })
  expect(openSql).toHaveTextContent('SQL')
  expect(openSql).toHaveAttribute('href', expect.stringContaining('/s/team/datasets/sql?'))
  fireEvent.click(openSql)
  await screen.findByRole('heading', { name: 'SQL workspace' })
  expect(Object.fromEntries(new URLSearchParams(router.state.location.search))).toEqual(expected)
  expect(submit).not.toHaveBeenCalled()
})

it('restores the sidebar search after SQL and the full directory filters after closing', async () => {
  vi.mocked(api.dataset).mockResolvedValue({ dataset: { ...dataset, domainId: 'commerce', domainName: 'Commerce' } })
  vi.mocked(api.datasetShape).mockResolvedValue({ dataset: { name: 'Orders', slug: 'orders', domainId: 'commerce', defaultLocale: 'en', columns: [], measures: [] } })
  vi.mocked(api.listDatasetDomains).mockResolvedValue({ items: [{ id: 'commerce', name: 'Commerce', datasetCount: 1, description: '', kind: 'single' }], standaloneCount: 1 })
  vi.mocked(api.listDatasetCatalog).mockImplementation(async ({ q }) => ({
    sections: q === 'today' ? [] : [{ domainId: 'commerce', domainName: 'Commerce', items: [{ ...dataset, domainId: 'commerce' }] }],
    total: q === 'today' ? 0 : 1,
    page: 1,
    pageSize: 20,
  }))
  const router = mount()
  fireEvent.click(await screen.findByRole('button', { name: /^Commerce/ }))
  fireEvent.change(screen.getByRole('textbox', { name: 'Search datasets' }), { target: { value: 'orders' } })
  fireEvent.click(await screen.findByRole('link', { name: /^Orders/ }))
  await screen.findByRole('heading', { name: 'Orders' })
  expect(screen.getByRole('textbox', { name: 'Search datasets' })).toHaveValue('')
  fireEvent.change(screen.getByRole('textbox', { name: 'Search datasets' }), { target: { value: 'today' } })
  fireEvent.click(screen.getByRole('link', { name: 'SQL query' }))
  fireEvent.click(await screen.findByRole('button', { name: 'Open a run' }))
  expect(new URLSearchParams(router.state.location.search).get('run')).toBe('run-1')
  fireEvent.click(screen.getByRole('link', { name: 'Back to datasets' }))
  expect(await screen.findByRole('heading', { name: 'Orders' })).toBeVisible()
  expect(screen.getByRole('textbox', { name: 'Search datasets' })).toHaveValue('today')
  expect(screen.getByRole('link', { name: 'SQL query' })).toHaveFocus()
  fireEvent.click(screen.getByRole('button', { name: 'Close' }))
  expect(screen.getByRole('textbox', { name: 'Search datasets' })).toHaveValue('orders')
  expect(await screen.findByRole('button', { name: /^Commerce/ })).toHaveAttribute('aria-pressed', 'true')
})

it('server-side directory search does not unmount the selected dataset inspector', async () => {
  mount('/s/team/datasets/orders')
  await screen.findByRole('region', { name: 'Dataset' })
  await screen.findByRole('heading', { level: 1, name: 'Orders' })
  fireEvent.change(screen.getByRole('textbox', { name: 'Search datasets' }), { target: { value: 'missing' } })
  await waitFor(() => expect(api.listDatasetCatalog).toHaveBeenLastCalledWith(expect.objectContaining({ home: 'team', q: 'missing' })))
  expect(screen.getByRole('heading', { level: 1, name: 'Orders' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Next dataset' })).toBeNull()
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
  expect(screen.getByRole('heading', { level: 1, name: 'Datasets' }).closest('.wb-main-head')).toHaveAttribute('data-variant', 'page')
  expect(screen.getByRole('region', { name: 'Dataset directory' })).not.toHaveAttribute('hidden')
  fireEvent.click(screen.getByRole('button', { name: 'Back to content' }))
  expect(inspector).not.toHaveAttribute('hidden')
  expect(screen.getByRole('heading', { level: 1, name: 'Orders' }).closest('.wb-main-head')).toHaveAttribute('data-variant', 'workspace')
  expect(search).toHaveValue('Amount')
  expect(api.dataset).toHaveBeenCalledTimes(1)
})

it('field copy reports success only after clipboard confirmation', async () => {
  const write = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: write } })
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  fireEvent.click(await within(inspector).findByRole('tab', { name: 'About' }))
  const copy = await within(inspector).findByRole('button', { name: 'Copy dataset reference' })
  fireEvent.click(copy)
  await waitFor(() => expect(write).toHaveBeenCalledWith('orders'))
  expect(copy).toHaveAttribute('aria-label', 'Copied')
})
