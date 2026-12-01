package sqlparse

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Parse reads one statement. What it accepts is the grammar in this file and nothing else: every
// other SQL construct is refused by name at the point it was written, because the tree cannot hold
// it and a reader that dropped it would answer a different question.
func Parse(text string) (*Query, error) {
	l := &lexer{src: text}
	tokens, err := l.all()
	if err != nil {
		return nil, err
	}
	p := &parser{src: text, tokens: tokens, defining: map[string]bool{}}
	return p.query()
}

type parser struct {
	src    string
	tokens []token
	at     int
	// clause is the part of the statement being read. It is carried so a refusal can say which
	// part failed without anyone parsing the message afterwards.
	clause string
	// nested is how many brackets deep this question is. A question in brackets ends at the bracket
	// that opened it, not at the end of the statement, and it cannot carry the statement's `;`.
	nested int
	// ctes is the questions this statement has named so far, and defining is the one being read
	// right now: a name in there stands in for a question rather than a dataset, and reading it
	// from its own body is the loop a `recursive` clause exists for.
	ctes     map[string]*Query
	defining map[string]bool
}

func (p *parser) peek() token { return p.tokens[p.at] }

func (p *parser) peekAt(n int) token {
	if p.at+n >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[p.at+n]
}

// isWord is the keyword test. Only an unquoted name can be a keyword: `"from"` is a column called
// from, and a reader that treated it as a clause boundary could not read a dataset that has one.
func (p *parser) isWord(word string) bool { return p.isWordAt(0, word) }

func (p *parser) isWordAt(n int, word string) bool {
	t := p.peekAt(n)
	return t.kind == kindName && !t.quoted && t.upper() == strings.ToUpper(word)
}

func (p *parser) eatWord(word string) bool {
	if p.isWord(word) {
		p.at++
		return true
	}
	return false
}

func (p *parser) isPunct(spelling string) bool {
	t := p.peek()
	return t.kind == kindPunct && t.text == spelling
}

func (p *parser) eat(spelling string) bool {
	if p.isPunct(spelling) {
		p.at++
		return true
	}
	return false
}

func (p *parser) want(spelling, hint string) error {
	if p.eat(spelling) {
		return nil
	}
	return p.fail("expected `%s` %s, found %s", spelling, hint, p.found())
}

func (p *parser) wantWord(word, hint string) error {
	if p.eatWord(word) {
		return nil
	}
	return p.fail("expected `%s` %s, found %s", word, hint, p.found())
}

// found names whatever stands where something else was expected, so a refusal says what the
// statement actually has rather than only what it lacks.
func (p *parser) found() string {
	t := p.peek()
	switch t.kind {
	case kindEOF:
		return "the end of the statement"
	case kindString:
		return "a string"
	case kindNumber:
		return "the number " + t.text
	}
	return "`" + t.text + "`"
}

func (p *parser) fail(format string, args ...any) error {
	return p.failAt(p.peek().at, format, args...)
}

func (p *parser) failAt(offset int, format string, args ...any) error {
	return &Error{Clause: p.clause, Position: positionIn(p.src, offset),
		Message: fmt.Sprintf(format, args...)}
}

// name reads one name and says what it was for.
func (p *parser) name(what string) (token, error) {
	t := p.peek()
	if t.kind != kindName {
		return token{}, p.fail("expected %s, found %s", what, p.found())
	}
	p.at++
	return t, nil
}

// endsClause is whether a word could be the start of the next clause rather than an alias. An
// alias is any name that is not one of these, which is what every engine does with `from a b`.
func (p *parser) endsClause(t token) bool {
	if t.quoted || t.kind != kindName {
		return false
	}
	switch t.upper() {
	case "FROM", "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "OUTER", "ON", "WHERE", "GROUP",
		"HAVING", "ORDER", "LIMIT", "OFFSET", "UNION", "INTERSECT", "EXCEPT", "AND", "OR", "AS",
		"THEN", "WHEN", "ELSE", "END", "ASC", "DESC", "OVER", "NULLS", "BETWEEN", "IN", "IS",
		"LIKE", "NOT", "USING", "NATURAL", "FETCH", "ESCAPE", "FILTER":
		return true
	}
	return false
}

