package compiler

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

func (r *resolver) analyzeAccess(e domain.Expr, path string, inside bool) (expression, bool) {
	arity := 1
	if e.Kind == domain.ExprIndex {
		arity = 2
	}
	if len(e.Args) != arity || e.Name != "" || e.From != "" || e.Fn != "" || e.Op != "" ||
		e.Grain != "" || e.Zone != "" || e.Type != "" || e.Value != "" || len(e.Whens) != 0 || e.Else != nil ||
		(e.Kind == domain.ExprField && !querylang.PlainName(e.Field)) || (e.Kind == domain.ExprIndex && e.Field != "") {
		return r.error(path, "invalid field or index expression")
	}
	base, ok := r.analyze(e.Args[0], path+".args[0]", inside)
	if !ok {
		return expression{}, false
	}
	if base.field == nil {
		return r.error(path, "this value has no declared field structure")
	}
	parent := base.field
	origin := &fieldOrigin{dataset: parent.dataset, path: parent.path,
		deps: append([]reference(nil), parent.deps...), expanded: parent.expanded}
	var sql *queryplan.Expr
	if e.Kind == domain.ExprField {
		if base.returns != datasource.TypeStruct {
			return r.error(path, "only a struct has named fields")
		}
		found := false
		for _, field := range parent.column.Fields {
			if field.Name == e.Field {
				origin.column, found = field, true
				break
			}
		}
		if !found {
			return r.error(path, fmt.Sprintf("no declared field %q in %q", e.Field, parent.path))
		}
		origin.path += "." + e.Field
		sql = operation(path, "this database cannot access struct fields", queryplan.Field, e.Field, base.plan)
	} else {
		kind, keyType := base.returns, datasource.TypeNumber
		switch kind {
		case datasource.TypeArray:
			if parent.column.Element == nil {
				return r.error(path, "this array has no declared element type")
			}
			selector := e.Args[1]
			index, err := strconv.ParseInt(selector.Value, 10, 32)
			if selector.Kind != domain.ExprLiteral || selector.Type != datasource.TypeNumber || err != nil || index < 1 {
				return r.error(path+".args[1]", "an array index is a positive integer literal, starting at 1")
			}
			origin.column = *parent.column.Element
			origin.path += "[]"
		case datasource.TypeMap:
			if parent.column.Key == nil || parent.column.Value == nil {
				return r.error(path, "this map has no declared key or value type")
			}
			keyType, origin.column = parent.column.Key.DataType, *parent.column.Value
			origin.path += "{}"
		default:
			if shape, legacy := datasource.MapShapeOf(kind); legacy {
				keyType = shape.Key
				origin.column = parent.column
				origin.column.DataType = shape.Value
				kind = datasource.TypeMap
			} else {
				return r.error(path, "only an array or map can be indexed")
			}
		}
		selector, good := r.analyze(e.Args[1], path+".args[1]", inside)
		if !good {
			return expression{}, false
		}
		if selector.returns != keyType || selector.aggregate {
			return r.error(path+".args[1]", "the selector must match the declared key type and may not aggregate")
		}
		if message := r.expressionAccess(selector.refs, "filter"); message != "" {
			return r.error(path+".args[1]", message)
		}
		for _, ref := range selector.refs {
			ref.condition, ref.selector = true, true
			origin.deps = append(origin.deps, ref)
		}
		sql = operation(path, "this database cannot index arrays or maps", queryplan.Index, "", base.plan, selector.plan)
		sql.Type = kind
	}
	return expression{plan: sql, returns: origin.column.DataType, refs: fieldReferences(origin),
		aggregate: base.aggregate, row: base.row, children: []expression{base}, precedence: 100,
		countable: true, moment: queryplan.MomentOf(origin.column), field: origin}, true
}

