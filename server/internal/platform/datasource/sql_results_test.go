package datasource

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestPostgreSQLScriptResults(t *testing.T) {
	dsn := os.Getenv("SQL_RUN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SQL_RUN_TEST_DATABASE_URL to test the PostgreSQL wire protocol")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var results []SQLResult
	err = RunSQL(ctx, db, PostgreSQL, `
		CREATE TEMP TABLE sql_run_fixture (id bigint);
		INSERT INTO sql_run_fixture VALUES (9007199254740993), (9007199254740994);
		SELECT id FROM sql_run_fixture ORDER BY id;
		SELECT id AS empty FROM sql_run_fixture WHERE false;
		SELECT 1/0;
		SELECT 'must not run';
	`, true, 1, func(result SQLResult) error {
		results = append(results, result)
		return nil
	})
	var problem *pgconn.PgError
	if !errors.As(err, &problem) || problem.Code != "22012" {
		t.Fatalf("got %v, want division by zero", err)
	}
	if len(results) != 4 {
		t.Fatalf("got %d completed responses, want 4", len(results))
	}
	if results[0].Kind != "command" || results[0].Command != "CREATE TABLE" ||
		results[1].AffectedRows == nil || *results[1].AffectedRows != 2 {
		t.Fatalf("command results out of order: %+v", results[:2])
	}
	if results[2].Kind != "table" || !results[2].Truncated ||
		!reflect.DeepEqual(results[2].Rows, [][]any{{"9007199254740993"}}) {
		t.Fatalf("wrong capped table: %+v", results[2])
	}
	if results[3].Kind != "table" || !reflect.DeepEqual(results[3].Columns, []string{"empty"}) ||
		len(results[3].Rows) != 0 || results[3].Truncated {
		t.Fatalf("wrong empty result: %+v", results[3])
	}
}
