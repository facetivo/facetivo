package data

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// A column declares what it holds. Give the fixture's time column that declaration.
func declaredWithZone(kind, zone string) map[string]*domain.Dataset {
	declared := fixture()
	orders := *declared["orders"]
	orders.Columns = append([]domain.DatasetColumn(nil), orders.Columns...)
	for i, col := range orders.Columns {
		if col.Name == "created_at" {
			col.Format = []byte(`{"kind":"` + kind + `","tz":"` + zone + `"}`)
			orders.Columns[i] = col
		}
	}
	declared["orders"] = &orders
	return declared
}

// The same moment, as a wall reading in another zone. An instant is shown; a wall time is first
// read in the zone it was written in.
func TestAtTimeZoneOnEveryEngine(t *testing.T) {
	cases := []struct {
		kind   string
		engine datasource.Engine
		want   string
	}{
		{"instant", datasource.PostgreSQL, `("created_at") AT TIME ZONE 'Asia/Shanghai'`},
		{"instant", datasource.MySQL, "convert_tz(`created_at`, 'UTC', 'Asia/Shanghai')"},
		{"instant", datasource.StarRocks, "convert_tz(`created_at`, 'UTC', 'Asia/Shanghai')"},
		{"instant", datasource.ClickHouse, `toTimeZone("created_at", 'Asia/Shanghai')`},
		{"wall", datasource.PostgreSQL, `("created_at") AT TIME ZONE 'UTC' AT TIME ZONE 'Asia/Shanghai'`},
		{"wall", datasource.ClickHouse, `toTimeZone(toDateTime("created_at", 'UTC'), 'Asia/Shanghai')`},
	}
	for _, one := range cases {
		parsed, err := sqlparse.Parse("select at_time_zone('Asia/Shanghai', created_at) as local from orders")
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		declared := declaredWithZone(one.kind, "UTC")
		question, err := sqlparse.ToQuestion(parsed, declared)
		if err != nil {
			t.Fatalf("refused by the question: %v", err)
		}
		got, fields := resolveWith(t, one.engine, declared, *question)
		if len(fields) > 0 {
			t.Fatalf("refused by the compiler: %v", fields)
		}
		if !strings.Contains(got, one.want) {
			t.Fatalf("%s %s: want %q in\n  %s", one.kind, one.engine, one.want, got)
		}
	}
}

// A bucket in a reader's zone moves the moment first, then cuts it.
func TestBucketInAZone(t *testing.T) {
	parsed, err := sqlparse.Parse("select date_trunc('day', created_at) as bucket from orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	declared := declaredWithZone("instant", "UTC")
	question, err := sqlparse.ToQuestion(parsed, declared)
	if err != nil {
		t.Fatalf("refused by the question: %v", err)
	}
	question.Select[0].Expr.Zone = "Asia/Shanghai"
	got, fields := resolveWith(t, datasource.PostgreSQL, declared, *question)
	if len(fields) > 0 {
		t.Fatalf("refused by the compiler: %v", fields)
	}
	if !strings.Contains(got, `date_trunc('day', ("created_at") AT TIME ZONE 'Asia/Shanghai')`) {
		t.Fatalf("the bucket is not in the reader's zone: %s", got)
	}
}

// A column that says what it holds is the only one that can be converted: anything else would be a
// guess about whether its values are instants or clock readings.
func TestRefusesAConversionWithoutADeclaration(t *testing.T) {
	parsed, err := sqlparse.Parse("select at_time_zone('Asia/Shanghai', created_at) as local from orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	declared := fixture()
	question, err := sqlparse.ToQuestion(parsed, declared)
	if err != nil {
		t.Fatalf("refused by the question: %v", err)
	}
	_, fields := resolveWith(t, datasource.PostgreSQL, declared, *question)
	joined := ""
	for _, message := range fields {
		joined += message + " "
	}
	if !strings.Contains(joined, "does not say whether") {
		t.Fatalf("want a refusal about the missing declaration, got %v", fields)
	}
}
