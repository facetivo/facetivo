# Chat conversation protocol v2

v2 separates execution commands from read subscriptions: POST accepts work, a background executor runs it, and the browser projects the same persistent state through a snapshot + replayable SSE. An HTTP request or page exit no longer determines a turn's lifecycle. This document describes the current implementation, without carrying forward v1's POST stream, `done/error/awaiting` terminal frames, or disconnect-to-cancel semantics.

## 1. Entities and lifecycle

- **Conversation** is a private thread owned by its creator; `groupId` only determines the workspace and accessible tools, not conversation sharing among group members. All reads and control commands verify `createdBy == actor.ID`; access by anyone else is treated as 404.
- **Turn** is one user submission and its subsequent model/tool steps, not an HTTP request or a single assistant message.
- **Message** is a stored piece of the transcript: a user's input, assistant text, reasoning, a tool request, or a tool result. These use the roles `user`, `assistant`, `reasoning`, `tool_call`, and `tool_result`. One turn can contain several messages. `seq` orders those messages within the conversation; the event cursor instead orders updates, so one message can receive several events without changing its `seq`.
- **Tool** is one backend call; its status is `pending | ok | failed | awaiting_input | cancelled | interrupted`. An `ask_user` call awaiting an answer is also an interaction, whose ID is the tool call ID.

```text
queued → running → completed | failed | cancelled | interrupted
             └→ waiting → queued → running …
queued / waiting → cancelled
```

`queued/running/waiting` are all active states; a conversation can have only one active turn. `waiting` releases the worker/lease but retains the conversation's active constraint. `completed/failed/cancelled/interrupted` are terminal states; replaying a request or reconnecting does not execute the turn again.

Public Turn fields: `id, conversationId, userMessageId, clientMessageId, status, stepIndex, version, createdAt, updatedAt`, with optional `cancelRequestedAt, errorCode, errorMessage`. A new turn starts with `stepIndex = 0`, incremented before each model step begins; answering an interaction preserves this counter and the 1000-step budget.

Message `status = streaming | complete | partial` is independent of Turn status; a step's messages being `complete` does not mean the entire turn has ended. New messages may include `turnId/stepIndex`; these fields are not fabricated for old history that lacks them.

## 2. HTTP commands and reads

Use the `/api/workbench` prefix for the paths below. The original `/api` prefix still works. POST requests and their responses use JSON.

| Method and path | Request | Success response |
| --- | --- | --- |
| `POST /conversations/{conversationId}/turns` | `{clientMessageId, content}` | **202** `{turn, message}`; `message` is the stored user row |
| `GET /conversations/{conversationId}/snapshot` | None | **200** `{conversation, items, tools, turn, pending, context, cursor}` |
| `GET /conversations/{conversationId}/events?after={cursor}` | None; `Last-Event-ID` is also supported | **200** continuous SSE |
| `POST /turns/{turnId}/cancel` | None | **202** `{turn}`, acknowledging the cancellation request without guaranteeing execution has already stopped |
| `POST /interactions/{interactionId}/respond` | `{requestId, expectedVersion, action, content?}` | **202** `{turn}`, resuming the same turn as `queued` |
| `PUT /messages/{messageId}/feedback` | `{rating: -1 \| 0 \| 1}` | **204**; 0 withdraws the rating |

`clientMessageId/requestId` must be nonempty and at most **200 bytes**; the browser generates UUIDs, but the server does not require UUID format. `content` must contain non-whitespace text; `answer` requires non-whitespace `content`, while `skip` does not accept `content` (the current decoder treats `null` as omitted). The service layer limits text to **1 MiB**, and the HTTP JSON decoder reads only the first **1 MiB** of the entire body, so JSON overhead also counts toward the limit; unknown fields return 422.

The turn-creation transaction writes only the Turn + user message, without reserving a visible empty answer; separate assistant/reasoning segments are opened when the background model produces output. A tool-only step may leave an empty assistant storage row, which the UI does not render as an answer.

See the route registrations in `server/internal/api/workbench_routes.go` and the handlers in `server/internal/business/conversations/transport`.

