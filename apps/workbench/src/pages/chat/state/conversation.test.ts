// @vitest-environment node
import { expect, it } from 'vitest'
import type { ChatMessage, ConversationSnapshot, ConversationTurn, ConversationTool } from '@console/types'
import { workbenchApi as api, ApiError } from '@console/lib/api'
import { fromThreadMessageLike } from '@assistant-ui/core'
import { ConversationStore, conversationReducer, conversationSpaceKey, getConversationStore, answerBlock, interactionMatchesQuestion, isVersionedQuestion, makeOptimistic } from './conversationStore'
import { convertProjectedMessage, documentArtifactId, projectConversation, submissionText, toolMessage } from './conversationProjection'
import { ConversationEventDecoder } from '../../../stream'
import { questionAnswer, questionDraftKey, readQuestionDraft, toggleQuestionChoice } from '../composer/ChatControls'

const check = (condition: unknown, label: string) => { if (!condition) throw new Error(label) }
const message = (id: string, role: ChatMessage['role'], seq: number, content: string, stepIndex = 0): ChatMessage => ({
  ...makeOptimistic('c1', id, content), role, seq, turnId: 't1', stepIndex, version: 1,
  createdAt: `2026-10-31T00:00:${String(seq).padStart(2, '0')}Z`,
})
const turn: ConversationTurn = {
  id: 't1', conversationId: 'c1', userMessageId: 'u1', clientMessageId: 'request1', status: 'running',
  stepIndex: 0, version: 1, createdAt: '2026-10-31T00:00:01Z', updatedAt: '2026-10-31T00:00:01Z',
}
const snapshot = (items: ChatMessage[] = [], tools: ConversationTool[] = []): ConversationSnapshot => ({
  conversation: {
    id: 'c1', title: 'Test', providerId: 'p1', modelId: 'm1', contextWindow: 8192, reasoningEffort: '', systemPrompt: '',
    tools: null, asks: true, createdBy: 'owner', version: 1, createdAt: turn.createdAt, updatedAt: turn.updatedAt,
  },
  items, tools, turn, pending: null, cursor: 10,
  context: { window: 8192, used: 0, system: 0, tools: 0, conversation: 0, measured: false },
})

