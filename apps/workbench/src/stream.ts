import { ApiError } from '@console/lib/api'
import { WORKBENCH_API } from '@console/lib/apiPaths'
import type { ConversationEvent } from '@console/types'

export type ConnectionStatus = 'loading' | 'connected' | 'reconnecting' | 'disconnected'

export class ConversationEventDecoder {
  private line = ''
  private afterCR = false
  private data: string[] = []
  private lastEventId = ''
  private heartbeat = false
  private named = ''
  constructor(
    private readonly conversationId: string,
    private readonly onEvent: (event: ConversationEvent) => void,
    private readonly onHeartbeat: () => void = () => undefined,
    private readonly onEnd: () => void = () => undefined,
  ) {}

  push(chunk: string) {
    for (const character of chunk) {
      if (this.afterCR) {
        this.afterCR = false
        if (character === '\n') continue
      }
      if (character === '\r' || character === '\n') {
        this.consumeLine(this.line)
        this.line = ''
        this.afterCR = character === '\r'
      } else this.line += character
    }
  }

  private consumeLine(line: string) {
    if (!line) {
      // The server's own farewell: nothing more is coming, and the stream is over on purpose. Read
      // as an event it would fail every identity check there is, which is why it is named.
      if (this.named === 'end') {
        this.data = []
        this.heartbeat = false
        this.named = ''
        this.onEnd()
        return
      }
      if (this.data.length) {
        const event = JSON.parse(this.data.join('\n')) as ConversationEvent
        if (!event || !Number.isSafeInteger(event.cursor) || event.cursor < 1 ||
            this.lastEventId !== String(event.cursor) || event.conversationId !== this.conversationId) {
          throw new Error('conversation_event_identity_invalid')
        }
        this.onEvent(event)
      }
      if (this.heartbeat) this.onHeartbeat()
      this.data = []
      this.heartbeat = false
      this.named = ''
      return
    }
    if (line.startsWith(':')) {
      if (line.slice(1).trim() === 'keep-alive') this.heartbeat = true
      return
    }
    const colon = line.indexOf(':')
    const field = colon < 0 ? line : line.slice(0, colon)
    const raw = colon < 0 ? '' : line.slice(colon + 1)
    const value = raw.startsWith(' ') ? raw.slice(1) : raw
    if (field === 'event') this.named = value
    else if (field === 'data') this.data.push(value)
    else if (field === 'id' && !value.includes('\0')) this.lastEventId = value
  }
}

export function subscribeConversation(
  conversationId: string,
  after: number,
  onEvent: (event: ConversationEvent) => void,
  onOpen: () => void,
  onError: (error: Error) => void,
  onHeartbeat: () => void = () => undefined,
  onEnd: () => void = () => undefined,
): () => void {
  const controller = new AbortController()
  let closed = false
  const read = async () => {
    let reader: ReadableStreamDefaultReader<Uint8Array> | undefined
    try {
      const response = await fetch(
        `${WORKBENCH_API}/conversations/${encodeURIComponent(conversationId)}/events?after=${after}`,
        { credentials: 'include', headers: { Accept: 'text/event-stream' }, signal: controller.signal },
      )
      if (closed) return
      if (!response.ok) {
        const payload = await response.json().catch(() => null) as { error?: { code?: string; message?: string } } | null
        throw new ApiError(response.status, {
          code: payload?.error?.code ?? 'conversation_events_failed',
          message: payload?.error?.message ?? `Conversation events failed with status ${response.status}.`,
        })
      }
      if (!response.body || response.headers.get('Content-Type')?.split(';')[0]?.trim() !== 'text/event-stream') {
        throw new Error('conversation_events_content_type_invalid')
      }
      reader = response.body.getReader()
      const text = new TextDecoder()
      const decoder = new ConversationEventDecoder(conversationId,
        (event) => { if (!closed) onEvent(event) },
        () => { if (!closed) onHeartbeat() },
        () => {
          if (closed) return
          closed = true
          controller.abort()
          onEnd()
        },
      )
      onOpen()
      while (!closed) {
        const chunk = await reader.read()
        if (closed) return
        if (chunk.done) throw new Error('conversation_events_eof')
        decoder.push(text.decode(chunk.value, { stream: true }))
      }
    } catch (error) {
      if (!closed) {
        closed = true
        controller.abort()
        onError(error instanceof Error ? error : new Error('conversation_events_unreadable'))
      }
    } finally { reader?.releaseLock() }
  }
  void read()
  return () => {
    closed = true
    controller.abort()
  }
}
