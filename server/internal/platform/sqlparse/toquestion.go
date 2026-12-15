package sqlparse

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
)

// ToQuestion is the statement turned into the question the platform runs.
//
// This is the step that makes the tree the only thing that executes: after it, nothing downstream
// knows a statement was ever written. What it can express is what a question can — so the places
// where SQL is wider than this tree are refused here, by name, rather than flattened into something
// that looks the same and means less.
func ToQuestion(q *Query, declared map[string]*domain.Dataset) (*domain.Question, error) {
	return ToQuestionWithDataDefinitions(q, declared, nil)
}

type DataDefinitionLookup func(dataset *domain.Dataset, name string) (domain.Expr, bool, error)

func ToQuestionWithDataDefinitions(q *Query, declared map[string]*domain.Dataset, lookup DataDefinitionLookup) (*domain.Question, error) {
	return ToQuestionWithDefinitionChecks(q, declared, lookup, nil)
}

// DefinitionUse records where a named definition was expanded. The same body can
// belong to different metrics and the same dataset can have multiple aliases.
type DefinitionUse struct {
	Dataset     *domain.Dataset
	Name, Alias string
	At          Position
}
type DefinitionCheck func(*Query, []DefinitionUse) error

func ToQuestionWithDefinitionChecks(q *Query, declared map[string]*domain.Dataset, lookup DataDefinitionLookup, check DefinitionCheck) (*domain.Question, error) {
	c := &converter{declared: declared, dataDefinition: lookup, check: check, cteRefs: map[*Query]string{}, usedNames: map[string]bool{}}
	for _, dataset := range declared {
		if dataset != nil {
			c.usedNames[strings.ToLower(dataset.Table)] = true
		}
	}
	out, err := c.question(q)
	if err == nil {
		out.With = c.named
	}
	return out, err
}

// Keep source disambiguation local; type and permission checks belong to the compiler.
type converter struct {
	declared          map[string]*domain.Dataset
	scope             []Relation
	dataDefinition    DataDefinitionLookup
	definitionUses    int
	check             DefinitionCheck
	uses              []DefinitionUse
	definitionDataset *domain.Dataset
	cteRefs           map[*Query]string
	usedNames         map[string]bool
	named             []domain.NamedQuestion
}

