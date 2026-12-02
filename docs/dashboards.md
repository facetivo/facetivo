# Dashboards

A page of answers: several statements laid out on a grid, drawn, and narrowed by one set of filters.

## What it is

A **dashboard** is one row in `dashboards` and one `jsonb` body. It holds no rows and no results. It holds
the statements, how each is drawn, and where each sits.

| Part | What it says |
| --- | --- |
| `name`, `description`, `group_id` | what it is called, and whose space it lives in |
| `body.grid` | the grid the layout was measured on: columns, row height, gap |
| `body.panels` | the answers on the page |
| `body.filters` | the slots a reader may narrow, and the control that collects a value |
| `body.links` | a click on one panel setting one filter |

The body is stored whole rather than as a table of panels. A layout is read and written as one thing —
dragging one card moves the others — and a row per panel would make every drag a transaction over N
rows that still has to agree about what "the same layout" is. `version` is the optimistic lock.

`group_id` is context, not access: null is somebody's own dashboard, a group's dashboard is visible to its
members — the same rule `documents` and `presets` use rather than a third one invented here.

## A panel asks one of two ways

A panel is one answer, and it gets there one of two ways:

```json
{"id": "by-region", "x": 0, "y": 0, "w": 7, "h": 9,
 "dataset": "shop-orders",
 "question": {"select": [...], "group": [1]},
 "viz": {"kind": "bar", "x": "region", "series": [{"key": "orders", "type": "bar"}]}}
```

```json
{"id": "by-region", "x": 0, "y": 0, "w": 7, "h": 9,
 "sql": "SELECT region AS region, count(*) AS orders FROM \"shop-orders\" o JOIN \"paid-orders\" p ON o.id = p.id GROUP BY region",
 "viz": {"kind": "bar", "x": "region", "series": [{"key": "orders", "type": "bar"}]}}
```

Exactly one of the two is set. The difference is where the meaning comes from:

- **A declared dataset.** `dataset` is the table and `question` is the tree its fields and measures
  compile to. The declaration decides which columns
  exist, what each may be used for and what it is called — that is what makes `dataset_reach` and a
  field list possible at all.
- **A statement.** `sql` names its own datasets by slug in FROM. It is compiled and checked like any
  other statement — every dataset it names, every field it touches — but nothing is declared for it,
  so nothing but the statement says what it is.

Both return the same answer shape. `viz`, `title` and `labels` work the same way for both modes.

`viz` names the columns the drawing reads — the axis, the numbers, a second dimension a bar is split
by. Those names are what the answer carries, and they are checked when the answer arrives rather than
when the panel is saved: what a question selects is known when it runs. A name the answer does not
carry is a card that says so.

`title` and `labels` are written once or once per language. `labels` is keyed by the name the answer
carries a column under. `defaultLocale` is the language a label with no match of the reader's own
falls back to.

### What each way can do

They are not equivalent, and the difference is worth knowing before choosing:

| | declared dataset | statement |
| --- | --- | --- |
| fields offered | the declaration's, with their names and flags | the columns the answer returned |
| aggregation | chosen in the panel (`sum`, `count`, `P90`, …) | written in the statement |
| a time bucket | `grain` on the column, which every dialect knows how to round | written in the statement |
| several tables | not this way — one table per panel | `JOIN`, as many as needed |
| conditions | the panel carries them, and the dashboard narrows further | in the statement's own `WHERE` |

The fourth row is the line between the two. A chain of joins is a second way of writing a statement
— with its own rules about keys, grouping and what a joined side may return — and two ways of saying
the same thing is one way too many. A panel that needs a second table writes the statement, where the
join is read as written and the answer's columns are the names the panel draws with.

Workbench's structured endpoints are `POST /api/workbench/panels/ask` and
`POST /api/workbench/panels/compare`. Their panel carries `dataset` and `question`.
A SQL panel reads through `POST /api/workbench/datasets/ask` and compares periods through
`POST /api/workbench/panels/sql/compare`. The period comparison logic is shared.

## A filter names a column, not a dataset

```json
{"id": "reg01", "slot": {"field": "region"}, "kind": "text", "op": "eq",
 "name": {"zh": "区域", "en": "Region"}, "muted": []}
```

The value is **not** in the body. It lives in the address (`?f.reg01=us-east`), which is what makes a
dashboard with its filters set a link somebody can send and what keeps one source of truth for the dashboard's
state. `default` is a rule rather than a value — `last7d` is resolved when it is used, so a dashboard opened
next month still means a week.

A filter is offered to every panel. Whether it applies is decided where the answer is: the condition
names a column of the **answer**, and the server applies it outside the question
(`SELECT * FROM (…) AS "answer" WHERE …`). A panel whose answer does not carry that column is passed
over rather than refused — one dashboard's filter is wider than one panel by design, and a page of refusals
for a filter is not a better answer. The price of the outer layer is that a condition cannot be pushed
into an index, and that a panel is only narrowed by the columns it actually selects.

A field is a bare column name. `o.region` would be a second spelling of the same condition, and two
spellings of one identity is how a check ends up with two answers; the parser refuses a dotted name
rather than guessing which side it meant.

`muted` is an exception list, not a permission list: a panel responds because its statement reads the
column, not because it opted in.

A date filter is compared half-open — `gte` the first day, `lt` the day after the last — so a day's
worth of rows is counted once rather than at whichever end the engine rounds.

## Permission

A dashboard is not a capability. Reading a dashboard is answered by the space it lives in; drawing a panel runs
its statement, and that is checked the way every statement is: reachable datasets, declared field uses,
and a group scope when the conversation has one. A dashboard nobody may read a column of is a dashboard of
refusals, not a leak.

Nothing on a dashboard is a second way to get at data: a filter becomes a condition and is held to the same
declarations, and a drill is a condition somebody clicked into rather than a row anybody was handed.

## The workspace

A panel is made at `dashboard/:slug/explore` inside a space, and a new one opens by asking which way it
asks: **a declared dataset** or **a statement you write**. That is a decision, not a default — the
declaration is what gives a panel its field list, its names and its aggregations, and a statement
gives all of that up in exchange for saying exactly what it reads. Starting in either one would be the
platform deciding it for whoever is asking.

Both ways share the same three columns, because the three questions are the same:

- **Left**: what there is to read, under the source it comes from. The source is the head of that
  column — its name, what kind it is, and a pencil — so the fields below it are visibly its own. Over
  a dataset, its columns and measures with the flags the declaration sets. Over a statement, the
  columns the answer returned — a number to plot, anything else to name a row by. Nothing is inferred
  that a declaration would have said: there is no grain over a statement, because a grain decides how
  the engine rounds a moment.
- **Middle**: what is being asked — the levels down the side, the levels across the top, the numbers,
  and (over a dataset) the panel's own conditions — above the picture. No source row: it would be the
  same sentence the left column already heads, and it costs a line of drawing to repeat it.
- **Right**: how it is drawn.

The panel comes back at `nextRow(panels)`, six columns wide, eight rows tall, and its title defaults
to the axis and the numbers — the words somebody would have typed.

## What it does not do

- **It does not keep results.** A panel is a question; every draw asks again, through the answer cache,
  which is keyed by the question and its conditions.
- **It does not turn a statement into a tree.** A panel that carries SQL carries SQL: reading it back
  into a form would be a second opinion about a query, and the first thing that opinion would lose is
  the join somebody wrote. Editing a statement panel is editing the statement.
- **It does not own the values.** Filters live in the address; a drill lives in one reader's session and
  is deliberately not in the link.
- **It does not decide what a filter reaches.** See above: the statement decides.
