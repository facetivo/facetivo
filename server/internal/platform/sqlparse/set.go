package sqlparse

// unionAll reads the remaining branches before the ORDER and LIMIT of the whole result.
func (p *parser) unionAll(first *Query) (*Query, error) {
	if !p.isWord("union") {
		return first, nil
	}
	query := &Query{With: first.With, UnionAll: []*Query{first}}
	first.With = nil
	for p.eatWord("union") {
		p.clause = "set"
		if err := p.wantWord("all", "after UNION"); err != nil {
			return nil, err
		}
		branch := &Query{}
		if err := p.selectBody(branch); err != nil {
			return nil, err
		}
		query.UnionAll = append(query.UnionAll, branch)
	}
	return query, nil
}