func (c *converter) question(q *Query) (*domain.Question, error) {
	expanded, err := Expand(q, c.declared)
	if err != nil {
		return nil, err
	}
	saved, parentUses := c.scope, c.uses
	c.scope, c.uses = expanded.From, nil
	defer func() { c.scope, c.uses = saved, parentUses }()
	out := &domain.Question{Distinct: expanded.Distinct, Limit: expanded.Limit, LimitZero: expanded.LimitZero, Offset: expanded.Offset}
	if len(expanded.UnionAll) > 0 {
		for _, branch := range expanded.UnionAll {
			converted, err := c.question(branch)
			if err != nil {
				return nil, err
			}
			out.UnionAll = append(out.UnionAll, converted)
		}
		return c.complete(out, expanded, out.UnionAll[0].Select)
	}

	// A relation is the question's own source, and every other one is a join. The chain is what the
	// question can hold; a join written as a tree is refused before it gets here.
	if len(expanded.From) == 0 {
		return nil, &Error{Clause: "from", Message: "a statement reads rows from somewhere"}
	}
	base, err := c.source(expanded.From[0])
	if err != nil {
		return nil, err
	}
	out.From = base
	for i, one := range expanded.From[1:] {
		var source domain.Source
		if one.Unnest == nil {
			source, err = c.source(one)
		} else {
			c.scope = expanded.From[:i+1]
			var array domain.Expr
			array, err = c.expr(*one.Unnest)
			c.scope = expanded.From
			source = domain.Source{Unnest: &array, Element: one.Element}
		}
		if err != nil {
			return nil, err
		}
		kind := one.Join
		if kind == "" {
			kind = domain.JoinInner
		}
		var on domain.Expr
		if kind != domain.JoinCross {
			// The current join cannot refer to a source introduced by a later JOIN.
			sources := c.scope
			c.scope = sources[:len(out.Joins)+2]
			on, err = c.expr(one.On)
			c.scope = sources
			if err != nil {
				return nil, err
			}
		} else if !emptyExpr(one.On) {
			return nil, &Error{Clause: "from", Message: "a cross join has no ON expression"}
		}
		out.Joins = append(out.Joins, domain.Join{Source: source, As: one.As, Kind: kind, On: on})
	}

	// The select list, each entry under the name everything else refers to it by. What was written is
	// kept beside what it became, because a group key is a position in this list and has to be found
	// in the list as it was written.
	taken := make(map[string]bool, len(expanded.Select))
	written := make([]domain.Expr, 0, len(expanded.Select))
	for at, one := range expanded.Select {
		expr, err := c.expr(one.Expr)
		if err != nil {
			return nil, err
		}
		key := one.As
		if key == "" && one.Expr.Kind == exprDataDefinition {
			key = one.Expr.Name
		}
		if key == "" {
			key = expr.OutputName()
		}
		if key == "" {
			return nil, &Error{Clause: "select", Position: one.At,
				Message: fmt.Sprintf("the %s entry needs a name: write `as`", ordinal(at+1))}
		}
		if taken[key] {
			return nil, &Error{Clause: "select", Position: one.At,
				Message: fmt.Sprintf("two entries are carried under `%s`: a group, an order and a drawing "+
					"all point at a name, so a name points at one entry", key)}
		}
		taken[key] = true
		out.Select = append(out.Select, domain.Select{Expr: expr, Key: key})
		written = append(written, groupExpr(expr, c.scope))
	}

	for _, one := range expanded.Group {
		expr, err := c.expr(one)
		if err != nil {
			return nil, err
		}
		// A whole number is a position: in SQL `group by 1` means the first entry of the answer, not
		// the constant 1, and that is the form this tree already speaks in — which is also why the
		// number has to be read before it is compared as an expression.
		if n, ok := positionLiteral(one); ok {
			if n < 1 || n > len(written) {
				return nil, &Error{Clause: "group", Message: fmt.Sprintf(
					"`group by %d` is not a position in this answer: it carries %d entries", n, len(written))}
			}
			out.Group = append(out.Group, n)
			continue
		}
		at := positionOf(written, groupExpr(expr, c.scope))
		if at < 0 && expr.Kind == domain.ExprColumn && expr.From == "" && !c.declaredRoot(expr.Name) {
			for i, selection := range out.Select {
				if selection.Key == expr.Name {
					at = i + 1
					break
				}
			}
		}
		if at > 0 {
			out.Group = append(out.Group, at)
		} else {
			out.GroupKeys = append(out.GroupKeys, expr)
		}
	}

	for _, set := range expanded.GroupSets {
		keys := make([]domain.Expr, 0, len(set))
		for _, raw := range set {
			key, err := c.expr(raw)
			if err != nil {
				return nil, err
			}
			if n, ok := positionLiteral(raw); ok {
				if n < 1 || n > len(out.Select) {
					return nil, &Error{Clause: "group", Message: "a grouping position must name an output column"}
				}
				key = out.Select[n-1].Expr
			} else if key.Kind == domain.ExprColumn && key.From == "" && !c.declaredRoot(key.Name) {
				for _, one := range out.Select {
					if one.Key == key.Name {
						key = one.Expr
						break
					}
				}
			}
			keys = append(keys, key)
		}
		out.GroupSets = append(out.GroupSets, keys)
	}
	if out.Where, err = c.exprs(expanded.Where); err != nil {
		return nil, err
	}
	if out.Having, err = c.exprs(expanded.Having); err != nil {
		return nil, err
	}
	return c.complete(out, expanded, out.Select)
}

