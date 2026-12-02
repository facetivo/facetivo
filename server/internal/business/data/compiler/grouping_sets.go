package compiler

import (
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

func (r *resolver) compileGroupingSets(sets [][]domain.Expr) ([][]*queryplan.Expr, map[string]bool, bool) {
	result := make([][]*queryplan.Expr, len(sets))
	keys := map[string]bool{}
	for i, set := range sets {
		for j, key := range set {
			path := fmt.Sprintf("groupSets[%d][%d]", i, j)
			value, ok := r.analyze(key, path, false)
			if !ok {
				return nil, nil, false
			}
			if value.aggregate || value.window || opaqueOutput(value) {
				r.error(path, "a grouping key must be a row value without an opaque state")
				return nil, nil, false
			}
			if message := checkReferences(value.refs, "show"); message != "" {
				r.error(path, message)
				return nil, nil, false
			}
			result[i] = append(result[i], value.plan)
			keys[value.plan.Identity()] = true
		}
	}
	return result, keys, true
}

func (r *resolver) analyzeGrouping(e domain.Expr, path string, inside bool) (expression, bool) {
	if inside || e.Filter != nil || len(e.Args) != 1 || len(r.groupingKeys) == 0 {
		return r.error(path, "GROUPING takes one key from the query's grouping sets")
	}
	value, ok := r.analyze(e.Args[0], path+".args[0]", false)
	if !ok {
		return expression{}, false
	}
	if !r.groupingKeys[value.plan.Identity()] {
		return r.error(path, "GROUPING takes one key from the query's grouping sets")
	}
	return expression{plan: queryplan.Node(queryplan.Grouping, "", value.plan), returns: datasource.TypeNumber, aggregate: true, precedence: 100}, true
}
