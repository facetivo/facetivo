package data

import (
	"context"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// datasetListIn takes no arguments. Which datasets exist is data rather than instruction — the
// prompt is the same for every deployment and every person — and a list narrowed by a guess hides
// the one that was needed.
type datasetListIn struct{}

// datasetBrief is what picking one takes: the slug to name it by, what it is for, and how much is in
// it. Not the kind or the connection — a question may name neither, and a list that carries them is
// a list a model copies back into `from` as though the question had to repeat them.
type datasetBrief struct {
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ColumnCount  int    `json:"columnCount"`
	MeasureCount int    `json:"measureCount"`
}

func briefOf(one domain.DatasetSummary) datasetBrief {
	return datasetBrief{
		Slug:         one.Slug,
		Name:         one.Name,
		Description:  one.Description,
		ColumnCount:  one.ColumnCount,
		MeasureCount: one.MeasureCount,
	}
}

// NewDatasetListTool is where a run over the semantic layer starts: what there is to ask, under the
// slugs every other dataset tool takes.
func NewDatasetListTool(datasets *DatasetService) tooling.Tool {
	return tooling.Define("dataset_list",
		"List the datasets this conversation may ask: a slug to call each one by, what it is for, and "+
			"how many columns and numbers it declares. A dataset is a table described by what its "+
			"columns mean, and a business question should be asked of one rather than of a table.",
		func(ctx context.Context, in datasetListIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			if err := datasets.requireQueryGroup(ctx, rt.Actor, rt.GroupID); err != nil {
				return nil, err
			}
			items, err := datasets.Reachable(ctx, rt.Actor, rt.GroupID)
			if err != nil {
				return nil, err
			}
			listed := make([]datasetBrief, 0, len(items))
			for _, one := range items {
				listed = append(listed, briefOf(one))
			}
			return map[string]any{"datasets": listed}, nil
		},
		tooling.Appearance{Icon: "schema"})
}

// datasetDescribeIn is one look at one dataset.
type datasetDescribeIn struct {
	Dataset string `json:"dataset" desc:"The slug of a dataset, as dataset_list returned it."`
}

// datasetShape is what a question author is told about a dataset: the meaning of its columns and the
// numbers it declares.
//
// Not the dataset itself. Where the rows live — a table, a statement — is not something a question
// may name, and handing it over would invite a question to reason about storage instead of meaning.
type datasetShape struct {
	Slug        string         `json:"slug"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Columns     []columnShape  `json:"columns"`
	Measures    []measureShape `json:"measures"`
	// DefaultLocale is the language the labels are written in, which is what a reader falls back to
	// when their own language has none. A drawing needs it for the same reason a reader does.
	DefaultLocale string `json:"defaultLocale"`
	Engine        string `json:"engine"`
	// EngineNotes is what that engine does differently, said once, next to the columns it applies to.
	EngineNotes string `json:"engineNotes,omitempty"`
}

// columnShape says what a column may be used for, in the words of the thing a question does with it.
type columnShape struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Show governs display/group/order; Filter, Aggregate and Join govern WHERE, statistics and ON.
	// Internal projections need no Show or Join, but preserve source declarations across layers.
	Show      bool `json:"show"`
	Filter    bool `json:"filter"`
	Aggregate bool `json:"aggregate"`
	Join      bool `json:"join"`
	Time      bool `json:"time"`
	// Keys is whether this map's key names may be read. Said only when true: it is a permission of
	// its own, so a map without it can still be looked up by key.
	Keys        bool   `json:"keys,omitempty"`
	Description string `json:"description,omitempty"`
	// Labels is the display name per language. A question is written with `name`; a table is read
	// under `labels`, and a panel that wants neither says so with its own label.
	Labels map[string]string `json:"labels,omitempty"`
	Tags   []string          `json:"tags,omitempty"`
}

// measureShape is a number the dataset declares, already aggregated.
type measureShape struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
}

// oneDescription is the description a question works from. A model reads one language, so the map
// is resolved before it is handed over: the dataset's default language, then whatever is written if
// that one is empty. Sending the map would invite a question to answer in both.
func oneDescription(text map[string]string, defaultLocale string) string {
	if value := domain.LocalizedText(text, defaultLocale, defaultLocale); value != "" {
		return value
	}
	for _, locale := range domain.ContentLocales {
		if value := text[locale]; value != "" {
			return value
		}
	}
	return ""
}

func shapeOf(item *domain.Dataset) datasetShape {
	shape := datasetShape{
		Slug:          item.Slug,
		Name:          item.Name,
		Description:   item.Description,
		DefaultLocale: item.DefaultLocale,
		Engine:        item.SourceEngine,
		EngineNotes:   datasource.Notes(datasource.Engine(item.SourceEngine)),
		Columns:       make([]columnShape, 0, len(item.Columns)),
		Measures:      make([]measureShape, 0, len(item.Measures)),
	}
	for _, column := range item.Columns {
		shape.Columns = append(shape.Columns, columnShape{
			Name:        column.Name,
			Type:        column.DataType,
			Show:        column.Dimension,
			Filter:      column.Filterable,
			Aggregate:   column.Aggregatable,
			Join:        column.Joinable,
			Time:        column.Temporal,
			Keys:        column.AllowMapKeys,
			Description: oneDescription(column.Description, item.DefaultLocale),
			Labels:      column.Labels,
			Tags:        column.Tags,
		})
	}
	for _, measure := range item.Measures {
		shape.Measures = append(shape.Measures, measureShape{
			Name:        measure.Name,
			Description: oneDescription(measure.Description, item.DefaultLocale),
			Labels:      measure.Labels,
			Tags:        measure.Tags,
		})
	}
	return shape
}

// Shape is one dataset as a question author sees it — what `dataset_describe` tells a run, and what
// a drawing reads to put a name over a column.
//
// Addressed by slug rather than by id because that is what the caller has: a chart fence names a
// dataset by slug, and the id is a row's address rather than a name. The same two checks apply —
// the capability to ask datasets, and reach — so this cannot become a way of reading the description
// of a dataset the question would refuse.
func (s *DatasetService) Shape(ctx context.Context, actor *domain.User,
	slug, groupID string) (datasetShape, error) {
	if err := s.requireQueryGroup(ctx, actor, groupID); err != nil {
		return datasetShape{}, err
	}
	item, err := s.loadDataset(ctx, actor, slug, groupID)
	if err != nil {
		return datasetShape{}, err
	}
	return shapeOf(item), nil
}

// NewDatasetDescribeTool is how a run learns what it may do with a dataset. Asking a dataset without
// reading it first is how a model selects a column the dataset does not show, or aggregates one it
// does not allow — refusals that read as the platform being difficult rather than as a question that
// was never going to work.
func NewDatasetDescribeTool(datasets *DatasetService) tooling.Tool {
	return tooling.Define("dataset_describe",
		"Describe one dataset: every column with what it may be used for (shown in an answer, named "+
			"in a condition, aggregated, read at a grain) and the numbers it declares. Read this "+
			"before asking a dataset anything. Take every name in a question from here.",
		func(ctx context.Context, in datasetDescribeIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			return datasets.Shape(ctx, rt.Actor, in.Dataset, rt.GroupID)
		},
		tooling.Appearance{Icon: "schema", Summary: []string{"dataset"}})
}

// NewDatasetAskTool answers one question about one dataset, written as SQL.
//
// The statement is the platform's SQL rather than the database's: `from` names a dataset, `*` means
// the columns that dataset declares, and a measure is used by name instead of being aggregated again.
// That is why the dataset is read first — every name in the statement has to come from it.
func NewDatasetAskTool(datasets *DatasetService) tooling.Tool {
	return tooling.Define("dataset_ask",
		"Ask one dataset a question, written as SQL. Read the dataset first with dataset_describe: "+
			"every name in the statement — column or measure — has to come from it. The statement is "+
			"the platform's SQL, not the database's: from names a dataset, * means the columns the "+
			"dataset declares, a declared measure is used by its own name rather than aggregated "+
			"again, `with` names a step the statement then reads by that name, and a column typed "+
			"bitmap is a set: build it with bitmap_union, combine two with "+
			"bitmap_and, bitmap_or, bitmap_andnot or bitmap_xor, size it with bitmap_count, "+
			"ask about a member with bitmap_contains (or array_contains, for an array); a column typed "+
			"map<key,value> is a lookup table: element_at(map, key) for the value under one key, "+
			"map_size(map) for how many it holds, and map_keys(map) for the names when the column says "+
			"keys: true. Returns the columns, the rows, "+
			"and whether there were more. A refusal names the line and column of the statement, or "+
			"the path in the question it was read into; read it and say what it says.",
		func(ctx context.Context, in askInput) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			return datasets.AskSQL(ctx, rt.Actor, rt.GroupID, in.SQL)
		},
		// The slug is the call's subject in a list of calls; the statement is a paragraph nobody
		// reads at a glance.
		tooling.Appearance{Icon: "schema", Summary: []string{"sql"}})
}

// askInput is one statement. There is no second input: a window, a filter, a grouping are all in the
// text, which is the point of taking text.
type askInput struct {
	SQL string `json:"sql" desc:"One SELECT over a dataset, in the platform's SQL."`
}

// datasetInstructions is the semantic layer's own section: the order to work in, and the four things
// a model gets wrong when it treats a dataset as a table with nicer names.
//
// It carries no inventory — which datasets exist is data, and `dataset_list` is how a run finds out.
const datasetInstructions = `## Datasets

A dataset is a table described by what its columns mean, and it is what a business question should
be asked of. Nothing about the ones you can reach is written here: ` + "`dataset_list`" + ` names them,
` + "`dataset_describe`" + ` says what each column may be used for. Read a dataset before asking it, and take
every name in a question from its description.

A question is a SELECT over a dataset, written as SQL:

    select region, total from "orders" where region = 'east' group by 1 order by total desc

What that statement is not, and each of these is refused rather than guessed at:

- from names a dataset, not a table: from "orders". A slug with a dash in it needs the quotes.
- A measure is a name, not an expression: total, never sum(total). What it is made of is the
  dataset's business. Every name — column or measure — comes from dataset_describe.
- show, filter, aggregate and join are independent administrator declarations, not type properties.
  Final values and GROUP/ORDER at any depth need source show; WHERE needs filter; ON needs join.
  Internal projections may carry any declared field from an accessible dataset, but aliases and
  nested queries preserve all unreleased sources. sum/avg/min/max/percentile check input aggregate
  before releasing only their own statistic. count(*) reads no field; direct count/count_distinct
  may count presence, while computed inputs require source filter. A CASE condition inside a
  statistic also requires filter. Declared measures are fixed, approved statistical expressions.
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
      bitmap_contains(set, value)    whether this value is in it
      hll_union(col)                 one hll, built the same way a bitmap is
      hll_cardinality(hll)           how many it estimates
      array_contains(array, value)   whether this value is in an array (a list, not a bitmap)

  Bitmap/HLL/percentile/blob states cannot be returned or grouped, even if marked show by mistake.
  Merging and combining collections preserves every source declaration and grants no permission.
  The displayed number from bitmap_count/hll_cardinality needs source aggregate or a declared
  measure; returning number is not authorization. WHERE/ON still check source filter/join.
  bitmap_contains takes a bitmap and a numeric UID; array_contains takes an array and a value.
- A column typed map<key,value> is a lookup table, not a value: it cannot be printed or grouped, and
  a question asks three things of it, and only these three:

      element_at(map, key)           the value under one key, written in the key's own kind
      map_size(map)                  how many entries the map holds
      map_keys(map)                  the key names, as an array (only when the column says keys: true)

  A lookup releases one value of the value's kind: map<text,number> may be summed, map<text,datetime>
  may be shown or filtered as a time, map<text,text> may be shown. Listing the keys is a permission
  of its own and is not implied by a lookup; a key can name a condition a single value would not.
  element_at takes exactly one key, so it answers "what is this metric" — not "which metrics exist".
  That question is map_keys.
- Standard signatures (documentation only, not an engine registry or authorization source):
  sum(number), avg(number), min(value), max(value), percentile(number, constant_probability),
  count() / count(value), count_distinct(value), substr(text, number, number),
  upper(text), lower(text), trim(text), length(text), concat(text,...),
  coalesce(value,value,...) (matching types, at least two), abs(number), round(number,number),
  floor(number), ceil(number), trunc(number[, number]),
  now(), date_trunc(grain, time), date_add(grain, number, time), date_sub(grain, number, time),
  date_diff(grain, time, time), to_date(time), at_time_zone(zone, time),
  element_at(map, key), map_size(map), map_keys(map).
  CASE result branches must have matching types; scalar, arithmetic and CASE retain source rules.
- A step can be named once and read by that name:

      with paid as (select order_id, amount from "orders" where is_paid)
      select count(*) as n, sum(amount) as total from paid

  The name is handed to the engine as written, so a step read from two places is computed once.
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

- Not read: union, window functions, exists, in (subquery), cast, select distinct.

HAVING checks showable group values or approved statistics; SQL grouping is checked independently.
JOIN reads a bare dataset or a subquery, supports multiple joins, and never invents grouping or
changes multiplicity. WHERE/ON cannot hold SQL aggregation at their level; approved statistics
from a nested query are ordinary row values in the enclosing query.

The result says when it was ` + "`truncated`" + `, and ` + "`queryId`" + ` is what to quote if a number is questioned
later.

When a dataset cannot answer — a column it does not show, a number it does not declare, a rule that
refuses you — explain what authorization or declaration is missing. Do not bypass it with
` + "`datasource_query`" + ` or a new dataset: raw access and declaration changes require explicit management
capabilities, and a user's request does not grant those capabilities.

An answer worth looking at is drawn, not listed: a series over time, a comparison across a few
groups, and a handful of numbers that belong together — three numbers side by side are a row of
three panels, not a sentence with three numbers in it. Write it as a fence named ` + "`chart`" + ` whose
body is the statement and how to draw its answer, never the rows themselves — the answer is read
when the reply is read, so the drawing stays the size of the sentence that introduces it:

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
 "labels": {"revenue": {"en": "Revenue", "zh": "` + "\u6536\u5165" + `"}, "region": "Region"},
 "defaultLocale": "en"}
` + "```" + `

For standardized reports, add a panel-level report object instead of format. Report metrics are
keyed by answer aliases, never display labels; return every input and helper column in the SQL.
A preset alone is not enough: metrics must contain at least one configured metric. Presets are
generic, dailySpend, roas, regions, ctrCvr, products, productRoas, retention and attainment.
Metric kind is number, spend, install, dailyInstall, cpi, roas, ctr, cvr, retention, change or pp.
Amounts use $ and comma thousands in every locale ($1,234; CPI $1.20), never a guessed currency
or locale compact notation. Spend chart labels omit $, while currency axes retain it. Rates need
scale: ratio for 0.12 -> 12%, percent for 12 -> 12%; convert exactly once, and do not preformat SQL.
A change calculated from current/baseline is already percent; pp subtracts percentage points.
Decimals are fixed at 0 for spend/install/dailyInstall/change, 2 for CPI and 1 for pp;
roas/ctr/cvr/retention allow 1 or 2, and number allows 0 through 6. Omit decimals to use the
metric default. direction CL means positive is good, CLi means negative is good.
Zero and missing values are not positive or negative signals.

Choose the input calculation explicitly: source names a returned value (defaults to the metric
key), numerator and denominator divide returned inputs, current and baseline must be paired
and are only for change or pp. Do not mix a comparison with numerator/denominator. Denominator
without numerator checks an already calculated source for a zero or missing denominator.
CPI needs spend/install inputs or a returned CPI with its install denominator guard. ROAS needs
revenue/spend inputs or its returned rate and spend denominator. A zero/missing denominator,
missing field, null or non-finite input displays -, not 0, NaN or an invented result.
For comparisons, newWhenZero and lowBaseThreshold require explicit baselineSpend naming the
returned prior spend in USD dollars (not basisSpend, cents or a compact scaled value).
newWhenZero: true marks New only when that spend is zero and current is positive;
lowBaseThreshold is also in USD dollars and marks Low base when prior spend is below it.
Neither label is a growth percentage. Missing baselineSpend is invalid; never substitute a prior
ROAS/rate value for prior spend.
maturity and baselineMaturity each need days (1..365) and exactly one of ageField (elapsed days),
dateField (returned date), or matureField (returned boolean); optional asOf is an ISO date.
Use baselineMaturity for the prior cohort. Immature comparisons display no growth; incomplete
cohorts retain an Under N days label rather than being treated as mature. If age/cohort or baseline
data is unavailable, say what is missing and do not infer maturity, low base or a comparison.

Optional report.columns chooses visible table columns and hides returned helper fields;
seriesOrder controls metric order. Match viz.series keys to metrics and its bar/line type and
left/right axis; use matching metric.axis for mixed units such as spend left and CPI right.
Metric stage is D0, D1, D3 or D7; set it explicitly for standardized stage colors and label positions,
never infer it from a field name. Metric color is #RRGGBB, labelPosition is top or bottom;
report.height is 220..340.
Product reports may set product: {idField, nameField}; tables may use totalRow: {field, value}
for a returned total, or totals keyed by metric with sum/weighted, never both. Sum is only for
number/spend/install; weighted needs numerator and denominator and recomputes from total inputs,
never averages a rate. References are {series, value, label, kind: target|benchmark, color?},
with series naming a configured metric and value in displayed units. Attainment preset requires
attainment: {actual, target}; both keys must be configured in report.metrics with kind roas and
the same displayed percentage units. Choose ratio/percent scale for each actual source correctly
so actual and target are comparable. Do not fabricate targets, totals or IDs.

` + "```chart" + `
{"sql": "select day, spend, installs from \"campaigns\"",
 "viz": {"type": "bar", "x": "day", "series": [
   {"key": "spend", "type": "bar", "axis": "left"},
   {"key": "cpi", "type": "line", "axis": "right"}]},
 "report": {"preset": "generic", "metrics": {
   "spend": {"kind": "spend", "source": "spend", "axis": "left"},
   "cpi": {"kind": "cpi", "numerator": "spend", "denominator": "installs", "axis": "right"}},
   "columns": ["day", "spend", "cpi"], "seriesOrder": ["spend", "cpi"]}}
` + "```" + `

The dataset and aliases above illustrate the shape only: replace them with accessible datasets
and actual answer fields. Report-defined calculated keys may be drawn without returning a second
precomputed value, but all their source fields must exist in the answer. Without report, existing
format behavior is unchanged. Never combine report and format to scale or format the same value.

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
language: ` + "`\"title\": \"\u6536\u5165\"`" + ` or ` + "`\"title\": {\"en\": \"Revenue\", \"zh\": \"\u6536\u5165\"}`" + "."

// DatasetTools is the semantic layer as a provider: what there is, what it means, and how to ask it.
func DatasetTools(datasets *DatasetService) tooling.Provider {
	return tooling.ProviderOf("datasets", datasetInstructions,
		NewDatasetListTool(datasets), NewDatasetDescribeTool(datasets), NewDatasetAskTool(datasets),
	)
}
