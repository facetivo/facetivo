package sqlparse

import (
	"github.com/facetivo/facetivo/server/internal/domain"
)

// Expand replaces every `*` with the columns its source declares.
//
// This is the one place the platform could quietly decide what a reader sees, so it decides
// nothing. The declaration is the list: same order, same columns, **including the ones that may not
// appear in an answer**. A `*` over a dataset holding a column nobody is allowed to show is a
// question that cannot be answered, and the useful answer is to say which column stopped it — not to
// leave that column out and return something that looks right. Dropping it here would be the
// platform choosing the shape of an answer, which is the thing this layer exists to stop.
//
// So the columns that come back still have to pass the checks a question's selections pass, by the
// same code, with the same messages. This function only turns a shorthand into the names it stands
// for; whether each name may be selected is not its question.
func Expand(q *Query, declared map[string]*domain.Dataset) (*Query, error) {
	if q == nil {
		return nil, &Error{Message: "a question cannot be nil"}
	}
	out := *q
	out.Select = make([]Projection, 0, len(q.Select))
	// One source needs no qualification — a bare name is unambiguous — and two do, so the expanded
	// names carry the side they came from exactly when the statement had to.
	qualify := len(q.From) > 1
	for _, one := range q.Select {
		if !one.Star {
			out.Select = append(out.Select, one)
			continue
		}
		rel, names, err := sourceOf(q, one, declared)
		if err != nil {
			return nil, err
		}
		from := ""
		if qualify {
			from = rel.Name()
		}
		for _, name := range names {
			out.Select = append(out.Select, Projection{Expr: Expr{
				Kind: domain.ExprColumn,
				Name: name,
				From: from,
			}})
		}
	}
	return &out, nil
}

// sourceOf is which relation a star stands for, and the names that relation offers.
//
// A dataset answers with its declaration. A question in brackets answers with the names it projects,
// because that is the only list it has — a derived table has no declaration of its own, and asking
// the table underneath would be exactly the silent widening the declaration exists to prevent.
func sourceOf(q *Query, star Projection, declared map[string]*domain.Dataset) (Relation, []string, error) {
	rel, err := relationNamed(q, star)
	if err != nil {
		return Relation{}, nil, err
	}
	if rel.Unnest != nil {
		return rel, []string{rel.Element}, nil
	}
	if rel.Query != nil {
		names, err := projectedNames(rel.Query, star)
		if err != nil {
			return Relation{}, nil, err
		}
		return rel, names, nil
	}
	item, ok := declared[rel.Dataset]
	if !ok || item == nil {
		return Relation{}, nil, &Error{Clause: "select", Position: star.At,
			Message: "this build was given no declaration for `" + rel.Dataset + "`, so `*` cannot be " +
				"told what it stands for"}
	}
	out := make([]string, 0, len(item.Columns))
	for _, column := range item.Columns {
		out = append(out, column.Name)
	}
	return rel, out, nil
}

// relationNamed is which relation the star stands for, and refusing to guess between two.
func relationNamed(q *Query, star Projection) (Relation, error) {
	if star.From == "" {
		if len(q.From) != 1 {
			return Relation{}, &Error{Clause: "select", Position: star.At,
				Message: "`*` is not one list here: this statement reads more than one source, so write " +
					"`name.*` for the one meant"}
		}
		return q.From[0], nil
	}
	for _, one := range q.From {
		if one.Name() == star.From {
			return one, nil
		}
	}
	return Relation{}, &Error{Clause: "select", Position: star.At,
		Message: "`" + star.From + "` is not a source of this statement"}
}

// projectedNames is what a question in brackets offers: the names it selects, in its own order.
func projectedNames(inner *Query, star Projection) ([]string, error) {
	if len(inner.UnionAll) > 0 {
		return projectedNames(inner.UnionAll[0], star)
	}
	out := make([]string, 0, len(inner.Select))
	for _, one := range inner.Select {
		if one.Star {
			return nil, &Error{Clause: "select", Position: star.At,
				Message: "the question in brackets selects `*` too, so nothing here can say what its " +
					"columns are: name them there"}
		}
		name := one.As
		if name == "" && one.Expr.Kind == exprDataDefinition {
			name = one.Expr.Name
		}
		if name == "" {
			c := &converter{scope: inner.From}
			expr, err := c.expr(one.Expr)
			if err != nil {
				return nil, err
			}
			name = expr.OutputName()
		}
		if name == "" {
			return nil, &Error{Clause: "select", Position: star.At,
				Message: "every column of a question in brackets needs a name before `*` can stand for " +
					"it: write `as`"}
		}
		out = append(out, name)
	}
	return out, nil
}

func (p *parser) unnest() (Relation, error) {
	p.at += 2 // UNNEST(
	array, err := p.expr()
	if err != nil {
		return Relation{}, err
	}
	if !p.eat(")") || !p.eatWord("as") {
		return Relation{}, p.fail("write `unnest(array) as alias(element)` with one array per expansion")
	}
	alias, err := p.name("a source alias for the expansion")
	if err != nil {
		return Relation{}, err
	}
	if !p.eat("(") {
		return Relation{}, p.fail("name the element column in parentheses after the source alias")
	}
	element, err := p.name("an element column name")
	if err != nil {
		return Relation{}, err
	}
	if !p.eat(")") {
		return Relation{}, p.fail("an array expansion has exactly one element column")
	}
	return Relation{Unnest: &array, As: alias.ident(), Element: element.ident()}, nil
}
