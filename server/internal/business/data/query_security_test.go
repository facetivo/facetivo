package data

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// Extend a fresh fixture each time; queries still use resolveWith.
func securityFixture() map[string]*domain.Dataset {
	datasets := fixture()
	datasets["orders"].Columns = append(datasets["orders"].Columns,
		domain.DatasetColumn{Name: "uid", DataType: datasource.TypeNumber,
			Dimension: true, Filterable: true, Joinable: true},
		domain.DatasetColumn{Name: "join_key", DataType: datasource.TypeNumber, Joinable: true},
	)
	datasets["cohorts"].Columns = append(datasets["cohorts"].Columns,
		domain.DatasetColumn{Name: "uid", DataType: datasource.TypeNumber,
			Dimension: true, Filterable: true, Joinable: true},
	)
	datasets["security_bits"] = &domain.Dataset{
		Slug: "security_bits", Kind: domain.DatasetPhysical, Schema: "public", Table: "security_bits",
		Columns: []domain.DatasetColumn{
			{Name: "allowed", DataType: datasource.TypeBitmap, Joinable: true},
			{Name: "blocked", DataType: datasource.TypeBitmap},
			// Other permissions never replace bitmap joinability.
			{Name: "visible_blocked", DataType: datasource.TypeBitmap,
				Dimension: true, Filterable: true, Aggregatable: true},
		},
		Measures: []domain.DatasetMeasure{
			{Name: "approved_people", Expression: "bitmap_count(bitmap_union(allowed))"},
		},
	}
	return datasets
}

// Assert access decisions and field paths, not error wording or resolver internals.
func securityAnswer(t *testing.T, datasets map[string]*domain.Dataset, engine datasource.Engine,
	question domain.Question, allowed bool, path string) string {
	t.Helper()
	sql, fields := resolveWith(t, engine, datasets, question)
	if allowed {
		if len(fields) != 0 {
			t.Fatalf("expected access, got refusal: %v", fields)
		}
		return unquoted(sql)
	}
	if len(fields) == 0 {
		t.Fatalf("expected refusal, got SQL: %s", sql)
	}
	for key := range fields {
		if key == path || strings.HasPrefix(key, path+".") || strings.HasPrefix(key, path+"[") {
			return ""
		}
	}
	t.Fatalf("expected refusal at %q or a child path, got: %v", path, fields)
	return ""
}

// Rename fields and sources at every layer to catch lineage loss hidden by matching names.
func securityProjectionSource(dataset, name string, depth int) (domain.Source, domain.Expr) {
	if depth == 0 {
		return domain.Source{Dataset: dataset, As: "p0"}, on("p0", name)
	}
	inner := over(dataset, on("p0", name), "carry0")
	inner.From.As = "p0"
	for level := 1; level < depth; level++ {
		previous := inner
		alias := fmt.Sprintf("p%d", level)
		inner = domain.Question{
			From:   domain.Source{Query: &previous, As: alias},
			Select: selectOne(on(alias, fmt.Sprintf("carry%d", level-1)), fmt.Sprintf("carry%d", level)),
		}
	}
	alias := fmt.Sprintf("p%d", depth)
	return domain.Source{Query: &inner, As: alias}, on(alias, fmt.Sprintf("carry%d", depth-1))
}

func TestSecurityJoinOnlyTransport(t *testing.T) {
	for depth := 1; depth <= 3; depth++ {
		t.Run(fmt.Sprintf("depth_%d", depth), func(t *testing.T) {
			source, value := securityProjectionSource("orders", "join_key", depth)
			t.Run("internal_projection", func(t *testing.T) {
				securityAnswer(t, securityFixture(), datasource.PostgreSQL, domain.Question{
					From: source, Select: selectOne(call("count"), "n"),
				}, true, "")
			})
			t.Run("join_on", func(t *testing.T) {
				securityAnswer(t, securityFixture(), datasource.PostgreSQL, domain.Question{
					From: source, Select: selectOne(call("count"), "n"),
					Joins: []domain.Join{{As: "c", Source: domain.Source{Dataset: "cohorts"},
						On: binary(domain.OpEq, value, on("c", "uid"))}},
				}, true, "")
			})
			cases := []struct {
				name, path string
				question   domain.Question
			}{
				{"outer_select", "select[0]", domain.Question{
					From: source, Select: selectOne(value, "value"),
				}},
				{"outer_group", "select[0]", domain.Question{
					From: source, Select: []domain.Select{{Expr: value, Key: "value"}, {Expr: call("count"), Key: "n"}},
					Group: []int{1},
				}},
				{"outer_where", "where[0]", domain.Question{
					From: source, Select: selectOne(call("count"), "n"),
					Where: []domain.Expr{binary(domain.OpEq, value, literal(datasource.TypeNumber, "1"))},
				}},
				{"outer_sum", "select[0]", domain.Question{
					From: source, Select: selectOne(call("sum", value), "total"),
				}},
			}
			for _, one := range cases {
				t.Run(one.name, func(t *testing.T) {
					securityAnswer(t, securityFixture(), datasource.PostgreSQL, one.question, false, one.path)
				})
			}
		})
	}
}

// Union is unary aggregation; binary scalar combinations aggregate each side without nesting.
func securityBitmapSource(dataset string, expression domain.Expr, depth int) domain.Source {
	inner := over(dataset, expression, "bitmap0")
	for level := 1; level < depth; level++ {
		previous := inner
		alias := fmt.Sprintf("b%d", level)
		inner = domain.Question{
			From:   domain.Source{Query: &previous, As: alias},
			Select: selectOne(on(alias, fmt.Sprintf("bitmap%d", level-1)), fmt.Sprintf("bitmap%d", level)),
		}
	}
	return domain.Source{Query: &inner}
}