## 3. Snapshot as a consistent read baseline

Snapshot reads the conversation, messages, tools, latest turn, pending, context, and cursor in a single **read-only repeatable-read** transaction, preventing messages and the cursor from representing different points in time.

- `items` returns all messages ordered by `seq`, **including the persisted prefix of streaming rows**: `messages.content + message_chunks concatenated by chunk.seq`. Text still in process buffers is not included in the snapshot.
- `turn` is the latest Turn object, which may already be terminal; it is `null` only when no v2 turn exists, not v1's `idle/running/parked` string.
- `pending` is `null` when there is no question; otherwise it is `{id, version, turnId, question, options?: [{label, description?}], multiple?}`. `version` is the interaction/tool version, not turn.version.
- `tools` provides call identity, `name/arguments`, status, version, and timestamps; v2 `items` no longer duplicates `call.arguments`.
- `context` carries `window`, `used`, `estimated`, `measured`, optional `lastPrompt` and seven additive parts named `system`, `tools`, `conversation`, `toolCalls`, `toolResults`, `reasoning` and `attachments`. With `estimated=true`, `used` projects the current request even before any provider measurement. `measured=true` means a matching previous input measurement exists in `lastPrompt`. For legacy events without `estimated`, `used` is the previous reported input. See [context accounting](context.md).
- Message metadata preserves `provider, modelId, reasoningEffort, contextWindow, usage, feedback, version, createdAt`; `usage` is `{promptTokens, completionTokens, cachedTokens, cacheWriteTokens}`, with cache-read tokens being a subset of prompt tokens.
- `ReasoningSignature` is used only by the server to continue model calls; snapshots, events, and public Message JSON never return the signature. Turn actor/locale/lease tokens are not public either; authentication or provider credentials are not protocol fields.

Load the snapshot first, then subscribe to events using its cursor; new commits between the two HTTP requests remain replayable, with no message-loss window between snapshot and subscription.

Implementation: `server/internal/business/conversations/turns.go`, `server/internal/business/conversations/store/turns.go`.

## 4. SSE and replay

```text
GET /api/workbench/conversations/{conversationId}/events?after=41
Accept: text/event-stream

HTTP 200
Content-Type: text/event-stream
Cache-Control: no-cache
X-Accel-Buffering: no

id: 42
data: {"cursor":42,"conversationId":"c1","type":"message.delta","messageId":"m1","text":"suffix"}

: keep-alive

```

- Only `id:` and single-line JSON `data:` are sent; **no `event:` is sent**. Semantics are expressed solely by the JSON `type`. `id` matches `data.cursor`.
- The cursor is a persistent, consecutively increasing integer within a conversation; reads strictly select `cursor > after`. `Last-Event-ID`, when present, takes precedence over query `after`; if neither is present, replay starts from 0. Invalid/negative cursors return 422.
- Each query returns at most **256** events in ascending cursor order; the HTTP handler queries and flushes every **250ms**. A `: keep-alive` comment is sent every **15s**; it is not an event and consumes no cursor. Each write sets a **10s** deadline.
- The stream belongs to a conversation, not a turn: waiting and terminal states **do not close the subscription**, and subsequent turns continue on the same stream. There are no v1 `done/error/awaiting` or separate `usage/step/compacting/compacted/title` wire events.

Every event contains `{cursor, conversationId, type}` and exactly one of the following payloads:

| `type` | payload | Client behavior |
| --- | --- | --- |
| `message.upsert` | `{message}` | Insert or fully replace by persistent message ID, including final content/status/usage |
| `message.delta` | `{messageId, text}` | Append the committed prefix to the corresponding message content; reasoning uses this event too, with the role on the message |
| `tool.upsert` | `{tool}` | Update call status and associations by tool ID, without producing an assistant answer |
| `turn.upsert` | `{turn}` | Update execution lifecycle, step, and cancellation state |
| `conversation.upsert` | `{conversation}` | Update title and configuration metadata |
| `context.upsert` | `{context}` | Update context usage |

