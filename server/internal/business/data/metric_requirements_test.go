package data

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func TestMetricRequirementsAcrossAskPaths(t *testing.T) {
	s, store := newDatasetGroupService(t)
	actor := &domain.User{ID: "reader", Role: domain.RoleMember}
	scope := definitions.ForWorkspace(actor, "team")
	orders := store.items["orders"]
	orders.Columns = append(orders.Columns, domain.DatasetColumn{Name: "paid", DataType: "boolean", Dimension: true, Filterable: true})
	items := map[string]domain.DataDefinition{}
	store.definitions = map[definitions.Scope]map[string]domain.DataDefinition{scope: items}
	add := func(name, body string, rule *domain.MetricRequirements) {
		kind := "metric"
		if rule == nil {
			kind = "filter"
		}
		items[orders.ID+":"+name] = domain.DataDefinition{Name: name, Kind: kind, Expression: body, Requires: rule}
	}
	add("paid_only", "paid = true", nil)
	add("large", "id >= 10", nil)
	add("paid_count", "count(*)", &domain.MetricRequirements{Mode: "all", Conditions: []string{"paid_only"}})
	add("both", "count(*)", &domain.MetricRequirements{Mode: "all", Conditions: []string{"paid_only", "large"}})
	add("either", "count(*)", &domain.MetricRequirements{Mode: "any", Conditions: []string{"paid_only", "large"}})
	ctx := context.Background()
	for _, tc := range []struct{ statement, reason string }{
		{"SELECT @paid_count FROM orders", "missing"},
		{"SELECT @paid_count FROM orders WHERE @paid_only", ""},
		{"SELECT @paid_count FROM orders WHERE paid", "missing"},
		{"SELECT @paid_count FROM orders WHERE paid = true", "missing"},
		{"SELECT @paid_count FROM orders WHERE @paid_only AND id > 1", ""},
		{"SELECT @paid_count FROM orders WHERE @paid_only AND (id = 1 OR id = 2)", ""},
		{"SELECT @paid_count FROM orders WHERE (NOT @paid_only OR id > 2) AND @paid_only", ""},
		{"SELECT @paid_count FROM orders WHERE (@paid_only OR id = 1) AND (@paid_only OR id = 2)", "widened"},
		{"SELECT @both FROM orders WHERE (@paid_only AND @large) OR (@large AND @paid_only)", ""},
		{"SELECT @either FROM orders WHERE (@paid_only AND paid) OR (id > 10 AND @large)", ""},
		{"SELECT @paid_count FROM orders WHERE NOT @paid_only", "widened"},
		{"SELECT @paid_count FROM orders WHERE @paid_only = FALSE", "widened"},
		{"SELECT @paid_count FROM orders WHERE @paid_only OR id < 10", "widened"},
		{"SELECT @paid_count FROM orders WHERE (@paid_only AND id < 10) OR (paid AND id > 20)", "widened"},
		{"SELECT @paid_count FROM orders WHERE (@paid_only AND id = 2) OR (id > 20 AND @paid_only)", ""},
		{"SELECT @paid_count, @paid_only FROM orders", "widened"},
		{"SELECT @paid_count FROM orders HAVING @paid_only", "widened"},
		{"SELECT @paid_count FROM orders WHERE CASE WHEN @paid_only THEN true ELSE true END", "widened"},
		{"SELECT @both FROM orders WHERE @paid_only", "missing"},
		{"SELECT @both FROM orders WHERE @paid_only OR @large", "widened"},
		{"SELECT @both FROM orders WHERE @paid_only AND @large", ""},
		{"SELECT @either FROM orders WHERE @paid_only OR @large", ""},
		{"SELECT @either FROM orders WHERE @large", ""},
		{"SELECT @either FROM orders WHERE @paid_only OR @large OR paid", "widened"},
		{"SELECT @paid_count FROM orders o WHERE o.@paid_only", ""},
		{"SELECT o.@paid_count FROM orders o JOIN orders p ON o.id = p.id WHERE p.@paid_only", "missing"},
		{"SELECT o.@paid_count FROM orders o JOIN orders p ON o.id = p.id WHERE o.@paid_only", ""},
		{"SELECT o.@paid_count FROM orders o LEFT JOIN orders p ON o.@paid_only", "widened"},
		{"SELECT o.@paid_count FROM orders o INNER JOIN orders p ON o.@paid_only", ""},
		{"SELECT @paid_count + 1 AS n FROM orders", "missing"},
		{"SELECT count(*) AS n FROM orders HAVING @paid_count > 1", "missing"},
		{"SELECT count(*) AS n FROM orders ORDER BY @paid_count", "missing"},
		{"SELECT @paid_count FROM orders UNION ALL SELECT @paid_count FROM orders WHERE @paid_only", "missing"},
		{"WITH a AS (SELECT @paid_count FROM orders) SELECT * FROM a WHERE paid_count > 0", "missing"},
		{"WITH a AS (SELECT @paid_count FROM orders WHERE @paid_only) SELECT * FROM a", ""},
		{"SELECT @paid_count FROM orders WHERE id > 1 AND NOT @paid_only", "widened"},
		{"SELECT COUNT(CASE WHEN paid THEN 1 END) AS n FROM orders", ""},
	} {
		t.Run(tc.statement, func(t *testing.T) {
			_, _, _, err := s.resolveSQL(ctx, actor, "team", "", tc.statement)
			if tc.reason == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			v := requireViolation(t, err, tc.reason)
			if v.Line != 1 || v.Column < 1 || v.Dataset != "orders" {
				t.Errorf("missing SQL source: %+v", v)
			}
		})
	}
	for _, tc := range []struct {
		statement, issue, token string
	}{
		{"SELECT @paid_count FROM orders\nWHERE @paid_only OR id = 2", "or", "OR"},
		{"SELECT @paid_count FROM orders\nWHERE id = 2 OR @paid_only", "or", "OR"},
		{"SELECT @paid_count FROM orders\nWHERE @paid_only OR (@paid_only OR id = 2)", "or", "OR id"},
		{"SELECT @paid_count FROM orders\nWHERE NOT @paid_only", "negated", "NOT"},
		{"SELECT @paid_count FROM orders\nHAVING @paid_only", "predicate", "@paid_only"},
		{"SELECT @paid_count FROM orders\nWHERE @paid_only = false", "predicate", "@paid_only"},
		{"SELECT @paid_count FROM orders\nWHERE (id < 8 OR id > 9) AND @paid_only OR id = 2", "or", "OR id = 2"},
		{"SELECT @paid_count FROM orders\nWHERE '华东💵' = '华东💵' OR @paid_only", "or", "OR"},
	} {
		t.Run(tc.issue+"-"+tc.statement, func(t *testing.T) {
			_, _, _, err := s.resolveSQL(ctx, actor, "team", "", tc.statement)
			v := requireViolation(t, err, "widened")
			_, line, _ := strings.Cut(tc.statement, "\n")
			before, _, _ := strings.Cut(line, tc.token)
			if v.Issue != tc.issue || v.Line != 2 || v.Column != len([]rune(before))+1 {
				t.Errorf("expected %s at %q, got %+v", tc.issue, tc.token, v)
			}
		})
	}
	ref := func(name string) domain.Expr { return domain.Expr{Kind: domain.ExprDataDefinition, Name: name} }
	panel := func(conditions ...domain.Expr) error {
		q := domain.Question{Select: []domain.Select{{Key: "paid", Expr: ref("paid_count")}}, Order: []domain.Sort{{Expr: ref("paid_count")}}, Where: conditions}
		return s.bindStructuredDefinitions(ctx, scope, orders, &q)
	}
	requireViolation(t, panel(), "missing")
	if err := panel(ref("paid_only")); err != nil {
		t.Fatal(err)
	}
	yes, _ := sqlparse.ParseDatasetExpression("paid = TRUE", orders)
	requireViolation(t, panel(yes), "missing")
	if err := panel(ref("paid_only"), yes); err != nil {
		t.Fatal(err)
	}
	binary := func(op string, left, right domain.Expr) domain.Expr {
		return domain.Expr{Kind: domain.ExprBinary, Op: op, Args: []domain.Expr{left, right}}
	}
	paid, large := ref("paid_only"), ref("large")
	if err := panel(binary(domain.OpAnd, paid, yes)); err != nil {
		t.Errorf("positive reference narrowed by an inline filter: %v", err)
	}
	if err := panel(binary(domain.OpOr, binary(domain.OpAnd, paid, yes), paid)); err != nil {
		t.Errorf("all branches require paid_only: %v", err)
	}
	if v := requireViolation(t, panel(binary(domain.OpOr, paid, yes)), "widened"); v.Issue != "or" {
		t.Errorf("missing disjunction detail: %+v", v)
	}
	if v := requireViolation(t, panel(domain.Expr{Kind: domain.ExprUnary, Op: domain.OpNot, Args: []domain.Expr{paid}}), "widened"); v.Issue != "negated" {
		t.Errorf("missing negation detail: %+v", v)
	}
	requireViolation(t, panel(binary(domain.OpEq, paid, yes)), "widened")
	for _, metric := range []string{"either", "both"} {
		expr := binary(domain.OpAdd, ref(metric), domain.Expr{Kind: domain.ExprLiteral, Type: "number", Value: "1"})
		q := domain.Question{Select: []domain.Select{{Expr: expr, Key: "n"}}, Where: []domain.Expr{binary(domain.OpOr, paid, large)}}
		err := s.bindStructuredDefinitions(ctx, scope, orders, &q)
		if metric == "both" {
			v := requireViolation(t, err, "widened")
			if len(v.Conditions) != 2 || q.Select[0].Expr.Args[0].Kind != domain.ExprDataDefinition {
				t.Errorf("expected both requirements and original question, got %+v", v)
			}
		} else if err != nil || q.Select[0].Expr.Args[0].Fn != "count" || q.Where[0].Args[0].Op != domain.OpEq {
			t.Errorf("failed to check and expand alternative filters: %+v, %v", q, err)
		}
	}
	t.Run("sort reuses the selected expression", func(t *testing.T) {
		expr := binary(domain.OpAdd, ref("paid_count"), domain.Expr{Kind: domain.ExprLiteral, Type: "number", Value: "1"})
		q := domain.Question{
			Select: []domain.Select{{Key: "n", Expr: expr}},
			Order:  []domain.Sort{{Expr: expr}},
			Where:  []domain.Expr{paid},
		}
		if err := s.bindStructuredDefinitions(ctx, scope, orders, &q); err != nil {
			t.Fatal(err)
		}
		if q.Select[0].Expr.Args[0].Fn != "count" || q.Order[0].Expr.Args[0].Fn != "count" {
			t.Fatal("shared metric node was lost during expansion")
		}
	})
	q := domain.Question{Select: []domain.Select{{Key: "n", Expr: ref("paid_count")}},
		Having: []domain.Expr{paid}}
	requireViolation(t, s.bindStructuredDefinitions(ctx, scope, orders, &q), "widened")
	q = domain.Question{Select: []domain.Select{{Key: "n", Expr: ref("paid_count")}, {Key: "subset", Expr: domain.Expr{Kind: domain.ExprCall, Fn: "count", Filter: &paid}}}}
	requireViolation(t, s.bindStructuredDefinitions(ctx, scope, orders, &q), "widened")
	_, err := s.PrepareDatasetSQL(ctx, actor, "team", "", "SELECT @paid_count FROM orders")
	requireViolation(t, err, "missing")
	add("paid_only", "id > 10", nil)
	requireViolation(t, panel(yes), "missing")
	if err := panel(ref("paid_only")); err != nil {
		t.Fatal(err)
	}
}

func requireViolation(t *testing.T, err error, reason string) metricViolation {
	t.Helper()
	var problem *httpx.Error
	if !errors.As(err, &problem) || problem.Code != metricConstraintCode || problem.Status != 422 || !strings.Contains(problem.Message, "@") {
		t.Fatalf("expected %s, got %v", reason, err)
	}
	violations := problem.Details.(map[string]any)["violations"].([]metricViolation)
	if len(violations) != 1 || violations[0].Reason != reason || len(violations[0].Conditions) == 0 {
		t.Fatalf("expected %s, got %+v", reason, violations)
	}
	return violations[0]
}
