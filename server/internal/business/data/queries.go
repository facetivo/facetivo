package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// The timeout is a wall clock on the whole statement, and it is generous on purpose: a report over a
// large table is minutes of work, not seconds, and cutting it off at the point where it was about to
// answer is the one failure that wastes everything spent up to then. What is cheap to refuse is a
// statement with no bound at all, and that is what the row ceiling is for.
const (
	// One read answers as much as the statement asked for, and this is the ceiling under that: a
	// statement with no limit of its own is still bounded, because a mistake here is a number that
	// never finishes arriving.
	queryRows = 200000
	// shapeRows bounds a look at the shape of a database: one row per table, or one row per column.
	// Past it the answer would be partial, so the three readers below refuse rather than truncate.
	shapeRows = 20000
	// definitionRows bounds a catalogue look at one table: its columns and its indexes, not its data.
	definitionRows = 2000
	queryTimeout   = 5 * time.Minute
	// Where a statement came from. `agent` for a tool call, `user` for the workbench, and
	// `schema` for a look at the shape rather than at the data — one of these is not a question
	// about rows, and a history that mixes them is harder to read.
	sourceSchema = "schema"
	// sourceDefinition is a look at how a table is stored rather than at what it holds.
	sourceDefinition = "definition"
	sourceUser       = "user"
)

