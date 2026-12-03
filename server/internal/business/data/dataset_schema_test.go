package data

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/schema"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

func TestDatasetColumnSchemaJSONOnlyStoresChildren(t *testing.T) {
	column := datasetNestedFixture()
	column.Expression = "secret_expression"
	raw, err := columnSchemaOf(column)
	if err != nil {
		t.Fatal(err)
	}
	var bag map[string]json.RawMessage
	if err := json.Unmarshal(raw, &bag); err != nil {
		t.Fatal(err)
	}
	if len(bag) != 1 || bag["fields"] == nil || strings.Contains(string(raw), "secret_expression") || strings.Contains(string(raw), "Profile") {
		t.Fatalf("root declaration was duplicated in column_schema: %s", raw)
	}
	empty, err := columnSchemaOf(domain.DatasetColumn{Name: "legacy", DataType: "map<text,number>"})
	if err != nil || string(empty) != "{}" {
		t.Fatalf("legacy declaration is not an empty object: %s, %v", empty, err)
	}
	column.Fields[0].Format = json.RawMessage(`{"broken":`)
	if _, err := columnSchemaOf(column); err == nil {
		t.Fatal("JSON encoding error was ignored")
	}
}

func TestDatasetColumnSchemaWritesInDatasetVersionTransaction(t *testing.T) {
	for _, create := range []bool{false, true} {
		t.Run(fmt.Sprintf("create=%t", create), func(t *testing.T) {
			state := &datasetSchemaWriteConnector{fixture: datasetSnapshotFixture("dataset-1", 1)}
			db := sql.OpenDB(state)
			t.Cleanup(func() { _ = db.Close() })
			repo := NewRepo(db, audit.NewRepo(db))
			columns, err := schema.Normalize([]domain.DatasetColumn{datasetNestedFixture()})
			if err != nil {
				t.Fatal(err)
			}
			write := DatasetWrite{Slug: "test-schema", Name: "foobarbaz", DataSourceID: "source-1",
				Kind: domain.DatasetPhysical, Table: "orders", DefaultLocale: "en", Columns: &columns}
			var got *domain.Dataset
			if create {
				got, err = repo.CreateDataset(context.Background(), write)
			} else {
				got, err = repo.UpdateDataset(context.Background(), "dataset-1", write, 1)
			}
			if err != nil {
				t.Fatal(err)
			}
			wantVersion := int64(2)
			if create {
				wantVersion = 1
			}
			if got.Version != wantVersion || state.columnTx != state.recordTx || state.columnTx == 0 || state.commits != 2 || state.rollbacks != 0 {
				t.Fatalf("schema and version used different transactions: version=%d state=%+v", got.Version, state)
			}
			wantSchema, err := columnSchemaOf(columns[0])
			if err != nil {
				t.Fatal(err)
			}
			readSchema, err := columnSchemaOf(got.Columns[0])
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(readSchema, wantSchema) || !reflect.DeepEqual(state.schema, wantSchema) {
				t.Fatalf("schema write and read disagree: got=%s stored=%s want=%s", readSchema, state.schema, wantSchema)
			}
		})
	}
}

func TestDatasetColumnSchemaWriteJSONFailureRollsBackVersion(t *testing.T) {
	state := &datasetSchemaWriteConnector{fixture: datasetSnapshotFixture("dataset-1", 1)}
	db := sql.OpenDB(state)
	t.Cleanup(func() { _ = db.Close() })
	column := datasetNestedFixture()
	column.Fields[0].Format = json.RawMessage(`invalid-json`)
	columns := []domain.DatasetColumn{column}
	_, err := NewRepo(db, audit.NewRepo(db)).UpdateDataset(context.Background(), "dataset-1", DatasetWrite{Columns: &columns}, 1)
	if err == nil || !strings.Contains(err.Error(), "encode dataset column") || state.commits != 0 || state.rollbacks != 1 || state.columnTx != 0 || state.fixture.Version != 1 {
		t.Fatalf("JSON failure did not roll back the version: err=%v state=%+v", err, state)
	}
}

