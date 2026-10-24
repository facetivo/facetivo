package domain

// Question is one question asked of a dataset, written as the syntax tree it is rather than as a
// string to be parsed.
//
// The shape is DQL's: what to select, where the rows come from, what narrows them, what they are
// grouped by, what narrows the groups, the order and the window. What is *not* here is any word
// from the platform's own vocabulary — no dimension, no measure, no membership. Those are roles a
// question plays, and a role is read off the tree rather than declared in it: a selection that
// aggregates is a number, one that does not is a value, and an existence test is an `EXISTS` in
// the `where`.
//
// A question never carries SQL text. Every node is a structure, so nothing is lexed, parsed or
// trusted: a name is looked up in the dataset that declares it, a function in the dialect's table,
// and a node the platform does not recognise is refused by kind rather than passed through. A
// passthrough would be a hole in every rule built on top of this tree — including the one that says
// which columns an answer is allowed to expose.
type Question struct {
	// Select is what the answer carries, in the order it carries it. Each entry is an expression
	// and the key it goes under; that key is what a group position, an order and a drawing point at.
	Select []Select `json:"select" desc:"What the answer carries, in order. Each entry is an expression and the key it goes under."`
	// From is where the rows come from: a dataset, or another question read as a subquery.
	From Source `json:"from" desc:"Where the rows come from: a dataset, or a question nested under query."`
	// Joins are answers looked up from this one. Each must contribute at most one row per row here,
	// which is checked against the other question's grouping — a join that multiplied rows would
	// multiply every measure over them, silently.
	Joins []Join `json:"joins,omitempty" desc:"At most one: another answer, read alongside this one."`
	// Where narrows rows. It may not contain an aggregate: what has not been aggregated yet cannot be
	// compared as if it had been.
	Where []Expr `json:"where,omitempty" desc:"Conditions on rows, combined with AND. It cannot hold an aggregate."`
	// Group is which selections the rows are grouped by, by position in Select. A position must
	// point at a selection that does not aggregate.
	Group []int `json:"group,omitempty" desc:"Positions in select (1-based) the rows are grouped by. Every selection that does not aggregate has to be here as soon as the answer holds one that does."`
	// Having narrows groups, and is the only place an aggregate may be compared.
	Having []Expr `json:"having,omitempty" desc:"Conditions on groups, combined with AND. This is where a number is compared."`
	Order  []Sort `json:"order,omitempty" desc:"How the answer is sorted."`
	// Limit and Offset are the ceiling and where to start. Both are brought into range rather than
	// refused: a caller asking for a million rows has asked for less than that.
	Limit  int `json:"limit,omitempty" desc:"Rows to return. Defaults to 1000 and is capped at 20000."`
	Offset int `json:"offset,omitempty" desc:"How many rows to skip before the first one returned."`
}

// Select is one entry of the select list.
//
// Key is the name the answer carries this under, and it is the only thing anything downstream
// refers to: a group position points at the entry, an order may name it, and a drawing names it as
// the axis or as the value. It is also the alias the SQL is written with — one name rather than a
// name and a label that can disagree.
//
// Left out it is the column's own name, because that is already unique and already the name a
// question wrote. What is not left out is a computed entry: `sum(amount)` has no name of its own,
// and a platform that invented one (`expr_1`) would be inventing a name nothing can refer back to.
type Select struct {
	Expr Expr   `json:"expr" desc:"What this entry is."`
	Key  string `json:"key,omitempty" desc:"The name the answer carries it under, and what a group position, an order entry and a drawing refer to. Defaults to the column's own name; required for an expression that has none."`
	// As is what Key used to be called. Read when Key is empty and written by nothing, so a question
	// written before keys existed — in a saved note, in a reply somebody is still reading — keeps
	// meaning what it meant.
	As string `json:"as,omitempty" desc:"The old spelling of key. Write key instead."`
}

// Source is a dataset, or a question whose answer stands in for one. At most one of the two is set.
//
// As is the name this source is written under, and the name an expression uses to say it means a
// column of *this* source rather than of another. A single source needs none; a joined one must have
// one, because the whole point of a join is that both sides are in scope.
type Source struct {
	Dataset string `json:"dataset,omitempty" desc:"The slug of the dataset, as dataset_list returned it."`
	// A question inside a question is the same shape as this one, all the way down.
	Query *Question `json:"query,omitempty" desc:"A question whose answer stands in for a table: the same object as this one, nested."`
	As    string    `json:"as,omitempty" desc:"What this source is called. Leave it empty for a single source; it is required when there is a join, and when a nested question refers back to this one."`
}

