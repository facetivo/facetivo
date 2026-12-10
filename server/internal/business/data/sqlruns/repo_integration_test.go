package sqlruns

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func TestDatasetQueriesUseSeparateStorageAndShareExecutionSlots(t *testing.T) {
	dsn := os.Getenv("SQL_RUN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SQL_RUN_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	db, err := platformdb.Open(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	actor, source := platformdb.NewID(), platformdb.NewID()
	if _, err := db.ExecContext(ctx, `INSERT INTO users (id, username, name, role_key, status)
		VALUES ($1, $2, 'Query reader', 'owner', 'active')`, actor, "query-"+actor[:12]); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(ctx, `DELETE FROM users WHERE id=$1`, actor)

	repo := NewRepo(db, nil)
	input := SQLRun{SQL: "SELECT value FROM sample", SourceID: source, Engine: "postgresql",
		actorID: actor, MaxRows: 500, TimeoutSeconds: 30, queueTimeout: 60}
	submit := func(temporary bool, key string) *SQLRun {
		t.Helper()
		request := input
		request.ID = platformdb.NewID()
		if temporary {
			request.temporary = true
		} else {
			request.surface = "workbench"
		}
		run, err := repo.enqueueSQLRun(ctx, request, key)
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	key := platformdb.NewID()
	saved := submit(false, key)
	query := submit(true, key)
	if saved.ID == query.ID || submit(true, key).ID != query.ID {
		t.Fatal("submit keys must deduplicate within their own registration table")
	}
	waiting := submit(true, platformdb.NewID())
	if _, err := db.ExecContext(ctx, `UPDATE sql_runs SET queued_at=now()-interval '1 second' WHERE id=$1`, saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE dataset_query_runs SET queued_at=now()-interval '500 milliseconds' WHERE id=$1`, query.ID); err != nil {
		t.Fatal(err)
	}

	for _, want := range []*SQLRun{saved, query} {
		run, lease, err := repo.claimSQLRun(ctx)
		if err != nil || run == nil || run.ID != want.ID || run.temporary != want.temporary {
			t.Fatalf("claim wanted %s, got %+v: %v", want.ID, run, err)
		}
		if _, _, err := repo.heartbeatSQLRun(ctx, run, lease); err != nil {
			t.Fatal(err)
		}
	}
	if run, _, err := repo.claimSQLRun(ctx); err != nil || run != nil {
		t.Fatalf("both source slots are occupied, got %+v: %v", run, err)
	}

	columns, rows := []string{"value"}, json.RawMessage("[[42]]")
	if err := repo.appendSQLResult(ctx, saved.ID, SQLRunResult{Kind: "table", Columns: columns, RowCount: 1}, rows); err != nil {
		t.Fatal(err)
	}
	if err := repo.finishSQLRun(ctx, saved.ID, "succeeded", nil, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.finishDatasetQuery(ctx, query, "succeeded", nil, &queryAnswer{Columns: columns, Rows: rows, RowCount: 1}); err != nil {
		t.Fatal(err)
	}
	query, err = repo.getDatasetQuery(ctx, query.ID, actor)
	if err != nil || query.Status != "succeeded" {
		t.Fatalf("get finished query: %+v, %v", query, err)
	}
	if answer, err := repo.datasetQueryAnswer(ctx, query); err != nil || answer.RowCount != 1 {
		t.Fatalf("read query answer: %+v, %v", answer, err)
	}
	var registrations int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sql_runs WHERE id=$1`, query.ID).Scan(&registrations); err != nil || registrations != 0 {
		t.Fatalf("temporary registration in SQL history table: %d, %v", registrations, err)
	}
	if _, err := repo.getSQLRun(ctx, query.ID, actor, "workbench"); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("temporary query lookup through SQL history: %v", err)
	}
	if err := repo.releaseQuery(ctx, query); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.getDatasetQuery(ctx, query.ID, actor); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("released query lookup: %v", err)
	}
	if previews, err := repo.sqlResultInfo(ctx, saved.ID); err != nil || len(previews) != 1 {
		t.Fatalf("workbench previews after query release: %v, %v", previews, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE dataset_query_runs SET status='timed_out', finished_at=now()-interval '11 minutes' WHERE id=$1`, waiting.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.sweepSQLRuns(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.getDatasetQuery(ctx, waiting.ID, actor); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("expired query lookup: %v", err)
	}
	if _, err := repo.getSQLRun(ctx, saved.ID, actor, "workbench"); err != nil {
		t.Fatalf("workbench history after query sweep: %v", err)
	}
}