func TestDatasetColumnSchemaPostgresMigrationRoundTrip(t *testing.T) {
	dsn := os.Getenv("DATASET_SCHEMA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("DATASET_SCHEMA_TEST_DATABASE_URL is unset; skipping real PostgreSQL migration and round-trip test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := platformdb.Open(ctx, dsn, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Shadow tables keep the migration and its round trip away from business records.
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE dataset_columns (
		dataset_id uuid NOT NULL, name text NOT NULL, native_type text NOT NULL DEFAULT '',
		data_type text NOT NULL DEFAULT 'other', expression text NOT NULL DEFAULT '',
		is_temporal boolean NOT NULL DEFAULT false, is_filterable boolean NOT NULL DEFAULT false,
		is_dimension boolean NOT NULL DEFAULT false, is_aggregatable boolean NOT NULL DEFAULT false,
		allow_map_keys boolean NOT NULL DEFAULT false, format jsonb NOT NULL DEFAULT '{}',
		description jsonb NOT NULL DEFAULT '{}', labels jsonb NOT NULL DEFAULT '{}',
		tags jsonb NOT NULL DEFAULT '[]', position integer NOT NULL DEFAULT 0,
		PRIMARY KEY(dataset_id, name)
	) ON COMMIT DROP`); err != nil {
		t.Fatal(err)
	}
	id := platformdb.NewID()
	if _, err := tx.ExecContext(ctx, `INSERT INTO dataset_columns(dataset_id,name,data_type,is_dimension)
		VALUES($1,'legacy','map<text,number>',true)`, id); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../platform/db/migrations/20261119114005_dataset_column_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
	legacy, err := datasetColumnsIn(ctx, tx, id)
	if err != nil || len(legacy) != 1 || legacy[0].DataType != "map<text,number>" || schema.HasChildren(legacy[0]) ||
		!legacy[0].Dimension || legacy[0].Filterable || legacy[0].Aggregatable {
		t.Fatalf("legacy row migration failed: %+v, %v", legacy, err)
	}
	columns, err := schema.Normalize([]domain.DatasetColumn{datasetNestedFixture()})
	if err != nil {
		t.Fatal(err)
	}
	columns[0].Expression = " original_expression "
	columns[0].Fields[0].Format = json.RawMessage(`{"custom":true}`)
	columns[0].Fields[0].Labels = map[string]string{"zh": " Original label "}
	if err := writeDatasetChildren(ctx, tx, id, DatasetWrite{Columns: &columns}); err != nil {
		t.Fatal(err)
	}
	got, err := datasetColumnsIn(ctx, tx, id)
	if err != nil || len(got) != 2 {
		t.Fatalf("recursive field SQL round trip failed: %+v, %v", got, err)
	}
	var profile domain.DatasetColumn
	for _, column := range got {
		if column.Name == "Profile" {
			profile = column
		}
	}
	wantSchema, err := columnSchemaOf(columns[0])
	if err != nil {
		t.Fatal(err)
	}
	readSchema, err := columnSchemaOf(profile)
	if err != nil {
		t.Fatal(err)
	}
	// JSONB reorders object keys, so equality must not depend on their byte order.
	var wantBag, readBag any
	if err := json.Unmarshal(wantSchema, &wantBag); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(readSchema, &readBag); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(wantBag, readBag) || profile.Expression != columns[0].Expression || profile.Filterable {
		t.Fatalf("jsonb round trip lost schema, changed content or expanded permissions: got=%s want=%s expression=%q", readSchema, wantSchema, profile.Expression)
	}
	opaqueID := platformdb.NewID()
	opaque, err := schema.Normalize([]domain.DatasetColumn{
		{Name: "opaque_struct", DataType: "struct", NativeType: "STRUCT"},
		{Name: "opaque_map", DataType: "map", NativeType: "MAP"},
		{Name: "opaque_array", DataType: "array", NativeType: "ARRAY"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeDatasetChildren(ctx, tx, opaqueID, DatasetWrite{Columns: &opaque}); err != nil {
		t.Fatal(err)
	}
	readOpaque, err := datasetColumnsIn(ctx, tx, opaqueID)
	if err != nil || len(readOpaque) != 3 {
		t.Fatalf("unknown containers could not complete an SQL round trip: %+v, %v", readOpaque, err)
	}
	for _, column := range readOpaque {
		if schema.HasChildren(column) || column.Temporal || column.Dimension || column.Filterable || column.Aggregatable || column.AllowMapKeys {
			t.Fatalf("unknown container schema was guessed or permissions were expanded: %+v", column)
		}
	}
	// A null format means an omitted format, as it does on publication.
	if _, err := tx.ExecContext(ctx, `UPDATE dataset_columns SET column_schema = $2::jsonb
		WHERE dataset_id = $1 AND name = 'Profile'`, id, `{"fields":[{"name":"f","dataType":"text","format":null}]}`); err != nil {
		t.Fatal(err)
	}
	if _, err := datasetColumnsIn(ctx, tx, id); err != nil {
		t.Fatalf("nested null format was refused: %v", err)
	}
	for _, schema := range []string{
		`{"fields":42}`, `{"fields":[null]}`, `{"fields":[]}`,
		`{"fields":[{"name":"f","dataType":"array","dimension":true}]}`,
		`{"fields":[{"name":"f","dataType":"map","key":{"dataType":"text"}}]}`,
		`{"fields":[{"name":"f","dataType":"text","expression":"secret"}]}`,
	} {
		if _, err := tx.ExecContext(ctx, `UPDATE dataset_columns SET column_schema = $2::jsonb
			WHERE dataset_id = $1 AND name = 'Profile'`, id, schema); err != nil {
			t.Fatal(err)
		}
		if _, err := datasetColumnsIn(ctx, tx, id); err == nil {
			t.Fatalf("invalid schema in the real database did not produce an error: %s", schema)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE dataset_columns SET column_schema = '{"element":null}'::jsonb,
		is_filterable = true WHERE dataset_id = $1 AND name = 'opaque_array'`, opaqueID); err != nil {
		t.Fatal(err)
	}
	if _, err := datasetColumnsIn(ctx, tx, opaqueID); err == nil {
		t.Fatal("explicit unknown array was granted permissions in the real database")
	}
	budgetID := platformdb.NewID()
	large := domain.DatasetColumn{Name: "large", DataType: "struct", Fields: make([]domain.DatasetColumn, schema.MaxColumnNodes-1)}
	for i := range large.Fields {
		large.Fields[i] = domain.DatasetColumn{Name: fmt.Sprintf("f%d", i), DataType: "text"}
	}
	budgetColumns, err := schema.Normalize([]domain.DatasetColumn{large})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeDatasetChildren(ctx, tx, budgetID, DatasetWrite{Columns: &budgetColumns}); err != nil {
		t.Fatal(err)
	}
	if _, err := datasetColumnsIn(ctx, tx, budgetID); err != nil {
		t.Fatalf("valid 4096-node schema was rejected in the real SQL database: %v", err)
	}
	extra, err := schema.Normalize([]domain.DatasetColumn{{Name: "extra", DataType: "array", Element: &domain.DatasetColumn{DataType: "text"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeDatasetChildren(ctx, tx, budgetID, DatasetWrite{Columns: &extra}); err != nil {
		t.Fatal(err)
	}
	if _, err := datasetColumnsIn(ctx, tx, budgetID); err == nil || !strings.Contains(err.Error(), "4096") {
		t.Fatalf("reading multiple explicit roots did not share the node budget: %v", err)
	}
}

// Record only this test's in-memory state, without real database connections, account creation or shared-record cleanup.
type datasetSchemaWriteConnector struct {
	fixture   *domain.Dataset
	schema    []byte
	nextTx    int
	recordTx  int
	columnTx  int
	commits   int
	rollbacks int
}

func (s *datasetSchemaWriteConnector) Connect(context.Context) (driver.Conn, error) {
	return &datasetSchemaWriteConn{state: s}, nil
}
func (*datasetSchemaWriteConnector) Driver() driver.Driver { return datasetSnapshotDriver{} }

type datasetSchemaWriteConn struct {
	state   *datasetSchemaWriteConnector
	tx      int
	version int64
	id      string
}

func (*datasetSchemaWriteConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("dedicated test does not use Prepare")
}
func (*datasetSchemaWriteConn) Close() error { return nil }
func (*datasetSchemaWriteConn) Begin() (driver.Tx, error) {
	return nil, errors.New("dedicated test requires BeginTx")
}
func (c *datasetSchemaWriteConn) BeginTx(_ context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if opts.ReadOnly && opts.Isolation != driver.IsolationLevel(sql.LevelRepeatableRead) {
		return nil, errors.New("reads must use a repeatable-read snapshot")
	}
	c.state.nextTx++
	c.tx = c.state.nextTx
	c.version = c.state.fixture.Version
	c.id = c.state.fixture.ID
	return &datasetSchemaWriteTx{conn: c}, nil
}

func (c *datasetSchemaWriteConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if c.tx == 0 {
		return nil, errors.New("write has no transaction")
	}
	query = strings.Join(strings.Fields(query), " ")
	switch {
	case strings.HasPrefix(query, "INSERT INTO datasets"):
		c.id = args[0].Value.(string)
		c.version = 1
		c.state.recordTx = c.tx
	case strings.HasPrefix(query, "UPDATE datasets SET"):
		if !strings.Contains(query, "version = version + 1") || !strings.Contains(query, "WHERE id = $18 AND version = $19") ||
			args[17].Value != c.state.fixture.ID || args[18].Value != c.state.fixture.Version {
			return nil, fmt.Errorf("version or ID write contract is incorrect: %s, %v", query, args)
		}
		c.version++
		c.state.recordTx = c.tx
	case strings.HasPrefix(query, "DELETE FROM dataset_columns"):
		if args[0].Value != c.id {
			return nil, errors.New("cleanup does not target this test's dataset ID")
		}
	case strings.HasPrefix(query, "INSERT INTO dataset_columns"):
		if len(args) != 16 || !strings.Contains(query, "position, column_schema") || args[0].Value != c.id {
			return nil, fmt.Errorf("column SQL/argument mismatch: %s, %v", query, args)
		}
		c.state.schema = args[15].Value.([]byte)
		c.state.columnTx = c.tx
	default:
		return nil, fmt.Errorf("unexpected SQL: %s", query)
	}
	return driver.RowsAffected(1), nil
}

func (c *datasetSchemaWriteConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if c.tx != 0 && strings.Contains(query, "FROM settings WHERE key=$1 FOR SHARE") && len(args) == 1 && args[0].Value == "content.language" {
		return &datasetSnapshotRows{columns: []string{"locale", "version"}, values: []driver.Value{"", int64(1)}}, nil
	}
	if c.tx == 0 || len(args) != 1 || args[0].Value != c.id {
		return nil, errors.New("read has no transaction snapshot for the same ID")
	}
	switch {
	case strings.Contains(query, "FROM datasets d LEFT JOIN datasources s"):
		return datasetSnapshotRowsFor("record", c.state.fixture), nil
	case strings.Contains(query, "FROM dataset_columns WHERE dataset_id = $1"):
		if !strings.Contains(query, "column_schema") {
			return nil, errors.New("column SQL has no column_schema")
		}
		rows := datasetSnapshotRowsFor("columns", c.state.fixture)
		rows.values[len(rows.values)-1] = c.state.schema
		return rows, nil
	case strings.Contains(query, "FROM dataset_measures WHERE dataset_id = $1"):
		return datasetSnapshotRowsFor("measures", c.state.fixture), nil
	default:
		return nil, fmt.Errorf("unexpected query: %s", query)
	}
}

type datasetSchemaWriteTx struct{ conn *datasetSchemaWriteConn }

func (tx *datasetSchemaWriteTx) Commit() error {
	tx.conn.state.commits++
	tx.conn.state.fixture.ID = tx.conn.id
	tx.conn.state.fixture.Version = tx.conn.version
	tx.conn.tx = 0
	return nil
}
func (tx *datasetSchemaWriteTx) Rollback() error {
	tx.conn.state.rollbacks++
	tx.conn.tx = 0
	return nil
}

func TestANullFormatIsAnEmptyBag(t *testing.T) {
	null := json.RawMessage("null")
	columns, err := schema.Normalize([]domain.DatasetColumn{{
		Name: "profile", DataType: "struct", Format: null,
		Fields: []domain.DatasetColumn{
			{Name: "name", DataType: "text", Format: null},
			{Name: "since", DataType: "date", Format: null},
		},
	}})
	if err != nil {
		t.Fatalf("a null format was refused: %v", err)
	}
	column := columns[0]
	for _, node := range []domain.DatasetColumn{column, column.Fields[0], column.Fields[1]} {
		if string(node.Format) != "{}" {
			t.Fatalf("%s kept a null format: %s", node.Name, node.Format)
		}
	}
	raw, err := columnSchemaOf(column)
	if err != nil || strings.Contains(string(raw), `"format":null`) {
		t.Fatalf("a saved schema still carries null: %s, %v", raw, err)
	}
}
