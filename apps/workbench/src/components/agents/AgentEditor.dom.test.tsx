import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, expect, it, vi } from 'vitest'
import { workbenchApi as api } from '@console/lib/api'
import type { Agent, Provider } from '@console/types'
import AgentEditor from './AgentEditor'

vi.mock('@console/i18n', () => ({ useI18n: () => ({
  locale: 'en', t: (key: string) => key,
  errorText: (error: unknown) => error instanceof Error ? error.message : String(error),
}) }))
vi.mock('@console/state/auth', () => ({ useAuth: () => ({ user: { id: 'owner' } }) }))
vi.mock('@console/state/toast', () => ({ useToast: () => ({ push: vi.fn() }) }))
const testSpace = vi.hoisted(() => ({ homeKey: 'known-group', personal: false, canManage: true,
  groups: [{ id: 'known-group', name: 'Actual group' }] }))
vi.mock('../../state/space', async (original) => ({
  ...(await original<typeof import('../../state/space')>()),
  useSpaceOrNull: () => testSpace, useSpace: () => testSpace,
}))

const agent: Agent = {
  id: 'agent', ownerId: 'owner', groupId: 'known-group', name: { en: 'Original' }, description: {},
  defaultLocale: 'en', systemPrompt: 'Original instructions', icon: 'robot', providerId: 'provider',
  modelId: 'model', contextWindow: 0, reasoningEffort: '', tools: [], asks: true, starters: {},
  visibility: 'private', access: 'owner', version: 1,
  createdAt: '2026-01-01T00:00:00Z', updatedAt: '2026-01-01T00:00:00Z',
}
const providers: Provider[] = [{
  id: 'provider', slug: 'provider', name: 'Provider', kind: 'openai', reasoning: '', cache: false,
  baseUrl: '', enabled: true, version: 1, credentialHint: '', hasCredential: false,
  createdAt: agent.createdAt, updatedAt: agent.updatedAt,
  models: [{ id: 'model', enabled: true, purpose: 'chat', displayName: 'Model', contextWindows: [], reasoningEfforts: [], maxOutputTokens: 0, tools: true, vision: false }],
}]
function deferred<T>() {
  let resolve!: (result: T) => void
  const promise = new Promise<T>((yes) => { resolve = yes })
  return { promise, resolve }
}
async function openEditor(creating = false, outboundLinked = false) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity }, mutations: { retry: false } } })
  const onSaved = vi.fn()
  const onDirtyChange = vi.fn()
  const onCloseOutboundLink = vi.fn()
  render(<QueryClientProvider client={client}><AgentEditor
    agentId={creating ? undefined : 'agent'} providers={providers} home="" homeName="Wrong URL home"
    onSaved={onSaved} onDirtyChange={onDirtyChange} onDeleted={() => {}} onStartChat={() => {}} onBack={() => {}}
    outboundLinked={outboundLinked} onCloseOutboundLink={onCloseOutboundLink}
  /></QueryClientProvider>)
  const name = await screen.findByRole('textbox', { name: 'agents.name', hidden: outboundLinked })
  if (!creating) await waitFor(() => expect(name).toHaveValue('Original'))
  return { client, name, onSaved, onDirtyChange, onCloseOutboundLink }
}

beforeEach(() => {
  testSpace.canManage = true
  vi.spyOn(api, 'getAgent').mockResolvedValue({ agent })
  vi.spyOn(api, 'listTools').mockResolvedValue({ items: [] })
})

it('preserves edits made while saving and uses the returned version for the next save', async () => {
  const first = deferred<{ agent: Agent }>()
  const update = vi.spyOn(api, 'updateAgent').mockReturnValueOnce(first.promise)
  const { name, onSaved } = await openEditor()
  expect(screen.getByText('Actual group')).toBeInTheDocument()
  expect(screen.queryByText('Wrong URL home')).not.toBeInTheDocument()
  fireEvent.change(name, { target: { value: 'Sent name' } })
  fireEvent.click(screen.getByRole('button', { name: 'agents.save' }))
  await waitFor(() => expect(update).toHaveBeenCalledTimes(1))
  fireEvent.change(name, { target: { value: 'Newer draft' } })
  await act(async () => { first.resolve({ agent: { ...agent, name: { en: 'Sent name' }, version: 2 } }); await first.promise })
  expect(name).toHaveValue('Newer draft')
  expect(onSaved).toHaveBeenLastCalledWith(expect.objectContaining({ version: 2 }), true)
  update.mockResolvedValue({ agent: { ...agent, name: { en: 'Newer draft' }, version: 3 } })
  fireEvent.click(screen.getByRole('button', { name: 'agents.save' }))
  await waitFor(() => expect(update).toHaveBeenCalledTimes(2))
  expect(update).toHaveBeenLastCalledWith('agent', expect.objectContaining({ name: { en: 'Newer draft' }, expectedVersion: 2 }))
  await waitFor(() => expect(onSaved).toHaveBeenLastCalledWith(expect.objectContaining({ version: 3 }), false))
})

