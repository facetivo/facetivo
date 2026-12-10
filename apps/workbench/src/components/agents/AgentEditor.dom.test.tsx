import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, expect, it, vi } from 'vitest'
import { ApiError, workbenchApi as api } from '@console/lib/api'
import type { Agent, Provider, ToolInfo } from '@console/types'
import AgentEditor from './AgentEditor'

vi.mock('@console/i18n', () => ({ useI18n: () => ({
  locale: 'en', t: (key: string) => key,
  errorText: (error: unknown) => error instanceof Error ? error.message : String(error),
  fieldText: (error: unknown) => error instanceof ApiError ? error.fields : {},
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
async function openEditor(creating = false, outboundLinked = false, availableProviders = providers) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity }, mutations: { retry: false } } })
  const onSaved = vi.fn()
  const onDirtyChange = vi.fn()
  const onCloseOutboundLink = vi.fn()
  const onStartChat = vi.fn()
  render(<QueryClientProvider client={client}><AgentEditor
    agentId={creating ? undefined : 'agent'} providers={availableProviders} home="" homeName="Wrong URL home"
    onSaved={onSaved} onDirtyChange={onDirtyChange} onDeleted={() => {}} onStartChat={onStartChat} onBack={() => {}}
    outboundLinked={outboundLinked} onCloseOutboundLink={onCloseOutboundLink}
  /></QueryClientProvider>)
  const name = await screen.findByRole('textbox', { name: 'agents.name', hidden: outboundLinked })
  if (!creating) await waitFor(() => expect(name).toHaveValue('Original'))
  return { client, name, onSaved, onDirtyChange, onCloseOutboundLink, onStartChat }
}

beforeEach(() => {
  testSpace.canManage = true
  vi.spyOn(api, 'getAgent').mockResolvedValue({ agent })
  vi.spyOn(api, 'listTools').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'externalToolCatalog').mockResolvedValue({ items: [] })
})

const agentTab = (name: string) => within(screen.getByRole('tablist', { name: 'agents.sections' })).getByRole('tab', { name })

