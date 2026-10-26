import type { ChatMessage } from '@console/types'

export type StreamEvent =
  | { event: 'delta'; text: string }
  // The model's working-out, on a channel of its own: not part of the answer.
  | { event: 'reasoning'; text: string }
  // The turn is about to spend a model call of its own replacing the older half of the
  // conversation with a summary of it, before the step that needs the room.
  | { event: 'compacting' }
  // The attempt is over. `message` is the summary row, or null if one could not be written —
  // what the reader sees while it runs has to stop either way.
  | { event: 'compacted'; message: ChatMessage | null }
  | { event: 'done'; message: ChatMessage }
  // The turn is parked on a question, not finished: the next message is the answer.
  | { event: 'awaiting'; message: ChatMessage | null }
  | { event: 'error'; message: string; code: string }
  // Nothing was said, but the connection is alive: the server writes a comment line every so
  // often so a silent turn (a model thinking, a slow query) can be told apart from a dead one.
  | { event: 'tick' }
  // A new model call inside the same turn. Each step has its own working-out, and a client that
  // is not told where one ends glues two thoughts into one block.
  | { event: 'step'; index: number }
  // The thread has been named by the title model, while the answer is still arriving. It is said
  // here rather than read back with the list, because a list that renames itself at the end of a
  // turn is a list that says "New conversation" for as long as the answer takes.
  | { event: 'title'; title: string }

// One SSE frame is a pair of lines; the server never sends data without an event.
//
// `signal` is how the reader stops a reply. Aborting closes the request body, which is
// also how the server learns to keep what it already wrote — there is no separate
// cancel call, and no terminal event will arrive after an abort.
async function post(
  path: string,
  body: unknown,
  onEvent: (event: StreamEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  const response = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    credentials: 'include',
    signal,
  })
  if (!response.body) throw new Error('This browser cannot read a stream.')

  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''

  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    buffer += decoder.decode(value, { stream: true })

    let boundary = buffer.indexOf('\n\n')
    while (boundary >= 0) {
      const frame = buffer.slice(0, boundary)
      buffer = buffer.slice(boundary + 2)
      boundary = buffer.indexOf('\n\n')

      // A comment line is a heartbeat, not an event: it carries nothing and says everything
      // about whether the pipe is still there.
      if (frame.startsWith(':')) {
        onEvent({ event: 'tick' })
        continue
      }
      // One frame is one JSON object and its `type` says what it is. There is no second vocabulary
      // on the wire: the same field a transcript carries names the change here.
      const data = /^data: (.+)$/m.exec(frame)?.[1]
      if (!data) continue

      const payload = JSON.parse(data)
      if (payload.type === 'delta') onEvent({ event: 'delta', text: payload.text })
      else if (payload.type === 'reasoning') onEvent({ event: 'reasoning', text: payload.text })
      else if (payload.type === 'title') onEvent({ event: 'title', title: payload.title })
      else if (payload.type === 'compacting') onEvent({ event: 'compacting' })
      else if (payload.type === 'compacted')
        onEvent({ event: 'compacted', message: payload.message ?? null })
      else if (payload.type === 'done') onEvent({ event: 'done', message: payload.message })
      else if (payload.type === 'awaiting') onEvent({ event: 'awaiting', message: payload.message })
      else if (payload.type === 'step') onEvent({ event: 'step', index: payload.index ?? 0 })
      else if (payload.type === 'error')
        onEvent({ event: 'error', message: payload.message, code: payload.code ?? 'internal' })
    }
  }
}

export function streamReply(
  conversationId: string,
  content: string,
  onEvent: (event: StreamEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  return post(`/api/conversations/${conversationId}/messages`, { content }, onEvent, signal)
}

// Skipping is an answer with nothing in it: the parked turn resumes either way, so the
// two calls differ only in what they hand the waiting tool.
export function skipQuestion(
  conversationId: string,
  onEvent: (event: StreamEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  return post(`/api/conversations/${conversationId}/skip`, {}, onEvent, signal)
}
