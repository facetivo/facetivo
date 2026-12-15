# Datasets

What a table means, rather than where it is.

A **dataset** describes one table or one query, including its columns, allowed operations, and
measures. A local table stores its rows in the platform. Other datasets read from a data source.

## Data domains

Data administrators publish either a **standalone dataset** or a dataset in a named data domain.
A **single-connection domain** binds to one data source. A **sharded domain** defines shared
sharding rules for its datasets. A data source can back multiple domains. Workbench and Agent
show the business domain and the datasets the reader can access.

A query over multiple distinct dataset IDs requires one shared single-connection domain, including
datasets read through CTEs, subqueries and UNION ALL branches. Sharded domains accept one dataset
per statement and reject JOIN at every level, including self-joins. Repeated references to the same
standalone dataset are allowed. External data in a query must use one physical connection.
An administrator can publish a standalone wide table,
view or virtual dataset with the business join logic already built in. For a physical dataset on
StarRocks, an administrator can choose a catalog from the connection's visible catalogs,
then select a database and a table. The connection default is also available. An external catalog and the
internal catalog can participate in the same query through one connection and domain.
The editor loads source columns when a table is selected or the administrator finishes editing source SQL.

Choose a `domainId` before composing a statement that reads multiple datasets. Every referenced
dataset must belong to the selected domain. With no domain selected, a statement can read one
dataset, including repeated references to that dataset. The shortest configured timeout applies.

Pass `domainId` alongside `sql` to `/api/workbench/datasets/ask` and Agent's `dataset_ask`. A saved
dashboard panel or a live Markdown chart fence carries `domainId` on the panel itself. The
`/api/workbench/panels/ask` endpoint reads it from `panel.domainId`. Scripted HTML documents pass it
in `facetivo.ask(sql, { domainId })`. Existing saved multi-dataset queries need an explicit domain.

In Admin writes, an omitted `domainId` creates a standalone dataset or preserves an existing
dataset's membership on update. Send `"domainId": ""` to make an existing dataset standalone.

### Domain Access and group data admission

Admin can grant Access to a user or group at the domain or dataset level. A restricted dataset
accepts either grant. A domain grant applies to datasets as they enter or leave that domain,
including new datasets. Standalone datasets use their individual Access settings.

Group managers can set **Data admission** in Workbench settings. Existing groups start with **All
accessible data**. In **Selected data only**, a dataset must be selected individually or belong to
a selected domain. Selecting a domain admits its future members as well, subject to Access. An
empty selection admits no datasets. Dataset and domain choices can be combined. Each source in a
group query, including JOINs and CTEs, must pass both checks. The group policy also applies when
reopening SQL results. A person's own workspace uses their personal Access grants.

Admin reads and replaces domain grants at `/api/admin/dataset-domains/{domainID}/grants`.
Group settings read and replace admission at `/api/workbench/groups/{groupID}/data-admission`.
Both writes use `expectedVersion` and reject stale updates. The admission settings catalog uses the
group's Access scope so an eligible dataset can be selected even when it is currently excluded.

### Agent analysis scope

The group default applies to ordinary conversations, Agents that inherit it, SQL workbenches, and
standalone dashboards. A group manager can open a saved group Agent and replace that default with a
selection of datasets and domains. Custom scope can be empty. Domains include future members only
while the group can access them. Every source still needs the group's current Dataset or Domain
Access, including JOINs, CTEs, and nested queries.

The override applies when listing datasets, reading declarations, running Agent queries, or refreshing
live charts in that conversation. Existing conversations use the Agent's current scope, and group
membership and Access are checked again on every query. If the Agent is deleted, linked conversations
keep their history, and their dataset queries are refused. Ordinary group SQL and standalone dashboards
continue to use the group default.

Group editors read and write the Agent scope at
`/api/workbench/groups/{groupID}/agents/{agentID}/data-scope`. A write carries `expectedVersion` and
`dataScope`, either `null` for inheritance or an object with `datasetIds` and `domainIds` arrays.

### Before removing legacy dataset group ownership