it('enables approved external operations individually while keeping the built-in tool policy', async () => {
  vi.spyOn(api, 'getAgent').mockResolvedValue({ agent: { ...agent, tools: null } })
  vi.spyOn(api, 'externalToolCatalog').mockResolvedValue({ items: [{
    name: 'Read project', description: 'Read the project', toolName: 'external_stable_id', connectionName: 'Project tracker', interactiveOnly: true,
  }] })
  const save = vi.spyOn(api, 'updateAgent').mockResolvedValue({ agent: { ...agent, tools: null, externalTools: ['external_stable_id'], version: 2 } })
  await openEditor()
  fireEvent.click(agentTab('agents.tools'))
  expect(screen.getByRole('switch', { name: 'agents.toolsAll' })).toBeChecked()
  const list = await screen.findByRole('list', { name: 'Project tracker' })
  expect(within(list).getAllByRole('checkbox')).toHaveLength(1)
  fireEvent.click(within(list).getByRole('checkbox', { name: 'Read project' }))
  fireEvent.click(screen.getByRole('button', { name: 'agents.save' }))
  await waitFor(() => expect(save).toHaveBeenCalledWith('agent', expect.objectContaining({ tools: null, externalTools: ['external_stable_id'] })))
  expect(api.externalToolCatalog).toHaveBeenCalledWith('known-group')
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

it('locks the editable form until starting a conversation completes', async () => {
  const first = deferred<Awaited<ReturnType<typeof api.startAgentConversation>>>()
  vi.spyOn(api, 'startAgentConversation').mockReturnValue(first.promise)
  const { name, onStartChat } = await openEditor()
  fireEvent.click(screen.getByRole('button', { name: 'agents.startChat' }))
  await waitFor(() => expect(name.closest('[inert]')).not.toBeNull())
  fireEvent.change(name, { target: { value: 'Written during launch' } })
  expect(name).toHaveValue('Original')
  await act(async () => {
    first.resolve({ conversation: { ...agent, id: 'new-chat', title: 'New chat', createdBy: 'owner' } })
    await first.promise
  })
  expect(onStartChat).toHaveBeenCalledWith('new-chat', agent.groupId)
})

it('blocks saving a retired model until a replacement is picked', async () => {
  const originalProvider = providers[0]
  const originalModel = originalProvider.models[0]
  const { name } = await openEditor(false, false, [{ ...originalProvider, models: [
    { ...originalModel, enabled: false },
    { ...originalModel, id: 'replacement', displayName: 'Replacement' },
  ] }])
  fireEvent.change(name, { target: { value: 'Renamed' } })
  const save = screen.getByRole('button', { name: 'agents.save' })
  expect(screen.getByText('agents.modelUnavailable')).toBeVisible()
  expect(save).toBeDisabled()
  fireEvent.click(screen.getByRole('combobox', { name: 'agents.modelId' }))
  fireEvent.click(screen.getByRole('option', { name: 'Replacement' }))
  expect(screen.queryByText('agents.modelUnavailable')).not.toBeInTheDocument()
  expect(save).toBeEnabled()
})

it('waits for the tool directory before initializing a custom tool selection', async () => {
  const tools = deferred<{ items: ToolInfo[] }>()
  vi.mocked(api.listTools).mockReturnValue(tools.promise)
  vi.mocked(api.getAgent).mockResolvedValue({ agent: { ...agent, tools: null } })
  const save = vi.spyOn(api, 'updateAgent').mockResolvedValue({ agent: { ...agent, tools: ['context'], version: 2 } })
  await openEditor()
  fireEvent.click(agentTab('agents.tools'))
  const allTools = screen.getByRole('switch', { name: 'agents.toolsAll' })
  expect(allTools).toBeDisabled()
  await act(async () => {
    tools.resolve({ items: [{ name: 'context', description: 'Read context', provider: 'context' }] })
    await tools.promise
  })
  await waitFor(() => expect(allTools).toBeEnabled())
  fireEvent.click(allTools)
  fireEvent.click(screen.getByRole('button', { name: 'agents.save' }))
  await waitFor(() => expect(save).toHaveBeenCalledWith('agent', expect.objectContaining({ tools: ['context'] })))
})

it('shows the full tool selection and restores a custom selection after switching to all tools', async () => {
  const items = Array.from({ length: 9 }, (_, index) => ({
    name: `fixture_${index + 1}`, description: 'Read a fixture', provider: 'fixtures',
  }))
  const custom = items.slice(0, 8).map(({ name }) => name)
  vi.mocked(api.listTools).mockResolvedValue({ items })
  vi.mocked(api.getAgent).mockResolvedValue({ agent: { ...agent, tools: custom } })
  const { onDirtyChange } = await openEditor()
  fireEvent.click(agentTab('agents.tools'))
  const allTools = screen.getByRole('switch', { name: 'agents.toolsAll' })
  const list = await screen.findByRole('list', { name: 'fixtures' })
  expect(within(list).getAllByRole('listitem')).toHaveLength(items.length)
  expect(within(list).getByRole('checkbox', { name: 'fixture 8' })).toBeChecked()
  expect(within(list).getByRole('checkbox', { name: 'fixture 9' })).not.toBeChecked()
  fireEvent.click(allTools)
  expect(within(list).getAllByRole('listitem')).toHaveLength(items.length)
  expect(within(list).getByText('fixture 9')).toBeVisible()
  expect(within(list).queryByRole('checkbox')).not.toBeInTheDocument()
  expect(onDirtyChange).toHaveBeenLastCalledWith(true)
  const search = screen.getByRole('textbox', { name: 'agents.toolSearch' })
  fireEvent.change(search, { target: { value: 'fixture_9' } })
  expect(within(list).getAllByRole('listitem')).toHaveLength(1)
  expect(within(list).getByText('fixture 9')).toBeVisible()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  fireEvent.change(search, { target: { value: '' } })
  fireEvent.click(allTools)
  expect(within(list).getByRole('checkbox', { name: 'fixture 8' })).toBeChecked()
  expect(within(list).getByRole('checkbox', { name: 'fixture 9' })).not.toBeChecked()
  expect(onDirtyChange).toHaveBeenLastCalledWith(false)
})

it('uses one content language for name, description and starters and keeps instructions shared', async () => {
  const save = vi.spyOn(api, 'createAgent').mockResolvedValue({ agent })
  await openEditor(true)
  const panel = within(screen.getByRole('tabpanel', { name: 'agents.configuration' }))
  const prompt = panel.getByRole('textbox', { name: 'agents.instructions' })
  fireEvent.change(prompt, { target: { value: 'Shared instructions' } })
  expect(panel.getAllByRole('tablist', { name: 'contentLanguage.label' })).toHaveLength(1)
  fireEvent.click(panel.getByRole('button', { name: 'contentLanguage.addTranslation' }))
  fireEvent.change(screen.getByRole('textbox', { name: 'agents.name' }), { target: { value: '第二语言' } })
  const translatedDescription = screen.getByRole('textbox', { name: 'agents.description' })
  expect(translatedDescription).toHaveAttribute('lang', 'zh')
  fireEvent.change(translatedDescription, { target: { value: '中文描述' } })
  fireEvent.click(screen.getByRole('button', { name: 'agents.addStarter' }))
  const starter = screen.getByRole('textbox', { name: 'agents.starters 中文 1' })
  expect(starter).toHaveAttribute('lang', 'zh')
  fireEvent.change(starter, { target: { value: '中文问题' } })
  expect(prompt).toHaveValue('Shared instructions')
  fireEvent.click(agentTab('agents.tools'))
  fireEvent.click(screen.getByRole('button', { name: 'agents.save' }))
  const defaultName = screen.getByRole('textbox', { name: 'agents.name' })
  expect(agentTab('agents.configuration')).toHaveAttribute('aria-selected', 'true')
  expect(defaultName).toHaveFocus()
  expect(defaultName).toHaveAttribute('lang', 'en')
  expect(screen.getByText('agents.defaultNameRequired')).toBeVisible()
  expect(screen.getByRole('textbox', { name: 'agents.description' })).toHaveValue('')
  expect(screen.queryByRole('textbox', { name: 'agents.starters 中文 1' })).not.toBeInTheDocument()
  expect(prompt).toHaveValue('Shared instructions')
  expect(save).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('tab', { name: '中文' }))
  expect(screen.getByRole('textbox', { name: 'agents.name' })).toHaveValue('第二语言')
  expect(screen.getByRole('textbox', { name: 'agents.description' })).toHaveValue('中文描述')
  expect(screen.getByRole('textbox', { name: 'agents.starters 中文 1' })).toHaveValue('中文问题')
})

it('opens Tools and moves focus to the relevant section after a save error', async () => {
  vi.spyOn(api, 'updateAgent').mockRejectedValue(new ApiError(400, {
    code: 'validation_failed', message: 'Check required fields.', fields: { tools: 'The selected tool no longer exists.' },
  }))
  const { name } = await openEditor()
  expect(screen.queryByRole('tabpanel', { name: 'agents.tools' })).not.toBeInTheDocument()
  fireEvent.change(name, { target: { value: 'Renamed' } })
  fireEvent.click(screen.getByRole('button', { name: 'agents.save' }))
  const error = await screen.findByText('The selected tool no longer exists.')
  const tools = screen.getByRole('tabpanel', { name: 'agents.tools' })
  expect(tools).toContainElement(error)
  expect(error).toBeVisible()
  expect(agentTab('agents.tools')).toHaveAttribute('aria-selected', 'true')
  expect(tools.querySelector('#ag-tools')).toHaveFocus()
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
  expect(screen.getByRole('switch', { name: 'agents.asks' })).toBeDisabled()
  fireEvent.click(agentTab('agents.tools'))
  expect(screen.getByRole('switch', { name: 'agents.toolsAll' })).toBeDisabled()
  expect(screen.queryByRole('button', { name: 'agents.save' })).not.toBeInTheDocument()
  expect(screen.queryByRole('heading', { name: 'integrations.outboundChannels' })).not.toBeInTheDocument()
  expect(screen.queryByText('unavailable-group')).not.toBeInTheDocument()
  expect(screen.queryByText('Wrong URL home')).not.toBeInTheDocument()
})

it('opens the Agent’s own outbound declarations from a labeled settings section', async () => {
  const declarations = vi.spyOn(api, 'outboundChannels').mockResolvedValue({ bindings: [], connections: [] })
  const { onDirtyChange } = await openEditor()
  fireEvent.click(agentTab('agents.settings'))
  expect(screen.getByRole('tabpanel', { name: 'agents.settings' })).toBeVisible()
  expect(screen.getByRole('heading', { name: 'integrations.outboundChannels' })).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'integrations.outboundChannels' }))
  expect(await screen.findByRole('dialog', { name: 'integrations.outboundChannels' })).toBeVisible()
  expect(await screen.findByRole('link', { name: 'integrations.configureConnection' })).toBeVisible()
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
  fireEvent.click(agentTab('agents.settings'))
  fireEvent.click(screen.getByRole('button', { name: 'integrations.outboundChannels' }))
  const dialog = within(await screen.findByRole('dialog', { name: 'integrations.outboundChannels' }))
  expect(await dialog.findByText('Operations')).toBeVisible()
  expect(declarations).toHaveBeenCalledWith(testSpace.homeKey, 'agent', agent.id)
  expect(screen.queryByRole('button', { name: 'integrations.addOutbound' })).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'integrations.channelActions Operations' })).not.toBeInTheDocument()
})

