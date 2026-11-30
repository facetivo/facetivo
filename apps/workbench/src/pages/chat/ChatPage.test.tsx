import { useRef, type ReactNode } from 'react'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, expect, it, vi } from 'vitest'
import { workbenchApi as api } from '@console/lib/api'
import type { ConversationSnapshot } from '@console/types'
import type { ConversationState } from './conversationStore'
import type ChatComposer from '../../components/ChatComposer'
import RichComposer from '../../components/RichComposer'

const fixture = vi.hoisted(() => ({
  push: vi.fn(), collapse: vi.fn(), acquire: vi.fn(() => true), release: vi.fn(), dispatch: vi.fn(), reconnect: vi.fn(), follow: vi.fn(),
  states: new Map<string | null, ConversationState>(),
}))
vi.mock('@console/i18n', () => ({ useI18n: () => ({
  t: (key: string, params?: Record<string, unknown>) => `${key}${params ? ` ${Object.values(params).join(' ')}` : ''}`,
  errorText: (error: Error) => error.message, relative: () => 'just now', locale: 'en',
}) }))
vi.mock('@console/state/auth', () => ({ useAuth: () => ({ user: { id: 'u' } }) }))
vi.mock('@console/state/toast', () => ({ useToast: () => ({ push: fixture.push }) }))
vi.mock('../../state/space', async (original) => ({ ...await original<object>(),
  useSpace: () => ({ key: 'me', personal: true, homeKey: '', groups: [], href: (path = '') => `/s/me${path}` }),
}))
vi.mock('../shell/Shell', () => ({ useShell: () => ({ shellWidth: 1400, railWidth: 240, artifactsExpanded: false, setArtifactsExpanded: fixture.collapse }) }))
vi.mock('../shell/Pane', async () => {
  const { useState } = await import('react')
  return {
    usePaneOpen: () => useState(false),
    WorkPane: ({ head, panel, children, open }: { head: ReactNode; panel: ReactNode; children: ReactNode; open: boolean }) => <main data-history-open={open}>{head}<aside>{panel}</aside>{children}</main>,
    PanelBar: ({ label, action }: { label: string; action: ReactNode }) => <div>{label}{action}</div>,
  }
})
vi.mock('./conversationStore', async (original) => {
  const actual = await original<typeof import('./conversationStore')>()
  const store = (id: string | null) => ({ acquire: fixture.acquire, release: fixture.release, dispatch: fixture.dispatch,
    reconnect: fixture.reconnect, follow: fixture.follow, getState: () => fixture.states.get(id)! })
  return { ...actual, useConversationStore: (_scope: string, id: string | null) => ({ store: store(id), state: fixture.states.get(id)! }),
    getConversationStore: (_scope: string, id: string) => store(id) }
})
vi.mock('@assistant-ui/react', () => {
  const Box = ({ children, className, style }: { children?: ReactNode; className?: string; style?: object }) => <div className={className} style={style}>{children}</div>
  const Empty = () => null
  return {
    AssistantRuntimeProvider: Box,
    SelectionToolbarPrimitive: { Root: Empty, Quote: Empty }, SuggestionPrimitive: { Trigger: Empty, Title: Empty },
    ThreadPrimitive: { Root: Box, Viewport: Box, ScrollToBottom: Empty, Suggestions: Empty },
    useExternalStoreRuntime: (options: { onNew: (message: { content: Array<{ type: 'text'; text: string }> }) => Promise<void> }) => {
      const latest = useRef(options)
      latest.current = options
      const runtime = useRef<{ thread: { composer: { setText: (text: string) => void; subscribe: () => () => void; getState: () => { text: string }; send: () => Promise<void>; setQuote: () => void } } } | null>(null)
      if (!runtime.current) {
        let text = ''
        runtime.current = { thread: { composer: { setText: (value) => { text = value }, subscribe: () => () => {}, getState: () => ({ text }),
          send: () => latest.current.onNew({ content: [{ type: 'text', text }] }), setQuote: () => {} } } }
      }
      return runtime.current
    },
  }
})
vi.mock('../../components/ChatComposer', () => ({ default: (props: Parameters<typeof ChatComposer>[0]) => <div>
  <RichComposer handle={props.richRef} value={props.draft} onChange={props.onDraft} onSend={props.onSubmit}
    onPasteFiles={props.onAddImages} placeholder="Edit" />
  <button type="button" onClick={() => props.onAddImages([new File(['image'], 'image.png', { type: 'image/png' })])}>Add image</button>
  <button type="button" onClick={props.onSubmit}>Send</button>
  <button type="button" onClick={() => props.onPickAgent?.(props.agents?.[0] ?? null)}>Select a non-vision agent</button>
  {props.uploading ? <span role="status">Uploading</span> : null}
</div> }))
vi.mock('@console/lib/images', () => ({ shrinkPicture: (file: File) => Promise.resolve(file) }))
vi.mock('../../components/ScratchpadDialog', () => ({ default: () => null }))
vi.mock('./ConversationThread', () => ({ ConversationThread: () => null }))
vi.mock('../../components/artifacts/ArtifactBody', () => ({ default: () => null }))
import { ChatPage } from './ChatPage'

