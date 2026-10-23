# Chat stream protocol v1

The contract for one workbench turn: the browser posts a message, the server streams
the reply back. Server side lives in `server/internal/api/conversation_handlers.go`
(`streamTurn`, which both entry points share); client side in
`apps/workbench/src/stream.ts`.

## 1. Principles

1. **The server is the only writer.** The browser stores no messages; it renders
   events, and replaces its own concatenation with the stored message when `done`
   arrives.
2. **One terminal event per request.** Either `done` or `error` — never both, and
   never anything after it.
3. **What the wire showed, the database holds.** Any text already sent to the browser
   must be readable from `GET /api/conversations/{id}/messages` after the connection
   drops, or a page refresh is silent data loss.
4. **The event name is the semantics.** No `type` field inside `data`; two
   definitions of the same thing drift.

## 2. Transport

```
POST /api/conversations/{conversationId}/messages
Content-Type: application/json
Accept: text/event-stream

{"content": "hello", "clientMessageId": "9f1c…"}
```

Response:

```
HTTP/1.1 200 OK
Content-Type: text/event-stream
Cache-Control: no-cache
Connection: keep-alive
X-Accel-Buffering: no
```

- POST + SSE rather than `EventSource`: `EventSource` cannot send a body, and cannot
  set `Accept-Language`. The browser uses `fetch` + `response.body.getReader()`.
- `X-Accel-Buffering: no` disables nginx's response buffering; without it deltas are
  collected into one delivery.
- Once the headers are out, **every failure must be an `error` event**. HTTP status
  codes are only for a stream that never started (§9).
- The response is not compressed. The missing `Content-Encoding` is deliberate:
  compression buffers would swallow the framing.

## 3. Framing

A subset of W3C SSE:

```
event: <name>\n
data: <single-line JSON>\n
\n
```

- `data` is always **one line** of JSON. Multi-line `data:` joining is not used and
  clients need not implement it.
- `id:` is not sent, but clients must tolerate it (ignore unknown fields).
- A comment frame `: keep-alive` is the heartbeat and **is not an event**; clients must skip
  every line starting with `:`. The server writes one every 15 seconds while a turn is open,
  because a reverse proxy idles a connection out around 60 seconds and a model that is
  thinking says nothing for longer than that.

## 4. Events

Sent today:

| event | data | count | meaning |
| --- | --- | --- | --- |
| `delta` | `{text}` | 0..n | Text increment. `text` is non-empty; the client appends it |
| `reasoning` | `{text}` | 0..n | The working-out a thinking model keeps on its own channel. Not part of the answer: a client that does not know this event must not append it to `delta` |
| `step` | `{index}` | 0..n | A new model call inside the same turn. Each step has its own working-out, stored on its own row; a client that is not told where one ends renders two thoughts as one block. Sent before the step's first event |
| `compacting` | `{}` | 0..n | A compaction is about to spend a model call replacing the older part of the conversation. Sent before that call, not after: it is the only warning the reader gets that the pause has a reason |
| `compacted` | `{…message}` or `null` | 0..n | The summary row, written; `null` if the attempt was abandoned. Same shape as an item from `GET /messages`, with `replacesThrough` and a `user` role. A client draws the seam from this row instead of refetching |
| `awaiting` | `{…message}` or `null` | 0..1 | **Not a failure and not an ending**: the run is parked on a question, and the next message resumes it. Terminal for this request, not for the turn |
| `done` | `{…message}` | 1 | Terminal. `message` is the stored assistant row (same shape as an item from `GET /messages`) |
| `error` | `{code, message, retryable}` | 1 | Terminal. `message` is for humans, `code` is from §8 |

A request ends with exactly one of `done`, `error`, `awaiting`.

`compacting` and `compacted` are not part of the answer and not its boundaries: they can arrive
before the first `delta` — that is the common case, since the check runs before every step — or
between two of them, when a mid-turn compaction makes room for a later step. A client that
ignores both loses nothing but the explanation for the wait; the summary still reaches it with
the next read.

`reasoning` frames arrive before and between `delta` ones, and follow the same rule the text
does: buffered on the same cadence, written to `message_chunks` with `kind = 'reasoning'`, and
only then sent. A reader who is watching sees the model think; a reader who arrives later reads
it back from `done.message.reasoning`. A run killed mid-thought now keeps both halves — the
sweeper reassembles them by kind.

