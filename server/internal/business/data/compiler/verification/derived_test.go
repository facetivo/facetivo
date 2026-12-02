package verification

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func TestADerivedValueIsADeclaredColumn(t *testing.T) {
	orders := &domain.Dataset{
		Slug: "orders", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "orders",
		Columns: []domain.DatasetColumn{
			{Name: "amount", DataType: datasource.TypeNumber, Filterable: true, Aggregatable: true},
			{
				Name: "size", DataType: datasource.TypeText,
				Expression: "CASE WHEN amount > 5 THEN 'big' ELSE 'small' END",
				Dimension:  true, Filterable: true,
			},
		},
	}
	datasets := map[string]*domain.Dataset{"orders": orders}

	bucketed := func() domain.Expr {
		otherwise := literal(datasource.TypeText, "small")
		expression := whens(domain.When{
			Cond: binary(domain.OpGt, column("amount"), literal(datasource.TypeNumber, "5")),
			Then: literal(datasource.TypeText, "big"),
		})
		expression.Else = &otherwise
		return expression
	}

	t.Run("a case over a quantity is refused", func(t *testing.T) {
		_, fields := testquery.Resolve(t, datasource.PostgreSQL, datasets,
			over("orders", bucketed(), "size"))
		if !strings.Contains(fields["select[0]"], "not a dimension") {
			t.Errorf("got %v", fields)
		}
	})

	t.Run("the declared column is the same shape", func(t *testing.T) {
		statement, fields := testquery.Resolve(t, datasource.PostgreSQL, datasets,
			over("orders", column("size"), "size"))
		if len(fields) > 0 {
			t.Fatalf("refused: %v", fields)
		}
		statement = testquery.Unquoted(statement)
		if !strings.Contains(statement, "CASE WHEN amount > 5 THEN 'big' ELSE 'small' END AS size") {
			t.Errorf("got %s", statement)
		}
	})

	t.Run("and it can be narrowed and sorted like any label", func(t *testing.T) {
		statement, fields := testquery.Resolve(t, datasource.PostgreSQL, datasets, domain.Question{
			Select: []domain.Select{
				{Expr: column("size"), Key: "size"},
				{Expr: call("count"), Key: "n"},
			},
			From:  domain.Source{Dataset: "orders"},
			Group: []int{1},
			Where: []domain.Expr{binary(domain.OpEq, column("size"), literal(datasource.TypeText, "big"))},
			Order: []domain.Sort{{Expr: column("size")}},
		})
		if len(fields) > 0 {
			t.Fatalf("refused: %v", fields)
		}
		statement = testquery.Unquoted(statement)
		if !strings.Contains(statement, "GROUP BY 1") ||
			!strings.Contains(statement, "WHERE (CASE WHEN amount > 5 THEN 'big' ELSE 'small' END) = 'big'") {
			t.Errorf("got %s", statement)
		}
	})
}

// --- names that are words ---------------------------------------------------------------------

