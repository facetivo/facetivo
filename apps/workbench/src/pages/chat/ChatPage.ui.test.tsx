import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { workbenchApi as api } from '@console/lib/api'
import * as images from '@console/lib/images'
import type { Agent, BriefSummary, Connector, Conversation, ConversationSnapshot, ConversationTurn, Dashboard, Provider } from '@console/types'
import { makeOptimistic, type ConversationState } from './state/conversationStore'
import { shortenWorkspaceURL } from '../../routing/workspaceUrl'

const fixture = vi.hoisted(() => ({
  states: new Map<string | null, ConversationState>(),
  dispatch: vi.fn(), push: vi.fn(), collapse: vi.fn(), reconnect: vi.fn(),
}))
vi.mock('@console/i18n', () => ({ useI18n: () => ({
  t: (key: string, params?: Record<string, unknown>) => `${key}${params ? ` ${Object.values(params).join(' ')}` : ''}`,
  errorText: (error: Error) => error.message, fieldText: () => ({}), relative: () => 'just now', locale: 'en',
}) }))
vi.mock('@console/state/auth', () => ({ useAuth: () => ({ user: { id: 'u' } }) }))
vi.mock('@console/state/toast', () => ({ useToast: () => ({ push: fixture.push }) }))
vi.mock('../../state/space', async (original) => {
  const actual = await original<typeof import('../../state/space')>()
  return { ...actual, useSpace: () => ({ key: 'me', personal: true, homeKey: '', href: (path = '') => actual.spaceHref('me', path) }) }
})
vi.mock('../shell/Shell', () => ({ useShell: () => ({
  phone: false, shellWidth: 1400, railWidth: 240, artifactsExpanded: false, setArtifactsExpanded: fixture.collapse,
}) }))
vi.mock('./state/conversationStore', async (original) => {
  const actual = await original<typeof import('./state/conversationStore')>()
  const store = (id: string | null) => ({ acquire: () => true, release: () => {}, dispatch: fixture.dispatch,
    reconnect: fixture.reconnect, follow: () => {}, getState: () => fixture.states.get(id)! })
  return { ...actual, useConversationStore: (_scope: string, id: string | null) => ({ store: store(id), state: fixture.states.get(id)! }),
    getConversationStore: (_scope: string, id: string) => store(id) }
})
vi.mock('./composer/ScratchpadDialog', () => ({ default: () => null }))
vi.mock('../../components/artifacts/ArtifactBody', () => ({ default: () => null }))
vi.mock('../dashboards/board/DashboardPage', () => ({ DashboardPage: ({ boardId, embedded }: { boardId: string; embedded: boolean }) =>
  <div role="region" aria-label="Dashboard editor" data-embedded={embedded}>{boardId}</div>,
}))
import { ChatPage } from './ChatPage'
import { ConversationHistoryPage } from './ConversationHistory'

const conversation: Conversation = {
  id: 'c1', title: 'A saved conversation', providerId: 'p', modelId: 'model', version: 1,
  contextWindow: 0, reasoningEffort: '', tools: null, asks: true, systemPrompt: '', createdBy: 'u',
  createdAt: '2026-01-01T00:00:00Z', updatedAt: '2026-01-01T00:00:00Z',
}
const provider: Provider = {
  id: 'p', slug: 'p', name: 'Provider', kind: 'openai', enabled: true, reasoning: '', cache: false,
  baseUrl: '', version: 1, credentialHint: '', hasCredential: true, createdAt: '', updatedAt: '',
  models: [{ id: 'model', displayName: 'Model', enabled: true, vision: true, tools: true, maxOutputTokens: 1024, contextWindows: [], reasoningEfforts: [] }],
}
const agent: Agent = {
  id: 'agent', ownerId: 'u', name: { en: 'Configured analyst' }, description: { en: 'Uses configured analysis tools' },
  defaultLocale: 'en', starters: { en: ['Review the supplied data', 'Explain the existing query'] },
  providerId: 'p', modelId: 'model', contextWindow: 0, reasoningEffort: '',
  systemPrompt: '', icon: '', tools: null, asks: true, visibility: 'private', access: 'owner', version: 1,
  createdAt: '', updatedAt: '',
}
const runningTurn: ConversationTurn = {
  id: 'turn', conversationId: 'c1', userMessageId: 'q', clientMessageId: 'q', status: 'running',
  stepIndex: 1, version: 1, createdAt: conversation.createdAt, updatedAt: conversation.updatedAt,
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  Element.prototype.scrollTo = vi.fn()
  Element.prototype.scrollIntoView = vi.fn()
  fixture.states.clear()
  fixture.states.set(null, { snapshot: null, optimistic: null, connection: 'connected', error: null, requestError: null,
    busy: false, submission: null, interaction: null })
  fixture.states.set('c1', { ...fixture.states.get(null)!, snapshot: {
    conversation, items: [], tools: [], turn: null, pending: null, cursor: 0,
    context: { window: 0, used: 0, system: 0, tools: 0, conversation: 0, measured: false },
  } as ConversationSnapshot })
  vi.spyOn(api, 'listConversations').mockResolvedValue({ items: [conversation], nextCursor: '' })
  vi.spyOn(api, 'listProviders').mockResolvedValue({ items: [provider], total: 1, page: 1, pageSize: 100 })
  vi.spyOn(api, 'listAgents').mockResolvedValue({ items: [agent], total: 1, page: 1, pageSize: 50 })
  vi.spyOn(api, 'listPresets').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 100 })
  vi.spyOn(api, 'listBriefs').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 25 })
  vi.spyOn(api, 'effectiveHandbookDefaults').mockResolvedValue({ effective: { guidelineIds: [], briefIds: [] }, briefs: [] })
  vi.spyOn(api, 'conversationPresets').mockResolvedValue({ installed: [], assembly: {} })
})
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

function setup(path = '/s/me') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(<QueryClientProvider client={client}><MemoryRouter initialEntries={[path]}><Routes>
    <Route path="/s/me/history" element={<ConversationHistoryPage />} />
    <Route path="/s/me" element={<ChatPage />} /><Route path="/s/me/c/:conversationId" element={<ChatPage />} />
  </Routes></MemoryRouter></QueryClientProvider>)
}

