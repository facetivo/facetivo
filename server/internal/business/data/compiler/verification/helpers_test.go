package verification

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// statement is the statement a question becomes on Postgres, which is the reference dialect.
//
// Identifier quotes are stripped first: these cases are about the shape of a statement, and quoting
// is one uniform layer over all of it. What a quote has to be is pinned by TestIdentifiersAreQuoted,
// which is the test that would notice a missing pair; comparing every statement twice would only
// make the shapes harder to read.
func statement(t *testing.T, q domain.Question) string {
	t.Helper()
	statement, fields := resolve(t, datasource.PostgreSQL, q)
	if len(fields) > 0 {
		t.Fatalf("refused: %v", fields)
	}
	return testquery.Unquoted(statement)
}

// statementOn is the same on one named engine.
func statementOn(t *testing.T, engine datasource.Engine, q domain.Question) string {
	t.Helper()
	statement, fields := resolve(t, engine, q)
	if len(fields) > 0 {
		t.Fatalf("refused on %s: %v", engine, fields)
	}
	return testquery.Unquoted(statement)
}

// refusal is the reasons a question was not answered, and fails the case if it was answered.
func refusal(t *testing.T, q domain.Question) map[string]string {
	t.Helper()
	statement, fields := resolve(t, datasource.PostgreSQL, q)
	if len(fields) == 0 {
		t.Fatalf("answered, want a refusal: %s", statement)
	}
	return fields
}

// expects is the one-field refusal most cases below are written as: somewhere a question was refused
// for one reason, and the reason names where.
func expects(t *testing.T, q domain.Question, path, fragment string) {
	t.Helper()
	fields := refusal(t, q)
	if message, ok := fields[path]; ok {
		if !strings.Contains(message, fragment) {
			t.Errorf("%s: got %q, want it to mention %q", path, message, fragment)
		}
		return
	}
	t.Errorf("want a refusal at %q mentioning %q, got %v", path, fragment, fields)
}

// --- the shapes a question is built from ------------------------------------------------------

func column(name string) domain.Expr {
	return domain.Expr{Kind: domain.ExprColumn, Name: name}
}

// on is a column of a named source: the name a join makes load-bearing.
func on(source, name string) domain.Expr {
	return domain.Expr{Kind: domain.ExprColumn, Name: name, From: source}
}

// by is a column read at a grain.
func by(name, grain string) domain.Expr {
	return domain.Expr{Kind: domain.ExprColumn, Name: name, Grain: grain}
}

func measure(name string) domain.Expr { return column(name) }

func literal(kind, value string) domain.Expr {
	return domain.Expr{Kind: domain.ExprLiteral, Type: kind, Value: value}
}

func call(fn string, args ...domain.Expr) domain.Expr {
	return domain.Expr{Kind: domain.ExprCall, Fn: fn, Args: args}
}

func distinctCount(arg domain.Expr) domain.Expr {
	expr := call("count", arg)
	expr.Distinct = true
	return expr
}

func binary(op string, left, right domain.Expr) domain.Expr {
	return domain.Expr{Kind: domain.ExprBinary, Op: op, Args: []domain.Expr{left, right}}
}

func unary(op string, args ...domain.Expr) domain.Expr {
	return domain.Expr{Kind: domain.ExprUnary, Op: op, Args: args}
}

func list(values ...domain.Expr) domain.Expr {
	return domain.Expr{Kind: domain.ExprList, Args: values}
}

func exists(query domain.Question) domain.Expr {
	return domain.Expr{Kind: domain.ExprExists, Query: &query}
}

func whens(arms ...domain.When) domain.Expr {
	return domain.Expr{Kind: domain.ExprCase, Whens: arms}
}

// selectOne is the smallest answer: one expression under one key.
func selectOne(expr domain.Expr, key string) []domain.Select {
	return []domain.Select{{Expr: expr, Key: key}}
}

// over is a question with one source and one selection.
func over(dataset string, expr domain.Expr, key string) domain.Question {
	return domain.Question{Select: selectOne(expr, key), From: domain.Source{Dataset: dataset}}
}

// joined is a join onto `cohorts`, named `as` and matched on the key both sides hold. It carries the
// group keys a question is likely to reach for.
func joined(as string) domain.Join {
	return domain.Join{
		As: as,
		Source: domain.Source{Query: &domain.Question{
			Select: []domain.Select{
				{Expr: column("user_id"), Key: "user_id"},
				{Expr: column("cohort"), Key: "cohort"},
			},
			From:  domain.Source{Dataset: "cohorts"},
			Group: []int{1, 2},
		}},
		On: binary(domain.OpEq, column("id"), on(as, "user_id")),
	}
}

// --- what an answer is ------------------------------------------------------------------------

func resolve(t *testing.T, engine datasource.Engine, q domain.Question) (string, map[string]string) {
	t.Helper()
	return testquery.Resolve(t, engine, testquery.Fixture(), q)
}
