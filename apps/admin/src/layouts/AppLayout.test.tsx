import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { adminApi as api } from '@console/lib/api'
import { ToastProvider } from '@console/state/toast'
import { AppLayout } from './AppLayout'

vi.mock('@console/state/auth', () => ({
  useAuth: () => ({ user: { name: 'Admin', username: 'admin', role: 'admin' }, can: () => false }),
}))

afterEach(() => { vi.unstubAllGlobals() })

function mount() {
  vi.stubGlobal('matchMedia', () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  vi.spyOn(api, 'health').mockResolvedValue({ status: 'ok', version: '1', env: 'test', time: '', uptimeSeconds: 10 })
  render(<QueryClientProvider client={new QueryClient()}>
    <I18nProvider><ToastProvider><MemoryRouter initialEntries={['/overview']}><Routes>
      <Route element={<AppLayout />}>
        <Route path="overview" element={<p>Usage</p>} />
        <Route path="users" element={<p>User list</p>} />
        <Route path="access" element={<input aria-label="Find role" autoFocus />} />
      </Route>
    </Routes></MemoryRouter></ToastProvider></I18nProvider>
  </QueryClientProvider>)
  return screen.getByRole('button', { name: 'Toggle navigation' })
}

it('contains focus in the mobile drawer and sends it back to the trigger on dismissal', () => {
  const trigger = mount()
  fireEvent.click(trigger)
  const drawer = screen.getByRole('dialog', { name: 'Admin panel' })
  const close = within(drawer).getByRole('button', { name: 'Close' })
  const last = within(drawer).getAllByRole('link').at(-1)
  expect(close).toHaveFocus()
  fireEvent.keyDown(document, { key: 'Tab', shiftKey: true })
  expect(last).toHaveFocus()
  fireEvent.keyDown(document, { key: 'Tab' })
  expect(close).toHaveFocus()
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(trigger).toHaveFocus()
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
})

it('groups providers with data tools and omits unauthorized destinations', () => {
  fireEvent.click(mount())
  const nav = within(screen.getByRole('dialog', { name: 'Admin panel' })).getByRole('navigation')
  expect(within(nav).getAllByRole('group').map((item) => item.getAttribute('aria-label')))
    .toEqual(['Platform', 'Models and data'])
  const data = within(nav).getByRole('group', { name: 'Models and data' })
  expect(within(data).getAllByRole('link').map((item) => item.getAttribute('href')))
    .toEqual(['/providers', '/datasources', '/datasets'])
  expect(within(nav).queryByRole('link', { name: 'Settings' })).toBeNull()
  expect(within(nav).queryByRole('link', { name: 'Insights' })).toBeNull()
})

it('moves focus to the destination content without overriding explicit autofocus', async () => {
  const trigger = mount()
  fireEvent.click(trigger)
  fireEvent.click(screen.getByRole('link', { name: 'Users' }))
  await screen.findByText('User list')
  await waitFor(() => expect(screen.getByRole('main')).toHaveFocus())
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
  fireEvent.click(trigger)
  fireEvent.click(screen.getByRole('link', { name: 'Access' }))
  expect(await screen.findByRole('textbox', { name: 'Find role' })).toHaveFocus()
})