it('new home uses the shared page heading and keeps the task composer and selected agent starters together', async () => {
  const user = userEvent.setup()
  sessionStorage.setItem('facetivo.chat.draft:u:me:new', 'Keep this draft')
  const create = vi.spyOn(api, 'createConversation').mockResolvedValue({ conversation })
  vi.spyOn(api, 'conversationSnapshot').mockResolvedValue(fixture.states.get('c1')!.snapshot!)
  const submit = vi.spyOn(api, 'submitConversationTurn').mockResolvedValue({ turn: runningTurn,
    message: makeOptimistic('c1', 'submitted', 'Keep this draft Review the supplied data') })
  setup()
  const editor = screen.getByRole('textbox', { name: 'workbench.placeholder' })
  const pageHead = document.querySelector<HTMLElement>('.wb-main-head')!
  expect(pageHead).toHaveAttribute('data-variant', 'page')
  expect(within(pageHead).getByRole('heading', { level: 1, name: 'nav.conversations' })).toHaveClass('wb-page-title')
  expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1)
  expect(within(pageHead).getByRole('link', { name: 'workbench.history' })).toHaveAttribute('href', '/s/me/history')
  expect(screen.getAllByRole('heading', { name: 'workbench.homeTitle' })).toHaveLength(1)
  expect(screen.getByRole('heading', { level: 2, name: 'workbench.homeTitle' })).toHaveClass('wb-landing-title')
  const landing = document.querySelector('.wb-landing')!
  expect(landing.firstElementChild?.contains(screen.getByRole('heading', { name: 'workbench.homeTitle' }))).toBe(true)
  expect(landing.children[1]).toHaveClass('wb-chat-home-composer')
  expect(document.querySelector('.wb-chat-home-composer')?.contains(editor)).toBe(true)
  expect(document.querySelector('.wb-landing > .wb-hint')).toBeNull()
  expect(screen.queryByText('Review the supplied data')).toBeNull()
  const agentControl = await screen.findByRole('button', { name: 'workbench.agent: workbench.defaultAgent' })
  expect(editor.compareDocumentPosition(agentControl) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  await user.click(agentControl)
  const agentDialog = screen.getByRole('dialog', { name: 'workbench.agent' })
  await user.click(within(agentDialog).getByRole('button', { name: /Configured analyst/ }))
  expect(screen.getByRole('textbox', { name: 'workbench.placeholder' })).toBe(editor)
  expect(editor).toHaveTextContent('Keep this draft')
  const starters = document.querySelector('.wb-starters')!
  expect(within(starters as HTMLElement).getAllByRole('button').map((button) => button.textContent)).toEqual(agent.starters.en)
  await user.click(screen.getByRole('button', { name: 'Review the supplied data' }))
  await waitFor(() => expect(editor).toHaveTextContent('Keep this draft Review the supplied data'))
  expect(submit).not.toHaveBeenCalled()
  expect(editor).toHaveFocus()
  expect(screen.getByRole('button', { name: 'workbench.send' })).toBeEnabled()
  expect(document.querySelector('.wb-composer-agent-model')).toBeNull()
  expect(document.querySelector('.wb-composer-bar')?.textContent).not.toContain('Model')
  await user.click(screen.getByRole('button', { name: 'workbench.send' }))
  await waitFor(() => expect(submit).toHaveBeenCalledWith('c1', expect.objectContaining({ content: 'Keep this draft Review the supplied data' })))
  expect(create).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ agentId: 'agent', providerId: 'p', modelId: 'model' }))
  await waitFor(() => expect(screen.getByRole('textbox', { name: 'workbench.renameTitle' })).toHaveValue(conversation.title))
  const detailHead = document.querySelector<HTMLElement>('.wb-main-head')!
  expect(detailHead).toHaveAttribute('data-variant', 'workspace')
  expect(within(detailHead).getByRole('textbox', { name: 'workbench.renameTitle' })).toHaveClass('wb-resource-title')
  expect(within(detailHead).getByRole('button', { name: 'shared.title' }).closest('.wb-main-slot')).toBeNull()
  expect(document.querySelector('.wb-landing')).toBeNull()
  expect(document.querySelector('.wb-conversation > .wb-composer-band')?.contains(screen.getByRole('textbox', { name: 'workbench.placeholder' }))).toBe(true)
})

it('links recent work from the home composer and searches history without loading the chat runtime', async () => {
  const user = userEvent.setup()
  const home = setup()
  const recent = await screen.findByRole('link', { name: conversation.title })
  expect(recent).toHaveAttribute('href', '/s/me/c/c1')
  expect(screen.getByRole('link', { name: 'workbench.history' })).toHaveAttribute('href', '/s/me/history')
  home.unmount()
  vi.clearAllMocks()
  setup('/s/me/history')
  expect(screen.getByRole('link', { name: 'workbench.new' })).toHaveAttribute('href', '/s/me')
  const head = document.querySelector<HTMLElement>('.wb-main-head')!
  expect(head).toHaveAttribute('data-variant', 'page')
  expect(within(head).getByRole('heading', { name: 'workbench.history', level: 1 })).toHaveClass('wb-page-title')
  expect(document.querySelector('.resource-directory-head')).toHaveTextContent('workbench.contextConversation')
  expect(document.querySelector('.resource-directory-head')).toHaveTextContent('workbench.lastActivity')
  expect(screen.queryByRole('textbox', { name: 'workbench.placeholder' })).toBeNull()
  await user.type(screen.getByRole('textbox', { name: 'workbench.searchHistory' }), 'saved')
  await waitFor(() => expect(api.listConversations).toHaveBeenCalledWith(expect.objectContaining({ q: 'saved' })))
  expect(api.listProviders).not.toHaveBeenCalled()
  expect(api.listAgents).not.toHaveBeenCalled()
})

it('resizing preserves the writing minimum and leaves room for the toolbar', async () => {
  setup()
  await waitFor(() => expect(screen.getByRole('button', { name: 'workbench.send' })).toBeDisabled())
  const editor = screen.getByRole('textbox', { name: 'workbench.placeholder' })
  const composer = editor.closest('.wb-composer') as HTMLElement
  editor.style.minHeight = '112px'
  Object.defineProperty(composer, 'offsetHeight', { configurable: true, get: () => parseFloat(composer.style.height) || 240 })
  Object.defineProperty(editor, 'offsetHeight', { configurable: true, get: () => composer.offsetHeight - 128 })
  const handle = screen.getByRole('separator', { name: 'workbench.resizeComposer' })
  fireEvent.keyDown(handle, { key: 'ArrowDown' })
  expect(composer.style.height).toBe('240px')
  fireEvent.keyDown(handle, { key: 'ArrowUp' })
  expect(composer.style.height).toBe('264px')
  fireEvent.keyDown(handle, { key: 'ArrowDown' })
  fireEvent.keyDown(handle, { key: 'ArrowDown' })
  expect(composer.style.height).toBe('240px')
  expect(screen.getByRole('textbox', { name: 'workbench.placeholder' })).toBe(editor)
})

it('restores the selected agent with a new draft and clears the saved target when the draft is sent', async () => {
  const user = userEvent.setup()
  const key = 'facetivo.chat.draft:u:me:new'
  sessionStorage.setItem(key, 'Return to this task')
  const first = setup()
  await user.click(await screen.findByRole('button', { name: 'Configured analyst' }))
  first.unmount()
  expect(sessionStorage.getItem(`${key}:target`)).not.toContain('systemPrompt')
  setup()
  await screen.findByRole('heading', { name: 'Configured analyst' })
  expect(screen.getByRole('textbox', { name: 'workbench.placeholder' })).toHaveTextContent('Return to this task')
  const create = vi.spyOn(api, 'createConversation').mockResolvedValue({ conversation })
  vi.spyOn(api, 'conversationSnapshot').mockResolvedValue(fixture.states.get('c1')!.snapshot!)
  vi.spyOn(api, 'submitConversationTurn').mockResolvedValue({ turn: runningTurn, message: makeOptimistic('c1', 'submitted', 'Return to this task') })
  await user.click(screen.getByRole('button', { name: 'workbench.send' }))
  await waitFor(() => expect(create).toHaveBeenCalledWith(expect.objectContaining({ agentId: agent.id })))
  await waitFor(() => expect(sessionStorage.getItem(`${key}:target`)).toBeNull())
})

