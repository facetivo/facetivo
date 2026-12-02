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

func (r *resolver) aggregateFilter(predicate domain.Expr, path string) (expression, bool) {
	path += ".filter"
	value, ok := r.analyze(predicate, path, true)
	if !ok {
		return expression{}, false
	}
	if value.returns != datasource.TypeBoolean || value.window || value.aggregate {
		return r.error(path, "FILTER needs a boolean row predicate")
	}
	if message := checkReferences(value.refs, "filter"); message != "" {
		return r.error(path, message)
	}
	return value, true
}

func (r *resolver) analyzeWindow(e domain.Expr, path string) (expression, bool) {
	if e.Distinct {
		return r.error(path, "COUNT(DISTINCT ...) is not supported as a window function")
	}
	if !querylang.SyntaxAvailable(querylang.WindowOver, r.engine) {
		return r.error(path, "window functions require a database connection")
	}
	fn := strings.ToLower(strings.TrimSpace(e.Fn))
	spec, known := querylang.Function(fn)
	if !known || spec.Window == querylang.NoWindow || !spec.Available(r.engine) {
		return r.error(path, "unsupported window function "+fn)
	}
	offset := spec.Window == querylang.OffsetWindow
	aggregate := spec.Window == querylang.AggregateWindow
	if !aggregate && (len(e.Window.Order) == 0 || e.Window.Frame != nil || e.Filter != nil) {
		return r.error(path, "a ranking or offset window needs ORDER BY and takes neither a frame nor FILTER")
	}
	n := len(e.Args)
	if !spec.Accepts(n) {
		return r.error(path, "invalid argument count for window function "+fn)
	}
	var values []expression
	var args []*queryplan.Expr
	var types []string
	for i, arg := range e.Args {
		value, ok := r.analyze(arg, fmt.Sprintf("%s.args[%d]", path, i), false)
		if !ok {
			return expression{}, false
		}
		if value.window || opaqueOutput(value) {
			return r.error(path, "window arguments must be non-window scalar values")
		}
		values = append(values, value)
		args, types = append(args, value.plan), append(types, value.returns)
	}
	returns, valid := spec.ResolveTypes(types)
	if !valid {
		return r.error(path, fn+" window has incompatible argument types")
	}
	if offset {
		returns = types[0]
	}
	if !querylang.IsScalar(returns) {
		return r.error(path, "this window function requires a scalar argument")
	}
	if offset {
		if n >= 2 && !nonnegativeInteger(e.Args[1]) {
			return r.error(path, "a window offset must be a nonnegative integer literal")
		}
		if n == 3 && (types[2] != types[0] && types[2] != domain.TypeNull || values[2].aggregate || values[2].row || len(values[2].refs) != 0) {
			return r.error(path, "a window default must be a constant of the value's type")
		}
	}
	for _, value := range values {
		use := "show"
		if aggregate && spec.Access == querylang.Statistical {
			use = "aggregate"
		} else if aggregate && spec.Access == querylang.Presence && !value.countable {
			use = "filter"
		} else if aggregate {
			continue
		}
		if message := checkReferences(value.refs, use); message != "" {
			return r.error(path, message)
		}
	}
	// Window inputs are already checked at their point of use. Keep their SQL grouping
	// dependencies, including nested aggregates, independent of the window result.
	var filter *queryplan.Expr
	if e.Filter != nil {
		predicate, ok := r.aggregateFilter(*e.Filter, path)
		if !ok {
			return expression{}, false
		}
		values = append(values, predicate)
		if n == 0 {
			types = []string{datasource.TypeNumber}
		}
		filter = predicate.plan
	}
	var partition []*queryplan.Expr
	var ordering []queryplan.Sort[*queryplan.Expr]
	for i, key := range e.Window.Partition {
		value, ok := r.windowKey(key, fmt.Sprintf("%s.window.partition[%d]", path, i))
		if !ok {
			return expression{}, false
		}
		values = append(values, value)
		partition = append(partition, value.plan)
	}
	for i, key := range e.Window.Order {
		keyPath := fmt.Sprintf("%s.window.order[%d]", path, i)
		value, ok := r.windowKey(key.Expr, keyPath)
		if !ok {
			return expression{}, false
		}
		if key.Nulls != "" && key.Nulls != "first" && key.Nulls != "last" {
			return r.error(keyPath, "NULL ordering must be first or last")
		}
		values = append(values, value)
		ordering = append(ordering, queryplan.Sort[*queryplan.Expr]{Expression: value.plan, Desc: key.Desc, Nulls: key.Nulls})
	}
	frame := e.Window.Frame
	if !validRowsFrame(frame) || (frame != nil && len(ordering) == 0) {
		return r.error(path, "a ROWS frame needs ordered rows and valid boundaries")
	}
	special := !aggregate
	if !special {
		call := operation(path, "this database cannot write the window function "+fn, queryplan.Call, fn, args...)
		call.Types, call.Filter = types, filter
		args = []*queryplan.Expr{call}
	}
	out := combine(values...)
	out.refs = nil
	out.plan = queryplan.Node(queryplan.Window, fn, args...)
	out.plan.Window = &queryplan.WindowSpec{Partition: partition, Order: ordering, Frame: frame, NeedsDialectCall: special}
	out.returns, out.window = returns, true
	return out, true
}

func (r *resolver) windowKey(expr domain.Expr, path string) (expression, bool) {
	value, ok := r.analyze(expr, path, false)
	if !ok {
		return expression{}, false
	}
	if value.window || opaqueOutput(value) {
		return r.error(path, "a window key needs a scalar value without a window")
	}
	if message := checkReferences(value.refs, "show"); message != "" {
		return r.error(path, message)
	}
	return value, true
}

func nonnegativeInteger(expr domain.Expr) bool {
	n, err := strconv.Atoi(expr.Value)
	return expr.Kind == domain.ExprLiteral && expr.Type == datasource.TypeNumber && err == nil && n >= 0
}

func validRowsFrame(frame *domain.WindowFrame) bool {
	if frame == nil {
		return true
	}
	boundary := func(bound domain.WindowBoundary) (int, bool) {
		switch bound.Kind {
		case domain.WindowUnboundedPreceding:
			return -1 << 62, bound.Rows == 0
		case domain.WindowPreceding:
			return -bound.Rows, bound.Rows >= 0
		case domain.WindowCurrentRow:
			return 0, bound.Rows == 0
		case domain.WindowFollowing:
			return bound.Rows, bound.Rows >= 0
		case domain.WindowUnboundedFollowing:
			return 1 << 62, bound.Rows == 0
		default:
			return 0, false
		}
	}
	start, validStart := boundary(frame.Start)
	end, validEnd := boundary(frame.End)
	return validStart && validEnd && start <= end &&
		frame.End.Kind != domain.WindowUnboundedPreceding && frame.Start.Kind != domain.WindowUnboundedFollowing
}
