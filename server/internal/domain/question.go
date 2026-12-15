package domain

import "strings"

// Question is a query tree, not SQL fragments or caller-granted permissions.
// Compilation preserves field lineage and declarations independently of SQL aggregation.
// Sources are datasets or analyzed derived queries. Cross joins can also expand an array field.
// EXISTS, IN subqueries and unknown functions or expressions are rejected.
type Question struct {
	UnionAll []*Question     `json:"unionAll,omitempty"`
	With     []NamedQuestion `json:"with,omitempty"`
	Distinct bool            `json:"distinct,omitempty"`
	// Select is what the answer carries, in the order it carries it. Each entry is an expression
	// and the key it goes under; that key is what a group position, an order and a drawing point at.
	Select []Select `json:"select" desc:"What the answer carries, in order. Each entry is an expression and the key it goes under."`
	// From is where the rows come from: a dataset, or another question read as a subquery.
	From Source `json:"from" desc:"Where the rows come from: a dataset, or a question nested under query."`
	// Joins preserve input order and multiplicity, without automatic grouping or deduplication.
	Joins []Join `json:"joins,omitempty" desc:"Datasets, derived queries or array expansions joined in order, without automatic grouping."`
	// Where narrows rows. It may not contain an aggregate: what has not been aggregated yet cannot be
	// compared as if it had been.
	Where []Expr `json:"where,omitempty" desc:"Conditions on rows, combined with AND. It cannot hold an aggregate."`
	// Group is which selections the rows are grouped by, by position in Select. A position must
	// point at a selection that does not aggregate.
	Group     []int    `json:"group,omitempty" desc:"One-based SELECT positions to group by. No aggregates or states; these expressions must cover ordinary row dependencies, while constants need no grouping."`
	GroupKeys []Expr   `json:"groupKeys,omitempty" desc:"Grouping expressions independent of the selection list."`
	GroupSets [][]Expr `json:"groupSets,omitempty" desc:"Separate sets of grouping keys, including an empty set for the grand total."`
	// Having narrows groups, and is the only place an aggregate may be compared.
	Having []Expr `json:"having,omitempty" desc:"Conditions on groups, combined with AND. This is where a number is compared."`
	Order  []Sort `json:"order,omitempty" desc:"How the answer is sorted."`
	// Limit and Offset are the ceiling and where to start. Both are brought into range rather than
	// refused: a caller asking for a million rows has asked for less than that.
	Limit     int  `json:"limit,omitempty" desc:"Rows to return. Defaults to 1000 and is capped at 20000."`
	LimitZero bool `json:"limitZero,omitempty" desc:"An explicit LIMIT 0 returns the output columns with zero rows."`
	Offset    int  `json:"offset,omitempty" desc:"How many rows to skip before the first one returned."`
}

// NamedQuestion defines a CTE once. Sources can refer to earlier definitions by name.
type NamedQuestion struct {
	Name  string    `json:"name"`
	Query *Question `json:"query"`
}

// Select is one entry of the select list.
//
// Key is the name the answer carries this under, and it is the only thing anything downstream
// refers to: a group position points at the entry, an order may name it, and a drawing names it as
// the axis or as the value. It is also the alias the SQL is written with — one name rather than a
// name and a label that can disagree.
//
// Use access paths as default keys; invented expression aliases would be unknown to callers.
type Select struct {
	Expr Expr   `json:"expr" desc:"What this entry is."`
	Key  string `json:"key,omitempty" desc:"The name the answer carries it under, and what a group position, an order entry and a drawing refer to. Defaults to the full column access path without its source alias; required for an expression that has none."`
	// As is what Key used to be called. Read when Key is empty and written by nothing, so a question
	// written before keys existed — in a saved note, in a reply somebody is still reading — keeps
	// meaning what it meant.
	As string `json:"as,omitempty" desc:"The old spelling of key. Write key instead."`
}

