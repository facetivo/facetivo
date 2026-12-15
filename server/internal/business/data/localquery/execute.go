package localquery

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

// A frame executes a bound plan over one table of platform-owned rows.
type frame struct {
	*queryplan.LocalTable
	at map[string]int
}

func frameOf(table *queryplan.LocalTable) *frame {
	out := &frame{LocalTable: table, at: make(map[string]int, len(table.Columns))}
	for i, column := range table.Columns {
		out.at[column.Name] = i
	}
	return out
}

type frameRow []any

// Validate checks whether the in-process executor supports the bound query.
func Validate(plan queryplan.Bound, aggregateOnly bool) error {
	if len(plan.Select) == 0 {
		return fmt.Errorf("a question with nothing selected has no answer")
	}
	if len(plan.Joins) > 0 {
		return fmt.Errorf("a join is not answered over rows the platform keeps: no engine is involved, so there is nothing to join them with")
	}
	if plan.From.Query != nil || plan.From.Local == nil || len(plan.With)+len(plan.UnionAll) != 0 {
		return fmt.Errorf("a nested question is not answered over rows the platform keeps; ask it as its own question")
	}
	grouped := len(plan.Group)+len(plan.GroupKeys)+len(plan.GroupSets)+len(plan.Having) > 0
	if grouped {
		if _, _, supported := groupedFrameCount(plan); !aggregateOnly || !supported {
			return fmt.Errorf("grouping is an answer an engine gives; this table is read row by row")
		}
	}
	count := wholeFrameCount(plan)
	var invalid error
	plan.Walk(func(expression *queryplan.Expr) {
		expression.Walk(func(node *queryplan.Expr) {
			if invalid != nil {
				return
			}
			switch node.Op {
			case queryplan.Column, queryplan.Literal, queryplan.TemporalLiteral, queryplan.Parentheses,
				queryplan.Compare, queryplan.Arithmetic, queryplan.AndOr, queryplan.Not, queryplan.List, queryplan.Case:
			case queryplan.Call:
				if !frameCountStar(node) && !querylang.LocalScalar(node.Name) {
					invalid = fmt.Errorf("%s cannot be computed over rows the platform keeps", node.Name)
				} else if frameCountStar(node) && !count && !grouped {
					invalid = fmt.Errorf("counting and summing are answers an engine gives; this table is read row by row")
				}
			default:
				invalid = fmt.Errorf("a %q expression cannot be read over rows the platform keeps", node.Op)
			}
		})
	})
	return invalid
}

// Execute answers a validated bound query over the rows stored inside its plan.
func Execute(plan queryplan.Bound) ([]string, [][]any, error) {
	return frameOf(plan.From.Local).answer(plan)
}

func (f *frame) answer(plan queryplan.Bound) ([]string, [][]any, error) {
	kept := make([]frameRow, 0, len(f.Rows))
	for _, values := range f.Rows {
		row := frameRow(values)
		ok := true
		for _, condition := range plan.Where {
			value, err := f.value(condition, row)
			if err != nil {
				return nil, nil, err
			}
			if truth(value) != true {
				ok = false
				break
			}
		}
		if ok {
			kept = append(kept, row)
		}
	}

	names := make([]string, len(plan.Select))
	for i, item := range plan.Select {
		names[i] = item.Alias
	}

	if plan.LimitZero {
		return names, [][]any{}, nil
	}
	// `count(*)` is the one collapse that reads nothing: it counts rows, and every engine counts the
	// same rows. Anything that looks inside a value — count of a column, sum, average — is left to an
	// engine, because there the answer depends on how NULL and type are read.
	if wholeFrameCount(plan) {
		if plan.Offset > 0 {
			return names, [][]any{}, nil
		}
		return names, [][]any{{float64(len(kept))}}, nil
	}

	out := make([][]any, 0, len(kept))
	keys, count, grouping := groupedFrameCount(plan)
	groupRows := map[string][]any{}
	for _, row := range kept {
		var key string
		if grouping {
			values := make([]any, len(keys))
			for i, expr := range keys {
				value, err := f.value(expr, row)
				if err != nil {
					return nil, nil, err
				}
				values[i] = value
			}
			encoded, err := json.Marshal(values)
			if err != nil {
				return nil, nil, err
			}
			key = string(encoded)
			if line := groupRows[key]; line != nil {
				line[count] = line[count].(float64) + 1
				continue
			}
		}
		line := make([]any, len(plan.Select))
		for i, item := range plan.Select {
			if grouping && i == count {
				line[i] = float64(1)
				continue
			}
			value, err := f.value(item.Expression, row)
			if err != nil {
				return nil, nil, err
			}
			line[i] = value
		}
		if grouping {
			groupRows[key] = line
		}
		out = append(out, line)
	}

	if plan.Distinct {
		seen := make(map[string]bool, len(out))
		distinct := out[:0]
		for _, row := range out {
			encoded, err := json.Marshal(row)
			if err != nil {
				return nil, nil, err
			}
			if key := string(encoded); !seen[key] {
				seen[key] = true
				distinct = append(distinct, row)
			}
		}
		out = distinct
	}
	if len(plan.Order) > 0 {
		if err := sortAnswer(out, plan.Select, plan.Order); err != nil {
			return nil, nil, err
		}
	}

	start := plan.Offset
	if start > len(out) {
		start = len(out)
	}
	out = out[start:]
	if plan.Limit > 0 && len(out) > plan.Limit {
		out = out[:plan.Limit]
	}
	return names, out, nil
}

