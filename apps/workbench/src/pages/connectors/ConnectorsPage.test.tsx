import '@testing-library/jest-dom/vitest'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import type { ReactNode } from 'react'
import { beforeEach, expect, it, vi } from 'vitest'
import { workbenchApi as api, ApiError } from '@console/lib/api'
import { I18nProvider } from '@console/i18n'
import type { Agent, Connector } from '@console/types'
import { ConnectorsPage } from './ConnectorsPage'

vi.mock('../../state/space', () => ({
  useSpace: () => ({ key: 'me', href: (path: string) => `/s/me${path}` }),
}))
vi.mock('../shell/Shell', () => ({ useShell: () => ({ phone: false }) }))
vi.mock('../shell/Pane', async () => ({
  ...await vi.importActual<typeof import('../shell/Pane')>('../shell/Pane'),
  usePaneOpen: () => [true, vi.fn()],
  WorkPane: ({ panel, children }: { panel: ReactNode; children: ReactNode }) => <main>{panel}{children}</main>,
}))
vi.mock('@console/lib/analytics', () => ({ press: vi.fn() }))

const connector: Connector = {
  id: 'c1', ownerId: 'owner', category: 'im', kind: 'custom_webhook', name: 'Original',
  enabled: true, status: 'ready', lastError: '', createdAt: '2026-01-01', updatedAt: '2026-01-01',
}
const other: Connector = { ...connector, id: 'c2', name: 'Other connector' }
const agent = (id: string, name: string) => ({ id, name: { en: name }, defaultLocale: 'en' }) as unknown as Agent

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => { resolve = done })
  return { promise, resolve }
}

function mount(id = 'c1', seedList = true, state?: { workPaneList: string }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  if (seedList) client.setQueryData(['connectors', 'list'], { items: [connector, other] })
  const router = createMemoryRouter([
    { path: '/s/me/connectors/:connectorId?', element: <ConnectorsPage /> },
    { path: '/s/me/agents/new', element: <p>Agent creation</p> },
  ], { initialEntries: [{ pathname: `/s/me/connectors${id ? `/${id}` : ''}`, state }] })
  render(<I18nProvider><QueryClientProvider client={client}><RouterProvider router={router} /></QueryClientProvider></I18nProvider>)
  return { client, router }
}

async function nameField() {
  const name = await screen.findByRole('textbox', { name: 'Connector name' })
  await waitFor(() => expect(name).toHaveValue('Original'))
  return name
}

beforeEach(() => {
  vi.spyOn(api, 'listConnectors').mockResolvedValue({ items: [connector, other] })
  vi.spyOn(api, 'listAgents').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 })
  vi.spyOn(api, 'listConnectorDestinations').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'getAgent').mockResolvedValue({ agent: agent('selected', 'Selected agent') })
  vi.spyOn(api, 'updateConnector').mockImplementation(async (_id, input) => ({ connector: { ...connector, name: input.name } }))
  vi.spyOn(api, 'createConnector').mockImplementation(async (input) => ({ connector: { ...connector, name: input.name } }))
  vi.spyOn(api, 'deleteConnector').mockResolvedValue(undefined)
})

