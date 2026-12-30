import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { Shell, safeReturnTo, sectionFor, spaceSectionPath, useShell } from './Shell'
import { SpaceProvider } from '../../state/space'
import { I18nProvider } from '@console/i18n'
import { ThemeProvider } from '@console/state/theme'
import { ToastProvider } from '@console/state/toast'
import { workbenchApi as api } from '@console/lib/api'
import type { Group } from '@console/types'

vi.mock('@console/state/auth', () => ({ useAuth: () => ({ user: { id: 'reader', name: 'Reader', username: 'reader' } }) }))
vi.mock('@console/lib/analytics', () => ({ installPageTracking: () => () => {}, pageChanged: vi.fn() }))

const group: Group = {
  id: 'team', name: 'Design team', description: '', everyone: false, instructions: '',
  memberCount: 2, createdAt: '', updatedAt: '', version: 1,
}

beforeEach(() => {
  localStorage.clear()
  class Observer { observe() {} unobserve() {} disconnect() {} }
  vi.stubGlobal('ResizeObserver', Observer)
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 })
  vi.spyOn(api, 'listGroups').mockResolvedValue({ items: [group], total: 1, page: 1, pageSize: 100 })
  vi.spyOn(api, 'groupAccess').mockResolvedValue({ group, canEnter: true, canEdit: true, canManage: true })
})

function Page() {
  const shell = useShell()
  return <main className="wb-main">
    <button type="button" onClick={() => shell.setArtifactsExpanded(true)}>Expand artifact</button>
    <button type="button" onClick={shell.openDrawer}>Legacy open navigation</button>
    <button type="button" onClick={shell.closeDrawer}>Legacy close navigation</button>
    <span data-testid="shell-state" data-phone={shell.phone} data-rail-width={shell.railWidth}
      data-content-width={shell.shellWidth - shell.railWidth} data-rail-hidden={shell.railHidden} data-drawer-open={shell.drawerOpen}>Page content</span>
  </main>
}

function mount(path = '/s/me') {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <I18nProvider><ThemeProvider><ToastProvider><MemoryRouter initialEntries={[path]}><Routes>
      <Route path="/s/:space" element={<SpaceProvider><Shell /></SpaceProvider>}>
        <Route index element={<Page />} /><Route path="doc" element={<Page />} />
        <Route path="members" element={<Page />} /><Route path="integrations/*" element={<Page />} />
        <Route path="external-tools/*" element={<Page />} />
      </Route>
    </Routes></MemoryRouter></ToastProvider></ThemeProvider></I18nProvider>
  </QueryClientProvider>)
}

it('keeps the single account entry at the top right and desktop resources in their space rail', async () => {
  mount()
  await waitFor(() => expect(screen.getByText('Page content')).toBeVisible())
  const accounts = screen.getAllByRole('button', { name: 'Account menu' })
  expect(accounts).toHaveLength(1)
  expect(document.querySelector('.wb-global-head')).toContainElement(accounts[0])
  const guide = screen.getByRole('link', { name: 'Workbench documentation' })
  expect(guide).toHaveAttribute('href', '/s/me/help')
  expect(guide).toHaveAttribute('target', '_blank')
  expect(guide.nextElementSibling).toBe(accounts[0])
  expect(document.querySelector('.wb-rail')).not.toContainElement(accounts[0])
  expect(screen.queryByRole('link', { name: 'Platform' })).not.toBeInTheDocument()
  expect(document.querySelector('a[href^="/platform"]')).toBeNull()
  const rail = screen.getByRole('complementary', { name: 'Navigation' })
  const primary = within(rail).getByRole('navigation', { name: 'Primary navigation' })
  expect(document.querySelector('.wb-global-head')).toContainElement(screen.getByRole('button', { name: 'Personal' }))
  expect(within(primary).getAllByRole('group').map((group) => group.getAttribute('aria-label')))
    .toEqual(['Resources', 'Automation'])
  const resources = within(primary).getByRole('group', { name: 'Resources' })
  const automation = within(primary).getByRole('group', { name: 'Automation' })
  expect(within(resources).getAllByRole('link').map((link) => link.textContent)).toEqual(['Datasets', 'Handbook', 'External tools'])
  expect(within(resources).getByRole('link', { name: 'External tools' })).toHaveAttribute('href', '/s/me/external-tools')
  expect(within(primary).getAllByRole('link').slice(0, 3).map((link) => link.textContent)).toEqual(['Conversations', 'Dashboards', 'Documents'])
  expect(within(automation).getAllByRole('link').map((link) => link.textContent)).toEqual(['Agents', 'Integrations'])
  expect(within(primary).getByRole('link', { name: 'Documents' })).toHaveAttribute('href', '/s/me/doc')
  expect(within(rail).getByRole('link', { name: 'Conversations' })).toHaveAttribute('href', '/s/me')
  expect(within(rail).queryByRole('link', { name: 'Space settings' })).toBeNull()
  expect(within(rail).getByRole('link', { name: 'Integrations' })).toHaveAttribute('href', '/s/me/integrations')
})