func (p *parser) query() (*Query, error) {
	// A `with` binds for the query it introduces and no further: the names it made are gone once
	// this statement ends, which is what lets a question in brackets name its own.
	saved, savedDefining := p.ctes, p.defining
	defer func() { p.ctes, p.defining = saved, savedDefining }()
	q := &Query{}
	if p.isWord("with") {
		p.at++
		p.defining = map[string]bool{}
		if err := p.withClause(q); err != nil {
			return nil, err
		}
	}
	if err := p.wantWord("select", "a statement begins with `select`"); err != nil {
		return nil, err
	}
	if p.isWord("distinct") {
		return nil, p.fail("`distinct` is not read here: say which column names the row")
	}
	p.clause = "select"
	for {
		one, err := p.projection()
		if err != nil {
			return nil, err
		}
		q.Select = append(q.Select, one)
		if !p.eat(",") {
			break
		}
	}
	// `from` is required, and it names every source: reading a statement must not depend on which
	// row it happens to be stored in. A definition that narrowed "its own rows" would be complete
	// only next to its row, which is the one property a statement cannot be allowed to lose.
	p.clause = "from"
	if err := p.wantWord("from", "a statement says where its rows come from"); err != nil {
		return nil, err
	}
	// A relation may be a question in brackets, so the bracket is `relation`'s to read.
	base, err := p.relation()
	if err != nil {
		return nil, err
	}
	q.From = append(q.From, base)
	for {
		if p.isPunct(",") {
			// SQL's `from a, b` is a cross product, and it is spelled `cross join` here: a comma list
			// is a second way to say one thing, and one of them has to be the one this layer checks.
			return nil, p.fail("a comma in `from` is a cross product: write `cross join`")
		}
		rel, more, err := p.joined()
		if err != nil {
			return nil, err
		}
		if !more {
			break
		}
		q.From = append(q.From, rel)
	}

	if p.eatWord("where") {
		p.clause = "where"
		condition, err := p.expr()
		if err != nil {
			return nil, err
		}
		q.Where = SplitAnd(condition)
	}
	if p.eatWord("group") {
		p.clause = "group"
		if err := p.wantWord("by", "`group` reads `group by`"); err != nil {
			return nil, err
		}
		// The standard's own shapes of `group by` are grouping sets, and none of them is a list of
		// columns this tree can hold: `rollup(a, b)` is three answers in one, not one answer grouped
		// twice. Refused by name so the message is about that, rather than about `rollup` being an
		// unknown function three layers down.
		for _, word := range []string{"rollup", "cube", "grouping"} {
			if p.isWord(word) {
				return nil, p.fail("`group by %s` is not read here: a grouping set is several answers "+
					"in one, and this tree holds one", word)
			}
		}
		if p.isWord("all") {
			return nil, p.fail("`group by all` is not read here: say which columns group the answer")
		}
		for {
			one, err := p.expr()
			if err != nil {
				return nil, err
			}
			q.Group = append(q.Group, one)
			if !p.eat(",") {
				break
			}
		}
	}
	if p.eatWord("having") {
		p.clause = "having"
		condition, err := p.expr()
		if err != nil {
			return nil, err
		}
		q.Having = SplitAnd(condition)
	}
	if p.eatWord("order") {
		p.clause = "order"
		if err := p.wantWord("by", "`order` reads `order by`"); err != nil {
			return nil, err
		}
		for {
			one, err := p.sortKey()
			if err != nil {
				return nil, err
			}
			q.Order = append(q.Order, one)
			if !p.eat(",") {
				break
			}
		}
	}
	if p.eatWord("limit") {
		p.clause = "limit"
		n, err := p.limitOf()
		if err != nil {
			return nil, err
		}
		q.Limit = n
	}
	if p.eatWord("offset") {
		p.clause = "limit"
		n, err := p.count("an offset")
		if err != nil {
			return nil, err
		}
		q.Offset = n
	}
	if p.isWord("fetch") {
		p.clause = "limit"
		return nil, p.fail("`fetch first … rows only` is not read here: write `limit` and `offset`")
	}

	// One statement, and the whole of it. `select 1; drop table x` is a statement this build would
	// otherwise half-read and half-run. A question in brackets is not a statement: it ends at the
	// bracket, and a semicolon there is nobody's.
	p.clause = ""
	if p.nested > 0 {
		if p.peek().kind == kindEOF || p.isPunct(")") {
			return q, nil
		}
		return nil, p.fail("one question is read at a time, and this one continues with %s", p.found())
	}
	p.eat(";")
	if p.peek().kind != kindEOF {
		if p.isWord("union") || p.isWord("intersect") || p.isWord("except") {
			return nil, p.fail("a set operation is not read here: a dataset is one row set, and `%s` makes it two",
				strings.ToLower(p.peek().text))
		}
		return nil, p.fail("one statement is read at a time, and this one continues with %s", p.found())
	}
	return q, nil
}