it('preserves text and requires a new choice when the draft agent changed', async () => {
  const user = userEvent.setup()
  sessionStorage.setItem('facetivo.chat.draft:u:me:new', 'Check access')
  const first = setup()
  await user.click(await screen.findByRole('button', { name: 'Configured analyst' }))
  first.unmount()
  vi.mocked(api.listAgents).mockResolvedValue({ items: [{ ...agent, version: 2 }], total: 1, page: 1, pageSize: 50 })
  setup()
  await screen.findByText('workbench.reselectDraftTarget')
  expect(screen.getByRole('button', { name: 'workbench.send' })).toBeDisabled()
  expect(screen.getByRole('textbox', { name: 'workbench.placeholder' })).toHaveTextContent('Check access')
  await user.click(screen.getByRole('button', { name: 'Configured analyst' }))
  expect(screen.getByRole('button', { name: 'workbench.send' })).toBeEnabled()
  expect(screen.queryByText('workbench.reselectDraftTarget')).toBeNull()
})

it('restores an explicitly chosen model and its settings instead of using the most recent thread', async () => {
  const user = userEvent.setup()
  const second: Provider['models'][number] = { ...provider.models[0], id: 'second', displayName: 'Second', reasoningEfforts: ['low', 'high'] }
  vi.mocked(api.listProviders).mockResolvedValue({ items: [{ ...provider, models: [...provider.models, second] }], total: 1, page: 1, pageSize: 100 })
  sessionStorage.setItem('facetivo.chat.draft:u:me:new', 'Keep my model')
  const first = setup()
  await user.click(await screen.findByRole('button', { name: 'workbench.model: Model' }))
  await user.click(screen.getByRole('button', { name: 'Second' }))
  await user.click(screen.getByRole('button', { name: 'workbench.model: Second' }))
  await user.selectOptions(screen.getByRole('combobox', { name: 'workbench.effort' }), 'high')
  first.unmount()
  setup()
  await user.click(await screen.findByRole('button', { name: 'workbench.model: Second' }))
  expect(screen.getByRole('combobox', { name: 'workbench.effort' })).toHaveValue('high')
})

it('no enabled provider is a compact inline status without replacing or disabling the draft editor', async () => {
  vi.spyOn(api, 'listProviders').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 100 })
  sessionStorage.setItem('facetivo.chat.draft:u:me:new', 'Draft without a provider')
  setup()
  const info = await within(document.querySelector<HTMLElement>('.wb-composer')!).findByRole('status')
  expect(info.closest('.wb-composer')).not.toBeNull()
  expect(info).toHaveAttribute('role', 'status')
  expect(screen.getByRole('textbox', { name: 'workbench.placeholder' })).toHaveTextContent('Draft without a provider')
  expect(screen.getByRole('button', { name: 'workbench.send' })).toBeDisabled()
  expect(screen.getAllByRole('heading', { name: 'workbench.homeTitle' })).toHaveLength(1)
})

it('history keeps title, time and a keyboard-focusable delete action in the same row', async () => {
  const user = userEvent.setup()
  const remove = vi.spyOn(api, 'deleteConversation').mockResolvedValue(undefined)
  setup('/s/me/history')
  const title = await screen.findByRole('link', { name: conversation.title })
  const row = title.closest('.wb-chat-history-row')!
  expect(row.children).toHaveLength(3)
  expect(row.querySelector('time')).toHaveAttribute('dateTime', conversation.updatedAt)
  const action = within(row as HTMLElement).getByRole('button', { name: `common.delete ${conversation.title}` })
  title.focus()
  await user.tab()
  expect(action).toHaveFocus()
  await user.keyboard('{Enter}')
  expect(remove).not.toHaveBeenCalled()
  const modal = screen.getByRole('dialog', { name: 'workbench.deleteTitle' })
  await user.click(within(modal).getByRole('button', { name: 'common.cancel' }))
  expect(remove).not.toHaveBeenCalled()
})

it.each([
  ['workbench.agent: workbench.defaultAgent', 'workbench.agent'],
  ['workbench.model: Model', 'workbench.model'],
])('keeps %s inside a narrow viewport even when its trigger is near the left edge', async (triggerName, dialogName) => {
  vi.stubGlobal('innerWidth', 320)
  vi.stubGlobal('innerHeight', 844)
  vi.stubGlobal('visualViewport', null)
  const user = userEvent.setup()
  setup()
  const trigger = await screen.findByRole('button', { name: triggerName })
  vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(new DOMRect(24, 560, 32, 32))
  await user.click(trigger)
  const dialog = screen.getByRole('dialog', { name: dialogName })
  expect(dialog.style.width).toBe('304px')
  expect(dialog.style.left).toBe('8px')
  expect(dialog.style.right).toBe('')
  expect(dialog.style.bottom).toBe('290px')
  expect(dialog.style.maxHeight).toBe('384px')
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
})

it('repositions an open agent picker inside the visual viewport when the keyboard changes it', async () => {
  vi.stubGlobal('innerWidth', 390)
  vi.stubGlobal('innerHeight', 844)
  const viewport = Object.assign(new EventTarget(), { offsetLeft: 0, offsetTop: 0, width: 390, height: 844 })
  vi.stubGlobal('visualViewport', viewport)
  const user = userEvent.setup()
  setup()
  const trigger = await screen.findByRole('button', { name: 'workbench.agent: workbench.defaultAgent' })
  vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(new DOMRect(40, 560, 32, 32))
  await user.click(trigger)
  const dialog = screen.getByRole('dialog', { name: 'workbench.agent' })
  const selected = within(dialog).getByRole('button', { name: /workbench.defaultAgent/ })
  expect(selected).toHaveFocus()
  Object.assign(viewport, { offsetLeft: 20, offsetTop: 100, width: 280, height: 300 })
  act(() => viewport.dispatchEvent(new Event('resize')))
  expect(dialog.style.width).toBe('264px')
  expect(dialog.style.left).toBe('28px')
  expect(dialog.style.bottom).toBe('452px')
  expect(dialog.style.maxHeight).toBe('284px')
  expect(selected).toHaveFocus()
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
})

async function openHandbook(user: ReturnType<typeof userEvent.setup>) {
  const trigger = screen.getByRole('button', { name: 'workbench.moreActions' })
  await user.click(trigger)
  const menu = screen.getByRole('dialog', { name: 'workbench.moreActions' })
  await user.click(within(menu).getByRole('button', { name: 'handbook.title' }))
  return trigger
}

it('keeps model and agent names in the bottom toolbar and out of More actions', async () => {
  const user = userEvent.setup()
  setup()
  const agent = await screen.findByRole('button', { name: 'workbench.agent: workbench.defaultAgent' })
  const model = await screen.findByRole('button', { name: 'workbench.model: Model' })
  const pickers = document.querySelector('.wb-composer-bar .wb-composer-pickers')!
  expect(pickers).toContainElement(agent)
  expect(pickers).toContainElement(model)
  expect(agent).toHaveTextContent('workbench.defaultAgent')
  expect(model.textContent).toBe('Model')
  expect(pickers.querySelector('.wb-picker-kind')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'workbench.moreActions' }))
  const menu = screen.getByRole('dialog', { name: 'workbench.moreActions' })
  expect(within(menu).queryByRole('button', { name: /workbench.agent|workbench.model/ })).toBeNull()
  expect(within(menu).getByRole('button', { name: 'handbook.title' })).toBeVisible()
  expect(within(menu).getByRole('button', { name: 'integrations.outboundChannels' })).toBeVisible()
})