func (r *resolver) analyze(e domain.Expr, path string, insideAggregate bool) (expression, bool) {
	// Reject expression subqueries on every compiler path, independently of parser checks.
	if e.Query != nil || e.Kind == domain.ExprExists {
		return r.error(path, "exists and in subqueries are not supported; use FROM or JOIN")
	}
	if e.Kind != domain.ExprCall && (e.Distinct || e.Window != nil || e.Filter != nil) {
		return r.error(path, "only a function call can use DISTINCT, FILTER or OVER")
	}
	switch e.Kind {
	case domain.ExprField, domain.ExprIndex:
		return r.analyzeAccess(e, path, insideAggregate)
	case domain.ExprColumn:
		alias := e.From
		if alias == "" {
			alias = r.own
		}
		table, ok := r.sources[alias]
		if !ok {
			return r.error(path, fmt.Sprintf("%q is not a source of this question", e.From))
		}
		found, ok := table[e.Name]
		if !ok {
			if value, hasAlias := r.clauseAliases[e.Name]; e.From == "" && e.Grain == "" && hasAlias {
				found = name{value: value}
			} else {
				return r.error(path, fmt.Sprintf("no column or measure named %q", e.Name))
			}
		}
		if found.measureError != "" {
			return r.error(path, found.measureError)
		}
		value := found.value
		if insideAggregate && value.aggregate {
			return r.error(path, fmt.Sprintf("%q is already a measure, so it may not sit inside another aggregate", e.Name))
		}
		if e.Grain == "" {
			return value, true
		}
		if found.column == nil {
			// A derived source has no declaration of its own, but its outputs still carry the moment
			// they were read from. A bucket over one is the same round, with no second permission
			// path and no declaration to invent.
			at := value.moment
			if at.DataType != datasource.TypeDate && at.DataType != datasource.TypeDateTime &&
				at.DataType != datasource.TypeInstant && at.DataType != datasource.TypeTime &&
				!(at.DataType == datasource.TypeNumber && (at.EpochUnit != "" || at.Layout != "")) {
				// A measure or an ordinary derived name has no moment to read at a grain: allowing
				// one would be a second, unchecked way to bucket an answer.
				return r.error(path, fmt.Sprintf("%q is not a column of this dataset", e.Name))
			}
			at.Target = e.Zone
			sql := operation(path, fmt.Sprintf("this database cannot read %q by the %s", e.Name, e.Grain), queryplan.TruncateTime, e.Grain, operand(value, 50, false))
			sql.Moment = at
			value.plan, value.countable, value.precedence = sql, false, 100
			if at.DataType == datasource.TypeNumber && at.Layout != "" {
				value.returns = datasource.TypeDateTime
				value.moment = bucketMoment(at)
			}
			return value, true
		}
		column := *found.column
		if !column.Temporal {
			return r.error(path, fmt.Sprintf("%q is not a time, so it has no grain", e.Name))
		}
		if !domain.IsGrain(e.Grain) || !grainFits(column, e.Grain) {
			return r.error(path, fmt.Sprintf("%q is a %s: it is read by %s, not by the %s", e.Name, column.DataType, strings.Join(grainsFor(column), ", "), e.Grain))
		}
		roundSQL := value.plan
		if column.DataType == datasource.TypeNumber {
			roundSQL = operand(value, 50, false)
		}
		at := queryplan.MomentOf(column)
		at.Target = e.Zone
		sql := operation(path, fmt.Sprintf("this database cannot read %q by the %s", e.Name, e.Grain), queryplan.TruncateTime, e.Grain, roundSQL)
		sql.Moment = at
		value.plan, value.countable, value.precedence = sql, false, 100
		// The same rule the other grain path states: what a bucket is, is a reading of the clock it
		// was cut in. A text column is the one that does not change — a slice is still the text.
		switch column.DataType {
		case datasource.TypeDate, datasource.TypeDateTime, datasource.TypeInstant, datasource.TypeNumber:
			value.returns = datasource.TypeDateTime
			value.moment = bucketMoment(at)
		}
		return value, true
	case domain.ExprLiteral:
		if e.Type == domain.TypeNull && e.Value == "" {
			return expression{plan: literalPlan(e, path), returns: domain.TypeNull, precedence: 100}, true
		}
		if e.Type != domain.TypeNull && !datasource.KnownType(e.Type) {
			return r.error(path, fmt.Sprintf("%q is not a kind of value", e.Type))
		}
		if !querylang.ValidLiteral(e.Type, e.Value) {
			return r.error(path, fmt.Sprintf("%q is not a %s", e.Value, e.Type))
		}
		sql := literalPlan(e, path)
		if layout, temporal := queryplan.TemporalLiteralLayout(e.Type, e.Value); temporal {
			if _, err := time.Parse(layout, e.Value); err != nil {
				return r.error(path, fmt.Sprintf("%q is not a valid %s literal", e.Value, e.Type))
			}
			sql.Op = queryplan.TemporalLiteral
		}
		return expression{plan: sql, returns: e.Type, precedence: 100}, true
	case domain.ExprCall:
		if e.Window != nil {
			if insideAggregate || r.publishingMeasure {
				return r.error(path, "a window cannot be used inside an aggregate or published measure")
			}
			return r.analyzeWindow(e, path)
		}
		return r.analyzeCall(e, path, insideAggregate)
	case domain.ExprBinary:
		return r.analyzeBinary(e, path, insideAggregate)
	case domain.ExprUnary:
		if !oneSided(e.Op) {
			return r.error(path, fmt.Sprintf("%q is not an operator that takes one side", e.Op))
		}
		if len(e.Args) != 1 {
			return r.error(path, fmt.Sprintf("%q takes one side", e.Op))
		}
		value, ok := r.analyze(e.Args[0], path+".args[0]", insideAggregate)
		if !ok {
			return expression{}, false
		}
		out := combine(value)
		out.returns = datasource.TypeBoolean
		if e.Op == domain.OpNot {
			if value.returns != datasource.TypeBoolean {
				return r.error(path, "not takes a boolean")
			}
			out.plan = queryplan.Node(queryplan.Not, "", value.plan)
		} else {
			out.plan = operation(path, "this database cannot write "+e.Op, queryplan.Compare, e.Op, operand(value, 30, true))
		}
		out.precedence = 30
		if e.Op == domain.OpNot {
			out.precedence = 20
		}
		refs := append([]reference(nil), out.refs...)
		for i := range refs {
			refs[i].condition = true
		}
		out.refs = refs
		return out, true
	case domain.ExprCase:
		if len(e.Whens) == 0 {
			return r.error(path, "a case needs at least one when")
		}
		out := expression{precedence: 100}
		var branches []*queryplan.Expr
		parts := []expression{}
		for i, arm := range e.Whens {
			cond, ok := r.analyze(arm.Cond, fmt.Sprintf("%s.whens[%d].cond", path, i), insideAggregate)
			if !ok {
				return expression{}, false
			}
			if cond.returns != datasource.TypeBoolean {
				return r.error(path, "a case condition must be boolean")
			}
			then, ok := r.analyze(arm.Then, fmt.Sprintf("%s.whens[%d].then", path, i), insideAggregate)
			if !ok {
				return expression{}, false
			}
			if out.returns == "" || out.returns == domain.TypeNull {
				out.returns = then.returns
			} else if then.returns != domain.TypeNull && out.returns != then.returns {
				return r.error(path, "case branches must have matching types")
			}
			conditionRefs := append([]reference(nil), cond.refs...)
			for i := range conditionRefs {
				conditionRefs[i].condition = true
			}
			cond.refs = conditionRefs
			parts = append(parts, cond, then)
			branches = append(branches, cond.plan, then.plan)
		}
		if e.Else != nil {
			value, ok := r.analyze(*e.Else, path+".else", insideAggregate)
			if !ok {
				return expression{}, false
			}
			if out.returns == domain.TypeNull {
				out.returns = value.returns
			} else if value.returns != domain.TypeNull && value.returns != out.returns {
				return r.error(path, "case branches must have matching types")
			}
			parts = append(parts, value)
			branches = append(branches, value.plan)
		}
		combined := combine(parts...)
		out.refs, out.aggregate, out.window, out.children = combined.refs, combined.aggregate, combined.window, combined.children
		out.plan = queryplan.Node(queryplan.Case, "", branches...)
		return out, true
	case domain.ExprList:
		return r.error(path, "a list is only valid on the right of in")
	default:
		return r.error(path, fmt.Sprintf("%q is not a kind of expression this build knows", e.Kind))
	}
}