it('shows the unified MCP URL and lets the account distinguish and revoke same-name grants', async () => {
  const user = userEvent.setup()
  const serverUrl = 'https://facetivo.example/api/workbench/mcp'
  const workspace = { id: 'sales', name: 'Sales', tools: [{ name: 'dataset_ask', description: 'Query data', requiresConversation: false }] }
  const grant = {
    id: 'oauth-1', name: 'Codex', createdAt: '2026-01-01T00:00:00Z',
    expiresAt: '2026-01-08T00:00:00Z', fixedExpiration: true, workspaces: [workspace],
  }
  const other = { ...grant, id: 'oauth-2', fixedExpiration: false, workspaces: [{ ...workspace, id: 'support', name: 'Support' }] }
  const list = vi.spyOn(api.mcpGrants, 'list').mockResolvedValue({ serverUrl, items: [grant, other] })
  const revoke = vi.spyOn(api.mcpGrants, 'revoke').mockImplementation(async () => {
    list.mockResolvedValue({ serverUrl, items: [other] })
  })
  mount('/s/me/doc')
  fireEvent.click(await screen.findByRole('button', { name: 'Account menu' }))
  fireEvent.click(await screen.findByRole('menuitem', { name: 'MCP access' }))
  const access = within(screen.getByRole('dialog', { name: 'MCP access' }))
  expect(await access.findByRole('textbox', { name: 'Server URL' })).toHaveValue(serverUrl)
  expect(access.getByText('Sales', { selector: 'summary span' })).toBeVisible()
  expect(access.getByText('Renews automatically')).toBeVisible()
  expect(within(access.getByText('Expires')).getByRole('time')).toHaveAttribute('datetime', grant.expiresAt)
  await user.click(access.getByText('Codex · oauth-1'))
  expect(access.getAllByText('dataset_ask').some((tool) => tool.closest('details')?.open)).toBe(true)
  await user.click(access.getByRole('button', { name: 'Revoke access for Codex · oauth-1' }))
  const confirmation = within(await screen.findByRole('dialog', { name: 'Revoke access' }))
  expect(confirmation.getByText(/Revoke this authorization for Codex · oauth-1/)).toBeVisible()
  expect(confirmation.getByText('Sales')).toBeVisible()
  expect(revoke).not.toHaveBeenCalled()
  fireEvent.click(confirmation.getByRole('button', { name: 'Revoke access' }))
  expect(await access.findByRole('button', { name: 'Revoke access for Codex' })).toBeVisible()
  expect(access.getByText('Support', { selector: 'summary span' })).toBeVisible()
  expect(revoke.mock.calls[0][0]).toBe(grant.id)
})

