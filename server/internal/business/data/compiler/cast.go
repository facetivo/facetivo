package compiler

import (
	"strconv"

	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func (r *resolver) analyzeCast(e domain.Expr, fn, path string, inside bool) (expression, bool) {
	if len(e.Args) == 0 || r.engine == "local" {
		return r.error(path, "CAST needs a value and a database connection")
	}
	value, ok := r.analyze(e.Args[0], path+".args[0]", inside)
	if !ok {
		return expression{}, false
	}
	if !querylang.IsScalar(value.returns) {
		return r.error(path, "CAST can only convert scalar values")
	}
	target := fn[len("cast_"):]
	precision, scale := 0, 0
	if target == "decimal" {
		if len(e.Args) != 3 || !nonnegativeInteger(e.Args[1]) || !nonnegativeInteger(e.Args[2]) {
			return r.error(path, "DECIMAL needs integer precision and scale")
		}
		precision, _ = strconv.Atoi(e.Args[1].Value)
		scale, _ = strconv.Atoi(e.Args[2].Value)
		if precision < 1 || precision > 38 || scale > precision {
			return r.error(path, "DECIMAL requires precision from 1 to 38 and scale no larger than precision")
		}
	} else if len(e.Args) != 1 {
		return r.error(path, "CAST needs exactly one value")
	}
	var kind string
	switch target {
	case "integer", "decimal", "number":
		kind = datasource.TypeNumber
	case "text", "boolean", "date", "datetime":
		kind = target
	default:
		return r.error(path, "this database cannot perform the requested CAST")
	}
	out := combine(value)
	out.plan = operation(path, "this database cannot perform the requested CAST", queryplan.Cast, target, value.plan)
	out.plan.Precision, out.plan.Scale, out.returns = precision, scale, kind
	return out, true
}

func (r *resolver) analyzeArgExtremum(e domain.Expr, fn, path string, inside bool) (expression, bool) {
	if inside || len(e.Args) != 2 {
		return r.error(path, "arg_min and arg_max take a value and sort key outside an aggregate")
	}
	value, ok := r.analyze(e.Args[0], path+".args[0]", true)
	if !ok {
		return expression{}, false
	}
	key, ok := r.analyze(e.Args[1], path+".args[1]", true)
	if !ok {
		return expression{}, false
	}
	switch key.returns {
	case datasource.TypeNumber, datasource.TypeText, datasource.TypeDate, datasource.TypeDateTime, datasource.TypeInstant, datasource.TypeTime:
	default:
		return r.error(path, "the arg_min/arg_max sort key must be orderable")
	}
	if !querylang.IsScalar(value.returns) || value.aggregate || key.aggregate {
		return r.error(path, "arg_min and arg_max need scalar row expressions")
	}
	if message := checkReferences(value.refs, "show"); message != "" {
		return r.error(path, message)
	}
	if message := checkReferences(key.refs, "show"); message != "" {
		return r.error(path, message)
	}
	if r.inputRows.required && !r.inputRows.summarized {
		return r.error(path, "Aggregate before selecting a row with arg_min or arg_max.")
	}
	plan := operation(path, "this database cannot write "+fn, queryplan.Extremum, fn, value.plan, key.plan)
	return expression{plan: plan, returns: value.returns, aggregate: true, statisticResult: true, moment: value.moment, precedence: 100}, true
}
