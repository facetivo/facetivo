import '@testing-library/jest-dom/vitest'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import type { ReactNode } from 'react'
import { beforeEach, expect, it, vi } from 'vitest'
import { workbenchApi as api, ApiError } from '@console/lib/api'
import { Tabs } from '@console/components/ui'
import { I18nProvider } from '@console/i18n'
import type { Connector } from '@console/types'
import type { DirectorySection } from '../../components/ResourceDirectory'
import { ConnectorsPage } from './ConnectorsPage'

const testSpace = vi.hoisted(() => ({ key: 'me', personal: true, homeKey: '', canManage: false }))
vi.mock('../../state/space', () => ({
  useSpace: () => ({ ...testSpace, href: (path: string) => `/s/${testSpace.key}${path}` }),
}))
vi.mock('../shell/Shell', () => ({ useShell: () => ({ phone: false }) }))
vi.mock('../shell/Pane', async () => ({
  ...await vi.importActual<typeof import('../shell/Pane')>('../shell/Pane'),
  WorkPane: ({ panel, children }: { panel: ReactNode; children: ReactNode }) => <main>{panel}{children}</main>,
}))
vi.mock('@console/lib/analytics', () => ({ press: vi.fn() }))

const connector: Connector = {
  id: 'c1', ownerId: 'owner', category: 'im', kind: 'custom_webhook', name: 'Original',
  enabled: true, status: 'ready', lastError: '', createdAt: '2026-01-01', updatedAt: '2026-01-01',
}
const other: Connector = { ...connector, id: 'c2', name: 'Other connector' }

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => { resolve = done })
  return { promise, resolve }
}

function mount(id = 'c1', seedList = true, sections?: DirectorySection) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  if (seedList) client.setQueryData(['connectors', '', 'list'], { items: [connector, other] })
  const router = createMemoryRouter([
    { path: '/s/:space/connectors/:connectorId?', element: <ConnectorsPage sections={sections} /> },
    { path: '/s/me/agents/new', element: <p>Agent creation</p> },
  ], { initialEntries: [`/s/${testSpace.key}/connectors${id ? `/${id}` : ''}`] })
  render(<I18nProvider><QueryClientProvider client={client}><RouterProvider router={router} /></QueryClientProvider></I18nProvider>)
  return { client, router }
}

async function nameField() {
  const name = await screen.findByRole('textbox', { name: 'Connector name' })
  await waitFor(() => expect(name).toHaveValue('Original'))
  return name
}

it('keeps tabs, search and creation in the same directory when a connection drawer opens', async () => {
  mount('', true, {
    navigation: <Tabs id="integrations" label="Integrations" value="connections" onChange={vi.fn()}
      items={[{ value: 'connections', label: 'Connections' }]} />,
    panelID: 'integrations-panel-connections',
    tabID: 'integrations-tab-connections',
  })
  const directory = screen.getByRole('tabpanel', { name: 'Connections' })
  const search = within(directory).getByRole('textbox', { name: 'Search connectors' })
  const create = within(directory).getByRole('button', { name: 'New connector' })
  expect(search.closest('.resource-directory-tools')).toContainElement(create)
  const row = within(directory).getByRole('link', { name: 'Original' })
  await userEvent.click(row)
  const drawer = await screen.findByRole('dialog', { name: 'Original' })
  expect(drawer).toContainElement(await nameField())
  expect(drawer).toContainElement(screen.getByRole('button', { name: 'Save' }))
  expect(directory).toContainElement(row)
  expect(row).toHaveAttribute('aria-current', 'page')
  await userEvent.click(within(drawer).getByRole('button', { name: 'Close' }))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(row).toHaveFocus()
})

