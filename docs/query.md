# Query

One statement against a database the platform does not own, and what it cost.

## What it is

A **query** is one statement, one connection, one answer. It is not a dataset, not a saved report,
and not a transaction: the platform opens a connection it already had, asks one question, reads at
most a page of the answer, and records that it happened.

Three callers share it, and that is the point of describing it as one thing:

| Caller | Rows | Asked by |
| --- | --- | --- |
| `datasource_query`, the domain tool | 50 | the model, on somebody's behalf |
| `datasource_schema`, the domain tool | 200 | the model, before it writes a statement |
| the workbench editor | a page | a person |
| a dataset's saved SQL, later | a page | whoever is reading the dataset |

## What it owns

- **The limits.** Rows are capped and the cap is *reported*: the answer says `truncated: true`
  when more existed, because a page of rows that does not say it was cut is how somebody reports
  a table with fifty rows in it. The wall clock is a context deadline, not a statement timeout —
  the drivers agree on cancelling a context and disagree on everything else.
- **The dialect.** `datasource_schema` answers "what tables are there" and "what columns does
  this one have" in whatever dialect is on the other end: `information_schema` for Postgres,
  MySQL, StarRocks and Doris, `system.tables` and `system.columns` for ClickHouse. It belongs
  here rather than in the prompt because a model left to write those queries from memory writes
  the wrong one, and a wrong guess costs a turn. A table name is checked against a shape and
  quoted, never concatenated as written.
- **The record.** Every statement is written down before it runs, with who asked, in which
  conversation, and with what result. A statement the engine refused is recorded too: "it tried to
  run `DELETE`" is exactly what an audit wants to see.

## What it needs

- A **data source**: `datasources` holds where it points and the sealed password, `internal/datasource`
  holds the driver, the dialect and the pool.
- **An account that may only read.** `GRANT SELECT` and nothing else. Read-only is the database's
  own privilege system, and a statement it refuses comes back as its refusal.
- The capability **`data:datasources:query`** — smaller than editing the connection, because
  somebody who may ask a database a question is not thereby somebody who may repoint it. An admin
  holds it by default; a member does not, and has to be granted it.
- **A grant**, when the connection is restricted. Two axes on purpose: the capability says a person
  may run a statement at all, the grant says through which connection. A role is a set of
  capabilities, not a list of databases, and folding the two together would mean one role per
  connection. One switch covers both surfaces — a run reaching it through a tool, and a person
  typing in the workbench: both are "querying through this connection", and two switches would be
  two answers to that question.
- **A way to find out which connections exist.** `datasource_list`, not a list in the prompt. A
  model cannot ask about a database it has never heard of, but the set changes when somebody adds a
  connection rather than when a conversation turns — so the prompt says how to ask, and the answer
  is read at the moment it is needed. It returns only what the caller may actually reach, so a run
  is never taught to call a tool that will refuse it.

## What it does not do

- **It does not keep results.** `queries` is a log of what was asked, not a cache of what came
  back. Rows from somebody else's database are the thing to keep the least of, and a results store
  is how a query history becomes a second database.
- **It does not transpile or rewrite SQL.** The statement goes to the engine as written. A
  platform that rewrites what it was asked cannot be trusted with the answer.
- **It does not bypass a restricted connection.** Not for an owner, not for an admin: the rank
  that may edit a connection is not the permission to read through it. An admin who needs access
  grants it to themselves — they have the capability to do that, and the act leaves a row saying
  they did.
- **It does not grant to a role.** A grant goes to a person or to a group, because a role already
  decides capabilities and a role grant would be a second way of writing down what
  `role_permissions` says once.

## Today

Three domain tools: `datasource_list` for the connections this conversation may reach,
`datasource_schema` for the shape of one, `datasource_query` for one statement. All three go
through the `datasources` provider, so their sections of the prompt come from the domain and not
from the harness — see `docs/tools.md`.

They are **deferred** like every other domain tool: named and one-sentence-described in the
prompt, made callable by reading their arguments once, resident for eight turns after the last
read or call. That is the right trade for a conversation about something else, and the wrong one
for a conversation doing data work only in the first turn — which is what the residency window is
for.

Every call leaves a `queries` row, with `source` saying whether it was `agent`, `user` or
`schema`. A refused statement leaves a row too.

Who may query is decided in two places: `data:datasources:query` for the capability, and
`datasource_grants` for the connections a restricted one admits. A grant goes to a person or to a
group, is read back with names rather than uuids, and replaces the whole list rather than being
added to and removed from — a page showing four names and a request saying "these four" is one
decision.

The console draws both: a switch in the connection dialog, and under it the list of people and
groups, read and written through `GET`/`PUT /api/datasources/{id}/grants`. The workbench editor for
people to write their own SQL does not exist yet; when it does, this is the switch it reads.

## Open

- Where the history is read. It is written — every statement leaves a row — but nothing draws it
  yet: not per person, not per conversation.
- Whether the workbench editor is a panel beside the conversation or a page of its own, and whether
  a statement a person typed can be handed to the agent as context.
- How a saved query becomes a dataset, and whether `dataset_ask` then replaces `datasource_query`
  for anything that has one.