// Join is a second source read with this one, on a condition that answers whether a row here has
// something to look up.
type Join struct {
	Source Source `json:"source" desc:"The answer to look up, written as a question."`
	// As is what the joined answer is called. It is required: an expression inside the joined answer
	// says which source it means by this name, and a name the platform invented would be one a
	// question could not have known to write.
	As string `json:"as" desc:"Required. The name this answer is referred to by, from here and from inside it."`
	// Kind is `left` (the default) or `inner`: what happens to a row here with nothing to look up.
	Kind string `json:"kind,omitempty" enum:"left,inner" desc:"What happens to a row with nothing to look up: left keeps it, inner drops it."`
	On   Expr   `json:"on" desc:"The condition that matches a row here with a row there."`
}

// Sort is one entry of the order list. It sorts by an expression rather than by a position, so a
// column that is not in the answer can still order it.
type Sort struct {
	Expr Expr `json:"expr" desc:"What to sort by: a selection's name, or an expression."`
	Desc bool `json:"desc,omitempty" desc:"Largest first."`
}

// Range is a window onto the axis a question declares with a `slice`.
//
// It is deliberately not part of the question. A question read over a window that moves with the
// clock would otherwise be a different question every day, and nothing computed yesterday could be
// reused today — which is the whole reason a range is worth having.
type Range struct {
	From string `json:"from" desc:"Where the window starts, inclusive: a date, or a moment."`
	To   string `json:"to" desc:"Where the window ends, exclusive."`
	// Zone is the zone the window's slices are cut in: a name like `Asia/Shanghai`, an offset like
	// `+08:00`, or left out for UTC. It decides where one slice ends and the next begins — it does not
	// decide what a bucket is, because a bucket is `date_trunc` on a column and only the source can
	// compute that. What the zone adds on top is which instant a bucket's value stands for, and
	// therefore what a stored slice is filed under.
	Zone string `json:"zone,omitempty" desc:"The zone the window's slices are cut in: a name like Asia/Shanghai, an offset like +08:00, or empty for UTC. Both ends of the window fall on a boundary of this zone. It does not change how the source buckets a column, only which rows each slice reads and which instant a bucket stands for."`
}

// Expr is one node of an expression. Which fields are read follows from Kind, and the kinds are a
// closed set.
type Expr struct {
	// Kind is one of the constants below.
	Kind string `json:"kind" enum:"column,literal,call,binary,unary,case,list,exists,slice" desc:"Which kind of node this is. The fields below that matter follow from it."`
	// Name is a column or a measure of the source this expression names.
	Name string `json:"name,omitempty" desc:"A column or a measure of the source this expression names."`
	// From is which source the name belongs to: empty means this question's own, and anything else
	// is the `as` of a joined answer. It is a field rather than a `a.b` string because a name is not
	// a path, and writing one as text would be parsing again — the one thing this tree exists to
	// avoid.
	From string `json:"from,omitempty" desc:"Which source the name belongs to: empty for this question's own, otherwise the name a joined answer was given."`
	// Grain rounds a moment to a calendar unit. Only a column that holds one may carry it.
	Grain string `json:"grain,omitempty" enum:"second,minute,hour,day,week,month,quarter,year" desc:"Read the column at this grain. Only a column a dataset declares as a time may carry it."`
	// Type and Value are a literal: its classification, and the value written out.
	Type  string `json:"type,omitempty" desc:"A literal's classification: text, number, boolean, date, time or datetime."`
	Value string `json:"value,omitempty" desc:"The literal itself, written out. A number is written as digits, everything else as the text it is."`
	// Fn is a function the dialect declares, and Op an operator; both carry their arguments in Args.
	Fn   string `json:"fn,omitempty" enum:"sum,avg,min,max,count,count_distinct,percentile,contains,substr,upper,lower,trim,length,concat,coalesce,abs,round" desc:"The function, for a call."`
	Op   string `json:"op,omitempty" enum:"add,sub,mul,div,mod,eq,ne,gt,gte,lt,lte,and,or,not,in,not_in,like,is_null,is_not_null" desc:"The operator, for a binary or unary node."`
	Args []Expr `json:"args,omitempty" desc:"The function's or operator's arguments."`
	// Whens and Else are a `case`: a list of conditions and the value each answers with.
	Whens []When `json:"whens,omitempty" desc:"The conditions of a case, in order."`
	Else  *Expr  `json:"else,omitempty" desc:"What a case answers when no condition held."`
	// Query is a subquery: the body of an `exists`, or the right-hand side of an `in`. Its names
	// resolve in its own source first and then in the question around it, which is what makes a
	// correlated condition — "belongs to a set this row's id is in" — expressible without a join.
	Query *Question `json:"query,omitempty" desc:"The question a condition is asked of: the same object as this one, nested. Its names resolve in its own source first and then in the question around it."`
}

