package data

import (
	"strings"
	"testing"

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
		Select: selectOne(call("count"), "n"),
		Joins: []domain.Join{{
			As: "c", Source: domain.Source{Dataset: "customers"},
			On: binary(domain.OpEq, on("o", "key"), on("c", "key")),
		}},
	}
	for _, test := range []struct {
		name, left, right, rightSource, refused string
		self                                    bool
	}{
		{name: "same domain", left: "commerce", right: "commerce", rightSource: "warehouse"},
		{name: "same source different domains", left: "commerce", right: "growth", rightSource: "warehouse", refused: "same data domain"},
		{name: "same domain different physical connections", left: "commerce", right: "commerce", rightSource: "another", refused: "another connection"},
		{name: "domain and standalone", left: "commerce", rightSource: "warehouse", refused: "standalone dataset"},
		{name: "standalone and domain", right: "commerce", rightSource: "warehouse", refused: "standalone dataset"},
		{name: "two standalone datasets on the same connection", rightSource: "warehouse", refused: "standalone dataset"},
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
			_, fields := resolveWith(t, datasource.PostgreSQL, sets, asked)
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