Dataset publication and deletion require their Admin capabilities. Workbench catalogues and queries
use each dataset's Access settings. An unrestricted dataset is available in every workspace the
reader can enter. A restricted dataset requires a grant to the reader in their personal workspace
or to the selected workspace's group. Publishing on a restricted data source requires a direct
source grant to the editor.

Before applying `20261130110000_dataset_access_uses_grants.sql`, review the affected datasets:

```sql
SELECT d.slug, d.enabled, d.restricted, d.created_by, g.name AS old_group,
       EXISTS (
         SELECT 1 FROM dataset_grants a
         WHERE a.dataset_id = d.id AND a.principal_type = 'group' AND a.principal_id = d.group_id
       ) AS old_group_has_grant,
       EXISTS (
         SELECT 1 FROM dataset_grants a
         WHERE a.dataset_id = d.id AND a.principal_type = 'user' AND a.principal_id = d.created_by
       ) AS creator_has_grant
FROM datasets d LEFT JOIN groups g ON g.id = d.group_id
WHERE d.group_id IS NOT NULL OR (d.restricted AND d.created_by IS NOT NULL)
ORDER BY d.slug;
```

Set the intended audience in Access before upgrading. In particular, review previously grouped
unrestricted datasets whose catalogue visibility should stay limited. Existing Access grants are
retained, and the migration creates no new grants. Upgrade the server and Admin console together,
since publishing no longer accepts a dataset `groupId`.

### Before upgrading from pair-based join permissions

The upgrade removes the old join flags and pair declarations. Existing datasets without a domain
become standalone. Before upgrading, review saved dashboard panels, documents and query history.
For each query that combines datasets, plan either to publish the required datasets into one domain
or to replace the query with one standalone dataset that already combines the data. Review each
domain as a whole because membership allows any pair in the domain to join. If the running version
supports domains, apply and verify those assignments before upgrading. Otherwise, apply them during
the cutover and verify the affected queries before reopening Workbench to users.

Export the old configuration before upgrading if it is needed for that review. These queries work
against the platform database before the retirement migration.

```sql
SELECT low.slug AS left_dataset, high.slug AS right_dataset
FROM dataset_relations r
JOIN datasets low ON low.id = r.low_dataset
JOIN datasets high ON high.id = r.high_dataset
ORDER BY low.slug, high.slug;

SELECT slug, datasource_id
FROM datasets
WHERE open_to_join
ORDER BY slug;
```

## Sharding

In the Admin data domain editor, select **Sharded domain** and enter the shard keys shared by
the domain. Every physical dataset in the domain must declare each key as a scalar source column
with filtering enabled. With keys `tenant_id` and `order_month`, a single-shard query supplies
`tenant_id = 42` and `order_month = '2026-12'` in its `WHERE`. Use one literal of the column's
type per key. Every statement can read at most one sharded source.

### Route directly to physical tables

In the domain editor, add the participating data sources and
logical tables. For each logical table, choose the allowed physical tables using the connection,
catalog (where supported), and database or schema. Removing a connection removes its physical tables
from every logical table's allowlist.

When publishing a dataset, select the domain and one of its logical tables. All physical tables in
the domain must use the same engine. Every physical table associated with a dataset must contain
its declared source columns with compatible types. Publishing requires access to each selected
connection.

To switch an existing domain to Facetivo routing, add a logical table matching each physical
dataset's current table name. The datasets keep their domain membership. Move virtual SQL datasets
to a single-connection domain before switching because their SQL has no logical table binding.

Provide a Starlark function using the data source slug as it appears in the allowlist.

```python
def route(table, keys):
    bucket = keys["tenant_id"] % 16
    source = {3: "orders-migrated-a"}.get(bucket, "orders-" + str(bucket))
    return {
        "datasource": source,
        "database": "sales",
        "table": table + "_" + keys["order_month"].replace("-", ""),
    }
```

For PostgreSQL, `database` is the database selected by the connection and `schema` is required. For
catalog-aware engines, include `catalog` when the allowed table uses one. Shard keys use Starlark
integers for whole numbers, floats for fractional numbers, booleans for flags, and strings for text
and temporal literals. Native Starlark built-ins include `hash()` for strings and bytes. Match the
algorithm used to place the existing rows. The route runs with a step limit and has no imports or
Facetivo host functions.