Designed, not sent yet — a client must not depend on these today:

| event | data | count | meaning |
| --- | --- | --- | --- |
| `message.start` | `{messageId, conversationId, role, modelId, …}` | 1 | First frame, carrying the reply's final id. Today the id first appears in `done` |
| `usage` | `{promptTokens, completionTokens, totalTokens}` | 0..1 | The turn's tokens. Today they are stored on the reply row instead, and read back with it |

`reasoning` used to be on this list. It is sent now, as its own event name — never as a
variant of `delta`, because it is not what the model said.

## 5. Ordering and invariants

```
(compacting? compacted?)*
delta* (reasoning* delta* | compacting* compacted*)*
  └─ done | error | awaiting
```

- The terminal — `done`, `error`, or `awaiting` — is the last frame, exactly once.
- The concatenation of `delta.text` equals `done.message.content`, **unless** the
  reply was interrupted (§7); then `done.message.status` is `partial`.
- An empty reply is still a success: zero `delta`, one `done`, `message.content` is
  the empty string.
- `compacting` and `compacted` always come in that order, and nothing is asked of the model
  between them: the pair is the cost of the summary. `compacted` carries `null` when the
  summary could not be written — the attempt is over either way, and a client that only clears
  its own "working" state on a row would leave the label up for the rest of the turn.
- Until `message.start` exists, the client has no id for a reply until it ends: that is why
  cancelling is conversation-scoped (§7).

## 6. Persistence

This is the part that is easiest to get wrong and most needs to be pinned down.

`messages.seq` is the **conversation's offset**, like a broker offset: a thread's
turns are numbered 1, 2, 3 and reads are always `ORDER BY seq`. Two rows created
within the same second therefore do not sort by uuid.

| Stage | What the database holds |
| --- | --- |
| Request received, before the upstream call | One transaction: allocate two offsets, insert the user row, insert an assistant placeholder with `status = 'streaming'` and empty content. That id is what `message.start` will carry |
| While streaming | Every 250ms or 2KB, what has been received becomes one `message_chunks(message_id, seq, kind)` row — `kind` is `text` or `reasoning`. A dropped connection loses at most one flush window |
| `done` | Compaction: one UPDATE writes the text and `status = 'complete'`, and the same transaction deletes that message's chunks. `done` carries this row |
| Error after output | Same compaction, but `status = 'partial'` and `error_code` records why; `error` is sent instead of `done` |
| Error before any delta | The placeholder is deleted (chunks cascade), and only `error` is sent |
| The writing process dies | The row stays `streaming` and its chunks stay behind. A sweeper runs every 30 seconds over rows whose last flush is older than 2 minutes: it assembles both kinds into `partial` (`error_code = 'stream_aborted'`), and only deletes the row when neither half arrived |

Readers never see `streaming` rows: `GET /messages` filters them out, so another tab
never shows a reply whose text does not exist yet.

**The database is the authority, and the wire follows it.** A `delta` is emitted only
after the flush that stored it, and carries exactly the text that flush wrote — the
browser can never show a character the database does not already hold. The visible
consequence: `delta` granularity is the flush window (250ms / 2KB), not the provider's
token rate, so one event may carry several upstream tokens. A reader landing on the
transcript between two flushes sees the same prefix the browser has.

**Why compaction can be asynchronous**: on the normal path the text is still in the
writer's memory, so one UPDATE is enough — no need to read the chunks back. The only
case that needs assembling is a writer that is gone, and nobody is waiting on that
result, so the sweeper does it on its own clock.

**Concurrency**: `messages.version` is the optimistic lock. Compaction is
`UPDATE … WHERE id = $1 AND version = $2 AND status = 'streaming'`; losing it means
somebody else finished the turn, and the writer reads that row instead of overwriting
it. The chunk primary key `(message_id, seq)` is the second gate: a second writer
numbering from the same offset collides immediately instead of interleaving its text
into the same reply.

## 7. Interruption and cancellation

There are two different endings, and they are recorded differently.

**The reader stops the reply.** The browser calls

```
POST /api/conversations/{conversationId}/cancel   → 204
```

