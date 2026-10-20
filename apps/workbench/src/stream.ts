import type { ChatMessage } from '@console/types'

export type StreamEvent =
  | { event: 'delta'; text: string }
  | { event: 'done'; message: ChatMessage }
  | { event: 'error'; message: string }

// One SSE frame is a pair of lines; the server never sends data without an event.
export async function streamReply(
  conversationId: string,
  content: string,
  onEvent: (event: StreamEvent) => void,
): Promise<void> {
  const response = await fetch(`/api/conversations/${conversationId}/messages`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ content }),
    credentials: 'include',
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

      const name = /^event: (.+)$/m.exec(frame)?.[1]
      const data = /^data: (.+)$/m.exec(frame)?.[1]
      if (!name || !data) continue

      const payload = JSON.parse(data)
      if (name === 'delta') onEvent({ event: 'delta', text: payload.text })
      else if (name === 'done') onEvent({ event: 'done', message: payload })
      else if (name === 'error') onEvent({ event: 'error', message: payload.message })
    }
  }
}