// Source is a dataset, a derived question, or a lateral array expansion on the right of a cross join.
//
// As is the name this source is written under, and the name an expression uses to say it means a
// column of *this* source rather than of another. A single source needs none; a joined one must have
// one, because the whole point of a join is that both sides are in scope.
type Source struct {
	Dataset string `json:"dataset,omitempty" desc:"The slug of the dataset, as dataset_list returned it."`
	// A question inside a question is the same shape as this one, all the way down.
	Query *Question `json:"query,omitempty" desc:"A question whose answer stands in for a table: the same object as this one, nested."`
	// CTE references a named question. Older callers may also supply the definition in Query.
	CTE     string `json:"cte,omitempty" desc:"The name a WITH clause gave this nested question; the engine reads it by this name."`
	Unnest  *Expr  `json:"unnest,omitempty" desc:"Array field to expand, bound to an earlier source. Only valid with a cross join."`
	Element string `json:"element,omitempty" desc:"Output column name for the array element when unnest is set."`
	As      string `json:"as,omitempty" desc:"Local source alias; optional for one source, required with JOIN. Outer correlation is unsupported."`
}

// Join is a second source read with this one, on a condition that answers whether a row here has
// something to look up.
type Join struct {
	Source Source `json:"source" desc:"The dataset, derived query or array expansion to join."`
	// As is what the joined answer is called. It is required: an expression inside the joined answer
	// says which source it means by this name, and a name the platform invented would be one a
	// question could not have known to write.
	As string `json:"as" desc:"Required alias for local expressions referencing this joined source. Derived queries have independent scopes."`
	// Kind is `left` (the default) or `inner`: what happens to a row here with nothing to look up.
	Kind string `json:"kind,omitempty" enum:"left,inner,cross" desc:"What happens to a row with nothing to look up: left keeps it, inner drops it; cross is every pair and has no condition."`
	On   Expr   `json:"on" desc:"The condition that matches a row here with a row there."`
}

// Sort is one entry of the order list. It sorts by an expression rather than by a position, so a
// column that is not in the answer can still order it.
type Sort struct {
	Expr  Expr   `json:"expr" desc:"What to sort by: a selection's name, or an expression."`
	Desc  bool   `json:"desc,omitempty" desc:"Largest first."`
	Nulls string `json:"nulls,omitempty" enum:"first,last" desc:"Where NULL values are placed when explicitly specified."`
}

// Expr is one node of an expression. Which fields are read follows from Kind, and the kinds are a
// closed set.
type Expr struct {
	// Kind is one of the constants below.
	Kind string `json:"kind" enum:"column,field,index,literal,call,binary,unary,case,list" desc:"Which kind of node this is. The fields below that matter follow from it."`
	// Name is a column or a measure of the source this expression names.
	Name string `json:"name,omitempty" desc:"A column or a measure of the source this expression names."`
	// LegacyDefinitionVersion lets structured panels read and replace previously stored pins.
	LegacyDefinitionVersion int64  `json:"version,omitempty"`
	Field                   string `json:"field,omitempty" desc:"One field of the base value. Field nodes take args=[base]; index nodes take args=[base,selector]."`
	// From is which source the name belongs to: empty means this question's own, and anything else
	// is the `as` of a joined answer. It is a field rather than a `a.b` string because a name is not
	// a path, and writing one as text would be parsing again — the one thing this tree exists to
	// avoid.
	From string `json:"from,omitempty" desc:"Which source the name belongs to: empty for this question's own, otherwise the name a joined answer was given."`
	// Grain rounds a moment to a calendar unit. Only a column that holds one may carry it.
	Grain string `json:"grain,omitempty" enum:"second,minute,hour,day,week,month,quarter,year" desc:"Read the column at this grain. Only a column a dataset declares as a time may carry it."`
	// Zone is the IANA name of the zone a grained column is read in. Empty means the column's own.
	Zone string `json:"zone,omitempty" desc:"The timezone a grained column is bucketed in."`
	// Type and Value are a literal: its classification, and the value written out.
	Type  string `json:"type,omitempty" desc:"A literal's classification: text, number, boolean, date, time or datetime."`
	Value string `json:"value,omitempty" desc:"The literal itself, written out. A number is written as digits, everything else as the text it is."`
	// Fn is a platform function analyzed by the compiler and translated by the dialect; Op is an operator.
	Fn       string  `json:"fn,omitempty" desc:"Platform function name; the compiler checks signatures and permissions."`
	Op       string  `json:"op,omitempty" enum:"add,sub,mul,div,mod,eq,ne,gt,gte,lt,lte,and,or,not,in,not_in,like,not_like,is_null,is_not_null" desc:"The operator, for a binary or unary node."`
	Args     []Expr  `json:"args,omitempty" desc:"The function's or operator's arguments."`
	Distinct bool    `json:"distinct,omitempty" desc:"Count distinct values. Requires the count function with a single argument."`
	Filter   *Expr   `json:"filter,omitempty" desc:"A row condition applied to this aggregate only."`
	Window   *Window `json:"window,omitempty" desc:"The partition, ordering and frame of a window call."`
	// Whens and Else are a `case`: a list of conditions and the value each answers with.
	Whens []When `json:"whens,omitempty" desc:"The conditions of a case, in order."`
	Else  *Expr  `json:"else,omitempty" desc:"What a case answers when no condition held."`
	// Query preserves the legacy external type; all compiler paths reject expression subqueries.
	Query *Question `json:"query,omitempty" desc:"Deprecated: expression subqueries are unsupported; use FROM/JOIN."`
}

