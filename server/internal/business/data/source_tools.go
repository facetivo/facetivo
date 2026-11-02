package data

import (
	"context"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// dataSourceQueryIn is one question asked of one database. The data source is named by
// its slug, because that is what the listing returns and what a person would say.
type dataSourceQueryIn struct {
	DataSource string `json:"datasource" desc:"The slug of a data source, as datasource_list returned it."`
	SQL        string `json:"sql" desc:"One statement. The connection holds read-only credentials, so a statement that writes is refused by the database itself."`
}

// dataSourceListIn takes no arguments. "What can I reach" is not a question you narrow by asking,
// and an empty schema is the honest shape of that.
type dataSourceListIn struct{}

// NewDataSourceListTool is where a run starts: the connections it may actually use, with the slug
// every other data tool takes. The prompt deliberately does not carry this — which databases exist
// is data, not instruction, and it changes without a prompt being redeployed.
func NewDataSourceListTool(sources *SourceService) tooling.Tool {
	return tooling.Define("datasource_list",
		"List the data sources this conversation can query, with the slug each one is called by. "+
			"Ask this first: every other data tool takes a slug, and guessing one is a wasted turn.",
		func(ctx context.Context, in dataSourceListIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("data is not reachable from this run")
			}
			items, err := sources.Reachable(ctx, rt.Actor)
			if err != nil {
				return nil, err
			}
			return map[string]any{"dataSources": items}, nil
		},
		tooling.Appearance{Icon: "database"})
}

// dataSourceSchemaIn is one look at the shape of a connection: the tables, or one of them.
type dataSourceSchemaIn struct {
	DataSource string `json:"datasource" desc:"The slug of a data source, as datasource_list returned it."`
	Table      string `json:"table,omitempty" desc:"Leave empty to list the tables; give a table to see its columns and types."`
}

// NewDataSourceSchemaTool answers the question every query starts with, in the dialect of
// whatever is on the other end. Left to write it themselves, models write information_schema
// against ClickHouse and system.tables against Postgres — and one wrong guess costs a turn.
func NewDataSourceSchemaTool(sources *SourceService) tooling.Tool {
	return tooling.Define("datasource_schema",
		"Describe a data source: with no table, the tables it has; with one, that table's "+
			"columns and types. Ask this before writing SQL against a table you have not read.",
		func(ctx context.Context, in dataSourceSchemaIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("data is not reachable from this run")
			}
			return sources.Schema(ctx, rt.Actor, rt.ConversationID, in.DataSource, in.Table)
		},
		tooling.Appearance{Icon: "schema", Summary: []string{"datasource", "table"}})
}

// NewDataSourceQueryTool is the one way a run reaches actual data. Until datasets exist, it is
// the difference between an agent that can talk about a database and one that can look at it.
func NewDataSourceQueryTool(sources *SourceService) tooling.Tool {
	return tooling.Define("datasource_query",
		"Run one SQL statement against a data source the platform can reach, and read back the "+
			"columns and the first rows. The connection is read-only: anything that writes is "+
			"refused by the database. The result says when it was truncated.",
		func(ctx context.Context, in dataSourceQueryIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("data is not reachable from this run")
			}
			return sources.Query(ctx, rt.Actor, rt.ConversationID, "agent", in.DataSource, in.SQL)
		},
		// The statement is the call's subject, and its first line is what a reader comparing two
		// calls wants: which question this one was.
		tooling.Appearance{Icon: "database", Summary: []string{"datasource", "sql"}})
}

// dataInstructions is the data domain's own section: the order to work in, the two mistakes that
// produce a confident wrong answer, and the one decision that is not the model's to make. It carries
// no inventory — which connections exist is data, and ` + "`datasource_list`" + ` is how a run finds out.
const dataInstructions = `## Data

What you can reach is not written here: ask ` + "`datasource_list`" + ` for the connections this conversation
may query, and take the slug from it. Then:

- Read the shape before the numbers. ` + "`datasource_schema`" + ` lists the tables, and with a table name it
  lists that table's columns and types. Do not invent column names, and do not write catalogue
  queries of your own — every dialect spells them differently.
- ` + "`truncated: true`" + ` on a result means it had more rows than came back. That is not a table with fifty
  rows in it; if the count matters, ask for ` + "`count(*)`" + ` rather than reading the rows.
- Aggregate where the question is a number. Fetching rows to add them up yourself is how a wrong
  total gets reported confidently.
- These are databases this platform does not own, and the connection carries read-only
  credentials: a statement that writes comes back as the database's refusal. Read that as the
  answer rather than rewriting the statement.
- Raw querying and introspection require explicit data-source management capability plus any
  restricted connection grant. Ordinary readers use dataset_ask and its checked field declarations.
  A refused dataset query is not permission to query its source or approve a new dataset; explain
  the missing authorization instead of trying another data access path.`

// DataSourceTools is the data domain as a provider: one way to look at the shape of a connection
// and one way to read from it.
func DataSourceTools(sources *SourceService) tooling.Provider {
	return tooling.ProviderOf("datasources", dataInstructions,
		NewDataSourceListTool(sources), NewDataSourceSchemaTool(sources), NewDataSourceQueryTool(sources),
	)
}
