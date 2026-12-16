import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { ToastProvider } from '@console/state/toast'
import type { Dataset, DatasetDomain } from '@console/types'
import { DatasetsPage } from './DatasetsPage'

vi.mock('@console/state/auth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@console/components/dataset/editor/DatasetEditor', () => ({ DatasetEditor: () => null }))

const retail: DatasetDomain = { id: 'retail', name: 'Retail', description: '', kind: 'single', datasetCount: 0 }
const orders: Dataset = {
  id: 'orders', name: 'Orders', slug: 'orders', kind: 'physical', description: '', defaultLocale: 'en',
  dataSourceId: 'source', dataSourceName: 'Shop', dataSourceSlug: 'shop', schema: 'public', table: 'orders',
  statement: '', columns: [], columnCount: 0, measures: [], measureCount: 0, enabled: true, restricted: false,
  version: 1, createdAt: '', updatedAt: '',
}

afterEach(() => vi.restoreAllMocks())

function mount(path: string, domains: DatasetDomain[] = []) {
  localStorage.setItem('facetivo.locale', 'en')
  const user = userEvent.setup()
  vi.spyOn(api, 'listDatasetDomains').mockResolvedValue({ items: domains, standaloneCount: 1 })
  vi.spyOn(api, 'listDataSources').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 })
  const list = vi.spyOn(api, 'listDatasetCatalog').mockImplementation(async ({ domainId, page = 1, pageSize = 20 }) => ({
    page, pageSize, total: domainId ? 0 : (page - 1) * pageSize + 1,
    sections: domainId ? [] : [{ domainId: '', domainName: '', items: [orders] }],
  }))
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<MemoryRouter initialEntries={[path]}>
    <QueryClientProvider client={client}>
      <I18nProvider><ToastProvider><DatasetsPage /></ToastProvider></I18nProvider>
    </QueryClientProvider>
  </MemoryRouter>)
  const choose = async (name: string) => {
    await user.click(screen.getByRole('combobox', { name: 'Dataset filters' }))
    await user.click(screen.getByRole('option', { name }))
  }
  const clear = () => user.click(screen.getByRole('button', { name: 'Clear domain filter' }))
  return { user, choose, clear, list }
}

it.each(['/datasets', '/datasets?domain='])('shows standalone datasets once without a redundant scope at %s', async (path) => {
  mount(path)
  expect(await screen.findByText('Orders')).toBeVisible()
  expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
  expect(screen.queryByText('All datasets')).not.toBeInTheDocument()
  expect(screen.queryByText('Standalone datasets')).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'New dataset' })).toBeEnabled()
})

it('starts unfiltered and clears only the selected domain with the keyboard', async () => {
  const { user } = mount('/datasets?q=order', [retail])
  const picker = await screen.findByRole('combobox', { name: 'Dataset filters' })
  expect(picker).toHaveTextContent('Data domain')
  expect(screen.queryByRole('button', { name: 'Clear domain filter' })).not.toBeInTheDocument()
  await user.click(picker)
  expect(screen.getAllByRole('option').map((option) => option.textContent)).toEqual(['Standalone datasets', 'Retail'])
  expect(screen.queryByRole('option', { selected: true })).not.toBeInTheDocument()
  await user.keyboard('{End}{Enter}')
  expect(picker).toHaveTextContent('Retail')
  await user.tab()
  expect(screen.getByRole('button', { name: 'Clear domain filter' })).toHaveFocus()
  await user.keyboard('{Enter}')
  expect(picker).toHaveFocus()
  expect(picker).toHaveTextContent('Data domain')
  expect(screen.getByRole('textbox', { name: 'Search datasets' })).toHaveValue('order')
  expect(await screen.findByText('Orders')).toBeVisible()
})

it('keeps domains available across filtered pages and resets only pagination when changing scope', async () => {
  const { choose, clear, list } = mount('/datasets?q=order&page=2', [retail])
  expect(await screen.findByRole('heading', { name: 'Standalone datasets' })).toBeVisible()
  expect(list).toHaveBeenCalledWith({ domainId: undefined, page: 2, pageSize: 20, q: 'order' })
  await choose('Standalone datasets')
  await waitFor(() => expect(list).toHaveBeenLastCalledWith({ domainId: '', page: 1, pageSize: 20, q: 'order' }))
  expect(await screen.findByText('Orders')).toBeVisible()
  expect(screen.queryByRole('heading', { name: 'Standalone datasets' })).not.toBeInTheDocument()
  await clear()
  expect(await screen.findByRole('heading', { name: 'Standalone datasets' })).toBeVisible()
  expect(list).toHaveBeenLastCalledWith({ domainId: undefined, page: 1, pageSize: 20, q: 'order' })
})

it('keeps empty domains manageable and shows their name only once when selected', async () => {
  const { choose, clear } = mount('/datasets', [retail])
  await screen.findByText('Orders')
  await choose('Retail')
  expect(await screen.findByText('No datasets in this domain yet')).toBeVisible()
  expect(screen.getByText('Retail')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Domain access' })).toBeEnabled()
  expect(screen.getByRole('button', { name: 'Edit domain' })).toBeEnabled()
  await clear()
  expect(await screen.findByText('Orders')).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Edit domain' })).not.toBeInTheDocument()
})

it('allows recovery from an unavailable domain without creating a dataset in the wrong scope', async () => {
  const { clear } = mount('/datasets?domain=removed')
  expect(await screen.findByText('Domain unavailable')).toBeVisible()
  expect(await screen.findByText('Clear the domain filter or choose another domain.')).toBeVisible()
  expect(screen.getByRole('button', { name: 'New dataset' })).toBeDisabled()
  await clear()
  expect(await screen.findByText('Orders')).toBeVisible()
  expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'New dataset' })).toBeEnabled()
})
