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
		{where: "partition_time = DATE '2026-12-09'", want: "partition_time = 2026120900"},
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

func TestBigIntHourlyPartitionRoutesWithStorageValue(t *testing.T) {
	for _, literal := range []string{"2026120909", "'2026120909'", "TIMESTAMP '2026-12-09 09:00:00'"} {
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