it('edits the current MCP grant in place and keeps changes after a failed save', async () => {
  const user = userEvent.setup()
  const serverUrl = 'https://facetivo.example/api/workbench/mcp'
  const query = { name: 'dataset_ask', description: 'Query data', requiresConversation: false }
  const dashboard = { name: 'dashboard_update', description: 'Edit a dashboard', requiresConversation: false }
  const sales = { id: 'sales', name: 'Sales', tools: [query, dashboard] }
  const operations = { id: 'operations', name: 'Operations', tools: [dashboard] }
  const grant = {
    id: 'oauth-1', name: 'Codex', createdAt: '2026-01-01T00:00:00Z',
    expiresAt: '2026-01-08T00:00:00Z', fixedExpiration: true, workspaces: [{ ...sales, tools: [query] }],
  }
  const list = vi.spyOn(api.mcpGrants, 'list').mockResolvedValue({ serverUrl, items: [grant] })
  const load = vi.spyOn(api.mcpGrants, 'permissions').mockResolvedValue({
    workspaces: [operations, sales], selection: [{ id: sales.id, tools: [query.name, 'removed_tool'] }],
  })
  const update = vi.spyOn(api.mcpGrants, 'updatePermissions').mockRejectedValueOnce(new Error('Write failed')).mockImplementation(async () => {
    list.mockResolvedValue({ serverUrl, items: [{ ...grant, workspaces: [{ ...sales, tools: [dashboard] }, operations] }] })
  })

  mount('/s/me/doc')
  await user.click(await screen.findByRole('button', { name: 'Account menu' }))
  await user.click(await screen.findByRole('menuitem', { name: 'MCP access' }))
  const access = within(screen.getByRole('dialog', { name: 'MCP access' }))
  await user.click(await access.findByText('Codex'))
  const edit = access.getByRole('button', { name: 'Edit permissions for Codex' })
  await user.click(edit)

  const editor = within(screen.getByRole('dialog', { name: 'Edit permissions' }))
  expect(editor.getByText('Choose the workspaces and tools Codex can use.')).toBeVisible()
  expect(load).toHaveBeenCalledExactlyOnceWith(grant.id)
  const salesWorkspace = await editor.findByRole('button', { name: 'Sales' })
  expect(salesWorkspace).toHaveAccessibleDescription('1 selected')
  expect(salesWorkspace).toHaveAttribute('aria-pressed', 'true')
  const salesTools = within(editor.getByRole('group', { name: 'Sales' }))
  const selectedQuery = salesTools.getByRole('checkbox', { name: 'Run dataset queries' })
  expect(selectedQuery).toBeChecked()
  await user.click(selectedQuery)
  const save = editor.getByRole('button', { name: 'Save changes' })
  expect(save).toBeDisabled()
  expect(editor.getByRole('status')).toHaveTextContent('To remove all access, revoke this authorization.')

  const salesDashboard = salesTools.getByRole('checkbox', { name: 'Edit dashboard drafts' })
  await user.click(salesDashboard)
  await user.click(editor.getByRole('button', { name: 'Operations' }))
  const opsDashboard = within(editor.getByRole('group', { name: 'Operations' })).getByRole('checkbox', { name: 'Edit dashboard drafts' })
  await user.click(opsDashboard)
  await user.click(save)
  expect(await editor.findByRole('alert')).toBeVisible()
  expect(opsDashboard).toBeChecked()
  await user.click(salesWorkspace)
  const retained = within(editor.getByRole('group', { name: 'Sales' }))
  expect(retained.getByRole('checkbox', { name: 'Edit dashboard drafts' })).toBeChecked()
  expect(retained.getByRole('checkbox', { name: 'Run dataset queries' })).not.toBeChecked()
  await user.click(save)

  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit permissions' })).not.toBeInTheDocument())
  expect(update).toHaveBeenLastCalledWith(grant.id, [{ id: operations.id, tools: [dashboard.name] }, { id: sales.id, tools: [dashboard.name] }])
  expect(edit).toHaveFocus()
  expect(access.getByText('Operations')).toBeVisible()
  expect(access.queryByText(query.name)).not.toBeInTheDocument()
  expect(within(access.getByText('Expires')).getByRole('time')).toHaveAttribute('datetime', grant.expiresAt)
})

