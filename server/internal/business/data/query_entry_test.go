package data

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/audit"
	"github.com/facetivo/facetivo/server/internal/business/data/sources"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type queryEntryCase struct {
	name       string
	permission string
	run        func(*sources.SourceService, *DatasetService, *domain.User) error
}

func queryEntryCases() []queryEntryCase {
	ctx := context.Background()
	cases := []queryEntryCase{
		{"schema", domain.PermDataSourcesUpdate, func(s *sources.SourceService, _ *DatasetService, actor *domain.User) error {
			_, err := s.Schema(ctx, actor, "", "warehouse", "undeclared")
			return err
		}},
		{"tables", domain.PermDataSourcesUpdate, func(s *sources.SourceService, _ *DatasetService, actor *domain.User) error {
			_, err := s.Tables(ctx, actor, "warehouse", "", "")
			return err
		}},
		{"catalogs", domain.PermDataSourcesUpdate, func(s *sources.SourceService, _ *DatasetService, actor *domain.User) error {
			_, err := s.Catalogs(ctx, actor, "warehouse")
			return err
		}},
		{"table-columns", domain.PermDataSourcesUpdate, func(s *sources.SourceService, _ *DatasetService, actor *domain.User) error {
			_, err := s.TableColumns(ctx, actor, "warehouse", "undeclared")
			return err
		}},
		{"statement-columns", domain.PermDataSourcesUpdate, func(s *sources.SourceService, _ *DatasetService, actor *domain.User) error {
			_, err := s.StatementColumns(ctx, actor, "warehouse", "SELECT * FROM undeclared")
			return err
		}},
		{"update-owned-workbench", domain.PermDatasetsUpdate, func(_ *sources.SourceService, s *DatasetService, actor *domain.User) error {
			_, err := s.Update(ctx, actor, "owned-workbench", UpdateDatasetInput{})
			return err
		}},
	}
	for _, source := range []string{"user", "agent", "dataset", "schema"} {
		cases = append(cases, queryEntryCase{"query-" + source, domain.PermDataSourcesUpdate,
			func(s *sources.SourceService, _ *DatasetService, actor *domain.User) error {
				_, err := s.Query(ctx, actor, "", source, "warehouse", "SELECT * FROM undeclared")
				return err
			}})
	}
	cases = append(cases, queryEntryCase{"create", domain.PermDatasetsCreate,
		func(_ *sources.SourceService, s *DatasetService, actor *domain.User) error {
			columns := []domain.DatasetColumn{{Name: "secret", DataType: "text", Dimension: true}}
			_, err := s.Create(ctx, actor, DatasetInput{
				Slug: "declared", Name: "Declared dataset", DataSourceID: "warehouse-id",
				Kind: domain.DatasetPhysical, Table: "undeclared", Columns: &columns,
			})
			return err
		}})
	for _, kind := range []domain.DatasetKind{domain.DatasetPhysical, domain.DatasetVirtual} {
		cases = append(cases,
			queryEntryCase{"preview-" + string(kind), domain.PermDataSourcesUpdate,
				func(_ *sources.SourceService, s *DatasetService, actor *domain.User) error {
					_, err := s.Preview(ctx, actor, PreviewInput{
						DataSourceID: "warehouse-id", Kind: kind, Table: "undeclared", Statement: "SELECT * FROM undeclared",
					})
					return err
				}},
			queryEntryCase{"suggest-" + string(kind), domain.PermDataSourcesUpdate,
				func(_ *sources.SourceService, s *DatasetService, actor *domain.User) error {
					_, err := s.Suggest(ctx, actor, SuggestDatasetInput{
						DataSourceID: "warehouse-id", Kind: kind, Table: "undeclared", Statement: "SELECT * FROM undeclared",
					})
					return err
				}})
	}
	return cases
}

