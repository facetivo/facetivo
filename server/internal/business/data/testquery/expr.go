package testquery

import "github.com/facetivo/facetivo/server/internal/domain"

func Column(name string) domain.Expr {
	return domain.Expr{Kind: domain.ExprColumn, Name: name}
}

func On(source, name string) domain.Expr {
	return domain.Expr{Kind: domain.ExprColumn, Name: name, From: source}
}

func Call(fn string, args ...domain.Expr) domain.Expr {
	return domain.Expr{Kind: domain.ExprCall, Fn: fn, Args: args}
}

func Select(expr domain.Expr, key string) []domain.Select {
	return []domain.Select{{Expr: expr, Key: key}}
}

func Binary(op string, left, right domain.Expr) domain.Expr {
	return domain.Expr{Kind: domain.ExprBinary, Op: op, Args: []domain.Expr{left, right}}
}
