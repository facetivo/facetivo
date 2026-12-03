/// <reference types="node" />
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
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

vi.mock('../../state/space', () => ({ useSpace: () => ({ homeKey: 'team', href: (path: string) => `/s/team${path}` }) }))
vi.mock('@console/components/sql/SQLWorkbench', () => ({
  SQLWorkbench: ({ target, backLink, openRun, catalog }: { backLink?: React.ReactNode; target: React.ReactNode; openRun: (id: string) => void; catalog: (insert: (text: string) => void) => React.ReactNode }) =>
    <>{backLink}<h1>SQL workspace</h1>{target}<button type="button" onClick={() => openRun('run-1')}>Open a run</button>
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
  vi.mocked(api.listDatasetDomains).mockResolvedValue({ items: [{ id: 'commerce', name: 'Commerce', datasetCount: 10, description: '' }], standaloneCount: 5 })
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

it('keeps catalog headers and rows on the same tracks as the dataset pane narrows', async () => {
  mount()
  const row = await screen.findByRole('button', { name: /^Orders/ })
  const list = row.closest('.wb-dataset-directory-scroll')!
  const header = list.querySelector('.wb-dataset-columns')!
  const search = screen.getByRole('textbox', { name: 'Search datasets' })
  const directory = dirname(fileURLToPath(import.meta.url))
  const css = postcss.parse(readFileSync(resolve(directory, 'datasets-content.css'), 'utf8'))
  const sharedCss = postcss.parse(readFileSync(resolve(directory, '../../components/resource-directory.css'), 'utf8'))
  const stylesheet = document.createElement('style')
  document.head.append(stylesheet)
  try {
    // jsdom has no layout engine. Apply each actual breakpoint's rules to the mounted directory.
    stylesheet.textContent = [...css.nodes, ...sharedCss.nodes].filter(node => node.type === 'rule').join('\n')
    const container = css.nodes.find(node => node.type === 'rule' && node.nodes.some(decl =>
      decl.type === 'decl' && decl.prop === 'container' && decl.value === 'dataset-list / inline-size'))
    expect(container?.type === 'rule' && list.matches(container.selector)).toBe(true)
    expect(search.closest('.resource-directory-tools')).toBeInTheDocument()
    expect(getComputedStyle(search.parentElement!).flexGrow).toBe('1')

    for (const [width, count, tracks] of [
      [560, 5, '16px minmax(0px, 1fr) 48px 48px 12px'],
      [300, 3, '16px minmax(0px, 1fr) 12px'],
    ] as const) {
      const query = css.nodes.find(node => node.type === 'atrule' && node.name === 'container' && node.params === `dataset-list (max-width: ${width}px)`)
      expect(query?.type).toBe('atrule')
      if (query?.type === 'atrule') stylesheet.textContent += query.nodes?.join('\n')
      for (const element of [header, row]) {
        expect(getComputedStyle(element).gridTemplateColumns).toBe(tracks)
        const visible = [...element.children].filter(child => getComputedStyle(child).display !== 'none')
        expect(visible).toHaveLength(count)
        expect(visible[1].textContent).toContain(element === row ? 'Orders' : 'Name')
      }
    }
  } finally {
    stylesheet.remove()
  }
})

it('keeps domain filters in the full directory and scopes details to sibling datasets', async () => {
  mockMixedCatalog()
  mount()
  const filters = await screen.findByRole('navigation', { name: 'Dataset filters' })
  const directory = screen.getByRole('region', { name: 'Dataset directory' })
  expect(within(filters).getByRole('button', { name: 'All datasets' })).toHaveAttribute('aria-pressed', 'true')
  const standaloneGroup = (await within(directory).findByRole('heading', { name: 'Standalone datasets' })).closest('section')!
  expect(within(standaloneGroup).getAllByRole('button', { name: /^Wide table/ })).toHaveLength(5)
  expect(within(standaloneGroup).queryAllByRole('button', { name: /^Commerce table/ })).toHaveLength(0)
  expect(within(directory).getAllByRole('button', { name: /^Commerce table/ })).toHaveLength(10)

  fireEvent.click(within(directory).getByRole('button', { name: /^Commerce table 0/ }))
  expect(await screen.findByRole('region', { name: 'Dataset' })).toBeVisible()
  expect(await screen.findByRole('heading', { level: 1, name: 'Commerce table 0' })).toBeVisible()
  await waitFor(() => expect(api.listDatasetCatalog).toHaveBeenLastCalledWith(expect.objectContaining({ domainId: 'commerce' })))
  expect(within(directory).getByRole('heading', { name: 'Commerce' })).toBeVisible()
  expect(within(directory).queryByRole('navigation', { name: 'Dataset filters' })).toBeNull()
  expect(await within(directory).findAllByRole('button', { name: /^Commerce table/ })).toHaveLength(10)
  expect(within(directory).queryAllByRole('button', { name: /^Wide table/ })).toHaveLength(0)

  fireEvent.click(within(directory).getByRole('link', { name: 'All datasets' }))
  const indexFilters = await screen.findByRole('navigation', { name: 'Dataset filters' })
  fireEvent.click(within(indexFilters).getByRole('button', { name: /^Standalone datasets\s*5$/ }))
  await waitFor(() => expect(api.listDatasetCatalog).toHaveBeenLastCalledWith(expect.objectContaining({ domainId: '' })))
  expect(await within(directory).findAllByRole('button', { name: /^Wide table/ })).toHaveLength(5)
  expect(within(directory).queryAllByRole('button', { name: /^Commerce table/ })).toHaveLength(0)
  expect(screen.queryByRole('region', { name: 'Dataset' })).toBeNull()

  fireEvent.click(within(directory).getByRole('button', { name: /^Wide table 0/ }))
  expect(await screen.findByRole('heading', { level: 1, name: 'Wide table 0' })).toBeVisible()
  expect(within(directory).getByRole('heading', { name: 'Standalone datasets' })).toBeVisible()
  expect(within(directory).queryByRole('navigation', { name: 'Dataset filters' })).toBeNull()
  expect(await within(directory).findAllByRole('button', { name: /^Wide table/ })).toHaveLength(5)
  expect(within(directory).queryAllByRole('button', { name: /^Commerce table/ })).toHaveLength(0)

  fireEvent.click(within(directory).getByRole('link', { name: 'All datasets' }))
  fireEvent.click(await within(directory).findByRole('button', { name: /^Commerce\s*10$/ }))
  expect(await within(directory).findAllByRole('button', { name: /^Commerce table/ })).toHaveLength(10)
  expect(within(directory).queryAllByRole('button', { name: /^Wide table/ })).toHaveLength(0)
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
  expect(within(catalog).getByRole('heading', { name: 'Commerce table 0' })).toBeVisible()

  fireEvent.change(scope, { target: { value: '' } })
  expect(new URLSearchParams(router.state.location.search).get('domainId')).toBe('')
  await waitFor(() => expect(api.listDatasets).toHaveBeenLastCalledWith(expect.objectContaining({ domainId: '' })))
  expect(await within(catalog).findAllByRole('button', { name: /^Wide table/ })).toHaveLength(5)
  expect(within(catalog).queryAllByRole('button', { name: /^Commerce table/ })).toHaveLength(0)
  expect(within(catalog).queryByRole('heading', { name: 'Commerce table 0' })).toBeNull()
})

it('opens an inline inspector instead of a blocking modal and keeps the directory usable', async () => {
  const router = mount()
  fireEvent.click(await screen.findByRole('button', { name: /^Orders/ }))
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  expect(router.state.location.pathname).toBe('/s/team/datasets/orders')
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(await within(inspector).findByRole('tab', { name: 'Columns 2' })).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByRole('region', { name: 'Dataset directory' })).toBeVisible()
  const next = within(inspector).getByRole('button', { name: 'Next dataset' })
  await waitFor(() => expect(next).toBeEnabled())
  fireEvent.click(next)
  await waitFor(() => expect(screen.getByRole('heading', { level: 1, name: 'Customers' })).toBeVisible())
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
  const properties = screen.getByRole('dialog', { name: 'Field properties' })
  expect(within(properties).getByText('Amount description')).toBeVisible()
  expect(within(properties).getByText('Dimension · Filterable · Aggregatable')).toBeVisible()
  fireEvent.click(within(properties).getByRole('button', { name: 'Close' }))
  within(inspector).getByRole('button', { name: 'Clear' }).focus()
  fireEvent.click(within(inspector).getByRole('button', { name: 'Clear' }))
  expect(within(inspector).getByRole('textbox', { name: 'Find a field…' })).toHaveFocus()
  expect(within(inspector).getByRole('button', { name: 'Cost' })).toBeVisible()
  fireEvent.click(within(inspector).getByRole('tab', { name: 'Measures 1' }))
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
  fireEvent.click(await within(inspector).findByRole('tab', { name: 'Measures 1' }))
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

  fireEvent.click(inspector.getByRole('tab', { name: `Measures ${dataset.measureCount}` }))
  fireEvent.change(search, { target: { value: filter } })
  expect(inspector.getByRole('status')).toHaveClass('dataset-field-empty')
  expect(inspector.getByRole('status')).toHaveTextContent(measuresMessage)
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
    expect(within(screen.getByRole('region', { name: 'Dataset directory' })).getByRole('heading', { name: 'Commerce' })).toBeVisible()
  }
  fireEvent.click(screen.getByRole('button', { name: 'SQL query' }))
  await screen.findByRole('heading', { name: 'SQL workspace' })
  expect(Object.fromEntries(new URLSearchParams(router.state.location.search))).toEqual(expected)
})

it('restores the sidebar search after SQL and the full directory filters after closing', async () => {
  vi.mocked(api.dataset).mockResolvedValue({ dataset: { ...dataset, domainId: 'commerce', domainName: 'Commerce' } })
  vi.mocked(api.datasetShape).mockResolvedValue({ dataset: { name: 'Orders', slug: 'orders', domainId: 'commerce', defaultLocale: 'en', columns: [], measures: [] } })
  vi.mocked(api.listDatasetDomains).mockResolvedValue({ items: [{ id: 'commerce', name: 'Commerce', datasetCount: 1, description: '' }], standaloneCount: 1 })
  vi.mocked(api.listDatasetCatalog).mockImplementation(async ({ q }) => ({
    sections: q === 'today' ? [] : [{ domainId: 'commerce', domainName: 'Commerce', items: [{ ...dataset, domainId: 'commerce' }] }],
    total: q === 'today' ? 0 : 1,
    page: 1,
    pageSize: 20,
  }))
  const router = mount()
  fireEvent.click(await screen.findByRole('button', { name: /^Commerce/ }))
  fireEvent.change(screen.getByRole('textbox', { name: 'Search datasets' }), { target: { value: 'orders' } })
  fireEvent.click(await screen.findByRole('button', { name: /^Orders/ }))
  await screen.findByRole('heading', { name: 'Orders' })
  expect(screen.getByRole('textbox', { name: 'Search datasets' })).toHaveValue('')
  fireEvent.change(screen.getByRole('textbox', { name: 'Search datasets' }), { target: { value: 'today' } })
  fireEvent.click(screen.getByRole('button', { name: 'SQL query' }))
  fireEvent.click(await screen.findByRole('button', { name: 'Open a run' }))
  expect(new URLSearchParams(router.state.location.search).get('run')).toBe('run-1')
  fireEvent.click(screen.getByRole('link', { name: 'Back to datasets' }))
  expect(await screen.findByRole('heading', { name: 'Orders' })).toBeVisible()
  expect(screen.getByRole('textbox', { name: 'Search datasets' })).toHaveValue('today')
  expect(screen.getByRole('button', { name: 'SQL query' })).toHaveFocus()
  fireEvent.click(screen.getByRole('button', { name: 'Close' }))
  expect(screen.getByRole('textbox', { name: 'Search datasets' })).toHaveValue('orders')
  expect(await screen.findByRole('button', { name: /^Commerce/ })).toHaveAttribute('aria-pressed', 'true')
})

it('server-side directory search does not unmount the selected dataset inspector', async () => {
  mount('/s/team/datasets/orders')
  const inspector = await screen.findByRole('region', { name: 'Dataset' })
  await screen.findByRole('heading', { level: 1, name: 'Orders' })
  fireEvent.change(screen.getByRole('textbox', { name: 'Search datasets' }), { target: { value: 'missing' } })
  await waitFor(() => expect(api.listDatasetCatalog).toHaveBeenLastCalledWith(expect.objectContaining({ home: 'team', q: 'missing' })))
  expect(screen.getByRole('heading', { level: 1, name: 'Orders' })).toBeVisible()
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
  const copy = await within(inspector).findByRole('button', { name: 'Copy dataset reference' })
  fireEvent.click(copy)
  await waitFor(() => expect(write).toHaveBeenCalledWith('orders'))
  expect(copy).toHaveAttribute('aria-label', 'Copied')
})