func securityBitmapJoin(source domain.Source, depth int) domain.Question {
	return domain.Question{
		From:   domain.Source{Dataset: "orders", As: "o"},
		Select: selectOne(call("count"), "n"),
		Joins: []domain.Join{{As: "b", Source: source,
			On: call("bitmap_contains", on("b", fmt.Sprintf("bitmap%d", depth-1)), on("o", "uid"))}},
	}
}

func TestSecurityBitmapLineage(t *testing.T) {
	// Cover two- and three-level JOIN subqueries as well as FROM projections.
	joinedSource := func(expression domain.Expr, depth int) domain.Source {
		inner := over("security_bits", expression, "bitmap0")
		for level := 1; level < depth; level++ {
			previous := inner
			alias, seed := fmt.Sprintf("j%d", level), fmt.Sprintf("seed%d", level)
			inner = domain.Question{
				From:   domain.Source{Dataset: "orders", As: seed},
				Select: selectOne(on(alias, fmt.Sprintf("bitmap%d", level-1)), fmt.Sprintf("bitmap%d", level)),
				Joins: []domain.Join{{As: alias, Source: domain.Source{Query: &previous},
					On: call("bitmap_contains", on(alias, fmt.Sprintf("bitmap%d", level-1)), on(seed, "uid"))}},
			}
		}
		return domain.Source{Query: &inner}
	}
	cases := []struct {
		name    string
		expr    domain.Expr
		allowed bool
	}{
		{"blocked_union", call("bitmap_union", column("blocked")), false},
		{"blocked_both", call("bitmap_and", call("bitmap_union", column("blocked")),
			call("bitmap_union", column("blocked"))), false},
		{"blocked_left", call("bitmap_and", call("bitmap_union", column("blocked")),
			call("bitmap_union", column("allowed"))), false},
		{"blocked_right", call("bitmap_and", call("bitmap_union", column("allowed")),
			call("bitmap_union", column("blocked"))), false},
		{"visible_but_not_joinable", call("bitmap_and", call("bitmap_union", column("allowed")),
			call("bitmap_union", column("visible_blocked"))), false},
		{"allowed_union", call("bitmap_union", column("allowed")), true},
		{"allowed_both", call("bitmap_and", call("bitmap_union", column("allowed")),
			call("bitmap_union", column("allowed"))), true},
	}
	for depth := 1; depth <= 3; depth++ {
		for _, one := range cases {
			t.Run(fmt.Sprintf("depth_%d/%s", depth, one.name), func(t *testing.T) {
				question := securityBitmapJoin(securityBitmapSource("security_bits", one.expr, depth), depth)
				securityAnswer(t, securityFixture(), datasource.StarRocks, question, one.allowed, "joins")
			})
			if depth > 1 {
				t.Run(fmt.Sprintf("depth_%d/joins/%s", depth, one.name), func(t *testing.T) {
					question := securityBitmapJoin(joinedSource(one.expr, depth), depth)
					securityAnswer(t, securityFixture(), datasource.StarRocks, question, one.allowed, "joins")
				})
			}
		}
		if depth > 1 {
			t.Run(fmt.Sprintf("depth_%d/joins/final_bitmap", depth), func(t *testing.T) {
				question := securityBitmapJoin(joinedSource(call("bitmap_union", column("allowed")), depth), depth)
				question.Select = selectOne(on("b", fmt.Sprintf("bitmap%d", depth-1)), "bitmap")
				securityAnswer(t, securityFixture(), datasource.StarRocks, question, false, "select[0]")
			})
		}
		// Use valid ON to isolate final bitmap refusal from JOIN validation.
		t.Run(fmt.Sprintf("depth_%d/final_bitmap", depth), func(t *testing.T) {
			question := securityBitmapJoin(securityBitmapSource("security_bits",
				call("bitmap_union", column("allowed")), depth), depth)
			question.Select = selectOne(on("b", fmt.Sprintf("bitmap%d", depth-1)), "bitmap")
			securityAnswer(t, securityFixture(), datasource.StarRocks, question, false, "select[0]")
		})
	}
}

func TestSecurityBitmapCountRequiresAuthorization(t *testing.T) {
	t.Run("declared_measure", func(t *testing.T) {
		sql := securityAnswer(t, securityFixture(), datasource.StarRocks,
			over("security_bits", measure("approved_people"), "n"), true, "")
		if !strings.Contains(sql, "bitmap_count(bitmap_union(allowed))") {
			t.Errorf("declared measure lost its approved expression: %s", sql)
		}
	})
	t.Run("raw_count", func(t *testing.T) {
		securityAnswer(t, securityFixture(), datasource.StarRocks,
			over("security_bits", call("bitmap_count", column("allowed")), "n"), false, "select[0]")
	})
	t.Run("union_count", func(t *testing.T) {
		securityAnswer(t, securityFixture(), datasource.StarRocks,
			over("security_bits", call("bitmap_count", call("bitmap_union", column("allowed"))), "n"),
			false, "select[0]")
	})
	for depth := 1; depth <= 3; depth++ {
		t.Run(fmt.Sprintf("aliased_count/depth_%d", depth), func(t *testing.T) {
			source := securityBitmapSource("security_bits", call("bitmap_union", column("allowed")), depth)
			source.As = "s"
			securityAnswer(t, securityFixture(), datasource.StarRocks, domain.Question{
				From:   source,
				Select: selectOne(call("bitmap_count", on("s", fmt.Sprintf("bitmap%d", depth-1))), "n"),
			}, false, "select[0]")
		})
	}
}

