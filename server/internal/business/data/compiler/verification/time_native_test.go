package verification

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func TestNativeTimeStoredRepresentations(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with local datasource test containers running")
	}
	for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks, datasource.ClickHouse} {
		t.Run(string(engine), func(t *testing.T) {
			d, _ := dialect.For(engine)
			item := nativeTimeFixture(d)
			now := time.Date(2026, 12, 9, 3, 27, 0, 0, time.UTC)
			type nativeTimeCase struct{ name, sql, want, zone string }
			tests := []nativeTimeCase{
				{"numeric hour buckets and range", "SELECT date_trunc('hour', partition_time) AS bucket, count(*) AS n FROM events " +
					"WHERE partition_time >= DATE '2026-12-08' AND partition_time < DATE '2026-12-09' GROUP BY 1 ORDER BY bucket",
					"2026-12-08 02:00:00|1\n2026-12-08 03:00:00|2", ""},
				{"numeric buckets in another timezone", "SELECT date_trunc('hour', partition_time) AS bucket, count(*) AS n FROM events " +
					"WHERE partition_time >= DATE '2026-12-08' AND partition_time < DATE '2026-12-09' GROUP BY 1 ORDER BY bucket",
					"2026-12-08 07:00:00|1\n2026-12-08 08:00:00|2", "Asia/Kathmandu"},
				{"numeric hour relative", "SELECT id FROM events WHERE partition_time >= date_sub('hour', 24, now()) ORDER BY id", "2\n3\n4", ""},
				{"numeric stored value", "SELECT id FROM events WHERE partition_time IN ('2026120802', 2026120903) ORDER BY id", "1\n4", ""},
				{"numeric date casts", "SELECT id FROM events WHERE partition_time >= CAST('2026-12-08' AS DATE) AND partition_time < CAST('2026-12-09' AS DATE) ORDER BY id", "1\n2\n3", ""},
				{"nested temporal casts", "SELECT id FROM events WHERE epoch_ms >= CAST(CAST(' 2026-12-08 ' AS DATE) AS TIMESTAMP) AND epoch_ms < CAST(TIMESTAMP '2026-12-09 01:00:00+08:00' AS DATE) ORDER BY id", "1\n2\n3", ""},
				{"text timestamp cast", "SELECT id FROM events WHERE text_time = CAST('2026-12-08 03:00:00' AS TIMESTAMP) ORDER BY id", "2", ""},
				{"epoch millisecond range", "SELECT id FROM events WHERE epoch_ms >= CAST('2026-12-08 03:00:00' AS TIMESTAMP) AND epoch_ms < TIMESTAMP '2026-12-08 11:30:00+08:00' ORDER BY id", "2", ""},
				{"text layout relative", "SELECT id FROM events WHERE text_time >= date_sub('hour', 24, now()) ORDER BY id", "3\n4", ""},
				{"epoch seconds relative", "SELECT id FROM events WHERE epoch_s >= date_sub('hour', 24, now()) ORDER BY id", "3\n4", ""},
				{"epoch milliseconds relative", "SELECT id FROM events WHERE epoch_ms >= date_sub('hour', 24, now()) ORDER BY id", "3\n4", ""},
				{"epoch microseconds fixed", "SELECT id FROM events WHERE epoch_us >= TIMESTAMP '2026-12-08 03:01:00' ORDER BY id", "3\n4", ""},
				{"epoch nanoseconds fixed", "SELECT id FROM events WHERE epoch_ns >= TIMESTAMP '2026-12-08 03:01:00' ORDER BY id", "3\n4", ""},
				{"native date fixed", "SELECT id FROM events WHERE event_date = DATE '2026-12-09' ORDER BY id", "4", ""},
				{"time constant", "SELECT id FROM events WHERE TIME '03:00:00' = CAST('03:00:00' AS TIME) ORDER BY id LIMIT 1", "1", ""},
				{"time extracted from timestamp", "SELECT id FROM events WHERE TIME '03:00:00.125' = CAST(TIMESTAMP '2026-12-08 03:00:00.125' AS TIME) ORDER BY id LIMIT 1", "1", ""},
				{"time fractional ordering", "SELECT id FROM events WHERE TIME '03:00:00.125' > TIME '03:00:00.124' AND TIME '03:00:00' = TIME '03:00:00.000' ORDER BY id LIMIT 1", "1", ""},
				{"native timestamp cast", "SELECT id FROM events WHERE event_datetime < CAST('2026-12-08 03:00:00.001' AS TIMESTAMP) ORDER BY id", "1\n2", ""},
				{"native datetime with offset", "SELECT id FROM events WHERE event_datetime = TIMESTAMP '2026-12-08 11:00:00+08:00' ORDER BY id", "2", "Asia/Kathmandu"},
				{"native fractional boundary", "SELECT id FROM events WHERE event_datetime < TIMESTAMP '2026-12-08 03:00:00.001' ORDER BY id", "1\n2", ""},
				{"equal instants in different zones", "SELECT id FROM events WHERE TIMESTAMP '2026-12-08 11:00:00+08:00' = TIMESTAMP '2026-12-07 22:00:00-05:00' ORDER BY id", "1\n2\n3\n4", ""},
				{"native datetime relative", "SELECT id FROM events WHERE event_datetime >= date_sub('hour', 24, now()) ORDER BY id", "3\n4", ""},
				{"epoch milliseconds buckets in another timezone", "SELECT date_trunc('hour', epoch_ms) AS bucket, count(*) AS n FROM events " +
					"GROUP BY 1 ORDER BY bucket", "2026-12-08 08:00:00|2\n2026-12-08 09:00:00|1\n2026-12-09 08:00:00|1", "Asia/Kathmandu"},
				{"epoch nanosecond just before the next hour", "SELECT date_trunc('hour', last_nanosecond) AS bucket FROM events LIMIT 1",
					"2026-12-08 10:00:00", "Asia/Shanghai"},
				{"default timezone resolves a boundary nanosecond in the previous hour", "SELECT date_trunc('hour', last_nanosecond) AS bucket FROM events LIMIT 1",
					"2026-12-08 02:00:00", ""},
				{"epoch instant after 2038", "SELECT date_trunc('hour', future_epoch_ms) AS bucket FROM events LIMIT 1",
					"2040-10-26 04:00:00", "Asia/Kathmandu"},
			}
			if engine == datasource.PostgreSQL {
				tests = append(tests, nativeTimeCase{
					"negative fractional epoch", "SELECT CAST(date_trunc('second', negative_epoch_ms) AS timestamp) AS bucket FROM events LIMIT 1",
					"1969-12-31 23:59:59", "",
				})
			}
			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					ast, err := sqlparse.Parse(test.sql)
					if err != nil {
						t.Fatal(err)
					}
					datasets := map[string]*domain.Dataset{item.Slug: item}
					question, err := sqlparse.ToQuestion(ast, datasets)
					if err != nil {
						t.Fatal(err)
					}
					if test.zone != "" {
						question.Select[0].Expr.Zone = test.zone
					}
					plan, fields := compiler.Bind(question, d.Name, datasets, false)
					if len(fields) == 0 {
						fields = queryplan.RewriteTime(plan, now)
					}
					if len(fields) != 0 {
						t.Fatal(fields)
					}
					asked, fields := dialect.Lower(plan, d)
					if len(fields) != 0 {
						t.Fatal(fields)
					}
					statement, err := dialect.Render(asked, d)
					if err != nil {
						t.Fatal(err)
					}
					sessionZone := "UTC"
					if test.zone != "" {
						sessionZone = "America/New_York"
					}
					switch engine {
					case datasource.PostgreSQL:
						statement = "SET TIME ZONE '" + sessionZone + "'; " + statement
					case datasource.MySQL, datasource.StarRocks:
						statement = "SET time_zone = '" + sessionZone + "'; " + statement
					case datasource.ClickHouse:
						statement = "SET session_timezone = '" + sessionZone + "'; " + statement
					}
					got := strings.ReplaceAll(nativeSQL(t, engine, statement+";"), "\t", "|")
					// PostgreSQL can render a grained epoch as timestamptz in the UTC session.
					got = strings.ReplaceAll(got, "+00", "")
					if got != test.want {
						t.Fatalf("got %q, want %q\n%s", got, test.want, statement)
					}
				})
			}
		})
	}
}

