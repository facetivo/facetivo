package dialect

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

// Lower translates checked expressions. It does not resolve datasets or decide field permissions.
func Lower(plan queryplan.Bound, written Dialect) (Asked, map[string]string) {
	l := lowerer{dialect: written, fields: map[string]string{}}
	out := l.plan(plan)
	return out, l.fields
}

func LowerExpression(expr *queryplan.Expr, written Dialect) (string, map[string]string) {
	l := lowerer{dialect: written, fields: map[string]string{}}
	out := l.expression(expr)
	return out, l.fields
}

type lowerer struct {
	dialect Dialect
	fields  map[string]string
}

func (l *lowerer) plan(in queryplan.Bound) Asked {
	out := Asked{Distinct: in.Distinct, From: l.base(in.From), FromAlias: in.FromAlias, Group: in.Group,
		Limit: in.Limit, LimitZero: in.LimitZero, Offset: in.Offset,
		Where: l.expressions(in.Where), GroupKeys: l.expressions(in.GroupKeys), Having: l.expressions(in.Having)}
	for _, one := range in.GroupSets {
		out.GroupSets = append(out.GroupSets, l.expressions(one))
	}
	if len(out.GroupSets) != 0 {
		if _, ok := l.dialect.GroupingSQL(out.GroupSets); !ok {
			l.fields["groupSets"] = "this database does not support these grouping sets"
		}
	}
	for _, one := range in.Select {
		out.Select = append(out.Select, Selection{Expression: l.expression(one.Expression), Alias: one.Alias, Returns: one.Returns})
	}
	for _, one := range in.Order {
		out.Order = append(out.Order, l.sort(one))
	}
	for _, one := range in.Joins {
		join := Join{Kind: one.Kind, Alias: one.Alias, Right: l.nested(one.Right),
			On: l.expression(one.On), Unnest: l.expression(one.Unnest)}
		if one.Base != nil {
			base := l.base(*one.Base)
			join.Base = &base
		}
		out.Joins = append(out.Joins, join)
	}
	for _, one := range in.With {
		out.With = append(out.With, With{Name: one.Name, Body: l.plan(one.Body)})
	}
	for _, one := range in.UnionAll {
		out.UnionAll = append(out.UnionAll, l.plan(one))
	}
	return out
}

func (l *lowerer) nested(in *queryplan.Bound) *Asked {
	if in == nil {
		return nil
	}
	out := l.plan(*in)
	return &out
}

func (l *lowerer) base(in queryplan.Base[*queryplan.Expr]) Base {
	return Base{Catalog: in.Catalog, Schema: in.Schema, Table: in.Table,
		SQL: in.SQL, Local: in.Local, Query: l.nested(in.Query)}
}

func (l *lowerer) sort(in queryplan.Sort[*queryplan.Expr]) Sort {
	return Sort{Expression: l.expression(in.Expression), Desc: in.Desc, Nulls: in.Nulls}
}

func (l *lowerer) expressions(in []*queryplan.Expr) []string {
	out := make([]string, len(in))
	for i, value := range in {
		out[i] = l.expression(value)
	}
	return out
}

func (l *lowerer) expression(node *queryplan.Expr) string {
	if node == nil {
		return ""
	}
	out, ok := l.write(node)
	if !ok {
		path, message := node.Failure.Path, node.Failure.Message
		if message == "" {
			message = fmt.Sprintf("this database cannot write %s", node.Op)
		}
		if path == "" {
			path = "sql"
		}
		l.fields[path] = message
	}
	return out
}