// When is one arm of a `case`.
type When struct {
	Cond Expr `json:"cond" desc:"The condition to test."`
	Then Expr `json:"then" desc:"What the case answers when it holds."`
}

// The kinds of expression node. Every one of them is rendered by the dialect except `column`, whose
// SQL depends on the dataset that declares it, and `slice`, which is a column read at a grain and
// marked as the axis a range may be cut along.
const (
	ExprColumn  = "column"
	ExprLiteral = "literal"
	ExprCall    = "call"
	ExprBinary  = "binary"
	ExprUnary   = "unary"
	ExprCase    = "case"
	ExprList    = "list"
	ExprExists  = "exists"
	// ExprSlice is a column a question declares as its axis: it reads that column at a grain, and it
	// says which column a window narrows. It is a kind of its own rather than a `column` with a grain
	// because the two mean different things — a grain is how a value is read, an axis is what a range
	// is cut along — and inferring the second from the first would be the platform guessing.
	ExprSlice = "slice"
)

// The operators, by name rather than by symbol: `<>` and `!=` are the same operator written two
// ways, and which one to write is the dialect's business.
const (
	OpAdd = "add"
	OpSub = "sub"
	OpMul = "mul"
	OpDiv = "div"
	OpMod = "mod"

	OpEq  = "eq"
	OpNe  = "ne"
	OpGt  = "gt"
	OpGte = "gte"
	OpLt  = "lt"
	OpLte = "lte"

	OpAnd = "and"
	OpOr  = "or"
	OpNot = "not"

	OpIn        = "in"
	OpNotIn     = "not_in"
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
		OpAnd, OpOr, OpNot,
		OpIn, OpNotIn, OpLike, OpIsNull, OpIsNotNull,
	}
}

// ExprKinds is every kind of expression node, for the same reason.
func ExprKinds() []string {
	return []string{ExprColumn, ExprLiteral, ExprCall, ExprBinary, ExprUnary, ExprCase, ExprList,
		ExprExists, ExprSlice}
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
)

// The grammar of a node, where a struct tag cannot state it: which fields exist follows from `kind`,
// and the model needs to be told that rather than left to fill every field it can see. A call is
// applied to args and carries no name; a column is a name and takes no args.
func (Expr) SchemaName() string { return "expr" }

func (Expr) SchemaDef() map[string]any {
	column := map[string]any{"type": "string", "description": "A column or measure of the source this node names."}
	args := map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/expr"},
		"description": "The operands: one column for an aggregate, two for a binary operator."}
	// No enum: which functions exist is the engine's answer, not this package's, and a list written
	// here would be a second answer that drifts from it.
	fn := map[string]any{"type": "string", "description": "The function this call applies: sum, avg, min, max, count, count_distinct, percentile, and the string and number helpers the engine declares."}
	op := map[string]any{"type": "string", "enum": Ops(), "description": "The operator, for a binary or unary node."}
	grain := map[string]any{"type": "string", "enum": Grains(), "description": "Read a time column at this grain."}
	branch := func(kind string, properties map[string]any, required ...string) map[string]any {
		properties["kind"] = map[string]any{"const": kind}
		return map[string]any{"type": "object", "properties": properties,
			"required": append(required, "kind"), "additionalProperties": false}
	}
	return map[string]any{"oneOf": []any{
		branch("column", map[string]any{"name": column}, "name"),
		branch("literal", map[string]any{
			"type":  map[string]any{"type": "string", "enum": []string{"text", "number", "boolean", "date", "time", "datetime"}},
			"value": map[string]any{"type": "string", "description": "The literal itself, written out."},
		}, "type", "value"),
		branch("call", map[string]any{"fn": fn, "args": args}, "fn", "args"),
		branch("binary", map[string]any{"op": op, "args": args}, "op", "args"),
		branch("unary", map[string]any{"op": op, "args": args}, "op", "args"),
		branch("case", map[string]any{"args": args}, "args"),
		branch("list", map[string]any{"args": args}, "args"),
		branch("exists", map[string]any{"args": args}, "args"),
		branch("slice", map[string]any{"name": column, "grain": grain}, "name", "grain"),
	}}
}