it('opens the Agent’s own outbound settings when following a connection link', async () => {
  const declarations = vi.spyOn(api, 'outboundChannels').mockResolvedValue({ bindings: [], connections: [] })
  const { onCloseOutboundLink } = await openEditor(false, true)
  expect(await screen.findByRole('dialog', { name: 'integrations.outboundChannels' })).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'common.close' }))
  expect(agentTab('agents.settings')).toHaveAttribute('aria-selected', 'true')
  expect(onCloseOutboundLink).toHaveBeenCalledOnce()
  await waitFor(() => expect(declarations).toHaveBeenCalledWith('known-group', 'agent', 'agent'))
})

it('keeps core configuration together and preserves starter drafts when switching tabs', async () => {
  const { onDirtyChange } = await openEditor()
  expect(screen.getByRole('textbox', { name: 'agents.instructions' })).toHaveValue('Original instructions')
  expect(screen.getByRole('combobox', { name: 'agents.provider' })).toBeVisible()
  expect(screen.getByRole('switch', { name: 'agents.asks' })).toBeVisible()
  expect(onDirtyChange).toHaveBeenLastCalledWith(false)
  fireEvent.click(screen.getByRole('button', { name: 'agents.addStarter' }))
  const starter = screen.getByRole('textbox', { name: 'agents.starters English 1' })
  fireEvent.change(starter, { target: { value: '  Keep this starter  ' } })
  fireEvent.click(agentTab('agents.tools'))
  expect(starter).not.toBeVisible()
  expect(onDirtyChange).toHaveBeenLastCalledWith(true)
  fireEvent.click(agentTab('agents.configuration'))
  expect(screen.getByRole('textbox', { name: 'agents.starters English 1' })).toHaveValue('  Keep this starter  ')
})

