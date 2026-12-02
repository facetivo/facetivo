package data

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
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
	DomainID     string `json:"domainId,omitempty"`
	DomainName   string `json:"domainName,omitempty"`
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ColumnCount  int    `json:"columnCount"`
	MeasureCount int    `json:"measureCount"`
}

func briefOf(one domain.DatasetSummary) datasetBrief {
	return datasetBrief{
		DomainID:     one.DomainID,
		DomainName:   one.DomainName,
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
			"its data domain if it has one, and how many columns and numbers it declares. A dataset is a table described by what its "+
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
	DataDefinitions []domain.DataDefinition  `json:"dataDefinitions,omitempty"`
	DomainID        string                   `json:"domainId,omitempty"`
	DomainName      string                   `json:"domainName,omitempty"`
	ResultMode      domain.DatasetResultMode `json:"resultMode"`
	Slug            string                   `json:"slug"`
	Name            string                   `json:"name"`
	Description     string                   `json:"description,omitempty"`
	Columns         []columnShape            `json:"columns"`
	Measures        []measureShape           `json:"measures"`
	// DefaultLocale is the language the labels are written in, which is what a reader falls back to
	// when their own language has none. A drawing needs it for the same reason a reader does.
	DefaultLocale string `json:"defaultLocale"`
	Engine        string `json:"engine"`
	// EngineNotes is what that engine does differently, said once, next to the columns it applies to.
	EngineNotes  string                    `json:"engineNotes,omitempty"`
	SQLFunctions []querylang.SQLCapability `json:"sqlFunctions,omitempty"`
	SQLFeatures  []querylang.SQLCapability `json:"sqlFeatures,omitempty"`
}

// columnShape says what a column may be used for, in the words of the thing a question does with it.
type columnShape struct {
	Name       string          `json:"name"`
	Type       string          `json:"type"`
	Expression string          `json:"expression,omitempty"`
	NativeType string          `json:"nativeType,omitempty"`
	Format     json.RawMessage `json:"format,omitempty"`
	// Containers must not grant permissions to child fields.
	Show         bool              `json:"show"`
	Filter       bool              `json:"filter"`
	Aggregate    bool              `json:"aggregate"`
	Time         bool              `json:"time"`
	Fields       []columnShape     `json:"fields,omitempty"`
	Element      *columnShape      `json:"element,omitempty"`
	Key          *columnShape      `json:"key,omitempty"`
	Value        *columnShape      `json:"value,omitempty"`
	Keys         bool              `json:"keys"`
	Description  string            `json:"description,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
	// Labels is the display name per language. A question is written with `name`; a table is read
	// under `labels`, and a panel that wants neither says so with its own label.
	Labels map[string]string `json:"labels,omitempty"`
	Tags   []string          `json:"tags,omitempty"`
}

// measureShape is a number the dataset declares, already aggregated.
type measureShape struct {
	Name         string            `json:"name"`
	Expression   string            `json:"expression,omitempty"`
	Description  string            `json:"description,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
	Labels       map[string]string `json:"labels,omitempty"`
	Tags         []string          `json:"tags,omitempty"`
}

// oneDescription provides the legacy single-language description. The UI uses Descriptions
// to select the reader's language and falls back to the dataset's default.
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
		DomainID:      item.DomainID,
		DomainName:    item.DomainName,
		ResultMode:    effectiveResultMode(item.ResultMode),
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
		shape.Columns = append(shape.Columns, columnShapeOf(column, item.DefaultLocale))
	}
	for _, measure := range item.Measures {
		shape.Measures = append(shape.Measures, measureShape{
			Name:        measure.Name,
			Description: oneDescription(measure.Description, item.DefaultLocale), Descriptions: measure.Description,
			Labels: measure.Labels,
			Tags:   measure.Tags,
		})
	}
	engine := shape.Engine
	if engine == "" {
		engine = "local"
	}
	shape.SQLFunctions = querylang.Functions(engine)
	shape.SQLFeatures = querylang.SyntaxCapabilities(engine)
	return shape
}