const conversation = (id: string, title = 'Initial title') => ({ id, title, providerId: 'p', modelId: 'vision', version: 1,
  contextWindow: 0, reasoningEffort: '' as const, tools: null, asks: true, systemPrompt: '', createdBy: 'u', createdAt: '', updatedAt: '' })
beforeEach(() => {
  fixture.states.clear()
  for (const id of [null, 'c1', 'c2']) fixture.states.set(id, { snapshot: id ? {
    conversation: conversation(id), items: [], tools: [], turn: null, pending: null, cursor: 0,
    context: { window: 0, used: 0, system: 0, tools: 0, conversation: 0, measured: false },
  } as ConversationSnapshot : null, optimistic: null, connection: 'connected', error: null, requestError: null,
    busy: false, submission: null, interaction: null })
  vi.spyOn(api, 'listConversations').mockResolvedValue({ items: [conversation('c1'), conversation('c2', 'Second conversation')], nextCursor: '' })
  vi.spyOn(api, 'listProviders').mockResolvedValue({ items: [{ id: 'p', slug: 'p', name: 'provider', kind: 'openai',
    reasoning: '', cache: false, baseUrl: '', enabled: true, version: 1, credentialHint: '', hasCredential: true, createdAt: '', updatedAt: '',
    models: [{ id: 'vision', displayName: '', maxOutputTokens: 1024, tools: true, enabled: true, vision: true, contextWindows: [], reasoningEfforts: [] },
      { id: 'no-vision', displayName: '', maxOutputTokens: 1024, tools: true, enabled: true, vision: false, contextWindows: [], reasoningEfforts: [] }] }],
    total: 1, page: 1, pageSize: 100 })
  vi.spyOn(api, 'listAgents').mockResolvedValue({ items: [{ id: 'agent', providerId: 'p', modelId: 'no-vision' }], total: 1, page: 1, pageSize: 50 } as Awaited<ReturnType<typeof api.listAgents>>)
  vi.spyOn(api, 'listPresets').mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 200 })
  vi.spyOn(api, 'conversationPresets').mockResolvedValue({ installed: [], assembly: {} })
})
function setup(path = '/s/me/c/c1') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(<QueryClientProvider client={client}><MemoryRouter initialEntries={[path]}><Routes>
    <Route path="/s/me" element={<ChatPage />} /><Route path="/s/me/c/:conversationId" element={<ChatPage />} />
  </Routes></MemoryRouter></QueryClientProvider>)
}

it('uploads display temporary references and block sending, then send only real object IDs', async () => {
  sessionStorage.setItem('facetivo.chat.draft:u:me:c1', 'Draft')
  let finish!: (value: Awaited<ReturnType<typeof api.uploadObject>>) => void
  const upload = vi.spyOn(api, 'uploadObject').mockReturnValue(new Promise((resolve) => { finish = resolve }))
  const submit = vi.spyOn(api, 'submitConversationTurn').mockResolvedValue({} as Awaited<ReturnType<typeof api.submitConversationTurn>>)
  setup()
  await screen.findByRole('button', { name: 'Second conversation' })
  fireEvent.click(screen.getByRole('button', { name: 'Add image' }))
  await waitFor(() => expect(upload).toHaveBeenCalledOnce())
  expect(screen.getByRole('status')).toHaveTextContent('Uploading')
  expect(screen.getByRole('textbox', { name: 'Edit' }).querySelector('[data-img^="upload:"]')).not.toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Send' }))
  expect(submit).not.toHaveBeenCalled()
  await act(async () => finish({ object: { id: 'real-picture' } } as Awaited<ReturnType<typeof api.uploadObject>>))
  expect(screen.getByRole('textbox', { name: 'Edit' }).querySelector('[data-img="real-picture"]')).not.toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Send' }))
  await waitFor(() => expect(submit).toHaveBeenCalledWith('c1', expect.objectContaining({ content: '[[img:real-picture]]Draft' })))
})