A segment's initial `message.upsert` precedes its deltas; the closing upsert **replaces** content with the same ID instead of appending again to the locally concatenated result. Completing a step/message does not require clearing the UI or refetching the transcript.

A cursor beyond the latest position or a gap in the replay sequence returns **409 `resync_required`**; the client keeps the displayed prefix, reloads the snapshot, and resumes subscribing. Duplicate/old cursors do not append again. The event table is currently retained with the conversation, with **no automatic trimming**; retention, trimming, and history invalidation strategies remain future policy, with no existing TTL claimed.

Before opening the stream, the server completes authentication, conversation ownership, cursor/initial replay, and Flusher checks; failures use the ordinary HTTP error envelope. DB/write errors after opening the stream end the connection rather than injecting a v1 `error` frame; execution failures are expressed through persistent `turn.upsert` events. The browser must check HTTP status/errors first, then verify `Content-Type` and the body, rather than treating 401/403 JSON as SSE.

Implementation: `server/internal/business/conversations/transport/turns.go`, `server/internal/business/conversations/store/turns.go`, `apps/workbench/src/stream.ts:6`.

## 5. Persistence, execution, and fencing

1. Business mutations and events are persisted in **the same PostgreSQL transaction**: triggers allocate the conversation cursor and write `conversation_events`; SSE reads only committed events. Deltas must **persist then emit**: text visible in the browser is already readable in the DB.
2. Text is written in chunk batches at **2048 bytes** or when a delta callback observes that **250ms** have elapsed since the last flush; role switches and step completion also flush. This is neither a frame per token nor a separate timer guaranteed to flush every 250ms without tokens. Closing a segment consolidates its content into the Message and deletes the chunks; persistent events remain replayable.
3. PostgreSQL's `(conversation_id, client_message_id)` unique constraint guarantees submission idempotency; an active partial unique index guarantees at most one `queued/running/waiting` turn per conversation. This does not rely solely on frontend buttons or in-process locks.
4. Each API process starts an executor with at most **4** concurrent workers, claiming `queued` turns on a **250ms** tick using PostgreSQL `FOR UPDATE … SKIP LOCKED`. No external broker, sticky session, or online browser is required.
5. Claiming generates a new lease token valid for **30s**; workers send a heartbeat every **500ms** to renew the lease to 30s into the future and read the cancellation flag. **30s is the lease duration, not the heartbeat interval**. Writer transactions and DB triggers check running status, the token, an unexpired lease, and immutable associations; an old writer that loses its lease cannot continue writing message/chunk/tool data or performing server-side fenced effects.
6. The executor checks expired running turns and marks them `interrupted/lease_expired`, preserves persistent prefixes as `partial`, settles unfinished tools, and releases the active constraint; it **does not requeue or automatically re-execute** unknown side effects. Process shutdown uses `interrupted/process_stopped`; HTTP/SSE disconnection does not take this path.

v2 has a single authoritative copy of call parameters in `tool_calls.name/arguments`; a `tool_call` message records the call position and `toolCallId` (equal to row.id), with empty content. A terminal tool result is stored in exactly one `tool_result` message, with a unique constraint preventing two results for the same call; for new turns, the tool `result` column holds only pending interaction payloads, not a duplicate of terminal text. Old history is read from legacy data.

Terminal `tools[]` and `tool.upsert.tool` contain only `resultMessageId`, without duplicating the `result` body; the result body exists only in the `content` of the `tool_result` Message. The frontend associates results through that reference when projecting the display, rather than storing another copy in conversation state. The `result` of `awaiting_input` is an unsettled interaction payload and is still returned with the tool; a private model preview and binding can be stored alongside the authoritative body. These internal fields never appear in the public message or tool JSON.

Events are a replayable UI mutation log, **not full event sourcing**: entity tables remain authoritative, old history is not backfilled into events, and changes such as feedback do not all emit events; replay cannot restore model checkpoints or automatically redo tools. Single-copy result storage does not imply exactly-once external side effects.

