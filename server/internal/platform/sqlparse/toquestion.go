package sqlparse

import (
	"fmt"
	"strconv"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// ToQuestion is the statement turned into the question the platform runs.
//
// This is the step that makes the tree the only thing that executes: after it, nothing downstream
// knows a statement was ever written. What it can express is what a question can — so the places
// where SQL is wider than this tree are refused here, by name, rather than flattened into something
// that looks the same and means less.
func ToQuestion(q *Query, declared map[string]*domain.Dataset) (*domain.Question, error) {
	c := &converter{declared: declared}
	return c.question(q)
}

// converter turns statements into questions. It carries the declarations because `*` is the one
// thing that needs them, and it carries nothing else: a name is checked against a declaration by the
// resolver, after this, where the rules about what may be selected live.
type converter struct {
	declared map[string]*domain.Dataset
}

func (c *converter) question(q *Query) (*domain.Question, error) {
	expanded, err := Expand(q, c.declared)
	if err != nil {
		return nil, err
	}
	out := &domain.Question{Limit: expanded.Limit, Offset: expanded.Offset}

	// A relation is the question's own source, and every other one is a join. The chain is what the
	// question can hold; a join written as a tree is refused before it gets here.
	if len(expanded.From) == 0 {
		return nil, &Error{Clause: "from", Message: "a statement reads rows from somewhere"}
	}
	base, err := c.source(expanded.From[0])
	if err != nil {
		return nil, err
	}
	out.From = base
	for _, one := range expanded.From[1:] {
		source, err := c.source(one)
		if err != nil {
			return nil, err
		}
		kind := one.Join
		if kind == "" {
			kind = domain.JoinInner
		}
		on, err := c.expr(one.On)
		if err != nil {
			return nil, err
		}
		out.Joins = append(out.Joins, domain.Join{Source: source, As: one.As, Kind: kind, On: on})
	}

	// The select list, each entry under the name everything else refers to it by. What was written is
	// kept beside what it became, because a group key is a position in this list and has to be found
	// in the list as it was written.
	taken := make(map[string]bool, len(expanded.Select))
	written := make([]Expr, 0, len(expanded.Select))
	for at, one := range expanded.Select {
		key := one.As
		if key == "" && one.Expr.Kind == domain.ExprColumn {
			key = one.Expr.Name
		}
		if key == "" {
			return nil, &Error{Clause: "select", Position: one.At,
				Message: fmt.Sprintf("the %s entry needs a name: write `as`", ordinal(at+1))}
		}
		if taken[key] {
			return nil, &Error{Clause: "select", Position: one.At,
				Message: fmt.Sprintf("two entries are carried under `%s`: a group, an order and a drawing "+
					"all point at a name, so a name points at one entry", key)}
		}
		taken[key] = true
		expr, err := c.expr(one.Expr)
		if err != nil {
			return nil, err
		}
		out.Select = append(out.Select, domain.Select{Expr: expr, Key: key})
		written = append(written, one.Expr)
	}

	for _, one := range expanded.Group {
		// A whole number is a position: in SQL `group by 1` means the first entry of the answer, not
		// the constant 1, and that is the form this tree already speaks in — which is also why the
		// number has to be read before it is compared as an expression.
		if n, ok := positionLiteral(one); ok {
			if n < 1 || n > len(written) {
				return nil, &Error{Clause: "group", Message: fmt.Sprintf(
					"`group by %d` is not a position in this answer: it carries %d entries", n, len(written))}
			}
			out.Group = append(out.Group, n)
			continue
		}
		at := positionOf(written, one, len(expanded.From) == 1)
		if at < 0 {
			return nil, &Error{Clause: "group", Message: "`group by` names something the answer does not " +
				"carry: a group is a position in the select list here, so the column has to be selected too"}
		}
		out.Group = append(out.Group, at)
	}

	if out.Where, err = c.exprs(expanded.Where); err != nil {
		return nil, err
	}
	if out.Having, err = c.exprs(expanded.Having); err != nil {
		return nil, err
	}
	for _, one := range expanded.Order {
		ordered := one.Expr
		// Resolve order positions and aliases to selection keys, not constants.
		// Preserve priority, direction, duplicates and qualified sources.
		if n, ok := positionLiteral(ordered); ok {
			if n < 1 || n > len(out.Select) {
				return nil, &Error{Clause: "order", Message: fmt.Sprintf(
					"`order by %d` is not a position in this answer: it carries %d entries", n, len(out.Select))}
			}
			ordered = Expr{Kind: domain.ExprColumn, Name: out.Select[n-1].Key}
		}
		expr, err := c.expr(ordered)
		if err != nil {
			return nil, err
		}
		out.Order = append(out.Order, domain.Sort{Expr: expr, Desc: one.Desc})
	}
	return out, nil
}

// source preserves relations; only explicit derived tables become nested questions.
// Bare JOINs must not project or deduplicate, which would lose columns or change multiplicity.
func (c *converter) source(one Relation) (domain.Source, error) {
	if one.Query != nil {
		inner, err := c.question(one.Query)
		if err != nil {
			return domain.Source{}, err
		}
		return domain.Source{Query: inner, As: one.As, CTE: one.CTE}, nil
	}
	if one.Dataset == "" {
		return domain.Source{}, &Error{Clause: "from", Message: "a relation names no dataset"}
	}
	return domain.Source{Dataset: one.Dataset, As: one.As}, nil
}

// expr converts supported expressions; IR fields do not enable expression subqueries.
func (c *converter) expr(e Expr) (domain.Expr, error) {
	if e.Kind == domain.ExprExists || e.Query != nil {
		return domain.Expr{}, &Error{Message: "expression subqueries (`exists` / `in (select …)`) are not read here"}
	}
	out := domain.Expr{
		Kind: e.Kind, Name: e.Name, From: e.From, Grain: e.Grain,
		Type: e.Type, Value: e.Value, Fn: e.Fn, Op: e.Op,
	}
	args, err := c.exprs(e.Args)
	if err != nil {
		return domain.Expr{}, err
	}
	out.Args = args
	for _, one := range e.Whens {
		cond, err := c.expr(one.Cond)
		if err != nil {
			return domain.Expr{}, err
		}
		then, err := c.expr(one.Then)
		if err != nil {
			return domain.Expr{}, err
		}
		out.Whens = append(out.Whens, domain.When{Cond: cond, Then: then})
	}
	if e.Else != nil {
		other, err := c.expr(*e.Else)
		if err != nil {
			return domain.Expr{}, err
		}
		out.Else = &other
	}
	return out, nil
}

func (c *converter) exprs(list []Expr) ([]domain.Expr, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]domain.Expr, 0, len(list))
	for _, one := range list {
		expr, err := c.expr(one)
		if err != nil {
			return nil, err
		}
		out = append(out, expr)
	}
	return out, nil
}