Select a logical table and use **Test route** with values such as
`{"tenant_id": 19, "order_month": "2026-12"}` to see the selected physical table. A change to the
domain routing rules updates the affected datasets' revisions. Each single-shard query resolves
one table allowed for its logical table and executes with the original filters. A route outside
that allowlist or an unavailable connection causes the query to fail.

### Read multiple shards

Enable **Allow multi-shard queries** when the allowlist covers the published dataset and each distinct
shard-key tuple lives in exactly one listed table. All listed tables must use consistent types and
equality rules for shard keys. Keep this setting off while old and new shard tables both hold the
same keys. The router still handles queries with a full literal key. Queries with remaining keys
run on all allowed tables and retain their original filters.

In a single flat `SELECT`, include every unfixed key in `DISTINCT`, `COUNT(DISTINCT ...)`, or ordinary
`GROUP BY`. For keys `tenant_id, order_month`, the following queries can run across shards.

```sql
SELECT DISTINCT tenant_id, order_month FROM orders;
SELECT COUNT(DISTINCT tenant_id, order_month) AS n FROM orders;
SELECT tenant_id, order_month, SUM(amount) AS total, AVG(amount) AS average,
       COUNT(DISTINCT user_id) AS buyers
FROM orders GROUP BY tenant_id, order_month;
SELECT tenant_id, SUM(amount) AS total FROM orders
WHERE order_month = '2026-12' GROUP BY tenant_id;
```

Facetivo concatenates distinct rows and final groups, and sums shard counts for a global distinct
count. `COUNT(DISTINCT a, b)` skips tuples with a NULL component. Each shard applies `HAVING` to its
own complete groups. `ORDER BY`, `LIMIT`, and `OFFSET` apply to the combined result. Multi-shard text
ordering uses UTF-8 byte order. Multi-shard queries reject `ROLLUP`, `CUBE`, `GROUPING SETS`, joins,
and window functions. A failure on any required shard fails the whole query.

When upgrading from the earlier middleware configuration, affected datasets are disabled.
Configure the physical tables and Starlark route on their data domain before re-enabling them.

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
- **Dimension** — may its value be displayed, grouped or sorted. This applies at every query depth:
  an internal projection does not grant permission to group by a restricted field.
- **Aggregatable** — may an approved statistical operation consume it and release a statistic.

The display, filtering and statistical permissions are independent. An internal projection may
transport any declared field in a dataset the reader can access. Its unreleased source declarations
travel through every function, alias and nested query. The surrounding WHERE, GROUP BY, ORDER BY or
final SELECT still checks the corresponding permission. An ON condition can use declared join keys
within the query's data domain. Statistical functions inside ON still check statistical permissions.

These flags are declared because the type is the engine's opinion and the permitted use is the
platform's. A numeric `status_code` may be a label, and a `varchar` date may be temporal.
A temporal column implies filterable, dimension and aggregatable. The query chooses its grain.

### Array expansion

StarRocks, ClickHouse and PostgreSQL support array expansion. It adds one query row per array
element. A declared array can contribute rows for counting even when its element type is unknown.
To use individual element values in a query, the dataset must declare their fields and permitted uses.

```sql
SELECT i.tag AS tag, count(*) AS lines
FROM orders AS o
CROSS JOIN UNNEST(o.tags) AS i(tag)
GROUP BY 1
```

Each `UNNEST` takes one declared array field and introduces an element column. Refer to scalar
elements by their alias. On dialects with struct access, use a declared path such as `i.item.sku`.
NULL and empty arrays produce zero rows.
A NULL element still takes one row.
Expansion stays within the parent dataset, including when the dataset is standalone. A join to
another dataset still requires the same data domain and physical connection.

Element permissions carry through aliases, subqueries and CTEs. `ON` and `HAVING` also check
filter permission on expanded fields. Counts and collection sizes follow the ordinary field rules.
`COUNT(*)` counts all rows after expansion.
Each additional expansion multiplies rows. The query author chooses the aggregation grain and
accounts for repeated parent values in sums and measures.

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