// sortAnswer orders the answer by the selections it names.
func sortAnswer(rows [][]any, selections []queryplan.Selection[*queryplan.Expr], order []queryplan.Sort[*queryplan.Expr]) error {
	positions := make([]int, len(order))
	for k, entry := range order {
		position := -1
		for i, selection := range selections {
			if entry.Expression.Op == queryplan.Column && entry.Expression.Qualifier == "" && entry.Expression.Name == selection.Alias ||
				entry.Expression.Identity() == selection.Expression.Identity() {
				position = i
				break
			}
		}
		if position < 0 {
			return fmt.Errorf("order must name a column this answer carries")
		}
		positions[k] = position
	}
	sort.SliceStable(rows, func(a, b int) bool {
		for k, entry := range order {
			position := positions[k]
			left, right := rows[a][position], rows[b][position]
			if entry.Nulls != "" && (left == nil) != (right == nil) {
				return (left == nil) == (entry.Nulls == "first")
			}
			kind := selections[position].Returns
			if same, ok := compareValues(kind, kind, left, right); ok && same != 0 {
				if entry.Desc {
					return same > 0
				}
				return same < 0
			}
		}
		return false
	})
	return nil
}

func (f *frame) value(expr *queryplan.Expr, row frameRow) (any, error) {
	switch expr.Op {
	case queryplan.Column:
		position, ok := f.at[expr.Name]
		if !ok {
			return nil, fmt.Errorf("%q is not a column of this table", expr.Name)
		}
		if position >= len(row) {
			return nil, nil
		}
		return row[position], nil
	case queryplan.Literal, queryplan.TemporalLiteral:
		return literalValue(expr)
	case queryplan.Parentheses:
		return f.value(expr.Args[0], row)
	case queryplan.Not:
		value, err := f.value(expr.Args[0], row)
		if err != nil || value == nil {
			return nil, err
		}
		return truth(value) == false, nil
	case queryplan.Compare, queryplan.Arithmetic, queryplan.AndOr:
		return f.binary(expr, row)
	case queryplan.Case:
		for i := 0; i+1 < len(expr.Args); i += 2 {
			condition, err := f.value(expr.Args[i], row)
			if err != nil {
				return nil, err
			}
			if truth(condition) == true {
				return f.value(expr.Args[i+1], row)
			}
		}
		if len(expr.Args)%2 != 0 {
			return f.value(expr.Args[len(expr.Args)-1], row)
		}
		return nil, nil
	case queryplan.Call:
		args := make([]any, len(expr.Args))
		for i, arg := range expr.Args {
			value, err := f.value(arg, row)
			if err != nil {
				return nil, err
			}
			args[i] = value
		}
		return querylang.EvalLocal(expr.Name, args)
	}
	return nil, fmt.Errorf("a %q expression cannot be read over rows the platform keeps", expr.Op)
}

