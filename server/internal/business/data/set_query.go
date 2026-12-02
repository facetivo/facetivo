package data

import (
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

func (c *queryCompiler) union(q *domain.Question, depth int) (compiledQuestion, map[string]string) {
	out := compiledQuestion{outputs: map[string]expression{}}
	fail := func(path, message string) (compiledQuestion, map[string]string) {
		return out, map[string]string{path: message}
	}
	if len(q.UnionAll) < 2 || q.From != (domain.Source{}) || len(q.Select)+len(q.Joins)+len(q.Where)+len(q.Group)+len(q.GroupKeys)+len(q.GroupSets)+len(q.Having) != 0 || q.Distinct {
		return fail("unionAll", "UNION ALL needs at least two complete SELECT branches")
	}
	set := &queryplan.Bound{}
	out.rows.summarized = true
	var names []string
	for i, branch := range q.UnionAll {
		path := fmt.Sprintf("unionAll[%d]", i)
		inner, fields := c.question(branch, depth+1)
		if len(fields) != 0 {
			return out, prefixedFields(path, fields)
		}
		out.rows.required = out.rows.required || inner.rows.required
		out.rows.summarized = out.rows.summarized && inner.rows.summarized
		keys := inner.plan.Select
		if i > 0 && len(keys) != len(names) {
			return fail(path, "UNION ALL branches must return the same number of columns")
		}
		for j, key := range keys {
			value := inner.outputs[key.Alias]
			if !unionScalar(value.returns) {
				return fail(path, "UNION ALL columns must be scalar values")
			}
			if i == 0 {
				names = append(names, key.Alias)
				out.outputs[key.Alias] = expression{returns: value.returns, refs: append([]reference(nil), value.refs...), moment: value.moment,
					statisticResult: value.statisticResult && !value.window && inner.rows.summarized}
				continue
			}
			previous := out.outputs[names[j]]
			if previous.returns != value.returns && previous.returns != domain.TypeNull && value.returns != domain.TypeNull {
				return fail(path, fmt.Sprintf("UNION ALL column %d has incompatible types %s and %s", j+1, previous.returns, value.returns))
			}
			if previous.returns == domain.TypeNull {
				previous.returns, previous.moment = value.returns, value.moment
			} else if value.returns != domain.TypeNull && previous.moment != value.moment {
				return fail(path, fmt.Sprintf("UNION ALL column %d uses different time representations", j+1))
			}
			previous.refs = append(previous.refs, value.refs...)
			previous.statisticResult = previous.statisticResult && value.statisticResult && !value.window && inner.rows.summarized
			out.outputs[names[j]] = previous
		}
		set.UnionAll = append(set.UnionAll, inner.plan)
	}
	if out.rows.required {
		if !out.rows.summarized && (depth == 1 || q.Limit != 0 || q.LimitZero || q.Offset != 0) {
			return fail("unionAll", aggregateResultRequired)
		}
		if depth == 1 {
			metric := false
			for _, value := range out.outputs {
				metric = metric || value.statisticResult
			}
			if !metric {
				return fail("unionAll", "Each UNION ALL branch must return an aggregate or measure in the same output column.")
			}
		}
	}
	asked := &out.plan
	asked.From = queryplan.Base[*queryplan.Expr]{Query: set}
	asked.FromAlias = "__facetivo_union"
	asked.Limit, asked.Offset, asked.LimitZero = q.Limit, q.Offset, q.LimitZero
	if depth == 1 {
		asked.With = c.withs
		if !q.LimitZero {
			asked.Limit = clampLimit(q.Limit)
		}
	}
	for _, name := range names {
		value := out.outputs[name]
		value.plan, value.row, value.precedence = queryplan.Ref("", name), true, 100
		if depth == 1 {
			if message := checkReferences(value.refs, "show"); message != "" {
				return fail("unionAll", message)
			}
		}
		out.outputs[name] = value
		asked.Select = append(asked.Select, queryplan.Selection[*queryplan.Expr]{Alias: name, Expression: value.plan, Returns: value.returns})
	}
	for i := range set.UnionAll {
		for j, name := range names {
			selection := &set.UnionAll[i].Select[j]
			if selection.Returns == domain.TypeNull {
				selection.Expression = &queryplan.Expr{Op: queryplan.SetNull, Type: out.outputs[name].returns, Args: []*queryplan.Expr{selection.Expression}}
			}
		}
	}
	for i, order := range q.Order {
		path := fmt.Sprintf("order[%d]", i)
		value, found := out.outputs[order.Expr.Name]
		if !found || order.Expr.Kind != domain.ExprColumn || order.Expr.From != "" || order.Expr.Grain != "" || order.Expr.Query != nil {
			return fail(path, "ORDER BY after UNION ALL must name an output column")
		}
		if order.Nulls != "" && order.Nulls != "first" && order.Nulls != "last" {
			return fail(path, "NULL ordering must be first or last")
		}
		if message := checkReferences(value.refs, "show"); message != "" {
			return fail(path, message)
		}
		asked.Order = append(asked.Order, queryplan.Sort[*queryplan.Expr]{Expression: value.plan, Desc: order.Desc, Nulls: order.Nulls})
	}
	return out, nil
}

func unionScalar(kind string) bool {
	switch kind {
	case domain.TypeNull, datasource.TypeText, datasource.TypeNumber, datasource.TypeBoolean, datasource.TypeDate, datasource.TypeDateTime, datasource.TypeTime, datasource.TypeInstant:
		return true
	default:
		return false
	}
}
