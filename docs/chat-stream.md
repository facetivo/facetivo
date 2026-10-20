# Chat stream protocol v1

The contract for one workbench turn: the browser posts a message, the server streams
the reply back. Server side lives in `server/internal/api/conversation_handlers.go`
(`handleSendMessage`); client side in `apps/workbench/src/stream.ts`.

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
X-Stream-Protocol: 1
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
- `id:` is not sent in v1, but clients must tolerate it (ignore unknown fields).
- A comment frame `: ping` is the heartbeat and **is not an event**; clients must skip
  every line starting with `:`.
- Send `: ping` after 15 seconds without an event. Most reverse proxies idle out at
  60 seconds, which leaves margin.

## 4. Events

| event | data | count | meaning |
| --- | --- | --- | --- |
| `message.start` | `{messageId, conversationId, role, modelId, reasoningEffort, contextWindow, createdAt}` | 1 | First frame. `messageId` is the reply's final primary key; the client takes the placeholder's identity from here |
| `delta` | `{text}` | 0..n | Text increment. `text` is non-empty; the client appends it |
| `usage` | `{promptTokens, completionTokens, totalTokens}` | 0..1 | Only when the upstream reports it; after the last `delta`, before the terminal |
| `done` | `{…message}` | 1 | Terminal. `message` is the stored assistant row (same shape as an item from `GET /messages`) |
| `error` | `{code, message, retryable}` | 1 | Terminal. `message` is for humans, `code` is from §8 |

`reasoning` (thinking increments) waits for v1.1 and will be its own event name, not a
variant of `delta`.

## 5. Ordering and invariants

```
message.start
  ├─ delta*
  ├─ usage?
  └─ done | error
```

- `message.start` is the first frame, exactly once.
- The terminal (`done` / `error`) is the last frame, exactly once.
- The concatenation of `delta.text` equals `done.message.content`, **unless** the
  reply was interrupted (§7); then `done.message.status` is `partial`.
- `delta` only appears after `message.start` and before the terminal.
- An empty reply is still a success: zero `delta`, one `done`, `message.content` is
  the empty string.

## 6. Persistence

This is the part that is easiest to get wrong and most needs to be pinned down.

`messages.seq` is the **conversation's offset**, like a broker offset: a thread's
turns are numbered 1, 2, 3 and reads are always `ORDER BY seq`. Two rows created
within the same second therefore do not sort by uuid.

| Stage | What the database holds |
| --- | --- |
| Request received, before the upstream call | One transaction: allocate two offsets, insert the user row, insert an assistant placeholder with `status = 'streaming'` and empty content. The placeholder's id is the `messageId` of `message.start` |
| While streaming | Every 250ms or 2KB, the text received so far becomes one `message_chunks(message_id, seq)` row. A dropped connection loses at most one flush window |
| `done` | Compaction: one UPDATE writes the text and `status = 'complete'`, and the same transaction deletes that message's chunks. `done` carries this row |
| Error after output | Same compaction, but `status = 'partial'` and `error_code` records why; `error` is sent instead of `done` |
| Error before any delta | The placeholder is deleted (chunks cascade), and only `error` is sent |
| The writing process dies | The row stays `streaming` and its chunks stay behind. A sweeper runs every 30 seconds over rows whose last flush is older than 2 minutes: with chunks it assembles them into `partial` (`error_code = 'stream_aborted'`), without chunks it deletes the row |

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

## 8. Error codes

`error.code` is a stable enum. Wording may change; codes may not.

| code | meaning | retryable |
| --- | --- | --- |
| `upstream_unavailable` | Cannot reach the upstream (DNS, refused, timeout) | true |
| `upstream_auth` | Upstream 401/403, credential rejected | false |
| `upstream_rate_limited` | Upstream 429 | true |
| `upstream_rejected` | Any other upstream 4xx/5xx | false |
| `user_cancelled` | A reader pressed stop | — |
| `stream_aborted` | The client disconnected, or the writer died | — |
| `internal` | Local failure (for example a write) | true |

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

`clientMessageId` (a UUID the browser generates) in the request body is the
idempotency key:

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

## 12. Client state machine

```
idle ──send──▶ pending ──message.start──▶ streaming ──done──▶ settled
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

## 13. Wire examples

Success:

```
event: message.start
data: {"messageId":"4a1e…","conversationId":"99e2…","role":"assistant","modelId":"mock-large","reasoningEffort":"high","contextWindow":131072,"createdAt":"2026-10-20T05:20:07Z"}

event: delta
data: {"text":"Hello"}

event: delta
data: {"text":" from the mock endpoint."}

event: usage
data: {"promptTokens":18,"completionTokens":7,"totalTokens":25}

event: done
data: {"id":"4a1e…","conversationId":"99e2…","role":"assistant","seq":2,"content":"Hello from the mock endpoint.","status":"complete","modelId":"mock-large","reasoningEffort":"high","contextWindow":131072,"version":2,"createdAt":"2026-10-20T05:20:07Z"}
```

Upstream unreachable:

```
event: message.start
data: {"messageId":"…","conversationId":"…","role":"assistant","modelId":"mock-large",…}

event: error
data: {"code":"upstream_unavailable","message":"dial tcp 127.0.0.1:9911: connect: connection refused","retryable":true}
```

## 14. Progress

**Landed**

- Message model: `messages` gained `seq` / `status` / `error_code` / `version`, plus
  `message_chunks` and `conversations.next_message_seq`
  (migration `20261020084700_message_seq_and_chunks.sql`).
- Streaming writes: `Send` became `BeginTurn` (allocate offsets, insert the user row
  and the assistant placeholder in one transaction) → a chunk every 250ms/2KB →
  `CompactMessage` writes the text and drops the chunks.
- Interrupted turns: the finishing writes run on `context.WithoutCancel`, so a client
  that disconnects still gets its text stored; a vanished process is handled by the
  sweeper every 30 seconds.
- Concurrency: `messages.version` optimistic lock plus the `(message_id, seq)`
  primary key.
- Reads: `GET /messages` orders by `seq` and filters out `streaming` placeholders.

**Still to do**

- Event layer: `message.start` (the `messageId` now genuinely exists), `usage`, the
  15-second heartbeat, and turning `emit func(string)` into `emit(event, payload)`.
- Cancelling by message id: the endpoint is conversation-scoped today because the
  browser has no id for a reply that has not started; `message.start` makes the id
  available and the scope narrower.
- `openai.go`: the upstream `usage` and error chunks are still discarded; they need
  mapping onto §8's codes.
- `client_message_id` and its unique index (idempotency, §10).
- Client: the §12 state machine (separating `pending` from `streaming`), refetch after
  abort, and the §11 resume surface.
- Tests: mock upstream gains `usage` and error chunks; `server/test/smoke.py` gains a
  "transcript matches the stream after a mid-stream disconnect" case.

## 15. Non-goals for v1

- Streaming structures for tool calls / function calling
- More than one candidate reply per user message (`n > 1`) and branching
- Incremental artifact pushes
- Mid-stream resume in the client (§11)
- Locating a stream across instances (broker / sticky sessions)
