package verification

import (
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/business/data/testquery"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func hourlyPartitions() map[string]*domain.Dataset {
	return map[string]*domain.Dataset{"events": {
		ID: "events", Slug: "events", Kind: domain.DatasetPhysical, DataSourceID: "one", DomainID: testquery.DomainID,
		Schema: "warehouse", Table: "events",
		Columns: []domain.DatasetColumn{{
			Name: "partition_time", DataType: datasource.TypeNumber, NativeType: "BIGINT",
			Temporal: true, Dimension: true, Filterable: true,
			Format: []byte(`{"kind":"layout","layout":"2006010215","tz":"Asia/Shanghai"}`),
		}},
	}}
}

func TestBigIntHourlyPartitionPredicates(t *testing.T) {
	for _, c := range []struct {
		where   string
		want    string
		refusal string
	}{
		{where: "partition_time >= 2026120909", want: "partition_time >= 2026120909"},
		{where: "partition_time >= '2026120909'", want: "partition_time >= 2026120909"},
		{where: "'2026120909' <= partition_time", want: "2026120909 <= partition_time"},
		{where: "partition_time IN ('2026120909', TIMESTAMP '2026-12-09 10:00:00')", want: "partition_time IN (2026120909, 2026120910)"},
		{where: "partition_time NOT IN ('2026120909')", want: "partition_time NOT IN (2026120909)"},
		{where: "partition_time >= TIMESTAMP '2026-12-09T01:00:00Z'", want: "partition_time >= 2026120909"},
		{where: "partition_time >= TIMESTAMP '2026-12-09 01:00:00+00:00'", want: "partition_time >= 2026120909"},
		{where: "partition_time >= CAST('2026-12-09 15:00:00+14:00' AS TIMESTAMP)", want: "partition_time >= 2026120909"},
		{where: "partition_time >= TIMESTAMP '2026-12-09 15:00:00+14:01'", refusal: "not a valid datetime literal"},
		{where: "partition_time >= TIMESTAMP '2026-12-09 09:00:00+08:60'", refusal: "not a valid datetime literal"},
		{where: "partition_time = DATE '2026-12-09'", want: "partition_time = 2026120900"},
		{where: "CAST('2026-12-09' AS DATE) <= partition_time", want: "2026120900 <= partition_time"},
		{where: "partition_time = CAST(' 2026-12-09 ' AS DATE)", want: "partition_time = 2026120900"},
		{where: "partition_time = CAST(DATE '2026-12-09' AS TIMESTAMP)", want: "partition_time = 2026120900"},
		{where: "partition_time = CAST(TIMESTAMP '2026-12-09 01:00:00+08:00' AS DATE)", want: "partition_time = 2026120900"},
		{where: "partition_time = CAST(TIMESTAMP '2026-12-09 99:00:00' AS DATE)", refusal: "not a valid datetime literal"},
		{where: "partition_time = TIMESTAMP '2026-12-09 09:00:00.0000000001+08:00'", refusal: "not a valid datetime literal"},
		{where: "partition_time IN (CAST('2026-12-09' AS DATE), CAST('2026-12-09 09:00:00' AS TIMESTAMP))", want: "partition_time IN (2026120900, 2026120909)"},
		{where: "partition_time BETWEEN CAST('2026-12-09' AS DATE) AND CAST('2026-12-10' AS DATE)", want: "partition_time >= 2026120900 AND partition_time <= 2026121000"},
		{where: "partition_time >= CAST('2026-12-09 09:30:00' AS TIMESTAMP)", refusal: "cannot be represented"},
		{where: "partition_time >= CAST('2026-02-29' AS DATE)", refusal: "not a valid date literal"},
		{where: "partition_time >= CAST(partition_time AS DATE)", refusal: "use a typed date"},
		{where: "partition_time >= TIME '09:00:00'", refusal: "time-of-day"},
		{where: "partition_time >= TIMESTAMP '2026-12-09 09:30:00'", refusal: "cannot be represented"},
		{where: "partition_time = '2026120924'", refusal: "2006010215"},
		{where: "partition_time IN ('2026023009')", refusal: "2006010215"},
		{where: "partition_time = '2026-12-09 09:00:00'", refusal: "2006010215"},
	} {
		t.Run(c.where, func(t *testing.T) {
			for _, engine := range []datasource.Engine{datasource.MySQL, datasource.PostgreSQL, datasource.StarRocks, datasource.ClickHouse} {
				sql, fields := compileNested(t, engine, "SELECT partition_time FROM events WHERE "+c.where, hourlyPartitions())
				if c.refusal != "" {
					if !strings.Contains(strings.Join(mapValues(fields), "\n"), c.refusal) {
						t.Fatalf("%s: want %q, got %q, %v", engine, c.refusal, sql, fields)
					}
				} else if len(fields) != 0 || !strings.Contains(testquery.Unquoted(sql), c.want) {
					t.Fatalf("%s: want bare partition predicate %q, got %q, %v", engine, c.want, sql, fields)
				}
			}
		})
	}
}

