import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { ToastProvider } from '@console/state/toast'
import { ProviderDialog } from './ProviderDialog'

vi.mock('@console/state/auth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('./YamlEditor', () => ({ YamlEditor: () => null }))

it('keeps manual models and ignores discovery results from a previous connection', async () => {
  localStorage.setItem('facetivo.locale', 'en')
  let respond!: (result: Awaited<ReturnType<typeof api.discoverDraft>>) => void
  const discovery = vi.spyOn(api, 'discoverDraft')
    .mockReturnValueOnce(new Promise((resolve) => { respond = resolve }))
    .mockResolvedValueOnce({ items: [{ id: 'manual' }, { id: 'remote' }, { id: 'remote' }] })
  const user = userEvent.setup()
  const client = new QueryClient()
  render(<QueryClientProvider client={client}><I18nProvider><ToastProvider>
    <ProviderDialog provider={null} onClose={vi.fn()} onSaved={vi.fn()} onDelete={vi.fn()} />
  </ToastProvider></I18nProvider></QueryClientProvider>)

  const tab = (name: string) => screen.getByRole('tab', { name })
  await user.type(screen.getByRole('textbox', { name: 'Base URL' }), 'https://before.example.test')
  await user.click(tab('Models'))
  await user.click(screen.getByRole('button', { name: 'Discover' }))
  await user.click(tab('Connection'))
  const base = screen.getByRole('textbox', { name: 'Base URL' })
  await user.clear(base)
  await user.type(base, 'https://after.example.test')
  await act(async () => respond({ items: [{ id: 'stale' }] }))
  await user.click(tab('Models'))
  expect(screen.queryByText('stale')).toBeNull()

  await user.type(screen.getByRole('textbox', { name: 'Model' }), 'manual{Enter}')
  await user.click(screen.getByRole('button', { name: 'Discover' }))
  expect(await screen.findByText('remote', { exact: true })).toBeVisible()
  expect(screen.getAllByText('manual', { exact: true })).toHaveLength(1)
  expect(discovery).toHaveBeenLastCalledWith(expect.objectContaining({ baseUrl: 'https://after.example.test' }), expect.anything())
})