For an hourly integer partition, declare `2006010215`. A dashboard can filter it by a fixed date
range or a relative window such as the last 24 hours, then group and sort by hour. Relative windows
on layout and epoch columns use the declared storage time zone, or UTC if no zone is declared.

Write a typed boundary such as `partition_day >= DATE '2026-11-15'`. The compiler encodes the
constant using the column's layout or epoch unit. An integer partition stored as `YYYYMMDD` therefore
compares directly to `20261115`. The predicate leaves the column bare so the engine can prune
partitions or use its index.

For a full calendar month, include the first day and exclude the start of the next month.

```sql
SELECT COUNT(*) AS n
FROM events
WHERE partition_time >= DATE '2026-07-01'
  AND partition_time < DATE '2026-08-01'
```

`CAST('2026-07-01' AS DATE)` supplies the same boundary. A bare `'2026-07-01'` is text and
cannot be compared directly to a numeric epoch. For an epoch column declared in
`Asia/Shanghai`, the start above also equals `TIMESTAMP '2026-06-30 16:00:00+00:00'`.

Range predicates require the stored representation to sort chronologically. Layouts such as
`2006-01-02`, `20060102` and `2006-01` meet that requirement. A layout like `02/01/2006` can still be
published and used for equality with an exact boundary. Dataset SQL refuses range predicates on it.
If a boundary cannot be represented at the column's precision, the query asks for a representable
boundary. For example, a monthly partition can be compared to the first day of a month. Publish a
sortable physical column when a dataset needs chronological range filtering on other layouts.

For grouping, `date_trunc('hour', partition_time)` reads compact numeric layouts from
`2006` through `20060102150405` as calendar dates and returns a time bucket. The generated
`WHERE` still compares the stored value directly, so an hourly query can prune partitions.

## Measures

A declared measure is an administrator-approved fixed expression: `SUM(amount * fx_rate)`,
`COUNT(DISTINCT user_id)`, or `hll_cardinality(hll_union(h))`. It releases a numeric statistic and is
used by name. It cannot be grouped or aggregated again in the same SQL level. Once projected into a
subquery, its approved result is a row value of that relation and may be used by an outer query.

Admin publishes new or changed formulas in Dataset SQL expression syntax against the dataset's own
fields. A qualified reference such as `o.revenue` binds the formula's fields to `o`. Each side of a
self-join binds independently. The statement's author decides JOIN cardinality and aggregation grain.
Existing native formulas retain their single-source behavior. JOIN can bind simple legacy aggregates
on physical columns. Other native formulas need to be republished in Dataset SQL before use in a
join, or projected in a single-source CTE. Admin can select **Publish as a dataset expression** in
the Measure's details to rebind an unchanged formula. Formulas using native calculated columns can also be
evaluated in a single-source CTE when the application cannot bind their underlying SQL to an alias.

Ad-hoc sum, average, minimum, maximum and percentile operations first check the statistical
permission of their inputs. Only their own authorized sources are discharged; a sibling expression
is not authorized merely because another part of the expression computes a statistic.

Count with no argument reads no field. `COUNT(value)` and `COUNT(DISTINCT value)` applied directly to
a field retain the platform's presence-counting allowance. Counting a computed expression requires
its unreleased sources to be filterable. A CASE condition inside a statistic also requires filtering
permission. These are authorization rules, not anonymity guarantees.

Bitmap and HLL merging preserves source declarations. A bitmap returned by bitmap_union is still a
restricted collection. Its use in bitmap_contains under ON follows the query's dataset scope.
Bitmap_count and hll_cardinality still need statistical permission or a declared measure to
release a numeric result.
Opaque state values cannot be returned or grouped.

The distinction in one line: a calculated column remains governed by its declaration; a measure is
an explicitly approved statistical result.

## Data definitions