// WalkUntil visits an expression and its children in place, stopping at the
// first true result. Query sources are checked separately by the caller.
func (expr *Expr) WalkUntil(visit func(*Expr) bool) bool {
	if visit(expr) {
		return true
	}
	for i := range expr.Args {
		if expr.Args[i].WalkUntil(visit) {
			return true
		}
	}
	for i := range expr.Whens {
		if expr.Whens[i].Cond.WalkUntil(visit) || expr.Whens[i].Then.WalkUntil(visit) {
			return true
		}
	}
	for _, child := range []*Expr{expr.Else, expr.Filter} {
		if child != nil && child.WalkUntil(visit) {
			return true
		}
	}
	if expr.Window != nil {
		for i := range expr.Window.Partition {
			if expr.Window.Partition[i].WalkUntil(visit) {
				return true
			}
		}
		for i := range expr.Window.Order {
			if expr.Window.Order[i].Expr.WalkUntil(visit) {
				return true
			}
		}
	}
	return false
}

// TypeNull is the untyped SQL NULL literal. Expressions infer its type from their other operands.
const TypeNull = "null"

type Window struct {
	Partition []Expr       `json:"partition,omitempty"`
	Order     []Sort       `json:"order,omitempty"`
	Frame     *WindowFrame `json:"frame,omitempty"`
}

type WindowFrame struct {
	Start WindowBoundary `json:"start"`
	End   WindowBoundary `json:"end"`
}

type WindowBoundary struct {
	Kind string `json:"kind"`
	Rows int    `json:"rows,omitempty"`
}

const (
	WindowUnboundedPreceding = "unbounded_preceding"
	WindowPreceding          = "preceding"
	WindowCurrentRow         = "current_row"
	WindowFollowing          = "following"
	WindowUnboundedFollowing = "unbounded_following"
)

// When is one arm of a `case`.
type When struct {
	Cond Expr `json:"cond" desc:"The condition to test."`
	Then Expr `json:"then" desc:"What the case answers when it holds."`
}

// ExprDataDefinition is resolved to an ordinary expression by the structured dataset binder.
const ExprDataDefinition = "definition"

// The expression kinds accepted by the compiler.
const (
	ExprColumn  = "column"
	ExprField   = "field"
	ExprIndex   = "index"
	ExprLiteral = "literal"
	ExprCall    = "call"
	ExprBinary  = "binary"
	ExprUnary   = "unary"
	ExprCase    = "case"
	ExprList    = "list"
	ExprExists  = "exists"
)

