package data

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/domain"
)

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
	ShardKeys []string         `json:"shardKeys,omitempty"`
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
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
		return datasetReference{}, err
	}
	item, err := s.loadDatasetMetadata(ctx, actor, slug, groupID)
	if err != nil {
		return datasetReference{}, err
	}
	if item.ShardRoute != nil {
		return datasetReference{ShardKeys: item.ShardKeys, Tables: []tableReference{}}, nil
	}
	if item.Kind != domain.DatasetPhysical {
		return s.statementReference(ctx, actor, item, table)
	}
	// A physical dataset reads one table, so naming it is optional: the dataset already knows which.
	if table == "" {
		table = tableOf(item)
	}
	definition, err := s.sources.TableDefinitionInCatalog(ctx, actor, item.DataSourceSlug, item.Catalog, table)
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