func TestQueryEntriesRequireManagementCapability(t *testing.T) {
	actors := []struct {
		name     string
		role     domain.Role
		override *bool
		allowed  bool
	}{
		{name: "member", role: domain.RoleMember},
		{name: "admin-default", role: domain.RoleAdmin, allowed: true},
		{name: "admin-denied", role: domain.RoleAdmin, override: new(false)},
		{name: "member-granted", role: domain.RoleMember, override: new(true), allowed: true},
		{name: "custom-manager", role: domain.Role("query-manager"), override: new(true), allowed: true},
	}
	for _, entry := range queryEntryCases() {
		t.Run(entry.name, func(t *testing.T) {
			for _, actor := range actors {
				t.Run(actor.name, func(t *testing.T) {
					state := &queryEntryConnector{role: string(actor.role)}
					if actor.override != nil {
						state.overrides = map[string]bool{entry.permission: *actor.override}
					}
					db := sql.OpenDB(state)
					t.Cleanup(func() { _ = db.Close() })
					repo, authz, scopes := testData(db)
					sourceService := sources.NewSources(sources.NewRepo(db, audit.NewRepo(db)), authz, scopes, nil, nil)
					datasets := NewDatasets(repo, authz, scopes, sourceService)
					err := entry.run(sourceService, datasets, &domain.User{ID: "maker", Role: actor.role})
					if actor.allowed {
						// A sentinel stops authorized lookup before any real connection opens.
						if !errors.Is(err, errQueryEntryLookup) || state.lookupReads != 1 {
							t.Fatalf("management capability did not reach lookup: err=%v, reads=%d", err, state.lookupReads)
						}
					} else {
						var forbidden *httpx.Error
						if !errors.As(err, &forbidden) || forbidden.Status != http.StatusForbidden || forbidden.Code != "insufficient_capability" {
							t.Fatalf("missing capability must return 403: %v", err)
						}
						if state.lookupReads != 0 {
							t.Fatalf("refusal must precede object lookup or connections; got %d reads", state.lookupReads)
						}
					}
					if state.capabilityReads != 1 {
						t.Fatalf("expected one capability read through the real store, got %d", state.capabilityReads)
					}
				})
			}
		})
	}
}

func TestQueryEntriesRejectNilActor(t *testing.T) {
	for _, entry := range queryEntryCases() {
		t.Run(entry.name, func(t *testing.T) {
			err := entry.run(&sources.SourceService{}, &DatasetService{}, nil)
			var forbidden *httpx.Error
			if !errors.As(err, &forbidden) || forbidden.Status != http.StatusForbidden {
				t.Fatalf("unauthenticated calls must return 403 before store access: %v", err)
			}
		})
	}
	t.Run("delete", func(t *testing.T) {
		err := (&DatasetService{}).Delete(context.Background(), nil, "owned-workbench", 1)
		if !errors.Is(err, httpx.ErrForbidden) {
			t.Fatalf("unauthenticated deletion must return 403: %v", err)
		}
	})
}

var errQueryEntryLookup = errors.New("test stops object lookup")

// Answer only real store capability queries; reject other SQL without touching database data.
type queryEntryConnector struct {
	role            string
	overrides       map[string]bool
	capabilityReads int
	lookupReads     int
}

func (c *queryEntryConnector) Connect(context.Context) (driver.Conn, error) {
	return &queryEntryConn{state: c}, nil
}

func (*queryEntryConnector) Driver() driver.Driver { return queryEntryDriver{} }

type queryEntryDriver struct{}

func (queryEntryDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("test driver supports only Connector")
}

type queryEntryConn struct{ state *queryEntryConnector }

func (*queryEntryConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("test must not prepare SQL")
}
func (*queryEntryConn) Close() error { return nil }
func (*queryEntryConn) Begin() (driver.Tx, error) {
	return nil, errors.New("snapshot reads must specify transaction options")
}
func (*queryEntryConn) BeginTx(_ context.Context, options driver.TxOptions) (driver.Tx, error) {
	if options.Isolation != driver.IsolationLevel(sql.LevelRepeatableRead) || !options.ReadOnly {
		return nil, errors.New("dataset reads require a repeatable-read, read-only snapshot")
	}
	return queryEntryTx{}, nil
}

type queryEntryTx struct{}

func (queryEntryTx) Commit() error   { return nil }
func (queryEntryTx) Rollback() error { return nil }

func (c *queryEntryConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if !strings.Contains(query, "FROM role_permissions WHERE role_key = $1") {
		c.state.lookupReads++
		return nil, errQueryEntryLookup
	}
	c.state.capabilityReads++
	if len(args) != 1 || args[0].Value != c.state.role {
		return nil, fmt.Errorf("capability query role mismatch: %v", args)
	}
	rows := &queryEntryRows{}
	for permission, granted := range c.state.overrides {
		rows.values = append(rows.values, []driver.Value{permission, granted})
	}
	return rows, nil
}

type queryEntryRows struct{ values [][]driver.Value }

func (*queryEntryRows) Columns() []string { return []string{"permission_key", "granted"} }
func (*queryEntryRows) Close() error      { return nil }
func (r *queryEntryRows) Next(dest []driver.Value) error {
	if len(r.values) == 0 {
		return io.EOF
	}
	copy(dest, r.values[0])
	r.values = r.values[1:]
	return nil
}
