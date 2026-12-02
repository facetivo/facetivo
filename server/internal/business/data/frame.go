package data

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
)

// A frame is a table this process holds: typed columns and rows of values, the same shape a
// dataframe has in a notebook.
//
// What is answered here is one table read row by row: keep the rows a condition allows, project the
// columns asked for, order and cut them. Nothing here collapses rows — no counting, no summing, no
// grouping — because an enumeration is a list of codes and names, and because a second implementation
// of what an aggregate means is a second answer to the same question. A question that aggregates, or
// that joins, is a plan the dataset's own engine runs; paying for it there is the accepted cost.
type frame struct {
	// names is the column names in the order the rows hold them; at is the same, by name.
	names         []string
	rows          [][]any
	at            map[string]int
	columns       []domain.DatasetColumn
	aggregateOnly bool
}

func newFrame(names []string, rows [][]any) *frame {
	out := &frame{names: names, rows: rows, at: map[string]int{}}
	for i, name := range names {
		out.at[name] = i
	}
	return out
}

func frameOf(item *domain.Dataset) *frame {
	names := make([]string, len(item.Columns))
	for i, column := range item.Columns {
		names[i] = column.Name
	}
	data := newFrame(names, item.Rows)
	data.columns = item.Columns
	data.aggregateOnly = item.ResultMode == domain.DatasetResultAggregate
	return data
}

type frameRow []any

// answer runs a question over the frames it names.
func validateFrameQuestion(question domain.Question, aggregateOnly bool) error {
	if len(question.Select) == 0 {
		return fmt.Errorf("a question with nothing selected has no answer")
	}
	if len(question.Joins) > 0 {
		return fmt.Errorf("a join is not answered over rows the platform keeps: no engine is involved, so there is nothing to join them with")
	}
	if question.From.Query != nil {
		return fmt.Errorf("a nested question is not answered over rows the platform keeps; ask it as its own question")
	}
	if strings.TrimSpace(question.From.Dataset) == "" {
		return fmt.Errorf("a question has to name the table it reads")
	}
	if len(question.Group) > 0 || len(question.GroupKeys) > 0 || len(question.GroupSets) > 0 || len(question.Having) > 0 {
		if aggregateOnly {
			if _, _, ok := groupedFrameCount(question); ok {
				return nil
			}
		}
		return fmt.Errorf("grouping is an answer an engine gives; this table is read row by row")
	}
	if _, ok := countOf(question); !ok {
		for _, item := range question.Select {
			if containsAggregate(item.Expr) {
				return fmt.Errorf("counting and summing are answers an engine gives; this table is read row by row")
			}
		}
	}
	return nil
}