// TestIdentifiersAreQuoted is a bug a real engine found: a measure called `groups` is a keyword in
// StarRocks, and a statement that writes it bare is a statement that does not run — the dataset is
// saved, described, and then refuses every question that names it. So every identifier the platform
// writes is quoted, and this is the test that notices when one is not: it exercises each place a
// name can appear, on both of the two quoting styles.
func TestIdentifiersAreQuoted(t *testing.T) {
	// `groups` is reserved in StarRocks; nothing about it is special to this platform, which is the
	// point — a name is a name.
	reserved := func(name string) domain.DatasetColumn {
		return domain.DatasetColumn{Name: name, DataType: "text", Dimension: true, Filterable: true}
	}
	datasets := map[string]*domain.Dataset{
		"grid": {
			Slug: "grid", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "orders",
			Columns: []domain.DatasetColumn{reserved("groups"), reserved("id")},
		},
		"elsewhere": {
			Slug: "elsewhere", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "cohorts",
			Columns: []domain.DatasetColumn{reserved("groups")},
		},
	}

	question := domain.Question{
		Select: []domain.Select{
			{Expr: column("groups"), Key: "groups"},
			{Expr: on("c", "groups"), Key: "joined"},
		},
		From: domain.Source{Dataset: "grid", As: "o"},
		Joins: []domain.Join{{
			As: "c",
			Source: domain.Source{Query: &domain.Question{
				Select: selectOne(column("groups"), "groups"),
				From:   domain.Source{Dataset: "elsewhere"},
				Group:  []int{1},
			}},
			On: binary(domain.OpEq, on("o", "groups"), on("c", "groups")),
		}},
		Where: []domain.Expr{binary(domain.OpEq, on("o", "groups"), literal(datasource.TypeText, "x"))},
		Group: []int{1, 2},
		Order: []domain.Sort{{Expr: column("groups")}},
	}

	// The same name with no source alias: one table is the ordinary shape, and a column written bare
	// is a column a keyword can collide with.
	single := domain.Question{
		Select: []domain.Select{{Expr: column("groups"), Key: "groups"}},
		From:   domain.Source{Dataset: "grid"},
		Order:  []domain.Sort{{Expr: column("groups")}},
	}

	// Both spellings, and each engine's own: what a quote is belongs to the dialect, which is why the
	// expectation is written as the pair rather than as one statement with two substitutions.
	styles := []struct {
		engine datasource.Engine
		wrap   func(string) string
	}{
		{datasource.PostgreSQL, func(name string) string { return `"` + name + `"` }},
		{datasource.ClickHouse, func(name string) string { return `"` + name + `"` }},
		{datasource.StarRocks, func(name string) string { return "`" + name + "`" }},
		{datasource.MySQL, func(name string) string { return "`" + name + "`" }},
	}
	for _, style := range styles {
		t.Run(string(style.engine), func(t *testing.T) {
			statement, fields := testquery.Resolve(t, style.engine, datasets, question)
			if len(fields) > 0 {
				t.Fatalf("refused: %v", fields)
			}
			q := style.wrap
			wanted := map[string]string{
				"the table and its schema": q("public") + "." + q("orders"),
				"this question's source":   "AS " + q("o"),
				"the joined answer":        "AS " + q("c"),
				"a column of this source":  q("o") + "." + q("groups"),
				"a column of the join":     q("c") + "." + q("groups"),
				"the select alias":         "AS " + q("groups"),
				"the joined alias":         "AS " + q("joined"),
				"the join condition":       q("o") + "." + q("groups") + " = " + q("c") + "." + q("groups"),
				"an order by a selection":  "ORDER BY " + q("groups"),
			}
			for what, want := range wanted {
				if !strings.Contains(statement, want) {
					t.Errorf("%s is not quoted: no %q in\n  %s", what, want, statement)
				}
			}

			alone, fields := testquery.Resolve(t, style.engine, datasets, single)
			if len(fields) > 0 {
				t.Fatalf("refused: %v", fields)
			}
			if want := q("groups") + " AS " + q("groups"); !strings.Contains(alone, want) {
				t.Errorf("a column of a source with no name is not quoted: no %q in\n  %s", want, alone)
			}
			if want := "FROM " + q("public") + "." + q("orders"); !strings.Contains(alone, want) {
				t.Errorf("the table alone is not quoted: no %q in\n  %s", want, alone)
			}
		})
	}
}