func TestSecurityAggregateCannotReadSecret(t *testing.T) {
	t.Run("aggregate_sibling", func(t *testing.T) {
		securityAnswer(t, securityFixture(), datasource.PostgreSQL, over("orders",
			binary(domain.OpAdd, call("sum", column("amount")), call("length", column("secret"))), "value"),
			false, "select[0]")
	})
	t.Run("count_case_condition", func(t *testing.T) {
		securityAnswer(t, securityFixture(), datasource.PostgreSQL, over("orders",
			call("count", whens(domain.When{
				Cond: binary(domain.OpEq, column("secret"), literal(datasource.TypeText, "x")),
				Then: literal(datasource.TypeNumber, "1"),
			})), "n"), false, "select[0]")
	})
	t.Run("authorized_scalar_sibling", func(t *testing.T) {
		securityAnswer(t, securityFixture(), datasource.PostgreSQL, over("orders",
			binary(domain.OpAdd, call("sum", column("amount")), call("length", literal(datasource.TypeText, "x"))),
			"value"), true, "")
	})
	t.Run("count_star_reads_no_column", func(t *testing.T) {
		sql := securityAnswer(t, securityFixture(), datasource.PostgreSQL,
			over("orders", call("count"), "n"), true, "")
		if !strings.Contains(sql, "count(*)") {
			t.Errorf("incorrect count(*) rendering: %s", sql)
		}
	})
}

func TestSecurityCrossLayerSum(t *testing.T) {
	for depth := 1; depth <= 3; depth++ {
		t.Run(fmt.Sprintf("depth_%d", depth), func(t *testing.T) {
			inner := over("orders", call("sum", column("amount")), "total0")
			for level := 1; level < depth; level++ {
				previous := inner
				alias := fmt.Sprintf("s%d", level)
				inner = domain.Question{
					From:   domain.Source{Query: &previous, As: alias},
					Select: selectOne(on(alias, fmt.Sprintf("total%d", level-1)), fmt.Sprintf("total%d", level)),
				}
			}
			sql := securityAnswer(t, securityFixture(), datasource.PostgreSQL, domain.Question{
				From:   domain.Source{Query: &inner, As: "s"},
				Select: selectOne(call("sum", on("s", fmt.Sprintf("total%d", depth-1))), "total"),
			}, true, "")
			if strings.Count(sql, "sum(") != 2 || !strings.Contains(sql, "sum(amount)") {
				t.Errorf("inner and outer valid sum must both remain: %s", sql)
			}
		})
	}
}

func TestSecurityBareDatasetJoins(t *testing.T) {
	build := func() domain.Question {
		return domain.Question{
			From: domain.Source{Dataset: "orders", As: "o"},
			Select: []domain.Select{
				{Expr: on("o", "status"), Key: "status"},
				{Expr: on("c", "cohort"), Key: "cohort"},
				{Expr: on("d", "cohort"), Key: "other_cohort"},
			},
			Joins: []domain.Join{
				{As: "c", Source: domain.Source{Dataset: "cohorts"},
					On: binary(domain.OpEq, on("o", "uid"), on("c", "uid"))},
				{As: "d", Source: domain.Source{Dataset: "cohorts"},
					On: binary(domain.OpEq, on("c", "uid"), on("d", "uid"))},
			},
			Where: []domain.Expr{binary(domain.OpEq, on("d", "cohort"), literal(datasource.TypeText, "vip"))},
		}
	}
	t.Run("non_on_columns_and_no_dedup", func(t *testing.T) {
		sql := securityAnswer(t, securityFixture(), datasource.PostgreSQL, build(), true, "")
		for _, fragment := range []string{"c.cohort AS cohort", "d.cohort AS other_cohort", "WHERE d.cohort = 'vip'"} {
			if !strings.Contains(sql, fragment) {
				t.Errorf("missing right-side column access outside ON %q: %s", fragment, sql)
			}
		}
		if strings.Count(sql, "LEFT JOIN public.cohorts") != 2 ||
			strings.Contains(sql, "GROUP BY") || strings.Contains(sql, "DISTINCT") {
			t.Errorf("multiple bare dataset JOINs must not deduplicate or group automatically: %s", sql)
		}
	})
	t.Run("aggregate_keeps_requested_row_multiplicity", func(t *testing.T) {
		question := build()
		question.Select = []domain.Select{
			{Expr: on("c", "cohort"), Key: "cohort"},
			{Expr: call("sum", on("o", "amount")), Key: "total"},
		}
		question.Group = []int{1}
		sql := securityAnswer(t, securityFixture(), datasource.PostgreSQL, question, true, "")
		if strings.Count(sql, "LEFT JOIN public.cohorts") != 2 ||
			strings.Count(sql, "GROUP BY") != 1 || strings.Contains(sql, "DISTINCT") {
			t.Errorf("only explicit outer grouping is allowed; JOIN multiplicity must remain unchanged: %s", sql)
		}
	})
}

func TestSecurityAliasShadowing(t *testing.T) {
	// Nested JOIN supplies two scopes without unsupported exists or direct resolver access.
	build := func(name string) domain.Question {
		inner := domain.Question{
			From:   domain.Source{Dataset: "cohorts", As: "shared"},
			Select: selectOne(on("shared", name), "value"),
			Group:  []int{1},
		}
		return domain.Question{
			From:   domain.Source{Dataset: "orders", As: "shared"},
			Select: selectOne(call("count"), "n"),
			Joins: []domain.Join{{As: "c", Source: domain.Source{Query: &inner},
				On: binary(domain.OpEq, on("shared", "status"), on("c", "value"))}},
		}
	}
	t.Run("local_alias_has_field", func(t *testing.T) {
		securityAnswer(t, securityFixture(), datasource.PostgreSQL, build("cohort"), true, "")
	})
	t.Run("local_alias_missing_field_cannot_borrow_outer", func(t *testing.T) {
		// Local shared names cohorts, which lacks status; do not borrow it from outer orders.
		securityAnswer(t, securityFixture(), datasource.PostgreSQL, build("status"), false, "joins")
	})
}