it('creation responses preserve newer drafts and subsequent saves update the created Agent rather than creating again', async () => {
  const first = deferred<{ agent: Agent }>()
  const create = vi.spyOn(api, 'createAgent').mockReturnValue(first.promise)
  const update = vi.spyOn(api, 'updateAgent').mockResolvedValue({ agent: { ...agent, name: { en: 'Newer draft' }, version: 2 } })
  const { name, onSaved } = await openEditor(true)
  fireEvent.change(name, { target: { value: 'Sent name' } })
  fireEvent.click(screen.getByRole('button', { name: 'agents.save' }))
  await waitFor(() => expect(create).toHaveBeenCalledTimes(1))
  fireEvent.change(name, { target: { value: 'Newer draft' } })
  await act(async () => { first.resolve({ agent: { ...agent, name: { en: 'Sent name' } } }); await first.promise })
  expect(name).toHaveValue('Newer draft')
  expect(onSaved).toHaveBeenLastCalledWith(expect.anything(), true)
  fireEvent.click(screen.getByRole('button', { name: 'agents.save' }))
  await waitFor(() => expect(update).toHaveBeenCalledWith('agent', expect.objectContaining({ name: { en: 'Newer draft' }, expectedVersion: 1 })))
  expect(create).toHaveBeenCalledTimes(1)
})

it('new versions update the baseline when unedited and subsequent saves carry the new version', async () => {
  const update = vi.spyOn(api, 'updateAgent').mockResolvedValue({ agent: { ...agent, version: 3 } })
  const { client, name, onDirtyChange } = await openEditor()
  act(() => client.setQueryData(['agent', 'agent'], { agent: { ...agent, name: { en: 'Server name' }, version: 2 } }))
  await waitFor(() => expect(name).toHaveValue('Server name'))
  expect(onDirtyChange).toHaveBeenLastCalledWith(false)
  fireEvent.change(name, { target: { value: 'My edit' } })
  fireEvent.click(screen.getByRole('button', { name: 'agents.save' }))
  await waitFor(() => expect(update).toHaveBeenCalledWith('agent', expect.objectContaining({ expectedVersion: 2 })))
})

it('keeps a shared Agent read-only and omits the ownership label when the group name is unavailable', async () => {
  vi.mocked(api.getAgent).mockResolvedValue({ agent: { ...agent, access: 'shared', groupId: 'unavailable-group', tools: null } })
  const { name } = await openEditor()
  expect(name).toHaveAttribute('readonly')
  expect(screen.getByRole('textbox', { name: 'agents.instructions' })).toHaveAttribute('readonly')
  fireEvent.click(screen.getByText('agents.tools', { selector: 'summary > span' }))
  expect(screen.getByRole('switch', { name: 'agents.toolsAll' })).toBeDisabled()
  expect(screen.getByRole('switch', { name: 'agents.asks' })).toBeDisabled()
  expect(screen.queryByRole('button', { name: 'agents.save' })).not.toBeInTheDocument()
  expect(screen.queryByRole('heading', { name: 'integrations.outboundChannels' })).not.toBeInTheDocument()
  expect(screen.queryByText('unavailable-group')).not.toBeInTheDocument()
  expect(screen.queryByText('Wrong URL home')).not.toBeInTheDocument()
})

it('opens the Agent’s own outbound declarations from a labeled settings section', async () => {
  const declarations = vi.spyOn(api, 'outboundChannels').mockResolvedValue({ bindings: [], connections: [] })
  const { onDirtyChange } = await openEditor()
  expect(screen.getByRole('heading', { name: 'integrations.outboundChannels' })).toBeVisible()
  expect(screen.getByRole('link', { name: 'integrations.outboundChannels' })).toHaveAttribute('href', '#ag-outbound')
  fireEvent.click(screen.getByRole('button', { name: 'common.edit integrations.outboundChannels' }))
  expect(await screen.findByRole('dialog', { name: 'integrations.outboundChannels' })).toBeVisible()
  expect(await screen.findByRole('heading', { name: 'integrations.agentOutbound' })).toBeVisible()
  await waitFor(() => expect(declarations).toHaveBeenCalledWith('known-group', 'agent', 'agent'))
  expect(onDirtyChange).toHaveBeenLastCalledWith(false)
})