// A map is opaque: only a lookup by key or the number of entries may reach a result. The lookup's
// key literal is written in the normalised key kind, and its result carries the value kind, so a
// numeric map may be summed while a text map may be shown.
func TestMapLookupAndSize(t *testing.T) {
	lookup := call("element_at", column("metrics"), literal(datasource.TypeText, "impressions"))
	if got := statementOn(t, datasource.StarRocks,
		over("orders", call("sum", lookup), "v")); !strings.Contains(got, "sum(element_at(metrics, 'impressions'))") {
		t.Errorf("numeric lookup = %s, want the sum of element_at", got)
	}
	if got := statementOn(t, datasource.Doris,
		over("orders", call("map_size", column("metrics")), "n")); !strings.Contains(got, "map_size(metrics)") {
		t.Errorf("map size = %s, want map_size(metrics)", got)
	}
	if got := statementOn(t, datasource.StarRocks,
		over("orders", call("element_at", column("labels"), literal(datasource.TypeText, "name")), "v")); !strings.Contains(got, "element_at(labels, 'name')") {
		t.Errorf("text lookup = %s, want element_at(labels, 'name')", got)
	}

	// The whole map is never an answer, and a key written in the wrong kind is not a lookup.
	fields := refusal(t, over("orders", column("metrics"), "v"))
	if !strings.Contains(strings.Join(mapValues(fields), " "), "opaque") {
		t.Errorf("showing a whole map was refused for another reason: %v", fields)
	}
	for _, question := range []domain.Question{
		over("orders", call("element_at", column("metrics"), literal(datasource.TypeNumber, "1")), "v"),
		over("orders", call("element_at", column("amount"), literal(datasource.TypeText, "x")), "v"),
		over("orders", call("map_size", column("amount")), "n"),
	} {
		if fields := refusal(t, question); !strings.Contains(strings.Join(mapValues(fields), " "), "incompatible") {
			t.Errorf("want an incompatible-argument refusal, got %v", fields)
		}
	}
	// Postgres has no MAP: the question must say so rather than emit a function it cannot run.
	if fields := refusal(t, over("orders", call("map_size", column("metrics")), "n")); !strings.Contains(strings.Join(mapValues(fields), " "), "cannot write") {
		t.Errorf("a map on Postgres was refused for another reason: %v", fields)
	}
}

func mapValues(fields map[string]string) []string {
	out := make([]string, 0, len(fields))
	for _, one := range fields {
		out = append(out, one)
	}
	return out
}

// Listing a map's keys is its own permission: the column must say so, and a lookup by value does not
// imply it. The names are what was authorized, so no other flag is consulted.
func TestMapKeysAreTheirOwnPermission(t *testing.T) {
	if got := statementOn(t, datasource.StarRocks,
		over("orders", call("map_keys", column("labels")), "k")); !strings.Contains(got, "map_keys(labels)") {
		t.Errorf("map_keys = %s, want map_keys(labels)", got)
	}
	if got := statementOn(t, datasource.Doris,
		over("orders", call("map_keys", column("labels")), "k")); !strings.Contains(got, "map_keys(labels)") {
		t.Errorf("map_keys on Doris = %s", got)
	}

	// metrics is a map too, but nobody said its keys may be listed.
	if fields := refusal(t, over("orders", call("map_keys", column("metrics")), "k")); !strings.Contains(
		strings.Join(mapValues(fields), " "), "does not allow its keys") {
		t.Errorf("want a keys refusal, got %v", fields)
	}
	// A non-map has no keys, and Postgres cannot write the function at all.
	if fields := refusal(t, over("orders", call("map_keys", column("amount")), "k")); !strings.Contains(
		strings.Join(mapValues(fields), " "), "incompatible") {
		t.Errorf("want an incompatible-argument refusal, got %v", fields)
	}
	if fields := refusal(t, over("orders", call("map_keys", column("labels")), "k")); !strings.Contains(
		strings.Join(mapValues(fields), " "), "cannot write") {
		t.Errorf("want a cannot-write refusal on Postgres, got %v", fields)
	}
}

