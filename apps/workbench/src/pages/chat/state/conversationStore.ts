import { useEffect, useMemo, useSyncExternalStore } from 'react'
import { workbenchApi as api, ApiError } from '@console/lib/api'
import type {
  BriefReference, ChatMessage, ConversationSnapshot, ConversationEvent, ConversationTurn, ConversationTool, PendingQuestion,
} from '@console/types'
import { subscribeConversation, type ConnectionStatus } from '../../../stream'
import { spaceKeyOf } from '../../../state/space'

export interface PendingSubmission {
  clientMessageId: string
  content: string
  conversationId: string | null
  briefs?: BriefReference[]
}

export interface PendingInteraction {
  callId: string
  turnId: string
  version: number
  action: 'answer' | 'skip'
  content?: string
  requestId: string
}

export interface ConversationState {
  snapshot: ConversationSnapshot | null
  optimistic: ChatMessage | null
  userMessageKeys?: Readonly<Record<string, string>>
  connection: ConnectionStatus
  error: Error | null
  requestError: Error | null
  busy: boolean
  submission: PendingSubmission | null
  interaction: PendingInteraction | null
}

type Action =
  | { type: 'snapshot'; snapshot: ConversationSnapshot }
  | { type: 'event'; event: ConversationEvent }
  | { type: 'ack'; turn: ConversationTurn; message?: ChatMessage }
  | { type: 'optimistic'; message: ChatMessage | null }
  | { type: 'interaction'; interaction: PendingInteraction | null }
  | { type: 'status'; connection: ConnectionStatus; error?: Error | null }
  | { type: 'requestError'; error: Error | null }
  | { type: 'busy'; busy: boolean }
  | { type: 'submission'; submission: PendingSubmission | null }
  | { type: 'feedback'; id: string; feedback: number }

const initialState: ConversationState = {
  snapshot: null, optimistic: null, connection: 'loading', error: null, requestError: null, busy: false, submission: null, interaction: null,
}

function upsert<T extends { id: string; version: number }>(items: T[], item: T): T[] {
  const previous = items.find((one) => one.id === item.id)
  if (previous && previous.version > item.version) return items
  return previous ? items.map((one) => one.id === item.id ? item : one) : [...items, item]
}

export function isVersionedQuestion(question: PendingQuestion): question is PendingQuestion & { version: number; turnId: string } {
  return typeof question.version === 'number' && Number.isSafeInteger(question.version) && question.version > 0 &&
    typeof question.turnId === 'string' && Boolean(question.turnId)
}

export function interactionMatchesQuestion(request: PendingInteraction, question: PendingQuestion): boolean {
  return isVersionedQuestion(question) && request.callId === question.id &&
    request.version === question.version && request.turnId === question.turnId
}

export type AnswerBlock = 'outdated' | 'cancelling' | 'offline' | 'busy'

// Why the parked question cannot take an answer right now. Render and submit read the same
// rule, so a control that looks usable is a control that will be sent.
export function answerBlock({ question, turn, connection, busy = false, stopping = false }: {
  question: PendingQuestion | null
  turn: ConversationTurn | null | undefined
  connection: ConnectionStatus
  busy?: boolean
  stopping?: boolean
}): AnswerBlock | null {
  if (!question) return null
  if (!isVersionedQuestion(question) || turn?.id !== question.turnId || turn.status !== 'waiting') return 'outdated'
  if (stopping || turn.cancelRequestedAt) return 'cancelling'
  // A stream that has not opened yet is not a stream that failed. What is on screen came from the
  // snapshot, which is the state as of its cursor; an answer written from it is checked against that
  // version by the server, and a stale one is refused rather than applied. Waiting for a connection
  // nobody needs would put a question behind a stream that is only there to report changes.
  if (connection === 'reconnecting' || connection === 'disconnected') return 'offline'
  return busy ? 'busy' : null
}

export const conversationSpaceKey = spaceKeyOf

function latestTurn(previous: ConversationTurn | null, incoming: ConversationTurn, items: ChatMessage[]): ConversationTurn {
  if (!previous) return incoming
  if (previous.id === incoming.id) return incoming.version > previous.version ? incoming : previous
  const previousSeq = items.find((message) => message.id === previous.userMessageId)?.seq
  const incomingSeq = items.find((message) => message.id === incoming.userMessageId)?.seq
  if (previousSeq !== undefined && incomingSeq !== undefined && previousSeq !== incomingSeq) {
    return incomingSeq > previousSeq ? incoming : previous
  }
  return incoming.createdAt > previous.createdAt ? incoming : previous
}

