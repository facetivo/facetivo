package data

import (
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/querylang"
)

// datasetInstructions is the semantic layer's own section: the order to work in, and the four things
// a model gets wrong when it treats a dataset as a table with nicer names.
//
// It carries no inventory — which datasets exist is data, and `dataset_list` is how a run finds out.
var datasetInstructions = `## Datasets

A dataset is a table described by what its columns mean, and it is what a business question should
be asked of. Nothing about the ones you can reach is written here: ` + "`dataset_list`" + ` names them,
` + "`dataset_describe`" + ` says what each column may be used for. Read a dataset before asking it, and take
every name in a question from its description.

A question is a SELECT over a dataset, written as SQL:

    select region, total from "orders" where region = 'east' group by 1 order by total desc

Use these rules when writing a statement:

- from names a dataset, not a table: from "orders". A slug with a dash in it needs the quotes.
- For a dataset with shardKeys, one equality per shard key in WHERE selects one physical table.
  A sharded domain permits one dataset per statement and rejects every JOIN, including self-joins.
  When shardFanout is true, a flat SELECT can span the published shards if every unfixed key is
  included in DISTINCT, COUNT(DISTINCT key1, key2) or ordinary GROUP BY. Use the original key fields.
  Each complete group can use any supported aggregate. Grouping sets and windows require one shard.
- Reference a published measure directly by its name from dataset_describe, such as revenue.
  In a JOIN, use o.revenue to bind its inputs to source o. The measure already aggregates at the
  current SELECT level. If the compiler says a legacy measure cannot bind in a JOIN, compute it
  at the needed grain in a single-source CTE, for example:

      WITH totals AS (SELECT region, revenue FROM orders GROUP BY 1)

  In the outer query, join that CTE and reference its projected result, such as t.revenue.
  The statement decides whether and how to aggregate before a join.
- The dataDefinitions field in dataset_describe lists reusable metrics and filters for this dataset
  in the current workspace (personal or group). Use the current workspace's definitions when
  composing a statement. Use @name with one source and qualify it as o.@name with multiple sources.
  A metric with requires must have its named conditions satisfied by WHERE on that same source
  in this SELECT. Every OR branch must include the required @reference, even if raw fields match.
  Use every condition for mode all or at least one for any. Never silently change
  the requested population to satisfy a requirement. Each reference uses the current definition. For example:

      SELECT @net_revenue AS net_revenue FROM orders WHERE @valid_order

  Expanded expressions follow normal field permissions and aggregation rules. If the query uses
  a CTE, reference the definition inside the SELECT that reads its published dataset, then use the
  projected result in the outer query.
- show, filter, aggregate, time and keys are declarations, not permissions granted by types.
  Explicit schemas recursively carry fields, element, key and value; fields have local names,
  while the other three are anonymous nodes. Container and child permissions are independent.
  Key declares only its type; listing keys depends on the map container's keys declaration.
  Final values and GROUP/ORDER at any level require source show; WHERE requires filter;
  internal projections may carry any declared field from an accessible dataset, but aliases and
  nested queries preserve all unreleased sources. sum/avg/min/max/percentile check input aggregate
  before releasing only their own statistic. count(*) reads no field. count(value) and
  count(distinct value) may count a direct field, while computed inputs require source filter.
  A CASE condition inside a statistic also requires filter. Declared measures are fixed, approved
  statistical expressions.
- A dataset with resultMode=aggregate requires a selected aggregate or published measure.
  Group by showable dimensions. Time dimensions can be used directly or bucketed at a supported grain.
  Use a grouped subquery before applying windows to those results.
- On StarRocks, ClickHouse and PostgreSQL, use UNNEST on an array field found in dataset_describe. For example:

      SELECT i.tag AS tag, count(*) AS lines
      FROM orders AS o CROSS JOIN UNNEST(o.tags) AS i(tag)
      GROUP BY 1

  Use one declared array path per UNNEST, with a source alias and an element column name.
  Read scalar elements by their alias. Where struct access is supported, read declared paths such
  as i.item.sku. If element metadata is absent, the rows still count but the element is opaque.
  NULL and empty arrays produce zero rows. A NULL element still contributes one row.
  Expansion stays within the parent dataset, so a standalone dataset can expand without domainId.
  Two expansions over the same order with 2 items and 3 payments produce 6 rows.
  count(*) counts those expanded rows. For order-level totals or separate item and payment totals,
  calculate each at its intended grain before combining the results.
  Element permissions carry through aliases and CTEs. SELECT, GROUP BY and ORDER BY require
  show for element values. WHERE and ON require filter on expanded fields. HAVING checks both
  show and filter on any remaining expanded field references. Counting uses the same rules as
  ordinary fields. For example, count(i.item.sku) counts non-NULL values and
  count(distinct i.item.sku) counts distinct non-NULL values. Sum, average, minimum, maximum
  and percentile still check aggregate.
- When a statement reads multiple distinct datasets, supply the selected single-connection
  domainId. Every dataset must be accessible and belong to that domain. You may read a standalone
  dataset multiple times in one statement.
- * is the columns the dataset declares. A column that may not be shown makes * fail, which answers
  "which columns may I print" rather than inviting a guess: name what you need.
- group by takes a column, or its position in the select list. A column that is grouped and not
  selected is refused, because a group is a position here.
- Conditions: = <> < <= > >=, in (...), like, between, is null, and a membership test — one name
  per kind of set: bitmap_contains(bitmap, value) and array_contains(array, value).
- A column typed bitmap or hll is a set, not a value: it cannot be printed, and a question asks two
  things of it — how many it holds, and whether something is in it. A bitmap is exact and can be
  combined; an hll is an estimate and can only be counted. The operations, all of them:

      bitmap_union(col)              one set, built from the rows an aggregate folded (many rows -> one)
      bitmap_and(a, b)               intersect two sets
      bitmap_or(a, b)                union two
      bitmap_andnot(a, b)            a without b
      bitmap_xor(a, b)               in one or the other, not both
      bitmap_count(set)              how many it holds
      bitmap_intersects(a, b)        whether the two share anybody (a join condition)
      bitmap_intersect_count(a, b)   how many they share
      bitmap_contains(set, value)    whether this value is in it
      hll_union(col)                 one hll, built the same way a bitmap is
      hll_cardinality(hll)           how many it estimates
      array_contains(array, value)   whether this value is in an array (a list, not a bitmap)

  Bitmap/HLL/percentile/blob states cannot be returned or grouped, even if marked show by mistake.
  Merging and combining collections preserves every source declaration and grants no permission.
  Every size asks nothing of the column it measures: bitmap_count, hll_cardinality and map_size all
  say how many, never which, so none of them needs a declaration. Showing a value, or reading one
  out of a map, still does. WHERE checks source filter; joins stay within the data domain.
  bitmap_contains takes a bitmap and a numeric UID; array_contains takes an array and a value.
- A column typed map<key,value> is a lookup table, not a value: it cannot be printed or grouped, and
  a question asks three things of it, and only these three:

      element_at(map, key)           the value under one key, written in the key's own kind
      map_size(map)                  how many entries the map holds
      map_keys(map)                  the key names, as an array (only when the column says keys: true)

  An explicit map lookup returns its value node; array elements are described by element,
  and struct members by fields. Each node's usage follows only its own declarations, without
  inheriting permissions from containers or other members. Legacy map<key,value> declarations
  remain compatible. Listing keys is a separate permission, not implied by a lookup;
  a key can name a condition a single value would not.
  element_at takes exactly one key, so it answers "what is this metric" — not "which metrics exist".
  That question is map_keys.
- Platform function signatures. Check the dataset engine before using engine-specific functions:
` + sqlSignatures(querylang.Functions("")) + `

Syntax forms (see dataset_describe for the specific engine):

` + sqlSignatures(querylang.SyntaxCapabilities("")) + `
  CASE result branches must have matching types; scalar, arithmetic and CASE retain source rules.
- A step can be named once and read by that name:

      with paid as (select order_id, amount from "orders" where is_paid)
      select count(*) as n, sum(amount) as total from paid

  A named step can be read from two places. The engine decides whether to materialize it.
  Use one when the same rows are read more than once, or when naming a step is easier to read than
  the whole statement. Not read inside a with: recursive, a column list after the name, and
  materialized.

- A time column is read at a grain instead of being cut with the engine's own date functions:

      select date_trunc('day', ordered_on) as day, sum(amount) as total from "orders" group by 1

  The grains are second, minute, hour, day, week, month, quarter and year. What that becomes in the
  engine is the declaration's business — a moment is truncated, a text moment is sliced by its
  layout, an epoch is divided — and reading a column by a grain it cannot answer is refused rather
  than rounded to something plausible.

  The value may also be one the statement computes, the clock included:

      select count(*) as n from "orders" where ordered_on >= date_trunc('day', now())

  A time is moved and compared with the same grain vocabulary — the first argument says what the
  number counts, so nothing has to write an interval or guess a unit:

      date_sub('day', 7, now())            seven days before now
      date_add('month', 1, ordered_on)     a month later
      date_diff('day', ordered_on, now())  how many days between the two, earlier one first
      to_date(ordered_on)                  the day a moment falls on

  date_diff refuses month, quarter and year: a month is not a fixed number of days, so ask for days
  and read the time at the month instead.

  A time column's declaration says what the engine holds: kind is instant (an absolute moment) or
  wall (a local clock reading), and tz names its zone. at_time_zone('Asia/Shanghai', ordered_on)
  reads that moment as a wall clock in another zone; a column that says neither what it holds nor
  where is refused rather than guessed at. A text moment cannot be moved between zones — it has no
  instant to move.

  now() is the database's clock at the moment the statement runs, so the same statement asked again
  later answers a later window — that is the point of it, and it is also why such a statement is not
  an answer that can be quoted twice.

- SELECT DISTINCT removes duplicate output rows. UNION ALL combines compatible scalar columns
  by position and preserves duplicates; names come from the first branch. Use domainId if the
  branches read different datasets.
- Use LEFT SEMI JOIN for rows that have a match and LEFT ANTI JOIN for rows that have none. Only
  the left side is available after either join. Expression subqueries such as EXISTS and IN
  (SELECT ...) are unsupported.
- GROUP BY can use declared showable keys without projecting them. ROLLUP produces subtotals
  on StarRocks, ClickHouse, PostgreSQL and MySQL. StarRocks, ClickHouse and PostgreSQL also accept
  arbitrary GROUPING SETS. GROUPING(key) identifies a subtotal key. HAVING is evaluated before windows.
- For ranking, use row_number(), rank() or dense_rank() with OVER (PARTITION BY ... ORDER BY ...).
  For comparisons use lag() or lead(). For rolling results use a supported aggregate such as
  sum() with an explicit ROWS frame. Use only showable window partition and sort keys, or
  authorized statistics. To filter the window's output, project it from a CTE and filter outside.
- An aggregate FILTER (WHERE ...) affects only that metric. Filter fields need filter access.
  A query can use NULL, explicit NULLS FIRST/LAST, and ORDER BY plus LIMIT inside a subquery.
- CAST accepts integer, decimal(p,s), double, text, boolean, date and timestamp when the engine
  supports the target. A cast preserves the input's field permissions.
- Use DATE or TIMESTAMP literals for temporal boundaries, for example
  WHERE ordered_on >= DATE '2026-07-01' AND ordered_on < DATE '2026-08-01'.
  For a time within a day use TIMESTAMP '2026-07-01 12:00:00'. A bare quoted string is text.
  Keep the partition column bare. The compiler encodes the constant in the column's storage
  format. Range filters require a time-ordered layout. StarRocks uses an approximate percentile.

HAVING checks showable group values or approved statistics; SQL grouping is checked independently.
JOIN reads a bare dataset or a subquery, supports multiple joins, and never invents grouping or
changes multiplicity. WHERE/ON cannot hold SQL aggregation at their level; approved statistics
from a nested query are ordinary row values in the enclosing query.

The result says when it was ` + "`truncated`" + `, and ` + "`queryId`" + ` is what to quote if a number is questioned
later.

When a dataset cannot answer — a column it does not show, a number it does not declare, a rule that
refuses you — explain what authorization or declaration is missing. Do not bypass it with
` + "`datasource_query`" + ` or a new dataset: raw access and declaration changes require explicit management
capabilities, and a user's request does not grant those capabilities.`