Use the **Data definitions** tab on a queryable dataset in Workbench. Definitions belong to a
workspace and a dataset. A person manages their own definitions in their personal workspace. Group
editors manage definitions in a group workspace. The same dataset can have an independent definition
with the same name in each workspace. A definition has a stable SQL name and can have display names
in multiple languages. Metrics are numeric expressions, and filters are boolean row predicates.
Each body is one Dataset SQL expression over published fields and approved Measures.

```sql
SELECT @net_revenue AS net_revenue
FROM orders
WHERE @valid_order
```

Use `o.@net_revenue` for a particular source instance when the current SELECT has multiple sources.
A reference in a CTE binds where the published dataset is actually read. The outer statement can use
the CTE's projected column by name.

The compiler expands definitions as expression nodes after authorizing source datasets and before
validating the query. Each expanded expression follows the same field, aggregation and scope rules
as an inline expression. Dataset Access, group data admission and an Agent's analysis scope are
checked at invocation, including before a cache hit. Lookups use only the current workspace.
Discover its definitions in `dataset_describe` and the Workbench SQL sidebar.

Every execution resolves the current active definition, including background Dataset SQL and saved
dashboard panels. SQL references use the name alone. Retiring a definition takes it out of discovery
and makes references to it unavailable.

### Conditions required by a workspace metric

A metric may declare `"requires": {"mode":"all","conditions":["paid_only","domestic"]}`.
Each name must resolve to an active filter on the same dataset in this workspace. Use `any` for
alternatives. An empty condition list explicitly clears the requirement. An update that omits it
keeps the current rule. A condition in use cannot be retired or changed into a metric.

Both Ask endpoints check the rows feeding each referenced metric before fetching any cached
answer. A requirement never adds a predicate. For example, `SELECT @received FROM orders WHERE
@paid_only AND country = 'CN'` satisfies a metric requiring `paid_only`. The same condition
on another alias or outside the SELECT that calculated the metric does not count. HAVING,
aggregate FILTER and CASE expressions do not restrict all input rows. Each branch of a UNION
and each period of a comparison must qualify independently.

Only named references satisfy a requirement. Inline expressions such as `paid = TRUE` can
narrow the result but cannot replace `@paid_only`, even when the definitions happen to match
today. An AND can add restrictions. Every OR branch must independently require the condition
(or an allowed alternative for `any`). Negating or wrapping a reference does not establish it.
The API returns HTTP 422
with code `metric_constraint_unsatisfied` and `error.details.violations`, including the metric,
dataset, source alias and required conditions. A missing reference points to the metric.
For a widened query, `issue` distinguishes `or`, `negated` and `predicate`. The SQL position
points to the operator or to a reference that does not filter all input rows. Line and column
are one-based and count Unicode characters. This check applies to the named metric. Dataset permissions continue to govern access to underlying fields.

## Two names, and they are not the same word

A column is called two things, and confusing them is how a platform ends up with columns named
`order_date_i18n`.

| | Name | Label |
| --- | --- | --- |
| Example | `ordered_on`, `amount` | `下单日期`, `Revenue` |
| Written by | a statement, a calculated column, a `select` alias | whoever describes the dataset |
| Read by | the engine | a person looking at a table |
| Per reader | no | yes |
| Renameable | never — a query has to mean the same thing everywhere | freely, and per language |

An answer carries **names**, never labels: the statement is written with the name, the result comes
back under the name, and the label is applied when the answer is drawn. A name is the select item's
alias — a bare column keeps its own, and anything computed (`sum(amount)`) has to say what the answer
carries it under with `as`. There is no second place for it to come from: the statement is the only
thing that says what the answer holds.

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

A header is resolved in two steps, nearest first:

1. **The panel's own labels.** `{"labels": {"revenue": {"en": "Revenue", "zh": "收入"}}}` in a chart
   fence, with `defaultLocale` naming the language a label with no line in the reader's lands on.
2. **The name itself.** Not a failure — `revenue` is a readable header — but the point at which
   nobody said anything.

There used to be a step between them: the dataset's own label for the column the name came from. It is
gone, and it went with the reason it existed. A panel holds a statement, not a dataset and a tree, so
it has no column to look a name up from — and a header that came from somewhere other than the panel
would be a second place saying what a column is called.

A panel's `title` is written the same way: one line of text, or one per language.