it('left aligns a popover to its trigger when there is enough room to its right', async () => {
  vi.stubGlobal('innerWidth', 1440)
  vi.stubGlobal('visualViewport', null)
  const user = userEvent.setup()
  setup()
  const trigger = await screen.findByRole('button', { name: 'workbench.model: Model' })
  vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(new DOMRect(400, 560, 120, 32))
  await user.click(trigger)
  expect(screen.getByRole('dialog', { name: 'workbench.model' }).style.left).toBe('400px')
})

it('model picker has a visible label, keeps keyboard focus inside its dialog and restores the trigger on Escape', async () => {
  const user = userEvent.setup()
  setup()
  const trigger = await screen.findByRole('button', { name: 'workbench.model: Model' })
  await user.click(trigger)
  const option = within(screen.getByRole('dialog', { name: 'workbench.model' })).getByRole('button', { name: 'Model' })
  expect(option).toHaveFocus()
  await user.tab()
  expect(option).toHaveFocus()
  await user.keyboard('{Escape}')
  expect(screen.queryByRole('dialog', { name: 'workbench.model' })).toBeNull()
  expect(trigger).toHaveFocus()
})

it('ordinary and ask-user drafts stay independent while the question is collapsed and reopened', async () => {
  const user = userEvent.setup()
  const state = fixture.states.get('c1')!
  const pending = { id: 'ask', turnId: 'turn', version: 1, question: 'Choose the data to use', options: [], multiple: false }
  state.snapshot = { ...state.snapshot!, pending,
    turn: { ...runningTurn, status: 'waiting' }, tools: [{ id: 'ask', name: 'ask_user', turnId: 'turn', status: 'awaiting_input',
      arguments: '{}', conversationId: 'c1', version: 1, createdAt: conversation.createdAt }],
  }
  sessionStorage.setItem('facetivo.chat.draft:u:me:c1', 'Ordinary message draft')
  setup('/s/me/c/c1')
  const ordinaryEditor = document.querySelector('.wb-rich-input')!
  expect(ordinaryEditor).toHaveTextContent('Ordinary message draft')
  const answer = screen.getByRole('textbox', { name: 'workbench.questionAnswerLabel' })
  fireEvent.change(answer, { target: { value: 'Only the supplied data' } })
  await user.click(screen.getByRole('button', { name: 'workbench.collapseQuestion' }))
  expect(screen.queryByRole('textbox', { name: 'workbench.questionAnswerLabel' })).toBeNull()
  expect(document.querySelector('.wb-rich-input')).toBe(ordinaryEditor)
  const reopen = within(document.querySelector('.wb-option-band') as HTMLElement).getByRole('button', { name: /workbench.expandQuestion/ })
  expect(reopen).toHaveFocus()
  await user.click(reopen)
  expect(screen.getByRole('textbox', { name: 'workbench.questionAnswerLabel' })).toHaveValue('Only the supplied data')
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:c1')).toBe('Ordinary message draft')
  expect(JSON.parse(sessionStorage.getItem('facetivo.chat.question:u:me:turn:ask:1')!)).toMatchObject({ own: 'Only the supplied data' })
})

it('tool evidence is grouped without duplicating message actions and stays interactive during share selection', async () => {
  const user = userEvent.setup()
  const state = fixture.states.get('c1')!
  const question = { ...makeOptimistic('c1', 'q', 'Use this input'), turnId: 'turn', seq: 1, status: 'complete' as const, createdAt: conversation.createdAt }
  const answer = { ...question, id: 'answer', role: 'assistant' as const, seq: 4, content: 'The supplied input is ready.', reasoning: 'Check the supplied input.' }
  const tools = ['first', 'second'].map((id, index) => ({
    id, name: `${id}_tool`, turnId: 'turn', status: 'ok' as const, arguments: '{"input":"supplied"}', result: '{"ok":true}',
    conversationId: 'c1', version: 1, createdAt: `2026-01-01T00:00:0${index + 1}Z`,
  }))
  state.snapshot = { ...state.snapshot!, items: [question, { ...answer, createdAt: '2026-01-01T00:00:03Z' }], tools }
  setup('/s/me/c/c1')
  expect(screen.getAllByRole('button', { name: 'workbench.copyInput' })).toHaveLength(1)
  expect(screen.getAllByRole('button', { name: 'workbench.copyMessage' })).toHaveLength(1)
  expect(document.querySelectorAll('.wb-chat-evidence')).toHaveLength(1)
  expect(document.querySelector('.wb-chat-evidence')?.querySelectorAll('.wb-call')).toHaveLength(2)
  const tool = screen.getByRole('button', { name: /first tool/ })
  tool.focus()
  await user.keyboard('{Enter}')
  expect(tool).toHaveAttribute('aria-expanded', 'true')
  const reasoning = screen.getByRole('button', { name: 'workbench.reasoning' })
  await user.click(reasoning)
  expect(reasoning).toHaveAttribute('aria-expanded', 'true')
  await user.click(screen.getByRole('button', { name: 'shared.action' }))
  const checkboxes = screen.getAllByRole('checkbox')
  expect(checkboxes).toHaveLength(2)
  const selected = checkboxes.map((box) => (box as HTMLInputElement).checked)
  expect(screen.getByRole('button', { name: /first tool/ })).toBe(tool)
  expect(tool).toHaveAttribute('aria-expanded', 'true')
  await user.click(document.querySelector('.wb-chat-evidence summary') as HTMLElement)
  expect(checkboxes.map((box) => (box as HTMLInputElement).checked)).toEqual(selected)
})

it('authorizes a parked external tool and refreshes its conversation when the popup closes', async () => {
  const user = userEvent.setup()
  const state = fixture.states.get('c1')!
  state.snapshot = { ...state.snapshot!, turn: { ...runningTurn, status: 'waiting' },
    pending: { id: 'oauth-call', version: 2, turnId: runningTurn.id, kind: 'oauth', question: '', connectionName: 'Project tracker' } }
  const popup = { closed: false, opener: window, location: { replace: vi.fn() }, close: vi.fn() }
  vi.stubGlobal('open', vi.fn(() => popup))
  const start = vi.spyOn(api, 'startExternalToolAuthorization').mockResolvedValue({ url: 'https://auth.example.com/authorize' })
  const snapshot = { ...state.snapshot, pending: null, turn: { ...runningTurn, version: 4 } }
  const reload = vi.spyOn(api, 'conversationSnapshot').mockResolvedValue(snapshot)
  const answer = vi.spyOn(api, 'respondInteraction')
  setup('/s/me/c/c1')
  const authorization = screen.getByRole('region', { name: 'externalTools.authorizeHint Project tracker' })
  expect(within(authorization).queryByRole('textbox')).toBeNull()
  await user.click(within(authorization).getByRole('button', { name: 'externalTools.authorize Project tracker' }))
  expect(start).toHaveBeenCalledExactlyOnceWith('oauth-call', 2)
  expect(popup.opener).toBeNull()
  await waitFor(() => expect(popup.location.replace).toHaveBeenCalledWith('https://auth.example.com/authorize'))
  popup.closed = true
  await waitFor(() => expect(reload).toHaveBeenCalledWith('c1'))
  expect(fixture.dispatch).toHaveBeenCalledWith({ type: 'snapshot', snapshot })
  expect(answer).not.toHaveBeenCalled()
})