func TestSecurityArithmeticParentheses(t *testing.T) {
	expression := binary(domain.OpMul,
		binary(domain.OpAdd, column("amount"), literal(datasource.TypeNumber, "1")),
		literal(datasource.TypeNumber, "2"))
	pattern := regexp.MustCompile(`\(\s*(?:[A-Za-z_][A-Za-z0-9_]*\.)?amount\s*\+\s*1\s*\)\s*\*\s*2`)
	cases := []struct {
		name     string
		question domain.Question
	}{
		{"where", domain.Question{
			From: domain.Source{Dataset: "orders"}, Select: selectOne(call("count"), "n"),
			Where: []domain.Expr{binary(domain.OpGt, expression, literal(datasource.TypeNumber, "10"))},
		}},
		{"sum", over("orders", call("sum", expression), "total")},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			sql := securityAnswer(t, securityFixture(), datasource.PostgreSQL, one.question, true, "")
			if !pattern.MatchString(sql) {
				t.Errorf("(amount+1)*2 must retain parentheses, not become amount+1*2: %s", sql)
			}
		})
	}
}

func securityPermissionFixture(mask int) map[string]*domain.Dataset {
	datasets := securityFixture()
	columnWithFlags := func(name, kind string) domain.DatasetColumn {
		return domain.DatasetColumn{
			Name: name, DataType: kind,
			Dimension: mask&1 != 0, Filterable: mask&2 != 0,
			Aggregatable: mask&4 != 0, Joinable: mask&8 != 0,
		}
	}
	datasets["security_grid"] = &domain.Dataset{
		Slug: "security_grid", Kind: domain.DatasetPhysical, Schema: "public", Table: "security_grid",
		Columns: []domain.DatasetColumn{
			columnWithFlags("value", datasource.TypeNumber),
			columnWithFlags("bitmap", datasource.TypeBitmap),
			{Name: "allowed", DataType: datasource.TypeBitmap, Joinable: true},
		},
	}
	return datasets
}

func TestSecurityNumberPermissionsExhaustive(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		dimension, filterable, aggregate, joinable := mask&1 != 0, mask&2 != 0, mask&4 != 0, mask&8 != 0
		for depth := 0; depth <= 3; depth++ {
			source, value := securityProjectionSource("security_grid", "value", depth)
			transport := true // Internal transport allows any flags; outer use still checks each source.
			cases := []struct {
				name, path string
				allowed    bool
				question   domain.Question
			}{
				{"select", "select[0]", transport && dimension,
					domain.Question{From: source, Select: selectOne(value, "value")}},
				{"group", "select[0]", transport && dimension,
					domain.Question{From: source,
						Select: []domain.Select{{Expr: value, Key: "value"}, {Expr: call("count"), Key: "n"}},
						Group:  []int{1}}},
				{"where", "where[0]", transport && filterable,
					domain.Question{From: source, Select: selectOne(call("count"), "n"),
						Where: []domain.Expr{binary(domain.OpEq, value, literal(datasource.TypeNumber, "1"))}}},
				{"sum", "select[0]", transport && aggregate,
					domain.Question{From: source, Select: selectOne(call("sum", value), "total")}},
				{"join_on", "joins", transport && joinable,
					domain.Question{From: source, Select: selectOne(call("count"), "n"),
						Joins: []domain.Join{{As: "c", Source: domain.Source{Dataset: "cohorts"},
							On: binary(domain.OpEq, value, on("c", "uid"))}}}},
			}
			for _, one := range cases {
				t.Run(fmt.Sprintf("D%t_F%t_A%t_J%t/depth_%d/%s", dimension, filterable, aggregate, joinable,
					depth, one.name), func(t *testing.T) {
					path := one.path
					if !transport {
						path = "from.query"
					}
					securityAnswer(t, securityPermissionFixture(mask), datasource.PostgreSQL,
						one.question, one.allowed, path)
				})
			}
		}
	}
}

func TestSecurityBitmapPermissionsExhaustive(t *testing.T) {
	type bitmapShape struct {
		name string
		expr domain.Expr
	}
	for mask := 0; mask < 16; mask++ {
		joinable := mask&8 != 0
		shapes := []bitmapShape{
			{"bare", column("bitmap")},
			{"unary_union", call("bitmap_union", column("bitmap"))},
		}
		for _, fn := range []string{"bitmap_and", "bitmap_or", "bitmap_andnot", "bitmap_xor"} {
			shapes = append(shapes,
				bitmapShape{fn + "_left", call(fn, call("bitmap_union", column("bitmap")), call("bitmap_union", column("allowed")))},
				bitmapShape{fn + "_right", call(fn, call("bitmap_union", column("allowed")), call("bitmap_union", column("bitmap")))},
				bitmapShape{fn + "_both", call(fn, call("bitmap_union", column("bitmap")), call("bitmap_union", column("bitmap")))},
			)
		}
		for depth := 1; depth <= 3; depth++ {
			for _, shape := range shapes {
				t.Run(fmt.Sprintf("mask_%02d/depth_%d/%s", mask, depth, shape.name), func(t *testing.T) {
					question := securityBitmapJoin(securityBitmapSource("security_grid", shape.expr, depth), depth)
					securityAnswer(t, securityPermissionFixture(mask), datasource.StarRocks, question, joinable, "joins")
				})
			}
			t.Run(fmt.Sprintf("mask_%02d/depth_%d/final_bitmap", mask, depth), func(t *testing.T) {
				source := securityBitmapSource("security_grid", call("bitmap_union", column("bitmap")), depth)
				source.As = "s"
				securityAnswer(t, securityPermissionFixture(mask), datasource.StarRocks, domain.Question{
					From: source, Select: selectOne(on("s", fmt.Sprintf("bitmap%d", depth-1)), "bitmap"),
				}, false, "select[0]")
			})
		}
	}
}

