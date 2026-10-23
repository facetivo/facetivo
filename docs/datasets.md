# Datasets

What a table means, rather than where it is.

A **dataset** is one table or one query, described well enough to be asked about: its columns, what
each of them can do, and the measures computed from them. It does not hold rows. The connection it
belongs to does.

## Columns

A column is either a fact about the source or a value the dataset computes.

| | Source column | Calculated column |
| --- | --- | --- |
| Comes from | the table, or the query's projection | an expression written here |
| Name and type | the source's, and not editable | yours |
| Evaluated | as stored | per row |

The flags are what the dataset says about a column, and each answers a different question:

- **Temporal** — is a point in time.
- **Filterable** — may a question carry a condition on it.
- **Dimension** — may its own value appear in the result. Not "may I group by it": every column may
  be grouped by, and that is a query's decision. The question is whether the value is an answer,
  which an id or an amount is not.
- **Aggregatable** — may a measure sum, count or average it.

They are stored rather than inferred, because the type is the engine's opinion and these are the
platform's: a numeric `status_code` is not a quantity, and a `varchar` date is still a date.

A time implies the other three, and the platform says so rather than asking: a point in time is
filtered by, shown raw and aggregated (min, max) as a matter of course. What varies between queries
is the grain it is bucketed into, and that is chosen per query.

## Time stored in something that is not a time

A column's type answers "is this a time" when it can. It cannot for the shapes that are common in
warehouses and in data copied from an API: `varchar` holding `'2026-10-21'`, `bigint` holding an
epoch, `int` holding `20261021`. There the flag is a **declaration**, and a declaration has to say
how the value is stored. Three fields, because the question has three parts:

| Field | Values | When |
| --- | --- | --- |
| `time_kind` | `layout`, `epoch` | only when the type does not say "time" |
| `time_layout` | a Go layout, as written: `2006-01-02`, `20060102`, `2006-01-02 15:04:05` | `layout` |
| `time_epoch_unit` | `s`, `ms`, `us`, `ns` | `epoch` |

The layout is a **Go layout** rather than a vocabulary of tokens: `20060102` is written the way the
value looks, so declaring a column needs no second language. The same field covers a string column
and an integer one — `20060102` on a `varchar` is a string of that shape, on a `bigint` it is the
number with those digits.

**The direction of conversion is the whole point.** A filter on such a column is written in the
column's own shape — `day >= '2026-09-01' AND day < '2026-10-01'`, `yyyymmdd BETWEEN 20260901 AND
20260930` — never `cast(day as timestamp) > …`. A cast in a predicate is a function of the column,
and a function of the column cannot use an index on it: on practically every engine that turns a
range scan into a full scan. Comparing the column to a constant in its own representation keeps the
predicate sargable.

That only holds when the layout's fields run in time order, because the comparison is a string or
number comparison:

- `2006-01-02`, `20060102`, `2006-01` — the order of the text is the order of the dates.
- `02/01/2006`, `03-2006`, `15:04:05 2006-01-02` — it is not: `'31/12/2026'` sorts after
  `'01/01/2027'`, so **a range filter returns the wrong rows**. Not a slow query — a wrong answer:
  `BETWEEN '01/01/2026' AND '31/12/2026'` compares the day part first and picks up every January
  the table ever had. Ordering by the column is wrong for the same reason, and so is `min`/`max`.

The platform **warns and accepts**. A layout whose fields are out of order says what breaks —
wrong rows out of a range filter, and an index that cannot be used even if the comparison were
right — and suggests doing the conversion once in a calculated column instead of in every
predicate. It does not refuse the layout: the person may be answering a question the platform does
not know about, and a rule that blocks a legitimate schema is worse than a warning nobody had to
obey.

Grouping by a grain is the one place an expression is unavoidable — `substr(day, 1, 7)` for a month
of a `YYYY-MM-DD` string, `yyyymmdd / 100` for a month of an integer. That is accepted because it
sits in `SELECT` and `GROUP BY`, where no index was going to help anyway. Putting it in `WHERE`
would be the mistake this section exists to prevent.

## Measures

A measure aggregates: `SUM(amount * fx_rate)`, `COUNT(DISTINCT user_id)`. It is evaluated per group
and its value is a number, so it has none of the four flags — a measure cannot be grouped by,
filtered on as a dimension, or used as the column of another measure.

The distinction in one line: a calculated column is a value per row and remains a column; a measure
is a value per group and is an answer.

## Two names, and they are not the same word

A column is called two things, and confusing them is how a platform ends up with columns named
`order_date_i18n`.

| | Name | Label |
| --- | --- | --- |
| Example | `ordered_on`, `amount` | `下单日期`, `Revenue` |
| Written by | a question, an expression, a `select` key | whoever describes the dataset |
| Read by | the engine | a person looking at a table |
| Per reader | no | yes |
| Renameable | never — a query has to mean the same thing everywhere | freely, and per language |

An answer carries **keys**, never labels: the SQL is written with the name, the result comes back
under the name, and the label is applied when the answer is drawn. A key is a `select` entry's
`key`, which defaults to the column's own name — so a question that selects a column writes no name
at all, and one that computes a value (`sum(amount)`) has to say what the answer carries it under.

A label is a map keyed by interface language, the same set an agent's name is keyed by. A dataset
also says which language its labels are written in (`default_locale`), and that is where a reader
whose language has none lands — a real language rather than a `*` bucket, and one somebody can see
and change.

A column's **description** is written the same way — `{"en": "The line total, before tax.", "zh":
"每行金额，税前。"}` — because it is the same kind of thing as a label: text somebody authored for a
reader. One shape for both fields, so there is one rule to learn rather than one per field. It is
also why the editor switches language once, above the two fields, rather than carrying a language
per field: a name and a description are two spellings of the same content.

An answer is drawn with labels only, so a description never reaches a chart. It reaches a reader in
the editor, and a model through `dataset_describe` — which resolves it to **one** language, the
dataset's default language, or whatever is written if that one is empty, because a model reads one.

A header is resolved in three steps, nearest first:

1. **The panel's own labels.** `{"labels": {"revenue": {"en": "Revenue", "zh": "收入"}}}` in a chart
   fence. This is what a computed key has, and the only thing it can have: the dataset has no column
   to ask.
2. **The dataset's label** for the column or measure the key came from, in the reader's language,
   then the dataset's content language.
3. **The key itself.** Not a failure — `revenue` is a readable header — but the point at which
   nobody said anything.

A panel's `title` is written the same way: one line of text, or one per language.

What is deliberately **not** localized is the dataset's own name and description. Those are a
catalogue entry: what an editor calls this table while looking for it among forty tables. A dataset
name is not printed over anybody's answer — a panel says what it is with its own title, and a
column says what it is with its label.

## Ranges

A question asked over a window, one bucket at a time.

```
{"select": [{"expr": {"kind": "slice", "name": "ordered_on", "grain": "day"}, "key": "day"},
            {"expr": {"kind": "column", "name": "orders"}, "key": "n"}],
 "group": [1],
 "range": {"from": "2026-09-01", "to": "2026-10-01"}}