func columnShapeOf(column domain.DatasetColumn, defaultLocale string) columnShape {
	shape := columnShape{
		Name: column.Name, Type: column.DataType,
		Show: column.Dimension, Filter: column.Filterable, Aggregate: column.Aggregatable,
		Time: column.Temporal, Keys: column.AllowMapKeys,
		Description: oneDescription(column.Description, defaultLocale), Descriptions: column.Description, Labels: column.Labels, Tags: column.Tags,
	}
	if len(column.Format) > 0 && column.Temporal {
		var format map[string]json.RawMessage
		if json.Unmarshal(column.Format, &format) == nil {
			semantic := map[string]json.RawMessage{}
			for _, key := range []string{"kind", "layout", "unit", "tz"} {
				if value, ok := format[key]; ok {
					semantic[key] = value
				}
			}
			if len(semantic) > 0 {
				shape.Format, _ = json.Marshal(semantic)
			}
		}
	}
	if column.Fields != nil {
		shape.Fields = make([]columnShape, 0, len(column.Fields))
		for _, field := range column.Fields {
			shape.Fields = append(shape.Fields, columnShapeOf(field, defaultLocale))
		}
	}
	if column.Element != nil {
		element := columnShapeOf(*column.Element, defaultLocale)
		shape.Element = &element
	}
	if column.Key != nil {
		key := columnShapeOf(*column.Key, defaultLocale)
		shape.Key = &key
	}
	if column.Value != nil {
		value := columnShapeOf(*column.Value, defaultLocale)
		shape.Value = &value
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
	return s.describeShape(ctx, actor, slug, groupID, false)
}

func (s *DatasetService) describeShape(ctx context.Context, actor *domain.User,
	slug, groupID string, expressions bool) (datasetShape, error) {
	if err := s.requireQueryGroup(ctx, actor, groupID); err != nil {
		return datasetShape{}, err
	}
	item, err := s.loadDatasetMetadata(ctx, actor, slug, groupID)
	if err != nil {
		return datasetShape{}, err
	}
	shape := shapeOf(item)
	definitions, err := s.repo.dataDefinitions(ctx, workspaceDefinitionScope(actor, groupID), item.ID)
	if err != nil {
		return datasetShape{}, err
	}
	if len(definitions) != 0 {
		shape.DataDefinitions = definitions
	}
	if expressions {
		for i, column := range item.Columns {
			fillColumnMetadata(&shape.Columns[i], column)
		}
		for i, measure := range item.Measures {
			shape.Measures[i].Expression = measure.Expression
		}
	}
	return shape, nil
}

// fillColumnMetadata enriches the Workbench inspector with the published field metadata.
func fillColumnMetadata(shape *columnShape, column domain.DatasetColumn) {
	shape.Expression, shape.NativeType, shape.Format = column.Expression, column.NativeType, column.Format
	for i := range column.Fields {
		fillColumnMetadata(&shape.Fields[i], column.Fields[i])
	}
	if column.Element != nil {
		fillColumnMetadata(shape.Element, *column.Element)
	}
	if column.Key != nil {
		fillColumnMetadata(shape.Key, *column.Key)
	}
	if column.Value != nil {
		fillColumnMetadata(shape.Value, *column.Value)
	}
}

// tableReference is one table's own definition, as its engine states it, and the dataset that led
// there: a virtual dataset names its sources, and the definition belongs to the tables under them.
type tableReference struct {
	Dataset    string              `json:"dataset"`
	Table      string              `json:"table"`
	Definition *domain.QueryResult `json:"definition"`
}

// datasetReference is what a dataset points at, physically. A virtual dataset is a statement, so its
// reference is the tables the statement reads — which is what somebody checking index pushdown is
// actually asking about.
type datasetReference struct {
	// Statement is what the dataset itself reads, when it is one: a table has none, and a statement
	// without its own text would leave the reader guessing which of the tables below is which.
	Statement string           `json:"statement,omitempty"`
	Tables    []tableReference `json:"tables"`
}

// Reference is what this dataset points at: for a table, its own definition — keys, partitions,
// distribution, indexes; for a statement, the statement itself, because a virtual dataset names
// tables in its own dialect rather than datasets, and the platform does not re-parse another
// engine's SQL to guess which names those were.
//
// It grants nothing. A column that may not be counted is still not countable after somebody reads
// that it sits in the sort key; what the reader gets is a reason the same question would read fewer
// rows one way than another — which is the difference between an answer and a timeout.
func (s *DatasetService) Reference(ctx context.Context, actor *domain.User, slug, groupID, table string) (datasetReference, error) {
	if err := s.requireQueryGroup(ctx, actor, groupID); err != nil {
		return datasetReference{}, err
	}
	item, err := s.loadDatasetMetadata(ctx, actor, slug, groupID)
	if err != nil {
		return datasetReference{}, err
	}
	if item.Kind != domain.DatasetPhysical {
		return s.statementReference(ctx, actor, item, table)
	}
	// A physical dataset reads one table, so naming it is optional: the dataset already knows which.
	if table == "" {
		table = tableOf(item)
	}
	definition, err := s.sources.tableDefinitionInCatalog(ctx, actor, item.DataSourceSlug, item.Catalog, table)
	if err != nil {
		return datasetReference{}, err
	}
	return datasetReference{Tables: []tableReference{{Dataset: item.Slug, Table: table, Definition: definition}}}, nil
}

// statementReference answers for a dataset that is a statement: the statement itself, and the
// definition of the one table the caller named.
//
// Which tables a statement reads is a question about a dialect, and the platform does not re-parse
// another engine's SQL to answer it — the reader can see the names in the statement and ask about the
// one it needs, and asking again is cheaper than a guess that misses a table.
func (s *DatasetService) statementReference(ctx context.Context, actor *domain.User,
	item *domain.Dataset, table string) (datasetReference, error) {
	out := datasetReference{Statement: item.Statement}
	if table == "" {
		return out, nil
	}
	definition, err := s.sources.TableDefinition(ctx, actor, item.DataSourceSlug, table)
	if err != nil {
		return datasetReference{}, err
	}
	out.Tables = []tableReference{{Dataset: item.Slug, Table: table, Definition: definition}}
	return out, nil
}

// tableOf is the table a physical dataset reads, schema and all when it names one.
func tableOf(item *domain.Dataset) string {
	if item.Schema == "" {
		return item.Table
	}
	return item.Schema + "." + item.Table
}

// datasetReferenceIn names a dataset, and optionally one table on the datasource behind it.
type datasetReferenceIn struct {
	Dataset string `json:"dataset" desc:"The slug of a dataset, as dataset_list returned it."`
	Table   string `json:"table,omitempty" desc:"One table to describe, written as the statement reads it, with or without its schema. Leave it out for a physical dataset's own table."`
}

// NewDatasetReferenceTool exposes what a dataset points at. It is a separate tool rather than part of
// describe because it is a paragraph, and a run that is only picking columns should not pay for it.
func NewDatasetReferenceTool(datasets *DatasetService) tooling.Tool {
	return tooling.Define("dataset_reference",
		"Read how a table behind a dataset is stored: keys, partition columns, distribution, indexes. "+
			"A physical dataset answers for its own table with no argument; a dataset that is a "+
			"statement answers with the statement itself, and for whatever table you name in `table` — "+
			"the names are in the statement. Ask when a question would read a lot of rows and the shape "+
			"of the data decides whether it reads a few instead: filter on the partition column, join on "+
			"the key. It says nothing about what may be asked — dataset_describe answers that.",
		func(ctx context.Context, in datasetReferenceIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			return datasets.Reference(ctx, rt.Actor, in.Dataset, rt.GroupID, in.Table)
		},
		tooling.Appearance{Icon: "schema", Summary: []string{"dataset"}})
}

// NewDatasetDescribeTool is how a run learns what it may do with a dataset. Asking a dataset without
// reading it first is how a model selects a column the dataset does not show, or aggregates one it
// does not allow — refusals that read as the platform being difficult rather than as a question that
// was never going to work.
func NewDatasetDescribeTool(datasets *DatasetService) tooling.Tool {
	return tooling.Define("dataset_describe",
		"Describe one dataset: every column with what it may be used for (shown in an answer, named "+
			"in a condition, aggregated, read at a grain), its published measures, and any dataDefinitions "+
			"available in the current personal or group workspace with their name, kind, expression and version. Read this "+
			"before asking a dataset anything. Take every name in a question from here. "+
			"Fields, array elements and map values carry their own declarations. Use original field paths "+
			"such as profile.spending.total, orders[1].amount or metrics['key'].amount. Array indices start at 1. "+
			"Published array fields support row expansion on StarRocks, ClickHouse and PostgreSQL. "+
			"Read element and its fields for their usage permissions. Without an element declaration, use expansion to count rows.",
		func(ctx context.Context, in datasetDescribeIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			return datasets.Shape(ctx, rt.Actor, in.Dataset, rt.GroupID)
		},
		tooling.Appearance{Icon: "schema", Summary: []string{"dataset"}})
}

// NewDatasetAskTool answers a SQL question over published datasets.
//
// The statement is the platform's SQL rather than the database's: `from` names a dataset, `*` means
// the columns that dataset declares, and a measure is used by name instead of being aggregated again.

func NewDatasetAskTool(datasets *DatasetService) tooling.Tool {
	return tooling.Define("dataset_ask",
		"Run a SELECT over published datasets. When reading multiple distinct datasets, choose their shared "+
			"domain from dataset_list, pass its domainId, and read each schema with dataset_describe. The statement is "+
			"the platform's SQL, not the database's: from names a dataset, * means the columns the "+
			"dataset declares. Use @name for the latest data definition or @name#2 for version 2; "+
			"qualify it as o.@name or o.@name#2 when there are multiple sources. Reference published measures "+
			"directly (revenue or o.revenue in a join), without aggregating them again. "+
			"If a legacy measure cannot bind in a JOIN, project it in a single-source CTE first. "+
			"Expand a published array field using CROSS JOIN UNNEST(o.items) AS i(item). "+
			"Each UNNEST takes one array and keeps the element field permissions. Multiple expansions multiply rows. "+
			"A column typed bitmap is a set: build it with bitmap_union, combine two with "+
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
			return datasets.AskSQLInDomain(ctx, rt.Actor, rt.GroupID, strings.TrimSpace(in.DomainID), in.SQL)
		},
		// The slug is the call's subject in a list of calls; the statement is a paragraph nobody
		// reads at a glance.
		tooling.Appearance{Icon: "schema", Summary: []string{"sql"}})
}