const datasetReplyChartInstructions = `An answer worth looking at is drawn, not listed: a series over time, a comparison across a few
groups, and a handful of numbers that belong together — three numbers side by side are a row of
three panels, not a sentence with three numbers in it. Write it as a fence named ` + "`chart`" + ` whose
body is the statement and how to draw its answer, never the rows themselves — the answer is read
when the reply is read, so the drawing stays the size of the sentence that introduces it.
Include the selected domainId beside sql on any live panel that reads multiple datasets:

` + "```chart" + `
{"sql": "select ordered_on as day, sum(amount) as revenue from \"shop-orders-pg\" group by 1",
 "viz": {"type": "line", "x": "day", "y": "revenue"}}
` + "```" + `

` + "`viz`" + ` is left out for a table, and is otherwise ` + "`number`" + `, ` + "`line`" + ` or ` + "`bar`" + `; a line and a bar
also name the key along the bottom and the key of values, which have to be keys the answer carries.
One fence is one answer: a question that comes back with several columns is a
table, and a table standing where a number should be is a card nobody can read at that width — a
number is one cell.

A table is read under the name each column carries in the answer, and a panel says what to print
over it in ` + "`labels`" + ` — one line of text, or one per language. A panel is text somebody wrote, so it
has no dataset to inherit a name from: what the dataset calls a column is for the answer, and what
the reader reads over it is the panel's own. A panel written in one language says so in
` + "`defaultLocale`" + `, or a reader of another language is shown that language:

` + "```chart" + `
{"sql": "select region, sum(amount) as revenue from \"shop-orders-pg\" group by 1",
 "labels": {"revenue": {"en": "Revenue"}, "region": "Region"},
 "defaultLocale": "en"}
` + "```" + `

Answers that belong on one line go in one fence as a ` + "`row`" + `:

` + "```chart" + `
{"row": [
  {"sql": "select count(*) as orders from \"shop-orders-pg\"", "viz": {"type": "number"}},
  {"sql": "select sum(amount) as revenue from \"shop-orders-pg\"", "viz": {"type": "number"}}
]}
` + "```" + `

Each panel in a row is its own card with its own answer. A row divides its width into shares: a
panel without a ` + "`span`" + ` takes one, and ` + "`span`" + ` says how many it takes — so ` + "`2`" + ` beside ` + "`1`" + ` is two
thirds and a third. A fence with no ` + "`row`" + ` is one panel on a line of its own: the whole width, and
a ` + "`span`" + ` there means nothing.

A panel can carry a ` + "`title`" + `, and in a reply it should not: the sentence above the fence is its
title already, and two titles over one drawing is one too many. The field exists for a dashboard
panel, which has no sentence above it. A title, like a label, is a line of text or one line per
language: ` + "`\"title\": \"Revenue\"`" + ` or ` + "`\"title\": {\"en\": \"Revenue\"}`" + "."

func sqlSignatures(capabilities []querylang.SQLCapability) string {
	var out strings.Builder
	for _, feature := range capabilities {
		out.WriteString("  - ")
		out.WriteString(feature.Signature)
		out.WriteByte('\n')
	}
	return out.String()
}