func operand(value expression, precedence int, right bool) *queryplan.Expr {
	if value.precedence < precedence || (right && value.precedence == precedence) {
		return queryplan.Node(queryplan.Parentheses, "", value.plan)
	}
	return value.plan
}

// comparison is the set of operators that ask about a value rather than compute one. Only those put
// a column and a moment side by side, and only there does `now` have a clock to be written in.
func comparison(op string) bool {
	switch op {
	case domain.OpEq, domain.OpNe, domain.OpGt, domain.OpGte, domain.OpLt, domain.OpLte,
		domain.OpDistinct, domain.OpNotDistinct, domain.OpIn, domain.OpNotIn:
		return true
	}
	return false
}

func (r *resolver) analyzeBinary(e domain.Expr, path string, inside bool) (expression, bool) {
	if !knownOp(e.Op) {
		return r.error(path, fmt.Sprintf("%q is not an operator this build knows", e.Op))
	}
	if oneSided(e.Op) {
		return r.error(path, fmt.Sprintf("%q takes one side", e.Op))
	}
	if len(e.Args) != 2 {
		return r.error(path, fmt.Sprintf("%q takes two sides", e.Op))
	}
	left, ok := r.analyze(e.Args[0], path+".args[0]", inside)
	if !ok {
		return expression{}, false
	}
	var right expression
	if orderedComparison(e.Op) && !sortableMoment(left.moment) {
		return r.error(path, "this stored time layout cannot be compared by range without changing the time column")
	}
	if e.Op == domain.OpIn || e.Op == domain.OpNotIn {
		list := e.Args[1]
		if list.Kind != domain.ExprList || list.Query != nil || len(list.Args) == 0 {
			return r.error(path+".args[1]", "in requires a nonempty value list; subqueries are not supported")
		}
		var sqls []*queryplan.Expr
		values := []expression{}
		for i, entry := range list.Args {
			entryPath := fmt.Sprintf("%s.args[1].args[%d]", path, i)
			value, ok := r.analyze(entry, entryPath, inside)
			if !ok {
				return expression{}, false
			}
			if err := bindTimeBoundary(entry, &value, left); err != nil {
				return r.error(entryPath, err.Error())
			}
			if value.returns != domain.TypeNull && value.returns != left.returns {
				return r.error(path, "in values must match the left operand type")
			}
			values, sqls = append(values, value), append(sqls, value.plan)
		}
		right = combine(values...)
		right.plan = queryplan.Node(queryplan.List, "", sqls...)
	} else {
		// The column on the left is what the right-hand moment has to be written for: `now` becomes
		// the instant it stands for, in that column's clock, so the engine can fold it and a
		// partition can be pruned. Only while this side is read, and only for a comparison.
		outer := r.momentOn
		if comparison(e.Op) && left.moment.DataType != "" {
			hint := left.moment
			// A date keeps no clock of its own — the day it names is the same day everywhere — but
			// the column may still have declared which one its days were cut in, and that is what
			// decides where "seven days ago" falls.
			if hint.Zone == "" && len(left.refs) == 1 {
				hint.Zone = left.refs[0].column.TimeZone()
			}
			r.momentOn = &hint
		}
		right, ok = r.analyze(e.Args[1], path+".args[1]", inside)
		r.momentOn = outer
		if !ok {
			return expression{}, false
		}
		if orderedComparison(e.Op) && !sortableMoment(right.moment) {
			return r.error(path, "this stored time layout cannot be compared by range without changing the time column")
		}
		for _, pair := range []struct {
			literal domain.Expr
			value   *expression
			column  expression
		}{{e.Args[1], &right, left}, {e.Args[0], &left, right}} {
			if !comparison(e.Op) {
				break
			}
			if err := bindTimeBoundary(pair.literal, pair.value, pair.column); err != nil {
				return r.error(path, err.Error())
			}
			if (pair.column.moment.Layout != "" || pair.column.moment.EpochUnit != "") &&
				pair.value.returns != pair.column.returns && pair.value.returns != domain.TypeNull {
				return r.error(path, "use a typed date or timestamp literal or a value in the stored time format")
			}
		}
	}
	out := combine(left, right)
	out.returns, out.precedence = datasource.TypeBoolean, 30
	operationKind := queryplan.Compare
	switch e.Op {
	case domain.OpAdd, domain.OpSub, domain.OpMul, domain.OpDiv, domain.OpMod:
		if left.returns != datasource.TypeNumber || right.returns != datasource.TypeNumber {
			return r.error(path, "arithmetic requires two numbers")
		}
		operationKind = queryplan.Arithmetic
		out.returns, out.precedence = datasource.TypeNumber, 40
		if e.Op == domain.OpMul || e.Op == domain.OpDiv || e.Op == domain.OpMod {
			out.precedence = 50
		}
	case domain.OpAnd, domain.OpOr:
		if left.returns != datasource.TypeBoolean || right.returns != datasource.TypeBoolean {
			return r.error(path, "and/or require two booleans")
		}
		out.plan = queryplan.Node(queryplan.AndOr, e.Op, left.plan, right.plan)
		out.precedence = 100
		refs := append([]reference(nil), out.refs...)
		for i := range refs {
			refs[i].condition = true
		}
		out.refs = refs
		return out, true
	case domain.OpLike:
		if left.returns != datasource.TypeText || right.returns != datasource.TypeText {
			return r.error(path, "like requires two text values")
		}
	}
	if operationKind == queryplan.Arithmetic {
		lhs, rhs := operand(left, out.precedence, false), operand(right, out.precedence, true)
		out.plan = queryplan.Node(operationKind, e.Op, lhs, rhs)
	} else {
		if isOpaque(left.returns) || isOpaque(right.returns) {
			return r.error(path, "opaque states require an explicit set operation")
		}
		out.plan = operation(path, "this database cannot write "+e.Op, queryplan.Compare, e.Op, operand(left, 30, true), operand(right, 30, true))
		// A comparison can be carried through aliases before a statistic consumes it.
		refs := append([]reference(nil), out.refs...)
		for i := range refs {
			refs[i].condition = true
		}
		out.refs = refs
	}
	return out, true
}

func operation(path, message string, op queryplan.Operation, name string, args ...*queryplan.Expr) *queryplan.Expr {
	node := queryplan.Node(op, name, args...)
	node.Failure = queryplan.Failure{Path: path, Message: message}
	return node
}

func literalPlan(expr domain.Expr, path string) *queryplan.Expr {
	node := operation(path, fmt.Sprintf("%q is not a %s", expr.Value, expr.Type), queryplan.Literal, "")
	node.Type, node.Value = expr.Type, expr.Value
	return node
}