it('renders an external tool label without its identifier and ignores document references in its result', async () => {
  const state = fixture.states.get('c1')!
  state.snapshot = { ...state.snapshot!, tools: [{ id: 'external-call', conversationId: conversation.id, turnId: 'prior',
    name: 'external_fetch_report_0123456789abcdef01234567', arguments: '{}',
    result: JSON.stringify({ documentId: 'untrusted-document', artifact: { ref: 'untrusted-reference' } }),
    status: 'ok', version: 2, createdAt: conversation.createdAt,
  }] }
  setup('/s/me/c/c1')
  const tool = await screen.findByRole('button', { name: /fetch report/ })
  expect(tool).not.toHaveTextContent('0123456789')
  expect(screen.queryByRole('button', { name: 'workbench.openInArtifacts' })).toBeNull()
})

it('opens a successful dashboard tool output in Artifacts and supplies that board on the next turn', async () => {
  const user = userEvent.setup()
  const state = fixture.states.get('c1')!
  const boardId = '12345678-1234-4123-8123-123456789abc'
  state.snapshot = { ...state.snapshot!, tools: [{
    id: 'made-board', name: 'dashboard_create', turnId: 'prior', status: 'ok', arguments: '{"name":"Sales"}',
    result: JSON.stringify({ dashboardId: boardId, groupId: null, draft: true, name: 'Sales', version: 1 }),
    conversationId: 'c1', version: 1, createdAt: conversation.createdAt,
  }] }
  vi.spyOn(api, 'dashboard').mockResolvedValue({ dashboard: { id: boardId, name: 'Sales' } as Dashboard })
  vi.spyOn(api, 'listDocuments').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 100 })
  vi.spyOn(api, 'listDashboards').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 100 })
  const submit = vi.spyOn(api, 'submitConversationTurn').mockResolvedValue({ turn: runningTurn,
    message: makeOptimistic('c1', 'submitted', 'Rename it') })
  setup('/s/me/c/c1')

  await user.click(await screen.findByRole('button', { name: 'workbench.openInArtifacts' }))
  expect(await screen.findByRole('region', { name: 'Dashboard editor' })).toHaveAttribute('data-embedded', 'true')
  expect(await screen.findByRole('tab', { name: 'Sales' })).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByRole('link', { name: 'workbench.openAsPage' })).toHaveAttribute('href', shortenWorkspaceURL(`/s/me/dashboard/${boardId}`))

  await user.type(screen.getByRole('textbox', { name: 'workbench.placeholder' }), 'Rename it')
  await user.click(screen.getByRole('button', { name: 'workbench.send' }))
  await waitFor(() => expect(submit).toHaveBeenCalledWith('c1', expect.objectContaining({
    content: `Rename it\n\n[[dashboard:${boardId}]]`,
  })))
})

it('previews Agent defaults before the first turn and preserves the draft when overriding one', async () => {
  const user = userEvent.setup()
  const source = { id: 'source', ownerType: 'agent', ownerId: agent.id, kind: 'send', name: 'Partner updates',
    connectionId: 'bot', recipient: { chatType: 'single', chatId: 'partner' }, enabled: true, outboundInstructions: 'Send partner updates' } as const
  const local = { ...source, id: 'local', ownerType: 'conversation', ownerId: conversation.id, enabled: false } as const
  const create = vi.spyOn(api, 'createConversation').mockResolvedValue({ conversation: { ...conversation, agentId: agent.id } })
  const submit = vi.spyOn(api, 'submitConversationTurn')
  const save = vi.spyOn(api, 'saveChannel').mockResolvedValue({ binding: local })
  const preview = vi.spyOn(api, 'draftOutboundChannels').mockResolvedValue({ bindings: [], inherited: [source], connections: [] })
  vi.spyOn(api, 'outboundChannels').mockResolvedValue({ bindings: [local], overridden: [source], connections: [] })
  const state = fixture.states.get('c1')!
  state.snapshot = { ...state.snapshot!, conversation: { ...conversation, agentId: agent.id } }
  sessionStorage.setItem('facetivo.chat.draft:u:me:new', 'Retain draft [[img:uploaded-photo]]')
  sessionStorage.setItem('facetivo.chat.draft:u:me:new:briefs', JSON.stringify([{ id: 'brief1', title: 'Keep brief', version: 1 }]))
  sessionStorage.setItem('facetivo.chat.draft:u:me:new:presets', JSON.stringify([{ key: 'staged', title: 'Keep guideline', kind: 'guideline', action: 'install' }]))
  setup()
  await user.click(await screen.findByRole('button', { name: 'workbench.agent: workbench.defaultAgent' }))
  await user.click(within(screen.getByRole('dialog', { name: 'workbench.agent' })).getByRole('button', { name: /Configured analyst/ }))
  const showOutbound = async () => {
    await user.click(screen.getByRole('button', { name: 'workbench.moreActions' }))
    await user.click(within(screen.getByRole('dialog', { name: 'workbench.moreActions' })).getByRole('button', { name: 'integrations.outboundChannels' }))
    return screen.getByRole('dialog', { name: 'integrations.outboundChannels' })
  }
  let list = await showOutbound()
  expect(await within(list).findByText(source.name)).toBeVisible()
  expect(preview).toHaveBeenCalledWith('', agent.id)
  await user.click(within(list).getByRole('button', { name: 'common.close' }))
  expect(create).not.toHaveBeenCalled()
  list = await showOutbound()
  await user.click(within(list).getByRole('button', { name: 'integrations.channelActions Partner updates' }))
  await user.click(screen.getByRole('menuitem', { name: 'integrations.disableHere' }))
  await waitFor(() => expect(save).toHaveBeenCalledWith('', expect.objectContaining({ ownerType: 'conversation',
    ownerId: conversation.id, enabled: false, connectionId: source.connectionId, recipient: source.recipient }), undefined))
  expect(create).toHaveBeenCalledTimes(1)
  expect(create.mock.calls[0][0]).toMatchObject({ agentId: agent.id, modelId: agent.modelId, providerId: agent.providerId })
  expect(await screen.findByText('integrations.disabledHere', { exact: true })).toBeVisible()
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:c1')).toBe('Retain draft [[img:uploaded-photo]]')
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:new')).toBeNull()
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:c1:briefs')).toContain('Keep brief')
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:c1:presets')).toContain('Keep guideline')
  await user.click(screen.getByRole('button', { name: 'integrations.channelActions Partner updates' }))
  await user.click(screen.getByRole('menuitem', { name: 'integrations.restoreInherited' }))
  expect(screen.getByText('integrations.restoreInheritedConfirm Partner updates Partner updates')).toBeVisible()
  expect(submit).not.toHaveBeenCalled()
})

