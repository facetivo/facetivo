package sqlparse

// A `with` clause names a question once and reads it as often as the statement likes. Both halves
// are kept: the name, because the engine is asked for `from that_name` and may materialize the rows
// once, and the body, because every check on the way here reads the question rather than the name.
//
// Writing the body out at each place the name is read would answer the same rows and take away the
// engine's choice — which is the reason to name a step at all.
const (
	// A statement naming more questions than this is a program, not a query.
	withMaxCTEs = 12
)

// withClause reads `with a as (…), b as (… from a)` into the query, and leaves the names in scope
// for the `select` that follows. A later name sees the earlier ones, which is what makes a chain
// read the way it looks.
func (p *parser) withClause(q *Query) error {
	p.clause = "with"
	if p.eatWord("recursive") {
		return p.fail("a recursive `with` is not read here: it reads its own name, and nothing " +
			"here bounds how many times the engine would run it")
	}
	scope := make(map[string]*Query, len(p.ctes)+2)
	for name, body := range p.ctes {
		scope[name] = body
	}
	p.ctes = scope
	for named := 0; ; named++ {
		if named == withMaxCTEs {
			return p.fail("a `with` naming more than %d questions is not read here", withMaxCTEs)
		}
		name, err := p.name("a name for the question")
		if err != nil {
			return err
		}
		key := name.ident()
		if p.isPunct("(") {
			return p.fail("a column list on a `with` is not read here: name the columns with " +
				"`as` inside the question instead")
		}
		if err := p.wantWord("as", "after the name of a `with`"); err != nil {
			return err
		}
		if p.isWord("materialized") || (p.isWord("not") && p.isWordAt(1, "materialized")) {
			return p.fail("`materialized` is not read here: whether the engine keeps the rows of " +
				"a question is the engine's decision, and this layer does not make it")
		}
		if err := p.want("(", "the question a `with` names"); err != nil {
			return err
		}
		// From here the name is being defined: reading it would be the loop `recursive` is for, and
		// nothing here can say how many times that loop runs.
		p.defining[key] = true
		p.nested++
		body, err := p.query()
		p.nested--
		delete(p.defining, key)
		p.clause = "with"
		if err != nil {
			return err
		}
		if err := p.want(")", "the question a `with` names"); err != nil {
			return err
		}
		if _, taken := scope[key]; taken {
			return p.failAt(name.at, "`%s` is named twice in one `with`", key)
		}
		scope[key] = body
		q.With = append(q.With, CTE{Name: key, Query: body})
		if !p.eat(",") {
			break
		}
	}
	p.clause = "select"
	return nil
}

// sourceName is the relation a name stands for: the question the statement gave that name, or the
// dataset of that name. A name a `with` claimed is read as that question — which is what SQL says,
// and also what keeps the statement from silently reading a dataset that happens to share it.
func (p *parser) sourceName(t token) (Relation, bool, error) {
	key := t.ident()
	if p.defining[key] {
		return Relation{}, true, p.failAt(t.at, "`%s` cannot read itself: a `with` names a "+
			"question once, so its own body cannot stand on it", key)
	}
	body, named := p.ctes[key]
	if !named {
		return Relation{}, false, nil
	}
	// The body travels with the relation so every check downstream reads the question itself, and
	// the name travels beside it so what the engine hears is `from that_name`.
	return Relation{CTE: key, Query: body, As: key}, true, nil
}
