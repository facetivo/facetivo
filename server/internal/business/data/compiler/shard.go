package compiler

import (
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

type ShardMerge uint8

const (
	ShardSingle ShardMerge = iota
	ShardConcat
	ShardSumCounts
)

type ShardResolver func(*domain.Dataset, map[string]*queryplan.Expr, ShardMerge) (queryplan.Base[*queryplan.Expr], error)

// checkShardRead checks the WHERE of the SELECT that actually reads the logical table. A filter
// applied to a derived source can arrive too late to route the read.
func (c *queryCompiler) checkShardRead(source domain.Source, alias string, plan *queryplan.Bound, base *queryplan.Base[*queryplan.Expr], flat bool) error {
	item := c.datasets[source.Dataset]
	if item == nil || item.ShardRoute == nil {
		return nil
	}
	if c.shardedRead {
		return fmt.Errorf("a query can read at most one sharded dataset source")
	}
	c.shardedRead = true
	types := make(map[string]string, len(item.ShardKeys))
	for _, key := range item.ShardKeys {
		types[key] = ""
	}
	for _, column := range item.Columns {
		if _, isKey := types[column.Name]; isKey {
			types[column.Name] = column.DataType
		}
	}
	values := make(map[string]*queryplan.Expr, len(types))
	conflicting := make(map[string]bool)
	var visit func(*queryplan.Expr)
	visit = func(expr *queryplan.Expr) {
		expr = unparenthesized(expr)
		if expr.Op == queryplan.AndOr && expr.Name == domain.OpAnd {
			for _, arg := range expr.Args {
				visit(arg)
			}
			return
		}
		if expr.Op != queryplan.Compare || expr.Name != domain.OpEq {
			return
		}
		column, value := unparenthesized(expr.Args[0]), unparenthesized(expr.Args[1])
		typ, isKey := types[column.Name]
		if column.Op != queryplan.Column || column.Qualifier != alias || !isKey || value.Type != typ ||
			value.Type == domain.TypeNull || (value.Op != queryplan.Literal && value.Op != queryplan.TemporalLiteral) {
			return
		}
		if previous, found := values[column.Name]; found && previous.Value != value.Value {
			conflicting[column.Name] = true
		}
		values[column.Name] = value
	}
	for _, expr := range plan.Where {
		visit(expr)
	}
	var missing []string
	for _, key := range item.ShardKeys {
		if conflicting[key] {
			return fmt.Errorf("dataset %q requires a single value for shard key %q", item.Slug, key)
		}
		if _, found := values[key]; !found {
			missing = append(missing, key)
		}
	}
	merge := ShardSingle
	if len(missing) != 0 {
		if !flat || !item.ShardRoute.AllowFanout {
			return fmt.Errorf("dataset %q requires WHERE column = literal for each shard key. Provide one value of the column's type for %s", item.Slug, strings.Join(missing, ", "))
		}
		var err error
		merge, err = shardMerge(plan, alias, missing)
		if err != nil {
			return err
		}
	}
	if c.shardRoute == nil || base == nil {
		return fmt.Errorf("dataset %q requires a resolved shard route", item.Slug)
	}
	target, err := c.shardRoute(item, values, merge)
	if err != nil {
		return err
	}
	*base = target
	return nil
}

// shardMerge proves that SQL equality on the output or group identifies one physical table.
// The dataset author separately attests that the published shards obey that placement rule.
func shardMerge(plan *queryplan.Bound, alias string, missing []string) (ShardMerge, error) {
	if len(plan.GroupSets) != 0 {
		return ShardSingle, fmt.Errorf("multi-shard queries support ordinary GROUP BY only; use a complete shard key to run grouping sets on one table")
	}
	window := false
	plan.Walk(func(expr *queryplan.Expr) {
		expr.Walk(func(node *queryplan.Expr) { window = window || node.Op == queryplan.Window })
	})
	if window {
		return ShardSingle, fmt.Errorf("window functions require a single physical shard")
	}
	covers := func(expressions []*queryplan.Expr) bool {
		keys := make(map[string]bool, len(missing))
		for _, expr := range expressions {
			column := unparenthesized(expr)
			if column.Op == queryplan.Column && column.Qualifier == alias {
				keys[column.Name] = true
			}
		}
		for _, key := range missing {
			if !keys[key] {
				return false
			}
		}
		return true
	}
	selected := make([]*queryplan.Expr, len(plan.Select))
	for i, selection := range plan.Select {
		selected[i] = selection.Expression
	}
	grouped := len(plan.Group)+len(plan.GroupKeys) != 0
	if grouped {
		groups := append([]*queryplan.Expr(nil), plan.GroupKeys...)
		for _, index := range plan.Group {
			groups = append(groups, selected[index-1])
		}
		if covers(groups) && (!plan.Distinct || covers(selected)) {
			return ShardConcat, nil
		}
	} else if plan.Distinct && covers(selected) {
		return ShardConcat, nil
	} else if len(plan.Having) == 0 && len(selected) != 0 {
		allCounts := true
		for _, expr := range selected {
			call := unparenthesized(expr)
			allCounts = allCounts && call.Op == queryplan.Call && call.Name == "count" && call.Distinct && covers(call.Args)
		}
		if allCounts {
			return ShardSumCounts, nil
		}
	}
	return ShardSingle, fmt.Errorf("include the remaining shard keys (%s) in DISTINCT, GROUP BY or COUNT(DISTINCT ...), or fix each key in WHERE", strings.Join(missing, ", "))
}

func unparenthesized(expr *queryplan.Expr) *queryplan.Expr {
	for expr.Op == queryplan.Parentheses {
		expr = expr.Args[0]
	}
	return expr
}