function questionOf(tool: ConversationTool): PendingQuestion | null {
  if (tool.status !== 'awaiting_input' || !tool.turnId) return null
  try {
    const identity = { id: tool.id, version: tool.version, turnId: tool.turnId }
    if (tool.name === 'ask_user') {
      const input = JSON.parse(tool.arguments) as Omit<PendingQuestion, 'id' | 'version' | 'turnId'>
      return typeof input.question === 'string' ? { ...input, ...identity } : null
    }
    const result = JSON.parse(tool.result ?? 'null') as { kind?: unknown; connectionName?: unknown } | null
    return result?.kind === 'oauth' && typeof result.connectionName === 'string'
      ? { ...identity, kind: 'oauth', question: '', connectionName: result.connectionName } : null
  } catch { return null }
}

function reconcile(state: ConversationState, snapshot: ConversationSnapshot, incomingTurn = snapshot.turn): ConversationState {
  const optimistic = state.optimistic
  const serverMessageId = optimistic && incomingTurn?.clientMessageId === optimistic.id ? incomingTurn.userMessageId : undefined
  const userMessageKeys = serverMessageId && optimistic && serverMessageId !== optimistic.id &&
    state.userMessageKeys?.[serverMessageId] !== optimistic.id
    ? { ...state.userMessageKeys, [serverMessageId]: optimistic.id }
    : state.userMessageKeys
  const confirmed = optimistic && snapshot.items.some((message) =>
    message.id === optimistic.id || userMessageKeys?.[message.id] === optimistic.id)
  const confirmedSubmission = snapshot.turn?.clientMessageId === state.submission?.clientMessageId ||
    Boolean(state.submission && snapshot.items.some((message) => message.id === state.submission!.clientMessageId))
  const interactionTool = snapshot.tools.find((tool) => tool.id === state.interaction?.callId)
  const resolvedInteraction = state.interaction && (
    (interactionTool && (interactionTool.status !== 'awaiting_input' || interactionTool.version !== state.interaction.version ||
      interactionTool.turnId !== state.interaction.turnId)) ||
    (snapshot.pending && !interactionMatchesQuestion(state.interaction, snapshot.pending)) ||
    (snapshot.turn && (snapshot.turn.id !== state.interaction.turnId ||
      (snapshot.turn.status !== 'waiting' && snapshot.pending?.id !== state.interaction.callId))))
  return {
    ...state, snapshot, userMessageKeys,
    optimistic: confirmed ? null : state.optimistic,
    submission: confirmedSubmission ? null : state.submission,
    interaction: resolvedInteraction ? null : state.interaction,
  }
}

export function conversationReducer(state: ConversationState, action: Action): ConversationState {
  switch (action.type) {
    case 'status': return { ...state, connection: action.connection, error: action.error ?? null }
    case 'requestError': return { ...state, requestError: action.error }
    case 'busy': return { ...state, busy: action.busy }
    case 'submission': return { ...state, submission: action.submission }
    case 'interaction': return { ...state, interaction: action.interaction }
    case 'optimistic': return { ...state, optimistic: action.message }
    case 'snapshot': {
      if (state.snapshot && (action.snapshot.conversation.id !== state.snapshot.conversation.id || action.snapshot.cursor < state.snapshot.cursor)) return state
      if (state.snapshot?.turn && action.snapshot.turn?.id === state.snapshot.turn.id &&
        action.snapshot.turn.version < state.snapshot.turn.version) return state
      return reconcile(state, action.snapshot)
    }
    case 'feedback':
      return state.snapshot ? { ...state, snapshot: { ...state.snapshot, items: state.snapshot.items.map(
        (message) => message.id === action.id ? { ...message, feedback: action.feedback } : message,
      ) } } : state
    case 'ack': {
      if (state.snapshot && action.turn.conversationId !== state.snapshot.conversation.id) return state
      const confirmed = state.submission?.clientMessageId === action.turn.clientMessageId
      if (!state.snapshot) return { ...state,
        submission: confirmed ? null : state.submission,
      }
      const items = action.message ? upsert(state.snapshot.items, action.message) : state.snapshot.items
      const latest = latestTurn(state.snapshot.turn, action.turn, items)
      return reconcile({ ...state, submission: confirmed ? null : state.submission }, {
        ...state.snapshot, turn: latest,
        items,
        pending: latest.status === 'waiting' ? state.snapshot.pending : null,
      }, action.turn)
    }
    case 'event': {
      const snapshot = state.snapshot
      const event = action.event
      if (!snapshot || event.conversationId !== snapshot.conversation.id || event.cursor <= snapshot.cursor) return state
      if (event.cursor !== snapshot.cursor + 1) throw new Error('conversation_event_gap')
      let next = { ...snapshot, cursor: event.cursor }
      switch (event.type) {
        case 'message.upsert': next.items = upsert(snapshot.items, event.message); break
        case 'message.delta': {
          if (!snapshot.items.some((message) => message.id === event.messageId)) {
            throw new Error('conversation_delta_prefix_missing')
          }
          next.items = snapshot.items.map((message) => message.id === event.messageId
            ? { ...message, content: message.content + event.text } : message)
          break
        }
        case 'tool.upsert': {
          next.tools = upsert(snapshot.tools, event.tool)
          const question = questionOf(next.tools.find((tool) => tool.id === event.tool.id)!)
          if (question && question.turnId === next.turn?.id && turnIsActive(next.turn)) next.pending = question
          else if (snapshot.pending?.id === event.tool.id) next.pending = null
          break
        }
        case 'turn.upsert': {
          next.turn = latestTurn(snapshot.turn, event.turn, snapshot.items)
          next.pending = next.turn.status === 'waiting'
            ? snapshot.tools.map(questionOf).find((question) => question && question.turnId === next.turn?.id) ??
              (snapshot.pending?.turnId === next.turn.id ? snapshot.pending : null)
            : null
          break
        }
        case 'conversation.upsert':
          if (event.conversation.id === snapshot.conversation.id && event.conversation.version >= snapshot.conversation.version) next.conversation = event.conversation
          break
        case 'context.upsert': next.context = event.context; break
        default: throw new Error('conversation_event_type_unsupported')
      }
      return reconcile(state, next, event.type === 'turn.upsert' ? event.turn : next.turn)
    }
  }
}

