# Context window and compaction

An analyst can ask for row 4,377 of a 5,000-row query, even after the source
changes. The full query response lives in the conversation. The model receives
a preview with a message ID, then calls
[`context_read_message`](tools.md#reading-query-details-from-a-message) for the
specific row and columns. A summary can carry this reference across a cut.

The [request builder](../server/internal/business/conversations/context_usage.go)
prepares the messages and schemas used by the executor, snapshot and workbench
gauge. Before each call the executor checks the projected input. After a call
the provider's actual input count can calibrate the next estimate. The
[Qwen4 benchmark](context-benchmark.md) covers this cycle with live model calls.

The [model context migration](../server/internal/platform/db/migrations/20261228090000_model_context.sql)
adds nullable fields and two partial indexes. Run migrations before using this
server revision. Historical rows remain readable without a backfill.

## What the gauge measures

`window` is the selected conversation limit. `used` estimates the input for a model
request with the current messages. It excludes future output, unsent drafts and the
safety margin. It can exceed the selected window before a compaction. The seven
estimates below sum to `used`.

| Field | Input |
| --- | --- |
| `system` | Configured instructions, installed guidance, integration instructions, tool catalogue and harness rules |
| `tools` | Schemas actually offered on this step, including active channel tools |
| `conversation` | User and assistant text, summary, handbook evidence, message framing |
| `toolCalls` | Function names, arguments and call framing |
| `toolResults` | Tool payloads after projection for the model |
| `reasoning` | Reasoning and signatures kept for the active turn |
| `attachments` | Estimated image costs for the parts attached to the request |

`estimated=true` allows the gauge to show a value before the first response.
`measured=true` and `lastPrompt` identify the previous reported input for a
matching model. For request accounting and billing, use the provider's message
`usage`. Cache hits occupy context too. A snapshot taken between steps may differ
from an eventual request as tools, brief access and channel instructions change.
The executor publishes the final estimate for each public step with a configured
window, then refreshes it after the answer. A zero window disables the guard and
the gauge. Result projection still runs.

![The workbench shows the projected input, its components and the previous measured input](benchmarks/context-window.png)

### Local estimates

[The counter](../server/internal/business/conversations/tokens.go) uses embedded
o200k or cl100k vocabularies for recognized GPT families. Qwen uses o200k as a
proxy with adjustments for single digits, punctuation before line breaks and
tool formatting. Unknown models and text blocks over 256 KiB use a linear
estimate that prices runs of letters, digits, punctuation and Han characters
separately. Images use dimensions when available, with a fallback allowance for
unknown formats. Model-specific templates, image resizing and vendor tokenization
remain sources of error. No tokenizer service receives conversation text.

For a matching model and provider, the previous measured input minus its raw
estimate gives a correction. Ignore a correction larger than a third of that
estimate and scale it down when the new request is shorter. The executor saves
the raw estimate alongside the step's actual usage, so a corrected estimate
never feeds back into the next correction. Legacy rows lacking a provider ID
or raw estimate cannot calibrate another call. Summary usage is excluded.

## Handbook entries in a conversation

A conversation can adopt a playbook and apply multiple guidelines. These are instructions for how
to work. Selecting a different playbook replaces the current one. Slash keys still select playbooks
and guidelines from the current workspace.

Group settings can select default briefs, a playbook and guidelines. An agent inherits this selection
and can add or exclude individual briefs and guidelines, replace the playbook, or explicitly start
without a playbook. A new conversation records its effective defaults at creation, alongside its
other agent settings. The conversation can still adopt or remove instructions. Default briefs are
available for the Agent to consult when relevant using their published text.

Briefs are reference material. The Handbook picker attaches up to five published briefs to a
single message. The row keeps their titles, links and versions, and the current turn receives the
complete referenced body with its source, scope and effective dates. The worker checks access
before passing the evidence to a model. Later turns keep the reference metadata in their history.
Agent can find current workspace briefs with `brief_search` and read them in full with `brief_read`.

## Tool results and storage

A terminal tool result stays in its original `messages.content` row for the
transcript, tool details and exports. A large successful `dataset_ask` can carry
a separate `context_content` preview plus a private `result_binding` in that row.
Regular Prometheus results can store a smaller exact encoding in
`context_content` too. SQL responses, stored objects and external MCP calls keep
their established shapes. These projections only affect model input.

- The preview threshold is 1,536 estimated tokens, reduced to one twelfth of a
  configured window with a floor of 256. Very large payloads skip full
  tokenization. The preview includes up to 12 complete rows within a 2 KiB row
  budget, column names and provenance. Older turns retain the message ID and shape.
  `truncated` describes the query's own row limit. `omittedRows` counts rows
  in the original message outside this page. A preview cannot establish a total
  over omitted rows.
- [The context_read_message tool](tools.md#reading-query-details-from-a-message)
  reads selected rows and columns from the original `tool_result` message.
  Its `messageId` matches the call's `resultMessageId`. A read requires a
  successful native query in the same conversation and a fresh permission and
  binding check. The source table can change while the original message stays intact.
- `tool_schema` results are replaced with a loaded acknowledgement while the
  same name, description and parameter schema are present in the request.
  Common SQL signatures appear once in the dataset instructions. A description
  lists the engine's available names, or references a matching earlier
  description through `sameSQLCapabilitiesAs`. A new cut rebuilds the references.
- Each regular Prometheus matrix series uses `start`, `stepSeconds` and string
  `values`. Timestamp `i` equals `start + i * stepSeconds`, starting at zero.
  Only an exact reconstruction qualifies. Irregular samples, unknown sample
  fields, labels, warnings and source truncation flags survive.

[RequestHistory](../server/internal/business/conversations/store/history.go)
reads the latest summary, its surviving tail and any protected question. The
query joins tool names and arguments directly. It skips old reasoning and uses
the model preview when present. It also retrieves the latest calibrated step,
including reasoning-only responses. Snapshot tools reference their result
messages by ID so the snapshot reads the complete body once.

## Editing saved artifacts

When a user asks for a change to one chart or one line of HTML, the Agent can
[read a panel or group by ID](dashboards.md#working-with-an-agent) or
[search the page and edit the matching text](document.md#editing-with-an-agent).
Both tools return the current version, which protects the next edit. Opening
a draft in the editor still loads the complete artifact.

The API runs the [artifact migration](../server/internal/platform/db/migrations/20261228140000_artifact_context.sql)
at startup. It adds two nullable columns and a partial index. No backfill is
required.

- After a successful, identified draft write, the server can store shorter
  `tool_calls.context_arguments` and a matching `messages.context_content`
  receipt in the same transaction as the tool result. The projection applies
  to argument strings of at least 512 bytes when it reduces the total size.
  It keeps the call identity and revision fields. The receipt names the
  arguments saved in full (`appliedInFull`). For a panel or group collection
  it also gives the count and up to 12 IDs. The original arguments and result
  stay in the transcript. Failed or unconfirmed writes keep their arguments.
  The request builder also projects confirmed writes from older transcripts.
- The request immediately following `document_write` can keep its exact
  body so the model can verify what it just submitted. An absent required
  field here can cause an unnecessary rewrite. The original arguments must
  fit within 64 KiB and 4,096 estimated tokens. With a configured window
  they must also fit in one eighth of that window and leave total input at or
  below 75%. The gauge includes the body only when the model receives it.
  Subsequent requests and summaries use the short receipt.
- `messages.artifact_ref` stores the reader name and the last observed document
  ID, slug and revision or dashboard ID and version pair. Before the latest
  user message, results over 2,048 bytes can use this reference. Within a turn
  the [projection](../server/internal/business/conversations/artifact_context.go)
  replaces duplicate large reads and reads of superseded versions with
  references. Distinct excerpts of the same revision stay available until the
  window requires trimming. HTML goes to the model as literal markup, with
  JSON escaping preserved for quotes, control characters and backslashes.
- Compaction considers the latest 24 stored references in the replaced
  prefix and preserves up to four distinct artifacts with enabled readers.
  The allowance is the smaller of 384 tokens and 1/32 of the window.
  Document references keep the slug, ID, published version and draft
  sequence. The summarizer and the appended references omit the opaque
  edit revision. When only the summary remains, the Agent needs a fresh
  read before editing. Calls retained after the cut still carry their revisions.
  The reader checks current access and returns the current working copy.
  `context_read_message` retrieves rows of a past query. It cannot restore an
  old document or dashboard version.

The [live artifact benchmark](artifact-benchmark.md) checks draft contents,
version conflicts and token use across consecutive changes.

## What happens before a model call

1. Assemble the projected messages and active tool schemas. At more than 75%
   of the window, remove recoverable preview rows first and measure again.
2. Reserve one twelfth of the window for estimation error. Reserve an additional
   one eighth for generation, reduced to the declared maximum output if smaller.
   A declared maximum is capped at the remaining room after the safety margin.
   Without a declared maximum the provider chooses its usual output limit.
3. If still above 75%, search complete turn boundaries for a tail near 55% of
   the window. Prefer keeping the current turn. A long tool loop can be cut
   between complete steps, preserving the original question and the newest
   exchanges. Calls and their results stay together. Skip low-value cuts when
   the request fits.
4. Summarize the older prefix without reasoning, images or callable tools.
   The summary output is bounded by 2,048 tokens, one tenth of the window and
   any smaller provider maximum. Its input has its own budget. The server
   appends up to four query result message IDs with metadata, four
   [artifact references](#editing-saved-artifacts) and three historical
   user quotes from the replaced prefix. Message references use
   at most 512 tokens or 1/24 of the window. Quotes use at most 320 tokens or
   1/48 of the window.
   Each allowance takes the smaller limit. For a long message only complete
   first and last lines are eligible. The current question stays outside
   these quotes. Empty or very short responses (fewer than four letters or
   digits), tool calls, an output limit or a lack of space savings cause the
   summary to be discarded. Facts outside the quotes can still be lost.
5. Reassemble and measure before persisting a useful summary with
   `replaces_through`. Earlier rows stay available in the transcript. A later
   request places that summary first regardless of its insertion sequence.
   A summary never advances the eight-turn tool residency clock.
6. If still over the input budget, shorten tool bodies oldest first. Partial
   payloads use `modelOmitted` or explicit page bounds. Preserve the user's
   text, projected tool arguments, current evidence and required instructions.
   If these cannot fit, fail the turn with `context_window_exceeded` before the main
   model call. A failed summary can leave the original request usable if it
   still fits. Cancellation stops the operation.

The [stream protocol](chat-stream.md) carries `context.upsert` and normal
message events. The provider adapters omit empty assistant turns, retain
required call/result associations and send current-turn reasoning in the
format the provider expects.