it('switches the shared tab panels with arrow keys, End and Home without marking the form dirty', async () => {
  const { onDirtyChange } = await openEditor()
  const configuration = agentTab('agents.configuration')
  const tools = agentTab('agents.tools')
  const settings = agentTab('agents.settings')
  const configurationPanel = screen.getByRole('tabpanel', { name: 'agents.configuration' })
  expect(configuration).toHaveAttribute('aria-selected', 'true')
  expect(configuration).toHaveAttribute('aria-controls', configurationPanel.id)
  configuration.focus()
  fireEvent.keyDown(configuration, { key: 'ArrowRight' })
  expect(tools).toHaveFocus()
  expect(tools).toHaveAttribute('aria-selected', 'true')
  expect(configurationPanel).not.toBeVisible()
  expect(screen.getByRole('switch', { name: 'agents.toolsAll' })).toBeVisible()
  fireEvent.keyDown(tools, { key: 'End' })
  expect(settings).toHaveFocus()
  expect(settings).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByRole('combobox', { name: 'agents.visibility' })).toBeVisible()
  fireEvent.keyDown(settings, { key: 'Home' })
  expect(configuration).toHaveFocus()
  expect(configuration).toHaveAttribute('aria-selected', 'true')
  expect(configurationPanel).toBeVisible()
  expect(onDirtyChange).toHaveBeenLastCalledWith(false)
})

it('failed deletion keeps the confirmation dialog open with visible errors and retries', async () => {
  const remove = vi.spyOn(api, 'deleteAgent').mockRejectedValue(new Error('delete failed'))
  await openEditor()
  fireEvent.click(screen.getByRole('button', { name: 'workbench.moreActions' }))
  fireEvent.click(screen.getByRole('menuitem', { name: 'agents.delete' }))
  fireEvent.click(screen.getByRole('button', { name: 'agents.delete' }))
  await screen.findByText('delete failed')
  expect(screen.getByRole('dialog')).toBeInTheDocument()
  remove.mockResolvedValue(undefined)
  fireEvent.click(screen.getByRole('button', { name: 'agents.delete' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(remove).toHaveBeenCalledTimes(2)
})