func TestSecuritySetCountClausePermissions(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		for depth := 0; depth <= 3; depth++ {
			source, value := securityProjectionSource("security_grid", "bitmap", depth)
			counter := call("bitmap_count", value)
			cases := []struct {
				name, path string
				allowed    bool
				question   domain.Question
			}{
				{"select", "select[0]", mask&4 != 0, domain.Question{From: source, Select: selectOne(counter, "n")}},
				{"order", "order[0]", mask&4 != 0, domain.Question{From: source, Select: selectOne(literal(datasource.TypeNumber, "1"), "one"), Order: []domain.Sort{{Expr: counter}}}},
				{"where", "where[0]", mask&2 != 0, domain.Question{From: source, Select: selectOne(call("count"), "n"), Where: []domain.Expr{binary(domain.OpGt, counter, literal(datasource.TypeNumber, "0"))}}},
				{"on", "joins", mask&8 != 0, domain.Question{From: source, Select: selectOne(call("count"), "n"), Joins: []domain.Join{{As: "c", Source: domain.Source{Dataset: "cohorts"}, On: binary(domain.OpEq, counter, on("c", "uid"))}}}},
			}
			for _, one := range cases {
				t.Run(fmt.Sprintf("mask_%02d/depth_%d/%s", mask, depth, one.name), func(t *testing.T) {
					securityAnswer(t, securityPermissionFixture(mask), datasource.StarRocks, one.question, one.allowed, one.path)
				})
			}
		}
	}
}

func TestSecurityInternalGroupOrderDoNotTransportAuthority(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		for _, clause := range []string{"group", "order", "order_alias"} {
			t.Run(fmt.Sprintf("mask_%02d/%s", mask, clause), func(t *testing.T) {
				inner := over("security_grid", column("value"), "carry")
				if clause == "group" {
					inner.Group = []int{1}
				} else {
					expr := column("value")
					if clause == "order_alias" {
						expr = column("carry")
					}
					inner.Order = []domain.Sort{{Expr: expr}}
				}
				securityAnswer(t, securityPermissionFixture(mask), datasource.PostgreSQL, domain.Question{From: domain.Source{Query: &inner}, Select: selectOne(call("count"), "n")}, mask&1 != 0, "from.query")
			})
		}
	}
}

func TestSecurityCountConditionCannotBeLaunderedByAlias(t *testing.T) {
	for _, name := range []string{"secret", "whisper"} {
		for depth := 0; depth <= 3; depth++ {
			expr := whens(domain.When{Cond: binary(domain.OpEq, column(name), literal(datasource.TypeText, "x")), Then: literal(datasource.TypeNumber, "1")})
			q := over("orders", call("count", expr), "n")
			if depth > 0 {
				inner := over("orders", expr, "carry0")
				for level := 1; level < depth; level++ {
					previous := inner
					inner = domain.Question{From: domain.Source{Query: &previous}, Select: selectOne(column(fmt.Sprintf("carry%d", level-1)), fmt.Sprintf("carry%d", level))}
				}
				q = domain.Question{From: domain.Source{Query: &inner}, Select: selectOne(call("count", column(fmt.Sprintf("carry%d", depth-1))), "n")}
			}
			t.Run(fmt.Sprintf("%s/depth_%d", name, depth), func(t *testing.T) {
				securityAnswer(t, securityFixture(), datasource.PostgreSQL, q, name == "whisper", "select[0]")
			})
		}
	}
	t.Run("direct_existence_count_remains_explicit", func(t *testing.T) {
		securityAnswer(t, securityFixture(), datasource.PostgreSQL, over("orders", call("count", column("secret")), "n"), true, "")
	})
}

func TestSecurityStatisticalConditionAcrossAliases(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		for depth := 0; depth <= 3; depth++ {
			expr := whens(domain.When{
				Cond: binary(domain.OpGt, column("value"), literal(datasource.TypeNumber, "0")),
				Then: column("value"),
			})
			otherwise := literal(datasource.TypeNumber, "0")
			expr.Else = &otherwise
			q := over("security_grid", call("sum", expr), "total")
			if depth > 0 {
				inner := over("security_grid", expr, "carry0")
				for level := 1; level < depth; level++ {
					previous := inner
					inner = domain.Question{From: domain.Source{Query: &previous},
						Select: selectOne(column(fmt.Sprintf("carry%d", level-1)), fmt.Sprintf("carry%d", level))}
				}
				q = domain.Question{From: domain.Source{Query: &inner},
					Select: selectOne(call("sum", column(fmt.Sprintf("carry%d", depth-1))), "total")}
			}
			t.Run(fmt.Sprintf("mask_%02d/depth_%d", mask, depth), func(t *testing.T) {
				securityAnswer(t, securityPermissionFixture(mask), datasource.PostgreSQL, q,
					mask&2 != 0 && mask&4 != 0, "select[0]")
			})
		}
	}
}

