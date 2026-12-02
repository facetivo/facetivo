package data

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func TestDataDefinitionsUseOnlyTheCurrentWorkspace(t *testing.T) {
	s, store := newDatasetGroupService(t)
	store.personalGrants["orders-id:reader"] = true
	store.personalGrants["orders-id:other"] = true
	store.definitions = map[definitions.Scope]map[string]domain.DataDefinition{
		{Kind: domain.PrincipalUser, ID: "reader"}: {
			"orders-id": {Name: "score", Kind: "metric", Expression: "count(*) * 2", Version: 1},
		},
		{Kind: domain.PrincipalGroup, ID: "team"}: {
			"orders-id": {Name: "score", Kind: "metric", Expression: "count(*) * 3", Version: 1},
		},
	}
	ctx := context.Background()
	for _, tc := range []struct{ name, user, group, formula string }{
		{"personal", "reader", "", "count(*) * 2"},
		{"group", "reader", "team", "count(*) * 3"},
		{"other personal workspace", "other", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actor := &domain.User{ID: tc.user, Role: domain.RoleMember}
			shape, err := s.Shape(ctx, actor, "orders", tc.group)
			if err != nil {
				t.Fatal(err)
			}
			got, _, _, err := s.resolveSQL(ctx, actor, tc.group, "", "SELECT @score#1 FROM orders")
			if tc.formula == "" {
				if len(shape.DataDefinitions) != 0 || err == nil {
					t.Fatalf("unexpected definition available across scopes: %+v, %v", shape.DataDefinitions, got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(shape.DataDefinitions) != 1 || shape.DataDefinitions[0].Expression != tc.formula {
				t.Fatalf("incorrect scope: %+v", shape.DataDefinitions)
			}
			want, err := sqlparse.ParseDatasetExpression(tc.formula, store.items["orders"])
			if err != nil || !reflect.DeepEqual(got.Select[0].Expr, want) {
				t.Fatalf("compiled %v, want %v: %v", got.Select[0].Expr, want, err)
			}
		})
	}
}

func TestDataDefinitionExpansionKeepsDatasetPermissions(t *testing.T) {
	datasets := testquery.Fixture()
	orders := datasets["orders"]
	orders.Columns = append(orders.Columns, domain.DatasetColumn{Name: "private_amount", DataType: datasource.TypeNumber})
	lookup := func(dataset *domain.Dataset, name string, _ int64, _ int) (domain.Expr, bool, error) {
		formulas := map[string]string{
			"revenue": "sum(amount) - 1", "paid": "status = 'paid'",
			"private_total": "sum(private_amount)", "private_filter": "secret = 'test'",
			"approved": "revenue / 2", "calendar": "day = '2026-12-01'",
		}
		text := formulas[name]
		if dataset != orders || text == "" {
			return domain.Expr{}, false, nil
		}
		e, err := sqlparse.ParseDatasetExpression(text, dataset)
		return e, true, err
	}
	t.Run("distinct namespace and aliases", func(t *testing.T) {
		sql := `select o.revenue as published, o.@revenue as lhs, p.@revenue as rhs
			from orders o join orders p on o.id = p.id where p.@paid`
		parsed, err := sqlparse.Parse(sql)
		if err != nil {
			t.Fatal(err)
		}
		q, err := sqlparse.ToQuestionWithDataDefinitions(parsed, datasets, lookup)
		if err != nil {
			t.Fatal(err)
		}
		written, fields := testquery.Resolve(t, datasource.PostgreSQL, datasets, *q)
		if len(fields) != 0 {
			t.Fatalf("refused: %v", fields)
		}
		for _, fragment := range []string{"sum(o.amount) AS published", "sum(o.amount) - 1 AS lhs", "sum(p.amount) - 1 AS rhs", "p.status = 'paid'"} {
			if !strings.Contains(testquery.Unquoted(written), fragment) {
				t.Errorf("missing %q in %s", fragment, written)
			}
		}
	})
	for _, tc := range []struct{ sql, refusal string }{
		{"select @private_total from orders", "may not be aggregated"},
		{"select count(*) as n from orders where @private_filter", "may not be compared"},
		{"select @revenue from orders o join orders p on o.id = p.id", "qualify the data definition"},
		{"with t as (select status from orders) select t.@paid from t", "published dataset"},
		{"select count(*) as n from orders o join orders p on o.id = p.id where o.@calendar", "cannot be bound"},
		{"select x.@anything from cohorts x", "no data definition"},
	} {
		t.Run(tc.sql, func(t *testing.T) {
			parsed, err := sqlparse.Parse(tc.sql)
			if err != nil {
				t.Fatal(err)
			}
			q, err := sqlparse.ToQuestionWithDataDefinitions(parsed, datasets, lookup)
			if err != nil {
				if !strings.Contains(err.Error(), tc.refusal) {
					t.Fatalf("got %v, want %q", err, tc.refusal)
				}
				return
			}
			sql, fields := testquery.Resolve(t, datasource.PostgreSQL, datasets, *q)
			for _, field := range fields {
				if strings.Contains(field, tc.refusal) {
					return
				}
			}
			t.Fatalf("got %s %v, want %q", sql, fields, tc.refusal)
		})
	}
	t.Run("projects a checked value through a CTE", func(t *testing.T) {
		parsed, err := sqlparse.Parse("with totals as (select @approved from orders) select totals.approved from totals")
		if err != nil {
			t.Fatal(err)
		}
		q, err := sqlparse.ToQuestionWithDataDefinitions(parsed, datasets, lookup)
		if err != nil {
			t.Fatal(err)
		}
		if sql, fields := testquery.Resolve(t, datasource.PostgreSQL, datasets, *q); len(fields) != 0 || !strings.Contains(sql, "WITH") {
			t.Fatalf("got %s %v", sql, fields)
		}
	})
}

func TestPublishedMeasureBindsPrivateAggregateToEachAlias(t *testing.T) {
	sets := testquery.Fixture()
	item := sets["orders"]
	item.Columns = append(item.Columns, domain.DatasetColumn{Name: "private_amount", DataType: datasource.TypeNumber})
	body, err := sqlparse.ParseDatasetExpression("sum(private_amount)", item)
	if err != nil {
		t.Fatal(err)
	}
	item.Measures = append(item.Measures,
		domain.DatasetMeasure{Name: "published_amount", Expression: "sum(private_amount)", Bound: &body},
		domain.DatasetMeasure{Name: "native_only", Expression: "sumIf(amount, status = 'paid')"},
	)
	for _, tc := range []struct{ sql, output string }{
		{"select o.published_amount as lhs, p.published_amount as rhs from orders o join orders p on o.id=p.id", "sum(o.private_amount) AS lhs, sum(p.private_amount) AS rhs"},
		{"select native_only from orders", "sumIf(amount, status = 'paid')"},
		{"select o.native_only from orders o join orders p on o.id=p.id", "republish legacy measure"},
		{"select private_amount from orders", "not a dimension"},
	} {
		t.Run(tc.sql, func(t *testing.T) {
			parsed, err := sqlparse.Parse(tc.sql)
			if err != nil {
				t.Fatal(err)
			}
			q, err := sqlparse.ToQuestion(parsed, sets)
			if err != nil {
				t.Fatal(err)
			}
			sql, fields := testquery.Resolve(t, datasource.PostgreSQL, sets, *q)
			if !strings.Contains(testquery.Unquoted(sql), tc.output) && !strings.Contains(fields["select[0]"], tc.output) {
				t.Fatalf("got %s %v, want %q", sql, fields, tc.output)
			}
		})
	}
}

func TestPinnedDataDefinitionPreservesSQLTokens(t *testing.T) {
	sql := "with a as (select @revenue /* comment */ as v from orders) select v, 'a@b' as literal from a"
	q, err := sqlparse.Parse(sql)
	if err != nil {
		t.Fatal(err)
	}
	pins := map[int]int64{}
	lookup := func(_ *domain.Dataset, _ string, version int64, insertion int) (domain.Expr, bool, error) {
		if version == 0 {
			pins[insertion] = 2
		}
		return testquery.Call("sum", testquery.Column("amount")), true, nil
	}
	if _, err := sqlparse.ToQuestionWithDataDefinitions(q, testquery.Fixture(), lookup); err != nil {
		t.Fatal(err)
	}
	want := "with a as (select @revenue#2 /* comment */ as v from orders) select v, 'a@b' as literal from a"
	if got := pinDefinitions(sql, pins); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if sqlparse.HasDataDefinitionToken("select 'contact@domain' as contact from orders /* @ignored */") {
		t.Fatal("a literal or comment activated definition binding")
	}
}