func (c *converter) complete(out *domain.Question, query *Query, selections []domain.Select) (*domain.Question, error) {
	if err := c.order(out, query.Order, selections); err != nil {
		return nil, err
	}
	if c.check != nil && len(c.uses) != 0 {
		if err := c.check(query, c.uses); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (c *converter) order(out *domain.Question, order []Sort, selections []domain.Select) error {
	for _, one := range order {
		ordered := one.Expr
		// Resolve order positions and aliases to selection keys, not constants.
		// Preserve priority, direction, duplicates and qualified sources.
		if n, ok := positionLiteral(ordered); ok {
			if _, err := c.expr(ordered); err != nil {
				return err
			}
			if n < 1 || n > len(selections) {
				return &Error{Clause: "order", Message: fmt.Sprintf(
					"`order by %d` is not a position in this answer: it carries %d entries", n, len(selections))}
			}
			ordered = Expr{Kind: domain.ExprColumn, Name: selections[n-1].Key}
		}
		expr, err := c.expr(ordered)
		if err != nil {
			return err
		}
		out.Order = append(out.Order, domain.Sort{Expr: expr, Desc: one.Desc, Nulls: one.Nulls})
	}
	return nil
}

// source preserves relations; only explicit derived tables become nested questions.
// Bare JOINs must not project or deduplicate, which would lose columns or change multiplicity.
func (c *converter) source(one Relation) (domain.Source, error) {
	if one.Query != nil {
		if ref, ok := c.cteRefs[one.Query]; ok && one.CTE != "" {
			return domain.Source{CTE: ref, As: one.As}, nil
		}
		inner, err := c.question(one.Query)
		if err != nil {
			return domain.Source{}, err
		}
		if one.CTE != "" {
			ref := one.CTE
			for suffix := 2; c.usedNames[strings.ToLower(ref)]; suffix++ {
				ref = fmt.Sprintf("%s_%d", one.CTE, suffix)
			}
			c.usedNames[strings.ToLower(ref)] = true
			c.cteRefs[one.Query] = ref
			c.named = append(c.named, domain.NamedQuestion{Name: ref, Query: inner})
			return domain.Source{CTE: ref, As: one.As}, nil
		}
		return domain.Source{Query: inner, As: one.As}, nil
	}
	if one.Dataset == "" {
		return domain.Source{}, &Error{Clause: "from", Message: "a relation names no dataset"}
	}
	return domain.Source{Dataset: one.Dataset, As: one.As}, nil
}

// expr converts supported expressions; IR fields do not enable expression subqueries.
func (c *converter) expr(e Expr) (domain.Expr, error) {
	if e.Kind == exprDataDefinition {
		return c.expandDataDefinition(e)
	}
	if e.Kind == domain.ExprExists || e.Query != nil {
		return domain.Expr{}, &Error{Message: "expression subqueries (`exists` / `in (select …)`) are not read here"}
	}
	out := domain.Expr{
		Kind: e.Kind, Name: e.Name, Field: e.Field, From: e.From, Grain: e.Grain, Zone: e.Zone,
		Type: e.Type, Value: e.Value, Fn: e.Fn, Op: e.Op, Distinct: e.Distinct,
	}
	args, err := c.exprs(e.Args)
	if err != nil {
		return domain.Expr{}, err
	}
	out.Args = args
	if e.Filter != nil {
		predicate, err := c.expr(*e.Filter)
		if err != nil {
			return domain.Expr{}, err
		}
		out.Filter = &predicate
	}
	if e.Window != nil {
		partition, err := c.exprs(e.Window.Partition)
		if err != nil {
			return domain.Expr{}, err
		}
		out.Window = &domain.Window{Partition: partition, Frame: e.Window.Frame}
		for _, order := range e.Window.Order {
			value, err := c.expr(order.Expr)
			if err != nil {
				return domain.Expr{}, err
			}
			out.Window.Order = append(out.Window.Order, domain.Sort{Expr: value, Desc: order.Desc, Nulls: order.Nulls})
		}
	}
	for _, one := range e.Whens {
		cond, err := c.expr(one.Cond)
		if err != nil {
			return domain.Expr{}, err
		}
		then, err := c.expr(one.Then)
		if err != nil {
			return domain.Expr{}, err
		}
		out.Whens = append(out.Whens, domain.When{Cond: cond, Then: then})
	}
	if e.Else != nil {
		other, err := c.expr(*e.Else)
		if err != nil {
			return domain.Expr{}, err
		}
		out.Else = &other
	}
	if err := validateExpr(e); err != nil {
		return domain.Expr{}, err
	}
	if e.Kind == domain.ExprColumn && e.From != "" && !c.sourceNamed(e.From) {
		return domain.Expr{}, &Error{Message: "`" + e.From + "` is not a source of this statement"}
	}
	if e.Kind == domain.ExprField {
		base := out.Args[0]
		if base.Kind == domain.ExprColumn && base.From == "" && base.Grain == "" && base.Zone == "" {
			if c.sourceNamed(base.Name) {
				return domain.Expr{Kind: domain.ExprColumn, Name: e.Field, From: base.Name}, nil
			}
			if !c.declaredRoot(base.Name) {
				return domain.Expr{}, &Error{Message: "`" + base.Name + "` is not a source or declared root column of this statement"}
			}
		}
	}
	// Resolve sources before folding date_trunc so nested access remains a call.
	if out.Kind == domain.ExprCall && out.Fn == "date_trunc" && len(out.Args) == 2 &&
		out.Args[0].Kind == domain.ExprLiteral && out.Args[0].Type == datasource.TypeText &&
		domain.IsGrain(out.Args[0].Value) && out.Args[1].Kind == domain.ExprColumn {
		column := out.Args[1]
		if column.Grain != "" {
			return domain.Expr{}, &Error{Message: "`" + column.Name + "` is already read by the " + column.Grain}
		}
		column.Grain = out.Args[0].Value
		return column, nil
	}
	return out, nil
}

func (c *converter) sourceNamed(name string) bool {
	for _, one := range c.scope {
		if one.Name() == name && name != "" {
			return true
		}
	}
	return false
}

// Missing declarations must not turn unknown names into valid sources.
func (c *converter) declaredRoot(name string) bool {
	if c.definitionDataset != nil {
		return datasetDeclaresName(c.definitionDataset, name)
	}
	for _, one := range c.scope {
		if one.Unnest != nil {
			continue // The element is addressed through its expansion alias.
		}
		if one.Query != nil {
			expanded, err := Expand(one.Query, c.declared)
			if err != nil {
				continue
			}
			names, err := projectedNames(expanded, Projection{})
			if err == nil {
				for _, key := range names {
					if key == name {
						return true
					}
				}
			}
			continue
		}
		item := c.declared[one.Dataset]
		if item == nil {
			return true
		}
		if datasetDeclaresName(item, name) {
			return true
		}
	}
	return false
}

func datasetDeclaresName(dataset *domain.Dataset, name string) bool {
	for _, column := range dataset.Columns {
		if column.Name == name {
			return true
		}
	}
	for _, measure := range dataset.Measures {
		if measure.Name == name {
			return true
		}
	}
	return false
}

func emptyExpr(e Expr) bool {
	return e.Kind == "" && e.Name == "" && e.Field == "" && e.From == "" && e.Grain == "" &&
		e.Zone == "" && e.Type == "" && e.Value == "" && e.Fn == "" && e.Op == "" &&
		len(e.Args) == 0 && !e.Distinct && e.Filter == nil && e.Window == nil && len(e.Whens) == 0 && e.Else == nil && e.Query == nil &&
		e.At == (Position{}) && e.Clause == ""
}

// Reject extra fields and wrong arity so handcrafted nodes are not silently truncated.
func validateExpr(e Expr) error {
	unused := e
	unused.Kind = ""
	if e.Kind == domain.ExprBinary && e.Op == domain.OpOr || e.Kind == domain.ExprUnary && e.Op == domain.OpNot {
		unused.At = Position{}
	}
	valid := true
	switch e.Kind {
	case domain.ExprColumn:
		valid = e.Name != "" && (e.Grain == "" || domain.IsGrain(e.Grain))
		unused.Name, unused.From, unused.Grain, unused.Zone = "", "", "", ""
	case domain.ExprField:
		valid = e.Field != "" && len(e.Args) == 1
		unused.Field, unused.Args = "", nil
	case domain.ExprIndex:
		valid = len(e.Args) == 2
		unused.Args = nil
	case domain.ExprLiteral:
		switch e.Type {
		case "text", "number", "boolean", "date", "time", "datetime":
		case domain.TypeNull:
			valid = e.Value == ""
		default:
			valid = false
		}
		unused.Type, unused.Value = "", ""
	case domain.ExprCall:
		spec, _ := querylang.Function(e.Fn)
		valid = e.Fn != "" && (!e.Distinct || spec.Distinct && len(e.Args) > 0)
		unused.Fn, unused.Args = "", nil
		unused.Distinct = false
		unused.Filter, unused.Window = nil, nil
	case domain.ExprBinary:
		valid = len(e.Args) == 2
		switch e.Op {
		case domain.OpAdd, domain.OpSub, domain.OpMul, domain.OpDiv, domain.OpMod,
			domain.OpEq, domain.OpNe, domain.OpGt, domain.OpGte, domain.OpLt, domain.OpLte,
			domain.OpDistinct, domain.OpNotDistinct,
			domain.OpAnd, domain.OpOr, domain.OpIn, domain.OpNotIn, domain.OpLike, domain.OpNotLike:
		default:
			valid = false
		}
		unused.Op, unused.Args = "", nil
	case domain.ExprUnary:
		valid = len(e.Args) == 1 && (e.Op == domain.OpNot || e.Op == domain.OpIsNull || e.Op == domain.OpIsNotNull)
		unused.Op, unused.Args = "", nil
	case domain.ExprCase:
		valid = len(e.Whens) > 0
		unused.Whens, unused.Else = nil, nil
	case domain.ExprList:
		valid = len(e.Args) > 0
		unused.Args = nil
	default:
		valid = false
	}
	if !valid || !emptyExpr(unused) {
		return &Error{Message: "malformed or unsupported `" + e.Kind + "` expression"}
	}
	return nil
}

func (c *converter) exprs(list []Expr) ([]domain.Expr, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]domain.Expr, 0, len(list))
	for _, one := range list {
		expr, err := c.expr(one)
		if err != nil {
			return nil, err
		}
		out = append(out, expr)
	}
	return out, nil
}