func TestSecurityBooleanStatisticPreservesFilterRequirement(t *testing.T) {
	for _, op := range []string{domain.OpGt, domain.OpIsNull} {
		for depth := 0; depth <= 3; depth++ {
			datasets := securityFixture()
			predicate := binary(op, column("tally"), literal(datasource.TypeNumber, "0"))
			if op == domain.OpIsNull {
				predicate = unary(op, column("tally"))
			}
			q := over("orders", call("min", predicate), "value")
			if depth > 0 {
				inner := over("orders", predicate, "predicate")
				for level := 1; level < depth; level++ {
					previous := inner
					inner = domain.Question{From: domain.Source{Query: &previous}, Select: selectOne(column("predicate"), "predicate")}
				}
				q = domain.Question{From: domain.Source{Query: &inner}, Select: selectOne(call("min", column("predicate")), "value")}
			}
			t.Run(fmt.Sprintf("%s/depth_%d", op, depth), func(t *testing.T) {
				securityAnswer(t, datasets, datasource.StarRocks, q, false, "select[0]")
			})
		}
	}
}

func TestSecurityStatisticalPredicateAndValueUseIndependentDeclarations(t *testing.T) {
	for depth := 0; depth <= 3; depth++ {
		datasets := securityFixture()
		choice := whens(domain.When{
			Cond: binary(domain.OpEq, column("whisper"), literal(datasource.TypeText, "x")),
			Then: column("tally"),
		})
		otherwise := literal(datasource.TypeNumber, "0")
		choice.Else = &otherwise
		question := over("orders", call("sum", choice), "total")
		if depth > 0 {
			inner := over("orders", choice, "value")
			for level := 1; level < depth; level++ {
				previous := inner
				inner = domain.Question{From: domain.Source{Query: &previous}, Select: selectOne(column("value"), "value")}
			}
			question = domain.Question{From: domain.Source{Query: &inner}, Select: selectOne(call("sum", column("value")), "total")}
		}
		t.Run(fmt.Sprintf("depth_%d", depth), func(t *testing.T) {
			securityAnswer(t, datasets, datasource.PostgreSQL, question, true, "")
			for i := range datasets["orders"].Columns {
				if datasets["orders"].Columns[i].Name == "whisper" {
					datasets["orders"].Columns[i].Filterable = false
				}
			}
			securityAnswer(t, datasets, datasource.PostgreSQL, question, false, "select[0]")
		})
	}
}

func TestSecurityBitmapMergeDoesNotImposeStatisticalFiltering(t *testing.T) {
	datasets := securityFixture()
	datasets["security_bits"].Columns = append(datasets["security_bits"].Columns,
		domain.DatasetColumn{Name: "selector", DataType: datasource.TypeNumber, Joinable: true})
	choice := whens(domain.When{
		Cond: binary(domain.OpGt, column("selector"), literal(datasource.TypeNumber, "0")),
		Then: column("allowed"),
	})
	otherwise := column("allowed")
	choice.Else = &otherwise
	question := securityBitmapJoin(securityBitmapSource("security_bits", call("bitmap_union", choice), 1), 1)
	securityAnswer(t, datasets, datasource.StarRocks, question, true, "")
	datasets["security_bits"].Columns[len(datasets["security_bits"].Columns)-1].Joinable = false
	securityAnswer(t, datasets, datasource.StarRocks, question, false, "joins")
}

func TestSecurityTypesAndSQLGrouping(t *testing.T) {
	n := literal(datasource.TypeNumber, "1")
	s := literal(datasource.TypeText, "x")
	for _, expr := range []domain.Expr{
		call("count", n, n), call("coalesce", n), call("coalesce", n, s), call("concat"), call("round", s, n),
		call("bitmap_union", n), call("hll_union", column("people")), call("bitmap_count", n), call("hll_cardinality", column("people")),
		call("bitmap_and", column("people"), n), call("bitmap_or", n, column("people")), call("bitmap_andnot", column("people"), n), call("bitmap_xor", n, column("people")),
		call("bitmap_contains", column("people"), s), call("array_contains", column("people"), s),
	} {
		t.Run(fmt.Sprintf("%s/%v", expr.Fn, expr.Args), func(t *testing.T) {
			securityAnswer(t, securityFixture(), datasource.StarRocks, over("orders", expr, "value"), false, "select[0]")
		})
	}
	for _, fn := range []string{"sum", "avg", "min", "max", "percentile"} {
		expr := call(fn, column("tally"))
		if fn == "percentile" {
			expr.Args = append(expr.Args, literal(datasource.TypeNumber, "0.5"))
		}
		t.Run(fn+"/authorized", func(t *testing.T) {
			securityAnswer(t, securityFixture(), datasource.PostgreSQL, over("orders", expr, "n"), true, "")
		})
		expr.Args[0] = column("secret")
		t.Run(fn+"/secret", func(t *testing.T) {
			securityAnswer(t, securityFixture(), datasource.PostgreSQL, over("orders", expr, "n"), false, "select[0]")
		})
	}
	t.Run("coalesce_and_case_are_numbers", func(t *testing.T) {
		expr := whens(domain.When{Cond: literal(datasource.TypeBoolean, "true"), Then: n})
		securityAnswer(t, securityFixture(), datasource.PostgreSQL, over("orders", call("sum", call("coalesce", expr, n)), "n"), true, "")
	})
	for _, use := range []string{"select", "order", "having"} {
		t.Run("ungrouped_row/"+use, func(t *testing.T) {
			q := over("orders", call("sum", column("amount")), "total")
			switch use {
			case "select":
				q.Select[0].Expr = binary(domain.OpAdd, call("sum", column("amount")), call("length", column("status")))
			case "order":
				q.Order = []domain.Sort{{Expr: column("status")}}
			case "having":
				q.Having = []domain.Expr{binary(domain.OpEq, column("status"), s)}
			}
			securityAnswer(t, securityFixture(), datasource.PostgreSQL, q, false, use)
		})
	}
	t.Run("grouped_sibling_does_not_erase_refs", func(t *testing.T) {
		q := domain.Question{From: domain.Source{Dataset: "orders"}, Select: []domain.Select{{Expr: column("status"), Key: "status"}, {Expr: binary(domain.OpAdd, call("sum", column("amount")), call("length", column("status"))), Key: "n"}}, Group: []int{1}}
		securityAnswer(t, securityFixture(), datasource.PostgreSQL, q, true, "")
	})
	for _, kind := range []string{datasource.TypeBitmap, datasource.TypeHLL, datasource.TypePercentile, datasource.TypeOther, "blob"} {
		t.Run("opaque/"+kind, func(t *testing.T) {
			datasets := securityFixture()
			datasets["orders"].Columns = append(datasets["orders"].Columns, domain.DatasetColumn{Name: "opaque", DataType: kind, Dimension: true, Filterable: true, Aggregatable: true, Joinable: true})
			securityAnswer(t, datasets, datasource.StarRocks, over("orders", column("opaque"), "state"), false, "select[0]")
			inner := over("orders", column("opaque"), "state")
			inner.Group = []int{1}
			securityAnswer(t, datasets, datasource.StarRocks, domain.Question{From: domain.Source{Query: &inner}, Select: selectOne(call("count"), "n")}, false, "from.query")
		})
	}
}