func (l *lowerer) write(node *queryplan.Expr) (string, bool) {
	d := l.dialect
	args := l.expressions(node.Args)
	switch node.Op {
	case queryplan.Column:
		if node.Qualifier == "" {
			return d.Quote(node.Name), true
		}
		return d.Quote(node.Qualifier) + "." + d.Quote(node.Name), true
	case queryplan.Native, queryplan.Word:
		return node.Value, true
	case queryplan.Literal, queryplan.TemporalLiteral:
		if node.Type == domain.TypeNull {
			return "NULL", true
		}
		if node.Op == queryplan.TemporalLiteral && node.Type == datasource.TypeInstant {
			return d.instantLiteral(node.Value)
		}
		sql, ok := d.Literal(node.Type, node.Value)
		if ok && node.Op == queryplan.TemporalLiteral {
			sql = d.TemporalLiteral(node.Type, sql)
		}
		return sql, ok
	case queryplan.Parentheses:
		return "(" + args[0] + ")", true
	case queryplan.Field:
		if d.Field != nil {
			return d.Field(args[0], node.Name)
		}
	case queryplan.Index:
		if d.Index != nil {
			return d.Index(args[0], args[1], node.Type)
		}
	case queryplan.TruncateTime:
		if d.Round != nil {
			return d.Round(args[0], node.Moment, node.Name)
		}
	case queryplan.ConvertZone:
		if d.Zone != nil {
			return d.Zone(args[0], node.Moment, node.Name)
		}
	case queryplan.Call:
		if node.Filter != nil {
			if len(args) == 0 {
				args = []string{"1"}
			}
			args[0] = "CASE WHEN " + l.expression(node.Filter) + " THEN " + args[0] + " ELSE NULL END"
		}
		if node.Distinct {
			return d.CountDistinctSQL(args...)
		}
		return d.Call(node.Name, args, node.Types)
	case queryplan.Cast:
		sql, _, ok := d.CastSQL(args[0], node.Name, node.Precision, node.Scale)
		return sql, ok
	case queryplan.SetNull:
		return d.SetNullSQL(args[0], node.Type), true
	case queryplan.Grouping:
		return "GROUPING(" + args[0] + ")", true
	case queryplan.Extremum:
		return d.ArgExtremum(args[0], args[1], node.Name == "arg_max")
	case queryplan.Compare:
		right := ""
		if len(args) > 1 {
			right = args[1]
		}
		return d.Compare(args[0], node.Name, right)
	case queryplan.Arithmetic:
		if node.Name == domain.OpDiv && d.Divide != nil {
			return d.Divide(args[0], args[1]), true
		}
		return args[0] + " " + operatorSQL[node.Name] + " " + args[1], true
	case queryplan.AndOr:
		return "(" + args[0] + " " + operatorSQL[node.Name] + " " + args[1] + ")", true
	case queryplan.Not:
		return "NOT (" + args[0] + ")", true
	case queryplan.List:
		return strings.Join(args, ", "), true
	case queryplan.Case:
		var out strings.Builder
		out.WriteString("CASE")
		for i := 0; i+1 < len(args); i += 2 {
			out.WriteString(" WHEN " + args[i] + " THEN " + args[i+1])
		}
		if len(args)%2 != 0 {
			out.WriteString(" ELSE " + args[len(args)-1])
		}
		return out.String() + " END", true
	case queryplan.Window:
		return l.window(node, args)
	case queryplan.ExpandArray, queryplan.ExpandedField:
		if d.Unnest != nil {
			source, field := d.Unnest(args[0], node.Value, node.Name)
			if node.Op == queryplan.ExpandedField {
				return field, true
			}
			return source, true
		}
	}
	return "", false
}

func (l *lowerer) window(node *queryplan.Expr, args []string) (string, bool) {
	spec := node.Window
	frame := renderFrame(spec.Frame)
	var call string
	if spec.NeedsDialectCall {
		call, frame = l.dialect.WindowCall(node.Name, args, frame)
	} else {
		call = args[0] // Aggregate window contains a bound aggregate call.
	}
	var clauses []string
	if len(spec.Partition) != 0 {
		clauses = append(clauses, "PARTITION BY "+strings.Join(l.expressions(spec.Partition), ", "))
	}
	if len(spec.Order) != 0 {
		parts := make([]string, len(spec.Order))
		for i, item := range spec.Order {
			parts[i] = l.dialect.SortSQL(l.sort(item))
		}
		clauses = append(clauses, "ORDER BY "+strings.Join(parts, ", "))
	}
	if frame != "" {
		clauses = append(clauses, frame)
	}
	return call + " OVER (" + strings.Join(clauses, " ") + ")", true
}

var operatorSQL = map[string]string{
	domain.OpAdd: "+", domain.OpSub: "-", domain.OpMul: "*", domain.OpDiv: "/", domain.OpMod: "%",
	domain.OpAnd: "AND", domain.OpOr: "OR",
}

func renderFrame(frame *domain.WindowFrame) string {
	if frame == nil {
		return ""
	}
	boundary := func(bound domain.WindowBoundary) string {
		switch bound.Kind {
		case domain.WindowPreceding:
			return strconv.Itoa(bound.Rows) + " PRECEDING"
		case domain.WindowFollowing:
			return strconv.Itoa(bound.Rows) + " FOLLOWING"
		default:
			return strings.ToUpper(strings.ReplaceAll(bound.Kind, "_", " "))
		}
	}
	return "ROWS BETWEEN " + boundary(frame.Start) + " AND " + boundary(frame.End)
}