it('gives phones the full content width and opens navigation only from the global header', async () => {
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 375 })
  mount('/s/me/doc')
  await waitFor(() => expect(screen.getByText('Page content')).toBeVisible())
  expect(document.querySelector('.wb-rail')).toBeNull()
  expect(screen.queryByRole('dialog', { name: 'Navigation' })).toBeNull()
  expect(document.querySelector('.wb-page-host')).not.toHaveAttribute('inert')
  expect(screen.getByTestId('shell-state')).toHaveAttribute('data-rail-width', '0')
  expect(screen.getByTestId('shell-state')).toHaveAttribute('data-rail-hidden', 'true')
  const trigger = screen.getByRole('button', { name: 'Navigation' })
  expect(document.querySelector('.wb-global-head')).toContainElement(trigger)
  fireEvent.click(trigger)
  const navigation = screen.getByRole('dialog', { name: 'Navigation' })
  expect(navigation).toHaveAttribute('aria-modal', 'true')
  expect(navigation).toHaveClass('wb-mobile-navigation')
  expect(document.querySelector('.wb-page-host')).toHaveAttribute('inert')
  expect(document.querySelector('.wb-global-head')).toHaveAttribute('inert')
  const primary = within(navigation).getByRole('navigation', { name: 'Primary navigation' })
  expect(within(primary).getByRole('link', { name: 'Documents' })).toHaveAttribute('aria-current', 'page')
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(screen.queryByRole('dialog', { name: 'Navigation' })).toBeNull()
  expect(trigger).toHaveFocus()
  expect(document.querySelector('.wb-page-host')).not.toHaveAttribute('inert')
  expect(screen.getAllByRole('button', { name: 'Account menu' })).toHaveLength(1)
})

it('keeps the phone drawer open for a modified click and focuses the page on navigation or reselect', async () => {
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 375 })
  mount()
  const trigger = await screen.findByRole('button', { name: 'Navigation' })
  fireEvent.click(trigger)
  const docs = screen.getByRole('link', { name: 'Documents' })
  const close = screen.getByRole('button', { name: 'Close' })
  expect(close).toHaveFocus()
  // Prevent jsdom from trying to launch the new tab after React processes the click.
  document.addEventListener('click', (event) => event.preventDefault(), { once: true })
  fireEvent.click(docs, { metaKey: true })
  expect(close).toHaveFocus()
  expect(trigger).toHaveAttribute('aria-expanded', 'true')
  fireEvent.click(docs)
  await waitFor(() => expect(document.getElementById('wb-page-content')).toHaveFocus())
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
  fireEvent.click(trigger)
  const current = screen.getByRole('link', { name: 'Documents' })
  expect(current).toHaveAttribute('aria-current', 'page')
  fireEvent.click(current)
  await waitFor(() => expect(document.getElementById('wb-page-content')).toHaveFocus())
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
})

it('moves focus to the current link when widening removes the drawer close button', async () => {
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 375 })
  mount('/s/me/doc')
  fireEvent.click(await screen.findByRole('button', { name: 'Navigation' }))
  expect(screen.getByRole('button', { name: 'Close' })).toHaveFocus()
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 })
  fireEvent(window, new Event('resize'))
  expect(screen.getByRole('link', { name: 'Documents' })).toHaveFocus()
  expect(screen.queryByRole('dialog', { name: 'Navigation' })).toBeNull()
})