func securityCompiled(t *testing.T, datasets map[string]*domain.Dataset, q domain.Question) *askedQuestion {
	t.Helper()
	written, _ := dialect.For(datasource.PostgreSQL)
	loads := map[string]int{}
	service := &DatasetService{reach: func(_ context.Context, _ *domain.User, slug string) (*domain.Dataset, error) {
		loads[slug]++
		if item := datasets[slug]; item != nil {
			return item, nil
		}
		return nil, fmt.Errorf("unknown dataset %s", slug)
	}}
	scope := newScope()
	compiled, fields := service.resolveQuestion(context.Background(), &domain.User{}, &q, nil, written, 1, nil, scope)
	if len(fields) != 0 {
		t.Fatalf("compilation failed: %v", fields)
	}
	for slug, count := range loads {
		if count != 1 {
			t.Fatalf("%s was read %d times", slug, count)
		}
	}
	return &askedQuestion{query: compiled, written: written, read: scope,
		question: q, source: &domain.DataSource{ID: "source-id"}}
}

func TestSecurityCacheUsesBoundIdentityAndNormalizedIR(t *testing.T) {
	datasets := securityFixture()
	for slug, item := range datasets {
		item.ID, item.Version, item.DataSourceID = "id:"+slug, 1, "source-id"
	}
	compileSQL := func(text string) *askedQuestion {
		parsed, err := sqlparse.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		q, err := sqlparse.ToQuestion(parsed, datasets)
		if err != nil {
			t.Fatal(err)
		}
		return securityCompiled(t, datasets, *q)
	}
	a := compileSQL(`select status, SUM(amount) as total from orders group by status order by status, total desc`)
	b := compileSQL(" SELECT \"status\", sum( \"amount\" ) AS \"total\" FROM \"orders\" GROUP BY 1 ORDER BY \"status\", \"total\" DESC ")
	if a.answerKey() != b.answerKey() {
		t.Fatal("whitespace, quoting, function case or group names/positions changed the cache key")
	}
	if a.answerKey() == compileSQL(`select status, sum(amount) as total from orders group by 1 order by total desc, status`).answerKey() {
		t.Fatal("normalization must preserve ORDER column sequence")
	}
	old := a.answerKey()
	a.source.ID = "another-source"
	if old == a.answerKey() {
		t.Fatal("datasource ID missing from cache key")
	}
	a.source.ID = "source-id"
	beforeSourceChange := a.answerKey()
	a.source.Version++
	if beforeSourceChange == a.answerKey() {
		t.Fatal("source version must distinguish changes to the bound connection")
	}
	q := domain.Question{From: domain.Source{Dataset: "orders", As: "o"}, Select: selectOne(call("count"), "n"), Joins: []domain.Join{{As: "c", Source: domain.Source{Dataset: "cohorts"}, On: binary(domain.OpEq, on("o", "uid"), on("c", "uid"))}, {As: "d", Source: domain.Source{Dataset: "cohorts"}, On: binary(domain.OpEq, on("c", "uid"), on("d", "uid"))}}}
	before := securityCompiled(t, datasets, q).answerKey()
	datasets["cohorts"].Version++
	if before == securityCompiled(t, datasets, q).answerKey() {
		t.Fatal("JOIN dataset version missing from cache key")
	}
	before = securityCompiled(t, datasets, q).answerKey()
	datasets["cohorts"].ID = "replacement-id"
	if before == securityCompiled(t, datasets, q).answerKey() {
		t.Fatal("dataset ID missing from cache key")
	}
	if digestAnswer(&q) == securityCompiled(t, datasets, q).answerKey() {
		t.Fatal("Ask must not reuse a Question-only cache key")
	}
	scope := newScope()
	if err := scope.add(&domain.Dataset{ID: "id", Slug: "same", Version: 1}); err != nil {
		t.Fatal(err)
	}
	if err := scope.add(&domain.Dataset{ID: "id", Slug: "same", Version: 2}); err == nil {
		t.Fatal("repeated binding did not reject version drift")
	}
	if scope.versions["id"] != 1 {
		t.Fatal("taking the maximum version must not hide drift")
	}
}