export function runConversationTests(): number {
  let count = 0
  const test = (label: string, run: () => void) => {
    try { run(); count++ } catch (error) { throw new Error(`${label}: ${String(error)}`) }
  }
  test('Question selection is explicit, ordered and does not confuse commas in labels', () => {
    const question = { id: 'q', turnId: turn.id, version: 2, question: 'Choose', options: [{ label: 'A, B' }, { label: 'C' }] }
    check(toggleQuestionChoice(question, ['C'], 'A, B').join('|') === 'A, B', 'Single selection did not replace the previous option')
    check(questionAnswer(question, ['C'], 'Free answer') === 'Free answer', 'Single free answer did not override the choice')
    const multiple = { ...question, multiple: true }
    const selected = toggleQuestionChoice(multiple, ['C'], 'A, B')
    check(questionAnswer(multiple, selected, 'Details') === 'A, B\nC\nDetails', 'Multiple answers lost source order or comma content')
    check(questionAnswer(multiple, toggleQuestionChoice(multiple, selected, 'C'), '') === 'A, B', 'Unchecking did not remove the choice')
    check(questionAnswer(multiple, ['invalid'], ' ') === '', 'Invalid choices created an answer')
  })
  test('Question drafts are scoped to account, space, turn and version', () => {
    const question = { id: 'q', turnId: turn.id, version: 2, question: 'Choose', options: [{ label: 'A' }, { label: 'B' }], multiple: true }
    const original = Object.getOwnPropertyDescriptor(globalThis, 'sessionStorage')
    const storage = new Map<string, string>()
    Object.defineProperty(globalThis, 'sessionStorage', { configurable: true, value: { getItem: (key: string) => storage.get(key) ?? null } })
    try {
      storage.set(questionDraftKey('account:me', question), JSON.stringify({ selected: ['B', 'invalid', 'A', 'B'], own: 'Details' }))
      const restored = readQuestionDraft('account:me', question)
      check(restored.selected.join(',') === 'A,B' && restored.own === 'Details', 'Draft restoration did not validate options')
      check(readQuestionDraft('other:me', question).selected.length === 0 && readQuestionDraft('account:group', question).own === '', 'Question draft leaked across scope')
      check(readQuestionDraft('account:me', { ...question, version: 3 }).own === '', 'A new question version inherited an old draft')
    } finally {
      if (original) Object.defineProperty(globalThis, 'sessionStorage', original)
      else Reflect.deleteProperty(globalThis, 'sessionStorage')
    }
  })
  test('Unconfirmed answers cannot be replayed under another question or turn', () => {
    const question = { id: 'q', turnId: turn.id, version: 2, question: 'Choose' }
    const request = { callId: 'q', turnId: turn.id, version: 2, action: 'answer' as const, content: 'Answer', requestId: 'original' }
    check(interactionMatchesQuestion(request, question), 'Original answer was rejected')
    check(!interactionMatchesQuestion(request, { ...question, version: 3 }) && !interactionMatchesQuestion(request, { ...question, turnId: 'another' }), 'Unconfirmed answer crossed a question boundary')
    const store = new ConversationStore()
    store.dispatch({ type: 'interaction', interaction: request })
    store.dispatch({ type: 'snapshot', snapshot: { ...snapshot(), turn: { ...turn, status: 'waiting' }, pending: { ...question, version: 3 } } })
    check(store.getState().interaction === null, 'Invalid original request still locked the current question')
  })
  test('A delayed snapshot cannot restore a question after its command acknowledgement', () => {
    const store = new ConversationStore()
    const waiting = { ...snapshot(), turn: { ...turn, status: 'waiting' as const, version: 2 }, pending: { id: 'q', turnId: turn.id, version: 2, question: 'Choose' } }
    store.dispatch({ type: 'snapshot', snapshot: waiting })
    store.dispatch({ type: 'ack', turn: { ...turn, status: 'queued', version: 3 } })
    store.dispatch({ type: 'snapshot', snapshot: waiting })
    check(store.getState().snapshot?.turn?.status === 'queued' && store.getState().snapshot?.pending === null, 'Late snapshot restored a confirmed question')
  })
  test('One rule decides whether a question can be answered', () => {
    const question = { id: 'q', turnId: turn.id, version: 2, question: 'Choose' }
    const waiting: ConversationTurn = { ...turn, status: 'waiting' }
    check(answerBlock({ question: null, turn: waiting, connection: 'connected' }) === null, 'No question was blocked')
    check(answerBlock({ question, turn: waiting, connection: 'connected' }) === null, 'A ready question was blocked')
    check(answerBlock({ question, turn, connection: 'connected' }) === 'outdated', 'A running turn accepted an answer')
    check(answerBlock({ question, turn: { ...waiting, cancelRequestedAt: turn.createdAt }, connection: 'connected' }) === 'cancelling', 'A cancelling turn accepted an answer')
    check(answerBlock({ question, turn: waiting, connection: 'reconnecting' }) === 'offline', 'A disconnected view accepted an answer')
  check(answerBlock({ question, turn: waiting, connection: 'loading' }) === null, 'A question waited for a stream it did not need')
    check(answerBlock({ question, turn: waiting, connection: 'connected', busy: true }) === 'busy', 'A busy view accepted an answer')
    check(answerBlock({ question, turn: waiting, connection: 'connected', stopping: true }) === 'cancelling', 'A stop in flight accepted an answer')
    check(answerBlock({ question: { ...question, version: 0 }, turn: waiting, connection: 'connected' }) === 'outdated', 'A legacy question accepted an answer')
    check(answerBlock({ question, turn: { ...waiting, id: 'other' }, connection: 'connected' }) === 'outdated', 'Another turn\'s question accepted an answer')
  })
  test('Quoted submissions include the selected text in the existing content protocol', () => {
    const content = [{ type: 'text' as const, text: 'Explain this' }]
    check(submissionText({ content }) === 'Explain this', 'Ordinary message text changed')
    check(submissionText({ content, metadata: { custom: { quote: { text: 'First line\r\nSecond line', messageId: 'answer' } } } }) === '> First line\n> Second line\n\nExplain this', 'Quote was omitted from the server request')
    check(submissionText({ content, metadata: { custom: { quote: { text: 1 } } } }) === 'Explain this', 'Invalid quote corrupted the request')
  })
  test('Persistent prefix receives deltas and full replacement with the same ID', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([{ ...message('a1', 'assistant', 2, 'Prefix'), status: 'streaming' }]) })
    store.dispatch({ type: 'event', event: { cursor: 11, conversationId: 'c1', type: 'message.delta', messageId: 'a1', text: ' suffix' } })
    check(store.getState().snapshot?.items[0].content === 'Prefix suffix', 'Delta lost')
    store.dispatch({ type: 'event', event: { cursor: 12, conversationId: 'c1', type: 'message.upsert', message: { ...message('a1', 'assistant', 2, 'Final answer'), version: 2 } } })
    check(store.getState().snapshot?.items.length === 1 && store.getState().snapshot?.items[0].content === 'Final answer', 'Full message did not replace the prefix')
  })
  test('Duplicate cursor does not append twice', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([message('a1', 'assistant', 2, '')]) })
    const event = { cursor: 11, conversationId: 'c1', type: 'message.delta' as const, messageId: 'a1', text: 'Once' }
    store.dispatch({ type: 'event', event }); store.dispatch({ type: 'event', event })
    check(store.getState().snapshot?.items[0].content === 'Once', 'Duplicate delta')
  })
  test('A cursor gap preserves the cursor and prefix', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([message('a1', 'assistant', 2, 'Prefix')]) })
    let threw = false
    try { store.dispatch({ type: 'event', event: { cursor: 12, conversationId: 'c1', type: 'message.delta', messageId: 'a1', text: 'Wrong' } }) } catch { threw = true }
    check(threw && store.getState().snapshot?.cursor === 10 && store.getState().snapshot?.items[0].content === 'Prefix', 'Cursor gap corrupted state')
  })
  test('Events from another conversation do not pollute the current runtime', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([message('a1', 'assistant', 2, 'Original text')]) })
    store.dispatch({ type: 'event', event: { cursor: 11, conversationId: 'c2', type: 'message.delta', messageId: 'a1', text: 'Foreign text' } })
    check(store.getState().snapshot?.cursor === 10 && store.getState().snapshot?.items[0].content === 'Original text', 'Cross-conversation contamination')
  })
  test('Optimistic acknowledgement uses request ID rather than content', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: { ...snapshot([message('u1', 'user', 1, 'Same text')]), turn: null } })
    store.dispatch({ type: 'optimistic', message: makeOptimistic('c1', 'request1', 'Same text') })
    check(projectConversation(store.getState()).length === 2, 'Different IDs were deduplicated by content')
    store.dispatch({ type: 'ack', turn: { ...turn, userMessageId: 'u2' }, message: message('u2', 'user', 3, 'Same text') })
    check(store.getState().optimistic === null && store.getState().snapshot?.items.some((row) => row.id === 'u2'), 'ID acknowledgement failed')
    check(projectConversation(store.getState()).at(-1)?.id === 'request1', 'Acknowledgement changed the user message render key')
  })
  test('User message keeps its render key when the turn event arrives before the message', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: { ...snapshot(), turn: null } })
    store.dispatch({ type: 'optimistic', message: makeOptimistic('c1', 'request1', 'Message in flight') })
    store.dispatch({ type: 'event', event: { cursor: 11, conversationId: 'c1', type: 'turn.upsert', turn } })
    check(projectConversation(store.getState())[0]?.optimistic === true, 'The turn event removed the user message before its row arrived')
    store.dispatch({ type: 'event', event: { cursor: 12, conversationId: 'c1', type: 'message.upsert', message: message('u1', 'user', 1, 'Message in flight') } })
    store.dispatch({ type: 'ack', turn })
    const projected = projectConversation(store.getState())
    check(projected.length === 1 && projected[0].id === 'request1' && projected[0].source?.id === 'u1' && !projected[0].optimistic,
      'The confirmed user message lost its render key or server identity')
  })
  test('Request acknowledgement cannot overwrite a newer SSE turn version', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: { ...snapshot(), turn: { ...turn, status: 'completed', version: 5 } } })
    store.dispatch({ type: 'ack', turn })
    check(store.getState().snapshot?.turn?.version === 5 && store.getState().snapshot?.turn?.status === 'completed', 'Stale acknowledgement overwrote newer state')
  })
  test('Reasoning and text from different steps stay separate and ordered', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([
      message('r1', 'reasoning', 1, 'Reasoning 1'), message('a1', 'assistant', 2, 'Text 1'),
      message('r2', 'reasoning', 3, 'Reasoning 2', 1), message('a2', 'assistant', 4, 'Text 2', 1),
    ]) })
    check(projectConversation(store.getState()).map((row) => row.id).join(',') === 'r1,a1,r2,a2', 'Parts merged across steps')
  })
  test('Tool results merge by call ID and early tool projections keep a stable ID', () => {
    const tool: ConversationTool = { id: 'call1', conversationId: 'c1', turnId: 't1', name: 'query', arguments: '{}', result: '{"rows":[]}', status: 'ok', version: 2, createdAt: turn.createdAt }
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([], [tool]) })
    check(projectConversation(store.getState())[0].id === 'tool:call1', 'Unstable tool ID')
    const call = { ...message('call-row', 'tool_call', 2, '{}'), toolCallId: 'call1' }
    const result = { ...message('result-row', 'tool_result', 3, tool.result!), toolCallId: 'call1' }
    store.dispatch({ type: 'snapshot', snapshot: snapshot([call, result], [tool]) })
    const projected = projectConversation(store.getState())
    check(projected.length === 1 && projected[0].id === 'tool:call1' && !projected[0].actionable, 'Tool duplicated or became a rateable reply')
  })
  test('Tool results resolve from authoritative messages without a duplicate result', () => {
    const tool: ConversationTool = { id: 'call1', conversationId: 'c1', turnId: 't1', name: 'document_write', arguments: '{}', resultMessageId: 'result1', status: 'ok', version: 2, createdAt: turn.createdAt }
    const call = { ...message('call1', 'tool_call', 2, ''), toolCallId: 'call1' }
    const result = { ...message('result1', 'tool_result', 3, '{"documentId":"doc1"}'), toolCallId: 'call1' }
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([call, result], [tool]) })
    const projected = projectConversation(store.getState())
    check(projected.length === 1 && projected[0].tool?.result === result.content, 'Authoritative result did not reach the tool display')
    check(documentArtifactId(projected[0].tool?.result) === 'doc1', 'Artifact reference lost')
    check(store.getState().snapshot?.tools[0].result === undefined, 'State layer duplicated the tool result')
  })
  test('An empty turn does not fabricate an assistant message', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([message('u1', 'user', 1, 'Question')]) })
    check(projectConversation(store.getState()).every((row) => row.role !== 'assistant'), 'Fabricated assistant message')
  })
  test('Submission lock synchronously blocks duplicate sends in the same frame', () => {
    const store = new ConversationStore()
    check(store.acquire() && !store.acquire(), 'Lock did not take effect')
    store.release(); check(store.acquire(), 'Lock was not released')
  })
  test('Pending questions keep their version regardless of tool and turn event order', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot() })
    const tool: ConversationTool = { id: 'question1', conversationId: 'c1', turnId: 't1', name: 'ask_user', arguments: '{"question":"Please choose"}', status: 'awaiting_input', version: 7, createdAt: turn.createdAt }
    store.dispatch({ type: 'event', event: { cursor: 11, conversationId: 'c1', type: 'tool.upsert', tool } })
    store.dispatch({ type: 'event', event: { cursor: 12, conversationId: 'c1', type: 'turn.upsert', turn: { ...turn, status: 'waiting', version: 2 } } })
    check(store.getState().snapshot?.pending?.version === 7 && store.getState().snapshot?.pending?.turnId === 't1', 'Question version or identity lost')
  })
  test('Summary stays separate at the replacesThrough seam', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([
      message('u1', 'user', 1, 'One'), message('a1', 'assistant', 2, 'Two'),
      message('u2', 'user', 3, 'Three'), { ...message('summary', 'assistant', 4, 'Summary'), replacesThrough: 2 },
    ]) })
    const rows = projectConversation(store.getState())
    check(rows.map((row) => row.id).join(',') === 'u1,a1,summary,u2' && rows[2].summary === 'Summary' && !rows[2].actionable, 'Incorrect summary position')
  })
  test('SSE chunks preserve cursor, type and keep-alive across split CRLF', () => {
    let text = ''
    let heartbeat = 0
    const decoder = new ConversationEventDecoder('c1', (event) => { text = event.type }, () => { heartbeat++ })
    decoder.push('id: 11\r')
    decoder.push('\ndata: ' + JSON.stringify({ cursor: 11, conversationId: 'c1', type: 'message.delta', messageId: 'a1', text: 'Chunk' }) + '\r\n\r')
    decoder.push('\n: keep-')
    decoder.push('alive\n\n')
    check(text === 'message.delta' && heartbeat === 1, 'Cursor, type or split heartbeat lost')
  })
  test('SSE rejects mismatched event IDs, foreign conversations and invalid JSON without progress', () => {
    let events = 0
    for (const frame of ['id: 12\ndata: {"cursor":11,"conversationId":"c1"}\n\n', 'id: 11\ndata: {"cursor":11,"conversationId":"c2"}\n\n', 'id: 11\ndata: broken\n\n']) {
      let failed = false
      try { new ConversationEventDecoder('c1', () => { events++ }).push(frame) } catch { failed = true }
      check(failed, 'Invalid frame was not rejected')
    }
    check(events === 0, 'Invalid event counted as valid progress')
  })
  test('Reducer ignores stale message versions while consuming valid cursors', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([{ ...message('a1', 'assistant', 2, 'New content'), version: 3 }]) })
    const state = conversationReducer(store.getState(), { type: 'event', event: { cursor: 11, conversationId: 'c1', type: 'message.upsert', message: message('a1', 'assistant', 2, 'Old content') } })
    check(state.snapshot?.cursor === 11 && state.snapshot.items[0].content === 'New content', 'Stale version overwrote content')
  })
  test('Unconfirmed requests keep their ID across reconstruction and isolate account and space', () => {
    const descriptor = Object.getOwnPropertyDescriptor(globalThis, 'sessionStorage')
    const saved = new Map<string, string>()
    Object.defineProperty(globalThis, 'sessionStorage', { configurable: true, value: {
      getItem: (key: string) => saved.get(key) ?? null,
      setItem: (key: string, value: string) => saved.set(key, value),
      removeItem: (key: string) => saved.delete(key),
    } })
    try {
      const original = new ConversationStore('account:space:c1')
      original.dispatch({ type: 'submission', submission: { clientMessageId: 'stable-request', conversationId: 'c1', content: 'Unconfirmed' } })
      original.dispatch({ type: 'optimistic', message: makeOptimistic('c1', 'stable-request', 'Unconfirmed') })
      const restored = new ConversationStore('account:space:c1')
      check(restored.getState().submission?.clientMessageId === 'stable-request' && restored.getState().optimistic?.id === 'stable-request', 'Reconstruction lost the request ID')
      check(new ConversationStore('other:space:c1').getState().submission === null && new ConversationStore('account:other:c1').getState().submission === null, 'Request leaked across account or space')
    } finally {
      if (descriptor) Object.defineProperty(globalThis, 'sessionStorage', descriptor)
      else Reflect.deleteProperty(globalThis, 'sessionStorage')
    }
  })
  test('Structured artifact IDs and artifact refs take priority over legacy slugs', () => {
    check(documentArtifactId('{"documentId":"document1","slug":"old-name","artifact":{"ref":"document2"}}') === 'document1', 'documentId did not take priority')
    check(documentArtifactId('{"artifact":{"ref":{"id":"document2"}}}') === 'document2', 'Artifact ref could not be opened')
    check(documentArtifactId('{"slug":"legacy-name-only"}') === null, 'Slug was incorrectly treated as an ID')
  })
  test('Legacy tool_call without toolCallId merges results using row.id', () => {
    const store = new ConversationStore()
    const call = { ...message('legacy-call', 'tool_call', 1, '{}'), call: { name: 'query', arguments: '{}', icon: 'database', summary: ['Legacy summary'] } }
    const result = { ...message('result', 'tool_result', 2, 'Legacy result'), toolCallId: 'legacy-call' }
    store.dispatch({ type: 'snapshot', snapshot: snapshot([call, result]) })
    const rows = projectConversation(store.getState())
    check(rows.length === 1 && rows[0].id === 'tool:legacy-call', 'Legacy call duplicated or lost')
    const converted = fromThreadMessageLike(convertProjectedMessage(rows[0]), 'fallback', { type: 'running' })
    check(converted.content[0].type === 'tool-call' && converted.content[0].toolCallId === 'legacy-call' && converted.content[0].result === 'Legacy result', 'Real assistant-ui conversion lost tool identity or result')
    check(rows[0].source?.call?.icon === 'database' && rows[0].tool?.status === 'ok', 'Legacy tool metadata lost')
  })
  test('Legacy whole-row tool results render by row.id and preserve explicit failure', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: { ...snapshot([{ ...message('old-tool', 'tool', 1, '{"ok":false,"error":"failed"}'), call: { name: 'query', arguments: '{}' } }]), turn: null } })
    const rows = projectConversation(store.getState())
    check(rows.length === 1 && rows[0].tool?.id === 'old-tool' && rows[0].tool.status === 'failed' && !rows[0].actionable, 'Invalid legacy whole-row tool state')
  })
  test('Adding reasoning preserves the text part ID and source metadata', () => {
    const store = new ConversationStore()
    const row = { ...message('a1', 'assistant', 2, 'Text'), status: 'streaming' as const, provider: 'provider-name', usage: { promptTokens: 7, completionTokens: 9, cachedTokens: 2, cacheWriteTokens: 0 } }
    store.dispatch({ type: 'snapshot', snapshot: snapshot([row]) })
    const before = fromThreadMessageLike(projectConversation(store.getState())[0], '', { type: 'running' })
    store.dispatch({ type: 'event', event: { cursor: 11, conversationId: 'c1', type: 'message.upsert', message: { ...row, reasoning: 'Reasoning', version: 2 } } })
    const projected = projectConversation(store.getState())[0]
    const after = fromThreadMessageLike(projected, '', { type: 'running' })
    check(before.content[0].type === 'text' && after.content[1].type === 'text' && after.content[0].type === 'reasoning' &&
      before.content[0].id === 'a1:text' && after.content[1].id === before.content[0].id && after.content[0].id === 'a1:reasoning', 'Part identity changed with its index')
    check(projected.source?.provider === 'provider-name' && projected.source.usage.promptTokens === 7 && projected.metadata?.custom?.source === projected.source, 'Source metadata lost')
  })
  test('User-role summaries do not switch legacy turns and use a valid system part', () => {
    const store = new ConversationStore()
    const legacy = (row: ChatMessage) => ({ ...row, turnId: undefined })
    store.dispatch({ type: 'snapshot', snapshot: { ...snapshot([
      legacy(message('u1', 'user', 1, 'Question')), legacy(message('a1', 'assistant', 2, 'Earlier text')),
      { ...legacy(message('summary', 'user', 3, 'Summary')), replacesThrough: 2 }, legacy(message('a2', 'assistant', 4, 'Final reply')),
    ]), turn: null } })
    const rows = projectConversation(store.getState())
    check(!rows.find((row) => row.id === 'a1')?.actionable && rows.find((row) => row.id === 'a2')?.actionable, 'Summary switched the legacy turn and misdirected ratings')
    const seam = rows.find((row) => row.id === 'summary')!
    const converted = fromThreadMessageLike(seam, '', { type: 'running' })
    check(converted.role === 'system' && !seam.status && !seam.actionable && converted.content[0].type === 'text', 'Summary violated the assistant-ui contract')
  })
  test('Six tool states render independently by call ID and terminal tools require no UI execution', () => {
    const states: ConversationTool['status'][] = ['pending', 'ok', 'failed', 'awaiting_input', 'cancelled', 'interrupted']
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: snapshot([], states.map((status, index) => ({ id: `call-${index}`, conversationId: 'c1', name: 'query', arguments: '{}', status, version: 1, createdAt: turn.createdAt }))) })
    const rows = projectConversation(store.getState())
    check(rows.length === 6 && rows.every((row, index) => row.tool?.status === states[index] && row.id === `tool:call-${index}`), 'Tool states were mixed')
    const converted = rows.map((row) => fromThreadMessageLike(row, '', { type: 'running' }))
    check(converted[0].status?.type === 'running' && converted[3].status?.type === 'requires-action', 'Invalid waiting state')
    check(converted[4].status?.type === 'incomplete' && converted[4].status.reason === 'cancelled', 'Invalid cancellation state')
    check(converted.filter((_, index) => [1, 2, 4, 5].includes(index)).every((row) => row.content[0].type === 'tool-call' && row.content[0].result !== undefined), 'Terminal tool incorrectly became unexecuted')
  })
  test('toolMessage preserves source usage, provider, call summary and real tool ID', () => {
    const source = { ...message('source-tool', 'tool_call', 2, '{}'), provider: 'provider', call: { name: 'query', arguments: '{}', icon: 'database', summary: ['Summary'] } }
    const tool: ConversationTool = { id: 'call-id', conversationId: 'c1', name: 'query', arguments: '{}', result: 'done', status: 'ok', version: 2, createdAt: turn.createdAt }
    const rendered = toolMessage(tool, source)
    check(rendered.toolCallId === 'call-id' && rendered.id === source.id && rendered.provider === 'provider' && rendered.call?.summary?.[0] === 'Summary', 'Tool source information was cleared')
  })
  test('Resuming from waiting renders a separate new step and clears the old interaction', () => {
    const store = new ConversationStore()
    const tool: ConversationTool = { id: 'q1', conversationId: 'c1', turnId: turn.id, name: 'ask_user', arguments: '{"question":"Please choose"}', status: 'awaiting_input', version: 2, createdAt: turn.createdAt }
    store.dispatch({ type: 'snapshot', snapshot: { ...snapshot([message('a1', 'assistant', 2, 'Step one')], [tool]), turn: { ...turn, status: 'waiting', version: 2 }, pending: { id: 'q1', question: 'Please choose', version: 2, turnId: turn.id } } })
    store.dispatch({ type: 'interaction', interaction: { callId: 'q1', turnId: turn.id, version: 2, action: 'answer', content: 'Answer', requestId: 'response1' } })
    store.dispatch({ type: 'event', event: { cursor: 11, conversationId: 'c1', type: 'turn.upsert', turn: { ...turn, version: 3, status: 'running', stepIndex: 1 } } })
    store.dispatch({ type: 'event', event: { cursor: 12, conversationId: 'c1', type: 'message.upsert', message: { ...message('a2', 'assistant', 3, 'Step two', 1), status: 'streaming' } } })
    const rows = projectConversation(store.getState())
    check(store.getState().snapshot?.pending === null && store.getState().interaction === null, 'Resuming did not clear the waiting state')
    check(rows.find((row) => row.id === 'a1')?.status?.type === 'complete' && rows.find((row) => row.id === 'a2')?.status?.type === 'running', 'Old step reactivated or new part lost')
  })
  test('A stale turn ACK with the same timestamp cannot overwrite a newer turn or clear its submission', () => {
    const store = new ConversationStore()
    const newer = { ...turn, id: 't2', userMessageId: 'u2', clientMessageId: 'request2', status: 'waiting' as const }
    store.dispatch({ type: 'snapshot', snapshot: { ...snapshot([message('u1', 'user', 1, 'Old'), message('u2', 'user', 5, 'New')]), turn: newer, pending: { id: 'new-question', question: 'New question', turnId: 't2', version: 1 } } })
    store.dispatch({ type: 'submission', submission: { clientMessageId: 'request3', conversationId: 'c1', content: 'New' } })
    store.dispatch({ type: 'optimistic', message: makeOptimistic('c1', 'request3', 'New') })
    store.dispatch({ type: 'ack', turn: { ...turn, status: 'completed', version: 99 } })
    check(store.getState().snapshot?.turn?.id === 't2' && store.getState().snapshot?.pending?.id === 'new-question', 'Late stale ACK overwrote the newer turn')
    check(store.getState().submission?.clientMessageId === 'request3' && store.getState().optimistic?.id === 'request3', 'Stale ACK cleared the newer submission')
  })
  test('A stale ACK without a loaded snapshot does not clear another request', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'submission', submission: { clientMessageId: 'request2', conversationId: 'c1', content: 'New' } })
    store.dispatch({ type: 'optimistic', message: makeOptimistic('c1', 'request2', 'New') })
    store.dispatch({ type: 'ack', turn })
    check(store.getState().submission?.clientMessageId === 'request2' && store.getState().optimistic?.id === 'request2', 'Stale ACK cleared the newer request')
  })
  test('Failed feedback rolls back only feedback without changing message version or content', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'snapshot', snapshot: { ...snapshot([{ ...message('a-source', 'assistant', 2, 'Answer'), version: 7 }]), turn: null } })
    const projected = projectConversation(store.getState())[0]
    check(projected.source?.id === 'a-source' && projected.actionable, 'Rating did not target the real assistant ID')
    store.dispatch({ type: 'feedback', id: projected.source!.id, feedback: 1 })
    store.dispatch({ type: 'feedback', id: projected.source!.id, feedback: 0 })
    check(store.getState().snapshot?.items[0].version === 7 && store.getState().snapshot?.items[0].content === 'Answer', 'Feedback rollback changed the version')
    store.dispatch({ type: 'event', event: { cursor: 11, conversationId: 'c1', type: 'message.upsert', message: { ...message('a-source', 'assistant', 2, 'Updated answer'), version: 8 } } })
    check(store.getState().snapshot?.items[0].content === 'Updated answer', 'Feedback blocked a valid upsert')
  })
  test('Request errors do not masquerade as connection failures', () => {
    const store = new ConversationStore()
    store.dispatch({ type: 'status', connection: 'connected' })
    store.dispatch({ type: 'requestError', error: new ApiError(409, { code: 'conflict', message: 'conflict' }) })
    check(store.getState().connection === 'connected' && store.getState().error === null && store.getState().requestError !== null, 'API error polluted connection state')
  })
  test('Legacy readable questions require a valid version and turn ID for the new response API', () => {
    check(!isVersionedQuestion({ id: 'q', question: 'Legacy question' }), 'Missing version allowed a response')
    check(!isVersionedQuestion({ id: 'q', question: 'Question', version: 0, turnId: 't1' }) && !isVersionedQuestion({ id: 'q', question: 'Question', version: 1 }), 'Invalid version or turn allowed a response')
    check(isVersionedQuestion({ id: 'q', question: 'Question', version: 3, turnId: 't1' }), 'Valid question was rejected')
  })
  test('Store identity isolates account, space and conversation and derives space from groupId', () => {
    check(getConversationStore('a:space', 'c1') === getConversationStore('a:space', 'c1'), 'Unstable store for the same conversation')
    check(getConversationStore('a:space', 'c1') !== getConversationStore('a:space', 'c2') && getConversationStore('a:space', null) !== getConversationStore('a:other', null), 'Store leaked across conversation or space')
    check(conversationSpaceKey() === 'me' && conversationSpaceKey('') === 'me' && conversationSpaceKey('g1') === 'g1', 'Invalid URL space mapping')
  })
  return count
}