// The operators, by name rather than by symbol: `<>` and `!=` are the same operator written two
// ways, and which one to write is the dialect's business.
const (
	OpAdd = "add"
	OpSub = "sub"
	OpMul = "mul"
	OpDiv = "div"
	OpMod = "mod"

	OpEq          = "eq"
	OpNe          = "ne"
	OpGt          = "gt"
	OpGte         = "gte"
	OpLt          = "lt"
	OpLte         = "lte"
	OpDistinct    = "distinct_from"
	OpNotDistinct = "not_distinct_from"

	OpAnd = "and"
	OpOr  = "or"
	OpNot = "not"

	OpIn        = "in"
	OpNotIn     = "not_in"
	OpNotLike   = "not_like"
	OpLike      = "like"
	OpIsNull    = "is_null"
	OpIsNotNull = "is_not_null"
)

// Ops is every operator, for a validator to check against and a form to offer.
//
// Where an operator lives is decided by how many sides it takes, not by what it does: `in` compares a
// column with a list, `is_null` asks about one thing, and `not` negates one. That is also the axis
// the resolver branches on, so an operator cannot be listed here and be unwritable.
func Ops() []string {
	return []string{
		OpAdd, OpSub, OpMul, OpDiv, OpMod,
		OpEq, OpNe, OpGt, OpGte, OpLt, OpLte,
		OpDistinct, OpNotDistinct,
		OpAnd, OpOr, OpNot,
		OpIn, OpNotIn, OpLike, OpNotLike, OpIsNull, OpIsNotNull,
	}
}

// ExprKinds is every kind of expression node, for the same reason.
func ExprKinds() []string {
	return []string{ExprColumn, ExprField, ExprIndex, ExprLiteral, ExprCall, ExprBinary, ExprUnary, ExprCase, ExprList}
}

func (e Expr) OutputName() string {
	if e.Query != nil {
		return ""
	}
	switch e.Kind {
	case ExprColumn:
		if len(e.Args) == 0 {
			return e.Name
		}
	case ExprField:
		if len(e.Args) == 1 && e.Field != "" {
			if base := e.Args[0].OutputName(); base != "" {
				return base + "." + e.Field
			}
		}
	case ExprCall:
		if e.Fn == "element_at" {
			return (Expr{Kind: ExprIndex, Args: e.Args}).OutputName()
		}
	case ExprIndex:
		if len(e.Args) != 2 {
			return ""
		}
		base := e.Args[0].OutputName()
		selector := e.Args[1]
		if base == "" || selector.Kind != ExprLiteral || selector.Query != nil || len(selector.Args) != 0 {
			return ""
		}
		value := selector.Value
		switch selector.Type {
		case "text", "date", "time", "datetime":
			value = "'" + strings.ReplaceAll(value, "'", "''") + "'"
		case "number", "boolean":
			if value == "" {
				return ""
			}
		default:
			return ""
		}
		return base + "[" + value + "]"
	}
	return ""
}

// The grains a moment is read by. They round; they do not narrow and they do not format.
const (
	GrainSecond  = "second"
	GrainMinute  = "minute"
	GrainHour    = "hour"
	GrainDay     = "day"
	GrainWeek    = "week"
	GrainMonth   = "month"
	GrainQuarter = "quarter"
	GrainYear    = "year"
)

// Grains is every grain, finest first.
func Grains() []string {
	return []string{GrainSecond, GrainMinute, GrainHour, GrainDay, GrainWeek, GrainMonth,
		GrainQuarter, GrainYear}
}

// IsGrain is whether that is one of them.
func IsGrain(grain string) bool {
	for _, one := range Grains() {
		if one == grain {
			return true
		}
	}
	return false
}

