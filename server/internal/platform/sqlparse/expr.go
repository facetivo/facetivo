package sqlparse

import (
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
)

// Expressions are read by precedence climbing, one function per level. The levels are SQL's own —
// `a or b and c` has to mean what it means in every other engine, or a statement read here and
// written somewhere else would answer something the author did not ask for.

func (p *parser) expr() (Expr, error) { return p.or() }

func (p *parser) or() (Expr, error) {
	left, err := p.and()
	if err != nil {
		return Expr{}, err
	}
	for p.eatWord("or") {
		at := p.position(p.tokens[p.at-1].at)
		right, err := p.and()
		if err != nil {
			return Expr{}, err
		}
		left = binary(domain.OpOr, left, right)
		left.At = at
	}
	return left, nil
}

func (p *parser) and() (Expr, error) {
	left, err := p.not()
	if err != nil {
		return Expr{}, err
	}
	for p.eatWord("and") {
		right, err := p.not()
		if err != nil {
			return Expr{}, err
		}
		left = binary(domain.OpAnd, left, right)
	}
	return left, nil
}

// not sits above comparison, not below it: `not a = b` is `not (a = b)`, which is what every engine
// reads and what a reader that bound it tighter would quietly invert.
func (p *parser) not() (Expr, error) {
	if p.eatWord("not") {
		at := p.position(p.tokens[p.at-1].at)
		inner, err := p.not()
		if err != nil {
			return Expr{}, err
		}
		out := unary(domain.OpNot, inner)
		out.At = at
		return out, nil
	}
	return p.comparison()
}

func (p *parser) comparison() (Expr, error) {
	left, err := p.additive()
	if err != nil {
		return Expr{}, err
	}
	if p.isPunct("||") {
		return Expr{}, p.fail("`||` is not read here: write `concat(a, b)`")
	}
	if p.isWord("is") {
		p.at++
		negated := p.eatWord("not")
		if p.eatWord("distinct") {
			if err := p.wantWord("from", "after IS DISTINCT"); err != nil {
				return Expr{}, err
			}
			right, err := p.additive()
			if err != nil {
				return Expr{}, err
			}
			op := domain.OpDistinct
			if negated {
				op = domain.OpNotDistinct
			}
			return binary(op, left, right), nil
		}
		if !p.eatWord("null") {
			return Expr{}, p.fail("IS expects NULL or DISTINCT FROM")
		}
		if negated {
			return unary(domain.OpIsNotNull, left), nil
		}
		return unary(domain.OpIsNull, left), nil
	}

	// `not in`, `not like` and `not between` are the negated forms of the three predicates below.
	// They are read here rather than as a `not` above the whole comparison, because the operators
	// exist in the tree and a wrapper of `not` would be a different (if equivalent) shape.
	negated := false
	if p.isWord("not") && (p.isWordAt(1, "in") || p.isWordAt(1, "like") || p.isWordAt(1, "between")) {
		p.at++
		negated = true
	}

	switch {
	case p.isWord("in"):
		return p.inList(left, negated)
	case p.isWord("like"):
		p.at++
		right, err := p.additive()
		if err != nil {
			return Expr{}, err
		}
		if p.isWord("escape") {
			return Expr{}, p.fail("`like … escape` is not read here: the pattern's escape is " +
				"the engine's, and this layer has none to give it")
		}
		out := binary(domain.OpLike, left, right)
		if negated {
			return unary(domain.OpNot, out), nil
		}
		return out, nil
	case p.isWord("between"):
		p.at++
		low, err := p.additive()
		if err != nil {
			return Expr{}, err
		}
		if err := p.wantWord("and", "`between` reads `between low and high`"); err != nil {
			return Expr{}, err
		}
		high, err := p.additive()
		if err != nil {
			return Expr{}, err
		}
		// `between` is two comparisons over one value. The tree has no node for it, and a node that
		// meant exactly this would be a second way to write `>=` and `<=`.
		out := binary(domain.OpAnd,
			binary(domain.OpGte, left, low),
			binary(domain.OpLte, left, high))
		if negated {
			return unary(domain.OpNot, out), nil
		}
		return out, nil
	case negated:
		return Expr{}, p.fail("`not` reads `in`, `like` or `between`, found %s", p.found())
	}

	if op := p.comparisonOp(); op != "" {
		p.at++
		right, err := p.additive()
		if err != nil {
			return Expr{}, err
		}
		return binary(op, left, right), nil
	}
	return left, nil
}

