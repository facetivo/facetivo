package data

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
)

func filterableAggregate(fn string) bool {
	switch fn {
	case "count", "sum", "avg", "min", "max", "percentile":
		return true
	default:
		return false
	}
}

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

func filteredArguments(condition string, args []string) []string {
	if len(args) == 0 {
		args = []string{"1"}
	}
	args[0] = "CASE WHEN " + condition + " THEN " + args[0] + " ELSE NULL END"
	return args
}

func (r *resolver) analyzeWindow(e domain.Expr, path string) (expression, bool) {
	if e.Distinct {
		return r.error(path, "COUNT(DISTINCT ...) is not supported as a window function")
	}
	if r.dialect.Name == "local" {
		return r.error(path, "window functions require a database connection")
	}
	fn := strings.ToLower(strings.TrimSpace(e.Fn))
	ranking := fn == "row_number" || fn == "rank" || fn == "dense_rank"
	offset := fn == "lag" || fn == "lead"
	aggregate := fn == "sum" || fn == "avg" || fn == "count" || fn == "min" || fn == "max"
	if !ranking && !offset && !aggregate {
		return r.error(path, "unsupported window function "+fn)
	}
	if (ranking || offset) && (len(e.Window.Order) == 0 || e.Window.Frame != nil || e.Filter != nil) {
		return r.error(path, "a ranking or offset window needs ORDER BY and takes neither a frame nor FILTER")
	}
	n := len(e.Args)
	if (ranking && n != 0) || (offset && (n < 1 || n > 3)) || (aggregate && fn != "count" && n != 1) || (fn == "count" && n > 1) {
		return r.error(path, "invalid argument count for window function "+fn)
	}
	var values []expression
	var args, types []string
	for i, arg := range e.Args {
		value, ok := r.analyze(arg, fmt.Sprintf("%s.args[%d]", path, i), false)
		if !ok {
			return expression{}, false
		}
		if value.window || opaqueOutput(value) {
			return r.error(path, "window arguments must be non-window scalar values")
		}
		values = append(values, value)
		args, types = append(args, value.sql), append(types, value.returns)
	}
	if (fn == "sum" || fn == "avg") && types[0] != datasource.TypeNumber {
		return r.error(path, "sum and avg windows need a numeric argument")
	}
	returns := datasource.TypeNumber
	if offset || fn == "min" || fn == "max" {
		returns = types[0]
		if !unionScalar(returns) {
			return r.error(path, "this window function requires a scalar argument")
		}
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
		if aggregate && fn != "count" {
			use = "aggregate"
		} else if aggregate && !value.countable {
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
	if e.Filter != nil {
		predicate, ok := r.aggregateFilter(*e.Filter, path)
		if !ok {
			return expression{}, false
		}
		values = append(values, predicate)
		if n == 0 {
			types = []string{datasource.TypeNumber}
		}
		args = filteredArguments(predicate.sql, args)
	}
	var partition, ordering []string
	for i, key := range e.Window.Partition {
		value, ok := r.windowKey(key, fmt.Sprintf("%s.window.partition[%d]", path, i))
		if !ok {
			return expression{}, false
		}
		values = append(values, value)
		partition = append(partition, value.sql)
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
		ordering = append(ordering, r.dialect.SortSQL(dialect.Sort{Expression: value.sql, Desc: key.Desc, Nulls: key.Nulls}))
	}
	frame, ok := rowsFrameSQL(e.Window.Frame)
	if !ok || (frame != "" && len(ordering) == 0) {
		return r.error(path, "a ROWS frame needs ordered rows and valid boundaries")
	}
	var call string
	if ranking || offset {
		call, frame = r.dialect.WindowCall(fn, args, frame)
	} else {
		call, ok = r.dialect.Call(fn, args, types)
		if !ok {
			return r.error(path, "this database cannot write the window function "+fn)
		}
	}
	clauses := make([]string, 0, 3)
	if len(partition) > 0 {
		clauses = append(clauses, "PARTITION BY "+strings.Join(partition, ", "))
	}
	if len(ordering) > 0 {
		clauses = append(clauses, "ORDER BY "+strings.Join(ordering, ", "))
	}
	if frame != "" {
		clauses = append(clauses, frame)
	}
	out := combine(values...)
	out.refs = nil
	out.sql, out.returns, out.window = call+" OVER ("+strings.Join(clauses, " ")+")", returns, true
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

func rowsFrameSQL(frame *domain.WindowFrame) (string, bool) {
	if frame == nil {
		return "", true
	}
	boundary := func(bound domain.WindowBoundary) (string, int, bool) {
		switch bound.Kind {
		case domain.WindowUnboundedPreceding:
			return "UNBOUNDED PRECEDING", -1 << 62, bound.Rows == 0
		case domain.WindowPreceding:
			return strconv.Itoa(bound.Rows) + " PRECEDING", -bound.Rows, bound.Rows >= 0
		case domain.WindowCurrentRow:
			return "CURRENT ROW", 0, bound.Rows == 0
		case domain.WindowFollowing:
			return strconv.Itoa(bound.Rows) + " FOLLOWING", bound.Rows, bound.Rows >= 0
		case domain.WindowUnboundedFollowing:
			return "UNBOUNDED FOLLOWING", 1 << 62, bound.Rows == 0
		default:
			return "", 0, false
		}
	}
	start, a, validStart := boundary(frame.Start)
	end, b, validEnd := boundary(frame.End)
	return "ROWS BETWEEN " + start + " AND " + end, validStart && validEnd && a <= b &&
		frame.End.Kind != domain.WindowUnboundedPreceding && frame.Start.Kind != domain.WindowUnboundedFollowing
}