What is deliberately **not** localized is the dataset's own name and description. Those are a
catalogue entry: what an editor calls this table while looking for it among forty tables. A dataset
name is not printed over anybody's answer — a panel says what it is with its own title, and a
column says what it is with its label.

## Query boundary

### Query result policy

Admin configures query results separately from the list of users and groups that may access a
dataset. Existing datasets and new datasets default to **Allow detail**. Raw selections in this
mode preserve duplicates unless the query asks for `DISTINCT`.

**Aggregate only** requires an output aggregate or published Measure. The existing Dimension flag
controls what can be grouped. A time dimension can be grouped by its stored value or by a grain
supported by the query engine and its declared format. The normal field permissions still apply to
filters and aggregation. High-cardinality dimensions or combinations of dimensions can produce
single-row groups. The policy does not impose a minimum group size.

An outer query may read an approved aggregate through a CTE or subquery. Returning just its
dimensions, putting a window over raw rows or reintroducing raw rows through a join does not satisfy
the policy. Raw rows from another dataset can participate in a join followed by aggregation under
the same field permissions. A union of summaries carries an aggregate in a common output
column. Legacy native Measures with unverifiable expressions must be republished to qualify.

Dashboard filter controls use a dedicated value-list endpoint. It returns distinct values of one
showable and filterable column, with no measures or counts. An optional `q` matches a literal
substring of a text value before pagination. SQL and custom expressions are not accepted. Dataset SQL
also supports `text_contains(text, substring)`. The dashboard contains operator uses this function
so `%` and `_` match literal characters. Use SQL `LIKE` for wildcard patterns.

### Dataset SQL

Agent, Workbench SQL, dashboards, chart fences and the document bridge share the same Dataset SQL
compiler. FROM subqueries, named CTEs and JOINs accept published datasets. CTEs are bound once by the
platform; each engine decides how it runs multiple references. LEFT SEMI JOIN keeps only rows with
a match and LEFT ANTI JOIN keeps only rows without one. Columns on the lookup side are scoped to
the join condition. Expression subqueries such as EXISTS and IN (SELECT ...) are unsupported.

- `SELECT DISTINCT` checks every output field it deduplicates. `UNION ALL` preserves duplicates and
  combines compatible scalar columns by position. The first branch names the output.
- `GROUP BY` can use a published dimension outside the output. StarRocks, ClickHouse,
  PostgreSQL and MySQL support `ROLLUP`. StarRocks, ClickHouse and PostgreSQL also support arbitrary
  `GROUPING SETS`. `GROUPING(key)` distinguishes subtotal placeholders from NULLs in actual rows.
- Window functions include `ROW_NUMBER`, `RANK`, `DENSE_RANK`, `LAG`, `LEAD` and rolling
  `SUM`, `AVG`, `COUNT`, `MIN` and `MAX` with `ROWS` frames. The partition and order keys must be
  showable or approved statistics. Use an outer query to filter a value computed by a window.
- `FILTER (WHERE ...)` applies to one aggregate and checks the predicate fields as filters.
  `NULL`, `IS DISTINCT FROM`, `NULLS FIRST/LAST` and a subquery's own `ORDER BY` and `LIMIT` are
  available. `LIMIT 0` returns columns and zero rows.
- `CAST` converts supported scalar types and preserves their field declarations. `arg_min` and
  `arg_max` return a showable value under a showable key on StarRocks, ClickHouse and
  PostgreSQL. Add a unique key when selecting a tied row through a window.
- Division returns a fractional number. A missing side of a left join yields NULL. `COUNT` remains
  zero on empty input, and the other basic numeric aggregates yield NULL. `length` counts
  characters. StarRocks uses an approximate percentile.
- Each output needs a unique column name. On ClickHouse, an output alias can reuse an input name
  only when both refer to the same value.
- In-process datasets support direct row reads, predicates, DISTINCT and a whole-table COUNT(*).
  In Aggregate only mode they can also group COUNT(*) by scalar dimensions. Time bucketing
  and other aggregates require a database connection.

### Narrowing a statement without rewriting it