// positionLiteral reads integer selection positions in GROUP BY and ORDER BY.
func positionLiteral(e Expr) (int, bool) {
	if e.Kind != domain.ExprLiteral || e.Type != datasource.TypeNumber {
		return 0, false
	}
	n, err := strconv.Atoi(e.Value)
	if err != nil {
		return 0, false
	}
	return n, true
}

// positionOf is which selection a group expression is, or -1 when it is none of them.
//
// One source needs no name, so `group by region` and `select t.region` are the same column there and
// the comparison says so. Two sources do need one, and then the names have to match: guessing which
// side a bare name meant is the one thing this layer never does.
func positionOf(written []Expr, wanted Expr, ignoreFrom bool) int {
	for at, one := range written {
		if sameExpr(one, wanted, ignoreFrom) {
			return at + 1
		}
	}
	return -1
}

func sameExpr(a, b Expr, ignoreFrom bool) bool {
	if a.Kind != b.Kind || a.Name != b.Name || a.Op != b.Op || a.Fn != b.Fn ||
		a.Type != b.Type || a.Value != b.Value || a.Grain != b.Grain {
		return false
	}
	if !ignoreFrom && a.From != b.From {
		return false
	}
	if len(a.Args) != len(b.Args) || len(a.Whens) != len(b.Whens) {
		return false
	}
	for at := range a.Args {
		if !sameExpr(a.Args[at], b.Args[at], ignoreFrom) {
			return false
		}
	}
	for at := range a.Whens {
		if !sameExpr(a.Whens[at].Cond, b.Whens[at].Cond, ignoreFrom) ||
			!sameExpr(a.Whens[at].Then, b.Whens[at].Then, ignoreFrom) {
			return false
		}
	}
	switch {
	case a.Else == nil && b.Else == nil:
		return true
	case a.Else == nil || b.Else == nil:
		return false
	}
	return sameExpr(*a.Else, *b.Else, ignoreFrom)
}

// ordinal writes a position the way a person counts them.
func ordinal(n int) string {
	switch n {
	case 1:
		return "first"
	case 2:
		return "second"
	case 3:
		return "third"
	}
	return fmt.Sprintf("%dth", n)
}