// projection is one entry of the select list.
func (p *parser) projection() (Projection, error) {
	// `*` is the columns this dataset declares — a name, not a wildcard over a physical table. It is
	// kept as a node rather than expanded here because a parser has no declaration to expand it
	// against, and expanding it against the table instead would expose whatever that has today.
	if p.isPunct("*") {
		at := positionIn(p.src, p.peek().at)
		p.at++
		return Projection{Star: true, At: at}, nil
	}
	if t := p.peek(); t.kind == kindName && p.peekAt(1).kind == kindPunct && p.peekAt(1).text == "." &&
		p.peekAt(2).kind == kindPunct && p.peekAt(2).text == "*" {
		p.at += 3
		return Projection{Star: true, From: t.ident(), At: positionIn(p.src, t.at)}, nil
	}
	expr, err := p.expr()
	if err != nil {
		return Projection{}, err
	}
	out := Projection{Expr: expr}
	if p.eatWord("as") {
		name, err := p.name("a name after `as`")
		if err != nil {
			return Projection{}, err
		}
		out.As = name.ident()
		return out, nil
	}
	if t := p.peek(); t.kind == kindName && !p.endsClause(t) {
		p.at++
		out.As = t.ident()
	}
	return out, nil
}

// datasetName reads the name of a dataset, and refuses a word of the statement standing where one
// should be: `from where` is a forgotten relation, not a dataset called where. A dataset really
// called that is written in quotes.
func (p *parser) datasetName() (token, error) {
	if t := p.peek(); t.kind == kindName && !t.quoted && p.endsClause(t) {
		return token{}, p.fail("expected a dataset, found %s, which is a word of the statement",
			p.found())
	}
	return p.name("a dataset")
}

// derived reads a query in brackets, and the name it is read under. A relation nobody can name is
// a relation nothing can refer to, so the alias is required here — the one place this layer asks
// for a name rather than proposing one.
func (p *parser) derived() (Relation, error) {
	p.at++ // (
	p.nested++
	inner, err := p.query()
	p.nested--
	// Back in the `from` clause: the nested question left the clause as it found it, which is how a
	// refusal about the name after the bracket says where it is.
	p.clause = "from"
	if err != nil {
		return Relation{}, err
	}
	if err := p.want(")", "the question in brackets"); err != nil {
		return Relation{}, err
	}
	out := Relation{Query: inner}
	if p.eatWord("as") {
		name, err := p.name("a name after `as`")
		if err != nil {
			return Relation{}, err
		}
		out.As = name.ident()
		return out, nil
	}
	if t := p.peek(); t.kind == kindName && !p.endsClause(t) {
		p.at++
		out.As = t.ident()
		return out, nil
	}
	return Relation{}, p.fail("the question in brackets needs a name: write `) as q`")
}

// parenthesised says what stands in brackets where a dataset should, and why it cannot be read yet.
// Two different things arrive here — `(select …)` and `(a join b on …)` — and telling them apart is
// the whole value of the message: the first is a subquery, the second is a join written the way that
// makes it a tree, and this layer's `from` is a chain.
func parenthesised(p *parser) string {
	if p.isWordAt(1, "select") {
		return "a subquery in `from` is not read here yet: `from` is a list of datasets, and a " +
			"query in one would make it a tree"
	}
	return "a join in brackets is not read here: `from` is a chain, so `a join (b join c on …) " +
		"on …` has no shape here — write it left to right"
}

// relation is one dataset, and the name the statement gave it.
func (p *parser) relation() (Relation, error) {
	// `( select … ) name` is a table standing where one would, and it is the same query nested
	// rather than a second grammar: the tree already holds a question in that position.
	// A question in brackets may open with a `with`: the clause belongs to the question inside the
	// bracket, not to the statement that holds it.
	if p.isPunct("(") && (p.isWordAt(1, "select") || p.isWordAt(1, "with")) {
		return p.derived()
	}
	if p.isPunct("(") {
		return Relation{}, p.fail("%s", parenthesised(p))
	}
	first, err := p.datasetName()
	if err != nil {
		return Relation{}, err
	}
	if p.isPunct(".") {
		return Relation{}, p.fail("a relation is a dataset, not `schema.table`: the dataset already " +
			"holds the table it reads, and a statement that named one would reach a table nothing granted")
	}
	rel, named, err := p.sourceName(first)
	if err != nil {
		return Relation{}, err
	}
	if !named {
		rel = Relation{Dataset: first.ident()}
	}
	if p.eatWord("as") {
		alias, err := p.name("a name after `as`")
		if err != nil {
			return Relation{}, err
		}
		rel.As = alias.ident()
		return rel, nil
	}
	if t := p.peek(); t.kind == kindName && !p.endsClause(t) {
		p.at++
		rel.As = t.ident()
	}
	return rel, nil
}