// Sampling and bucketing need a remainder and a direction, not a rounding that depends on the
// boundary: `mod` is the same question as `%`, and `trunc` cuts toward zero where `round` decides.
func TestRemainderAndTruncation(t *testing.T) {
	sampled := over("orders", column("status"), "status")
	sampled.Where = []domain.Expr{binary(domain.OpEq, binary(domain.OpMod, column("amount"), literal(datasource.TypeNumber, "100")), literal(datasource.TypeNumber, "0"))}
	if got := statementOn(t, datasource.StarRocks, sampled); !strings.Contains(got, "amount % 100 = 0") {
		t.Errorf("sampling = %s, want amount %% 100 = 0", got)
	}

	truncated := over("orders", column("status"), "status")
	truncated.Where = []domain.Expr{binary(domain.OpEq, call("trunc", column("amount")), literal(datasource.TypeNumber, "0"))}
	if got := statementOn(t, datasource.StarRocks, truncated); !strings.Contains(got, "truncate(amount, 0) = 0") {
		t.Errorf("trunc on StarRocks = %s, want truncate(amount, 0)", got)
	}
	if got := statementOn(t, datasource.PostgreSQL, truncated); !strings.Contains(got, "trunc(amount) = 0") {
		t.Errorf("trunc on PostgreSQL = %s, want trunc(amount)", got)
	}

	bucketed := over("orders", column("status"), "status")
	bucketed.Where = []domain.Expr{binary(domain.OpGte, call("floor", column("amount")), literal(datasource.TypeNumber, "0"))}
	if got := statementOn(t, datasource.PostgreSQL, bucketed); !strings.Contains(got, "floor(amount) >= 0") {
		t.Errorf("floor = %s, want floor(amount) >= 0", got)
	}

	// A remainder takes two numbers; a floor takes one, and one that is a number.
	expects(t, over("orders", binary(domain.OpMod, column("status"), literal(datasource.TypeNumber, "2")), "m"), "select[0]", "arithmetic requires two numbers")
	expects(t, over("orders", call("floor", column("amount"), literal(datasource.TypeNumber, "1")), "f"), "select[0]", "takes 1 argument")
	expects(t, over("orders", call("floor", column("status")), "f"), "select[0]", "incompatible")
	// There is no mod function: a remainder is the operator, and a function form is refused by name.
	expects(t, over("orders", call("mod", column("amount"), literal(datasource.TypeNumber, "2")), "m"),
		"select[0]", "is not a function this build knows")
}

// A cohort join asks two sets whether they share anybody. Before this the only question a condition
// could put to a bitmap was membership of one value, so a cohort could be tested against a person but
// never against another cohort.
func TestASetJoinTestsTwoCohortsAgainstEachOther(t *testing.T) {
	sets := map[string]*domain.Dataset{
		"orders": {
			Slug: "orders", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "orders",
			Columns: []domain.DatasetColumn{
				{Name: "uid", DataType: datasource.TypeNumber, Dimension: true, Filterable: true},
			},
		},
		"cohorts": {
			Slug: "cohorts", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "cohorts",
			Columns: []domain.DatasetColumn{
				{Name: "bits", DataType: datasource.TypeBitmap, Filterable: true, Aggregatable: true},
			},
		},
		"segments": {
			Slug: "segments", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "segments",
			Columns: []domain.DatasetColumn{
				{Name: "bits", DataType: datasource.TypeBitmap, Filterable: true, Aggregatable: true},
			},
		},
	}
	question := domain.Question{
		From:   domain.Source{Dataset: "cohorts", As: "c"},
		Select: selectOne(call("bitmap_count", column("bits")), "n"),
		Joins: []domain.Join{{
			As: "s", Source: domain.Source{Dataset: "segments"},
			On: call("bitmap_intersects", on("c", "bits"), on("s", "bits")),
		}},
	}
	sql, fields := testquery.Resolve(t, datasource.StarRocks, sets, question)
	if len(fields) != 0 {
		t.Fatalf("a cohort join was refused: %v", fields)
	}
	if !strings.Contains(sql, "bitmap_count(bitmap_and(`c`.`bits`, `s`.`bits`)) > 0") {
		t.Errorf("join condition = %s", sql)
	}
	if !strings.Contains(sql, "bitmap_count(`c`.`bits`)") {
		t.Errorf("the size of the set is missing: %s", sql)
	}
}