// askInput is a SELECT with an optional preselected domain.
type askInput struct {
	SQL      string `json:"sql" desc:"One SELECT over published datasets, in the platform's SQL."`
	DomainID string `json:"domainId,omitempty" desc:"The domain ID selected from dataset_list for a query over multiple datasets."`
	// Put is what says this answer is going to be referred to later. What happens then is not this
	// tool's business — the run stores it and hands back an id — but the word has to be part of what
	// the tool accepts, or a model has no way to say it.
	Put *askPut `json:"put,omitempty" desc:"Store this answer, so anything holding the objectId that comes back reads it instead of asking again. Omit for an answer that is only read."`
}

// askPut is where an answer goes, when it is worth keeping.
//
// One object rather than fields beside `sql`, because a prefix and a pair mean nothing without the
// decision to store: the nesting makes "only when it is being kept" a fact about the shape rather
// than a sentence in a description that a model has to remember.
type askPut struct {
	// Prefix is what makes an answer findable later without an id in hand: the store generates a name
	// and appends it, so the same prefix can be asked for again and again and gets every answer that
	// was written under it. Left out, the answer is addressed only by the id the store hands back.
	Prefix string            `json:"prefix,omitempty" desc:"Where to put it, as a plain string: document/<the documentId a document_* result carries>/revenue/. A name is generated and appended to this, so a call that runs again writes beside its last run instead of over it, and a reader asking for the prefix gets them newest first. Keep the trailing slash if you want the name in a segment of its own."`
	Meta   map[string]string `json:"meta,omitempty" desc:"The rest of what it is, as pairs: {\"report\":\"revenue\",\"period\":\"week-45\"}. A prefix is one dimension; these are the others a reader filters on."`
}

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
- Reference a published measure directly by its name from dataset_describe, such as revenue.
  In a JOIN, use o.revenue to bind its inputs to source o. The measure already aggregates at the
  current SELECT level. If the compiler says a legacy measure cannot bind in a JOIN, compute it
  at the needed grain in a single-source CTE, for example:

      WITH totals AS (SELECT region, revenue FROM orders GROUP BY 1)

  In the outer query, join that CTE and reference its projected result, such as t.revenue.
  The statement decides whether and how to aggregate before a join.