// joined reads one join, and whether there was one.
func (p *parser) joined() (Relation, bool, error) {
	kind := ""
	switch {
	case p.isWord("join"):
		// Left where it is: `join` on its own is the inner one, and the shared `eatWord` below
		// consumes it once rather than twice.
		kind = domain.JoinInner
	case p.isWord("inner"):
		p.at++
		kind = domain.JoinInner
	case p.isWord("left"):
		p.at++
		p.eatWord("outer")
		kind = domain.JoinLeft
	case p.isWord("right") || p.isWord("full"):
		return Relation{}, false, p.fail("a `%s` join is not read here: write it as a left join "+
			"from the other side, so the table the rows come from is the first one", strings.ToLower(p.peek().text))
	case p.isWord("cross"):
		p.at++
		kind = "cross"
	case p.isWord("natural"):
		return Relation{}, false, p.fail("`natural join` is not read here: name the columns that match")
	default:
		return Relation{}, false, nil
	}
	if !p.eatWord("join") {
		return Relation{}, false, p.wantWord("join", "every join reads `join` and a table")
	}
	var rel Relation
	var err error
	if next := p.peekAt(1); p.isWord("unnest") && next.kind == kindPunct && next.text == "(" {
		if kind != domain.JoinCross {
			return Relation{}, false, p.fail("write `cross join unnest(array) as alias(element)`")
		}
		rel, err = p.unnest()
	} else {
		rel, err = p.relation()
	}
	if err != nil {
		return Relation{}, false, err
	}
	rel.Join = kind
	if kind == "cross" {
		if p.isWord("on") {
			return Relation{}, false, p.fail("a `cross` join has no `on`: it matches every row with every row")
		}
		return rel, true, nil
	}
	if p.isWord("using") {
		// `using (a)` means the same as `on a = a`, and saying so is the whole of it: one way to
		// write a join condition is one thing to check.
		return Relation{}, false, p.fail("`using` is not read here: write `on` and the columns that match")
	}
	if !p.eatWord("on") {
		return Relation{}, false, p.fail("this join needs `on` and the columns that match")
	}
	condition, err := p.expr()
	if err != nil {
		return Relation{}, false, err
	}
	rel.On = condition
	return rel, true, nil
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

func (p *parser) sortKey() (Sort, error) {
	expr, err := p.expr()
	if err != nil {
		return Sort{}, err
	}
	out := Sort{Expr: expr}
	switch {
	case p.eatWord("asc"):
	case p.eatWord("desc"):
		out.Desc = true
	}
	if p.isWord("nulls") {
		return Sort{}, p.fail("`nulls first` / `nulls last` is not read here: where the empty rows " +
			"go is the engine's answer, not the statement's")
	}
	return out, nil
}

// limitOf rejects explicit zero rows because IR zero means the default limit.
func (p *parser) limitOf() (int, error) {
	if p.eatWord("all") {
		return 0, nil
	}
	if p.isPunct(",") {
		return 0, p.fail("`limit a, b` is not read here: write `limit b offset a`")
	}
	at := p.peek().at
	n, err := p.count("a number of rows")
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, p.failAt(at, "`limit 0` cannot be represented: zero in the question means the default limit, not zero rows")
	}
	return n, nil
}

// count reads a whole number. Negative and fractional counts are refused rather than clamped: a
// statement that asked for -1 rows asked for something, and it was not "all of them".
func (p *parser) count(what string) (int, error) {
	t := p.peek()
	if t.kind != kindNumber {
		return 0, p.fail("expected %s, found %s", what, p.found())
	}
	p.at++
	n, err := strconv.Atoi(t.text)
	if err != nil || n < 0 {
		return 0, p.failAt(t.at, "%s is not a whole number of rows", t.text)
	}
	return n, nil
}
