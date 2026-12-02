package sqlparse

import (
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// HasDataDefinitionToken ignores @ in comments, string literals and quoted identifiers.
func HasDataDefinitionToken(text string) bool {
	l := &lexer{src: text}
	for {
		token, err := l.next()
		if err != nil || token.kind == kindEOF {
			return false
		}
		if token.kind == kindPunct && token.text == "@" {
			return true
		}
	}
}

// ParseDatasetExpression reads a single expression relative to one dataset declaration.
func ParseDatasetExpression(text string, dataset *domain.Dataset) (domain.Expr, error) {
	l := &lexer{src: text}
	tokens, err := l.all()
	if err != nil {
		return domain.Expr{}, err
	}
	p := &parser{src: text, tokens: tokens}
	e, err := p.expr()
	if err != nil {
		return domain.Expr{}, err
	}
	if p.peek().kind != kindEOF {
		return domain.Expr{}, p.fail("expected the end of the expression, found %s", p.found())
	}
	// The definition has no SQL relation names. Dotted paths can only refer to declared fields.
	c := &converter{definitionDataset: dataset}
	return c.expr(e)
}

func (c *converter) expandDataDefinition(e Expr) (domain.Expr, error) {
	refusal := func(message string) (domain.Expr, error) {
		return domain.Expr{}, &Error{Position: e.At, Clause: e.Clause, Message: message}
	}
	if c.dataDefinition == nil {
		return refusal("data definitions are only available in workspace dataset queries")
	}
	c.definitionUses++
	if c.definitionUses > 128 {
		return refusal("a query may reference data definitions at most 128 times")
	}
	if e.From == "" && len(c.scope) != 1 {
		return refusal("qualify the data definition with a dataset alias, for example `o.@" + e.Name + "`")
	}
	for _, source := range c.scope {
		if e.From != "" && e.From != source.Name() {
			continue
		}
		if source.Query != nil {
			return refusal("use a data definition where its published dataset is read; project the result to use it outside a CTE or subquery")
		}
		item := c.declared[source.Dataset]
		if item == nil {
			break
		}
		body, found, err := c.dataDefinition(item, e.Name, e.Version, e.End)
		if err != nil {
			return domain.Expr{}, err
		}
		if !found {
			return refusal(fmt.Sprintf("no data definition @%s on dataset %q", e.Name, source.Dataset))
		}
		if len(c.scope) > 1 {
			if field := nativeDefinitionField(body, item); field != "" {
				return refusal(fmt.Sprintf("data definition @%s uses calculated column %q whose native expression cannot be bound to a JOIN alias; evaluate it in a CTE", e.Name, field))
			}
		}
		return BindDatasetExpression(body, source.As), nil
	}
	return refusal(fmt.Sprintf("%q is not a dataset alias in this query", e.From))
}

func ValidDataDefinitionName(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for i, c := range []byte(name) {
		if c != '_' && (c < 'a' || c > 'z') && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func nativeDefinitionField(e domain.Expr, dataset *domain.Dataset) string {
	if e.Kind == domain.ExprColumn {
		for _, column := range dataset.Columns {
			if e.Name == column.Name && column.Expression != "" {
				return e.Name
			}
		}
	}
	for _, child := range e.Args {
		if found := nativeDefinitionField(child, dataset); found != "" {
			return found
		}
	}
	if e.Filter != nil {
		if found := nativeDefinitionField(*e.Filter, dataset); found != "" {
			return found
		}
	}
	if e.Window != nil {
		for _, key := range e.Window.Partition {
			if found := nativeDefinitionField(key, dataset); found != "" {
				return found
			}
		}
		for _, key := range e.Window.Order {
			if found := nativeDefinitionField(key.Expr, dataset); found != "" {
				return found
			}
		}
	}
	for _, arm := range e.Whens {
		if found := nativeDefinitionField(arm.Cond, dataset); found != "" {
			return found
		}
		if found := nativeDefinitionField(arm.Then, dataset); found != "" {
			return found
		}
	}
	if e.Else != nil {
		return nativeDefinitionField(*e.Else, dataset)
	}
	return ""
}

// BindDatasetExpression copies a definition and qualifies every column against its invocation.
func BindDatasetExpression(e domain.Expr, alias string) domain.Expr {
	if e.Kind == domain.ExprColumn {
		e.From = alias
	}
	if len(e.Args) != 0 {
		children := make([]domain.Expr, len(e.Args))
		for i, child := range e.Args {
			children[i] = BindDatasetExpression(child, alias)
		}
		e.Args = children
	}
	if e.Filter != nil {
		condition := BindDatasetExpression(*e.Filter, alias)
		e.Filter = &condition
	}
	if e.Window != nil {
		bound := &domain.Window{Frame: e.Window.Frame}
		for _, key := range e.Window.Partition {
			bound.Partition = append(bound.Partition, BindDatasetExpression(key, alias))
		}
		for _, key := range e.Window.Order {
			key.Expr = BindDatasetExpression(key.Expr, alias)
			bound.Order = append(bound.Order, key)
		}
		e.Window = bound
	}
	if len(e.Whens) != 0 {
		whens := make([]domain.When, len(e.Whens))
		for i, arm := range e.Whens {
			whens[i] = domain.When{
				Cond: BindDatasetExpression(arm.Cond, alias),
				Then: BindDatasetExpression(arm.Then, alias),
			}
		}
		e.Whens = whens
	}
	if e.Else != nil {
		other := BindDatasetExpression(*e.Else, alias)
		e.Else = &other
	}
	return e
}