- The dataDefinitions field in dataset_describe lists reusable metrics and filters for this dataset
  in the current workspace (personal or group). Use the current workspace's definitions when
  composing a statement. With one source, use @name for its current version. With multiple sources, qualify
  it as o.@name. To reproduce a known version, write @name#2 or o.@name#2. Use the version returned
  by dataset_describe or one explicitly supplied by the user. For example:

      SELECT @net_revenue#2 AS net_revenue FROM orders WHERE @valid_order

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

      SELECT i.item.sku AS sku, count(*) AS lines
      FROM orders AS o CROSS JOIN UNNEST(o.items) AS i(item)
      GROUP BY 1

  Use one declared array path per UNNEST, with a source alias and an element column name.
  Read scalar elements as i.item and declared struct fields as i.item.sku. If element metadata
  is absent, the rows still count but the element is opaque. NULL and empty arrays produce
  zero rows. A NULL element still contributes one row.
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
- When a statement reads multiple distinct datasets, supply the selected domainId. Every dataset
  must be accessible and belong to that domain. You may read a standalone dataset multiple times in one statement.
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
  on StarRocks, Doris, ClickHouse, PostgreSQL and MySQL. The first four also accept arbitrary
  GROUPING SETS. GROUPING(key) identifies a subtotal key. HAVING is evaluated before windows.
