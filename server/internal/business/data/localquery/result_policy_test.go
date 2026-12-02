package localquery

import (
	"reflect"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/queryscope"
	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func TestAggregateOnlyLocalTableGroupsCount(t *testing.T) {
	dataset := &domain.Dataset{ID: "table", Slug: "regions", Kind: domain.DatasetTable,
		ResultMode: domain.DatasetResultAggregate,
		Rows:       [][]any{{"east"}, {"east"}, {"west"}},
		Columns:    []domain.DatasetColumn{{Name: "region", DataType: datasource.TypeText, Dimension: true, Filterable: true}},
	}
	declared := map[string]*domain.Dataset{dataset.Slug: dataset}
	query, err := sqlparse.Parse("SELECT region, count(*) AS n FROM regions GROUP BY region ORDER BY region")
	if err != nil {
		t.Fatal(err)
	}
	question, err := sqlparse.ToQuestion(query, declared)
	if err != nil {
		t.Fatal(err)
	}
	scope, fields := queryscope.Bind(question, declared)
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	if _, fields := testquery.Compile(question, dialect.Local(), scope); len(fields) != 0 {
		t.Fatal(fields)
	}
	names, rows, err := answerFrameQuestion(dataset, *question)
	if err != nil || !reflect.DeepEqual(names, []string{"region", "n"}) ||
		!reflect.DeepEqual(rows, [][]any{{"east", float64(2)}, {"west", float64(1)}}) {
		t.Fatalf("grouped local result = %v %v %v", names, rows, err)
	}
}
