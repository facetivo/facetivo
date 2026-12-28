# Record

Three records, often conflated, with different audiences and different access rules.

| Record | Answers | Readable by |
| --- | --- | --- |
| Transcript | what was said | anyone the conversation is visible to |
| Audit | what happened | the operator; not the content, only the fact |
| Ledger | what it cost | the operator and the account owner |

Keeping them apart is what lets "every tool call is recorded" be true without handing
administrators the ability to read private conversations.

## Transcript

The ordered conversation as the model and the reader see it: user message, assistant reply,
tool results. Ordered by the conversation's offset (`seq`), not by wall clock, so turns
recorded in the same second still read in the order they happened.

A reply exists in the transcript before it is complete: the row is reserved when the turn
starts and compacted when it ends, so an interrupted reply survives with the text it had.

**Attribution is per row, not per conversation.** A conversation pins its provider, model,
context window and reasoning effort, but changing any of them later changes the conversation,
not the transcript: provider, model and usage are copied onto each message when it is
written, so an old reply still says what produced it.

## Audit

One row per tool call and per query: who, which conversation, which tool, arguments,
result status, timings.

The row exists whether or not its content is readable. An audit trail that only recorded
what an administrator was allowed to read would not be an audit trail.

What audit does not do: grant access to the result, or act as a recovery mechanism for a
lost response.

### Two trails, because they answer two questions

The model is CloudTrail beside CloudWatch: the control plane records decisions, the data
plane records reads. They are different populations and are kept differently.

| | `audit_events` — control plane | `queries` — data plane |
|---|---|---|
| answers | who changed a dataset or a datasource, and how | who ran what against which table, and what it cost |
| volume | a handful a week | thousands a day |
| kept | indefinitely | thirty days, then deleted |
| tamper evidence | every row hashes itself and the row before it | none; it is a log |
| read by | whoever may change what it records | the same, for now |

Both live in PostgreSQL. There is no archive bucket: the audit trail is small enough that
deleting it for age would be deleting evidence to save nothing, and the query log is the
one that grows.

`GET /api/audit/verify` walks the digest chain and names the first row that does not add up.
Deleting or rewriting a row breaks every row after it, which is the property that makes the
trail worth keeping. Rows written before the chain existed carry no digest; the chain starts
after them and `verify` says so rather than reporting a break.

The query log's thirty days is a constant in the process that sweeps it
(`queryLogRetentionDays`). The audit trail is never swept: its head is what makes the rest
checkable.

## Ledger

One row per model call: provider, model, caller, conversation, tokens in and out, and what
the call was for (a reply, a title, a summary).

Metering answers "what did this cost". It does not answer "was this allowed" — that is the
permission system's question — and it is not a billing system: no prices, no invoices, no
per-person settlement.

## Retention

Records outlive the things they point at. A deleted conversation leaves its audit rows,
because the fact that a call happened is independent of whether its content still exists.
Ledger rows are never deleted; they are the only defensible answer to "what did this
account use".

## Not this

- Audit is not a debugging log. Debugging output has levels and rotation; audit rows are a
  business record.
- The transcript is not an event log. It holds what was said, not every state transition a
  run went through.

## Today

The transcript exists, ordered by `seq`, with `partial` and `cancelled` turns recorded, and
tool results as `tool_result` messages. Tool calls have their own table with the
arguments, status and a reference to the terminal result message.

Usage is recorded per message rather than in a ledger of its own: `prompt_tokens`,
`completion_tokens`, `cached_tokens` and `cache_write_tokens` come back with the reply and are
stored beside it, together with the provider that answered. That is enough to answer "what did
this reply cost" and "which provider and model wrote it" for a conversation that changed
either halfway, which is what a reader asks. It is not enough for "what did this account use
this month" — there is no per-call ledger yet, and a deleted conversation takes its usage with
it.

On new steps, `prompt_estimate` stores a local estimate before calibration.
The next [context calculation](context.md) can compare that estimate with
`prompt_tokens` when the model and `prompt_provider_id` match. An accepted
summary carries its own usage. A discarded summary leaves no message, so the
[benchmark](context-benchmark.md) includes its cost from the provider stream.

`cache_write_tokens` is zero for vendors that only report reads (the OpenAI-compatible ones,
including DeepSeek). The popover hides that row when it is zero rather than printing a row of
zeros: a number nobody measured is not a fact.

Feedback is a row per reader per message (`message_feedback`): 1, -1, or absent for nothing
said. Absence is the state, so withdrawing deletes rather than storing a third value.

## Open

- Whether audit rows are written by the dispatcher or by the tool's own domain. The
  dispatcher sees every call; the domain knows what it did.
- Whether the ledger records failed calls (no tokens, but a real attempt).
- Whether a query run through a dataset is audited in the same table as a tool call, or in
  the data domain's own.
