package sqlparse

func (p *parser) groupBy(q *Query) error {
	switch {
	case p.eatWord("rollup"):
		keys, err := p.groupMembers()
		if err != nil {
			return err
		}
		if len(keys) == 0 {
			return p.fail("ROLLUP requires at least one key")
		}
		for count := len(keys); count >= 0; count-- {
			q.GroupSets = append(q.GroupSets, keys[:count])
		}
		return nil
	case p.eatWord("grouping"):
		if err := p.wantWord("sets", "after GROUPING"); err != nil {
			return err
		}
		if err := p.want("(", "after GROUPING SETS"); err != nil {
			return err
		}
		for {
			keys, err := p.groupMembers()
			if err != nil {
				return err
			}
			q.GroupSets = append(q.GroupSets, keys)
			if !p.eat(",") {
				return p.want(")", "after the grouping sets")
			}
		}
	case p.isWord("cube"), p.isWord("all"):
		return p.fail("GROUP BY %s is not supported; supply expressions or GROUPING SETS", p.peek().text)
	default:
		for {
			one, err := p.expr()
			if err != nil {
				return err
			}
			q.Group = append(q.Group, one)
			if !p.eat(",") {
				return nil
			}
		}
	}
}

func (p *parser) groupMembers() ([]Expr, error) {
	if err := p.want("(", "before grouping keys"); err != nil {
		return nil, err
	}
	keys := []Expr{}
	if p.eat(")") {
		return keys, nil
	}
	for {
		value, err := p.expr()
		if err != nil {
			return nil, err
		}
		keys = append(keys, value)
		if !p.eat(",") {
			return keys, p.want(")", "after grouping keys")
		}
	}
}
