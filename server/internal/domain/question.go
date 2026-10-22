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
	// and the name it goes under; that name is what a group position can point at.
	Select []Select `json:"select"`
	// From is where the rows come from: a dataset, or another question read as a subquery.
	From Source `json:"from"`
	// Joins are answers looked up from this one. Each must contribute at most one row per row here,
	// which is checked against the other question's grouping — a join that multiplied rows would
	// multiply every measure over them, silently.
	Joins []Join `json:"joins,omitempty"`
	// Where narrows rows. It may not contain an aggregate: what has not been added up yet cannot be
	// compared as if it had been.
	Where []Expr `json:"where,omitempty"`
	// Group is which selections the rows are grouped by, by position in Select. A position must
	// point at a selection that does not aggregate.
	Group []int `json:"group,omitempty"`
	// Having narrows groups, and is the only place an aggregate may be compared.
	Having []Expr `json:"having,omitempty"`
	Order  []Sort `json:"order,omitempty"`
	// Limit and Offset are the ceiling and where to start. Both are brought into range rather than
	// refused: a caller asking for a million rows has asked for less than that.
	Limit  int `json:"limit,omitempty"`
	Offset int `json:"offset,omitempty"`
}

// Select is one entry of the select list.
type Select struct {
	Expr Expr   `json:"expr"`
	As   string `json:"as"`
}

// Source is a dataset, or a question whose answer stands in for one. At most one of the two is set.
//
// As is the name this source is written under, and the name an expression uses to say it means a
// column of *this* source rather than of another. A single source needs none; a joined one must have
// one, because the whole point of a join is that both sides are in scope.
type Source struct {
	Dataset string    `json:"dataset,omitempty"`
	Query   *Question `json:"query,omitempty"`
	As      string    `json:"as,omitempty"`
}

// Join is a second source read with this one, on a condition that answers whether a row here has
// something to look up.
type Join struct {
	Source Source `json:"source"`
	// As is what the joined answer is called. It is required: an expression inside the joined answer
	// says which source it means by this name, and a name the platform invented would be one a
	// question could not have known to write.
	As string `json:"as"`
	// Kind is `left` (the default) or `inner`: what happens to a row here with nothing to look up.
	Kind string `json:"kind,omitempty"`
	On   Expr   `json:"on"`
}

// Sort is one entry of the order list. It sorts by an expression rather than by a position, so a
// column that is not in the answer can still order it.
type Sort struct {
	Expr Expr `json:"expr"`
	Desc bool `json:"desc,omitempty"`
}

// Expr is one node of an expression. Which fields are read follows from Kind, and the kinds are a
// closed set.
type Expr struct {
	// Kind is one of the constants below.
	Kind string `json:"kind"`
	// Name is a column or a measure of the source this expression names.
	Name string `json:"name,omitempty"`
	// From is which source the name belongs to: empty means this question's own, and anything else
	// is the `as` of a joined answer. It is a field rather than a `a.b` string because a name is not
	// a path, and writing one as text would be parsing again — the one thing this tree exists to
	// avoid.
	From string `json:"from,omitempty"`
	// Grain rounds a moment to a calendar unit. Only a column that holds one may carry it.
	Grain string `json:"grain,omitempty"`
	// Type and Value are a literal: its classification, and the value written out.
	Type  string `json:"type,omitempty"`
	Value string `json:"value,omitempty"`
	// Fn is a function the dialect declares, and Op an operator; both carry their arguments in Args.
	Fn   string `json:"fn,omitempty"`
	Op   string `json:"op,omitempty"`
	Args []Expr `json:"args,omitempty"`
	// Whens and Else are a `case`: a list of conditions and the value each answers with.
	Whens []When `json:"whens,omitempty"`
	Else  *Expr  `json:"else,omitempty"`
	// Query is a subquery: the body of an `exists`, or the right-hand side of an `in`. Its names
	// resolve in its own source first and then in the question around it, which is what makes a
	// correlated condition — "belongs to a set this row's id is in" — expressible without a join.
	Query *Question `json:"query,omitempty"`
}

// When is one arm of a `case`.
type When struct {
	Cond Expr `json:"cond"`
	Then Expr `json:"then"`
}

// The kinds of expression node. Every one of them is rendered by the dialect except `column`, whose
// SQL depends on the dataset that declares it.
const (
	ExprColumn  = "column"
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
	return []string{ExprColumn, ExprLiteral, ExprCall, ExprBinary, ExprUnary, ExprCase, ExprList, ExprExists}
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