Implementation: `server/internal/platform/db/migrations/20261031110000_conversation_turns.sql:21`, `server/internal/business/conversations/store/turns.go`, `server/internal/business/conversations/turns.go`, `server/internal/business/conversations/store/tools.go`.

A turn that still cannot fit after [compaction](context.md#what-happens-before-a-model-call) ends in `failed` with `errorCode=context_window_exceeded`. The stored transcript remains available.

## 6. Control commands and idempotency

### Submission

The same `(conversationId, clientMessageId)` and identical original `content` replay the existing turn + user message, without appending messages or executing again; the response contains **the latest turn status at that time**, not necessarily queued. The same key with different content returns **409 `turn_conflict`**; another key encountering an active turn also returns 409. Do not identify requests by text equality or automatically generate a new key after a network failure.

### Cancellation

Cancellation explicitly targets `turnId`. A queued/waiting turn can be cancelled directly within the command transaction; for a running turn, `cancelRequestedAt` is recorded first, with worker/model cancellation checks on a nominal **500ms** interval (not a stop SLA that includes DB/upstream latency). 202 means only that the request was accepted; the UI waits for subsequent upserts to settle the state. Cancellation must not be implemented by closing the SSE socket. Repeated cancellation or cancellation of a terminal turn is a side-effect-free acknowledgement.

Already emitted content is retained, with unfinished segments marked `partial/user_cancelled`; pending/awaiting_input tools are settled as cancelled, with error result messages written. When no answer exists to preserve before the first token, the user message and cancelled turn are still retained, without fabricating an empty answer or clearing history.

### Answering an interaction

`action = answer | skip`; `expectedVersion` uses the snapshot.pending/tool version. Only `ask_user` calls in `awaiting_input` whose Turn is waiting and has not been cancelled are allowed. The transaction writes one `tool_result` (answer uses the original content; skip uses `{"skipped":true}`), sets the tool to ok, and resumes **the same turn** as queued, preserving stepIndex.

An identical `requestId` + complete body (including expectedVersion/action/content) for the same interaction replays **the originally saved response turn**; a different body, another requestId, an old version, or a cancelled/already handled interaction returns 409. Retrying the original request must not change the choice, body, or key; interactions are not answered through ordinary new user messages or assistant-ui `addResult`.

Implementation: `server/internal/business/conversations/store/turns.go`, `server/internal/business/conversations/store/turns.go`.

## 7. assistant-ui projection and local state

Workbench pins `@assistant-ui/react` to **0.15.32**, using `useExternalStoreRuntime` (ExternalStoreRuntime) with `AssistantRuntimeProvider`, `ThreadPrimitive`, `MessagePrimitive`, and `ComposerPrimitive`. It **does not use assistant-ui Cloud or execute models or tools in the browser**, register tool `execute`, or write backend results through UI `addResult`.

- The `ConversationStore` reducer is the sole conversation projection, handling snapshots, SSE, optimistic user rows, and command ACKs. React Query manages only conversation navigation/other resources, not a second source of message truth.
- Valid new events must have consecutive cursors; duplicate cursors, events from other conversations, and old versions do not overwrite current facts. ACKs are matched by `clientMessageId/userMessageId`; a late queued ACK cannot regress an already received terminal state or overwrite a newer turn.
- Each persistent reasoning/text row retains its own order and step, rather than concatenating multi-step tool answers into one paragraph. Part IDs use `messageId:text/reasoning`; tools are synthesized by call ID into stable `tool:{callId}` IDs, and results are not rendered again as another assistant answer.
- The waiting state displays structured questions, single/multiple selection, free text, and skip; old pending data without a valid version/turnId is read-only and does not call the new respond endpoint. General approval for sensitive operations is outside the current interaction capabilities.
- Terminal states are updated in place through complete message/tool/turn upserts, retaining prefixes and existing history, **not by clearing and then refetching**. Snapshots are reloaded only on paths such as initial entry, synchronization errors/disconnection, or explicit reconnection.
- Connection state is independent as `loading/connected/reconnecting/disconnected`, and request errors are also independent of execution/connection state. Automatic reconnection uses bounded **500/1500/4000/8000ms** backoff; only consuming a genuinely new cursor or receiving a keep-alive resets the budget, not opening a connection or replaying duplicates. 401/403/404 stop automatic retries; users can reconnect manually. Subscriptions never automatically POST.
- Unconfirmed submissions/answers retain their original key and body in sessionStorage, isolated by account, workspace, and conversation, for explicit retry; they are temporary request state, not another server transcript. Switching conversations/unmounting only unsubscribes, without cancelling the turn.
- Page headers use the same left-hand list control. Conversation history is a page-owned left column, like document, preset, and agent lists, not a right-hand drawer. On mobile, `/history` shows the list and the conversation address shows the content; the 52px sidebar remains visible. A new conversation still lives at the space's root address. Preset creation uses `?create=1`; unsaved preset and agent editors block route changes, including browser Back, until the reader confirms or cancels. The router provides this guard rather than a separate sidebar-only interception.
- `metadata.custom.sourceId/source` preserves the real source Message. `ActionBarPrimitive.Copy` and `ExportMarkdown` operate on its text part, preserving source Markdown and excluding reasoning. `ActionBarMorePrimitive` provides the accessible overflow menu. Feedback keeps the existing source-ID API path, including repeat-click withdrawal and failure rollback; the library's local feedback overlay is not substituted for persistence. Only the last non-active, nonempty, complete assistant reply displays the answer action row; summary/reasoning/tool content is not a ratable answer. User messages have separate copy and populate-again actions.
- `ThreadPrimitive.Suggestions` with `SuggestionPrimitive.Trigger/Title` displays configured starters for an empty conversation. Selecting a starter or reusing a previous user message appends text to the draft for review before sending. Composer subscriptions keep draft storage synchronized with primitive actions.
- `useThreadPosition` remembers the visible message and its offset for each browser history entry, scoped by user, space and conversation. Scrolling up pauses automatic following during streaming. Use the jump to bottom control to resume following.
- `ask_user` uses a dedicated answer form, not the next-message composer. Single and multiple selections require explicit confirmation; a custom answer is always available. Question drafts are scoped to account, space, turn, call ID and version. The normal composer draft stays untouched while the form is open. Submitting, unconfirmed and rejected states are distinct; an unconfirmed request displays the frozen original answer and can only retry the same request. Replays also validate the turn ID, and cancellation disables answer controls. Accepted answers remain visible in the persisted tool result.
- `MessagePartPrimitive.InProgress` drives activity markers from real part status. New output blocks enter briefly without artificial token delays; reasoning collapses smoothly, executing tools show activity, and waiting questions do not spin. Connection loss pauses stream animation; reduced-motion preferences disable it. No empty assistant message is fabricated to host an indicator.
- `SelectionToolbarPrimitive.Quote` and the answer menu can quote text into `ComposerPrimitive.Quote/QuoteText/QuoteDismiss`. Submission converts the quote into Markdown blockquote text in the existing `content` field, so it reaches the model and persists without a new endpoint or a claimed server-side reply relation. Quote state is local to the current composer. These controls are unavailable during active execution.
- `replacesThrough` is projected separately as a summary boundary, without fabricating a user turn. `documentId/artifact.ref` in tool results can open existing artifact panels, with workspace verification; this does not imply support for an attachment protocol or incremental artifact events.

Implementation: `apps/workbench/package.json:14`, `apps/workbench/src/pages/chat/ChatPage.tsx:315`, `apps/workbench/src/pages/chat/state/conversationStore.ts:102`, `apps/workbench/src/pages/chat/state/conversationProjection.ts:84`, `apps/workbench/src/pages/chat/thread/ConversationThread.tsx:62`.

## 8. Error boundaries

Failures before opening the stream and command failures uniformly return `{"error":{"code":"…","message":"…","fields":{…}}}`, with optional `fields`. Do not conflate successful HTTP acceptance, connection health, and successful Turn execution.

| Condition | HTTP / representation |
| --- | --- |
| Missing/invalid authentication | 401 `unauthorized` |
| Rejected at the authentication entry point or required initial password change | 403, such as `forbidden/password_change_required` |
| Missing conversation/turn/interaction or a conversation not owned by the actor | 404 `not_found` |
| Invalid JSON, content, key, action/version, or cursor format | 422 `validation_failed` |
| Different idempotency body, active turn conflict, or interaction CAS/state conflict | 409 `turn_conflict` |
| Cursor ahead of the latest position or a replay gap | 409 `resync_required`, reload the snapshot |
| Changing runtime configuration such as model, window, or prompts during an active turn | 409 `conflict` |
| Legacy `POST /conversations/{id}/messages` or `/skip` | 409 `turn_protocol_required` (after ownership/required JSON validation) |
| No Flusher / internal read failure | 500 `stream_unsupported/internal_error`, without sending SSE headers first |

Execution errors are stored in Turn `errorCode/errorMessage` and returned through `turn.upsert`; there is no v1 `retryable` field or one terminal error frame per request. Common codes: `upstream_unavailable`, `upstream_auth`, `upstream_rate_limited`, `upstream_rejected`, `upstream_stalled`, `tool_budget`; cancellation uses `user_cancelled`, and lease/process interruption uses `lease_expired/process_stopped`. Ordinary tool failures record tool failed + result, and the model may continue, **without necessarily failing the turn**. No retry strategy may unilaterally re-execute a terminal turn.

Implementation: `server/internal/platform/httpx/respond.go:45`, `server/internal/api/middleware.go:31`, `server/internal/business/conversations/turns.go`, `server/internal/business/conversations/conversations.go`.

## 9. Upgrade and capability boundaries

**Stop all old writer/API processes first, then apply `20261031110000_conversation_turns.sql` and start v2**; the migration is not a compatibility layer for running old and new writers in parallel. Old streaming/awaiting messages retain their persisted prefixes and become partial; old pending/awaiting tools become interrupted, with an interruption result added where missing. Old history is not backfilled with fabricated Turn/step data and does not resume automatically.

Legacy `GET /messages` preserves the five roles, call display, and reads of `pending/context/turn` (the old string), but still excludes streaming rows and is not a v2 consistent snapshot. The old conversation-scoped `/cancel` retains a **204** compatibility endpoint; the new UI uses only turn-scoped cancellation. Deprecated write endpoints no longer execute the v1 stream.

Conversation group sharing, attachments/branches, multiple candidates, model checkpoint recovery, browser tool execution, and general approval for sensitive operations are not currently supported; the only current interaction is structured `ask_user` answers/skip. Event retention/trimming strategies remain to be defined, and event replay is not claimed to provide full event sourcing.

## 10. Verification entry points

- `apps/workbench/src/pages/chat/state/conversation.test.ts:27`: prefixes/full replacement, duplicate and gapped cursors, out-of-order ACKs, stable IDs, tool/summary/feedback projection, bounded reconnection, and actual API request shapes.
- `apps/workbench/src/pages/chat/thread/conversation.ssr.test.ts`: real assistant-ui Provider, message primitives, all six tool states, waiting state, and editable drafts.
- `server/internal/business/conversations/transport/turns_test.go`: query/header cursor precedence and format.
- `server/internal/business/conversations/store/turns_test.go`, `server/internal/business/conversations/store/turn_fence_test.go`: concurrent idempotency, active mutual exclusion, CAS, lease fencing, consistent snapshots of prefixes, no re-execution after expiry, and authoritative tool results.
- `server/internal/business/conversations/turns_integration_test.go`, `server/internal/business/conversations/turn_hardening_integration_test.go`: reasoning/signature privacy, mixed delta/context, first-token/tool cancellation, and execution decoupled from submission requests.
- `server/internal/platform/db/turn_migration_integration_test.go:13`: legacy database upgrades, prefix retention and interruption of in-flight tools. PostgreSQL cases require explicit configuration of an isolated `TURN_TEST_DATABASE_URL` and skip when it is not configured; a successful ordinary `go test` must not be treated as migration or real HTTP end-to-end verification.
