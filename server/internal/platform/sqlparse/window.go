package sqlparse

import "github.com/facetivo/facetivo/server/internal/domain"

func (p *parser) callSuffix(call Expr) (Expr, error) {
	if p.eatWord("filter") {
		if err := p.want("(", "after FILTER"); err != nil {
			return Expr{}, err
		}
		if err := p.wantWord("where", "inside FILTER"); err != nil {
			return Expr{}, err
		}
		predicate, err := p.expr()
		if err != nil {
			return Expr{}, err
		}
		if err := p.want(")", "after the aggregate filter"); err != nil {
			return Expr{}, err
		}
		call.Filter = &predicate
	}
	if !p.eatWord("over") {
		return call, nil
	}
	if err := p.want("(", "after OVER"); err != nil {
		return Expr{}, err
	}
	var window windowSpec
	if p.eatWord("partition") {
		if err := p.wantWord("by", "after PARTITION"); err != nil {
			return Expr{}, err
		}
		for {
			key, err := p.expr()
			if err != nil {
				return Expr{}, err
			}
			window.Partition = append(window.Partition, key)
			if !p.eat(",") {
				break
			}
		}
	}
	if p.eatWord("order") {
		if err := p.wantWord("by", "after ORDER"); err != nil {
			return Expr{}, err
		}
		for {
			entry, err := p.sortKey()
			if err != nil {
				return Expr{}, err
			}
			window.Order = append(window.Order, entry)
			if !p.eat(",") {
				break
			}
		}
	}
	if p.eatWord("rows") {
		frame, err := p.rowsFrame()
		if err != nil {
			return Expr{}, err
		}
		window.Frame = frame
	}
	if err := p.want(")", "after the window specification"); err != nil {
		return Expr{}, err
	}
	call.Window = &window
	return call, nil
}

func (p *parser) rowsFrame() (*domain.WindowFrame, error) {
	between := p.eatWord("between")
	start, err := p.windowBoundary()
	if err != nil {
		return nil, err
	}
	end := domain.WindowBoundary{Kind: domain.WindowCurrentRow}
	if between {
		if err := p.wantWord("and", "between the frame boundaries"); err != nil {
			return nil, err
		}
		end, err = p.windowBoundary()
		if err != nil {
			return nil, err
		}
	}
	return &domain.WindowFrame{Start: start, End: end}, nil
}

func (p *parser) windowBoundary() (domain.WindowBoundary, error) {
	bound := domain.WindowBoundary{}
	if p.eatWord("current") {
		bound.Kind = domain.WindowCurrentRow
		return bound, p.wantWord("row", "after CURRENT")
	}
	unbounded := p.eatWord("unbounded")
	if !unbounded {
		count, err := p.count("a nonnegative row offset")
		if err != nil {
			return bound, err
		}
		bound.Rows = count
	}
	switch {
	case p.eatWord("preceding"):
		bound.Kind = domain.WindowPreceding
		if unbounded {
			bound.Kind = domain.WindowUnboundedPreceding
		}
	case p.eatWord("following"):
		bound.Kind = domain.WindowFollowing
		if unbounded {
			bound.Kind = domain.WindowUnboundedFollowing
		}
	default:
		return bound, p.fail("expected PRECEDING or FOLLOWING in the window frame")
	}
	return bound, nil
}