func (p *parser) comparisonOp() string {
	t := p.peek()
	if t.kind != kindPunct {
		return ""
	}
	switch t.text {
	case "=":
		return domain.OpEq
	case "<>", "!=":
		return domain.OpNe
	case "<":
		return domain.OpLt
	case "<=":
		return domain.OpLte
	case ">":
		return domain.OpGt
	case ">=":
		return domain.OpGte
	}
	return ""
}

func (p *parser) inList(left Expr, negated bool) (Expr, error) {
	p.at++
	if p.isPunct("(") && p.peekAt(1).kind == kindName && !p.peekAt(1).quoted &&
		strings.EqualFold(p.peekAt(1).text, "select") {
		return Expr{}, p.fail("a subquery after `in` is not read here yet")
	}
	if err := p.want("(", "after `in`, read `(` and the values"); err != nil {
		return Expr{}, err
	}
	if p.isPunct(")") {
		// `in ()` is not a list, and every engine refuses it: a condition that matches nothing is a
		// condition somebody meant to fill in.
		return Expr{}, p.fail("`in ()` has no values in it")
	}
	values := make([]Expr, 0, 4)
	for !p.isPunct(")") {
		one, err := p.expr()
		if err != nil {
			return Expr{}, err
		}
		values = append(values, one)
		if !p.eat(",") {
			break
		}
	}
	if err := p.want(")", "the list after `in`"); err != nil {
		return Expr{}, err
	}
	op := domain.OpIn
	if negated {
		op = domain.OpNotIn
	}
	return binary(op, left, Expr{Kind: domain.ExprList, Args: values}), nil
}

func (p *parser) additive() (Expr, error) {
	left, err := p.multiplicative()
	if err != nil {
		return Expr{}, err
	}
	for {
		op := ""
		switch {
		case p.isPunct("+"):
			op = domain.OpAdd
		case p.isPunct("-"):
			op = domain.OpSub
		default:
			return left, nil
		}
		p.at++
		right, err := p.multiplicative()
		if err != nil {
			return Expr{}, err
		}
		left = binary(op, left, right)
	}
}

func (p *parser) multiplicative() (Expr, error) {
	left, err := p.unary()
	if err != nil {
		return Expr{}, err
	}
	for {
		op := ""
		switch {
		case p.isPunct("*"):
			op = domain.OpMul
		case p.isPunct("/"):
			op = domain.OpDiv
		case p.isPunct("%"):
			op = domain.OpMod
		default:
			return left, nil
		}
		p.at++
		right, err := p.unary()
		if err != nil {
			return Expr{}, err
		}
		left = binary(op, left, right)
	}
}

func (p *parser) unary() (Expr, error) {
	if p.isPunct("-") {
		mark := p.peek().at
		p.at++
		// A sign in front of a number is part of the number. In front of anything else it has no
		// node to sit in — the tree has no negation — so it is refused rather than dropped.
		if t := p.peek(); t.kind == kindNumber {
			p.at++
			return Expr{Kind: domain.ExprLiteral, Type: datasource.TypeNumber,
				Value: "-" + t.text}, nil
		}
		return Expr{}, p.failAt(mark, "a negated value is not read here: move the sign into "+
			"the number, or write `0 - …`")
	}
	if p.eat("+") {
		return p.unary()
	}
	return p.postfix()
}

func (p *parser) postfix() (Expr, error) {
	base, err := p.primary()
	if err != nil {
		return Expr{}, err
	}
	for {
		switch {
		case p.eat("."):
			if p.isPunct("@") {
				if base.Kind != domain.ExprColumn || base.From != "" {
					return Expr{}, p.fail("qualify a data definition with a dataset alias")
				}
				base, err = p.dataDefinition(base.Name)
				if err != nil {
					return Expr{}, err
				}
				continue
			}
			field, err := p.name("a field after `.`")
			if err != nil {
				return Expr{}, err
			}
			base = Expr{Kind: domain.ExprField, Field: field.ident(), Args: []Expr{base}}
		case p.eat("["):
			selector, err := p.expr()
			if err != nil {
				return Expr{}, err
			}
			if err := p.want("]", "the index selector"); err != nil {
				return Expr{}, err
			}
			base = Expr{Kind: domain.ExprIndex, Args: []Expr{base, selector}}
		default:
			return base, nil
		}
	}
}