func TestSecurityHLLLineageAndCardinality(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		for depth := 1; depth <= 3; depth++ {
			for _, shape := range []string{"raw", "union"} {
				t.Run(fmt.Sprintf("mask_%02d/depth_%d/%s", mask, depth, shape), func(t *testing.T) {
					datasets := securityPermissionFixture(mask)
					datasets["security_grid"].Columns = append(datasets["security_grid"].Columns, domain.DatasetColumn{Name: "sketch", DataType: datasource.TypeHLL, Dimension: mask&1 != 0, Filterable: mask&2 != 0, Aggregatable: mask&4 != 0, Joinable: mask&8 != 0})
					expr := column("sketch")
					if shape == "union" {
						expr = call("hll_union", expr)
					}
					source := securityBitmapSource("security_grid", expr, depth)
					source.As = "s"
					counter := call("hll_cardinality", on("s", fmt.Sprintf("bitmap%d", depth-1)))
					securityAnswer(t, datasets, datasource.StarRocks, domain.Question{From: source, Select: selectOne(counter, "n")}, mask&4 != 0, "select[0]")
					securityAnswer(t, datasets, datasource.StarRocks, domain.Question{From: source, Select: selectOne(call("count"), "n"), Where: []domain.Expr{binary(domain.OpGt, counter, literal(datasource.TypeNumber, "0"))}}, mask&2 != 0, "where[0]")
				})
			}
		}
	}
}

func TestSecurityExpressionSubqueriesRejectedAtEveryEntry(t *testing.T) {
	inner := over("cohorts", literal(datasource.TypeNumber, "1"), "one")
	for _, kind := range []string{domain.ExprExists, "in_subquery", "literal_with_query", "output_alias_with_query"} {
		e := exists(inner)
		if kind == "in_subquery" {
			e = binary(domain.OpIn, column("id"), domain.Expr{Kind: domain.ExprList, Query: &inner})
		}
		if kind == "literal_with_query" {
			e = literal(datasource.TypeBoolean, "true")
			e.Query = &inner
		}
		if kind == "output_alias_with_query" {
			e = column("n")
			e.Query = &inner
		}
		for _, use := range []string{"select", "where", "having", "order", "joins"} {
			t.Run(kind+"/"+use, func(t *testing.T) {
				q := over("orders", call("count"), "n")
				switch use {
				case "select":
					q.Select = selectOne(e, "present")
				case "where":
					q.Where = []domain.Expr{e}
				case "having":
					q.Having = []domain.Expr{e}
				case "order":
					q.Order = []domain.Sort{{Expr: e}}
				case "joins":
					q.From.As = "o"
					q.Joins = []domain.Join{{As: "c", Source: domain.Source{Dataset: "cohorts"}, On: e}}
				}
				securityAnswer(t, securityFixture(), datasource.PostgreSQL, q, false, use)
			})
		}
	}
}

func TestSecuritySameFieldNameDoesNotMergeDeclarations(t *testing.T) {
	for _, deniedSide := range []string{"left", "right"} {
		t.Run(deniedSide, func(t *testing.T) {
			datasets := securityFixture()
			for _, slug := range []string{"left", "right"} {
				datasets[slug] = &domain.Dataset{Slug: slug, Schema: "public", Table: slug, Columns: []domain.DatasetColumn{{Name: "value", DataType: datasource.TypeNumber, Aggregatable: slug != deniedSide}}}
			}
			left := over("left", column("value"), "a")
			right := over("right", column("value"), "b")
			q := domain.Question{From: domain.Source{Query: &left, As: "l"}, Joins: []domain.Join{{As: "r", Source: domain.Source{Query: &right}, Kind: domain.JoinCross}}, Select: selectOne(call("sum", binary(domain.OpAdd, on("l", "a"), on("r", "b"))), "n")}
			securityAnswer(t, datasets, datasource.PostgreSQL, q, false, "select[0]")
		})
	}
}

func TestSecurityPrecedenceForBooleanAndDeclaredExpressions(t *testing.T) {
	datasets := securityFixture()
	datasets["orders"].Columns = append(datasets["orders"].Columns,
		domain.DatasetColumn{Name: "computed", Expression: "amount + 1", DataType: datasource.TypeNumber, Aggregatable: true},
		domain.DatasetColumn{Name: "computed_epoch", Expression: "epoch + 1000", DataType: datasource.TypeNumber, Temporal: true, Dimension: true, Format: []byte(`{"unit":"ms"}`)},
	)
	cases := []struct {
		name, contains string
		expr           domain.Expr
	}{
		{"declared_arithmetic", "(amount + 1) * 2", call("sum", binary(domain.OpMul, column("computed"), literal(datasource.TypeNumber, "2")))},
		{"right_association", "amount - (amount - 1)", call("sum", binary(domain.OpSub, column("amount"), binary(domain.OpSub, column("amount"), literal(datasource.TypeNumber, "1"))))},
		{"not_compared", "(NOT (status = 'x')) = true", binary(domain.OpEq, unary(domain.OpNot, binary(domain.OpEq, column("status"), literal(datasource.TypeText, "x"))), literal(datasource.TypeBoolean, "true"))},
		{"boolean_array_member", "(status = 'x') = ANY(tags)", call("array_contains", column("tags"), binary(domain.OpEq, column("status"), literal(datasource.TypeText, "x")))},
		{"computed_epoch", "to_timestamp((epoch + 1000) / 1000)", by("computed_epoch", domain.GrainMonth)},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			sql := securityAnswer(t, datasets, datasource.PostgreSQL, over("orders", one.expr, "n"), true, "")
			if !strings.Contains(sql, one.contains) {
				t.Fatalf("parentheses lost; expected %q in: %s", one.contains, sql)
			}
		})
	}
}