export async function runConversationConnectionTests(): Promise<number> {
  const contractCount = await runConversationApiTests()
  const previousFetch = globalThis.fetch
  const previousSetTimeout = globalThis.setTimeout
  const previousClearTimeout = globalThis.clearTimeout
  const previousSnapshot = api.conversationSnapshot
  const previousSubmit = api.submitConversationTurn
  const previousCancel = api.cancelTurn
  let snapshots = 0
  let posts = 0
  let cancels = 0
  const timers = new Map<number, () => void>()
  const delays: number[] = []
  let timerId = 0
  const sources: FakeStream[] = []
  class FakeStream {
    closed = false
    controller!: ReadableStreamDefaultController<Uint8Array>
    body = new ReadableStream<Uint8Array>({ start: (controller) => { this.controller = controller } })
    constructor(readonly url: string, readonly init: RequestInit) {
      sources.push(this)
      init.signal?.addEventListener('abort', () => this.eof(), { once: true })
    }
    eof() { if (!this.closed) { this.closed = true; this.controller.close() } }
    frame(event: unknown, id: number) { this.controller.enqueue(new TextEncoder().encode(`id: ${id}\ndata: ${JSON.stringify(event)}\n\n`)) }
  }
  globalThis.fetch = async (input, init = {}) => new Response(new FakeStream(String(input), init).body, { headers: { 'Content-Type': 'text/event-stream' } })
  globalThis.setTimeout = ((callback: () => void, delay: number) => {
    const id = ++timerId; timers.set(id, callback); delays.push(delay); return id
  }) as unknown as typeof setTimeout
  globalThis.clearTimeout = ((id: number) => { timers.delete(id) }) as unknown as typeof clearTimeout
  api.conversationSnapshot = async () => { snapshots++; return snapshot() }
  api.submitConversationTurn = async () => { posts++; throw new Error('Subscription must not resubmit a request') }
  api.cancelTurn = async () => { cancels++; return { turn } }
  const flush = async () => { for (let count = 0; count < 12; count++) await Promise.resolve() }
  const reconnect = async () => {
    const timer = [...timers][0]
    check(timer, 'Reconnect was not scheduled')
    const [id, callback] = timer
    timers.delete(id); callback(); await flush()
  }
  const fail = async () => { sources.at(-1)!.eof(); await flush() }
  try {
    const store = new ConversationStore()
    const close = store.connect('c1')
    await flush()
    check(snapshots === 1 && sources.length === 1 && sources[0].url.endsWith('/events?after=10'), 'Initial connection did not fetch snapshot before events')
    check(store.getState().connection === 'connected' && sources[0].init.credentials === 'include' && !sources[0].init.method, 'Invalid event connection or GET contract')
    for (let attempt = 0; attempt < 4; attempt++) {
      await fail()
      check(store.getState().connection === 'reconnecting', 'Reconnecting state was not reported')
      await reconnect()
    }
    await fail()
    check(store.getState().connection === 'disconnected' && !timers.size, 'Immediate EOF kept retrying beyond the budget')
    check(delays.join(',') === '500,1500,4000,8000', 'Invalid bounded backoff')
    check(posts === 0 && cancels === 0, 'Reconnect repeated POST or cancelled execution')
    store.reconnect(); await flush()
    check(sources.length === 6 && snapshots === 6, 'Manual reconnect did not reset the budget and resync')
    sources.at(-1)!.frame({ cursor: 12, conversationId: 'c1', type: 'message.delta', messageId: 'missing', text: 'Gap' }, 12)
    await flush(); await reconnect()
    check(snapshots === 7 && store.getState().snapshot?.cursor === 10, 'Cursor gap did not trigger a new snapshot')
    sources.at(-1)!.frame({ cursor: 11, conversationId: 'c1', type: 'context.upsert', context: snapshot().context }, 11)
    await flush()
    check(store.getState().snapshot?.cursor === 11, 'Valid progress was not consumed')
    await fail()
    check(delays.at(-1) === 500, 'Valid recovery did not restore the retry budget for a new failure')
    await reconnect()
    for (let attempt = 0; attempt < 4; attempt++) {
      sources.at(-1)!.frame({ cursor: 11, conversationId: 'c1', type: 'context.upsert', context: snapshot().context }, 11)
      await flush(); await fail()
      if (attempt < 3) await reconnect()
    }
    check(store.getState().connection === 'disconnected' && !timers.size, 'Repeated replay incorrectly reset the budget indefinitely')
    store.reconnect(); await flush()
    await fail(); await reconnect()
    await fail(); await reconnect()
    sources.at(-1)!.controller.enqueue(new TextEncoder().encode(': keep-alive\n\n'))
    await flush(); await fail()
    check(delays.at(-1) === 500, 'Heartbeat on an idle connection did not restore the retry budget')
    await reconnect()
    const content = '\u4e2d\u6587\u5206\u7247\ud842\udfb7'
    const frame = new TextEncoder().encode(`id: 12\ndata: ${JSON.stringify({ cursor: 12, conversationId: 'c1', type: 'message.upsert', message: message('utf8', 'assistant', 2, content) })}\n\n`)
    for (const byte of frame) sources.at(-1)!.controller.enqueue(new Uint8Array([byte]))
    for (let count = 0; count < frame.length + 4; count++) await Promise.resolve()
    check(store.getState().snapshot?.items.find((row) => row.id === 'utf8')?.content === content, 'Content corrupted across UTF-8 chunks')
    close(); await flush()
    check(sources.at(-1)?.closed && !timers.size && cancels === 0 && posts === 0, 'Unsubscribe cancelled execution or repeated GET')
    let resolveSnapshot!: (value: ConversationSnapshot) => void
    api.conversationSnapshot = () => new Promise((resolve) => { resolveSnapshot = resolve })
    const countBefore = sources.length
    const late = new ConversationStore()
    const stopLate = late.connect('c1')
    stopLate(); resolveSnapshot(snapshot()); await flush()
    check(sources.length === countBefore && late.getState().snapshot === null, 'Late snapshot reconnected after unmount')
    api.conversationSnapshot = async () => { throw new ApiError(404, { code: 'not_found', message: 'missing' }) }
    const missing = new ConversationStore()
    const stopMissing = missing.connect('missing')
    await flush()
    check(missing.getState().connection === 'disconnected' && !timers.size, '404 still triggered automatic reconnect')
    stopMissing()
    api.conversationSnapshot = async () => snapshot()
    globalThis.fetch = async () => new Response('{"error":{"code":"forbidden","message":"forbidden"}}', { status: 403 })
    const forbidden = new ConversationStore()
    const stopForbidden = forbidden.connect('c1')
    await flush()
    check(forbidden.getState().connection === 'disconnected' && forbidden.getState().error instanceof ApiError && !timers.size, 'SSE 403 was retried or incorrectly reported as connected')
    stopForbidden()

    globalThis.fetch = async (input, init = {}) => new Response(new FakeStream(String(input), init).body, { headers: { 'Content-Type': 'text/event-stream' } })
    api.conversationSnapshot = async () => { snapshots++; return { ...snapshot(), turn: { ...turn, status: 'completed' } } }
    const idle = new ConversationStore()
    const stopIdle = idle.connect('c1')
    await flush()
    const initialSnapshots = snapshots
    const endFrame = ': keep-alive\n\nevent: end\ndata: {"cursor":10}\n\n'
    const sendEnd = () => sources.at(-1)!.controller.enqueue(new TextEncoder().encode(endFrame))
    sendEnd()
    await flush()
    check(idle.getState().connection === 'connected' && delays.at(-1) === 4000, 'Clean idle stream did not schedule a quiet follow')
    await reconnect()
    const external = sources.at(-1)!
    check(snapshots === initialSnapshots && external.url.endsWith('/events?after=10'), 'Idle follow did not reuse the last cursor')
    external.frame({ cursor: 11, conversationId: 'c1', type: 'context.upsert', context: snapshot().context }, 11)
    const future = { ...turn, id: 'external', userMessageId: 'external-message', createdAt: '2026-10-31T00:01:00Z' }
    external.frame({ cursor: 12, conversationId: 'c1', type: 'turn.upsert', turn: future }, 12)
    await flush()
    check(idle.getState().snapshot?.turn?.id === 'external' && !external.closed, 'A metadata event before the new turn stopped idle catch-up')
    stopIdle()
    check(!timers.size, 'An unmounted conversation left an idle follow timer')
    return 12 + contractCount
  } finally {
    for (const source of sources) source.eof()
    globalThis.fetch = previousFetch
    globalThis.setTimeout = previousSetTimeout
    globalThis.clearTimeout = previousClearTimeout
    api.conversationSnapshot = previousSnapshot
    api.submitConversationTurn = previousSubmit
    api.cancelTurn = previousCancel
  }
}