it('shows inherited team Agent channels without mutation controls to a team member', async () => {
  testSpace.canManage = false
  vi.mocked(api.getAgent).mockResolvedValue({ agent: { ...agent, access: 'shared' } })
  const declarations = vi.spyOn(api, 'outboundChannels').mockResolvedValue({ bindings: [{
    id: 'channel', kind: 'send', ownerType: 'agent', ownerId: agent.id, name: 'Operations', enabled: true,
  }], connections: [] })
  await openEditor()
  fireEvent.click(screen.getByRole('button', { name: 'integrations.viewChannels integrations.outboundChannels' }))
  expect(await screen.findByText('Operations')).toBeVisible()
  expect(declarations).toHaveBeenCalledWith(testSpace.homeKey, 'agent', agent.id)
  expect(screen.queryByRole('button', { name: 'integrations.addOutbound' })).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'integrations.channelActions Operations' })).not.toBeInTheDocument()
})

it('opens the Agent’s own outbound settings when following a connection link', async () => {
  const declarations = vi.spyOn(api, 'outboundChannels').mockResolvedValue({ bindings: [], connections: [] })
  const { onCloseOutboundLink } = await openEditor(false, true)
  expect(await screen.findByRole('dialog', { name: 'integrations.outboundChannels' })).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'common.close' }))
  expect(onCloseOutboundLink).toHaveBeenCalledOnce()
  await waitFor(() => expect(declarations).toHaveBeenCalledWith('known-group', 'agent', 'agent'))
})

it('keeps core configuration visible and preserves starter drafts and unsaved state when collapsed', async () => {
  const { onDirtyChange } = await openEditor()
  expect(screen.getByRole('textbox', { name: 'agents.instructions' })).toHaveValue('Original instructions')
  expect(screen.getByRole('combobox', { name: 'agents.provider' })).toBeVisible()
  expect(screen.getByRole('switch', { name: 'agents.asks' })).toBeVisible()
  const summary = screen.getByText('agents.starters', { selector: 'summary > span' })
  expect(summary.closest('details')).not.toHaveAttribute('open')
  fireEvent.click(summary)
  expect(onDirtyChange).toHaveBeenLastCalledWith(false)
  fireEvent.click(screen.getByRole('button', { name: 'agents.addStarter' }))
  const starter = screen.getByRole('textbox', { name: 'agents.starters English 1' })
  fireEvent.change(starter, { target: { value: '  Keep this starter  ' } })
  fireEvent.click(summary)
  expect(starter).not.toBeVisible()
  expect(onDirtyChange).toHaveBeenLastCalledWith(true)
  fireEvent.click(summary)
  expect(screen.getByRole('textbox', { name: 'agents.starters English 1' })).toHaveValue('  Keep this starter  ')
})

it('keeps both chapter controls in sync when jumping and scrolling without marking the form dirty', async () => {
  const { onDirtyChange } = await openEditor()
  const target = screen.getByText('agents.tools', { selector: 'summary > span' }).closest('details')!
  const area = target.closest<HTMLElement>('.ag-scroll')!
  const picker = screen.getByRole('combobox', { name: 'agents.sections' })
  const tools = screen.getByRole('link', { name: 'agents.tools' })
  area.scrollTo = vi.fn()
  Object.defineProperties(area, { clientHeight: { value: 500 }, scrollHeight: { value: 1000 } })
  expect(picker).toHaveValue('identity')
  fireEvent.change(picker, { target: { value: 'tools' } })
  expect(target).toHaveAttribute('open')
  expect(area.scrollTo).toHaveBeenCalledWith({ behavior: 'smooth', top: 0 })
  expect(tools).toHaveAttribute('aria-current', 'location')
  expect(screen.getByRole('switch', { name: 'agents.toolsAll' })).toBeVisible()
  area.scrollTop = 500
  fireEvent.scroll(area)
  expect(picker).toHaveValue('advanced')
  expect(tools).not.toHaveAttribute('aria-current')
  fireEvent.click(screen.getByRole('link', { name: 'agents.identity' }))
  expect(picker).toHaveValue('identity')
  expect(onDirtyChange).toHaveBeenLastCalledWith(false)
})

it('failed deletion keeps the confirmation dialog open with visible errors and retries', async () => {
  const remove = vi.spyOn(api, 'deleteAgent').mockRejectedValue(new Error('delete failed'))
  await openEditor()
  fireEvent.click(screen.getByText('agents.advanced', { selector: 'summary > span' }))
  fireEvent.click(screen.getByRole('button', { name: 'agents.delete' }))
  fireEvent.click(screen.getAllByRole('button', { name: 'agents.delete' }).at(-1)!)
  await screen.findByText('delete failed')
  expect(screen.getByRole('dialog')).toBeInTheDocument()
  remove.mockResolvedValue(undefined)
  fireEvent.click(screen.getAllByRole('button', { name: 'agents.delete' }).at(-1)!)
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(remove).toHaveBeenCalledTimes(2)
})
