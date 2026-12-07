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

it('keeps workspace permissions independent and preserves the selections and duration when approval fails', async () => {
  const user = userEvent.setup()
  const query = { name: 'dataset_ask', description: 'Query workspace data.', requiresConversation: false }
  const dashboard = { name: 'dashboard_update', description: 'Update a dashboard.', requiresConversation: false }
  const note = { name: 'note_search', description: 'Search conversation notes by title or body.', requiresConversation: true }
  vi.spyOn(api.mcpConsent, 'review').mockResolvedValue({ clientName: 'Codex', redirectHost: 'localhost:9876', workspaces: [
    { id: 'sales', name: 'Sales', tools: [query, dashboard] },
    { id: 'ops', name: 'Operations', tools: [query, dashboard, note] },
    { id: 'design', name: 'Design', tools: [dashboard] },
  ] })
  const respond = vi.spyOn(api.mcpConsent, 'respond').mockRejectedValue(new Error('Request failed'))
  mount()

  const allow = await screen.findByRole('button', { name: 'Allow access' })
  expect(allow).toBeDisabled()
  const duration = screen.getByRole('combobox', { name: 'Access duration' })
  expect(duration).toHaveValue('renewable')
  expect(duration).toHaveAccessibleDescription('Access expires after 30 days without a refresh.')
  await user.selectOptions(duration, '7d')
  expect(duration).toHaveAccessibleDescription('Refreshes keep the same deadline.')
  const salesWorkspace = screen.getByRole('button', { name: 'Sales' })
  const operationsWorkspace = screen.getByRole('button', { name: 'Operations' })
  const designWorkspace = screen.getByRole('button', { name: 'Design' })
  expect(salesWorkspace).toBeVisible()
  expect(operationsWorkspace).toBeVisible()
  expect(designWorkspace).toBeVisible()
  expect(salesWorkspace).toHaveAttribute('aria-pressed', 'true')

  const sales = within(screen.getByRole('group', { name: 'Sales' }))
  expect(sales.getByRole('heading', { name: 'Data & monitoring' })).toBeVisible()
  expect(sales.getByRole('heading', { name: 'Dashboards' })).toBeVisible()
  await user.click(sales.getByRole('checkbox', { name: 'Run dataset queries' }))
  expect(sales.getByRole('checkbox', { name: 'Select all tools in Sales' })).toBePartiallyChecked()
  expect(screen.queryByText('Query workspace data.')).not.toBeInTheDocument()

  const search = sales.getByRole('searchbox', { name: 'Search tools' })
  await user.type(search, 'dashboard')
  expect(sales.queryByRole('checkbox', { name: 'Run dataset queries' })).not.toBeInTheDocument()
  const selectResults = sales.getByRole('checkbox', { name: 'Select search results' })
  await user.click(selectResults)
  expect(sales.getByRole('checkbox', { name: 'Edit dashboard drafts' })).toBeChecked()
  expect(salesWorkspace).toHaveAccessibleDescription('2 selected')
  await user.click(selectResults)
  expect(sales.getByRole('checkbox', { name: 'Edit dashboard drafts' })).not.toBeChecked()
  expect(salesWorkspace).toHaveAccessibleDescription('1 selected')

  await user.click(operationsWorkspace)
  const operations = within(screen.getByRole('group', { name: 'Operations' }))
  expect(operationsWorkspace).toHaveAttribute('aria-pressed', 'true')
  expect(screen.queryByRole('group', { name: 'Sales' })).not.toBeInTheDocument()
  expect(operations.getByRole('searchbox', { name: 'Search tools' })).toHaveValue('')
  expect(operations.getByRole('checkbox', { name: 'Search conversation notes' })).toHaveAccessibleDescription('Requires a conversation')
  expect(operations.getByRole('checkbox', { name: 'Run dataset queries' })).not.toBeChecked()
  await user.click(operations.getByRole('checkbox', { name: 'Select all tools in Operations' }))
  expect(operations.getByRole('checkbox', { name: 'Search conversation notes' })).toBeChecked()
  await user.click(operations.getByRole('checkbox', { name: 'Select all tools in Operations' }))
  await user.click(operations.getByRole('checkbox', { name: 'Edit dashboard drafts' }))
  expect(operationsWorkspace).toHaveAccessibleDescription('1 selected')
  await user.click(designWorkspace)
  expect(screen.getByRole('status')).toHaveTextContent('2 tools selected across 2 workspaces')
  expect(within(screen.getByRole('group', { name: 'Design' })).getByRole('checkbox', { name: 'Edit dashboard drafts' })).not.toBeChecked()
  await user.click(allow)

  expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong on our side.')
  expect(duration).toHaveValue('7d')
  await user.click(operationsWorkspace)
  expect(within(screen.getByRole('group', { name: 'Operations' })).getByRole('checkbox', { name: 'Edit dashboard drafts' })).toBeChecked()
  await user.click(salesWorkspace)
  expect(within(screen.getByRole('group', { name: 'Sales' })).getByRole('checkbox', { name: 'Run dataset queries' })).toBeChecked()
  expect(respond).toHaveBeenCalledExactlyOnceWith(request, true, [
    { id: 'sales', tools: ['dataset_ask'] }, { id: 'ops', tools: ['dashboard_update'] },
  ], '7d')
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
  await user.click(screen.getByLabelText('Details for Read inventory'))
  expect(screen.getByText('Find current stock levels.')).toBeVisible()
  await user.click(permission)
  await user.click(screen.getByRole('button', { name: 'Allow access' }))
  expect(respond).toHaveBeenCalledWith(request, true, [{ id: 'sales', tools: [external.name] }], 'renewable')
})

it('can decline when there are no workspaces to approve', async () => {
  vi.spyOn(api.mcpConsent, 'review').mockResolvedValue({ clientName: 'Codex', redirectHost: 'localhost:9876', workspaces: [] })
  const respond = vi.spyOn(api.mcpConsent, 'respond').mockRejectedValue(new Error('Request failed'))
  mount()

  expect(await screen.findByText('No workspaces are available to authorize.')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Allow access' })).toBeDisabled()
  await userEvent.setup().click(screen.getByRole('button', { name: 'Deny access' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong on our side.')
  expect(respond).toHaveBeenCalledExactlyOnceWith(request, false)
})