it('late upload results do not contaminate the draft of another conversation and temporary references are not persisted', async () => {
  sessionStorage.setItem('facetivo.chat.draft:u:me:c1', 'Original draft')
  sessionStorage.setItem('facetivo.chat.draft:u:me:c2', 'Other draft')
  let finish!: (value: Awaited<ReturnType<typeof api.uploadObject>>) => void
  const upload = vi.spyOn(api, 'uploadObject').mockReturnValue(new Promise((resolve) => { finish = resolve }))
  setup()
  await screen.findByRole('button', { name: 'Second conversation' })
  fireEvent.click(screen.getByRole('button', { name: 'Add image' }))
  await waitFor(() => expect(upload).toHaveBeenCalledOnce())
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:c1')).toBe('Original draft')
  fireEvent.click(screen.getByRole('button', { name: 'Second conversation' }))
  await act(async () => finish({ object: { id: 'late-picture' } } as Awaited<ReturnType<typeof api.uploadObject>>))
  expect(screen.getByRole('textbox', { name: 'Edit' }).textContent).toBe('Other draft')
  expect(sessionStorage.getItem('facetivo.chat.draft:u:me:c2')).toBe('Other draft')
})

it('uploads check vision support on the execution agent model instead of the independent model selection', async () => {
  const upload = vi.spyOn(api, 'uploadObject')
  setup('/s/me')
  await screen.findByRole('button', { name: 'Second conversation' })
  fireEvent.click(screen.getByRole('button', { name: 'Select a non-vision agent' }))
  fireEvent.click(screen.getByRole('button', { name: 'Add image' }))
  expect(upload).not.toHaveBeenCalled()
  expect(fixture.push).toHaveBeenCalledWith('error', 'workbench.picturesNeedVision')
})

it('title Escape explicitly cancels instead of saving on blur, and deletion requires confirmation and waits for completion', async () => {
  const rename = vi.spyOn(api, 'updateConversation')
  let finish!: () => void
  const remove = vi.spyOn(api, 'deleteConversation').mockReturnValue(new Promise((resolve) => { finish = resolve }))
  setup()
  const title = screen.getByRole('textbox', { name: 'workbench.renameTitle' })
  fireEvent.focus(title)
  fireEvent.change(title, { target: { value: 'Do not save' } })
  fireEvent.keyDown(title, { key: 'Escape' })
  fireEvent.blur(title)
  expect(rename).not.toHaveBeenCalled()
  expect(title).toHaveValue('Initial title')
  const deleteRow = await screen.findByRole('button', { name: 'common.delete Second conversation' })
  fireEvent.click(deleteRow)
  expect(remove).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: /^common\.delete$/ }))
  await waitFor(() => expect(screen.getByRole('button', { name: /^common\.delete$/ })).toBeDisabled())
  await act(async () => finish())
  expect(remove).toHaveBeenCalledExactlyOnceWith('c2', 1)
})

it('failed history pagination retains loaded items, avoids automatic retry loops and offers explicit loading', async () => {
  const history = vi.spyOn(api, 'listConversations').mockImplementation(async ({ cursor } = {}) => {
    if (cursor) throw new Error('Next page failed')
    return { items: [conversation('c1')], nextCursor: 'next' }
  })
  setup()
  fireEvent.click(await screen.findByRole('button', { name: 'workbench.loadMore' }))
  await screen.findByText('Next page failed')
  expect(screen.getByRole('button', { name: 'Initial title' })).toBeVisible()
  const calls = history.mock.calls.length
  fireEvent.scroll(document.querySelector('.wb-pane-scroll')!)
  expect(history.mock.calls.length).toBe(calls)
  fireEvent.click(screen.getByRole('button', { name: 'workbench.loadRetry' }))
  await waitFor(() => expect(history.mock.calls.length).toBe(calls + 1))
})