func TestEpochRangeUsesExplicitTemporalConstants(t *testing.T) {
	items := hourlyPartitions()
	items["events"].Columns[0].Format = []byte(`{"kind":"epoch","unit":"ms","tz":"Asia/Shanghai"}`)
	const prefix = "SELECT partition_time FROM events WHERE partition_time >= "
	for _, engine := range []datasource.Engine{datasource.MySQL, datasource.PostgreSQL, datasource.StarRocks, datasource.ClickHouse} {
		for _, predicate := range []string{
			"DATE '2026-07-01' AND partition_time < TIMESTAMP '2026-08-01 00:00:00.123'",
			"CAST('2026-07-01' AS DATE) AND partition_time < CAST('2026-08-01 00:00:00.123' AS TIMESTAMP)",
			"CAST(CAST('2026-07-01' AS DATE) AS TIMESTAMP) AND partition_time < CAST(' 2026-08-01 00:00:00.123 ' AS TIMESTAMP)",
			"TIMESTAMP '2026-06-30 16:00:00+00:00' AND partition_time < TIMESTAMP '2026-07-31 11:00:00.123-05:00'",
		} {
			sql, fields := compileNested(t, engine, prefix+predicate, items)
			if len(fields) != 0 || !strings.Contains(testquery.Unquoted(sql), "partition_time >= 1782835200000 AND partition_time < 1785513600123") {
				t.Fatalf("%s: %s produced %q, %v", engine, predicate, sql, fields)
			}
		}
		_, fields := compileNested(t, engine, prefix+"'2026-07-01' AND partition_time < '2026-08-01'", items)
		if !strings.Contains(fields["where[0]"], "use a typed date") || !strings.Contains(fields["where[1]"], "use a typed date") {
			t.Fatalf("%s: expected two untyped boundary errors, got %v", engine, fields)
		}
		_, fields = compileNested(t, engine, prefix+"CAST('2026-07-01 00:00:00.0001+08:00' AS TIMESTAMP)", items)
		if !strings.Contains(fields["where[0]"], "cannot be represented") {
			t.Fatalf("%s: sub-millisecond boundary lost precision: %v", engine, fields)
		}
	}
}

func TestBigIntHourlyPartitionRoutesWithStorageValue(t *testing.T) {
	for _, literal := range []string{"2026120909", "'2026120909'", "TIMESTAMP '2026-12-09 09:00:00'", "CAST('2026-12-09 09:00:00' AS TIMESTAMP)"} {
		t.Run(literal, func(t *testing.T) {
			items := hourlyPartitions()
			items["events"].ShardKeys = []string{"partition_time"}
			items["events"].ShardRoute = &domain.DatasetShardRoute{}
			ast, err := sqlparse.Parse("SELECT partition_time FROM events WHERE partition_time = " + literal)
			if err != nil {
				t.Fatal(err)
			}
			q, err := sqlparse.ToQuestion(ast, items)
			if err != nil {
				t.Fatal(err)
			}
			var key *queryplan.Expr
			plan, fields := compiler.BindRouted(q, string(datasource.PostgreSQL), items, false,
				func(_ *domain.Dataset, keys map[string]*queryplan.Expr, _ compiler.ShardMerge) (queryplan.Base[*queryplan.Expr], error) {
					key = keys["partition_time"]
					return queryplan.Base[*queryplan.Expr]{Table: "events_shard"}, nil
				})
			if len(fields) != 0 || key == nil || key.Op != queryplan.Literal || key.Type != datasource.TypeNumber ||
				key.Value != "2026120909" || plan.From.Table != "events_shard" {
				t.Fatalf("routed to %q with key %+v and errors %v", plan.From.Table, key, fields)
			}
		})
	}
}

func TestBigIntHourPartitionFoldsCalendarClock(t *testing.T) {
	written, _ := dialect.For(datasource.PostgreSQL)
	now := time.Date(2026, 12, 9, 17, 27, 0, 0, time.UTC) // Thursday at 01:27 in the storage zone.
	for _, one := range []struct {
		expr, want string
	}{
		{"date_trunc('day', now())", "2026121000"},
		{"date_trunc('week', now())", "2026120700"},
		{"date_trunc('month', now())", "2026120100"},
		{"date_trunc('day', date_sub('hour', 2, now()))", "2026120900"},
		{"date_sub('hour', 2, date_trunc('day', now()))", "2026120922"},
		{"to_date(now())", "2026121000"},
	} {
		t.Run(one.expr, func(t *testing.T) {
			items := hourlyPartitions()
			ast, err := sqlparse.Parse("SELECT partition_time FROM events WHERE partition_time >= " + one.expr)
			if err != nil {
				t.Fatal(err)
			}
			q, err := sqlparse.ToQuestion(ast, items)
			if err != nil {
				t.Fatal(err)
			}
			plan, fields := compiler.Bind(q, written.Name, items, false)
			if len(fields) != 0 {
				t.Fatal(fields)
			}
			if fields := queryplan.RewriteTime(plan, now); len(fields) != 0 {
				t.Fatal(fields)
			}
			asked, fields := dialect.Lower(plan, written)
			sql, err := dialect.Render(asked, written)
			if len(fields) != 0 || err != nil || !strings.Contains(testquery.Unquoted(sql), "partition_time >= "+one.want) {
				t.Fatalf("want boundary %s, got %q, %v, %v", one.want, sql, fields, err)
			}
		})
	}
}