A question arrives one of two ways, and either may carry conditions.

By **statement** — what a fence writes, and what a page hands over:

```json
{"sql": "SELECT region AS region, count(*) AS orders FROM \"shop-orders\" GROUP BY region",
 "filters": [{"field": "region", "op": "eq", "values": ["us-east"]}]}
```

By **dataset and question** — the semantic layer's own form, where the declaration says which columns
exist and what each may be used for:

```json
{"dataset": "shop-orders",
 "question": {"select": [...], "group": [1]},
 "filters": [{"field": "region", "op": "eq", "values": ["us-east"]}]}
```

Exactly one of `sql` and `dataset` is set: a request carrying both is two answers, and the endpoint
refuses it. A `from.dataset` written inside the question is replaced by `dataset` rather than believed
— two opinions about which dataset this is, is one too many.

Each entry names a column — a bare name, never a path — an operation (`eq`, `ne`, `in`, `not_in`,
`contains`, `gte`, `gt`, `lte`, `lt`) and its values. A dotted name is refused rather than resolved:
`o.region` would be a second spelling of the same condition, and two spellings of one identity is how a
check ends up with two answers.

The column named is a column **of the answer**, not of the table the answer read. A condition is
applied by wrapping the question in one more layer — `SELECT * FROM (<the question>) AS "answer" WHERE …`
— so a flat question, a grouped one and one built out of subqueries all behave the same way, and a
number the question computed (`orders`) is as narrowable as a column it grouped by (`region`). The
literal is written from the answer column's type; nothing about the source declaration is consulted.

Two consequences worth knowing. The condition runs **after** the question, so it cannot be pushed into
an index — a large table is scanned and then filtered. And a name the answer does not carry is
**passed over**, not refused: a dashboard's filter is wider than one panel by design, and a picture whose
answer has no `region` column is a picture the condition has nothing to say about. Select the column
(under that name) if a panel should be narrowed by it.

Two rules follow from that and they are worth stating because they look like leniency:

- A field no source of this statement reads is **skipped**, not refused. One dashboard filter is wider
  than one panel by design — a panel that does not read the column is a panel the filter has nothing
  to say about — and a page of twenty refusals for one filter is not a better answer.
- A field that exists and may not be compared is **refused**. Dropping the condition instead would
  return rows nobody narrowed and look like a filtered answer.

A filter never names a dataset, only a column. A dashboard's "which region" reaches every panel whose
statement reads that column; see `dashboards.md`.

### Trusted access context

`dataset_list`, `dataset_describe` and `dataset_ask` use the same `GroupID` from the server-side
conversation runtime. `dataset_ask` accepts a domain ID, while the runtime supplies the group.
Direct SQL requests may name a group via `groupId`. The server checks that the reader can access
the group and each referenced dataset before running the query or looking up a cached answer.

An empty group uses the reader's personal space. A named group uses that group's grants. Every
FROM, JOIN and nested source uses the same authorization context. A selected domain further
restricts which datasets the query can reference. The compiled query and cache use the authorized
dataset declarations from that request.

Only administrators or roles explicitly granted the corresponding management capabilities may
submit raw data-source SQL, preview arbitrary sources, or create and change dataset declarations.
An ordinary reader cannot approve a new measure or relabel a restricted field by creating a personal
dataset. Connection grants remain an additional boundary for raw access.

Checks run before every cache read. Cache identity includes the checked query, compiler version,
connection identity/version and every dataset identity/version. Star expansion, authorization and
compilation share one authorized declaration snapshot.

The implemented checks prevent unauthorized value/field use through expression wrapping or nested
aliases. Small-cohort inference, repeated-query differencing and timing/error side channels are not
an anonymity guarantee provided by these field permissions. Regression tests check the implementation;
they are not a proof of noninterference for unrestricted SQL.

## What it is not

- Not a copy of the data. An answer is kept for as long as its lifetime says, but that is an
  answer, not the table.
- Not a place where read-only is enforced. That is the connection's account; see `query.md`.
- Not a table builder. It describes; `dataset_ask` runs the statement it is given, and a drawing reads
  the answer.