func (f *frame) answer(question domain.Question) ([]string, [][]any, error) {
	if err := validateFrameQuestion(question, f.aggregateOnly); err != nil {
		return nil, nil, err
	}
	if len(f.columns) != 0 {
		var err error
		question, err = f.encodeTemporalQuestion(question)
		if err != nil {
			return nil, nil, err
		}
	}
	rows := make([]frameRow, 0, len(f.rows))
	for _, row := range f.rows {
		rows = append(rows, frameRow(row))
	}

	kept := make([]frameRow, 0, len(rows))
	for _, row := range rows {
		ok := true
		for _, condition := range question.Where {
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

	names := make([]string, len(question.Select))
	for i, item := range question.Select {
		names[i] = selectName(item, i)
	}

	if question.LimitZero {
		return names, [][]any{}, nil
	}
	// `count(*)` is the one collapse that reads nothing: it counts rows, and every engine counts the
	// same rows. Anything that looks inside a value — count of a column, sum, average — is left to an
	// engine, because there the answer depends on how NULL and type are read.
	if _, ok := countOf(question); ok {
		if question.Offset > 0 {
			return names, [][]any{}, nil
		}
		return names, [][]any{{float64(len(kept))}}, nil
	}

	out := make([][]any, 0, len(kept))
	keys, count, grouping := groupedFrameCount(question)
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
		line := make([]any, len(question.Select))
		for i, item := range question.Select {
			if grouping && i == count {
				line[i] = float64(1)
				continue
			}
			value, err := f.value(item.Expr, row)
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

	if question.Distinct {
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
	if len(question.Order) > 0 {
		if err := sortAnswer(out, names, question.Order); err != nil {
			return nil, nil, err
		}
	}

	start := question.Offset
	if start > len(out) {
		start = len(out)
	}
	out = out[start:]
	if question.Limit > 0 && len(out) > question.Limit {
		out = out[:question.Limit]
	}
	return names, out, nil
}

// sortAnswer orders the answer by the selections it names.
func sortAnswer(rows [][]any, names []string, order []domain.Sort) error {
	index := map[string]int{}
	for i, name := range names {
		index[name] = i
	}
	type keyed struct {
		row  []any
		keys []any
	}
	keyedRows := make([]keyed, len(rows))
	for i, row := range rows {
		keys := make([]any, len(order))
		for k, entry := range order {
			name := sortKey(entry)
			position, ok := index[name]
			if !ok {
				return fmt.Errorf("order names %q, which this answer does not carry", name)
			}
			keys[k] = row[position]
		}
		keyedRows[i] = keyed{row: row, keys: keys}
	}
	sort.SliceStable(keyedRows, func(a, b int) bool {
		for k, entry := range order {
			left, right := keyedRows[a].keys[k], keyedRows[b].keys[k]
			if entry.Nulls != "" && (left == nil) != (right == nil) {
				return (left == nil) == (entry.Nulls == "first")
			}
			if same, ok := compareValues(left, right); ok && same != 0 {
				if entry.Desc {
					return same > 0
				}
				return same < 0
			}
		}
		return false
	})
	for i := range keyedRows {
		rows[i] = keyedRows[i].row
	}
	return nil
}

func sortKey(entry domain.Sort) string {
	if entry.Expr.Kind == domain.ExprColumn {
		return entry.Expr.Name
	}
	return ""
}

func selectName(item domain.Select, position int) string {
	if name := strings.TrimSpace(item.Key); name != "" {
		return name
	}
	if name := strings.TrimSpace(item.As); name != "" {
		return name
	}
	if item.Expr.Kind == domain.ExprColumn {
		return item.Expr.Name
	}
	return fmt.Sprintf("column_%d", position+1)
}

func (f *frame) value(expr domain.Expr, row frameRow) (any, error) {
	switch expr.Kind {
	case domain.ExprColumn:
		if expr.From != "" {
			// One table names no sides: `t.code` on a question that reads one table is the same
			// column, and refusing it would break every question written against an alias.
			return nil, fmt.Errorf("%q names a source, and this question reads one table", expr.From)
		}
		if f == nil {
			return nil, fmt.Errorf("%q has to be read from a row", expr.Name)
		}
		position, ok := f.at[expr.Name]
		if !ok {
			return nil, fmt.Errorf("%q is not a column of this table", expr.Name)
		}
		if position >= len(row) {
			return nil, nil
		}
		return row[position], nil

	case domain.ExprLiteral:
		return literalValue(expr)

	case domain.ExprBinary:
		return f.binary(expr, row)

	case domain.ExprUnary:
		value, err := f.value(firstArg(expr), row)
		if err != nil {
			return nil, err
		}
		switch expr.Op {
		case domain.OpNot:
			if value == nil {
				return nil, nil
			}
			return truth(value) == false, nil
		case domain.OpIsNull:
			return value == nil, nil
		case domain.OpIsNotNull:
			return value != nil, nil
		case domain.OpSub:
			number, ok := asNumber(value)
			if !ok {
				return nil, fmt.Errorf("cannot negate %v", value)
			}
			return -number, nil
		}
		return nil, fmt.Errorf("%q is not an operator this build reads", expr.Op)

	case domain.ExprCase:
		for _, arm := range expr.Whens {
			condition, err := f.value(arm.Cond, row)
			if err != nil {
				return nil, err
			}
			if truth(condition) == true {
				return f.value(arm.Then, row)
			}
		}
		if expr.Else != nil {
			return f.value(*expr.Else, row)
		}
		return nil, nil

	case domain.ExprCall:
		return f.call(expr, row)
	}
	return nil, fmt.Errorf("a %q expression cannot be read over rows the platform keeps", expr.Kind)
}

func (f *frame) binary(expr domain.Expr, row frameRow) (any, error) {
	if len(expr.Args) != 2 {
		return nil, fmt.Errorf("%q needs two values", expr.Op)
	}
	left, err := f.value(expr.Args[0], row)
	if err != nil {
		return nil, err
	}
	switch expr.Op {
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
	if (left == nil || right == nil) && (expr.Op == domain.OpDistinct || expr.Op == domain.OpNotDistinct) {
		equal := left == nil && right == nil
		return equal == (expr.Op == domain.OpNotDistinct), nil
	}
	if left == nil || right == nil {
		return nil, nil
	}

	switch expr.Op {
	case domain.OpEq, domain.OpNe, domain.OpDistinct, domain.OpNotDistinct, domain.OpGt, domain.OpGte, domain.OpLt, domain.OpLte:
		order, ok := compareValues(left, right)
		if !ok {
			return nil, fmt.Errorf("%v and %v cannot be compared", left, right)
		}
		switch expr.Op {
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
		a, okA := asNumber(left)
		b, okB := asNumber(right)
		if !okA || !okB {
			if expr.Op == domain.OpAdd {
				if textA, ok := left.(string); ok {
					if textB, ok := right.(string); ok {
						return textA + textB, nil
					}
				}
			}
			return nil, fmt.Errorf("%v and %v are not both numbers", left, right)
		}
		switch expr.Op {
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
		if expr.Op == domain.OpNotLike {
			return !matched, nil
		}
		return matched, nil
	}
	return nil, fmt.Errorf("%q is not an operator this build reads", expr.Op)
}

func (f *frame) encodeTemporalQuestion(question domain.Question) (domain.Question, error) {
	question.Where = append([]domain.Expr(nil), question.Where...)
	for i, filter := range question.Where {
		expression, err := f.encodeTemporalExpr(filter)
		if err != nil {
			return question, err
		}
		question.Where[i] = expression
	}
	question.Select = append([]domain.Select(nil), question.Select...)
	for i, selection := range question.Select {
		expression, err := f.encodeTemporalExpr(selection.Expr)
		if err != nil {
			return question, err
		}
		question.Select[i].Expr = expression
	}
	return question, nil
}

func (f *frame) encodeTemporalExpr(expr domain.Expr) (domain.Expr, error) {
	expr.Args = append([]domain.Expr(nil), expr.Args...)
	for i, child := range expr.Args {
		value, err := f.encodeTemporalExpr(child)
		if err != nil {
			return expr, err
		}
		expr.Args[i] = value
	}
	expr.Whens = append([]domain.When(nil), expr.Whens...)
	for i, arm := range expr.Whens {
		cond, err := f.encodeTemporalExpr(arm.Cond)
		if err != nil {
			return expr, err
		}
		value, err := f.encodeTemporalExpr(arm.Then)
		if err != nil {
			return expr, err
		}
		expr.Whens[i] = domain.When{Cond: cond, Then: value}
	}
	if expr.Else != nil {
		value, err := f.encodeTemporalExpr(*expr.Else)
		if err != nil {
			return expr, err
		}
		expr.Else = &value
	}
	if expr.Kind == domain.ExprBinary && len(expr.Args) == 2 && comparison(expr.Op) {
		return f.encodeTemporalComparison(expr)
	}
	return expr, nil
}

func (f *frame) encodeTemporalComparison(expr domain.Expr) (domain.Expr, error) {
	args := append([]domain.Expr(nil), expr.Args...)
	for i, column := range expr.Args {
		index, found := f.at[column.Name]
		if column.Kind != domain.ExprColumn || !found {
			continue
		}
		field := f.columns[index]
		moment := momentOf(field)
		opposite := 1 - i
		if args[opposite].Kind == domain.ExprList {
			items := append([]domain.Expr(nil), args[opposite].Args...)
			for j, item := range items {
				encoded, _, err := encodeTimeBoundary(item, moment, field.TimeZone())
				if err != nil {
					return expr, err
				}
				items[j] = encoded
			}
			args[opposite].Args = items
		} else {
			encoded, _, err := encodeTimeBoundary(args[opposite], moment, field.TimeZone())
			if err != nil {
				return expr, err
			}
			args[opposite] = encoded
		}
	}
	expr.Args = args
	return expr, nil
}

func (f *frame) call(expr domain.Expr, row frameRow) (any, error) {
	name := strings.ToLower(expr.Fn)
	args := make([]any, len(expr.Args))
	for i, arg := range expr.Args {
		value, err := f.value(arg, row)
		if err != nil {
			return nil, err
		}
		args[i] = value
	}
	return scalarCall(name, args)
}

// countOf is the whole-answer count: one selection, `count(*)`, and nothing else.
func countOf(question domain.Question) (string, bool) {
	if len(question.Select) != 1 {
		return "", false
	}
	if !frameCountStar(question.Select[0].Expr) {
		return "", false
	}
	return selectName(question.Select[0], 0), true
}

func frameCountStar(expr domain.Expr) bool {
	return expr.Kind == domain.ExprCall && strings.EqualFold(expr.Fn, "count") &&
		len(expr.Args) == 0 && !expr.Distinct && expr.Filter == nil && expr.Window == nil
}

func groupedFrameCount(question domain.Question) ([]domain.Expr, int, bool) {
	if len(question.Group)+len(question.GroupKeys) == 0 || len(question.GroupSets)+len(question.Having) != 0 {
		return nil, 0, false
	}
	keys := append([]domain.Expr(nil), question.GroupKeys...)
	for _, position := range question.Group {
		if position < 1 || position > len(question.Select) {
			return nil, 0, false
		}
		keys = append(keys, question.Select[position-1].Expr)
	}
	grouped := map[string]bool{}
	for _, key := range keys {
		if key.Kind != domain.ExprColumn || key.Grain != "" {
			return nil, 0, false
		}
		grouped[key.Name] = true
	}
	count := -1
	for i, selection := range question.Select {
		expr := selection.Expr
		if frameCountStar(expr) && count == -1 {
			count = i
		} else if expr.Kind != domain.ExprColumn || expr.Grain != "" || !grouped[expr.Name] {
			return nil, 0, false
		}
	}
	return keys, count, count >= 0
}

// containsAggregate reports whether an expression folds rows before the local frame evaluates it.
func containsAggregate(expr domain.Expr) bool {
	if expr.Kind == domain.ExprCall {
		spec, known := dialect.Function(strings.ToLower(expr.Fn))
		if known && spec.Aggregate {
			return true
		}
	}
	for _, arg := range expr.Args {
		if containsAggregate(arg) {
			return true
		}
	}
	for _, arm := range expr.Whens {
		if containsAggregate(arm.Cond) || containsAggregate(arm.Then) {
			return true
		}
	}
	if expr.Else != nil && containsAggregate(*expr.Else) {
		return true
	}
	return false
}

func firstArg(expr domain.Expr) domain.Expr {
	if len(expr.Args) > 0 {
		return expr.Args[0]
	}
	return domain.Expr{}
}

// compareValues orders two values of the same kind; ok is false when they are not comparable.
func compareValues(a, b any) (int, bool) {
	if a == nil || b == nil {
		return 0, false
	}
	switch left := a.(type) {
	case float64:
		right, ok := asNumber(b)
		if !ok {
			return 0, false
		}
		switch {
		case left < right:
			return -1, true
		case left > right:
			return 1, true
		}
		return 0, true
	case string:
		right, ok := b.(string)
		if !ok {
			return 0, false
		}
		return strings.Compare(left, right), true
	case bool:
		right, ok := b.(bool)
		if !ok {
			return 0, false
		}
		switch {
		case left == right:
			return 0, true
		case !left:
			return -1, true
		}
		return 1, true
	}
	return 0, false
}

// truth is a value read as a condition: an absent value is not true.
func truth(value any) any {
	if value == nil {
		return nil
	}
	if flag, ok := value.(bool); ok {
		return flag
	}
	if number, ok := asNumber(value); ok {
		return number != 0
	}
	return value != ""
}

func asNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case bool:
		if typed {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func literalValue(expr domain.Expr) (any, error) {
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

func scalarCall(name string, args []any) (any, error) {
	switch name {
	case "upper", "lower", "trim", "length":
		text, ok := args[0].(string)
		if !ok {
			return nil, fmt.Errorf("%s needs text", name)
		}
		switch name {
		case "upper":
			return strings.ToUpper(text), nil
		case "lower":
			return strings.ToLower(text), nil
		case "trim":
			return strings.TrimSpace(text), nil
		}
		return float64(len([]rune(text))), nil
	case "abs", "round", "floor", "ceil", "trunc":
		value, ok := asNumber(args[0])
		if !ok {
			return nil, fmt.Errorf("%s needs a number", name)
		}
		switch name {
		case "abs":
			return math.Abs(value), nil
		case "floor":
			return math.Floor(value), nil
		case "ceil":
			return math.Ceil(value), nil
		}
		digits := 0.0
		if len(args) > 1 {
			if parsed, ok := asNumber(args[1]); ok {
				digits = parsed
			}
		}
		scale := math.Pow(10, digits)
		if name == "trunc" {
			return math.Trunc(value*scale) / scale, nil
		}
		return math.Round(value*scale) / scale, nil
	case "nullif":
		if compared, ok := compareValues(args[0], args[1]); ok && compared == 0 {
			return nil, nil
		}
		return args[0], nil
	case "coalesce":
		for _, arg := range args {
			if arg != nil {
				return arg, nil
			}
		}
		return nil, nil
	case "substr":
		text, ok := args[0].(string)
		if !ok {
			return nil, fmt.Errorf("substr needs text")
		}
		runes := []rune(text)
		from, _ := asNumber(args[1])
		start := int(from) - 1
		if start < 0 {
			start = 0
		}
		if start > len(runes) {
			return "", nil
		}
		if len(args) < 3 {
			return string(runes[start:]), nil
		}
		count, _ := asNumber(args[2])
		end := start + int(count)
		if end > len(runes) {
			end = len(runes)
		}
		if end < start {
			end = start
		}
		return string(runes[start:end]), nil
	case "concat":
		var out strings.Builder
		for _, arg := range args {
			if arg == nil {
				continue
			}
			out.WriteString(fmt.Sprint(arg))
		}
		return out.String(), nil
	}
	return nil, fmt.Errorf("%s cannot be computed over rows the platform keeps", name)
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