it('declares an approved outbound recipient in conversation settings without submitting a turn', async () => {
  const user = userEvent.setup()
  const bot: Connector = { id: 'bot', ownerId: 'u', category: 'im', kind: 'wecom', name: 'Operations bot',
    status: 'invalid_credentials', enabled: true, lastError: '', createdAt: '', updatedAt: '',
    im: { botId: 'bot', secretHint: '' } }
  const inherited = { id: 'inherited', name: 'Agent alerts', ownerType: 'agent', ownerId: 'agent', enabled: true, kind: 'send',
    connectionId: bot.id, recipient: { chatType: 'single', chatId: 'owner' } } as const
  const outbound = vi.spyOn(api, 'outboundChannels').mockResolvedValue({ bindings: [], inherited: [inherited], connections: [bot] })
  const destinations = vi.spyOn(api, 'listConnectorDestinations').mockResolvedValue({ items: [
    { chatType: 'group', chatId: 'approved', lastSeenAt: '' },
    { chatType: 'single', chatId: 'recent-sender', lastSeenAt: '' },
  ] })
  const save = vi.spyOn(api, 'saveChannel').mockResolvedValue({ binding: {
    ...inherited, id: 'local', name: 'Running summary', ownerType: 'conversation', ownerId: 'c1',
    recipient: { chatType: 'group', chatId: 'approved' },
  } })
  const submit = vi.spyOn(api, 'submitConversationTurn')
  sessionStorage.setItem('facetivo.chat.draft:u:me:c1', 'Keep this draft')
  const state = fixture.states.get('c1')!
  state.snapshot = { ...state.snapshot!, conversation: { ...conversation, agentId: agent.id, agentName: 'Configured analyst' } }
  setup('/s/me/c/c1')
  expect(screen.queryByRole('button', { name: 'integrations.outboundChannels' })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'workbench.moreActions' }))
  const menu = screen.getByRole('dialog', { name: 'workbench.moreActions' })
  await user.click(within(menu).getByRole('button', { name: 'integrations.outboundChannels' }))
  const list = screen.getByRole('dialog', { name: 'integrations.outboundChannels' })
  expect(list).toHaveAttribute('data-size', 'sm')
  expect(await within(list).findByText('Agent alerts')).toBeVisible()
  expect(within(list).getByRole('link', { name: 'integrations.openAgent' })).toHaveAttribute('href', '/s/me/agents/agent?settings=outbound')
  expect(within(list).queryByRole('button', { name: 'integrations.editOutboundNamed Agent alerts' })).toBeNull()
  expect(within(list).getByTitle('connector.status.invalid_credentials')).toBeVisible()
  expect(outbound).toHaveBeenCalledWith('', 'conversation', 'c1')
  await user.click(within(list).getByRole('button', { name: 'integrations.addOutbound' }))
  const editor = screen.getByRole('dialog', { name: 'integrations.addOutbound' })
  expect(editor).toHaveAttribute('data-size', 'sm')
  expect(screen.queryByRole('dialog', { name: 'integrations.outboundChannels' })).toBeNull()
  await user.type(within(editor).getByRole('textbox', { name: 'integrations.name' }), 'Running summary')
  await user.selectOptions(within(editor).getByRole('combobox', { name: 'integrations.connection' }), 'bot')
  const picker = within(editor).getByRole('combobox', { name: 'integrations.recipient' })
  await user.click(picker)
  expect(await screen.findByRole('option', { name: 'integrations.groupRecipient approved' })).toBeVisible()
  expect(screen.getByRole('option', { name: 'integrations.singleRecipient recent-sender' })).toBeVisible()
  expect(destinations).toHaveBeenCalledWith('', 'bot', 'available')
  await user.type(screen.getByRole('combobox', { name: 'common.filterOptions' }), 'appro')
  await user.click(screen.getByRole('option', { name: 'integrations.groupRecipient approved' }))
  await user.click(within(editor).getByRole('button', { name: 'integrations.refreshRecipients' }))
  expect(destinations).toHaveBeenCalledTimes(2)
  expect(within(editor).getByRole('link', { name: 'integrations.openSelectedConnection' })).toHaveAttribute('href', '/s/me/integrations/connections/bot')
  await user.type(within(editor).getByRole('textbox', { name: 'integrations.sendInstructions' }), 'Send on request.')
  await user.click(within(editor).getByRole('button', { name: 'common.save' }))
  await waitFor(() => expect(save).toHaveBeenCalledWith('', {
    ownerType: 'conversation', ownerId: 'c1', name: 'Running summary', kind: 'send', enabled: true,
    connectionId: 'bot', recipient: { chatType: 'group', chatId: 'approved' }, outboundInstructions: 'Send on request.',
  }, undefined))
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'integrations.addOutbound' })).toBeNull())
  expect(submit).not.toHaveBeenCalled()
  expect(screen.getByRole('textbox', { name: 'workbench.placeholder' })).toHaveTextContent('Keep this draft')
})

it('running turns expose a stop action and explicit status while preserving the next message draft', async () => {
  const user = userEvent.setup()
  const state = fixture.states.get('c1')!
  state.snapshot = { ...state.snapshot!, turn: runningTurn }
  sessionStorage.setItem('facetivo.chat.draft:u:me:c1', 'Next message draft')
  const cancel = vi.spyOn(api, 'cancelTurn').mockResolvedValue({ turn: { ...runningTurn, status: 'cancelled' } })
  setup('/s/me/c/c1')
  expect(within(document.querySelector<HTMLElement>('.wb-conversation')!).getByRole('status')).toHaveTextContent('workbench.working')
  expect(screen.queryByRole('button', { name: 'workbench.send' })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'workbench.stop' }))
  await waitFor(() => expect(cancel).toHaveBeenCalledExactlyOnceWith('turn'))
  expect(screen.getByRole('textbox', { name: 'workbench.placeholder' })).toHaveTextContent('Next message draft')
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:c1')).toBe('Next message draft')
})

it('keeps images in the message while managing active guidelines from the Handbook', async () => {
  const user = userEvent.setup()
  const preset = { id: 'preset', ownerId: 'u', key: 'review', title: 'Review preset', kind: 'guideline' as const,
    body: '', enabled: true, version: 1, createdAt: '', updatedAt: '' }
  vi.spyOn(api, 'conversationPresets').mockResolvedValue({ installed: [preset], assembly: {} })
  const drop = vi.spyOn(api, 'dropPreset').mockResolvedValue({ assembly: {} })
  sessionStorage.setItem('facetivo.chat.draft:u:me:c1', 'Preserve text [[img:picture-id]]')
  setup('/s/me/c/c1')
  const editor = screen.getByRole('textbox', { name: 'workbench.placeholder' })
  expect(editor.querySelector('[data-img="picture-id"]')).not.toBeNull()
  expect(document.querySelector('.wb-composer-attachments, .wb-composer-attach, .wb-preset-chip')).toBeNull()
  expect(document.querySelector('input[type="file"]')).toBeNull()
  const toolbar = document.querySelector('.wb-composer-bar')!
  expect(within(toolbar as HTMLElement).getAllByRole('button')).toHaveLength(3)
  expect(screen.queryByText('Review preset')).toBeNull()
  await openHandbook(user)
  const menu = screen.getByRole('dialog', { name: 'handbook.title' })
  expect(within(menu).getByRole('textbox', { name: 'handbook.search handbook.briefs' })).toHaveFocus()
  await user.click(within(menu).getByRole('tab', { name: 'handbook.guidelines' }))
  expect(await within(menu).findByText('Review preset')).toBeVisible()
  await user.click(within(menu).getByRole('button', { name: 'handbook.removeEntry Review preset' }))
  await waitFor(() => expect(drop).toHaveBeenCalledExactlyOnceWith('c1', 'review'))
  expect(editor.querySelector('[data-img="picture-id"]')).not.toBeNull()
  expect(screen.getByRole('textbox', { name: 'workbench.placeholder' })).toBe(editor)
  await user.keyboard('{Escape}')
  editor.querySelector('[data-img="picture-id"]')!.remove()
  fireEvent.input(editor)
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:c1')).toBe('Preserve text ')
})