- For ranking, use row_number(), rank() or dense_rank() with OVER (PARTITION BY ... ORDER BY ...).
  For comparisons use lag() or lead(). For rolling results use a supported aggregate such as
  sum() with an explicit ROWS frame. Use only showable window partition and sort keys, or
  authorized statistics. To filter the window's output, project it from a CTE and filter outside.
- An aggregate FILTER (WHERE ...) affects only that metric. Filter fields need filter access.
  A query can use NULL, explicit NULLS FIRST/LAST, and ORDER BY plus LIMIT inside a subquery.
- CAST accepts integer, decimal(p,s), double, text, boolean, date and datetime when the engine
  supports the target. A cast preserves the input's field permissions.
- Use DATE or TIMESTAMP literals for temporal boundaries. The compiler writes a constant in the
  field's storage format. Keep the partition column as stored and use a time-ordered layout
  for range filtering. Percentile on StarRocks and Doris is approximate.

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

// DatasetTools is the semantic layer as a provider: what there is, what it means, and how to ask it.
func DatasetTools(datasets *DatasetService) tooling.Provider {
	return tooling.ProviderOf("datasets", datasetInstructions,
		NewDatasetListTool(datasets), NewDatasetDescribeTool(datasets), NewDatasetReferenceTool(datasets), NewDatasetAskTool(datasets),
	)
}
