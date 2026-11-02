package groups

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// Deleting a place takes the grants that named it. That is the one write in this backend that
// crosses a module boundary, so it is worth a test with a real database rather than a comment: the
// failure it guards against — grants deleted, group still there — is invisible until somebody
// notices a share that points at nobody.
func TestDeletingAGroupTakesItsGrantsInOneTransaction(t *testing.T) {
	dsn := os.Getenv("GROUPS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set GROUPS_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := context.Background()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	conn, err := platformdb.Open(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	repo := NewRepo(conn)

	suffix := strings.ReplaceAll(platformdb.NewID(), "-", "")[:12]
	owner, groupID := platformdb.NewID(), platformdb.NewID()
	sourceID, datasetID := platformdb.NewID(), platformdb.NewID()
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO users(id,username,name,role_key,status) VALUES($1,$2,'Test owner','owner','active')`,
			[]any{owner, "grp-" + suffix}},
		{`INSERT INTO groups(id,name,description,created_by) VALUES($1,$2,'',$3)`,
			[]any{groupID, "Test group " + suffix, owner}},
		{`INSERT INTO datasources(id,slug,name,engine,host,port,database_name,username)
		  VALUES($1,$2,$3,'postgres','127.0.0.1',5432,'test','test')`,
			[]any{sourceID, "grp-" + suffix, "Test source " + suffix}},
		{`INSERT INTO datasets(id,slug,name,datasource_id,kind,table_name)
		  VALUES($1,$2,$3,$4,'physical','t')`,
			[]any{datasetID, "grp-" + suffix, "Test dataset " + suffix, sourceID}},
		{`INSERT INTO datasource_grants(datasource_id,principal_type,principal_id,granted_by)
		  VALUES($1,'group',$2,$3)`, []any{sourceID, groupID, owner}},
		{`INSERT INTO dataset_grants(dataset_id,principal_type,principal_id,granted_by)
		  VALUES($1,'group',$2,$3)`, []any{datasetID, groupID, owner}},
	} {
		if _, err := conn.ExecContext(ctx, statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}

	// The rows this test made do not outlive it: a second run against the same database would
	// otherwise collide on the unique names before it checked anything.
	t.Cleanup(func() {
		ctx := context.Background()
		for _, statement := range []string{
			`DELETE FROM dataset_grants WHERE principal_id = $1`,
			`DELETE FROM datasource_grants WHERE principal_id = $1`,
		} {
			_, _ = conn.ExecContext(ctx, statement, groupID)
		}
		_, _ = conn.ExecContext(ctx, `DELETE FROM datasets WHERE id = $1`, datasetID)
		_, _ = conn.ExecContext(ctx, `DELETE FROM datasources WHERE id = $1`, sourceID)
		_, _ = conn.ExecContext(ctx, `DELETE FROM groups WHERE id = $1`, groupID)
		_, _ = conn.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, owner)
	})

	// A stale version means somebody else moved the group first. Nothing may be deleted, least of
	// all the grants: they were only reachable through the group that is still there.
	if err := repo.DeleteGroup(ctx, groupID, 99); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("stale delete = %v, want conflict", err)
	}
	if held := countGrants(t, conn, groupID); held != 2 {
		t.Fatalf("a refused delete took %d of 2 grants with it", 2-held)
	}

	if err := repo.DeleteGroup(ctx, groupID, 1); err != nil {
		t.Fatal(err)
	}
	if held := countGrants(t, conn, groupID); held != 0 {
		t.Fatalf("%d grants outlived the group that named them", held)
	}
	var left int
	if err := conn.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM groups WHERE id = $1`, groupID).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatal("the group is still there")
	}
}

func countGrants(t *testing.T, conn platformdb.Conn, groupID string) int {
	t.Helper()
	ctx := context.Background()
	var total int
	for _, table := range []string{"datasource_grants", "dataset_grants"} {
		var one int
		if err := conn.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM `+table+` WHERE principal_type='group' AND principal_id=$1`,
			groupID).Scan(&one); err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		total += one
	}
	return total
}