```

`slice` is the axis: a column read at a grain and, unlike a `column` that carries one, a statement
that *this* is what a window narrows. It is a kind of its own because the platform must not guess —
a grain says how a value is read, and only the question knows whether that value is also what the
range is cut along.

Three things follow, and they are the whole design:

- **The slice grain is the group grain.** A bucket is computed whole inside its own slice, so `avg`,
  `percentile`, `count_distinct` and any measure written as an expression come out right without
  saying how they decompose. Cutting finer than the grouping would need that declaration, and would
  still be wrong for the measures that cannot have one.
- **A bucket the clock has left behind is kept.** It is read once, stored with the moment it was
  read, and reused while the question still means the same thing. The bucket the clock is inside is
  read on every request, which is what a window that grows costs: one query, not the window again.
- **The window sits beside the question, not inside it.** Inside, every day would be a different
  question and nothing computed yesterday could be reused.

What a kept bucket is filed under is the question *and* the definitions it resolved against — every
dataset it read, at its version. A measure edited last week means the buckets computed before that
answered a question that no longer exists, and they are unreachable rather than quietly wrong.

Each bucket also says when it was read, so a series drawn from a mix of yesterday's and this
morning's buckets can date itself honestly instead of stamping the whole line with one moment.

The zone cuts **slices**, not buckets. A bucket is `date_trunc` on a column: the source computes it,
and no window can change what it returns. What a window decides is where one slice ends and the next
begins, and therefore which rows each one reads. So `zone` says two things and only two — the boundary
a slice starts and ends on, and the instant a bucket's value stands for once it comes back: the
instant a stored slice is filed under, and the one a bucket reports as its start.

`2026-09-01` in `+08:00` is such a boundary. `2026-09-01T00:00:00+08:00` without a zone is not, because
the window is then being cut in UTC and that instant is sixteen hours into the day before; both ends
are checked, and a refusal names the boundary that was meant.

Because the bucket belongs to the source, the zone cannot convert anything. A day in a column of wall
clock time *is* that day — on such a column the zone changes no rows at all, the same dates are read
either way, and `+08:00` only decides which instant each day stands for. A column that counts an epoch
is an instant, and its day is whatever the connection's session reads it in, so asking for another
zone there is refused rather than relabelled into eight hours of somebody else's day.

Two zones therefore store the same rows twice, and that is deliberate rather than an oversight: they
are two claims about which days the numbers belong to, and deciding that the claims are the same would
be a semantic judgement the platform does not make. A window cut at the same offset — `+08:00` and
`Asia/Shanghai` on the same day — is one frame and shares its buckets.

The same rule decides how a bound is written: a date for a date column, the text a text column
writes, a count for one that counts. A timestamp compared against a text column is a string
comparison that is right by luck.

Refused, because each of them would be a wrong number rather than a slow one: a window cut by less
than an hour, a window longer than four hundred buckets, a question that also sorts or limits, and a
source whose own `date_trunc` puts a bucket somewhere other than the window asked for.

## What it is not

- Not a copy of the data. A bucket of a range is kept, but that is an answer, not the table.
- Not a place where read-only is enforced. That is the connection's account; see `query.md`.
- Not a table builder. It describes; `dataset_ask` writes the SQL, and a drawing reads the answer.