it('keeps external tools and integrations in the active team', async () => {
  mount('/s/team/doc')
  await screen.findByRole('button', { name: 'Design team' })
  const rail = screen.getByRole('complementary', { name: 'Navigation' })
  expect(within(rail).getByRole('link', { name: 'Documents' })).toHaveAttribute('href', '/s/team/doc')
  expect(within(rail).getAllByRole('link').at(-1)).toHaveAttribute('href', '/s/team/settings')
  const external = within(rail).getByRole('link', { name: 'External tools' })
  expect(screen.getByRole('link', { name: 'Workbench documentation' })).toHaveAttribute('href', '/s/team/help')
  expect(external).toHaveAttribute('href', '/s/team/external-tools')
  fireEvent.click(external)
  expect(external).toHaveAttribute('aria-current', 'page')
  expect(within(rail).getByRole('link', { name: 'Integrations' })).toHaveAttribute('href', '/s/team/integrations')
  fireEvent.click(screen.getByRole('button', { name: 'Account menu' }))
  fireEvent.click(screen.getByRole('menuitem', { name: 'Connectors' }))
  await screen.findByRole('button', { name: 'Design team' })
  await waitFor(() => expect(screen.getByRole('link', { name: 'Integrations' })).toHaveAttribute('aria-current', 'page'))
})

it('switches spaces from the phone header without opening navigation or changing the resource type', async () => {
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 375 })
  mount('/s/me/doc')
  const personal = await screen.findByRole('button', { name: 'Personal' })
  expect(document.querySelector('.wb-global-head')).toContainElement(personal)
  fireEvent.keyDown(personal, { key: 'ArrowDown' })
  expect(screen.getByRole('menuitemradio', { name: 'Personal' })).toHaveAttribute('aria-checked', 'true')
  fireEvent.click(await screen.findByRole('menuitemradio', { name: 'Design team' }))
  const team = await screen.findByRole('button', { name: 'Design team' })
  expect(screen.queryByRole('dialog', { name: 'Navigation' })).toBeNull()
  expect(screen.getByRole('link', { name: 'People' })).toHaveAttribute('href', '/s/team/members')
  fireEvent.click(team)
  expect(screen.getByRole('menuitemradio', { name: 'Design team' })).toHaveAttribute('aria-checked', 'true')
  fireEvent.click(screen.getByRole('menuitemradio', { name: 'Personal' }))
  await screen.findByRole('button', { name: 'Personal' })
  expect(screen.queryByRole('link', { name: 'People' })).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Navigation' }))
  expect(screen.getByRole('link', { name: 'Documents' })).toHaveAttribute('href', '/s/me/doc')
  expect(screen.getByRole('link', { name: 'Documents' })).toHaveAttribute('aria-current', 'page')
  expect(within(screen.getByRole('dialog', { name: 'Navigation' })).queryByRole('button', { name: 'Personal' })).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Close' }))
  expect(document.querySelector('.wb-page-host')).not.toHaveAttribute('inert')
})

it('removes the desktop rail from the content budget when entering a phone viewport', async () => {
  mount()
  await waitFor(() => expect(screen.getByText('Page content')).toBeVisible())
  const shell = document.querySelector<HTMLElement>('.wb-shell')!
  Object.defineProperty(shell, 'clientWidth', { configurable: true, value: 375 })
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 375 })
  fireEvent(window, new Event('resize'))
  expect(screen.getByTestId('shell-state')).toHaveAttribute('data-rail-width', '0')
  expect(screen.getByTestId('shell-state')).toHaveAttribute('data-content-width', '375')
  expect(screen.queryByRole('complementary', { name: 'Navigation' })).toBeNull()
  expect(document.querySelector('.wb-page-host')).not.toHaveAttribute('inert')
  Object.defineProperty(shell, 'clientWidth', { configurable: true, value: 1440 })
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 })
  fireEvent(window, new Event('resize'))
  expect(screen.getByTestId('shell-state')).toHaveAttribute('data-phone', 'false')
  expect(screen.getByRole('complementary', { name: 'Navigation' })).not.toHaveClass('wb-rail-collapsed')
})

