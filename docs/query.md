# Query

## SQL workbenches

The Admin datasource page opens a SQL editor with the connection's schemas, tables and columns.
**Run** uses the selection or the statement at the cursor. PostgreSQL also offers **Run script**,
which sends the editor contents to one native session. The Results pane presents each completed
table or command in execution order, including headers for empty tables. If a statement fails,
its error appears in its own result tab and any earlier responses remain available. Transaction
outcome and whether later statements ran follow the engine's rules. Other
engines currently offer **Run** for the selection or current statement.

The Workbench SQL catalogue lists standalone datasets and datasets in the selected domain in
separate scopes. Opening SQL from a domain dataset starts in its domain.
The Workbench Dataset editor accepts one query in the platform's SQL dialect. Without a data domain
it can read a single published dataset, including a standalone dataset. With a domain, it can read
and join datasets in that domain on its one physical connection. The same semantic checks and
dataset access rules as Ask apply. Each submission executes afresh and has its own result.

| Operation | Admin | Workbench |
| --- | --- | --- |
| Submit | `POST /api/admin/datasources/{id}/sql/runs` | `POST /api/workbench/datasets/sql/runs` |
| List, status, cancel, paged rows | `/api/admin/sql/runs` | `/api/workbench/sql/runs` |

Submit includes a client-generated UUID `submitKey` and returns HTTP 202 with a run ID. Repeating a
submission with the same key and inputs returns that run. Poll `GET /sql/runs/{id}` on the
corresponding surface. Read result rows at `GET /sql/runs/{id}/results/{position}?offset=0&limit=100`
and request cancellation at `POST /sql/runs/{id}/cancel`. A result has a zero-based position and
a kind of `table`, `command`, or `error`. Error details are in the run response beside the result's
position. Table rows can be read as soon as their result appears. Run history belongs to the submitting user and can be
reopened after leaving the editor. Stored previews are available for one hour after the run ends.
The server checks access again when serving results.

Previews retain up to 2,000 rows and 2 MiB per result, with a total of 32 table or command previews
and 4 MiB per run. A statement error can still be viewed after the preview limit is reached.
Connection administrators can set concurrency, queue timeout and execution timeout for the two
workbenches. The default execution timeout is 30 seconds for PostgreSQL and MySQL and 30 minutes
for StarRocks and ClickHouse. A tighter dataset timeout still applies. StarRocks 3.4 and
later support cancellation by query ID. A worker whose lease expires leaves the run interrupted
and does not replay its SQL.

### Temporary dataset queries

`POST /api/workbench/dataset-queries` registers a single dataset SELECT with `sql`,
`submitKey`, and optional `groupId`, `domainId`, and `maxRows`. It returns 202 with
`{ runId }`. `GET /api/workbench/dataset-queries/{runId}` returns the status and the
answer or error once the query finishes. `DELETE` on the same URL releases the finished
job and its result. The owner can retry retrieval until release or ten minutes after
completion. `dataset_query_runs` holds the temporary registration and its single answer.
The SQL editor stores submissions and result sets in `sql_runs` and `sql_run_results`.
Both queues share workers and connection limits. Query auditing still applies.

One statement against a database the platform does not own, and what it cost.

## What it is

A **query** is one statement, one connection, one answer. It is not a dataset, not a saved report,
and not a transaction: the platform opens a connection it already had, asks one question, reads at
most a page of the answer, and records that it happened.

These callers share the synchronous execution path.

| Caller | Rows | Asked by |
| --- | --- | --- |
| `datasource_query`, the domain tool | 50 | the model, on somebody's behalf |
| `datasource_schema`, the domain tool | 200 | the model, before it writes a statement |
| the legacy synchronous Admin query endpoint | a page | an API client |
| a dataset's saved SQL, later | a page | whoever is reading the dataset |

## What it owns

- **The limits.** Rows are capped and the cap is *reported*: the answer says `truncated: true`
  when more existed, because a page of rows that does not say it was cut is how somebody reports
  a table with fifty rows in it. The wall clock is a context deadline, not a statement timeout —
  the drivers agree on cancelling a context and disagree on everything else.
- **The dialect.** `datasource_schema` answers "what tables are there" and "what columns does
  this one have" in whatever dialect is on the other end: `information_schema` for Postgres,
  MySQL and StarRocks, `system.tables` and `system.columns` for ClickHouse. It belongs
  here rather than in the prompt because a model left to write those queries from memory writes
  the wrong one, and a wrong guess costs a turn. A table name is checked against a shape and
  quoted, never concatenated as written.
- **The record.** Every statement is written down before it runs, with who asked, in which
  conversation, and with what result. A statement the engine refused is recorded too: "it tried to
  run `DELETE`" is exactly what an audit wants to see.

## What it needs

- A **datasource**: `datasources` holds where it points and the sealed password, `internal/datasource`
  holds the driver, the dialect and the pool.
- **An account that may only read.** `GRANT SELECT` and nothing else. Read-only is the database's
  own privilege system, and a statement it refuses comes back as its refusal.
- **Management capability** for raw SQL, arbitrary-source preview and introspection:
  `data:datasources:update`. Ordinary dataset readers cannot reach raw rows by switching tools.
- **A connection grant**, in addition to capability, when the connection is restricted. Grants go
  to a person or a group and select which databases that manager may read. An unrestricted connection
  does not remove the management capability check. Tool and direct-service paths use the same gate.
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

Raw querying requires data-source management capability, then `datasource_grants` when restricted.
Dataset readers instead use the checked dataset compiler, which validates reachable datasets and
field uses before rendering SQL; it never hands arbitrary text to the raw connection path.
A grant goes to a person or group, is read back with names rather than UUIDs, and replaces the whole
list rather than being added to and removed from — a page showing four names and a request saying
"these four" is one decision.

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

## Dataset compiler and language extensions

Structured dashboard panels use `/api/workbench/panels/ask` and submit a `domain.Question`.
SQL callers use `/api/workbench/datasets/ask`, the SQL workbench run endpoints, or Agent's
`dataset_ask` tool. The SQL entry parses the statement. Both entries meet at semantic binding
against the authorized Dataset declarations. The SQL workbench retains its query run lifecycle.

1. `platform/sqlparse` handles SQL grammar, normalization and scope definition expansion.
2. `business/data/queryscope` collects the authorized dataset declarations and verifies domain and
   connection membership. `business/data/compiler` resolves names, function types, field lineage,
   grouping, and the published dataset result policy.
3. `platform/queryplan` holds the bound plan and rewrites typed time boundaries into the declared
   storage representation. The partition field stays bare. All relative boundaries in one plan
   share a clock.
4. `platform/dialect` lowers the plan into engine SQL. `business/data/localquery` runs the
   same rewritten plan over in-process tables.

Register an ordinary function in `platform/querylang/functions.go`. The entry declares its
signature, types, aggregate behavior, lineage policy and allowed modifiers. Portable calls use
the standard SQL writer. Add a dialect implementation when the engine spelling or semantics
requires one, and a local evaluator only when the function should run on in-process tables.
The Agent's language guide and Workbench SQL completion read the same registry.

Query forms with their own grammar or row behavior, including CTEs, grouping sets, windows,
and array expansion, use explicit nodes and dedicated validation. Their capability descriptions
live in `platform/querylang/features.go`. Admin Datasource SQL uses `business/data/sources`.
The worker, policies, and results for both SQL workbenches live in `business/data/sqlruns`.
