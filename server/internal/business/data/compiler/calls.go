package compiler

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

func (r *resolver) analyzeCall(e domain.Expr, path string, inside bool) (expression, bool) {
	fn := strings.ToLower(strings.TrimSpace(e.Fn))
	if strings.HasPrefix(fn, "cast_") && e.Filter == nil && !e.Distinct {
		return r.analyzeCast(e, fn, path, inside)
	}
	spec, known := querylang.Function(fn)
	if !known {
		if fn == "count_distinct" {
			return r.error(path, "Use COUNT(DISTINCT value) for a distinct count.")
		}
		return r.error(path, fmt.Sprintf("%q is not a function this build knows", e.Fn))
	}
	if e.Distinct && (!spec.Distinct || len(e.Args) == 0) {
		return r.error(path, "COUNT(DISTINCT ...) requires at least one argument")
	}
	if e.Filter != nil && !spec.Filter {
		return r.error(path, "FILTER requires a supported aggregate")
	}
	if spec.Window == querylang.RankingWindow || spec.Window == querylang.OffsetWindow {
		return r.error(path, fn+" requires OVER")
	}
	if spec.Rule == querylang.Grouping {
		return r.analyzeGrouping(e, path, inside)
	}
	sqlAggregate := spec.Aggregate
	if sqlAggregate && inside {
		return r.error(path, fmt.Sprintf("%q folds rows, and it may not sit inside another aggregate", fn))
	}
	switch spec.Rule {
	case querylang.Extremum:
		return r.analyzeArgExtremum(e, fn, path, inside)
	case querylang.Grain:
		return r.analyzeGrain(e, path, inside)
	case querylang.DateShift:
		return r.analyzeShift(e, path, inside)
	case querylang.DateDifference:
		return r.analyzeDiff(e, path, inside)
	case querylang.ToDate:
		return r.analyzeToDate(e, path, inside)
	case querylang.AtZone:
		return r.analyzeAtZone(e, path, inside)
	}
	if !e.Distinct && !spec.Accepts(len(e.Args)) {
		return r.error(path, spec.ArityError(len(e.Args)))
	}
	if spec.Rule == querylang.CollectionLookup {
		base, ok := r.analyze(e.Args[0], path+".args[0]", inside)
		if !ok {
			return expression{}, false
		}
		if base.field != nil && (base.returns == datasource.TypeArray || base.returns == datasource.TypeMap) {
			return r.analyzeAccess(domain.Expr{Kind: domain.ExprIndex, Args: e.Args}, path, inside)
		}
	}
	var values []expression
	var args []*queryplan.Expr
	var types []string
	for i, arg := range e.Args {
		value, ok := r.analyze(arg, fmt.Sprintf("%s.args[%d]", path, i), inside || sqlAggregate)
		if !ok {
			return expression{}, false
		}
		values, args, types = append(values, value), append(args, value.plan), append(types, value.returns)
	}
	out := combine(values...)
	if spec.Access == querylang.Statistical {
		if message := r.expressionAccess(out.refs, "aggregate"); message != "" {
			return r.error(path, message)
		}
	}
	returns, valid := spec.ResolveTypes(types)
	if e.Distinct && len(types) > 1 {
		returns, valid = datasource.TypeNumber, true
		for _, typ := range types {
			valid = valid && querylang.IsScalar(typ)
		}
	}
	if spec.Rule == querylang.ArrayContains && values[0].field != nil && values[0].field.column.Element != nil {
		valid = valid && values[0].field.column.Element.DataType == types[1]
	}
	if !valid {
		return r.error(path, fmt.Sprintf("%s has incompatible argument types: %s", fn, strings.Join(types, ", ")))
	}
	out.returns = returns
	switch spec.Access {
	case querylang.Presence:
		for _, value := range values {
			if !value.countable {
				if message := r.expressionAccess(value.refs, "filter"); message != "" {
					return r.error(path, message)
				}
			}
		}
	case querylang.Keys:
		column, ok := r.columnOf(e.Args[0])
		if values[0].field != nil {
			column, ok = &values[0].field.column, true
		}
		if !ok || !column.AllowMapKeys {
			return r.error(path, "this column does not allow its keys to be listed")
		}
		// The names are what was authorized, not a value read off the column, so the reference ends
		// here rather than being checked again as a projection of the map.
		out.refs = nil
	}
	if spec.Rule == querylang.Percentile && (values[1].aggregate || !groupCompatible(values[1], nil) || len(values[1].refs) != 0) {
		return r.error(path, "percentile probability must be a constant")
	}
	if spec.Rule == querylang.Percentile && e.Args[1].Kind == domain.ExprLiteral {
		probability, err := strconv.ParseFloat(e.Args[1].Value, 64)
		if err != nil || probability < 0 || probability > 1 {
			return r.error(path, "percentile probability must be between 0 and 1")
		}
	}
	if spec.Rule == querylang.ArrayContains {
		// PostgreSQL uses value = ANY(array); parenthesize a conditional value as a whole.
		args[1] = operand(values[1], 30, true)
	}
	if spec.Rule == querylang.Clock && r.momentOn != nil && queryplan.CanEncodeClock(*r.momentOn) {
		out.plan = operation(path, "the stored time column cannot encode the query clock", queryplan.ClockLiteral, "")
		out.plan.Moment, out.returns = *r.momentOn, r.momentOn.DataType
		return out, true
	}
	message := "this database cannot write " + fn
	if e.Distinct {
		message = "COUNT(DISTINCT ...) requires a database connection"
	}
	out.plan = operation(path, message, queryplan.Call, fn, args...)
	out.plan.Types, out.plan.Distinct = types, e.Distinct
	if e.Filter != nil {
		predicate, ok := r.aggregateFilter(*e.Filter, path)
		if !ok {
			return expression{}, false
		}
		out.plan.Filter = predicate.plan
	}
	if !spec.Available(r.engine) || (e.Distinct && !spec.AllowsDistinct(r.engine)) {
		return r.error(path, message)
	}
	// Discharge the input only after the function's own permissions have been satisfied.
	if spec.Access != querylang.Preserve {
		out.refs = nil
	}
	if sqlAggregate {
		out.aggregate, out.row, out.children = true, false, nil
		out.statisticResult = true
	}
	return out, true
}

// keepLegacyCTE accepts older structured questions that carry the body on each reference.