which sets `messages.cancel_requested_at` on whatever is being written in that
conversation. The writer polls that column every 500ms — including while the model has
not produced a token yet, when no flush would ever look — and cancels its upstream call
when it sees it. A closed socket is *not* the signal: a proxy can keep one alive, and
once reads become polling there is no connection to close at all.

The stream then ends on its own terms: with text already delivered, `done` carries the
row with `status = 'partial'` and `error_code = 'user_cancelled'` — a stop is not a
failure, so it is not an `error` event. With nothing delivered, the placeholder is
dropped and an `error` with code `user_cancelled` is sent, which the client shows as
nothing at all.

**The client vanishes.** The request context is cancelled with the connection, so **the
writes that finish a turn must use a context of their own** (`context.WithoutCancel`
plus a timeout). Otherwise "write down the text that already arrived" is itself the
thing that fails when the client leaves — which is exactly when it matters. The reply
is compacted as `status = 'partial'` with `error_code = 'stream_aborted'`, and no
terminal event is sent, because nobody is left to receive one.

The distinction matters when reading history: `user_cancelled` means a person asked,
`stream_aborted` means the writer disappeared.

- The browser may still abort the fetch as a fallback when the cancel request cannot
  land; that path degrades to `stream_aborted`.
- After either ending the client must refetch `GET /messages`; its local text is not
  proof of what was stored.

**The reader skips a parked question.** A turn suspended on `ask_user` is resumed by the
same frames, from a different URL:

```
POST /api/conversations/{conversationId}/skip   → 200 text/event-stream
```

The body is empty and the response is §5's sequence unchanged: `delta*` then
`done`. Skipping is an answer with nothing in it — the tool result becomes
`{"skipped": true}` and the run continues — so it is not a cancellation and must not be
reported as one. What differs from a message is only what the request carries; the events,
the persistence and the concurrency gates are identical.

## 8. Error codes

`error.code` is a stable enum. Wording may change; codes may not.

| code | meaning | retryable |
| --- | --- | --- |
| `upstream_unavailable` | Cannot reach the upstream (DNS, refused, timeout) | true |
| `upstream_stalled` | The stream was accepted and then went silent: no byte for 120s, connection still open | true |
| `upstream_auth` | Upstream 401/403, credential rejected | false |
| `upstream_rate_limited` | Upstream 429 | true |
| `upstream_rejected` | Any other upstream 4xx/5xx | false |
| `user_cancelled` | A reader pressed stop | — |
| `tool_budget` | The turn used its model calls (1000) with work still to do. Saying "go on" starts a turn with a fresh budget | — |
| `stream_aborted` | The client disconnected, or the writer died | — |
| `internal_error` | Local failure (for example a write) | true |
| `validation_failed` | The request was refused before any upstream call | false |
| `nothing_pending` | `skip` was called with no question parked | false |
| `not_found` | The conversation is gone or not the caller's | false |

A refusal decided by this server keeps its own code: an HTTP-level error travels into the
stream unchanged rather than being relabelled as an upstream failure, because a client that
reads `upstream_unavailable` would retry something that cannot succeed.

`retryable` means "resending *may* work", not "retrying automatically"; the UI decides.

## 9. Failure before the stream starts

These are ordinary HTTP JSON errors (`{"error": {"code", "message", "fields"?}}`), not
SSE:

| Case | Status | code |
| --- | --- | --- |
| Conversation missing or not the caller's | 404 | `not_found` |
| Empty `content` | 422 | `validation_failed` |
| Missing the relevant `ai:conversations:*` capability | 403 | `forbidden` |
| Upstream credential known to be invalid before the call | 422 | `validation_failed` |

The client must check `response.ok` and read the JSON first, then check that
`response.headers.get('content-type')` is `text/event-stream`.

## 10. Idempotency

Not implemented. When it is, `clientMessageId` (a UUID the browser generates) in the request
body is the idempotency key:

- Repeating the same `(conversationId, clientMessageId)` does not append a second user
  message; the first result is replayed instead.
- A unique index on `(conversation_id, client_message_id)` backstops concurrent
  submissions.
- Purpose: resends after a flaky network, double clicks, browser retries.

## 11. Reconnecting

The data plane can already resume: every piece of a reply is in `message_chunks`, and
`(message_id, seq)` is a replayable position —
`GET /conversations/{id}/messages/{messageId}/chunks?after=` returns the tail.

