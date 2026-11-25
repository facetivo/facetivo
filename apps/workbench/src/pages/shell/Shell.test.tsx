import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { Shell, safeReturnTo, sectionFor, spaceSectionPath, useShell } from './Shell'
import { SpaceProvider } from '../../state/space'
import { I18nProvider } from '@console/i18n'
import { api } from '@console/lib/api'

vi.mock('@console/state/auth', () => ({ useAuth: () => ({ user: { id: 'reader' } }) }))
vi.mock('@console/lib/analytics', () => ({ installPageTracking: () => () => {}, pageChanged: vi.fn() }))
vi.mock('./AccountMenu', () => ({ AccountMenu: () => <button type="button">Account preferences</button> }))
vi.mock('./SpaceSwitcher', () => ({ SpaceSwitcher: () => <button type="button">Space</button> }))

beforeEach(() => {
  class Observer { observe() {} unobserve() {} disconnect() {} }
  vi.stubGlobal('ResizeObserver', Observer)
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 })
  vi.spyOn(api, 'listGroups').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 100 })
})

function Page() {
  const shell = useShell()
  return <main className="wb-main"><button type="button" onClick={() => shell.setArtifactsExpanded(true)}>Expand artifact</button><span>Page content</span></main>
}

function mount(path = '/s/me') {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <I18nProvider><MemoryRouter initialEntries={[path]}><Routes>
      <Route path="/s/:space" element={<SpaceProvider><Shell /></SpaceProvider>}>
        <Route index element={<Page />} /><Route path="doc" element={<Page />} />
      </Route>
    </Routes></MemoryRouter></I18nProvider>
  </QueryClientProvider>)
}

it('keeps account controls in the top-right header and resources in the sidebar', async () => {
  mount()
  await waitFor(() => expect(screen.getByText('Page content')).toBeVisible())
  expect(document.querySelector('.wb-global-head')).toContainElement(screen.getByRole('button', { name: 'Account preferences' }))
  expect(document.querySelector('.wb-rail')).not.toContainElement(screen.getByRole('button', { name: 'Account preferences' }))
  expect(screen.queryByRole('link', { name: 'Platform' })).not.toBeInTheDocument()
  expect(document.querySelector('a[href^="/platform"]')).toBeNull()
  expect(screen.getByRole('button', { name: 'Space' })).toBeVisible()
})

it('clears artifact expansion when navigating away from a conversation', async () => {
  mount()
  fireEvent.click(screen.getByRole('button', { name: 'Expand artifact' }))
  expect(document.querySelector('.wb-shell')).toHaveClass('wb-artifacts-expanded')
  fireEvent.click(screen.getByRole('link', { name: 'Documents' }))
  await waitFor(() => expect(document.querySelector('.wb-shell')).not.toHaveClass('wb-artifacts-expanded'))
  expect(screen.getByText('Page content')).toBeVisible()
})

it('keeps personal work available when the space directory fails', async () => {
  vi.mocked(api.listGroups).mockRejectedValue(new Error('Offline'))
  mount()
  await waitFor(() => expect(screen.getByText('Page content')).toBeVisible())
})

it('resolves target-compatible sections and rejects unsafe login return URLs', () => {
  expect(sectionFor('/doc/')).toBe('docs')
  expect(spaceSectionPath('connectors', false)).toBe('')
  expect(spaceSectionPath('members', true)).toBe('')
  expect(safeReturnTo('?returnTo=%2F%2Fevil.example', '/s/me')).toBe('/s/me')
  expect(safeReturnTo('?returnTo=%2Fs%2Fteam%2Fdoc%2Fid', '/s/me')).toBe('/s/team/doc/id')
  expect(safeReturnTo('?returnTo=%2Fplatform%2Fdatasets', '/s/me')).toBe('/s/me')
})