// positionLiteral reads integer selection positions in GROUP BY and ORDER BY.
func positionLiteral(e Expr) (int, bool) {
	if e.Kind != domain.ExprLiteral || e.Type != datasource.TypeNumber {
		return 0, false
	}
	n, err := strconv.Atoi(e.Value)
	if err != nil {
		return 0, false
	}
	return n, true
}

// Normalize only verified sources on a copy so matching cannot alter the execution tree.
func groupExpr(e domain.Expr, scope []Relation) domain.Expr {
	if len(scope) == 1 && e.Kind == domain.ExprColumn && e.From == scope[0].Name() {
		e.From = ""
	}
	args := make([]domain.Expr, len(e.Args))
	for at, one := range e.Args {
		args[at] = groupExpr(one, scope)
	}
	e.Args = args
	whens := make([]domain.When, len(e.Whens))
	for at, one := range e.Whens {
		whens[at] = domain.When{Cond: groupExpr(one.Cond, scope), Then: groupExpr(one.Then, scope)}
	}
	e.Whens = whens
	if e.Else != nil {
		other := groupExpr(*e.Else, scope)
		e.Else = &other
	}
	return e
}

func positionOf(written []domain.Expr, wanted domain.Expr) int {
	for at, one := range written {
		if sameExpr(one, wanted) {
			return at + 1
		}
	}
	return -1
}

