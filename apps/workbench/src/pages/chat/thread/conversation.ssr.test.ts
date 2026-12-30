// @vitest-environment node
import { expect, it, vi } from 'vitest'
import { createElement as h } from 'react'
import { renderToString } from 'react-dom/server'
import {
  AssistantRuntimeProvider, ComposerPrimitive, MessagePrimitive, SelectionToolbarPrimitive, SuggestionPrimitive, ThreadPrimitive, useAui, useExternalStoreRuntime,
  type AppendMessage, type AssistantRuntime, type ReasoningMessagePartProps, type TextMessagePartProps, type ToolCallMessagePartProps,
} from '@assistant-ui/react'
import { I18nProvider, useI18n } from '@console/i18n'
import type { ChatMessage, ConversationSnapshot, ConversationTool } from '@console/types'
import { ConversationThread } from './ConversationThread'
import { convertProjectedMessage, projectConversation, submissionText } from '../state/conversationProjection'
import { ConversationStore, makeOptimistic } from '../state/conversationStore'
import { PageHead, navigationChangesEditor, paneVisibility } from '../../shell/Pane'
import { QuestionPanel } from '../composer/ChatControls'
import { createMemoryRouter } from 'react-router-dom'
import type { AssistantClient } from '@assistant-ui/react'

// Shell's private Context is created only by the browser layout; SSR fixes its full desktop state while rendering the real PageHead.
vi.mock('../../shell/Shell', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../shell/Shell')>()
  const fixture: ReturnType<typeof actual.useShell> = {
    sidebarCollapsed: false, toggleSidebar: () => {}, phone: false,
    railHidden: false, showRail: () => {}, drawerOpen: false,
    openDrawer: () => { throw new Error('SSR must not open navigation') }, closeDrawer: () => {},
    shellRef: { current: null }, navRef: { current: null }, shellWidth: 1280, railWidth: 240,
    artifactsExpanded: false, setArtifactsExpanded: () => {},
  }
  return { ...actual, useShell: () => fixture }
})

const check = (condition: unknown, label: string) => { if (!condition) throw new Error(label) }
const createdAt = '2026-10-31T00:00:00Z'
const row = (id: string, role: ChatMessage['role'], seq: number, content: string): ChatMessage => ({
  ...makeOptimistic('ssr', id, content), role, seq, turnId: 'turn', status: 'complete', createdAt,
})
const snapshot = (items: ChatMessage[] = [], tools: ConversationTool[] = [], status: 'completed' | 'running' | 'waiting' = 'completed'): ConversationSnapshot => ({
  conversation: { id: 'ssr', title: 'SSR', providerId: 'p', modelId: 'm', contextWindow: 8192, reasoningEffort: '', systemPrompt: '', tools: null, asks: true, createdBy: 'owner', version: 1, createdAt, updatedAt: createdAt },
  items, tools, pending: null, cursor: 0,
  turn: { id: 'turn', conversationId: 'ssr', userMessageId: 'u', clientMessageId: 'request', status, stepIndex: 0, version: 1, createdAt, updatedAt: createdAt },
  context: { window: 8192, used: 0, system: 0, tools: 0, conversation: 0, measured: false },
})

