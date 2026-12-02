package verification

import (
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

type capability struct {
	name                             string
	dimension, filterable, aggregate bool
}

var capabilities = []capability{
	{"nothing", false, false, false},
	{"shown", true, false, false},
	{"compared", false, true, false},
	{"summed", false, false, true},
	{"shown_compared", true, true, false},
	{"shown_summed", true, false, true},
	{"compared_summed", false, true, true},
	{"all_three", true, true, true},
}

// matrix is a dataset with one column per combination, and a temporal one per combination so that a
// grain can be asked of a column whose flags vary too.
func matrix() map[string]*domain.Dataset {
	columns := make([]domain.DatasetColumn, 0, 2*len(capabilities))
	for _, one := range capabilities {
		columns = append(columns, domain.DatasetColumn{
			Name: "c_" + one.name, DataType: datasource.TypeText,
			Dimension: one.dimension, Filterable: one.filterable, Aggregatable: one.aggregate,
		})
	}
	for _, one := range capabilities {
		columns = append(columns, domain.DatasetColumn{
			Name: "n_" + one.name, DataType: datasource.TypeNumber,
			Dimension: one.dimension, Filterable: one.filterable, Aggregatable: one.aggregate,
		})
	}
	for _, one := range capabilities {
		columns = append(columns, domain.DatasetColumn{
			Name: "t_" + one.name, DataType: datasource.TypeDateTime, Temporal: true,
			Dimension: one.dimension, Filterable: one.filterable, Aggregatable: one.aggregate,
		})
	}
	from := &domain.Dataset{
		Slug: "grid", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "grid",
		Columns: columns,
	}
	// A second dataset to be read from inside an existence test, so a correlated reference is checked
	// by the clause it sits in as well.
	elsewhere := &domain.Dataset{
		Slug: "elsewhere", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "elsewhere",
		Columns: []domain.DatasetColumn{
			{Name: "user_id", DataType: datasource.TypeText, Dimension: true, Filterable: true},
		},
	}
	return map[string]*domain.Dataset{"grid": from, "elsewhere": elsewhere}
}

// clauseCase is one place a column can be read, the question that reads it there, and the flag that
// place needs. The last of those is the specification: it is written from what the flag means, not
// from what the resolver does.
type clauseCase struct {
	name  string
	build func(expr domain.Expr) domain.Question
	needs func(capability) bool
}

var clauses = []clauseCase{
	{
		name: "select",
		build: func(expr domain.Expr) domain.Question {
			return over("grid", expr, "value")
		},
		needs: func(one capability) bool { return one.dimension },
	},
	{
		name: "group",
		build: func(expr domain.Expr) domain.Question {
			return domain.Question{
				Select: []domain.Select{{Expr: expr, Key: "value"}, {Expr: call("count"), Key: "n"}},
				From:   domain.Source{Dataset: "grid"},
				Group:  []int{1},
			}
		},
		needs: func(one capability) bool { return one.dimension },
	},
	{
		name: "order",
		build: func(expr domain.Expr) domain.Question {
			return domain.Question{
				Select: selectOne(literal(datasource.TypeNumber, "1"), "one"),
				From:   domain.Source{Dataset: "grid"},
				Order:  []domain.Sort{{Expr: expr}},
			}
		},
		needs: func(one capability) bool { return one.dimension },
	},
	{
		name: "where",
		build: func(expr domain.Expr) domain.Question {
			return domain.Question{
				Select: selectOne(call("count"), "n"),
				From:   domain.Source{Dataset: "grid"},
				Where:  []domain.Expr{binary(domain.OpEq, expr, literal(datasource.TypeText, "x"))},
			}
		},
		needs: func(one capability) bool { return one.filterable },
	},
	{
		name: "having",
		build: func(expr domain.Expr) domain.Question {
			return domain.Question{
				Select: []domain.Select{{Expr: expr, Key: "value"}, {Expr: call("count"), Key: "n"}},
				Group:  []int{1},
				From:   domain.Source{Dataset: "grid"},
				Having: []domain.Expr{binary(domain.OpEq, expr, literal(datasource.TypeText, "x"))},
			}
		},
		needs: func(one capability) bool { return one.dimension },
	},
	// ON is not here: what a column may be compared with is the pair's business, not the column's.
}

// wrappers are the shapes an expression can take. A column is read somewhere inside each of them,
// and none of them may change whether that reading is allowed.
var wrappers = []struct {
	name string
	make func(domain.Expr) domain.Expr
}{
	{"bare", func(one domain.Expr) domain.Expr { return one }},
	{
		"in a function",
		func(one domain.Expr) domain.Expr {
			return call("coalesce", one, literal(datasource.TypeText, "x"))
		},
	},
	{
		"in a case",
		func(one domain.Expr) domain.Expr {
			otherwise := literal(datasource.TypeText, "y")
			expression := whens(domain.When{
				Cond: binary(domain.OpEq, one, literal(datasource.TypeText, "x")),
				Then: one,
			})
			expression.Else = &otherwise
			return expression
		},
	},
	{
		"compared",
		func(one domain.Expr) domain.Expr {
			return binary(domain.OpEq, one, literal(datasource.TypeText, "x"))
		},
	},
	{
		"negated",
		func(one domain.Expr) domain.Expr {
			return unary(domain.OpNot, binary(domain.OpEq, one, literal(datasource.TypeText, "x")))
		},
	},
	{
		"in a conjunction",
		func(one domain.Expr) domain.Expr {
			return binary(domain.OpAnd,
				binary(domain.OpEq, one, literal(datasource.TypeText, "x")),
				binary(domain.OpEq, one, literal(datasource.TypeText, "y")))
		},
	},
}

func TestFlagMatrix(t *testing.T) {
	for _, one := range capabilities {
		for _, where := range clauses {
			for _, shape := range wrappers {
				name := one.name + "/" + where.name + "/" + shape.name
				t.Run(name, func(t *testing.T) {
					question := where.build(shape.make(column("c_" + one.name)))
					_, fields := testquery.Resolve(t, datasource.PostgreSQL, matrix(), question)
					answered := len(fields) == 0
					if want := where.needs(one); answered != want {
						t.Errorf("answered = %v, want %v (flags: shown=%v compared=%v summed=%v); %v",
							answered, want, one.dimension, one.filterable, one.aggregate, fields)
					}
				})
			}
		}
	}
}

func TestFlagMatrixUnderAFold(t *testing.T) {
	// Under an aggregate the question is a different one: not "may this be shown" but "may this be
	// aggregated". Counting is the exception that proves it — counting looks at whether there is a
	// value, so any column will do.
	folds := []struct {
		name  string
		build func(domain.Expr) domain.Expr
		needs func(capability) bool
	}{
		{"sum", func(one domain.Expr) domain.Expr { return call("sum", one) },
			func(one capability) bool { return one.aggregate }},
		{"avg", func(one domain.Expr) domain.Expr { return call("avg", one) },
			func(one capability) bool { return one.aggregate }},
		{"percentile", func(one domain.Expr) domain.Expr {
			return call("percentile", one, literal(datasource.TypeNumber, "0.9"))
		}, func(one capability) bool { return one.aggregate }},
		{"count", func(one domain.Expr) domain.Expr { return call("count", one) },
			func(capability) bool { return true }},
		{"count(distinct)", distinctCount,
			func(capability) bool { return true }},
	}
	for _, one := range capabilities {
		for _, fold := range folds {
			t.Run(one.name+"/"+fold.name, func(t *testing.T) {
				_, fields := testquery.Resolve(t, datasource.PostgreSQL, matrix(),
					over("grid", fold.build(column("n_"+one.name)), "value"))
				answered := len(fields) == 0
				if want := fold.needs(one); answered != want {
					t.Errorf("answered = %v, want %v (summed=%v); %v",
						answered, want, one.aggregate, fields)
				}
			})
		}
	}

	t.Run("a fold is not a condition, so where refuses it whatever the flags say", func(t *testing.T) {
		for _, one := range capabilities {
			question := domain.Question{
				Select: selectOne(call("count"), "n"),
				From:   domain.Source{Dataset: "grid"},
				Where: []domain.Expr{
					binary(domain.OpGt, call("sum", column("n_"+one.name)), literal(datasource.TypeNumber, "1")),
				},
			}
			if _, fields := testquery.Resolve(t, datasource.PostgreSQL, matrix(), question); len(fields) == 0 {
				t.Errorf("%s: a sum in where was accepted", one.name)
			}
		}
	})
}

func TestFlagMatrixWithAGrain(t *testing.T) {
	// A grain is a way of reading a moment, not a way around the flags: the rounded expression is
	// still being shown or compared, and is held to the same rule.
	for _, one := range capabilities {
		for _, where := range clauses {
			if where.name == "join on" {
				// The temporal column is on this side, so it is compared rather than matched on.
				continue
			}
			t.Run(one.name+"/"+where.name, func(t *testing.T) {
				question := where.build(by("t_"+one.name, "month"))
				_, fields := testquery.Resolve(t, datasource.PostgreSQL, matrix(), question)
				answered := len(fields) == 0
				if want := where.needs(one); answered != want {
					t.Errorf("answered = %v, want %v; %v", answered, want, fields)
				}
			})
		}
	}
}

func TestFlagMatrixFromAnEnclosingQuestion(t *testing.T) {
	// Correlated EXISTS is unsupported; use nested FROM/JOIN to test source permissions.
	for _, one := range capabilities {
		for _, route := range []string{"from", "join"} {
			for _, use := range []string{"transport", "select", "where"} {
				t.Run(one.name+"/"+route+"/"+use, func(t *testing.T) {
					inner := over("grid", column("c_"+one.name), "carry")
					question := domain.Question{From: domain.Source{Query: &inner, As: "g"}, Select: selectOne(call("count"), "n")}
					if route == "join" {
						question.From = domain.Source{Dataset: "elsewhere", As: "e"}
						question.Joins = []domain.Join{{Source: domain.Source{Query: &inner}, As: "g", Kind: domain.JoinCross}}
					}
					want := true
					if use == "select" {
						question.Select = selectOne(on("g", "carry"), "value")
						want = one.dimension
					}
					if use == "where" {
						question.Where = []domain.Expr{binary(domain.OpEq, on("g", "carry"), literal(datasource.TypeText, "x"))}
						want = one.filterable
					}
					_, fields := testquery.Resolve(t, datasource.PostgreSQL, matrix(), question)
					if (len(fields) == 0) != want {
						t.Errorf("allowed=%v, want %v: %v", len(fields) == 0, want, fields)
					}
				})
			}
		}
	}
}

func TestFlagMatrixMeasured(t *testing.T) {
	// A measure is an expression the dataset declares, so it is trusted as written — but the flags
	// still say what a *question* may do with the columns underneath it, and a column the dataset
	// says nothing may be done with may not be handed to a fold by a question author either.
	for _, one := range capabilities {
		t.Run(one.name, func(t *testing.T) {
			// `sum(c)` is a fold over the column: the question is asking to aggregate it.
			if _, fields := testquery.Resolve(t, datasource.PostgreSQL, matrix(),
				over("grid", call("sum", column("n_"+one.name)), "value")); (len(fields) == 0) != one.aggregate {
				t.Errorf("sum: answered = %v, want %v; %v", len(fields) == 0, one.aggregate, fields)
			}
		})
	}
}