// How many people two cohorts share: the size of an intersection belongs in the answer, and it is
// read off both sides by name because a measure speaks for one dataset and a join has two. Counting
// the intersection asks for no declaration: the number of people is not a value of any of them.
func TestTheSizeOfAnIntersectionIsAnAnswer(t *testing.T) {
	sets := map[string]*domain.Dataset{
		"age": {
			Slug: "age", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "age", ID: "age-id",
			Columns: []domain.DatasetColumn{
				{Name: "user_bitmap", DataType: datasource.TypeBitmap},
			},
		},
		"gender": {
			Slug: "gender", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "gender", ID: "gender-id",
			Columns: []domain.DatasetColumn{
				{Name: "user_bitmap", DataType: datasource.TypeBitmap},
			},
		},
	}
	question := domain.Question{
		From: domain.Source{Dataset: "age", As: "a"},
		Select: selectOne(call("bitmap_count",
			call("bitmap_and", on("a", "user_bitmap"), on("b", "user_bitmap"))), "people"),
		Joins: []domain.Join{{
			As: "b", Source: domain.Source{Dataset: "gender"},
			On: call("bitmap_intersects", on("a", "user_bitmap"), on("b", "user_bitmap")),
		}},
	}
	sql, fields := testquery.Resolve(t, datasource.StarRocks, sets, question)
	if len(fields) != 0 {
		t.Fatalf("the size of an intersection was refused: %v", fields)
	}
	if !strings.Contains(sql, "bitmap_count(bitmap_and(`a`.`user_bitmap`, `b`.`user_bitmap`))") {
		t.Errorf("sql = %s", sql)
	}

	// The same join written as a count compared with zero: a countable set is a comparable one, so
	// this is the same condition spelled the long way, and it is allowed.
	counted := question
	counted.Joins = []domain.Join{{
		As: "b", Source: domain.Source{Dataset: "gender"},
		On: binary(domain.OpGt,
			call("bitmap_intersect_count", on("a", "user_bitmap"), on("b", "user_bitmap")),
			literal(datasource.TypeNumber, "0")),
	}}
	if _, fields := testquery.Resolve(t, datasource.StarRocks, sets, counted); len(fields) != 0 {
		t.Fatalf("a counted intersection was refused as a condition: %v", fields)
	}
}

// The intersection has a size as well as a truth value, and a set that declares itself countable may
// be asked for it.
func TestASetCountsItsOwnSize(t *testing.T) {
	sets := map[string]*domain.Dataset{
		"cohorts": {
			Slug: "cohorts", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "cohorts",
			Columns: []domain.DatasetColumn{
				{Name: "bits", DataType: datasource.TypeBitmap, Filterable: true, Aggregatable: true},
			},
		},
	}
	question := func(expression domain.Expr) domain.Question {
		return domain.Question{
			From:   domain.Source{Dataset: "cohorts"},
			Select: selectOne(expression, "n"),
		}
	}
	if sql, fields := testquery.Resolve(t, datasource.StarRocks, sets, question(call("bitmap_count", column("bits")))); len(fields) != 0 {
		t.Fatalf("a countable set refused its own size: %v", fields)
	} else if !strings.Contains(sql, "bitmap_count(`bits`)") {
		t.Errorf("sql = %s", sql)
	}
	// The size of an intersection of a set with itself is still a size.
	if _, fields := testquery.Resolve(t, datasource.StarRocks, sets,
		question(call("bitmap_intersect_count", column("bits"), column("bits")))); len(fields) != 0 {
		t.Fatalf("an intersection count was refused: %v", fields)
	}
	// A sum over a set is not a statistic it has.
	if _, fields := testquery.Resolve(t, datasource.StarRocks, sets, question(call("sum", column("bits")))); len(fields) == 0 {
		t.Error("sum over a bitmap was allowed")
	}
}

// A ratio with a zero denominator is the reason nullif exists: the statement has to compile, and
// what comes back is the first argument's own type.
func TestNullifKeepsTheLeftHandType(t *testing.T) {
	sets := map[string]*domain.Dataset{
		"orders": {
			Slug: "orders", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "orders", ID: "orders-id",
			Columns: []domain.DatasetColumn{
				{Name: "spend", DataType: datasource.TypeNumber, Aggregatable: true},
				{Name: "users", DataType: datasource.TypeNumber, Aggregatable: true},
			},
		},
	}
	question := domain.Question{
		From: domain.Source{Dataset: "orders"},
		Select: selectOne(binary(domain.OpDiv, call("sum", column("spend")),
			call("nullif", call("sum", column("users")), literal(datasource.TypeNumber, "0"))), "per_user"),
	}
	sql, fields := testquery.Resolve(t, datasource.PostgreSQL, sets, question)
	if len(fields) != 0 {
		t.Fatalf("nullif was refused: %v", fields)
	}
	if !strings.Contains(sql, "nullif(sum(") {
		t.Fatalf("nullif did not survive: %s", sql)
	}
}
