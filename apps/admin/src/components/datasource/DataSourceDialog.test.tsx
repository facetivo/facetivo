import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { ToastProvider } from '@console/state/toast'
import type { DataSourceProbe } from '@console/types'
import { DataSourceDialog } from './DataSourceDialog'

vi.mock('@console/state/auth', () => ({ useAuth: () => ({ can: () => true }) }))

it('preserves a draft while dialects load and hides results for credentials that changed during a probe', async () => {
  localStorage.setItem('facetivo.locale', 'en')
  let respond!: (probe: DataSourceProbe) => void
  const test = vi.spyOn(api, 'testDataSourceDraft').mockReturnValue(new Promise((resolve) => { respond = resolve }))
  const user = userEvent.setup()
  const client = new QueryClient()
  const dialog = (dialects: Parameters<typeof DataSourceDialog>[0]['dialects']) =>
    <QueryClientProvider client={client}><I18nProvider><ToastProvider>
      <DataSourceDialog source={null} dialects={dialects} onClose={vi.fn()} onSaved={vi.fn()} onDelete={vi.fn()} />
    </ToastProvider></I18nProvider></QueryClientProvider>
  const { rerender } = render(dialog([]))
  const host = screen.getByRole('textbox', { name: 'Host' })
  await user.type(host, 'warehouse.example.test')
  rerender(dialog([{ key: 'postgresql', driver: 'pgx', defaultPort: 5432, requiresDatabase: true, supportsCatalog: false }]))
  expect(host).toHaveValue('warehouse.example.test')
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(test).toHaveBeenCalledWith(expect.objectContaining({ engine: 'postgresql', host: 'warehouse.example.test' }), expect.anything())
  await user.clear(host)
  await user.type(host, 'updated.example.test')
  await act(async () => respond({ ok: true, latencyMs: 12, server: 'PostgreSQL' }))
  expect(screen.queryByText(/Connected in/)).toBeNull()
  await user.clear(host)
  await user.type(host, 'warehouse.example.test')
  expect(screen.getByText(/Connected in 12 ms/)).toBeVisible()
})
