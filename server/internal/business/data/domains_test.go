package data

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func TestQueriesWithMultipleDatasetsRequireOneDomain(t *testing.T) {
	from := func(slug, domainID, sourceID string) *domain.Dataset {
		return &domain.Dataset{
			ID: slug, Slug: slug, DomainID: domainID, DataSourceID: sourceID,
			Kind: domain.DatasetPhysical, Schema: "public", Table: slug,
			Columns: []domain.DatasetColumn{
				{Name: "key", DataType: datasource.TypeNumber, Dimension: true},
			},
		}
	}
	question := domain.Question{
		From:   domain.Source{Dataset: "orders", As: "o"},
		Select: testquery.Select(testquery.Call("count"), "n"),
		Joins: []domain.Join{{
			As: "c", Source: domain.Source{Dataset: "customers"},
			On: testquery.Binary(domain.OpEq, testquery.On("o", "key"), testquery.On("c", "key")),
		}},
	}
	for _, test := range []struct {
		name, left, right, rightSource, expected, refused string
		self                                              bool
	}{
		{name: "same domain", expected: "commerce", left: "commerce", right: "commerce", rightSource: "warehouse"},
		{name: "same source different domains", expected: "commerce", left: "commerce", right: "growth", rightSource: "warehouse", refused: "same data domain"},
		{name: "same domain different physical connections", expected: "commerce", left: "commerce", right: "commerce", rightSource: "another", refused: "another connection"},
		{name: "domain and standalone", expected: "commerce", left: "commerce", rightSource: "warehouse", refused: "standalone dataset"},
		{name: "standalone and domain", expected: "commerce", right: "commerce", rightSource: "warehouse", refused: "standalone dataset"},
		{name: "two standalone datasets on the same connection", expected: "commerce", rightSource: "warehouse", refused: "standalone dataset"},
		{name: "same domain without explicit selection", left: "commerce", right: "commerce", rightSource: "warehouse", refused: "Select a data domain"},
		{name: "standalone self join", rightSource: "warehouse", self: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			sets := map[string]*domain.Dataset{
				"orders":    from("orders", test.left, "warehouse"),
				"customers": from("customers", test.right, test.rightSource),
			}
			asked := question
			asked.Joins = append([]domain.Join(nil), question.Joins...)
			if test.self {
				asked.Joins[0].Source.Dataset = "orders"
			}
			_, fields := testquery.ResolveInDomain(t, datasource.PostgreSQL, sets, asked, test.expected)
			if len(fields) == 0 && test.refused == "" {
				return
			}
			for _, message := range fields {
				if test.refused != "" && strings.Contains(message, test.refused) {
					return
				}
			}
			t.Fatalf("wanted refusal %q, got %v", test.refused, fields)
		})
	}
}
