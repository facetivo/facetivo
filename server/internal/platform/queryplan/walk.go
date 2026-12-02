package queryplan

func (p Plan[E]) Walk(visit func(E)) {
	if p.From.Query != nil {
		p.From.Query.Walk(visit)
	}
	for _, child := range p.With {
		child.Body.Walk(visit)
	}
	for _, child := range p.UnionAll {
		child.Walk(visit)
	}
	for _, join := range p.Joins {
		if join.Right != nil {
			join.Right.Walk(visit)
		}
		if join.Base != nil && join.Base.Query != nil {
			join.Base.Query.Walk(visit)
		}
		visit(join.On)
		visit(join.Unnest)
	}
	for _, selection := range p.Select {
		visit(selection.Expression)
	}
	for _, order := range p.Order {
		visit(order.Expression)
	}
	for _, clauses := range [][]E{p.Where, p.GroupKeys, p.Having} {
		for _, clause := range clauses {
			visit(clause)
		}
	}
	for _, set := range p.GroupSets {
		for _, key := range set {
			visit(key)
		}
	}
}

func (e *Expr) Walk(visit func(*Expr)) {
	if e == nil {
		return
	}
	for _, arg := range e.Args {
		arg.Walk(visit)
	}
	e.Filter.Walk(visit)
	if e.Window != nil {
		for _, key := range e.Window.Partition {
			key.Walk(visit)
		}
		for _, key := range e.Window.Order {
			key.Expression.Walk(visit)
		}
	}
	visit(e)
}