beforeEach(() => {
  Object.assign(testSpace, { key: 'me', homeKey: '', personal: true, canManage: false })
  vi.spyOn(api, 'listConnectors').mockResolvedValue({ items: [connector, other] })
  vi.spyOn(api, 'listConnectorDestinations').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'updateConnector').mockImplementation(async (_group, _id, input) => ({ connector: { ...connector, name: input.name } }))
  vi.spyOn(api, 'createConnector').mockImplementation(async (_group, input) => ({ connector: { ...connector, name: input.name } }))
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
  mount('', false)
  expect(await screen.findByRole('alert')).toBeVisible()
  expect(screen.queryByText('No connectors yet.')).not.toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Retry loading' }))
  expect(await screen.findByRole('link', { name: /Other connector/ })).toBeVisible()
})

it('keeps the filtered listing and its search text after opening and closing a connector', async () => {
  const many = Array.from({ length: 8 }, (_, index) => ({ ...connector, id: `c${index + 1}`, name: `Team ${index + 1}` }))
  vi.mocked(api.listConnectors).mockResolvedValue({ items: many })
  const user = userEvent.setup()
  mount('', false)
  expect(await screen.findByRole('link', { name: 'Team 1' })).toHaveAccessibleDescription(/Configured/)
  expect(screen.getAllByRole('link', { name: /^Team \d$/ })).toHaveLength(8)
  const search = screen.getByRole('textbox', { name: 'Search connectors' })
  await user.type(search, 'TEAM 8')
  const active = screen.getByRole('link', { name: 'Team 8' })
  expect(screen.queryByRole('link', { name: 'Team 1' })).toBeNull()
  await user.click(active)
  expect(active).toHaveAttribute('aria-current', 'page')
  await user.click(within(await screen.findByRole('dialog', { name: 'Team 8' })).getByRole('button', { name: 'Close' }))
  expect(search).toHaveValue('TEAM 8')
  expect(active).toHaveFocus()
})