function render(wire: ConversationSnapshot, {
  inspect = false, blocked = wire.turn?.status !== 'completed', draft = 'Saved draft',
  suggestions = [] as { prompt: string; title?: string }[], quote = undefined as { text: string; messageId: string } | undefined,
  paused = false,
} = {}) {
  const store = new ConversationStore()
  store.dispatch({ type: 'snapshot', snapshot: wire })
  const messages = projectConversation(store.getState())
  const tools: ToolCallMessagePartProps[] = []
  const texts: TextMessagePartProps[] = []
  const reasoning: ReasoningMessagePartProps[] = []
  const posts: AppendMessage[] = []
  let runtime!: AssistantRuntime
  let client!: AssistantClient
  function RuntimeProbe() { client = useAui(); return null }
  function Fixture() {
    runtime = useExternalStoreRuntime({ messages, convertMessage: convertProjectedMessage,
      isRunning: wire.turn?.status === 'running', isSendDisabled: blocked, suggestions,
      onNew: async (message) => { posts.push(message) }, onCancel: async () => {},
    })
    runtime.thread.composer.setText(draft)
    runtime.thread.composer.setQuote(quote)
    return h(AssistantRuntimeProvider, { runtime }, h(I18nProvider, null, h(ThreadPrimitive.Root, null,
      h(RuntimeProbe),
      inspect ? h(ThreadPrimitive.Messages, { children: () => h(MessagePrimitive.Root, null,
        h(MessagePrimitive.Parts, { unstable_showEmptyOnNonTextEnd: false, components: {
          Text: (props) => { texts.push(props); return h('span', { 'data-text-status': props.status.type }, props.text) },
          Reasoning: (props) => { reasoning.push(props); return h('span', { 'data-reasoning-status': props.status.type }, props.text) },
          tools: { Fallback: (props) => { tools.push(props); return h('span', { 'data-call': props.toolCallId, 'data-status': props.status.type }, props.argsText) } },
        } })) }) : h(ConversationThread, { messages, tools: wire.tools, pendingCallId: wire.pending?.id, paused, onReuse: () => {}, onShowQuestion: () => {}, onOpenPage: () => {}, onRate: () => {} }),
      h(ThreadPrimitive.Suggestions, { children: () => h(SuggestionPrimitive.Trigger, { send: false, className: 'test-suggestion' }, h(SuggestionPrimitive.Title)) }),
      h(SelectionToolbarPrimitive.Root, null, h(SelectionToolbarPrimitive.Quote, null, 'Quote selection')),
      h(ComposerPrimitive.Root, null,
        h(ComposerPrimitive.Quote, { className: 'test-quote' }, h(ComposerPrimitive.QuoteText), h(ComposerPrimitive.QuoteDismiss, { 'aria-label': 'Remove quote' }, 'Remove quote')),
        h(ComposerPrimitive.Input, { rows: 2, maxRows: 12, addAttachmentOnPaste: false, submitMode: 'none', cancelOnEscape: false }),
        h(ComposerPrimitive.Send, { 'aria-label': 'Send' }, 'Send'),
        h(ComposerPrimitive.Cancel, { 'aria-label': 'Stop' }, 'Stop')))))
  }
  const previousFetch = globalThis.fetch
  let requests = 0
  globalThis.fetch = async () => { requests++; throw new Error('SSR must not request the API') }
  let html: string
  try { html = renderToString(h(Fixture)) } finally { globalThis.fetch = previousFetch }
  check(requests === 0 && posts.length === 0, 'SSR triggered a request or submission')
  return { html, runtime, client, tools, texts, reasoning, posts }
}
const disabled = (html: string, label: string) => {
  const button = html.match(new RegExp(`<button[^>]*aria-label="${label}"[^>]*>`))?.[0]
  check(button, `${label} button missing`)
  return /disabled=""/.test(button!)
}
const editable = (html: string) => /<textarea[^>]*>Saved draft<\/textarea>/.test(html) && !/<textarea[^>]*disabled/.test(html)