The v1 **client still refetches the whole transcript** rather than resuming a stream
across connections: after a reconnect, reading the database's actual state is easier
to keep consistent than holding half a stream in the browser. Once `id:` sequencing
lands, "attach to the reply that was cut off" becomes an explicit capability.

Note the semantic edge: the sweeper finalises a reply after 2 minutes of silence. A
stream that really stopped that long reconnects to a finalised `partial`, not to a
draft that can still be appended to.

## 12. Reading whether the turn is open

`GET /conversations/{id}/messages` answers with `{ items, pending, context, turn }`.

`turn` is `idle`, `running`, or `parked`, and it is not derivable from `items`: every finished
step leaves a `complete` row of its own, so a turn in its fifth step looks as settled as a turn
that ended — and the step that is still running is exactly the row the transcript leaves out.

Anything drawn per reply needs it. A rating row belongs under the answer, and while the run is
still going the last row is a step, not the answer: a client that guesses from what it can see
puts that row in the middle of a reply. A resumed turn is where the guess fails visibly, because
the step before the answer stays last for the whole time the rest is streaming.

`pending` is the same fact with the question attached: it is what `parked` means.

## 13. Client state machine

```
idle ──send──▶ pending ──message.start──▶ streaming ──done──▶ settled
                (today: pending ──delta──▶ streaming, no start frame)
                  │                          │
                  └──────── error ───────────┴──▶ failed
```

- `pending`: the request is out, no frame yet. Disable the composer, but do **not**
  render an empty reply bubble.
- `streaming`: on `message.start`, insert the placeholder (keyed by `messageId`) and
  append `delta` text to it.
- `settled`: replace the placeholder with `done.message`, then invalidate the
  conversation list.
- `failed`: keep the rendered text (the server may have stored it as `partial`), show
  `error.message`, and refetch the transcript in the background.
- User abort: takes the `failed` branch without the error toast, and refetches too.

## 14. Wire examples

A reply:

```
event: delta
data: {"text":"Hello"}

event: delta
data: {"text":" from the mock endpoint."}

event: done
data: {"id":"4a1e…","conversationId":"99e2…","role":"assistant","seq":2,"content":"Hello from the mock endpoint.","status":"complete","provider":"Mock","modelId":"mock-large","reasoningEffort":"high","contextWindow":131072,"usage":{"promptTokens":1280,"completionTokens":42,"cachedTokens":896,"cacheWriteTokens":0},"feedback":0,"version":2,"createdAt":"2026-10-20T05:20:07Z"}
```

A run that parks on a question — the request is over, the turn is not:

```
event: delta
data: {"text":"Which one?"}

event: awaiting
data: {"id":"…","role":"assistant","seq":4,"content":"Which one?","status":"complete",…}
```

The next message to the same conversation resumes it; a skip does the same through
`POST /conversations/{id}/skip`.

Upstream unreachable:

```
event: error
data: {"code":"upstream_unavailable","message":"dial tcp 127.0.0.1:9911: connect: connection refused","retryable":true}
```

## 15. Today

What a reply is: offsets handed out in one transaction (`BeginTurn`), text flushed to
`message_chunks` every 250ms/2KB, then compacted into the row. `messages.version` is the
optimistic lock and `(message_id, seq)` the second gate. `GET /messages` reads by `seq` and
never shows a `streaming` placeholder.

Interruption: the writes that finish a turn run on `context.WithoutCancel`, so a client that
disconnects still gets its text stored; a writer that dies is finished by a sweeper every 30
seconds. A stop travels through `messages.cancel_requested_at`, not through the socket.

Two entry points, one shape: `handleSendMessage` and `handleSkipQuestion` both hand a run to
`streamTurn`, so a resumed turn streams exactly like a new one and the client has one reader.

Usage is stored rather than streamed — the endpoint's `usage` chunk becomes columns on the
reply row and the client reads them back with the message.

Not yet: `message.start`, the `usage` event, cancelling by message id,
`client_message_id` (idempotency, §10), and the §13 client state machine separating `pending`
from `streaming`.

## 16. Non-goals for v1

- Streaming structures for tool calls / function calling
- More than one candidate reply per user message (`n > 1`) and branching
- Incremental artifact pushes
- Mid-stream resume in the client (§11)
- Locating a stream across instances (broker / sticky sessions)