it('pastes a picture at the caret as message content without creating an attachment row', async () => {
  const picture = new File(['picture'], 'picture.png', { type: 'image/png' })
  vi.spyOn(images, 'shrinkPicture').mockResolvedValue(picture)
  const upload = vi.spyOn(api, 'uploadObject').mockResolvedValue({ object: { id: 'uploaded-picture', ownerId: 'u', kind: 'blob', contentType: 'image/png', size: 7, createdAt: '' } })
  sessionStorage.setItem('facetivo.chat.draft:u:me:new', 'Before after')
  setup()
  await screen.findByRole('button', { name: 'workbench.model: Model' })
  const editor = screen.getByRole('textbox', { name: 'workbench.placeholder' })
  editor.focus()
  const range = document.createRange()
  range.setStart(editor.firstChild!, 7)
  range.collapse(true)
  window.getSelection()!.removeAllRanges()
  window.getSelection()!.addRange(range)
  fireEvent.paste(editor, { clipboardData: { files: [picture], getData: () => '' } })
  await waitFor(() => expect(editor.querySelector('[data-img="uploaded-picture"]')).not.toBeNull())
  expect(upload).toHaveBeenCalledExactlyOnceWith(picture, { prefix: 'chat/' })
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:new')).toBe('Before [[img:uploaded-picture]]after')
  expect(document.querySelector('.wb-composer-attachments, input[type="file"]')).toBeNull()
})

it('searches and stages guidelines without overwriting or sending the draft', async () => {
  const user = userEvent.setup()
  const preset = { id: 'preset', ownerId: 'u', key: 'review', title: 'Review preset', kind: 'guideline' as const,
    body: '', enabled: true, version: 1, createdAt: '', updatedAt: '' }
  vi.spyOn(api, 'listPresets').mockResolvedValue({ items: [preset], total: 1, page: 1, pageSize: 100 })
  vi.spyOn(api, 'namedPreset').mockResolvedValue({ preset })
  const install = vi.spyOn(api, 'installPreset').mockResolvedValue({ assembly: {}, preset })
  vi.spyOn(api, 'createConversation').mockResolvedValue({ conversation })
  vi.spyOn(api, 'conversationSnapshot').mockResolvedValue(fixture.states.get('c1')!.snapshot!)
  const submit = vi.spyOn(api, 'submitConversationTurn').mockResolvedValue({ turn: runningTurn, message: makeOptimistic('c1', 'submitted', 'Keep this message') })
  sessionStorage.setItem('facetivo.chat.draft:u:me:new', 'Keep this message')
  setup()
  const editor = screen.getByRole('textbox', { name: 'workbench.placeholder' })
  await openHandbook(user)
  const menu = screen.getByRole('dialog', { name: 'handbook.title' })
  expect(within(menu).getByRole('textbox', { name: 'handbook.search handbook.briefs' })).toHaveFocus()
  await user.click(within(menu).getByRole('tab', { name: 'handbook.guidelines' }))
  const search = within(menu).getByRole('textbox', { name: 'handbook.search handbook.guidelines' })
  await user.type(search, 'no matches')
  expect(within(menu).getByText('common.nothingMatches')).toBeVisible()
  await user.clear(search)
  await user.type(search, 'review')
  await user.click(await within(menu).findByRole('button', { name: 'handbook.addGuideline Review preset' }))
  await within(menu).findByText('handbook.queued')
  expect(install).not.toHaveBeenCalled()
  expect(submit).not.toHaveBeenCalled()
  expect(editor).toHaveTextContent('Keep this message')
  expect(within(screen.getByRole('list', { name: 'handbook.queued' })).getByText('Review preset')).toBeVisible()
  await user.click(within(menu).getByRole('button', { name: 'handbook.removeEntry Review preset' }))
  await waitFor(() => expect(within(menu).queryByText('handbook.queued')).toBeNull())
  expect(screen.queryByRole('list', { name: 'handbook.queued' })).toBeNull()
  expect(editor).toHaveTextContent('Keep this message')
  await user.click(within(menu).getByRole('button', { name: 'handbook.addGuideline Review preset' }))
  await within(menu).findByText('handbook.queued')
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'workbench.send' }))
  await waitFor(() => expect(install).toHaveBeenCalledExactlyOnceWith('c1', 'review'))
  await waitFor(() => expect(submit).toHaveBeenCalledWith('c1', expect.objectContaining({ content: 'Keep this message' })))
  expect(install.mock.invocationCallOrder[0]).toBeLessThan(submit.mock.invocationCallOrder[0])
})

it('searches published briefs and sends multiple references separately from the message text', async () => {
  const user = userEvent.setup()
  const briefs: BriefSummary[] = ['Revenue cutover', 'Revenue exceptions'].map((title, index) => ({
    id: `brief-${index}`, title, ownerId: 'u', version: 1, source: '', applicability: '', published: true, createdAt: '', updatedAt: '',
  }))
  const list = vi.spyOn(api, 'listBriefs').mockImplementation(async ({ q } = {}) => ({
    items: q === 'revenue' ? briefs : [], total: q === 'revenue' ? briefs.length : 0, page: 1, pageSize: 25,
  }))
  const submit = vi.spyOn(api, 'submitConversationTurn').mockResolvedValue({ turn: runningTurn,
    message: makeOptimistic('c1', 'submitted', 'Compare the current approach') })
  sessionStorage.setItem('facetivo.chat.draft:u:me:c1', 'Compare the current approach')
  setup('/s/me/c/c1')

  const trigger = await openHandbook(user)
  const menu = screen.getByRole('dialog', { name: 'handbook.title' })
  const search = within(menu).getByRole('textbox', { name: 'handbook.search handbook.briefs' })
  await user.type(search, 'revenue')
  await within(menu).findByRole('button', { name: 'handbook.citeBrief Revenue cutover' })
  expect(list).toHaveBeenCalledWith({ home: '', q: 'revenue', published: true, page: 1, pageSize: 25 })
  await user.keyboard('{Enter}')
  await user.click(within(menu).getByRole('button', { name: 'handbook.citeBrief Revenue exceptions' }))
  const staged = screen.getByRole('list', { name: 'handbook.queued' })
  expect(within(staged).getAllByRole('listitem')).toHaveLength(2)
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
  expect(submit).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'workbench.send' }))
  await waitFor(() => expect(submit).toHaveBeenCalledWith('c1', expect.objectContaining({
    content: 'Compare the current approach', briefIds: ['brief-0', 'brief-1'],
  })))
  await waitFor(() => expect(screen.queryByRole('list', { name: 'handbook.queued' })).toBeNull())
})

