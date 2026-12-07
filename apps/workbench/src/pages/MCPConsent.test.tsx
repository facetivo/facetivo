import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { I18nProvider } from '@console/i18n'
import { workbenchApi as api } from '@console/lib/api'
import { MCPConsent } from './MCPConsent'

const request = 'client_id=codex&state=request'

beforeEach(() => localStorage.clear())

function mount() {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <I18nProvider><MemoryRouter initialEntries={[`/s/me/mcp/authorize?${request}`]}><MCPConsent /></MemoryRouter></I18nProvider>
  </QueryClientProvider>)
}

it('keeps workspace permissions independent and preserves the selections when approval fails', async () => {
  const user = userEvent.setup()
  const query = { name: 'dataset_ask', description: 'Query workspace data.', requiresConversation: false }
  const dashboard = { name: 'dashboard_update', description: 'Update a dashboard.', requiresConversation: false }
  const note = { name: 'note_search', description: 'Search conversation notes by title or body.', requiresConversation: true }
  vi.spyOn(api.mcpConsent, 'review').mockResolvedValue({ clientName: 'Codex', redirectHost: 'localhost:9876', workspaces: [
    { id: 'sales', name: 'Sales', tools: [query, dashboard] },
    { id: 'ops', name: 'Operations', tools: [query, dashboard, note] },
  ] })
  const respond = vi.spyOn(api.mcpConsent, 'respond').mockRejectedValue(new Error('Request failed'))
  mount()

  const allow = await screen.findByRole('button', { name: 'Allow access' })
  expect(allow).toBeDisabled()
  const workspace = screen.getByRole('combobox', { name: 'Workspace' })
  const sales = within(screen.getByRole('group', { name: 'Sales' }))
  await user.click(sales.getByRole('checkbox', { name: 'Run dataset queries' }))
  expect(sales.getByRole('checkbox', { name: 'Select all tools in Sales' })).toBePartiallyChecked()
  expect(screen.queryByText('Query workspace data.')).not.toBeInTheDocument()

  await user.selectOptions(workspace, 'ops')
  const operations = within(screen.getByRole('group', { name: 'Operations' }))
  expect(operations.getByRole('checkbox', { name: 'Search conversation notes' })).toHaveAccessibleDescription('Requires a conversation')
  expect(operations.getByRole('checkbox', { name: 'Run dataset queries' })).not.toBeChecked()
  await user.click(operations.getByRole('checkbox', { name: 'Select all tools in Operations' }))
  expect(operations.getByRole('checkbox', { name: 'Search conversation notes' })).toBeChecked()
  await user.click(operations.getByRole('checkbox', { name: 'Select all tools in Operations' }))
  await user.click(operations.getByRole('checkbox', { name: 'Edit dashboard drafts' }))
  expect(screen.getByRole('status')).toHaveTextContent('2 selected in total')
  await user.click(allow)

  expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong on our side.')
  expect(operations.getByRole('checkbox', { name: 'Edit dashboard drafts' })).toBeChecked()
  await user.selectOptions(workspace, 'sales')
  expect(within(screen.getByRole('group', { name: 'Sales' })).getByRole('checkbox', { name: 'Run dataset queries' })).toBeChecked()
  expect(respond).toHaveBeenCalledExactlyOnceWith(request, true, [
    { id: 'sales', tools: ['dataset_ask'] }, { id: 'ops', tools: ['dashboard_update'] },
  ])
})

it('shows published external tool details on demand and submits the original identifier', async () => {
  const external = { name: 'external_connection_inventory', description: 'Read inventory — Find current stock levels.', requiresConversation: false }
  vi.spyOn(api.mcpConsent, 'review').mockResolvedValue({ clientName: 'Codex', redirectHost: 'localhost:9876', workspaces: [
    { id: 'sales', name: 'Sales', tools: [external] },
  ] })
  const respond = vi.spyOn(api.mcpConsent, 'respond').mockRejectedValue(new Error('Request failed'))
  const user = userEvent.setup()
  mount()

  const permission = await screen.findByRole('checkbox', { name: 'Read inventory' })
  expect(permission).toHaveAccessibleDescription('External tool')
  expect(screen.getByText('Find current stock levels.')).not.toBeVisible()
  await user.click(screen.getByText('Tool details'))
  expect(screen.getByText('Find current stock levels.')).toBeVisible()
  await user.click(permission)
  await user.click(screen.getByRole('button', { name: 'Allow access' }))
  expect(respond).toHaveBeenCalledWith(request, true, [{ id: 'sales', tools: [external.name] }])
})

it('can decline when there are no workspaces to approve', async () => {
  vi.spyOn(api.mcpConsent, 'review').mockResolvedValue({ clientName: 'Codex', redirectHost: 'localhost:9876', workspaces: [] })
  const respond = vi.spyOn(api.mcpConsent, 'respond').mockRejectedValue(new Error('Request failed'))
  mount()

  expect(await screen.findByText('No workspaces are available to authorize.')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Allow access' })).toBeDisabled()
  await userEvent.setup().click(screen.getByRole('button', { name: 'Deny access' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong on our side.')
  expect(respond).toHaveBeenCalledExactlyOnceWith(request, false, undefined)
})