func nativeTimeFixture(d dialect.Dialect) *domain.Dataset {
	quotedTime := func(kind, value string) string {
		text, _ := d.Literal(datasource.TypeText, value)
		return d.TemporalLiteral(kind, text)
	}
	numericTime := func(name, format string) domain.DatasetColumn {
		return domain.DatasetColumn{Name: name, DataType: datasource.TypeNumber, Temporal: true, Filterable: true, Dimension: true, Format: []byte(format)}
	}
	rows := []time.Time{
		time.Date(2026, 12, 8, 2, 59, 59, 0, time.UTC),
		time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 8, 3, 30, 0, 0, time.UTC),
		time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC),
	}
	selects := make([]string, 0, len(rows))
	for i, at := range rows {
		values := []string{
			strconv.Itoa(i + 1), at.Format("2006010215"), "'" + at.Format(time.DateTime) + "'",
			strconv.FormatInt(at.Unix(), 10), strconv.FormatInt(at.UnixMilli(), 10), strconv.FormatInt(at.UnixMicro(), 10), strconv.FormatInt(at.UnixNano(), 10),
			quotedTime(datasource.TypeDate, at.Format(time.DateOnly)), quotedTime(datasource.TypeDateTime, at.Format(time.DateTime)),
		}
		selects = append(selects, fmt.Sprintf("SELECT %s AS id, %s AS partition_time, %s AS text_time, %s AS epoch_s, "+
			"%s AS epoch_ms, %s AS epoch_us, %s AS epoch_ns, %s AS event_date, %s AS event_datetime, "+
			"-1 AS negative_epoch_ms, 1796698799999999999 AS last_nanosecond, 2234818823000 AS future_epoch_ms",
			values[0], values[1], values[2], values[3], values[4], values[5], values[6], values[7], values[8]))
	}
	return &domain.Dataset{ID: "events", Slug: "events", Kind: domain.DatasetVirtual, Statement: strings.Join(selects, " UNION ALL "),
		Columns: []domain.DatasetColumn{
			{Name: "id", DataType: datasource.TypeNumber, Dimension: true},
			numericTime("partition_time", `{"kind":"layout","layout":"2006010215"}`),
			{Name: "text_time", DataType: datasource.TypeText, Temporal: true, Filterable: true, Format: []byte(`{"kind":"layout","layout":"2006-01-02 15:04:05"}`)},
			numericTime("epoch_s", `{"kind":"epoch","unit":"s"}`),
			numericTime("epoch_ms", `{"kind":"epoch","unit":"ms"}`),
			numericTime("epoch_us", `{"kind":"epoch","unit":"us"}`),
			numericTime("epoch_ns", `{"kind":"epoch","unit":"ns"}`),
			numericTime("negative_epoch_ms", `{"kind":"epoch","unit":"ms"}`),
			numericTime("last_nanosecond", `{"kind":"epoch","unit":"ns"}`),
			numericTime("future_epoch_ms", `{"kind":"epoch","unit":"ms"}`),
			{Name: "event_date", DataType: datasource.TypeDate, Temporal: true, Filterable: true},
			{Name: "event_datetime", DataType: datasource.TypeDateTime, Temporal: true, Filterable: true, Format: []byte(`{"tz":"UTC"}`)},
		},
	}
}