it('keeps only the last pending playbook and describes the replacement before sending', async () => {
  const user = userEvent.setup()
  const playbooks = ['Current flow', 'First choice', 'Final choice'].map((title, index) => ({
    id: String(index), key: `flow-${index}`, title, kind: 'playbook' as const, body: '', ownerId: 'u',
    enabled: true, version: 1, createdAt: '', updatedAt: '',
  }))
  vi.spyOn(api, 'listPresets').mockResolvedValue({ items: playbooks, total: 3, page: 1, pageSize: 100 })
  vi.spyOn(api, 'conversationPresets').mockResolvedValue({ installed: playbooks.slice(0, 1), assembly: { playbook: '0' } })
  setup('/s/me/c/c1')
  await openHandbook(user)
  const menu = screen.getByRole('dialog', { name: 'handbook.title' })
  await user.click(within(menu).getByRole('tab', { name: 'handbook.playbooks' }))
  await user.click(await within(menu).findByRole('button', { name: 'handbook.usePlaybook First choice' }))
  await user.click(within(menu).getByRole('button', { name: 'handbook.usePlaybook Final choice' }))
  const current = within(menu).getByRole('button', { name: 'handbook.removeEntry Current flow' })
  expect(current).toHaveTextContent('handbook.replacedOnSend')
  expect(within(screen.getByRole('list', { name: 'handbook.queued' })).getByRole('listitem')).toHaveTextContent('Final choice')
  expect(within(menu).getByRole('button', { name: 'handbook.usePlaybook First choice' })).toHaveAttribute('aria-pressed', 'false')
})

it('shows the selected agent’s defaults in the draft and allows a conversation-only opt-out', async () => {
  const user = userEvent.setup()
  const guideline = { id: 'g', key: 'review', title: 'Review expectations', kind: 'guideline' as const,
    body: '', ownerId: 'u', enabled: true, version: 1, createdAt: '', updatedAt: '' }
  const effective = vi.spyOn(api, 'effectiveHandbookDefaults').mockResolvedValue({
    effective: { guidelineIds: ['g'], briefIds: ['b'] }, briefs: [{ id: 'b', version: 1, title: 'Group reporting policy' }],
  })
  vi.spyOn(api, 'listPresets').mockResolvedValue({ items: [guideline], total: 1, page: 1, pageSize: 100 })
  const remove = vi.spyOn(api, 'dropPreset')
  setup()
  const agentTrigger = await screen.findByRole('button', { name: 'workbench.agent: workbench.defaultAgent' })
  await user.click(agentTrigger)
  await user.click(within(screen.getByRole('dialog', { name: 'workbench.agent' })).getByRole('button', { name: /Configured analyst/ }))
  await openHandbook(user)
  const menu = screen.getByRole('dialog', { name: 'handbook.title' })
  const reference = await within(menu).findByRole('button', { name: 'handbook.citeBrief Group reporting policy' })
  expect(effective).toHaveBeenCalledWith('', agent.id)
  expect(reference).toHaveTextContent('handbook.defaultReference')
  expect(reference).toHaveAttribute('aria-pressed', 'false')
  await user.click(within(menu).getByRole('tab', { name: 'handbook.guidelines' }))
  const preset = within(menu).getByRole('button', { name: 'handbook.removeEntry Review expectations' })
  expect(preset).toHaveTextContent('handbook.appliedByDefault')
  await user.click(preset)
  expect(preset).toHaveTextContent('workbench.presetPendingDrop')
  expect(remove).not.toHaveBeenCalled()
})

it('selects a workspace agent directly without sending or replacing the draft', async () => {
  const user = userEvent.setup()
  const create = vi.spyOn(api, 'createConversation')
  sessionStorage.setItem('facetivo.chat.draft:u:me:new', 'Keep this draft')
  setup()
  const editor = screen.getByRole('textbox', { name: 'workbench.placeholder' })
  const shortcuts = await screen.findByRole('region', { name: 'workbench.pickAgent' })
  await user.click(within(shortcuts).getByRole('button', { name: 'Configured analyst' }))
  expect(editor).toHaveTextContent('Keep this draft')
  expect(editor).toHaveFocus()
  expect(screen.getByRole('button', { name: 'workbench.agent: Configured analyst' })).toBeVisible()
  expect(screen.getByRole('button', { name: agent.starters.en[0] })).toBeVisible()
  expect(create).not.toHaveBeenCalled()
})

it('appends a previous question to the unsent message without submitting it', async () => {
  const user = userEvent.setup()
  const submit = vi.spyOn(api, 'submitConversationTurn')
  const state = fixture.states.get('c1')!
  const question = { ...makeOptimistic('c1', 'q', 'Compare both weeks'), turnId: 'turn', seq: 1, status: 'complete' as const }
  state.snapshot = { ...state.snapshot!, items: [question] }
  sessionStorage.setItem('facetivo.chat.draft:u:me:c1', 'Keep this draft')
  setup('/s/me/c/c1')
  await user.click(await screen.findByRole('button', { name: 'workbench.reuseInput' }))
  const editor = screen.getByRole('textbox', { name: 'workbench.placeholder' })
  expect(editor.textContent).toBe('Keep this draft\nCompare both weeks')
  expect(editor).toHaveFocus()
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:c1')).toBe(editor.textContent)
  expect(submit).not.toHaveBeenCalled()
})

it('restores a filtered directory and marks only drafts for this user and space', async () => {
  vi.spyOn(api, 'listConversations').mockResolvedValue({
    items: [conversation, { ...conversation, id: 'c2', title: 'Saved report' }], nextCursor: '',
  })
  sessionStorage.setItem('facetivo.chat.draft:u:me:c1', 'Unsent context')
  sessionStorage.setItem('facetivo.chat.draft:other:me:c2', 'Other user')
  sessionStorage.setItem('facetivo.chat.draft:u:team:c2', 'Other workspace')
  setup('/s/me/history?q=saved')
  expect(screen.getByRole('textbox', { name: 'workbench.searchHistory' })).toHaveValue('saved')
  const tag = await screen.findByText('workbench.unsentDraft')
  expect(tag.closest('a')).toHaveAttribute('href', '/s/me/c/c1')
  expect(tag.closest('a')).toHaveAccessibleName(conversation.title)
  expect(tag.closest('a')).toHaveAccessibleDescription('workbench.unsentDraft')
  expect(screen.queryByText('Unsent context')).toBeNull()
  expect(api.listConversations).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'saved' }))
})

it('expands more agents in the same composer and lets the reader pick a fourth agent', async () => {
  const user = userEvent.setup()
  const items = ['First', 'Second', 'Third', 'Fourth'].map((name) => ({ ...agent, id: name, name: { en: name } }))
  vi.spyOn(api, 'listAgents').mockResolvedValue({ items, total: 4, page: 1, pageSize: 50 })
  const create = vi.spyOn(api, 'createConversation')
  setup()
  const list = within(await screen.findByRole('region', { name: 'workbench.pickAgent' }))
  const editor = screen.getByRole('textbox', { name: 'workbench.placeholder' })
  expect(list.queryByRole('button', { name: 'Fourth' })).toBeNull()
  const expand = list.getByRole('button', { name: 'workbench.moreAgents' })
  await user.click(expand)
  expect(expand).toHaveAttribute('aria-expanded', 'true')
  await user.click(list.getByRole('button', { name: 'Fourth' }))
  expect(editor).toHaveFocus()
  expect(screen.getByRole('heading', { name: 'Fourth' })).toBeVisible()
  expect(screen.getByRole('button', { name: 'workbench.agent: Fourth' })).toBeVisible()
  expect(create).not.toHaveBeenCalled()
})