func (p *parser) dataDefinition(from string) (Expr, error) {
	at := p.peek().at
	p.at++
	name, err := p.name("a data definition name after `@`")
	if err != nil {
		return Expr{}, err
	}
	if name.quoted || !ValidDataDefinitionName(name.ident()) {
		return Expr{}, p.failAt(name.at, "use an unquoted data definition name with letters, digits and underscores")
	}
	return Expr{
		Kind: exprDataDefinition, Name: name.ident(), From: from, At: p.position(at),
		Clause: p.clause,
	}, nil
}

func (p *parser) primary() (Expr, error) {
	t := p.peek()
	switch t.kind {
	case kindNumber:
		p.at++
		return Expr{Kind: domain.ExprLiteral, Type: datasource.TypeNumber, Value: t.text}, nil
	case kindString:
		p.at++
		return Expr{Kind: domain.ExprLiteral, Type: datasource.TypeText, Value: t.text}, nil
	case kindPunct:
		if t.text == "@" {
			return p.dataDefinition("")
		}
		if t.text == "(" {
			p.at++
			if p.isWord("select") {
				return Expr{}, p.fail("a subquery is not read here yet")
			}
			inner, err := p.expr()
			if err != nil {
				return Expr{}, err
			}
			if err := p.want(")", "the bracket"); err != nil {
				return Expr{}, err
			}
			return inner, nil
		}
		return Expr{}, p.fail("`%s` does not begin a value", t.text)
	case kindName:
		if !t.quoted {
			switch t.upper() {
			case "TRUE", "FALSE":
				p.at++
				return Expr{Kind: domain.ExprLiteral, Type: datasource.TypeBoolean,
					Value: strings.ToLower(t.text)}, nil
			case "NULL":
				p.at++
				return Expr{Kind: domain.ExprLiteral, Type: domain.TypeNull}, nil
			case "CASE":
				return p.caseOf()
			case "EXISTS":
				// A question inside a condition is a question the platform does not run: what it can
				// answer is one statement over datasets, and an existence test is a second one.
				return Expr{}, p.fail("`exists` is not read here: write the condition over the rows " +
					"the statement already reads")
			case "SELECT":
				return Expr{}, p.fail("a subquery is not read here yet")
			case "CAST":
				if p.peekAt(1).kind == kindPunct && p.peekAt(1).text == "(" {
					return p.cast()
				}
			case "INTERVAL":
				return Expr{}, p.fail("`interval` is not read here")
			case "DATE", "TIME", "TIMESTAMP":
				if next := p.peekAt(1); next.kind == kindString {
					p.at += 2
					kind := strings.ToLower(t.text)
					if kind == "timestamp" {
						kind = datasource.TypeDateTime
					}
					return Expr{Kind: domain.ExprLiteral, Type: kind, Value: next.text}, nil
				}
			}
		}
		p.at++
		if p.isPunct("(") {
			return p.call(t)
		}
		return Expr{Kind: domain.ExprColumn, Name: t.ident()}, nil
	}
	return Expr{}, p.fail("expected a value, found %s", p.found())
}

// call reads a function and its arguments. `count(*)` is a call with no argument, which is how the
// tree spells "how many rows" — the star is a name the engine knows, not a column.
func (p *parser) call(fn token) (Expr, error) {
	p.at++
	name := fn.text
	if !fn.quoted {
		name = strings.ToLower(name)
	}
	spec, _ := querylang.Function(name)
	if p.eatWord("distinct") {
		if !spec.Distinct || fn.quoted {
			return Expr{}, p.fail("DISTINCT inside an aggregate is only supported by COUNT")
		}
		args, err := p.distinctArguments()
		if err != nil {
			return Expr{}, err
		}
		if err := p.want(")", "the argument of `count(distinct …)`"); err != nil {
			return Expr{}, err
		}
		return p.callSuffix(Expr{Kind: domain.ExprCall, Fn: name, Distinct: true, Args: args})
	}
	args := make([]Expr, 0, 2)
	if p.eat("*") {
		if fn.quoted || spec.Access != querylang.Presence {
			return Expr{}, p.fail("only COUNT accepts a star argument")
		}
		args = nil
	} else if !p.isPunct(")") {
		for {
			one, err := p.expr()
			if err != nil {
				return Expr{}, err
			}
			args = append(args, one)
			if !p.eat(",") {
				break
			}
		}
	}
	if err := p.want(")", "the argument list of `"+fn.text+"`"); err != nil {
		return Expr{}, err
	}
	if spec.Rule == querylang.Grain && !fn.quoted {
		return p.grainOf(fn, args)
	}
	return p.callSuffix(Expr{Kind: domain.ExprCall, Fn: name, Args: args})
}