// JoinKind is what happens to a row that has nothing to look up.
const (
	JoinLeft  = "left"
	JoinInner = "inner"
	// JoinCross has no condition: every row here is paired with every row there. It is what a date
	// spine times a list of channels is, and it is written down rather than inferred, which is the
	// difference between a join that multiplies rows and a join that was meant to.
	JoinCross = "cross"
	JoinSemi  = "semi"
	JoinAnti  = "anti"
)

// The grammar of a node, where a struct tag cannot state it: which fields exist follows from `kind`,
// and the model needs to be told that rather than left to fill every field it can see. A call is
// applied to args and carries no name; a column is a name and takes no args.
func (Expr) SchemaName() string { return "expr" }

func (Expr) SchemaDef() map[string]any {
	column := map[string]any{"type": "string", "minLength": 1, "description": "A column or measure of the source this node names."}
	args := map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/expr"},
		"description": "The operands: one column for an aggregate, two for a binary operator."}
	accessArgs := func(n int) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/expr"},
			"minItems": n, "maxItems": n}
	}
	// Documentation grants no access; the compiler checks semantics and dialects only translate.
	fn := map[string]any{"type": "string", "minLength": 1, "description": "Platform functions: sum, avg, min, max, count, percentile, substr, upper, lower, trim, length, concat, coalesce, abs, round, floor, ceil, trunc, bitmap_union, bitmap_and, bitmap_or, bitmap_andnot, bitmap_xor, bitmap_count, bitmap_contains, hll_union, hll_cardinality, array_contains, element_at, map_size, map_keys."}
	binaryOp := map[string]any{"type": "string", "enum": []string{
		OpAdd, OpSub, OpMul, OpDiv, OpMod, OpEq, OpNe, OpGt, OpGte, OpLt, OpLte,
		OpAnd, OpOr, OpIn, OpNotIn, OpLike, OpNotLike,
	}}
	unaryOp := map[string]any{"type": "string", "enum": []string{OpNot, OpIsNull, OpIsNotNull}}
	grain := map[string]any{"type": "string", "enum": Grains(), "description": "Read a time column at this grain."}
	branch := func(kind string, properties map[string]any, required ...string) map[string]any {
		properties["kind"] = map[string]any{"const": kind}
		return map[string]any{"type": "object", "properties": properties,
			"required": append(required, "kind"), "additionalProperties": false}
	}
	return map[string]any{"oneOf": []any{
		branch("column", map[string]any{"name": column, "grain": grain, "zone": map[string]any{"type": "string"}, "from": map[string]any{"type": "string", "description": "Source alias; empty means the local primary source."}}, "name"),
		branch("field", map[string]any{"field": map[string]any{"type": "string", "minLength": 1, "description": "One field name, never split on dots."}, "args": accessArgs(1)}, "field", "args"),
		branch("index", map[string]any{"args": accessArgs(2)}, "args"),
		branch("literal", map[string]any{
			"type":  map[string]any{"type": "string", "enum": []string{"text", "number", "boolean", "date", "time", "datetime"}},
			"value": map[string]any{"type": "string", "description": "The literal itself, written out."},
		}, "type", "value"),
		branch("call", map[string]any{"fn": fn, "args": args,
			"distinct": map[string]any{"type": "boolean", "description": "Use with count and one argument to count distinct values."}}, "fn", "args"),
		branch("binary", map[string]any{"op": binaryOp, "args": accessArgs(2)}, "op", "args"),
		branch("unary", map[string]any{"op": unaryOp, "args": accessArgs(1)}, "op", "args"),
		branch("case", map[string]any{
			"whens": map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "object", "properties": map[string]any{"cond": map[string]any{"$ref": "#/$defs/expr"}, "then": map[string]any{"$ref": "#/$defs/expr"}}, "required": []string{"cond", "then"}, "additionalProperties": false}},
			"else":  map[string]any{"$ref": "#/$defs/expr"},
		}, "whens"),
		branch("list", map[string]any{"args": map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"$ref": "#/$defs/expr"}}}, "args"),
	}}
}
