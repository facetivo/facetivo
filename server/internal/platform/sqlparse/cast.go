package sqlparse

import (
	"strconv"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func (p *parser) cast() (Expr, error) {
	p.at += 2
	value, err := p.expr()
	if err != nil {
		return Expr{}, err
	}
	if err := p.wantWord("as", "inside CAST"); err != nil {
		return Expr{}, err
	}
	target, err := p.name("a CAST target type")
	if err != nil {
		return Expr{}, err
	}
	kind := strings.ToLower(target.text)
	switch kind {
	case "int", "integer", "bigint":
		kind = "integer"
	case "text", "string", "varchar":
		kind = "text"
	case "timestamp", "datetime":
		kind = "datetime"
	case "numeric", "decimal":
		kind = "decimal"
	case "double", "float":
		kind = "number"
	case "boolean", "date", "time":
	default:
		return Expr{}, p.failAt(target.at, "%q is not a platform CAST target", target.text)
	}
	if target.quoted {
		return Expr{}, p.failAt(target.at, "use an unquoted platform CAST target")
	}
	call := Expr{Kind: domain.ExprCall, Fn: "cast_" + kind, Args: []Expr{value}}
	if kind == "decimal" {
		precision, scale := 38, 10
		if p.eat("(") {
			precision, err = p.count("a decimal precision")
			if err != nil {
				return Expr{}, err
			}
			scale = 0
			if p.eat(",") {
				scale, err = p.count("a decimal scale")
				if err != nil {
					return Expr{}, err
				}
			}
			if err := p.want(")", "after the decimal precision and scale"); err != nil {
				return Expr{}, err
			}
		}
		call.Args = append(call.Args,
			Expr{Kind: domain.ExprLiteral, Type: datasource.TypeNumber, Value: strconv.Itoa(precision)},
			Expr{Kind: domain.ExprLiteral, Type: datasource.TypeNumber, Value: strconv.Itoa(scale)})
	}
	return call, p.want(")", "after CAST")
}