it('detail polling updates status without overwriting dirty drafts, and restoring the baseline allows navigation without confirmation', async () => {
  const user = userEvent.setup()
  const { client, router } = mount()
  const name = await nameField()
  await user.clear(name)
  await user.type(name, 'Draft')
  vi.mocked(api.listConnectors).mockResolvedValue({ items: [{ ...connector, status: 'error', lastError: 'Offline', updatedAt: '2026-02-01' }, other] })
  await act(async () => { await client.invalidateQueries({ queryKey: ['connectors', '', 'detail', 'c1'] }) })
  expect(name).toHaveValue('Draft')
  expect(await screen.findByText('Offline')).toBeVisible()
  await user.clear(name)
  await user.type(name, 'Original')
  await user.click(screen.getByRole('button', { name: 'Close' }))
  expect(screen.queryByRole('dialog', { name: 'Discard unsaved changes?' })).not.toBeInTheDocument()
  await user.click(screen.getByRole('link', { name: /Other connector/ }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/connectors/c2'))
  expect(await screen.findByRole('dialog', { name: 'Other connector' })).toBeVisible()
})

it('creation choices count as unsaved drafts and closing the drawer asks whether to discard them', async () => {
  const user = userEvent.setup()
  const { router } = mount('new')
  await user.click(screen.getByRole('button', { name: 'Custom webhook' }))
  await user.click(screen.getByRole('button', { name: 'Close' }))
  const dialog = await screen.findByRole('dialog', { name: 'Discard unsaved changes?' })
  expect(router.state.location.pathname).toBe('/s/me/connectors/new')
  await user.click(within(dialog).getByRole('button', { name: 'Keep editing' }))
  expect(dialog).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Close' }))
  await user.click(within(await screen.findByRole('dialog', { name: 'Discard unsaved changes?' })).getByRole('button', { name: 'Discard' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/connectors'))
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
  await user.click(screen.getByRole('button', { name: 'Close' }))
  await user.click(within(await screen.findByRole('dialog', { name: 'Discard unsaved changes?' })).getByRole('button', { name: 'Keep editing' }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(api.updateConnector).toHaveBeenCalledTimes(2))
  await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled())
  await user.click(screen.getByRole('button', { name: 'Close' }))
  await user.click(screen.getByRole('link', { name: /Other connector/ }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/connectors/c2'))
})

it('preserves shared fields and per-type drafts when choosing a different connection type', async () => {
  const user = userEvent.setup()
  mount('new')
  await user.click(screen.getByRole('button', { name: /WeCom message push/ }))
  const name = screen.getByRole('textbox', { name: 'Connector name' })
  await user.type(name, 'My push')
  await user.type(screen.getByLabelText('Message push Webhook URL'), 'https://example.test/hook')
  await user.click(screen.getByRole('button', { name: /WeCom WebSocket/ }))
  expect(name).toHaveValue('My push')
  await user.click(screen.getByRole('button', { name: /WeCom message push/ }))
  expect(screen.getByLabelText('Message push Webhook URL')).toHaveValue('https://example.test/hook')
  await user.click(screen.getByRole('button', { name: /Custom webhook/ }))
  expect(screen.getByLabelText('HTTPS destination URL')).toBeVisible()
})

it('preserves edits made during creation and subsequent saves update the created target instead of creating duplicates', async () => {
  const user = userEvent.setup()
  const pending = deferred<{ connector: Connector }>()
  vi.mocked(api.createConnector).mockReturnValueOnce(pending.promise)
  const { router } = mount('new')
  await user.click(screen.getByRole('button', { name: /Custom webhook/ }))
  const name = screen.getByRole('textbox', { name: 'Connector name' })
  await user.type(name, 'Submitted')
  await user.type(screen.getByLabelText('HTTPS destination URL'), 'https://hooks.example.com/test')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(api.createConnector).toHaveBeenCalledWith('', expect.objectContaining({ kind: 'custom_webhook', name: 'Submitted' }))
  await user.clear(name)
  await user.type(name, 'Newer draft')
  await act(async () => pending.resolve({ connector: { ...connector, name: 'Submitted' } }))
  expect(name).toHaveValue('Newer draft')
  expect(router.state.location.pathname).toBe('/s/me/connectors/new')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/connectors/c1'))
  expect(api.createConnector).toHaveBeenCalledTimes(1)
  expect(api.updateConnector).toHaveBeenCalledWith('', 'c1', expect.objectContaining({ name: 'Newer draft' }))
})

it('deletion dialogs lock the target, remain open with retries on failure and cannot close while processing', async () => {
  const user = userEvent.setup()
  const pending = deferred<void>()
  vi.mocked(api.deleteConnector).mockRejectedValueOnce(new ApiError(500, { code: 'unknown_error', message: 'Delete failed' }))
    .mockReturnValueOnce(pending.promise)
  const { router, client } = mount()
  await nameField()
  await user.click(screen.getByRole('button', { name: 'More actions' }))
  await user.click(screen.getByRole('menuitem', { name: 'Delete' }))
  const dialog = await screen.findByRole('dialog', { name: 'Delete' })
  expect(within(dialog).getByText('Original')).toBeVisible()
  await act(async () => { client.setQueryData(['connectors', '', 'detail', 'c1'], { ...connector, name: 'Renamed elsewhere' }) })
  expect(within(dialog).getByText('Original')).toBeVisible()
  await user.click(within(dialog).getByRole('button', { name: 'Delete' }))
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('Delete failed')
  await user.click(within(dialog).getByRole('button', { name: 'Delete' }))
  expect(within(dialog).getByRole('button', { name: 'Cancel' })).toBeDisabled()
  await user.keyboard('{Escape}')
  expect(dialog).toBeVisible()
  await act(async () => pending.resolve())
  await waitFor(() => expect(router.state.location.pathname).toBe('/s/me/connectors'))
  expect(api.deleteConnector).toHaveBeenNthCalledWith(2, '', 'c1')
})

it('local Headers validation and API field errors preserve drafts and identify the field', async () => {
  const user = userEvent.setup()
  mount()
  await nameField()
  await user.click(screen.getByText('Headers (optional)', { selector: 'summary > span' }))
  const headers = screen.getByRole('textbox', { name: 'Headers (optional)' })
  await user.type(headers, 'invalid JSON')
  expect(await screen.findByText('Headers must be a JSON object with string values.')).toBeVisible()
  expect(headers).toHaveAccessibleDescription(/Headers must be a JSON object with string values\./)
  await user.click(screen.getByRole('button', { name: 'Save' }))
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

it('edits connection details without including channel declarations', async () => {
  const user = userEvent.setup()
  mount()
  await nameField()
  expect(screen.queryByText('Agents allowed to send')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(api.updateConnector).toHaveBeenCalled())
  const payload = vi.mocked(api.updateConnector).mock.calls[0][2]
  expect(payload).not.toHaveProperty('outboundAgentIds')
  expect(payload).not.toHaveProperty('outboundInstructions')
})

it('shows group chat access directly and preserves group approvals across status updates', async () => {
  const user = userEvent.setup()
  const bot: Connector = { ...connector, kind: 'wecom', status: 'connecting', im: {
    botId: 'bot', allowedChats: [], secretHint: '',
  } }
  vi.mocked(api.listConnectors).mockResolvedValue({ items: [bot, other] })
  vi.mocked(api.listConnectorDestinations).mockResolvedValue({
    items: [{ chatType: 'group', chatId: 'team-room', lastSeenAt: '2026-01-01' }],
  })
  const { client } = mount()
  await nameField()
  expect(screen.getByLabelText('WeCom Bot ID')).toBeVisible()
  expect(screen.queryByText('Agents allowed to send')).not.toBeInTheDocument()
  expect(screen.getByRole('heading', { name: 'Group chat access' })).toBeVisible()
  const group = await screen.findByRole('checkbox', { name: 'team-room' })
  expect(group).toBeVisible()
  await user.click(group)
  await act(async () => { client.setQueryData(['connectors', '', 'detail', 'c1'], { ...bot, status: 'connected' }) })
  expect(screen.getByRole('checkbox', { name: 'team-room' })).toBeChecked()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(api.updateConnector).toHaveBeenCalledWith('', 'c1', expect.objectContaining({ im: {
    botId: 'bot', allowedChats: ['team-room'],
  } })))
})

it('shows an actionable WeCom authentication error and displays disabled connections separately', async () => {
  vi.mocked(api.listConnectors).mockResolvedValue({ items: [
    { ...connector, kind: 'wecom', status: 'invalid_credentials', lastError: 'Raw vendor diagnostic' },
    { ...other, status: 'disconnected', enabled: false },
  ] })
  mount('c1', false)
  expect(await screen.findByText('Check the Bot ID and Bot Secret in WeCom, then save to reconnect.')).toBeVisible()
  expect(screen.getByRole('link', { name: 'Other connector' })).toHaveAccessibleDescription(/Disabled/)
  expect(screen.queryByText('Raw vendor diagnostic')).not.toBeInTheDocument()
})

it('shows that the bot secret is saved and sends a replacement only when one is entered', async () => {
  const user = userEvent.setup()
  const bot: Connector = { ...connector, kind: 'wecom', im: {
    botId: 'bot', allowedChats: [], secretHint: '••••abcd',
  } }
  vi.mocked(api.listConnectors).mockResolvedValue({ items: [bot] })
  vi.mocked(api.updateConnector).mockResolvedValue({ connector: bot })
  mount()
  const secret = await screen.findByLabelText('Bot Secret')
  expect(secret).toHaveValue('')
  expect(secret).toHaveAccessibleDescription('Secret saved. Leave blank to keep it.')
  expect(screen.queryByText('••••abcd')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(api.updateConnector).toHaveBeenNthCalledWith(1, '', 'c1', expect.objectContaining({ secret: '' })))
  await user.type(secret, 'another-secret')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(api.updateConnector).toHaveBeenNthCalledWith(2, '', 'c1', expect.objectContaining({ secret: 'another-secret' })))
  await waitFor(() => expect(secret).toHaveValue(''))
})

it('tests an unsaved WeCom draft without requiring unrelated fields or saving the connector', async () => {
  const test = vi.spyOn(api, 'testWeComConnection').mockResolvedValue({ status: 'verified' })
  const user = userEvent.setup()
  mount('new')
  await user.click(screen.getByRole('button', { name: /WeCom WebSocket/ }))
  const action = screen.getByRole('button', { name: 'Test connection' })
  expect(action).toBeDisabled()
  await user.type(screen.getByLabelText('WeCom Bot ID'), 'new-bot')
  await user.type(screen.getByLabelText('Bot Secret'), 'secret')
  await user.click(action)
  expect(await screen.findByText('WeCom accepted the credentials.')).toBeVisible()
  expect(test).toHaveBeenCalledWith('', undefined, { botId: 'new-bot', secret: 'secret' }, expect.any(AbortSignal))
  expect(api.createConnector).not.toHaveBeenCalled()
  expect(api.updateConnector).not.toHaveBeenCalled()
  await user.type(screen.getByLabelText('WeCom Bot ID'), '2')
  expect(screen.queryByText('WeCom accepted the credentials.')).not.toBeInTheDocument()
})

it('uses saved credentials when left blank and ignores results from credentials edited during a test', async () => {
  const pending = deferred<{ status: 'verified' }>()
  const test = vi.spyOn(api, 'testWeComConnection').mockResolvedValueOnce({ status: 'connected' })
    .mockReturnValueOnce(pending.promise).mockRejectedValueOnce(new ApiError(422, {
      code: 'wecom_auth_rejected', message: 'Vendor diagnostic',
    }))
  const bot: Connector = { ...connector, kind: 'wecom', status: 'connected', im: {
    botId: 'bot', allowedChats: [], secretHint: '••••abcd',
  } }
  vi.mocked(api.listConnectors).mockResolvedValue({ items: [bot] })
  const user = userEvent.setup()
  mount()
  await user.click(await screen.findByRole('button', { name: 'Test connection' }))
  expect(await screen.findByText('This connection is already online.')).toBeVisible()
  expect(test).toHaveBeenNthCalledWith(1, '', 'c1', { botId: 'bot', secret: undefined }, expect.any(AbortSignal))
  const secret = screen.getByLabelText('Bot Secret')
  await user.type(secret, 'replacement')
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(screen.getByRole('button', { name: 'Testing connection…' })).toBeDisabled()
  await user.type(secret, '2')
  expect(test.mock.calls[1][3].aborted).toBe(true)
  await act(async () => pending.resolve({ status: 'verified' }))
  expect(screen.queryByText('WeCom accepted the credentials.')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Test connection' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('WeCom rejected the credentials. Check the Bot ID and Bot Secret.')
  expect(secret).toHaveValue('replacement2')
  expect(api.updateConnector).not.toHaveBeenCalled()
})

it('saves a WeCom connection without configuring senders or creating a trigger', async () => {
  const user = userEvent.setup()
  mount('new')
  await user.click(screen.getByRole('button', { name: /WeCom WebSocket/ }))
  await user.type(screen.getByRole('textbox', { name: 'Connector name' }), 'New bot')
  await user.type(screen.getByLabelText('WeCom Bot ID'), 'bot')
  await user.type(screen.getByLabelText('Bot Secret'), 'secret')
  expect(screen.queryByRole('textbox', { name: 'Allowed WeCom user IDs' })).not.toBeInTheDocument()
  expect(screen.queryByRole('combobox', { name: 'Agent' })).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(api.createConnector).toHaveBeenCalledWith('', expect.objectContaining({
    kind: 'wecom', im: { botId: 'bot', allowedChats: [] },
  })))
})

it('isolates the team directory from cached personal connections and gives members a read-only detail', async () => {
  Object.assign(testSpace, { key: 'team', homeKey: 'team', personal: false })
  vi.mocked(api.listConnectors).mockResolvedValue({ items: [{ ...connector, name: 'Team connection' }] })
  mount()
  expect(await screen.findByRole('link', { name: /Team connection/ })).toBeVisible()
  expect(api.listConnectors).toHaveBeenCalledWith('team')
  expect(screen.queryByRole('link', { name: /Other connector/ })).not.toBeInTheDocument()
  expect(screen.queryByRole('textbox', { name: 'Connector name' })).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
})