export async function runConversationSsrTests() {
  let count = 0
  const samples: string[] = []
  const test = async (label: string, run: () => void | Promise<void>) => {
    try { await run(); count++ } catch (error) { throw new Error(`${label}: ${String(error)}`) }
  }
  await test('Question panels render accessible choices and one explicit answer submit', () => {
    const question = { id: 'q', version: 2, turnId: 'turn', question: 'Choose a destination', options: [{ label: 'A', description: 'First' }, { label: 'B' }] }
    let sent = 0
    for (const multiple of [false, true]) {
      const html = renderToString(h(I18nProvider, null, h(QuestionPanel, { question: { ...question, multiple }, busy: false, onAnswer: () => { sent++ }, onSkip: () => {} })))
      check((html.match(new RegExp(`type="${multiple ? 'checkbox' : 'radio'}"`, 'g')) ?? []).length === 2, 'Native option semantics missing')
      check(html.includes('Choose a destination') && html.includes('Your answer') && html.includes('<textarea') && /<button[^>]*type="submit"[^>]*disabled=""/.test(html), 'Question has no explicit confirm or custom answer')
      check(sent === 0, 'Rendering or choosing an initial option submitted an answer')
    }
    const html = renderToString(h(I18nProvider, null, h(QuestionPanel, { question: { ...question, options: [] }, busy: false, onAnswer: () => {}, onSkip: () => {} })))
    check(html.includes('<textarea') && html.includes('type="submit"'), 'A free-text question has no answer control')
  })
  await test('Unknown answer results show the original answer without pretending it was accepted', () => {
    const question = { id: 'q', version: 2, turnId: 'turn', question: 'Choose', options: [{ label: 'A' }] }
    for (const phase of ['submitting', 'unconfirmed'] as const) {
      const html = renderToString(h(I18nProvider, null, h(QuestionPanel, { question, busy: false, phase,
        request: { action: 'answer', content: 'Original answer text' }, onRetry: () => {}, onAnswer: () => {}, onSkip: () => {} })))
      check(html.includes('Original answer text') && html.includes('type="radio"') && html.includes('disabled=""'), 'Frozen original answer or input lock missing')
      check(html.includes('aria-busy="true"') === (phase === 'submitting'), 'Submitting and unconfirmed states were merged')
      check(html.includes('Retry the same answer') === (phase === 'unconfirmed'), 'Unknown answer has no explicit retry')
    }
  })
  await test('Cancelling a question is independent of answer submission and connection locks', () => {
    const question = { id: 'q', version: 2, turnId: 'turn', question: 'Choose' }
    const html = renderToString(h(I18nProvider, null, h(QuestionPanel, { question, busy: true, phase: 'unconfirmed',
      request: { action: 'answer', content: 'Original' }, onCancel: () => {}, onAnswer: () => {}, onSkip: () => {} })))
    const cancel = html.match(/<button[^>]*>Cancel this execution<\/button>/)?.[0]
    check(cancel && !cancel.includes('disabled'), 'The answer lock blocked explicit cancellation')
  })
  await test('Streaming activity comes from real running parts and stops when disconnected', () => {
    const wire = snapshot([{ ...row('a', 'assistant', 1, 'Prefix'), status: 'streaming' }], [], 'running')
    const active = render(wire).html
    check(active.includes('data-state="running"') && active.includes('class="wb-stream-marker"'), 'Real InProgress part did not render')
    const paused = render(wire, { paused: true }).html
    check(!paused.includes('class="wb-stream-marker"') && !paused.includes('data-streaming="true"'), 'Disconnected output still looked actively streaming')
    const completed = render(snapshot([row('a', 'assistant', 1, 'Answer')])).html
    check(!completed.includes('class="wb-stream-marker"'), 'A completed part kept its stream animation')
  })
  await test('ask_user tool rows expose the waiting action and the persisted answer receipt', () => {
    const tool: ConversationTool = { id: 'q', conversationId: 'ssr', turnId: 'turn', name: 'ask_user', arguments: '{"question":"Choose"}', status: 'awaiting_input', version: 2, createdAt }
    const waiting = { ...snapshot([], [tool], 'waiting'), pending: { id: 'q', turnId: 'turn', version: 2, question: 'Choose' } }
    const html = render(waiting).html
    check(html.includes('Answer question') && !html.includes('wb-call-activity'), 'Human input was treated as an executing tool')
    const answered = render(snapshot([{ ...row('result', 'tool_result', 1, 'Chosen answer'), toolCallId: 'q' }], [{ ...tool, status: 'ok', resultMessageId: 'result' }])).html
    check(answered.includes('wb-call-response') && answered.includes('Chosen answer'), 'Persisted question answer has no receipt')
    for (const content of ['{"ok":false}', '{"skipped":true}', '{"error":"an example"}']) {
      const receipt = render(snapshot([{ ...row('result', 'tool_result', 1, content), toolCallId: 'q' }], [{ ...tool, status: 'ok', resultMessageId: 'result' }])).html
      check(receipt.includes('data-state="ok"') && receipt.includes(content.replaceAll('"', '&quot;')), 'User answer JSON was interpreted as a tool failure or skip')
    }
  })
  await test('Real message action bars copy only text and preserve source feedback', () => {
    const answer = { ...row('a', 'assistant', 2, '**Answer**'), reasoning: 'Private notes', feedback: 1, usage: { promptTokens: 10, completionTokens: 2, cachedTokens: 0, cacheWriteTokens: 0 } }
    const { html, runtime, client } = render(snapshot([row('u', 'user', 1, 'Input'), answer]))
    check(client.thread().message({ id: 'a' }).getCopyText() === '**Answer**', 'Copy included reasoning or lost Markdown')
    check(html.includes('aria-label="Copy this reply"') && html.includes('aria-label="Copy this message"'), 'Real Copy primitives were not rendered')
    check(html.includes('Use this message again') && html.includes('aria-haspopup="menu"'), 'Reuse or the real overflow menu was not rendered')
    check(/aria-pressed="true"[^>]*title="Good reply"|title="Good reply"[^>]*aria-pressed="true"/.test(html), 'Persisted feedback was lost')
    check(html.includes('aria-haspopup="dialog"'), 'Usage details are not reachable by touch or keyboard')
    check(!runtime.thread.getState().capabilities.edit && !runtime.thread.getState().capabilities.reload, 'Unsupported message mutations were enabled')
  })
  await test('Suggestions render real titles without sending or overwriting the draft', () => {
    const { html, runtime, posts } = render(snapshot(), { suggestions: [{ prompt: 'Explain more', title: 'Details' }, { prompt: 'Summarize' }] })
    check((html.match(/class="test-suggestion"/g) ?? []).length === 2 && html.includes('Details') && html.includes('Summarize'), 'Suggestion scope did not render its titles')
    check(runtime.thread.composer.getState().text === 'Saved draft' && posts.length === 0, 'Rendering suggestions submitted or replaced the draft')
  })
  await test('Real quote preview reaches the existing submission content without a second API', async () => {
    const quote = { text: 'Selected line\nAnother line', messageId: 'answer' }
    const { html, runtime, posts } = render(snapshot(), { draft: 'Explain this', quote })
    check(html.includes('class="test-quote"') && html.includes('Remove quote') && html.includes('Selected line'), 'Quote preview or dismiss primitive missing')
    await runtime.thread.composer.send()
    check(posts.length === 1 && submissionText(posts[0]) === '> Selected line\n> Another line\n\nExplain this', 'Quote was visible but missing from submission')
    check(runtime.thread.composer.getState().quote === undefined, 'Sent quote was not cleared')
    runtime.thread.composer.setQuote(quote)
    runtime.thread.composer.setQuote(undefined)
    check(runtime.thread.composer.getState().quote === undefined, 'Quote dismissal did not clear runtime state')
  })
  await test('Unsaved editor navigation blocks browser Back, query changes and section changes', async () => {
    const router = createMemoryRouter([{ path: '*', element: h('div') }], {
      initialEntries: ['/s/me/presets', '/s/me/presets?create=1'], initialIndex: 1,
    })
    router.getBlocker('editor', ({ currentLocation, nextLocation }) => navigationChangesEditor(currentLocation, nextLocation))
    const wait = async () => { for (let count = 0; count < 10; count++) await Promise.resolve() }
    try {
      await router.navigate(-1)
      await wait()
      let blocker = router.state.blockers.get('editor')!
      check(blocker.state === 'blocked' && router.state.location.search === '?create=1', 'Browser Back discarded the editor')
      if (blocker.state === 'blocked') blocker.reset()
      check(router.state.location.search === '?create=1', 'Keep editing did not preserve the create route')
      await router.navigate('/s/me/agents')
      blocker = router.state.blockers.get('editor')!
      check(blocker.state === 'blocked' && router.state.location.pathname === '/s/me/presets', 'Section switch discarded the editor')
      if (blocker.state === 'blocked') blocker.reset()
      await router.navigate(-1)
      blocker = router.state.blockers.get('editor')!
      if (blocker.state === 'blocked') blocker.proceed()
      await wait()
      check(router.state.location.search === '' && router.state.location.pathname === '/s/me/presets', 'Confirmed Back did not reach the list')
      check(!navigationChangesEditor({ pathname: '/s/me/presets', search: '' }, { pathname: '/s/me/presets', search: '' }), 'Same editor was treated as navigation')
    } finally { router.dispose() }
  })
  await test('Mobile lists and details are routed independently of the desktop pane preference', () => {
    for (const open of [false, true]) {
      const list = paneVisibility(true, false, open)
      check(list.list && !list.detail && !list.switch, 'Mobile list inherited a drawer preference')
      const detail = paneVisibility(true, true, open)
      check(!detail.list && detail.detail && detail.switch, 'Mobile detail did not replace its list')
      const desktop = paneVisibility(false, true, open)
      check(desktop.list === open && desktop.detail && desktop.switch, 'Desktop pane no longer occupies a separate column')
    }
  })
  await test('Page headers share one row with navigation on the left and actions on the right', () => {
    const html = renderToString(h(PageHead, {
      toggle: h('button', { 'aria-label': 'List' }, 'List'),
      action: h('button', { 'aria-label': 'Save' }, 'Save'),
    }, h('h1', null, 'Page title')))
    check((html.match(/class="wb-main-head"/g) ?? []).length === 1, 'A second title row was rendered')
    check(html.indexOf('aria-label="List"') < html.indexOf('Page title') &&
      html.indexOf('Page title') < html.indexOf('aria-label="Save"'), 'Page header controls changed position')
    check(!html.includes('dialog') && !html.includes('wb-history'), 'A page header created a navigation drawer')
  })
  await test('English is the default regardless of browser language, with explicit selection preserved', () => {
    const originalStorage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
    const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, 'navigator')
    let saved: string | null = null
    Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: { getItem: () => saved } })
    Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { language: 'zh-CN' } })
    function LocaleProbe() { return h('span', null, useI18n().locale) }
    const locale = () => renderToString(h(I18nProvider, null, h(LocaleProbe)))
    try {
      check(locale() === '<span>en</span>', 'Browser language replaced the English default')
      saved = 'zh'
      check(locale() === '<span>zh</span>', 'Explicit language selection was ignored')
      saved = 'invalid'
      check(locale() === '<span>en</span>', 'Invalid selection did not fall back to English')
      Object.defineProperty(globalThis, 'localStorage', { configurable: true, get: () => { throw new Error('Storage disabled') } })
      check(locale() === '<span>en</span>', 'Unavailable storage did not fall back to English')
    } finally {
      if (originalStorage) Object.defineProperty(globalThis, 'localStorage', originalStorage)
      else Reflect.deleteProperty(globalThis, 'localStorage')
      if (originalNavigator) Object.defineProperty(globalThis, 'navigator', originalNavigator)
      else Reflect.deleteProperty(globalThis, 'navigator')
    }
  })
  await test('Real Provider, empty thread and Composer support SSR without DOM or API', () => {
    check(typeof window === 'undefined' && typeof document === 'undefined', 'DOM must not be mocked')
    const { html } = render(snapshot(), { draft: '' })
    check(html.includes('<form') && html.includes('<textarea') && disabled(html, 'Send') && !html.includes('<article'), 'Invalid empty thread or Composer')
  })
  await test('Real ConversationThread renders user text, Markdown and summary seam', () => {
    const { html } = render(snapshot([row('u', 'user', 1, '<User>'), row('a', 'assistant', 2, '**Real answer**'), { ...row('summary', 'assistant', 3, 'Summary seam'), replacesThrough: 2 }]))
    check(html.includes('data-role="user"') && html.includes('&lt;User&gt;') && html.includes('<strong>Real answer</strong>') && html.includes('wb-msg-summary'), 'Real message components did not render')
    samples.push(html.match(/<strong>.*?<\/strong>/)?.[0] ?? '')
  })
  await test('Reasoning keeps the same title while active and complete', () => {
    for (const status of ['running', 'completed'] as const) {
      const message = { ...row('r', 'reasoning', 1, 'Reasoning content'), status: status === 'running' ? 'streaming' as const : 'complete' as const }
      const { html } = render(snapshot([message], [], status))
      check(html.includes('class="wb-reasoning-label">Reasoning</span>') && !html.includes('Thinking'), 'Reasoning title changed with execution state')
      check(html.includes('data-active="true"') === (status === 'running'), 'Active indicator did not match execution state')
      check(html.includes('wb-reasoning-elapsed') === (status === 'running'), 'Elapsed time did not match execution state')
    }
  })
  await test('Real streaming text and separate reasoning receive running props', () => {
    const { html } = render(snapshot([{ ...row('r', 'reasoning', 1, 'Reasoning prefix'), status: 'streaming' }, { ...row('a', 'assistant', 2, 'Text prefix'), status: 'streaming' }], [], 'running'))
    check(html.includes('data-active="true"') && html.includes('Reasoning prefix') && html.includes('data-streaming="true"') && html.includes('Text prefix'), 'Streaming props did not reach real components')
    samples.push(html.match(/<div class="wb-markdown"[^>]*>/)?.[0] ?? '')
  })
  const states: ConversationTool['status'][] = ['pending', 'ok', 'failed', 'awaiting_input', 'cancelled', 'interrupted']
  const calls = states.map((status, index): ConversationTool => ({ id: `call-${index}`, conversationId: 'ssr', turnId: 'turn', name: 'query', arguments: '{"q":"Argument"}', status, result: status === 'ok' ? '{"documentId":"doc-id"}' : undefined, errorCode: status === 'failed' ? 'backend_failed' : undefined, version: 1, createdAt }))
  await test('Auxiliary messages have compact spacing only within the same turn', () => {
    const tool: ConversationTool = { id: 'call', conversationId: 'ssr', turnId: 'turn', name: 'query', arguments: '{}', status: 'ok', resultMessageId: 'result', version: 1, createdAt }
    const wire = snapshot([
      row('u', 'user', 1, 'Question'), row('r', 'reasoning', 2, 'Reasoning'),
      row('a', 'assistant', 3, 'Checking'), { ...row('call', 'tool_call', 4, ''), toolCallId: 'call' },
      { ...row('result', 'tool_result', 5, '{}'), toolCallId: 'call' }, row('answer', 'assistant', 6, 'Answer'),
      { ...row('next-user', 'user', 7, 'Next question'), turnId: 'next-turn' },
      { ...row('next-reasoning', 'reasoning', 8, 'New reasoning'), turnId: 'next-turn' },
    ], [tool])
    const articles = render(wire).html.match(/<article\b[^>]*>/g) ?? []
    check(articles.length === 7, 'Tool results created a duplicate message')
    check(articles.filter((article) => article.includes('data-compact="true"')).length === 3, 'Auxiliary spacing did not remain within its turn')
    check(articles[3].includes('data-kind="tool"') && articles[1].includes('data-kind="reasoning"'), 'Visual message kinds missing')
    check(!articles[5].includes('data-compact') && !articles[6].includes('data-compact'), 'A new turn inherited compact spacing')
  })
  await test('Real Parts render all six BackendTool states without missing registry or empty bubbles', () => {
    const { html } = render(snapshot([], calls, 'running'))
    check(states.every((state) => html.includes(`class="wb-call" data-state="${state}"`)), 'Not all six tool states rendered')
    check((html.match(/class="aui-tool"/g) ?? []).length === 6 && !html.includes('wb-bubble') && html.includes('backend_failed') && html.includes('class="wb-call-open"'), 'Duplicate tool, empty bubble or missing artifact entry')
    samples.push(...(html.match(/class="wb-call" data-state="[a-z_]+"/g) ?? []))
  })
  await test('Real Fallback renderer receives call ID, args, result, interrupt and status', () => {
    const { html, tools, runtime } = render(snapshot([], calls, 'running'), { inspect: true })
    check(tools.length === 6 && tools.every((part, index) => part.toolCallId === calls[index].id && part.toolName === 'query' && part.argsText === calls[index].arguments && part.args.q === 'Argument'), 'Actual props missing')
    check(tools[0].status.type === 'running' && tools[0].result === undefined && tools[3].status.type === 'requires-action' && tools[3].interrupt?.type === 'human', 'Invalid streaming or requires-action state')
    check(tools.filter((_, index) => [1, 2, 4, 5].includes(index)).every((part) => part.result !== undefined) && tools[2].isError && tools[4].isError && tools[5].isError, 'Invalid terminal tool states')
    check(!runtime.thread.getState().capabilities.answerToolCall, 'UI tool execution was incorrectly enabled')
    samples.push(html.match(/<span data-call="call-3"[^>]*>/)?.[0] ?? '')
  })
  await test('Unknown tools and incomplete streaming arguments render without a tools list', () => {
    const argsText = '{"q":"Partial'
    const wire = snapshot([{ ...row('legacy', 'tool_call', 1, argsText), status: 'streaming', call: { name: 'unknown_tool', arguments: argsText } }], [], 'running')
    const { html } = render(wire)
    const { tools } = render(wire, { inspect: true })
    check(html.includes('title="unknown tool"') && html.includes('class="wb-call" data-state="pending"') && !html.includes('wb-bubble'), 'Dynamic tool renderer did not run')
    check(tools[0]?.toolCallId === 'legacy' && tools[0].argsText === argsText && tools[0].args.q === 'Partial' && tools[0].status.type === 'running', 'Incomplete arguments did not reach the real renderer')
  })
  await test('Real Parts complete reasoning while the last text part is still streaming', () => {
    const { texts, reasoning } = render(snapshot([{ ...row('a', 'assistant', 1, 'Text'), reasoning: 'Reasoning', status: 'streaming' }], [], 'running'), { inspect: true })
    check(texts[0]?.status.type === 'running' && reasoning[0]?.status.type === 'complete', 'Message status overwrote part status')
  })
  await test('An idle nonempty draft submits through the real runtime with the text contract', async () => {
    const { html, runtime, posts } = render(snapshot())
    check(editable(html) && !disabled(html, 'Send') && disabled(html, 'Stop'), 'Invalid idle Composer state')
    await runtime.thread.composer.send()
    check(posts.length === 1 && posts[0].role === 'user' && posts[0].content[0].type === 'text' && posts[0].content[0].text === 'Saved draft', 'Real onNew did not receive the draft')
  })
  await test('Running blocks sending but preserves draft editing and Cancel without fake replies', async () => {
    const { html, runtime, posts } = render(snapshot([row('u', 'user', 1, 'Question')], [], 'running'))
    check(editable(html) && disabled(html, 'Send') && !disabled(html, 'Stop') && !html.includes('data-role="assistant"'), 'Invalid running lock or fake upcoming reply')
    runtime.thread.composer.setText('New draft while running')
    await runtime.thread.composer.send()
    check(posts.length === 0 && runtime.thread.composer.getState().text === 'New draft while running', 'Send lock disabled editing or cleared the draft')
    samples.push(html.match(/<textarea[^>]*>.*?<\/textarea>/)?.[0] ?? '', html.match(/<button[^>]*aria-label="Send"[^>]*>/)?.[0] ?? '')
  })
  await test('Waiting or an independent send lock preserves editing without triggering onNew', async () => {
    for (const status of ['waiting', 'completed'] as const) {
      const { html, runtime, posts } = render(snapshot([], [], status), { blocked: true })
      check(editable(html) && disabled(html, 'Send') && disabled(html, 'Stop'), 'Send lock incorrectly disabled editing')
      await runtime.thread.composer.send()
      check(posts.length === 0 && runtime.thread.composer.getState().text === 'Saved draft', 'Locked send triggered onNew')
    }
  })
  return { count, samples }
}

it('runs all 24 real React SSR contracts in a Node environment without a DOM', async () => {
  expect((await runConversationSsrTests()).count).toBe(24)
})