func sameExpr(a, b domain.Expr) bool {
	if a.Kind != b.Kind || a.Name != b.Name || a.Field != b.Field || a.From != b.From ||
		a.Op != b.Op || a.Fn != b.Fn || a.Type != b.Type || a.Value != b.Value || a.Distinct != b.Distinct ||
		a.Grain != b.Grain || a.Zone != b.Zone || a.Query != nil || b.Query != nil ||
		a.Window != nil || b.Window != nil || (a.Filter == nil) != (b.Filter == nil) {
		return false
	}
	if a.Filter != nil && !sameExpr(*a.Filter, *b.Filter) {
		return false
	}
	if len(a.Args) != len(b.Args) || len(a.Whens) != len(b.Whens) {
		return false
	}
	for at := range a.Args {
		if !sameExpr(a.Args[at], b.Args[at]) {
			return false
		}
	}
	for at := range a.Whens {
		if !sameExpr(a.Whens[at].Cond, b.Whens[at].Cond) || !sameExpr(a.Whens[at].Then, b.Whens[at].Then) {
			return false
		}
	}
	switch {
	case a.Else == nil && b.Else == nil:
		return true
	case a.Else == nil || b.Else == nil:
		return false
	}
	return sameExpr(*a.Else, *b.Else)
}

// ordinal writes a position the way a person counts them.
func ordinal(n int) string {
	switch n {
	case 1:
		return "first"
	case 2:
		return "second"
	case 3:
		return "third"
	}
	return fmt.Sprintf("%dth", n)
}