async function runConversationApiTests(): Promise<number> {
  const previousFetch = globalThis.fetch
  const requests: { path: string; init: RequestInit }[] = []
  let response: unknown = snapshot()
  let status = 200
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), init })
    return new Response(status === 204 ? null : JSON.stringify(response), {
      status, headers: { 'Content-Type': 'application/json' },
    })
  }
  let count = 0
  const test = async (label: string, run: () => Promise<void>) => {
    try { await run(); count++ } catch (error) { throw new Error(`${label}: ${String(error)}`) }
  }
  try {
    await test('Real API snapshot returns the full wire contract and encodes the conversation ID', async () => {
      const result = await api.conversationSnapshot('c/1')
      const request = requests.at(-1)!
      check(request.path === '/api/workbench/conversations/c%2F1/snapshot' && !request.init.method && request.init.credentials === 'include', 'Invalid snapshot request')
      check(result.cursor === 10 && result.turn?.id === 't1' && Array.isArray(result.tools) && Array.isArray(result.items), 'Snapshot wire shape mismatch')
    })
    await test('Real API submit POST preserves clientMessageId and returns turn and message', async () => {
      response = { turn, message: message('u1', 'user', 1, 'Question') }
      const payload = { clientMessageId: 'stable-client-id', content: 'Question' }
      const result = await api.submitConversationTurn('c/1', payload)
      const request = requests.at(-1)!
      check(request.path === '/api/workbench/conversations/c%2F1/turns' && request.init.method === 'POST', 'Invalid submission route or method')
      check(request.init.body === JSON.stringify(payload) && new Headers(request.init.headers).get('Content-Type') === 'application/json', 'Invalid submission ID or JSON body')
      check(result.turn.id === turn.id && result.message.id === 'u1', 'Submission ACK shape mismatch')
    })
    await test('Real API retries of the same submission preserve clientMessageId', async () => {
      const payload = { clientMessageId: 'retry-id', content: 'Question' }
      await api.submitConversationTurn('c1', payload)
      await api.submitConversationTurn('c1', payload)
      check(requests.at(-1)?.init.body === requests.at(-2)?.init.body && JSON.parse(String(requests.at(-1)?.init.body)).clientMessageId === 'retry-id', 'Retry changed the idempotency ID')
    })
    await test('Real API cancel posts to the turn rather than the conversation or closing SSE', async () => {
      response = { turn: { ...turn, cancelRequestedAt: turn.updatedAt } }
      const result = await api.cancelTurn('turn/1')
      const request = requests.at(-1)!
      check(request.path === '/api/workbench/turns/turn%2F1/cancel' && request.init.method === 'POST' && !request.init.body && result.turn.cancelRequestedAt, 'Cancellation request violated the turn contract')
    })
    await test('Real API interaction sends requestId, expectedVersion and action and returns a resumed turn', async () => {
      response = { turn: { ...turn, status: 'running', version: 8 } }
      const payload = { requestId: 'answer-id', expectedVersion: 7, action: 'answer' as const, content: 'Option' }
      const result = await api.respondInteraction('call/1', payload)
      const request = requests.at(-1)!
      check(request.path === '/api/workbench/interactions/call%2F1/respond' && request.init.method === 'POST' && request.init.body === JSON.stringify(payload), 'Response contract mismatch')
      check(result.turn.status === 'running' && result.turn.version === 8, 'Response did not resume the turn')
    })
    await test('Real API feedback uses the source assistant ID and rating without fabricating a message on 204', async () => {
      status = 204
      const result = await api.rateMessage('source-assistant-id', -1)
      const request = requests.at(-1)!
      check(request.path === '/api/workbench/messages/source-assistant-id/feedback' && request.init.method === 'PUT' && request.init.body === '{"rating":-1}' && result === undefined, 'Invalid feedback request or return value')
      status = 200
    })
    await test('Real API conflicts preserve status and code without treating failure as a successful ACK', async () => {
      status = 409; response = { error: { code: 'conflict', message: 'version_conflict' } }
      let error: unknown
      try { await api.respondInteraction('call1', { requestId: 'answer-id', expectedVersion: 6, action: 'skip' }) } catch (caught) { error = caught }
      check(error instanceof ApiError && error.status === 409 && error.code === 'conflict', 'Real conflict error contract lost')
      const body = JSON.parse(String(requests.at(-1)?.init.body))
      check(body.action === 'skip' && body.expectedVersion === 6 && !('content' in body), 'Skip body fabricated an answer')
    })
    return count
  } finally { globalThis.fetch = previousFetch }
}

it('runs all 38 conversation state and projection contracts', () => {
  expect(runConversationTests()).toBe(38)
})

it('runs all 19 connection and real API contracts', async () => {
  expect(await runConversationConnectionTests()).toBe(19)
})