func (p *parser) distinctArguments() ([]Expr, error) {
	start := p.at
	first, err := p.expr()
	parenthesized := false
	if err != nil {
		// SQL also spells a distinct tuple as COUNT(DISTINCT (a, b)).
		p.at = start
		if !p.eat("(") {
			return nil, err
		}
		first, err = p.expr()
		if err != nil {
			return nil, err
		}
		if !p.isPunct(",") {
			return nil, p.fail("a distinct tuple requires comma-separated values")
		}
		parenthesized = true
	}
	args := []Expr{first}
	for p.eat(",") {
		one, err := p.expr()
		if err != nil {
			return nil, err
		}
		args = append(args, one)
	}
	if parenthesized {
		if err := p.want(")", "the distinct tuple"); err != nil {
			return nil, err
		}
	}
	return args, nil
}

// grainOf reads `date_trunc('day', ordered_on)` as that column read at that grain.
//
// It is the platform's operation, not an engine's function: a text column is a slice of itself, an
// epoch is divided, a moment is truncated by the engine's own word for it, and which of those
// applies is decided from the column's declaration — `Dialect.Round`. Returning the column with a
// grain rather than a call is what keeps the meaning in one place: the same tree the model builds,
// the same permission checks, the same per-engine SQL.
func (p *parser) grainOf(fn token, args []Expr) (Expr, error) {
	if len(args) != 2 {
		return Expr{}, p.failAt(fn.at, "`date_trunc` takes a grain and a column, as in "+
			"date_trunc('day', ordered_on)")
	}
	unit := args[0]
	if unit.Kind != domain.ExprLiteral || unit.Type != datasource.TypeText || !domain.IsGrain(unit.Value) {
		return Expr{}, p.failAt(fn.at, "the first argument of `date_trunc` is a grain written as "+
			"text: one of %s", strings.Join(domain.Grains(), ", "))
	}
	// A column read at a grain is the tree's own shape: it carries the declaration checks and the
	// per-engine round. Anything else — a time the statement computed, the clock — is a value, and
	// stays a call for the compiler to translate.
	column := args[1]
	if column.Kind != domain.ExprColumn {
		return Expr{Kind: domain.ExprCall, Fn: "date_trunc", Args: args}, nil
	}
	if column.Grain != "" {
		return Expr{}, p.failAt(fn.at, "`%s` is already read by the %s", column.Name, column.Grain)
	}
	column.Grain = unit.Value
	return column, nil
}

func (p *parser) caseOf() (Expr, error) {
	p.at++
	out := Expr{Kind: domain.ExprCase}
	if !p.isWord("when") {
		return Expr{}, p.fail("`case` reads `when … then … end`")
	}
	for p.eatWord("when") {
		cond, err := p.expr()
		if err != nil {
			return Expr{}, err
		}
		if err := p.wantWord("then", "after `when` and its condition"); err != nil {
			return Expr{}, err
		}
		then, err := p.expr()
		if err != nil {
			return Expr{}, err
		}
		out.Whens = append(out.Whens, When{Cond: cond, Then: then})
	}
	if p.eatWord("else") {
		other, err := p.expr()
		if err != nil {
			return Expr{}, err
		}
		out.Else = &other
	}
	if err := p.wantWord("end", "to close `case`"); err != nil {
		return Expr{}, err
	}
	return out, nil
}

func binary(op string, args ...Expr) Expr {
	return Expr{Kind: domain.ExprBinary, Op: op, Args: args}
}

func unary(op string, arg Expr) Expr {
	return Expr{Kind: domain.ExprUnary, Op: op, Args: []Expr{arg}}
}