it('loads details independently, distinguishes failures and missing resources from creation or empty lists, and supports retries', async () => {
  const pending = deferred<{ items: Connector[] }>()
  vi.mocked(api.listConnectors).mockReturnValueOnce(pending.promise)
  mount()
  expect(screen.getByText('Loading…')).toBeVisible()
  await act(async () => pending.resolve({ items: [] }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Resource not found.')
  expect(screen.queryByRole('textbox', { name: 'Connector name' })).not.toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Retry loading' }))
  await nameField()
})

it('failed list requests show errors and retries instead of a successful empty list', async () => {
  vi.mocked(api.listConnectors).mockRejectedValueOnce(new ApiError(500, { code: 'internal_error', message: 'Failed' }))
  mount('new', false)
  expect(await screen.findByRole('alert')).toBeVisible()
  expect(screen.queryByText('No connectors yet.')).not.toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Retry loading' }))
  expect(await screen.findByRole('link', { name: /Other connector/ })).toBeVisible()
})

it('shows every connector in one searchable directory and closes list mode when reselecting the current connector', async () => {
  const many = Array.from({ length: 8 }, (_, index) => ({ ...connector, id: `c${index + 1}`, name: `Team ${index + 1}` }))
  vi.mocked(api.listConnectors).mockResolvedValue({ items: many })
  const user = userEvent.setup()
  const { router } = mount('c8', false, { workPaneList: '/s/me/connectors' })
  expect(await screen.findByRole('link', { name: 'Team 1' })).toHaveAccessibleDescription(/Configured/)
  expect(screen.getAllByRole('link', { name: /^Team \d$/ })).toHaveLength(8)
  const search = screen.getByRole('textbox', { name: 'Search connectors' })
  await user.type(search, 'TEAM 8')
  const active = screen.getByRole('link', { name: 'Team 8' })
  expect(active).toHaveAttribute('aria-current', 'page')
  expect(screen.queryByRole('link', { name: 'Team 1' })).toBeNull()
  await user.click(active)
  expect(router.state.location.state?.workPaneList).toBeUndefined()
  expect(search).toHaveValue('TEAM 8')
})

it('detail polling updates status without overwriting dirty drafts, and restoring the baseline allows navigation without confirmation', async () => {
  const user = userEvent.setup()
  const { client, router } = mount()
  const name = await nameField()
  await user.clear(name)
  await user.type(name, 'Draft')
  vi.mocked(api.listConnectors).mockResolvedValue({ items: [{ ...connector, status: 'error', lastError: 'Offline', updatedAt: '2026-02-01' }, other] })
  await act(async () => { await client.invalidateQueries({ queryKey: ['connectors', 'detail', 'c1'] }) })
  expect(name).toHaveValue('Draft')
  expect(await screen.findByText('Offline')).toBeVisible()
  await user.clear(name)
  await user.type(name, 'Original')
  await user.click(screen.getByRole('link', { name: /Other connector/ }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/connectors/c2'))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
})

it('creation choices count as unsaved drafts and switching targets uses the shared unsaved-changes dialog', async () => {
  const user = userEvent.setup()
  const { router } = mount('new')
  await user.click(screen.getByRole('button', { name: 'Custom webhook' }))
  await user.click(screen.getByRole('link', { name: /Other connector/ }))
  const dialog = await screen.findByRole('dialog')
  expect(router.state.location.pathname).toBe('/s/me/connectors/new')
  await user.click(within(dialog).getByRole('button', { name: 'Keep editing' }))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await user.click(screen.getByRole('link', { name: /Other connector/ }))
  await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Discard' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/connectors/c2'))
})

it('edits made during saving remain dirty and are not overwritten; only subsequent saves advance the baseline', async () => {
  const user = userEvent.setup()
  const pending = deferred<{ connector: Connector }>()
  vi.mocked(api.updateConnector).mockReturnValueOnce(pending.promise)
  const { router } = mount()
  const name = await nameField()
  await user.clear(name)
  await user.type(name, 'Submitted')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await user.clear(name)
  await user.type(name, 'Newer draft')
  await act(async () => pending.resolve({ connector: { ...connector, name: 'Submitted' } }))
  expect(name).toHaveValue('Newer draft')
  await user.click(screen.getByRole('link', { name: /Other connector/ }))
  await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Keep editing' }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(api.updateConnector).toHaveBeenCalledTimes(2))
  await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled())
  await user.click(screen.getByRole('link', { name: /Other connector/ }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/connectors/c2'))
})

it('asks for a connection type only when a channel offers a choice', async () => {
  const user = userEvent.setup()
  mount('new')
  await user.click(screen.getByRole('button', { name: 'WeCom' }))
  expect(screen.getByRole('button', { name: 'AI bot' })).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Message push' }))
  const name = screen.getByRole('textbox', { name: 'Connector name' })
  await user.type(name, 'My push')
  await user.click(screen.getByRole('button', { name: 'WeCom' }))
  await user.click(screen.getByRole('button', { name: 'Message push' }))
  expect(name).toHaveValue('My push')
  await user.click(screen.getByRole('button', { name: 'Custom webhook' }))
  expect(screen.queryByRole('group', { name: 'Connection type' })).not.toBeInTheDocument()
  expect(screen.getByLabelText('HTTPS destination URL')).toBeVisible()
})

it('preserves edits made during creation and subsequent saves update the created target instead of creating duplicates', async () => {
  const user = userEvent.setup()
  const pending = deferred<{ connector: Connector }>()
  vi.mocked(api.createConnector).mockReturnValueOnce(pending.promise)
  const { router } = mount('new')
  await user.click(screen.getByRole('button', { name: 'Custom webhook' }))
  const name = screen.getByRole('textbox', { name: 'Connector name' })
  await user.type(name, 'Submitted')
  await user.type(screen.getByLabelText('HTTPS destination URL'), 'https://hooks.example.com/test')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(api.createConnector).toHaveBeenCalledWith(expect.objectContaining({ kind: 'custom_webhook', name: 'Submitted' }))
  await user.clear(name)
  await user.type(name, 'Newer draft')
  await act(async () => pending.resolve({ connector: { ...connector, name: 'Submitted' } }))
  expect(name).toHaveValue('Newer draft')
  expect(router.state.location.pathname).toBe('/s/me/connectors/new')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/connectors/c1'))
  expect(api.createConnector).toHaveBeenCalledTimes(1)
  expect(api.updateConnector).toHaveBeenCalledWith('c1', expect.objectContaining({ name: 'Newer draft' }))
})

it('deletion dialogs lock the target, remain open with retries on failure and cannot close while processing', async () => {
  const user = userEvent.setup()
  const pending = deferred<void>()
  vi.mocked(api.deleteConnector).mockRejectedValueOnce(new ApiError(500, { code: 'unknown_error', message: 'Delete failed' }))
    .mockReturnValueOnce(pending.promise)
  const { router, client } = mount()
  await nameField()
  await user.click(screen.getByRole('button', { name: 'Delete' }))
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByText('Original')).toBeVisible()
  await act(async () => { client.setQueryData(['connectors', 'detail', 'c1'], { ...connector, name: 'Renamed elsewhere' }) })
  expect(within(dialog).getByText('Original')).toBeVisible()
  await user.click(within(dialog).getByRole('button', { name: 'Delete' }))
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('Delete failed')
  await user.click(within(dialog).getByRole('button', { name: 'Delete' }))
  expect(within(dialog).getByRole('button', { name: 'Cancel' })).toBeDisabled()
  await user.keyboard('{Escape}')
  expect(dialog).toBeVisible()
  await act(async () => pending.resolve())
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/connectors'))
  expect(api.deleteConnector).toHaveBeenNthCalledWith(2, 'c1')
})

it('local Headers validation and API field errors preserve drafts and identify the field', async () => {
  const user = userEvent.setup()
  mount()
  await nameField()
  await user.click(screen.getByText('Headers (optional)', { selector: 'summary > span' }))
  const headers = screen.getByRole('textbox', { name: 'Headers (optional)' })
  await user.type(headers, 'invalid JSON')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(screen.getByRole('alert')).toHaveTextContent('Headers must be a JSON object with string values.')
  expect(headers).toHaveAttribute('aria-invalid', 'true')
  expect(api.updateConnector).not.toHaveBeenCalled()
  await user.clear(headers)
  vi.mocked(api.updateConnector).mockRejectedValueOnce(new ApiError(422, {
    code: 'validation_error', message: 'Check fields', fields: { name: 'Name rejected' },
  }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(await screen.findByText('Name rejected')).toBeVisible()
  expect(screen.getByRole('textbox', { name: 'Connector name' })).toHaveAttribute('aria-invalid', 'true')
  expect(screen.getByRole('textbox', { name: 'Connector name' })).toHaveValue('Original')
})

it('preserves access drafts when collapsed and keeps the core connection fields visible', async () => {
  const user = userEvent.setup()
  const bot: Connector = { ...connector, kind: 'wecom', im: {
    botId: 'bot', agentId: 'selected', allowedUsers: ['user'], allowedChats: [], mentionName: '', secretHint: '',
  } }
  vi.mocked(api.listConnectors).mockResolvedValue({ items: [bot, other] })
  mount()
  await nameField()
  expect(screen.getByLabelText('WeCom Bot ID')).toBeVisible()
  const access = screen.getByText('Allowed WeCom user IDs', { selector: 'summary > span' })
  expect(access.closest('details')).not.toHaveAttribute('open')
  await user.click(access)
  const users = screen.getByRole('textbox', { name: 'Allowed WeCom user IDs' })
  await user.clear(users)
  await user.type(users, 'new-user')
  await user.click(access)
  expect(users).not.toBeVisible()
  await user.click(access)
  expect(screen.getByRole('textbox', { name: 'Allowed WeCom user IDs' })).toHaveValue('new-user')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(api.updateConnector).toHaveBeenCalledWith('c1', expect.objectContaining({ im: expect.objectContaining({ allowedUsers: ['new-user'] }) })))
})

it('Agent options use server-side search and pagination without losing selected entries across pages', async () => {
  const user = userEvent.setup()
  const bot: Connector = {
    ...connector, kind: 'wecom', im: {
      botId: 'bot', agentId: 'selected', allowedUsers: ['user'], allowedChats: [], mentionName: '', secretHint: '',
    },
  }
  vi.mocked(api.listConnectors).mockResolvedValue({ items: [bot, other] })
  vi.mocked(api.listAgents).mockImplementation(async (query) => ({
    items: [agent(`a${query?.page}`, query?.q ? 'Found agent' : `Page ${query?.page}`)],
    page: query?.page ?? 1, pageSize: 20, total: query?.q ? 1 : 45,
  }))
  mount()
  await nameField()
  const select = screen.getByRole('combobox', { name: 'Agent' })
  await screen.findByRole('option', { name: 'Selected agent' })
  expect(select).toHaveValue('selected')
  await user.click(screen.getByRole('button', { name: 'Next page' }))
  await screen.findByRole('option', { name: 'Page 2' })
  expect(api.listAgents).toHaveBeenCalledWith({ q: '', page: 2, pageSize: 20 })
  expect(select).toHaveValue('selected')
  await user.type(screen.getByRole('textbox', { name: 'Search agents' }), 'Found')
  await screen.findByRole('option', { name: 'Found agent' })
  expect(api.listAgents).toHaveBeenCalledWith({ q: 'Found', page: 1, pageSize: 20 })
  expect(select).toHaveValue('selected')
})
