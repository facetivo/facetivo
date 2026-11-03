// Package sqlparse reads a SELECT statement into the expression tree the rest of the platform
// already speaks.
//
// It is not a SQL parser. It is a reader for one shape of statement — a row set read from physical
// tables — and it refuses everything else by name, because the tree it produces cannot hold a
// window function, a set operation or a second statement. A reader that accepted those and dropped
// them would answer a different question than the one that was written, which is the one failure
// mode this whole layer exists to prevent.
//
// What is shared with a question is the expression tree: predicates, calls, literals and columns
// are `Expr`, so a condition read from text and a condition built by a tool are the same
// nodes and go through the same checks afterwards. What differs is the envelope — a question is an
// *answer* (aggregates, groups, a window over the answer), while a dataset's definition is a *row
// set* (projections, tables, a join). They are two grammars over one tree, not one grammar with a
// flag.
package sqlparse

import (
	"github.com/facetivo/facetivo/server/internal/domain"
)

// CTE is one question a statement named before reading it, as `with recent as (…)`.
//
// It is a name for a question, and both halves are kept: the name is what the engine is asked for,
// and the question is what everything checked on the way here read. Writing the body out at each
// place the name is used would answer the same rows and take away the engine's choice of
// materializing it once, which is the whole reason to name it.
type CTE struct {
	Name  string
	Query *Query
}

// Query is one statement read: the rows a dataset is made of.
type Query struct {
	// With is what the statement named before its own `select`, in the order it named them. A later
	// name may read an earlier one, which is what makes a chain read the way it looks.
	With []CTE
	// Select is what the row set carries, in order. A `*` is kept as a star rather than expanded,
	// because expanding it is the schema's business — this layer has no schema.
	Select []Projection
	// From is every source read, in the order the statement wrote them, and there is always at
	// least one: nothing is implied. The first is the leftmost leaf of the join chain and holds no
	// other privilege — no source is the primary one, and none of them is "the one this was
	// defined on".
	From   []Relation
	Where  []Expr
	Group  []Expr
	Having []Expr
	Order  []Sort
	// Limit and Offset are a window onto the rows. Zero is "no window", which is what a statement
	// without the clause means.
	Limit  int
	Offset int
}

// Projection is one entry of the select list.
type Projection struct {
	// Star is `*`: the columns this dataset declares, in the order it declares them. Not the columns
	// the table happens to have — the declaration is what a reader was promised, and it is the only
	// list this layer may expand `*` against. Expanding it is resolution's job, because a parser has
	// no declaration to read.
	Star bool
	// From is which source a `t.*` names. Empty is `*` with one source, which is the ordinary case.
	From string
	// At is where the `*` was written, so a refusal raised after parsing still points at the text.
	At   Position
	Expr Expr
	// As is the name this entry is read under afterwards. Empty when the statement named none and
	// the column's own name stands, which is what every engine does.
	As string
}

// Relation is one dataset read, and how it was joined to the ones before it.
//
// It is a dataset and never a table. A physical coordinate is written down in exactly one place —
// the dataset row — so a statement that named `schema.table` would be a second way to reach a
// table, and the one the platform never granted is the one that would matter.
type Relation struct {
	// Dataset is the name of a dataset, and Query is a question standing where one would. Exactly
	// one of them is set: a derived table is not a second kind of statement, it is the same one
	// nested, which is why it needs no node of its own.
	Dataset string
	Query   *Query
	// CTE is set when the name is one the statement gave a question. Query is still filled — it is
	// the body, and every check on the way here reads it — but what the engine is handed is
	// `from CTE`, so the body is written once and materialized at the engine's discretion.
	CTE string
	// As is the name the statement gave this relation, which is what a qualified column refers to.
	As string
	// Join is empty for the base relation, otherwise `inner`, `left` or `cross`.
	Join string
	// On is the condition that matched the rows. Empty for the base relation and for a cross join.
	On Expr
}

// Sort is one entry of the order list.
type Sort struct {
	Expr Expr
	Desc bool
}

// SplitAnd is a condition taken apart at its top-level `AND`s.
//
// A conjunction is a list everywhere else in this platform — a question's conditions are a list, a
// filter row is one condition — so a statement that wrote them with `and` arrives in the same
// shape. The operator is associative, so this changes nothing about what the condition means; it
// only stops one spelling of a conjunction from being a different kind of value downstream.
func SplitAnd(e Expr) []Expr {
	if e.Kind != domain.ExprBinary || e.Op != domain.OpAnd {
		return []Expr{e}
	}
	out := make([]Expr, 0, len(e.Args))
	for _, one := range e.Args {
		out = append(out, SplitAnd(one)...)
	}
	return out
}

// Name is what a message calls this relation: the alias when it has one, otherwise the dataset. A
// derived table has to be given a name — nothing else can refer to it.
func (r Relation) Name() string {
	if r.As != "" {
		return r.As
	}
	return r.Dataset
}