it('remembers the reader’s explicit rail width across visits', async () => {
  localStorage.setItem('wb.sidebar.collapsed', '1')
  mount()
  const rail = await screen.findByRole('complementary', { name: 'Navigation' })
  expect(rail).toHaveClass('wb-rail-collapsed')
  const external = within(rail).getByRole('link', { name: 'External tools' })
  expect(external).toHaveAttribute('data-icon-hint', 'External tools')
  expect(within(rail).getByRole('link', { name: 'Conversations' })).toHaveAttribute('aria-current', 'page')
  fireEvent.click(within(rail).getByRole('button', { name: 'Expand sidebar' }))
  expect(rail).not.toHaveClass('wb-rail-collapsed')
  expect(external).not.toHaveAttribute('data-icon-hint')
  expect(external).toHaveTextContent('External tools')
  expect(localStorage.getItem('wb.sidebar.collapsed')).toBe('0')
})

it('clears artifact expansion when leaving conversation resources', async () => {
  mount()
  fireEvent.click(screen.getByRole('button', { name: 'Expand artifact' }))
  expect(document.querySelector('.wb-shell')).toHaveClass('wb-artifacts-expanded')
  fireEvent.click(screen.getByRole('link', { name: 'Documents' }))
  await waitFor(() => expect(document.querySelector('.wb-shell')).not.toHaveClass('wb-artifacts-expanded'))
  expect(screen.getByText('Page content')).toBeVisible()
})

it('keeps personal resources available when the space directory fails', async () => {
  vi.mocked(api.listGroups).mockRejectedValue(new Error('Offline'))
  mount()
  await waitFor(() => expect(screen.getByText('Page content')).toBeVisible())
})

it('resolves space-compatible resource routes and rejects unsafe login return paths', () => {
  expect(sectionFor('/doc/')).toBe('docs')
  expect(sectionFor('/integrations/runs/test')).toBe('integrations')
  expect(sectionFor('/external-tools/example')).toBe('external-tools')
  expect(sectionFor('/connectors/new')).toBe('integrations')
  expect(spaceSectionPath(sectionFor('/history'), true)).toBe('/history')
  expect(spaceSectionPath('integrations', false)).toBe('/integrations')
  expect(spaceSectionPath('external-tools', false)).toBe('/external-tools')
  expect(spaceSectionPath('members', true)).toBe('')
  expect(safeReturnTo('?returnTo=%2F%2Fevil.example', '/s/me')).toBe('/s/me')
  expect(safeReturnTo('?returnTo=%2Fs%2Fteam%2Fdoc%2Fid', '/s/me')).toBe('/s/team/doc/id')
  expect(safeReturnTo('?returnTo=%2Fplatform%2Fdatasets', '/s/me')).toBe('/s/me')
})

it('searches only the active space on demand and restores the opener after clearing the term', async () => {
  const user = userEvent.setup()
  const list = vi.spyOn(api, 'listConversations').mockResolvedValue({ items: [], nextCursor: '' })
  mount('/s/team/doc')
  await screen.findByRole('button', { name: 'Design team' })
  const trigger = screen.getByRole('button', { name: 'Search conversations' })
  expect(list).not.toHaveBeenCalled()
  await user.click(trigger)
  const dialog = within(screen.getByRole('dialog', { name: 'Search conversations' }))
  expect(dialog.getByText('Design team')).toBeVisible()
  const input = dialog.getByRole('textbox')
  expect(input).toHaveFocus()
  fireEvent.keyDown(input, { key: 'Escape', isComposing: true })
  expect(input).toHaveFocus()
  await user.type(input, 'quarter')
  await waitFor(() => expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ group: 'team', q: 'quarter' })))
  await user.keyboard('{Escape}')
  expect(input).toHaveValue('')
  await user.keyboard('{Escape}')
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(trigger).toHaveFocus()
})

it('reserves the conversation shortcut for the shell and leaves editors in control', async () => {
  vi.spyOn(api, 'listConversations').mockResolvedValue({ items: [], nextCursor: '' })
  mount()
  const editor = document.createElement('textarea')
  document.body.append(editor)
  fireEvent.keyDown(editor, { key: 'k', metaKey: true })
  editor.remove()
  expect(screen.queryByRole('dialog')).toBeNull()
  fireEvent.keyDown(document, { key: 'k', ctrlKey: true })
  expect(await screen.findByRole('dialog', { name: 'Search conversations' })).toBeVisible()
})
