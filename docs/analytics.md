# Analytics

What people do in the product: which pages they spend time on, which questions they ask, where a
conversation stops. Read by the operator in the admin app.

Three records already exist and this is a fourth: transcript (what was said), audit (what happened),
query log (what ran). This one answers a question none of them do — how the product is used — and it
is deliberately the poorest of the four: names of things, durations, counts. No text, no results.

## Two sources, and only one of them is new

Most of what an operator wants to know, the server already knows:

| Question | Source | New work |
| --- | --- | --- |
| How many conversations, how long | `conversations` | none |
| SQL per conversation, failure rate, slowest | `queries` | none |
| Time from question to first answer | `messages` / `queries` timestamps | none |
| Who changed a dataset | `audit_events` | none |
| Which page is open, for how long | **client** | the event stream |
| Which button, which filter, which panel | **client** | the event stream |

So the event stream carries only what the server cannot see. Doubling a fact that is already stored
is how two numbers start disagreeing.

## The event

```
events(
  id           uuid primary key,
  occurred_at  timestamptz not null,   -- the client's clock, corrected on arrival
  name         text not null,          -- 'page.view', 'page.leave', 'ui.click'
  actor_id     uuid,                   -- null when the event predates a login
  session_id   uuid not null,          -- one tab's run, minted in the client
  entity       text not null,          -- 'dataset', 'conversation', 'dashboard' — not a URL
  entity_id    text not null default '', -- which one, empty for a list
  props        jsonb not null default '{}'
)
```

`props` is small and closed: a duration in milliseconds, a target name (`panel.create`), a count.
Never a statement, a message, a name of a person, or anything typed into a field. If a fact is worth
keeping verbatim it belongs in the record that already keeps it.

Indexed by `(occurred_at)`, `(name, occurred_at)`, `(entity, occurred_at)`, `(actor_id, occurred_at)`
and `(session_id)`. Append only, no updates: an event that is corrected is a second event.

**The unit is an entity, not a URL.** A path is the router's shape of the day: rename a route and
every past count becomes a different row, which reads as a change in behaviour. `dataset` plus its id
answers "which dataset was read", and stays true when the address changes. A section the client does
not name is reported as `other` — a bug worth seeing, not a string nobody queries by.

## What the client sends

One module, `track(name, props)`, flushing on a timer and on `visibilitychange`:

- `page.view` — on route change, carrying the entity the new page shows.
- `page.leave` — on route change, tab hide, and `pagehide`, `{visibleMs, capped}`.
- `ui.click` — only on named affordances (`{target: 'panel.create'}`). Not every click: a stream of
  every click is a stream nobody reads and a payload nobody wants. The names are a closed vocabulary
  of 27: shared by the client's union type and the server's table, so a target the server does not
  know is dropped on arrival rather than stored as a new spelling of an old action. The names are a closed vocabulary
  of 27: shared by the client's union type and the server's table, so a target the server does not
  know is dropped on arrival rather than stored as a new spelling of an old action.
- `api.error` — when a request fails, `{route, status}`. The server already logs the failure; this
  is the client's side of it.

The batch endpoint takes up to 50 events, answers `202`, and never fails a page: a dropped event is
better than a broken screen. The client keeps an in-memory queue plus one flush on `pagehide` via
`sendBeacon`.

### Dwell time is the hard part

A tab that is closed sends nothing; a laptop that sleeps sends nothing. So:

- **Visible time, not wall time.** A page that is open in a background tab is not being read. Leave
  accumulates only while `document.visibilityState === 'visible'`.
- **Heartbeat every 30 seconds** (`page.stay`, `{visibleMs: 30000}`), so a lost close costs at most
  one interval rather than the whole visit.
- **A dwell longer than the session timeout is not reported as dwell.** A tab left open overnight is
  one event, not fourteen hours of reading; the client caps a single leave at 30 minutes and says so
  in `props.capped`.

Anyone reading p50/p90 later has to know this: the number is "time the page was visible and the tab
was alive".

## Rollups, because a dashboard may not scan the stream

Raw events live 90 days, then are dropped (`PruneEvents`, same shape as `PruneQueries`). Everything
older is served from a daily rollup written by one job:

```
event_daily(day date, name text, entity text, events int, actors int, total_ms bigint, p90_ms int, primary key (day, name, entity))
```

The job folds each finished day once and is idempotent (`ON CONFLICT DO UPDATE`). Admin reads
`event_daily` for ranges, and the raw table only for "the last hour" and for funnels.

## The catalogue

What phase one makes readable, and where each number comes from:

| Metric | Source |
| --- | --- |
| Views per day, per entity | `event_daily` |
| Median and p90 dwell per entity | `event_daily` |
| **How many people**, per entity — `count(distinct actor_id)`, a number | `events` |
| Sessions per day, events per session | `events` (session_id) |
| Conversations per day, messages per conversation | `conversations` |
| **SQL executions per conversation** (avg, p90) | `queries` grouped by conversation |
| Failure rate per dataset and per connection | `queries` |
| Time to first answer, per conversation | first `queries.created_at` − conversation's first message |
| Conversations that never ran a query | `conversations` anti-join `queries` |
| Top failing datasets | `queries` where status = failed |

The last five need no new data at all: they are a page over tables that already exist, and they are
the ones an operator will actually ask about. The event stream is what makes the first three
possible.

## Three levels, and what belongs at each

The page answers at three grains, and an id appears at only one of them:

| Level | Question | Grain | Grant |
| --- | --- | --- | --- |
| Dashboard | which kinds of thing are read, and for how long | `entity` — no ids | `analytics:read` |
| One person | how much this person used it, and on what | their numbers per `entity` | `analytics:people` |
| Their visits | when each visit happened, which it went through | `session_id`, one row each | `analytics:sessions` |
| Sequence | what this visit did, in order | every event, ids included | `analytics:sessions` |

The person page is the aggregate behind a name; the visits behind it are detail. They are different
readings of the same events and the platform grants them separately, so "how much did this team use
the product" does not have to arrive with "when was this person at their desk".

A dashboard listing ids answers nothing an operator asked: "which dataset" is either already known
from the query log or is a question about one visit — and for that, the visit's own sequence is the
answer. `entity_id` is stored on every event precisely so the third level can show it.

Ordering a sequence is by the table's `seq`, not by `occurred_at`: two events in the same millisecond
are ordered by nothing else, and a trail that shows `page.leave` before `page.view` is wrong in the
one way a trail must not be.

## Access

`admin` only, like the query log. Two rules on top:

- **The behaviour page counts people; it does not name them.** A UV column is a number; a table of
  who did what is a different product, and this one does not have it. `actor_id` is stored because a
  distinct count needs it, and no endpoint returns it — the session list reports a visit, not a
  person.
- No event carries text a person typed. That rule is enforced where events are built, in the client
  module and in the ingest handler's allowlist of `name` values.

## Phase one

1. `events` table, `POST /api/events`, ingest allowlist, retention job.
2. `track()` in the workbench: page view/leave/stay, three named clicks.
3. One admin page: views, dwell, sessions, over `event_daily` and `events`.
4. The conversation/query metrics, which need no new data — a second page, and worth building first
   because it answers today's questions with today's tables.
