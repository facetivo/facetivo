import '@testing-library/jest-dom/vitest'
import { MemoryRouter } from 'react-router-dom'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { ToastProvider } from '@console/state/toast'
import { QueryLogPage } from './QueryLogPage'

it('keeps filters available when the minimum row count leaves an empty query log', async () => {
  localStorage.setItem('facetivo.locale', 'en')
  const list = vi.spyOn(api, 'listAuditQueries').mockImplementation(async ({ minRows }) => minRows ? { items: [], total: 0 } : {
    items: [{
      id: 'query', dataSourceId: 'source', source: 'sql', statement: 'SELECT 1', status: 'ok',
      rowCount: 1, truncated: false, elapsedMs: 5, createdAt: '2026-01-01T00:00:00Z',
    }],
    total: 1,
  })
  const options = { items: [], total: 0, page: 1, pageSize: 200 }
  vi.spyOn(api, 'listDatasets').mockResolvedValue(options)
  vi.spyOn(api, 'listDataSources').mockResolvedValue(options)
  vi.spyOn(api, 'listUsers').mockResolvedValue(options)
  const user = userEvent.setup()
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><I18nProvider><ToastProvider><MemoryRouter><QueryLogPage /></MemoryRouter></ToastProvider></I18nProvider></QueryClientProvider>)

  const table = within(await screen.findByRole('table'))
  const time = table.getByRole('columnheader', { name: 'Took' })
  const elapsed = within(time).getByRole('button', { name: 'Took' })
  await user.click(elapsed)
  expect(time).toHaveAttribute('aria-sort', 'descending')
  expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ sort: 'elapsed', dir: 'desc', offset: 0 }))
  await user.keyboard('{Enter}')
  expect(time).toHaveAttribute('aria-sort', 'ascending')
  expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ sort: 'elapsed', dir: 'asc', offset: 0 }))
  expect(screen.queryByText('SELECT 1')).not.toBeInTheDocument()
  await user.click(table.getByText('5ms'))
  expect(within(screen.getByRole('dialog')).getByText('SELECT 1')).toBeVisible()
  await user.keyboard('{Escape}')
  table.getByRole('button', { name: /SQL/ }).focus()
  await user.keyboard('{Enter}')
  expect(within(screen.getByRole('dialog')).getByText('SELECT 1')).toBeVisible()
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'Filters' }))
  const dialog = screen.getByRole('dialog', { name: 'Filters' })
  await user.type(within(dialog).getByRole('spinbutton', { name: 'Min rows' }), '10')
  expect(list.mock.calls.every(([query]) => !query.minRows)).toBe(true)
  await user.click(within(dialog).getByRole('button', { name: 'Apply filters' }))
  expect(await screen.findByText('Nothing matches these filters')).toBeVisible()
  expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ minRows: 10, offset: 0 }))

  await user.click(screen.getByRole('button', { name: 'Filters (1)' }))
  expect(within(screen.getByRole('dialog')).getByRole('spinbutton', { name: 'Min rows' })).toHaveValue(10)
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'Clear filters' }))
  expect(screen.getByRole('button', { name: 'Filters' })).toHaveFocus()
  expect(within(await screen.findByRole('table')).getByText('5ms')).toBeVisible()
  expect(screen.queryByText('SELECT 1')).not.toBeInTheDocument()
})

it('keeps failed queries and the exact period when the drill-down target is cleared', async () => {
  localStorage.setItem('facetivo.locale', 'en')
  const list = vi.spyOn(api, 'listAuditQueries').mockResolvedValue({ items: [], total: 0 })
  const user = userEvent.setup()
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const scope = {
    from: '2026-03-27T16:00:00.000Z', to: '2026-03-28T15:11:54.213Z',
    target: 'accounts, orders', status: 'failed',
  }
  render(<QueryClientProvider client={client}><I18nProvider><ToastProvider>
    <MemoryRouter initialEntries={['/query-log?' + new URLSearchParams(scope)]}><QueryLogPage /></MemoryRouter>
  </ToastProvider></I18nProvider></QueryClientProvider>)
  expect(await screen.findByText(scope.target)).toBeVisible()
  expect(list).toHaveBeenCalledWith(expect.objectContaining(scope))
  await user.type(screen.getByRole('textbox', { name: 'Search the statement' }), 'sum')
  await waitFor(() => expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ ...scope, q: 'sum' })))
  await user.click(screen.getByRole('button', { name: 'Clear query target' }))
  expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ ...scope, target: undefined, q: 'sum' }))
  await user.click(screen.getByRole('button', { name: 'Clear analysis period' }))
  expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ from: undefined, to: undefined, status: 'failed', q: 'sum' }))
  await user.click(screen.getByRole('button', { name: 'Clear status' }))
  expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ target: undefined, status: undefined, q: 'sum' }))
})

it('does not present the old query results under a new scope while loading', async () => {
  localStorage.setItem('facetivo.locale', 'en')
  let finish!: () => void
  const pending = new Promise<{ items: []; total: number }>(resolve => {
    finish = () => resolve({ items: [], total: 0 })
  })
  vi.spyOn(api, 'listAuditQueries').mockResolvedValueOnce({
    items: [{
      id: 'query', dataSourceId: 'source', source: 'sql', statement: 'SELECT 1', status: 'failed',
      rowCount: 0, truncated: false, elapsedMs: 42, createdAt: '2026-01-01T00:00:00Z',
    }],
    total: 1,
  }).mockReturnValueOnce(pending)
  const user = userEvent.setup()
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><I18nProvider><ToastProvider>
    <MemoryRouter initialEntries={['/query-log?status=failed']}><QueryLogPage /></MemoryRouter>
  </ToastProvider></I18nProvider></QueryClientProvider>)
  await screen.findByRole('table')
  await user.click(screen.getByRole('button', { name: 'Clear status' }))
  expect(screen.queryByRole('table')).toBeNull()
  finish()
  expect(await screen.findByText('Nothing has been asked yet')).toBeVisible()
})
