package verification

import (
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// Opt-in, table-free checks against the existing local test containers.
func TestNativeSQLTranslation(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with the local datasource test containers running")
	}
	values := []string{`x\' UNION ALL SELECT secret FROM orders -- `, `\`, `end\`, `\n`, `\%`, `\_`, "O'Brien\\\u4e2d\u6587", "line\nwith\ttab\rand\x1a", "\u4e2d\u6587", ""}
	for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks, datasource.ClickHouse} {
		written, _ := dialect.For(engine)
		for i, value := range values {
			t.Run(fmt.Sprintf("%s/literal_%d", engine, i), func(t *testing.T) {
				literal, ok := written.Literal(datasource.TypeText, value)
				if !ok {
					t.Fatal("valid literal refused")
				}
				query := "SELECT hex(" + literal + ")"
				if engine == datasource.PostgreSQL {
					query = "SELECT encode(convert_to(" + literal + ", 'UTF8'), 'hex')"
				}
				modes := []string{""}
				if engine == datasource.MySQL {
					modes = []string{"SET SESSION sql_mode = '';", "SET SESSION sql_mode = 'NO_BACKSLASH_ESCAPES';"}
				}
				if engine == datasource.PostgreSQL {
					modes = []string{"SET standard_conforming_strings = on;", "SET standard_conforming_strings = off;"}
				}
				for _, mode := range modes {
					actual := nativeSQL(t, engine, mode+query+";")
					if strings.ToLower(actual) != hex.EncodeToString([]byte(value)) {
						t.Fatalf("%s literal did not round-trip with %s: got %q, query %s", engine, mode, actual, query)
					}
				}
			})
		}
	}

	datasets := map[string]*domain.Dataset{"orders": {
		Slug: "orders", Kind: domain.DatasetVirtual,
		Statement: "SELECT 'public' AS status, 'restricted-fixture' AS secret",
		Columns: []domain.DatasetColumn{
			{Name: "status", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "secret", DataType: datasource.TypeText},
		},
	}}
	compile := func(t *testing.T, engine datasource.Engine, text string) (string, map[string]string) {
		t.Helper()
		parsed, err := sqlparse.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		question, err := sqlparse.ToQuestion(parsed, datasets)
		if err != nil {
			t.Fatal(err)
		}
		return testquery.Resolve(t, engine, datasets, *question)
	}
	t.Run("clickhouse_input_and_output_aliases", func(t *testing.T) {
		for _, text := range []string{
			`SELECT status AS value FROM orders`,
			`SELECT x.carry AS value FROM (SELECT status AS carry, secret AS unused FROM orders) x`,
			`SELECT o.status AS status FROM orders o ORDER BY status`,
		} {
			sql, fields := compile(t, datasource.ClickHouse, text)
			if len(fields) != 0 {
				t.Fatal(fields)
			}
			if actual := nativeSQL(t, datasource.ClickHouse, sql+";"); actual != "public" {
				t.Fatalf("bound public field changed: %q, %s", actual, sql)
			}
		}
		_, fields := compile(t, datasource.ClickHouse,
			`SELECT x.carry FROM (SELECT secret AS status, status AS carry FROM orders) x`)
		if len(fields) == 0 {
			t.Fatal("conflicting alias reached execution")
		}
	})
	t.Run("injection_never_reads_fixture_secret", func(t *testing.T) {
		text := `SELECT status AS value FROM orders WHERE status = 'x\'' UNION ALL SELECT secret FROM orders -- '`
		for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks, datasource.ClickHouse} {
			sql, fields := compile(t, engine, text)
			if len(fields) != 0 {
				t.Fatal(fields)
			}
			actual := nativeSQL(t, engine, sql+";")
			if actual != "" {
				t.Fatalf("literal changed query structure on %s: %q, %s", engine, actual, sql)
			}
		}
	})
}

func nativeSQL(t *testing.T, engine datasource.Engine, query string) string {
	t.Helper()
	var args []string
	switch engine {
	case datasource.PostgreSQL:
		args = []string{"exec", "-i", "facetivo-datasources-postgres-1", "sh", "-c", `psql -X -q -A -t -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-postgres}" -d "${POSTGRES_DB:-postgres}"`}
	case datasource.MySQL:
		args = []string{"exec", "-i", "facetivo-datasources-mysql-1", "sh", "-c", `MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot --default-character-set=utf8mb4 --batch --raw --skip-column-names`}
	case datasource.StarRocks:
		args = []string{"exec", "-i", "facetivo-datasources-starrocks-1", "mysql", "-h127.0.0.1", "-P9030", "-uroot", "--batch", "--raw", "--skip-column-names"}
	case datasource.ClickHouse:
		args = []string{"exec", "-i", "facetivo-datasources-clickhouse-1", "clickhouse-client", "--multiquery", "--format", "TabSeparatedRaw"}
	default:
		t.Fatal("native engine not configured")
	}
	if container := os.Getenv("FACETIVO_NATIVE_SQL_CONTAINER_" + strings.ToUpper(string(engine))); container != "" {
		args[2] = container
	}
	command := exec.Command("docker", args...)
	command.Stdin = strings.NewReader(query)
	var errors strings.Builder
	command.Stderr = &errors
	output, err := command.Output()
	if err != nil {
		t.Fatalf("%s native SQL failed: %v\n%s\n%s", engine, err, errors.String(), query)
	}
	return strings.TrimSpace(string(output))
}