func (f *frame) kind(expr *queryplan.Expr) string {
	for expr.Op == queryplan.Parentheses {
		expr = expr.Args[0]
	}
	if expr.Op == queryplan.Column {
		return f.Columns[f.at[expr.Name]].Type
	}
	return expr.Type
}

// Only declared times use chronological comparison. Ordinary text and encoded
// partition keys keep their storage order.
func compareValues(lhs, rhs string, left, right any) (int, bool) {
	a, aText := left.(string)
	b, bText := right.(string)
	if !aText || !bText || lhs != rhs {
		return querylang.CompareLocal(left, right)
	}
	switch lhs {
	case datasource.TypeInstant, datasource.TypeDateTime, datasource.TypeTime:
		// A panel may send the local clock without an offset. In-process
		// datasets have no connection clock, so parse that form in UTC.
		if lhs == datasource.TypeInstant {
			lhs = datasource.TypeDateTime
		}
		parse := func(text string) (time.Time, error) {
			layout, _ := queryplan.TemporalLiteralLayout(lhs, text)
			return time.Parse(layout, text)
		}
		x, errX := parse(a)
		y, errY := parse(b)
		return x.Compare(y), errX == nil && errY == nil
	}
	return querylang.CompareLocal(left, right)
}

func (f *frame) binary(expr *queryplan.Expr, row frameRow) (any, error) {
	left, err := f.value(expr.Args[0], row)
	if err != nil {
		return nil, err
	}
	switch expr.Name {
	case domain.OpIsNull:
		return left == nil, nil
	case domain.OpIsNotNull:
		return left != nil, nil
	case domain.OpIn, domain.OpNotIn:
		if left == nil {
			return nil, nil
		}
		hasNull := false
		list := expr.Args[1]
		for _, entry := range list.Args {
			right, err := f.value(entry, row)
			if err != nil {
				return nil, err
			}
			hasNull = hasNull || right == nil
			if same, comparable := compareValues(f.kind(expr.Args[0]), f.kind(entry), left, right); comparable && same == 0 {
				return expr.Name == domain.OpIn, nil
			}
		}
		if hasNull {
			return nil, nil
		}
		return expr.Name == domain.OpNotIn, nil
	case domain.OpAnd:
		if truth(left) == false {
			return false, nil
		}
		right, err := f.value(expr.Args[1], row)
		if err != nil {
			return nil, err
		}
		if truth(right) == false {
			return false, nil
		}
		if left == nil || right == nil {
			return nil, nil
		}
		return true, nil
	case domain.OpOr:
		if truth(left) == true {
			return true, nil
		}
		right, err := f.value(expr.Args[1], row)
		if err != nil {
			return nil, err
		}
		if truth(right) == true {
			return true, nil
		}
		if left == nil || right == nil {
			return nil, nil
		}
		return false, nil
	}

	right, err := f.value(expr.Args[1], row)
	if err != nil {
		return nil, err
	}
	if (left == nil || right == nil) && (expr.Name == domain.OpDistinct || expr.Name == domain.OpNotDistinct) {
		equal := left == nil && right == nil
		return equal == (expr.Name == domain.OpNotDistinct), nil
	}
	if left == nil || right == nil {
		return nil, nil
	}

	switch expr.Name {
	case domain.OpEq, domain.OpNe, domain.OpDistinct, domain.OpNotDistinct, domain.OpGt, domain.OpGte, domain.OpLt, domain.OpLte:
		order, ok := compareValues(f.kind(expr.Args[0]), f.kind(expr.Args[1]), left, right)
		if !ok {
			return nil, fmt.Errorf("%v and %v cannot be compared", left, right)
		}
		switch expr.Name {
		case domain.OpEq, domain.OpNotDistinct:
			return order == 0, nil
		case domain.OpNe, domain.OpDistinct:
			return order != 0, nil
		case domain.OpGt:
			return order > 0, nil
		case domain.OpGte:
			return order >= 0, nil
		case domain.OpLt:
			return order < 0, nil
		}
		return order <= 0, nil

	case domain.OpAdd, domain.OpSub, domain.OpMul, domain.OpDiv, domain.OpMod:
		a, okA := querylang.LocalNumber(left)
		b, okB := querylang.LocalNumber(right)
		if !okA || !okB {
			if expr.Name == domain.OpAdd {
				if textA, ok := left.(string); ok {
					if textB, ok := right.(string); ok {
						return textA + textB, nil
					}
				}
			}
			return nil, fmt.Errorf("%v and %v are not both numbers", left, right)
		}
		switch expr.Name {
		case domain.OpAdd:
			return a + b, nil
		case domain.OpSub:
			return a - b, nil
		case domain.OpMul:
			return a * b, nil
		case domain.OpDiv:
			if b == 0 {
				return nil, nil
			}
			return a / b, nil
		}
		if b == 0 {
			return nil, nil
		}
		return math.Mod(a, b), nil

	case domain.OpLike, domain.OpNotLike:
		text, ok := left.(string)
		if !ok {
			return nil, fmt.Errorf("%v is not text", left)
		}
		pattern, ok := right.(string)
		if !ok {
			return nil, fmt.Errorf("%v is not a pattern", right)
		}
		matched := likeMatch(text, pattern)
		if expr.Name == domain.OpNotLike {
			return !matched, nil
		}
		return matched, nil
	}
	return nil, fmt.Errorf("%q is not an operator this build reads", expr.Name)
}