export function makeOptimistic(conversationId: string, clientMessageId: string, content: string, briefs?: BriefReference[]): ChatMessage {
  return {
    id: clientMessageId, conversationId, role: 'user', content, briefs, seq: Number.MAX_SAFE_INTEGER,
    status: 'complete', provider: '', modelId: '', reasoningEffort: '', contextWindow: 0,
    usage: { promptTokens: 0, completionTokens: 0, cachedTokens: 0, cacheWriteTokens: 0 },
    feedback: 0, version: 0, createdAt: new Date().toISOString(),
  }
}

export class ConversationStore {
  private state = initialState
  private readonly storageKey?: string
  constructor(key?: string) {
    this.storageKey = key ? `facetivo.chat.requests:${key}` : undefined
    if (!this.storageKey || typeof sessionStorage === 'undefined') return
    try {
      const saved = JSON.parse(sessionStorage.getItem(this.storageKey) ?? 'null') as Partial<ConversationState> | null
      if (saved?.submission && typeof saved.submission.clientMessageId === 'string' && typeof saved.submission.content === 'string') {
        this.state = { ...this.state, submission: saved.submission, optimistic: saved.optimistic ?? null }
      }
      if (saved?.interaction && typeof saved.interaction.requestId === 'string' && typeof saved.interaction.callId === 'string' &&
          typeof saved.interaction.turnId === 'string' && saved.interaction.turnId &&
          ['answer', 'skip'].includes(saved.interaction.action) &&
          (saved.interaction.action === 'skip' ? saved.interaction.content === undefined : typeof saved.interaction.content === 'string') &&
          Number.isSafeInteger(saved.interaction.version) && saved.interaction.version > 0) {
        this.state = { ...this.state, interaction: saved.interaction }
      }
    } catch {}
  }
  private listeners = new Set<() => void>()
  private stopConnection: (() => void) | null = null
  private restart: ((quiet?: boolean) => void) | null = null
  readonly getState = () => this.state
  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => { this.listeners.delete(listener) }
  }
  readonly dispatch = (action: Action) => {
    this.state = conversationReducer(this.state, action)
    if (this.storageKey && typeof sessionStorage !== 'undefined') {
      try {
        if (this.state.submission || this.state.interaction) sessionStorage.setItem(this.storageKey, JSON.stringify({
          submission: this.state.submission, optimistic: this.state.optimistic, interaction: this.state.interaction,
        }))
        else sessionStorage.removeItem(this.storageKey)
      } catch {}
    }
    for (const listener of this.listeners) listener()
  }
  readonly acquire = () => {
    if (this.state.busy) return false
    this.dispatch({ type: 'busy', busy: true })
    return true
  }
  readonly release = () => this.dispatch({ type: 'busy', busy: false })
  readonly reconnect = () => this.restart?.()
  // A send just created a turn on a connection that is already up. Reading it is not a reconnect:
  // marking the page `reconnecting` here would put a banner over the first message every time.
  readonly follow = () => this.restart?.(true)

  connect(conversationId: string): () => void {
    this.stopConnection?.()
    let stopped = false
    let epoch = 0
    let failures = 0
    let idleFollow: { resnapshot: boolean } | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    let closeEvents: (() => void) | undefined
    const delays = [500, 1500, 4000, 8000]
    const disconnect = () => {
      closeEvents?.()
      closeEvents = undefined
      clearTimeout(timer)
      idleFollow = undefined
    }
    const connected = () => {
      if (this.state.connection !== 'connected') this.dispatch({ type: 'status', connection: 'connected' })
    }
    const checkNextTurn = (resnapshot: boolean) => {
      idleFollow = { resnapshot }
      if (typeof document === 'undefined' || !document.hidden) {
        timer = setTimeout(() => { void start(resnapshot) }, 4000)
      }
    }
    const followWhenVisible = () => {
      if (!idleFollow) return
      clearTimeout(timer)
      if (!document.hidden) void start(idleFollow.resnapshot)
    }
    const retry = (error: Error, resnapshot: boolean) => {
      disconnect()
      if (stopped) return
      if ((error instanceof ApiError && [401, 403, 404].includes(error.status)) || failures >= delays.length) {
        this.dispatch({ type: 'status', connection: 'disconnected', error })
        return
      }
      this.dispatch({ type: 'status', connection: 'reconnecting', error })
      timer = setTimeout(() => { void start(resnapshot) }, delays[failures++])
    }
    const start = async (resnapshot: boolean) => {
      disconnect()
      const current = ++epoch
      try {
        if (resnapshot || !this.state.snapshot) {
          const snapshot = await api.conversationSnapshot(conversationId)
          if (stopped || current !== epoch) return
          this.dispatch({ type: 'snapshot', snapshot })
        }
        if (stopped || current !== epoch) return
        // Triggers and other tabs can add turns. Read this conversation from its last cursor.
        closeEvents = subscribeConversation(conversationId, this.state.snapshot!.cursor,
          (event) => {
            if (stopped || current !== epoch) return
            try {
              const previousCursor = this.state.snapshot?.cursor
              this.dispatch({ type: 'event', event })
              if (this.state.snapshot?.cursor !== previousCursor) failures = 0
            } catch (error) {
              ++epoch
              retry(error instanceof Error ? error : new Error('conversation_sync_failed'), true)
            }
          },
          () => {
            if (stopped || current !== epoch) return
            connected()
          },
          (error) => {
            if (stopped || current !== epoch) return
            retry(error, true)
          },
          () => { if (!stopped && current === epoch) failures = 0 },
          () => {
            if (stopped || current !== epoch) return
            disconnect()
            connected()
            const status = this.state.snapshot?.turn?.status
            const resnapshot = status === 'queued' || status === 'running'
            if (!resnapshot) failures = 0
            checkNextTurn(resnapshot)
          },
        )
      } catch (error) {
        if (!stopped && current === epoch) retry(error instanceof Error ? error : new Error('conversation_load_failed'), true)
      }
    }
    this.restart = (quiet = false) => {
      failures = 0
      ++epoch
      if (quiet) {
        this.dispatch({ type: 'status', connection: 'connected' })
      } else {
        this.dispatch({ type: 'status', connection: this.state.snapshot ? 'reconnecting' : 'loading' })
      }
      void start(true)
    }
    // The first connect is not a reconnect. A store that already carries a snapshot — the send
    // that just opened this conversation acknowledged it — is connected, not recovering from a
    // dropped stream; saying otherwise puts a "Reconnecting" banner over the first message.
    this.dispatch({ type: 'status', connection: this.state.snapshot ? 'connected' : 'loading' })
    void start(true)
    if (typeof document !== 'undefined') document.addEventListener('visibilitychange', followWhenVisible)
    const stop = () => {
      stopped = true
      ++epoch
      disconnect()
      if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', followWhenVisible)
      this.restart = null
    }
    this.stopConnection = stop
    return stop
  }
}

const stores = new Map<string, ConversationStore>()
export function getConversationStore(scope: string, conversationId: string | null): ConversationStore {
  const key = `${scope}:${conversationId ?? 'new'}`
  let store = stores.get(key)
  if (!store) { store = new ConversationStore(key); stores.set(key, store) }
  return store
}

export function useConversationStore(scope: string, conversationId: string | null) {
  const store = useMemo(() => getConversationStore(scope, conversationId), [scope, conversationId])
  const state = useSyncExternalStore(store.subscribe, store.getState, store.getState)
  useEffect(() => conversationId ? store.connect(conversationId) : undefined, [store, conversationId])
  return { store, state }
}

export const turnIsActive = (turn: ConversationTurn | null | undefined) =>
  Boolean(turn && ['queued', 'running', 'waiting'].includes(turn.status))