// Query runs and records raw SQL; connect checks management capabilities and grants first.
//
// The record is written first, so a query that never finishes is still accounted for; the result
// is handed back and not stored. Both halves of that are the same decision: the platform keeps
// what was asked of somebody else's database, and keeps as little as it can of what came back.
func (s *SourceService) Query(ctx context.Context, actor *domain.User, conversationID, source,
	slug, statement string) (*domain.QueryResult, error) {
	item, db, err := s.connect(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	return s.execute(ctx, actor, conversationID, source, item, db, statement, datasource.Limits{
		MaxRows: queryRows,
		Timeout: queryTimeout,
	})
}

// What a statement may cost when somebody is debugging: small on purpose. A workbench answer is
// read on screen and thrown away, and a fifty-row look at a table is what a person asked for — the
// ceiling exists for the statement that turned out to be a full scan.
const (
	debugRows    = 200
	debugMaxRows = 2000
	debugTimeout = 30 * time.Second
)

// DebugSQLInput is one statement from the SQL workbench.
type DebugSQLInput struct {
	Statement string `json:"statement"`
	// MaxRows is how many rows the reader wants; zero is the default above.
	MaxRows int `json:"maxRows"`
}

// DebugSQL runs one statement the way it was written, against a connection somebody is debugging.
//
// Two doors, and both have to open. RBAC says whether this person may run a statement on a
// connection at all; the connection's grants say whether this particular one is theirs to reach —
// a restricted connection with no row naming them is closed, which is what restricted means. The
// workbench is a console tool: nothing in the workbench offers it, and a reader there has no way to
// ask for a statement of their own.
//
// The statement is recorded before it runs, like every other one — see execute.
func (s *SourceService) DebugSQL(ctx context.Context, actor *domain.User, dataSourceID string,
	in DebugSQLInput) (*domain.QueryResult, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesQuery); err != nil {
		return nil, err
	}
	statement := strings.TrimSpace(in.Statement)
	if statement == "" {
		return nil, httpx.ValidationError(map[string]string{"statement": "A statement is required."})
	}
	item, err := s.Get(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	// The connection's own door, so a restricted one owes a grant for this person.
	item, db, err := s.openFor(ctx, personOf(actor), item, true)
	if err != nil {
		return nil, err
	}
	rows := in.MaxRows
	if rows <= 0 {
		rows = debugRows
	}
	if rows > debugMaxRows {
		rows = debugMaxRows
	}
	return s.execute(ctx, actor, "", sourceUser, item, db, statement,
		datasource.Limits{MaxRows: rows, Timeout: debugTimeout})
}

// Only the checked plan can enter the dataset execution path; arbitrary SQL must use Query.
func (s *SourceService) queryChecked(ctx context.Context, actor *domain.User,
	plan *askedQuestion) (*domain.QueryResult, error) {
	return s.executeChecked(ctx, actor, plan, sourceDataset, datasource.Limits{MaxRows: queryRows})
}

func (s *SourceService) executeChecked(ctx context.Context, actor *domain.User, plan *askedQuestion,
	origin string, limits datasource.Limits) (*domain.QueryResult, error) {
	if actor == nil || plan == nil || plan.source == nil || plan.read == nil || len(plan.read.bound) == 0 {
		return nil, httpx.NewError(http.StatusForbidden, "unchecked_query", "A dataset query needs a checked plan.")
	}
	if plan.local {
		return s.localQuery(ctx, actor, plan, origin)
	}
	statement, err := plan.statement()
	if err != nil {
		return nil, err
	}
	opened, db, err := s.open(ctx, actor, plan.source.Slug)
	if err != nil {
		return nil, err
	}
	if opened.ID != plan.source.ID || opened.Version != plan.source.Version {
		return nil, httpx.NewError(http.StatusConflict, "query_binding_changed", "The connection changed after this query was checked; ask again.")
	}
	if limits.Timeout == 0 {
		limits.Timeout = plan.read.timeoutOf()
	}
	return s.executeFor(ctx, actor, "", origin, opened, plan.read, db, statement, limits)
}

// localQuery answers a question about rows the platform keeps.
//
// There is no engine here at all: the rows are already in memory, so the question is run over them
// the way a dataframe would be — filter, group, project, order. Nothing is opened, nothing is sent,
// and the answer never leaves this process.
func (s *SourceService) localQuery(ctx context.Context, actor *domain.User,
	plan *askedQuestion, origin string) (*domain.QueryResult, error) {
	item := plan.read.singleDataset()
	if item == nil {
		return nil, httpx.NewError(422, "local_query_refused", "A query over multiple local datasets needs an external connection.")
	}
	record := domain.Query{
		ActorID:   actor.ID,
		Source:    origin,
		Statement: fmt.Sprintf("read in process: %d rows of %s", len(item.Rows), item.Slug),
	}
	plan.read.recordDatasets(&record)
	recorded, err := s.repo.StartQuery(ctx, record)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	columns, rows, runErr := frameOf(plan.plan.From.Local).answer(plan.plan)
	elapsed := time.Since(start)

	status, failure := domain.QueryOK, ""
	if runErr != nil {
		status, failure = domain.QueryFailed, runErr.Error()
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.repo.FinishQuery(finishCtx, recorded.ID, status, failure, len(rows), false, elapsed); err != nil {
		httpx.Logger(ctx).Warn("could not finish the query record", "query_id", recorded.ID, "error", err)
	}
	if runErr != nil {
		// Nothing was sent anywhere, so nothing was refused by an engine: this is the platform saying
		// what it does not read.
		return nil, httpx.NewError(422, "local_query_refused", runErr.Error())
	}
	return &domain.QueryResult{
		QueryID:    recorded.ID,
		ComputedAt: start.UTC(),
		Cached:     false,
		Columns:    columns,
		Rows:       rows,
		RowCount:   len(rows),
		ElapsedMS:  elapsed.Milliseconds(),
	}, nil
}

// Schema is what a table looks like, without the caller having to know how to ask.
//
// A list of tables, or the columns of one: the question is the same one every person asks before
// writing a query, and the answer is a different statement in every dialect. Asking it through
// here also means it is recorded like any other statement, which is the whole point of the log.
func (s *SourceService) Schema(ctx context.Context, actor *domain.User, conversationID,
	slug, table string) (*domain.QueryResult, error) {
	item, db, err := s.connect(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	statement, err := namespaceOf(item).Columns(datasource.Engine(item.Engine), table)
	if err != nil {
		return nil, incomplete(err)
	}
	result, err := s.execute(ctx, actor, conversationID, sourceSchema, item, db, statement,
		datasource.Limits{MaxRows: shapeRows, Timeout: queryTimeout})
	if err != nil {
		return nil, err
	}
	if result.Truncated {
		// A partial catalogue is worse than none: somebody would describe a table from it, and the
		// columns past the cut would be missing from every question asked afterwards.
		return nil, httpx.NewError(http.StatusUnprocessableEntity, "shape_too_large",
			"this table has more than "+strconv.Itoa(shapeRows)+" columns; point the dataset at a narrower one.")
	}
	return result, nil
}

// TableDefinition reads how the source stores one table: its keys, its partitions, how it is
// distributed, what it indexes. Nothing here is a permission — it answers "how does this read
// cheaply", which is a different question from "what may I ask of it".
func (s *SourceService) TableDefinition(ctx context.Context, actor *domain.User, slug, table string) (*domain.QueryResult, error) {
	return s.tableDefinitionInCatalog(ctx, actor, slug, "", table)
}

func (s *SourceService) tableDefinitionInCatalog(ctx context.Context, actor *domain.User, slug, catalog, table string) (*domain.QueryResult, error) {
	item, db, err := s.connect(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	var statement string
	if catalog == "" {
		statement, err = datasource.DefinitionStatement(datasource.Engine(item.Engine), item.Database, table)
	} else {
		statement, err = datasource.NewNamespace(catalog, item.Database).QualifiedTable(table)
		statement = "SHOW CREATE TABLE " + statement
	}
	if err != nil {
		return nil, err
	}
	return s.execute(ctx, actor, "", sourceDefinition, item, db, statement,
		datasource.Limits{MaxRows: definitionRows, Timeout: queryTimeout})
}

// TableColumns lists the columns of one table, for a dataset being described. It is the same
// dialect statement `datasource_schema` runs, read for names and types rather than for a model.
func (s *SourceService) TableColumns(ctx context.Context, actor *domain.User, slug,
	table string) ([]datasource.Column, error) {
	return s.tableColumnsInCatalog(ctx, actor, slug, "", table)
}

func (s *SourceService) tableColumnsInCatalog(ctx context.Context, actor *domain.User, slug, catalog, table string) ([]datasource.Column, error) {
	item, db, err := s.connect(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	if catalog != "" {
		override := *item
		override.Catalog = catalog
		item = &override
	}
	return s.tableColumnsOn(ctx, actor, item, db, table)
}

func (s *SourceService) tableColumnsOn(ctx context.Context, actor *domain.User, item *domain.DataSource, db *sql.DB, table string) ([]datasource.Column, error) {
	statement, err := namespaceOf(item).Columns(datasource.Engine(item.Engine), table)
	if err != nil {
		return nil, incomplete(err)
	}
	result, err := s.execute(ctx, actor, "", sourceSchema, item, db, statement,
		datasource.Limits{MaxRows: shapeRows, Timeout: queryTimeout})
	if err != nil {
		return nil, err
	}
	if result.Truncated {
		return nil, httpx.NewError(http.StatusUnprocessableEntity, "shape_too_large",
			table+" has more than "+strconv.Itoa(shapeRows)+" columns; point the dataset at a narrower one.")
	}
	return tableColumnsOf(datasource.Engine(item.Engine), result.Rows)
}

// Nested structure must come from source metadata, not guesses based on classification strings.
func tableColumnsOf(engine datasource.Engine, rows [][]any) ([]datasource.Column, error) {
	columns := make([]datasource.Column, 0, len(rows))
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		native := text(row[1])
		shape, err := datasource.ParseType(engine, native)
		if err != nil {
			return nil, fmt.Errorf("column %q: %w", text(row[0]), err)
		}
		columns = append(columns, datasource.Column{
			Name:     text(row[0]),
			Type:     native,
			DataType: datasource.TypeOf(engine, native),
			Shape:    &shape,
		})
	}
	return columns, nil
}

// Tables is the catalogue a dataset form offers: which schemas this connection has, and the tables
// inside them. The same dialect statement as Schema with no table named, read as names rather than
// as a result a model sees.
func (s *SourceService) Tables(ctx context.Context, actor *domain.User,
	slug, schema string) ([]datasource.Table, error) {
	item, db, err := s.connect(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	return s.tablesOn(ctx, actor, item, db, schema)
}

func (s *SourceService) tablesOn(ctx context.Context, actor *domain.User, item *domain.DataSource, db *sql.DB, schema string) ([]datasource.Table, error) {
	// The schema in the request wins over the connection's own, and none at all means the
	// connection's: a form picks a schema first, and then asks for what is inside it.
	where := namespaceOf(item)
	if picked := strings.TrimSpace(schema); picked != "" {
		where.Database = picked
	}
	statement, err := where.Tables(datasource.Engine(item.Engine))
	if err != nil {
		return nil, incomplete(err)
	}
	result, err := s.execute(ctx, actor, "", sourceSchema, item, db, statement,
		datasource.Limits{MaxRows: shapeRows, Timeout: queryTimeout})
	if err != nil {
		return nil, err
	}
	if result.Truncated {
		return nil, httpx.NewError(http.StatusUnprocessableEntity, "shape_too_large",
			"this connection has more than "+strconv.Itoa(shapeRows)+" tables; give the dataset a schema of its own.")
	}
	return where.ReadTables(result.Rows), nil
}

// Schemas is the first half of the catalogue a dataset form offers: which databases this connection
// can read. The tables are asked for afterwards, inside one of them.
func (s *SourceService) Schemas(ctx context.Context, actor *domain.User,
	slug string) ([]datasource.Table, error) {
	item, db, err := s.connect(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	return s.schemasOn(ctx, actor, item, db)
}

func (s *SourceService) schemasOn(ctx context.Context, actor *domain.User, item *domain.DataSource, db *sql.DB) ([]datasource.Table, error) {
	where := namespaceOf(item)
	statement, err := where.Schemas(datasource.Engine(item.Engine))
	if err != nil {
		return nil, incomplete(err)
	}
	result, err := s.execute(ctx, actor, "", sourceSchema, item, db, statement,
		datasource.Limits{MaxRows: shapeRows, Timeout: queryTimeout})
	if err != nil {
		return nil, err
	}
	if result.Truncated {
		return nil, httpx.NewError(http.StatusUnprocessableEntity, "shape_too_large",
			"this connection has more than "+strconv.Itoa(shapeRows)+" schemas; give the dataset a schema of its own.")
	}
	return where.ReadSchemas(result.Rows), nil
}

// StatementColumns asks a statement what it returns, without reading it: a virtual dataset has no
// catalogue entry to look up, so the only honest answer comes from the query itself.
func (s *SourceService) StatementColumns(ctx context.Context, actor *domain.User, slug,
	statement string) ([]datasource.Column, error) {
	item, db, err := s.connect(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	return datasource.Describe(ctx, datasource.Engine(item.Engine), db, statement, queryTimeout)
}

// namespaceOf is where a connection reads. Every question about a catalogue goes through it, so the
// one place that knows a catalog has three parts is the namespace rather than each caller.
func namespaceOf(item *domain.DataSource) datasource.Namespace {
	return datasource.NewNamespace(item.Catalog, item.Database)
}

// incomplete is a form that has not said where to look: the sentence names the field, and 422 says
// it is the caller's to fix rather than a fault on this side.
func incomplete(err error) error {
	return httpx.NewError(http.StatusUnprocessableEntity, "datasource_incomplete", err.Error())
}

// text reads a value the driver handed back as a string, without inventing one for a NULL.
func text(value any) string {
	if value == nil {
		return ""
	}
	if typed, ok := value.(string); ok {
		return typed
	}
	return fmt.Sprint(value)
}

// connect resolves what the caller named and opens it: the two checks every statement of one's own
// makes, and the handle they share. Both answers are about the person, not the connection — may they
// run a statement at all, and may they run it through this one.
//
// A dataset does not come through here. Asking a described table is a different permission from
// writing SQL, and requiring both would mean the semantic layer could only ever be given to people
// who are already trusted with the connection — which is the one thing it exists to avoid.
func (s *SourceService) connect(ctx context.Context, actor *domain.User,
	slug string) (*domain.DataSource, *sql.DB, error) {
	if actor == nil {
		return nil, nil, httpx.ErrForbidden
	}
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesUpdate); err != nil {
		return nil, nil, err
	}
	return s.openConnection(ctx, personOf(actor), slug, true)
}

// principal is the side a grant is checked against: a person, or a group.
type principal struct {
	kind string
	id   string
}

func personOf(actor *domain.User) principal {
	return principal{kind: string(domain.PrincipalUser), id: actor.ID}
}

// open resolves a connection for somebody asking through a dataset: switched on, and nothing else.
//
// Two axes decide who may read a row, and they are deliberately not the same list. Who may use a
// connection is the connection's business — that list is about raw SQL and about the shape of a
// database. Who may ask a dataset is the dataset's: its columns, its measures, its grants. A dataset
// is the narrower thing, so a person granted it does not need the connection's list as well — asking
// for both would mean the semantic layer could only be handed to people already trusted with the
// whole connection, which is the one thing it exists to avoid.
//
// Publishing checks the editor's connection access. Querying a published dataset checks its Access grants.
func (s *SourceService) open(ctx context.Context, actor *domain.User,
	slug string) (*domain.DataSource, *sql.DB, error) {
	if actor == nil {
		return nil, nil, httpx.ErrForbidden
	}
	return s.openConnection(ctx, personOf(actor), slug, false)
}

// openConnection is the one place a connection is opened. `granted` says whether the caller is
// coming through the connection's own door — an ad-hoc statement, a schema read — and therefore owes
// the connection's grant list; a dataset does not.
func (s *SourceService) openConnection(ctx context.Context, who principal,
	slug string, granted bool) (*domain.DataSource, *sql.DB, error) {
	item, err := s.repo.DataSourceBySlug(ctx, strings.TrimSpace(slug))
	if err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			// The hint lists what this person may reach; a group is not a reader, so it gets none.
			hintFor := ""
			if who.kind == string(domain.PrincipalUser) {
				hintFor = who.id
			}
			return nil, nil, httpx.NewError(404, "datasource_not_found",
				fmt.Sprintf("no data source named %q. Available: %s", slug, s.available(ctx, hintFor)))
		}
		return nil, nil, err
	}
	return s.openFor(ctx, who, item, granted)
}

// openFor is the second half of openConnection, for a caller that already has the row: the SQL
// workbench names a connection by id, and reading it again by slug would be a second lookup of a
// decision already made. It is also the only place that decides a connection may be opened at all —
// switched on, and, when the connection is restricted, that this side has a grant for it.
func (s *SourceService) openFor(ctx context.Context, who principal, item *domain.DataSource,
	granted bool) (*domain.DataSource, *sql.DB, error) {
	if err := s.checkSourceAccess(ctx, who, item, granted); err != nil {
		return nil, nil, err
	}
	password, err := s.password(ctx, item.ID)
	if err != nil {
		return nil, nil, err
	}
	db, err := s.pool.Open(item.ID, configOf(item, password))
	if err != nil {
		return nil, nil, err
	}
	return item, db, nil
}

func (s *SourceService) checkSourceAccess(ctx context.Context, who principal, item *domain.DataSource, granted bool) error {
	if !item.Enabled {
		return httpx.NewError(409, "datasource_disabled",
			fmt.Sprintf("data source %q is turned off", item.Slug))
	}
	if granted && item.Restricted {
		allowed, err := s.repo.CanQueryDatasourceFor(ctx, item.ID, who.kind, who.id)
		if err != nil {
			return err
		}
		if !allowed {
			return httpx.NewError(403, "forbidden",
				fmt.Sprintf("you do not have access to data source %q", item.Slug))
		}
	}

	return nil
}

// execute runs one statement on an open connection and records it, whichever face asked.
func (s *SourceService) execute(ctx context.Context, actor *domain.User, conversationID,
	source string, item *domain.DataSource, db *sql.DB, statement string,
	limits datasource.Limits) (*domain.QueryResult, error) {
	return s.executeFor(ctx, actor, conversationID, source, item, nil, db, statement, limits)
}

// executeFor records every dataset read by a compiled statement.
func (s *SourceService) executeFor(ctx context.Context, actor *domain.User, conversationID,
	source string, item *domain.DataSource, scope *scopeSet, db *sql.DB, statement string,
	limits datasource.Limits) (*domain.QueryResult, error) {
	record := domain.Query{
		DataSourceID:   item.ID,
		DataSourceSlug: item.Slug,
		ActorID:        actor.ID,
		ConversationID: conversationID,
		Source:         source,
		Statement:      statement,
	}
	if scope != nil {
		scope.recordDatasets(&record)
	}
	recorded, err := s.repo.StartQuery(ctx, record)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	result, runErr := datasource.Query(ctx, db, statement, limits)
	elapsed := time.Since(start)
	if limits.CancelStarRocks && datasource.StarRocksQueryTimedOut(runErr) {
		runErr = errors.Join(runErr, context.DeadlineExceeded)
	}

	status, failure := domain.QueryOK, ""
	if runErr != nil {
		// A statement nobody is waiting for any more is a decision rather than a failure, and a
		// history that calls it failed is a history nobody can read.
		status = domain.QueryFailed
		if errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
			status = domain.QueryCancelled
		}
		failure = runErr.Error()
	}

	// The outcome is written with its own deadline. The request's context is exactly what runs
	// out on a slow query, and "this one took too long" is the record most worth having.
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.repo.FinishQuery(finishCtx, recorded.ID, status, failure, len(result.Rows),
		result.Truncated, elapsed); err != nil {
		httpx.Logger(ctx).Warn("could not finish the query record", "query_id", recorded.ID,
			"error", err)
	}

	logger := httpx.Logger(ctx)
	if runErr != nil {
		logger.Info("query failed", "actor_id", actor.ID, "datasource", item.Slug,
			"query_id", recorded.ID, "source", source, "error", failure)
		if status == domain.QueryFailed {
			// The database read the statement and refused it: what has to change is the statement,
			// not the platform. Passing the engine's own words on is the only way the caller — a
			// person or an agent — can tell which part of it was wrong.
			return nil, httpx.NewError(422, "statement_refused", failure)
		}
		if errors.Is(runErr, context.DeadlineExceeded) {
			// The engine did not finish within the execution budget. The caller needs to know
			// that the query can be narrowed or given more time.
			wall := "its wall clock"
			if limits.Timeout > 0 {
				wall = limits.Timeout.String()
			}
			return nil, httpx.NewError(http.StatusFailedDependency, "query_timeout",
				"this statement was still running after "+wall+
					"; narrow the question, or give the dataset a longer query timeout")
		}
		return nil, runErr
	}
	logger.Info("query ran", "actor_id", actor.ID, "datasource", item.Slug, "query_id", record.ID,
		"source", source, "rows", len(result.Rows), "truncated", result.Truncated,
		"elapsed_ms", elapsed.Milliseconds())

	return &domain.QueryResult{
		// The id a record gets when it is written, not the one it had before: the caller's copy is
		// built here, so a result naming an empty id points at nothing in the trail.
		QueryID:    recorded.ID,
		ComputedAt: start.UTC(),
		Cached:     false,
		SQL:        statement,
		Source:     source,
		Columns:    result.Columns,
		Rows:       result.Rows,
		RowCount:   len(result.Rows),
		Truncated:  result.Truncated,
		ElapsedMS:  elapsed.Milliseconds(),
	}, nil
}

// Reachable is what this person may query — the answer `datasource_list` hands a run, and the
// same list a wrong slug is corrected with. One query and one rule: a list that names a
// connection the call would then be refused is worse than no list.
func (s *SourceService) Reachable(ctx context.Context,
	actor *domain.User) ([]domain.DataSourceSummary, error) {
	groups, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	return s.repo.ReachableDataSources(ctx, actor.ID, groups)
}

// available is the list a wrong slug gets back. A model that guessed a name is one sentence away
// from the right one, and making it read a schema to find out is a round trip it did not need.
func (s *SourceService) available(ctx context.Context, userID string) string {
	groups, err := s.groups.GroupsOf(ctx, userID)
	if err != nil {
		return "none are configured"
	}
	items, err := s.repo.ReachableDataSources(ctx, userID, groups)
	if err != nil || len(items) == 0 {
		return "none are configured"
	}
	slugs := make([]string, 0, len(items))
	for _, item := range items {
		slugs = append(slugs, item.Slug)
	}
	return strings.Join(slugs, ", ")
}
