package verification

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/business/data/testquery"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func TestCalendarNumberGroupsAsDateTime(t *testing.T) {
	const sql = "SELECT DATE_TRUNC('hour', partition_time) AS bucket, COUNT(*) AS n FROM events " +
		"WHERE partition_time >= 2026120909 GROUP BY 1 ORDER BY bucket"
	for _, sample := range []struct {
		engine datasource.Engine
		bucket string
	}{
		{datasource.PostgreSQL, "date_trunc('hour', to_timestamp(CAST(partition_time AS TEXT) || '0000+00:00', 'YYYYMMDDHH24MISSTZH:TZM') AT TIME ZONE 'UTC')"},
		{datasource.MySQL, "date_format(str_to_date(concat(CAST(partition_time AS CHAR), '0000'), '%Y%m%d%H%i%s'), '%Y-%m-%d %H:00:00')"},
		{datasource.StarRocks, "date_trunc('hour', str_to_date(concat(CAST(partition_time AS STRING), '0000'), '%Y%m%d%H%i%s'))"},
		{datasource.Doris, "date_trunc('hour', str_to_date(concat(CAST(partition_time AS STRING), '0000'), '%Y%m%d%H%i%s'))"},
		{datasource.ClickHouse, "toStartOfHour(parseDateTimeOrNull(concat(toString(partition_time), '0000'), '%Y%m%d%H%i%S', 'Asia/Shanghai'))"},
	} {
		t.Run(string(sample.engine), func(t *testing.T) {
			sets := hourlyPartitions()
			query, err := sqlparse.Parse(sql)
			if err != nil {
				t.Fatal(err)
			}
			question, err := sqlparse.ToQuestion(query, sets)
			if err != nil {
				t.Fatal(err)
			}
			plan, fields := compiler.Bind(question, string(sample.engine), sets, false)
			if len(fields) != 0 {
				t.Fatal(fields)
			}
			if pick := plan.Select[0]; pick.Returns != datasource.TypeDateTime {
				t.Fatalf("bucket must be a datetime, got %+v", pick)
			}
			got, fields := compileNested(t, sample.engine, sql, sets)
			got = strings.NewReplacer("\"", "", "`", "").Replace(got)
			if len(fields) != 0 || !strings.Contains(got, sample.bucket+" AS bucket") ||
				!strings.Contains(got, "WHERE partition_time >= 2026120909 GROUP BY 1 ORDER BY bucket") {
				t.Fatalf("want datetime bucket %s and bare partition predicate, got %s, %v", sample.bucket, got, fields)
			}
		})
	}
}

func TestNumericCalendarUsesDeclaredZoneAfterProjection(t *testing.T) {
	sets := hourlyPartitions()
	for _, sql := range []string{
		"SELECT DATE_TRUNC('hour', partition_time) AS bucket FROM events",
		"SELECT DATE_TRUNC('hour', packed) AS bucket FROM (SELECT partition_time AS packed FROM events) e",
	} {
		t.Run(sql, func(t *testing.T) {
			query, err := sqlparse.Parse(sql)
			if err != nil {
				t.Fatal(err)
			}
			question, err := sqlparse.ToQuestion(query, sets)
			if err != nil {
				t.Fatal(err)
			}
			question.Select[0].Expr.Zone = "UTC"
			got, fields := testquery.Resolve(t, datasource.PostgreSQL, sets, *question)
			if len(fields) != 0 || !strings.Contains(got, "AT TIME ZONE 'Asia/Shanghai' AT TIME ZONE 'UTC'") {
				t.Fatalf("want a conversion from the stored clock to UTC, got %s, %v", got, fields)
			}
		})
	}
}