func wholeFrameCount(plan queryplan.Bound) bool {
	return len(plan.Select) == 1 && frameCountStar(plan.Select[0].Expression)
}

func frameCountStar(expr *queryplan.Expr) bool {
	if expr.Op != queryplan.Call || len(expr.Args) != 0 || expr.Distinct || expr.Filter != nil {
		return false
	}
	spec, ok := querylang.Function(expr.Name)
	return ok && spec.Access == querylang.Presence
}

func groupedFrameCount(plan queryplan.Bound) ([]*queryplan.Expr, int, bool) {
	if len(plan.Group)+len(plan.GroupKeys) == 0 || len(plan.GroupSets)+len(plan.Having) != 0 {
		return nil, 0, false
	}
	keys := append([]*queryplan.Expr(nil), plan.GroupKeys...)
	for _, position := range plan.Group {
		keys = append(keys, plan.Select[position-1].Expression)
	}
	grouped := map[string]bool{}
	for _, key := range keys {
		if key.Op != queryplan.Column {
			return nil, 0, false
		}
		grouped[key.Identity()] = true
	}
	count := -1
	for i, selection := range plan.Select {
		expr := selection.Expression
		if frameCountStar(expr) && count == -1 {
			count = i
		} else if expr.Op != queryplan.Column || !grouped[expr.Identity()] {
			return nil, 0, false
		}
	}
	return keys, count, count >= 0
}

func truth(value any) any {
	if value == nil {
		return nil
	}
	if flag, ok := value.(bool); ok {
		return flag
	}
	if number, ok := querylang.LocalNumber(value); ok {
		return number != 0
	}
	return value != ""
}

func literalValue(expr *queryplan.Expr) (any, error) {
	switch expr.Type {
	case domain.TypeNull:
		return nil, nil
	case datasource.TypeNumber:
		var out float64
		if _, err := fmt.Sscanf(expr.Value, "%g", &out); err != nil {
			return nil, fmt.Errorf("%q is not a number", expr.Value)
		}
		return out, nil
	case datasource.TypeBoolean:
		return expr.Value == "true", nil
	}
	return expr.Value, nil
}

// likeMatch is SQL's LIKE: `%` is any run of characters, `_` is one.
func likeMatch(text, pattern string) bool {
	var match func(t, p []rune) bool
	match = func(t, p []rune) bool {
		for len(p) > 0 {
			switch p[0] {
			case '%':
				for i := 0; i <= len(t); i++ {
					if match(t[i:], p[1:]) {
						return true
					}
				}
				return false
			case '_':
				if len(t) == 0 {
					return false
				}
				t, p = t[1:], p[1:]
			default:
				if len(t) == 0 || t[0] != p[0] {
					return false
				}
				t, p = t[1:], p[1:]
			}
		}
		return len(t) == 0
	}
	return match([]rune(text), []rune(pattern))
}
