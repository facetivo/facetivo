package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	sqlWorkers      = 6
	sqlRunRows      = 2000
	sqlRunBytes     = 4 * 1024 * 1024
	sqlRunSets      = 32
	sqlRunRetention = time.Hour
	sqlRunLease     = 15 * time.Second
)

type SQLRunInput struct {
	SQL       string `json:"sql"`
	GroupID   string `json:"groupId,omitempty"`
	DomainID  string `json:"domainId,omitempty"`
	Script    bool   `json:"script,omitempty"`
	MaxRows   int    `json:"maxRows,omitempty"`
	SubmitKey string `json:"submitKey"`
}

type SQLRun struct {
	ID               string         `json:"id"`
	SQL              string         `json:"sql"`
	GroupID          string         `json:"groupId,omitempty"`
	DomainID         string         `json:"domainId,omitempty"`
	SourceID         string         `json:"-"`
	Engine           string         `json:"-"`
	Script           bool           `json:"script"`
	MaxRows          int            `json:"maxRows"`
	TimeoutSeconds   int            `json:"timeoutSeconds"`
	Status           string         `json:"status"`
	QueuedAt         time.Time      `json:"queuedAt"`
	StartedAt        *time.Time     `json:"startedAt,omitempty"`
	FinishedAt       *time.Time     `json:"finishedAt,omitempty"`
	ExpiresAt        *time.Time     `json:"expiresAt,omitempty"`
	Error            *httpx.Error   `json:"error,omitempty"`
	ResultsTruncated bool           `json:"resultsTruncated"`
	Results          []SQLRunResult `json:"results,omitempty"`

	actorID      string
	surface      string
	binding      string
	boundSQL     string
	queueTimeout int
}

type SQLRunPolicy struct {
	Concurrency      int `json:"concurrency"`
	QueueTimeout     int `json:"queueTimeoutSeconds"`
	ExecutionTimeout int `json:"executionTimeoutSeconds"`
}

func defaultSQLRunPolicy(engine string) SQLRunPolicy {
	return SQLRunPolicy{Concurrency: 2, QueueTimeout: 30 * 60, ExecutionTimeout: sqlEngineTimeout(engine)}
}

type SQLRunResult struct {
	Position     int          `json:"position"`
	Kind         string       `json:"kind"`
	Columns      []string     `json:"columns,omitempty"`
	RowCount     int          `json:"rowCount"`
	Truncated    bool         `json:"truncated"`
	Command      string       `json:"command,omitempty"`
	AffectedRows *int64       `json:"affectedRows,omitempty"`
	Error        *httpx.Error `json:"error,omitempty"`
}

type SQLRunService struct {
	repo     *Repo
	sources  *SourceService
	datasets *DatasetService
	user     func(context.Context, string) (*domain.User, error)
	wake     chan struct{}
}

func NewSQLRuns(repo *Repo, sources *SourceService, datasets *DatasetService,
	user func(context.Context, string) (*domain.User, error)) *SQLRunService {
	return &SQLRunService{repo: repo, sources: sources, datasets: datasets, user: user, wake: make(chan struct{}, sqlWorkers)}
}

func (s *SQLRunService) Start(ctx context.Context) func() {
	var workers sync.WaitGroup
	for range sqlWorkers {
		workers.Go(func() { s.worker(ctx) })
	}
	workers.Go(func() { s.sweep(ctx) })
	return workers.Wait
}

func (s *SQLRunService) submit(ctx context.Context, actor *domain.User, surface, sourceID string, in SQLRunInput) (*SQLRun, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	in.SQL = strings.TrimSpace(in.SQL)
	in.GroupID = strings.TrimSpace(in.GroupID)
	in.DomainID = strings.TrimSpace(in.DomainID)
	if in.SQL == "" || len(in.SQL) > 64*1024 {
		return nil, httpx.ValidationError(map[string]string{"sql": "Enter a SQL statement or script up to 64 KB."})
	}
	key, err := uuid.Parse(in.SubmitKey)
	if err != nil {
		return nil, httpx.ValidationError(map[string]string{"submitKey": "Supply a request ID to submit the query."})
	}
	run := SQLRun{
		ID: platformdb.NewID(), SQL: in.SQL, GroupID: in.GroupID, DomainID: in.DomainID,
		SourceID: sourceID, Script: in.Script, MaxRows: min(in.MaxRows, sqlRunRows), surface: surface, actorID: actor.ID,
	}
	if run.MaxRows <= 0 {
		run.MaxRows = 500
	}
	var datasetTimeout time.Duration
	if surface == "admin" {
		if in.GroupID != "" || in.DomainID != "" {
			return nil, httpx.ValidationError(map[string]string{"sql": "Data source SQL uses the selected connection."})
		}
		source, err := s.adminSource(ctx, actor, run.SourceID)
		if err != nil {
			return nil, err
		}
		run.SourceID, run.Engine = source.ID, source.Engine
		if run.Script && !datasource.SupportsSQLScript(datasource.Engine(run.Engine)) {
			return nil, httpx.ValidationError(map[string]string{"sql": "Execute the current statement on this connection."})
		}
		run.binding = rawSQLBinding(source)
	} else {
		if in.Script {
			return nil, httpx.ValidationError(map[string]string{"sql": "Submit one dataset statement at a time."})
		}
		pins := map[int]int64{}
		plan, d, err := s.datasetPlanWithPins(ctx, actor, &run, pins)
		if err != nil {
			return nil, err
		}
		run.DomainID = d
		run.SourceID, run.Engine = plan.source.ID, plan.source.Engine
		run.binding = plan.answerKey()
		if len(pins) != 0 {
			run.boundSQL = pinDefinitions(run.SQL, pins)
		}
		datasetTimeout = plan.read.timeout
	}
	policy, err := s.repo.sqlRunPolicy(ctx, run.SourceID, run.Engine)
	if err != nil {
		return nil, err
	}
	run.TimeoutSeconds, run.queueTimeout = policy.ExecutionTimeout, policy.QueueTimeout
	if datasetTimeout > 0 {
		run.TimeoutSeconds = min(run.TimeoutSeconds, max(1, int(datasetTimeout/time.Second)))
	}
	queued, err := s.repo.enqueueSQLRun(ctx, run, key.String())
	if err != nil {
		return nil, err
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return queued, nil
}

func sqlEngineTimeout(engine string) int {
	switch datasource.Engine(engine) {
	case datasource.StarRocks, datasource.ClickHouse, datasource.Doris:
		return 30 * 60
	default:
		return 30
	}
}

func rawSQLBinding(source *domain.DataSource) string {
	return fmt.Sprintf("%s:%d", source.ID, source.Version)
}

func (s *SQLRunService) adminSource(ctx context.Context, actor *domain.User, sourceID string) (*domain.DataSource, error) {
	if err := authorization.Require(ctx, s.sources.authz, actor, domain.PermDataSourcesQuery); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(sourceID); err != nil {
		return nil, httpx.ErrNotFound
	}
	source, err := s.sources.Get(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	return source, s.sources.checkSourceAccess(ctx, personOf(actor), source, true)
}

func (s *SQLRunService) datasetPlan(ctx context.Context, actor *domain.User, run *SQLRun) (*askedQuestion, string, error) {
	return s.datasetPlanWithPins(ctx, actor, run, nil)
}

func (s *SQLRunService) datasetPlanWithPins(ctx context.Context, actor *domain.User, run *SQLRun, pins map[int]int64) (*askedQuestion, string, error) {
	statement := run.boundSQL
	if statement == "" {
		statement = run.SQL
	}
	question, declared, domainID, err := s.datasets.resolveSQLWithPins(ctx, actor, run.GroupID, run.DomainID, statement, pins)
	if err != nil {
		return nil, "", err
	}
	plan, err := s.datasets.prepareBound(ctx, actor, *question, declared, domainID)
	if err != nil {
		return nil, "", err
	}
	if !plan.local {
		if err := s.sources.checkSourceAccess(ctx, personOf(actor), plan.source, false); err != nil {
			return nil, "", err
		}
	}
	return plan, domainID, nil
}

func (s *SQLRunService) authorizeResult(ctx context.Context, actor *domain.User, run *SQLRun) error {
	if run.surface == "admin" {
		source, err := s.adminSource(ctx, actor, run.SourceID)
		if err != nil {
			return err
		}
		if rawSQLBinding(source) != run.binding {
			return changedSQLBinding()
		}
		return nil
	}
	plan, _, err := s.datasetPlan(ctx, actor, run)
	if err != nil {
		return err
	}
	if plan.answerKey() != run.binding {
		return changedSQLBinding()
	}
	return nil
}

func changedSQLBinding() error {
	return httpx.NewError(http.StatusConflict, "query_binding_changed", "The query's data source or datasets changed. Submit the query again.")
}

func (s *SQLRunService) worker(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		run, lease, err := s.repo.claimSQLRun(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("claim SQL run", "error", err)
		}
		if run != nil {
			s.execute(ctx, run, lease)
			continue
		}
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-tick.C:
		}
	}
}

func (s *SQLRunService) execute(parent context.Context, run *SQLRun, lease time.Time) {
	ctx, cancel := context.WithTimeout(parent, time.Duration(run.TimeoutSeconds)*time.Second)
	defer cancel()
	monitor, stopMonitor := context.WithCancel(parent)
	done := make(chan bool, 1)
	go func() {
		tick := time.NewTicker(300 * time.Millisecond)
		defer tick.Stop()
		var cancelled bool
		checkLease := lease
		for {
			select {
			case <-monitor.Done():
				done <- cancelled
				return
			case <-tick.C:
				var state string
				var err error
				if time.Until(checkLease) > sqlRunLease/2 {
					state, err = s.repo.leasedSQLRunStatus(monitor, run.ID, checkLease)
				} else {
					var next time.Time
					next, state, err = s.repo.heartbeatSQLRun(monitor, run.ID, checkLease)
					if err == nil {
						checkLease = next
					}
				}
				cancelled = state == "cancelling"
				if cancelled || (err != nil && (errors.Is(err, sql.ErrNoRows) || time.Now().After(checkLease))) {
					cancel()
					done <- cancelled
					return
				}
			}
		}
	}()
	position, size, cut := 0, 0, false
	emit := func(result datasource.SQLResult) error {
		defer func() { position++ }()
		if position >= sqlRunSets || size >= sqlRunBytes {
			cut = true
			return nil
		}
		info := SQLRunResult{Position: position, Kind: result.Kind, Columns: result.Columns,
			Command: result.Command, AffectedRows: result.AffectedRows, Truncated: result.Truncated}
		encoded, err := json.Marshal(result.Rows)
		if err != nil {
			return err
		}
		for len(encoded) > sqlRunBytes-size && len(result.Rows) > 0 {
			result.Rows = result.Rows[:len(result.Rows)/2]
			info.Truncated = true
			encoded, err = json.Marshal(result.Rows)
			if err != nil {
				return err
			}
		}
		info.RowCount = len(result.Rows)
		if info.RowCount == 0 {
			encoded = []byte("[]")
		}
		if err := s.repo.appendSQLResult(ctx, run.ID, info, encoded); err != nil {
			return err
		}
		size += len(encoded)
		return nil
	}
	err := s.executeRun(ctx, run, emit)
	stopMonitor()
	cancelRequested := <-done
	problem := runError(err)
	state := "succeeded"
	switch {
	case err == nil:
	case parent.Err() != nil:
		state = "interrupted"
	case cancelRequested:
		state = "cancelled"
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded),
		problem != nil && problem.Code == "query_timeout":
		state = "timed_out"
	default:
		state = "failed"
	}
	finish, stop := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer stop()
	var errorResult *SQLRunResult
	var statementFailure *sqlScriptStatementError
	if state == "failed" && errors.As(err, &statementFailure) {
		errorResult = &SQLRunResult{Position: position, Kind: "error", Error: problem}
	}
	if finishErr := s.repo.finishSQLRun(finish, run.ID, state, problem, cut, errorResult); finishErr != nil {
		slog.Error("finish SQL run", "run_id", run.ID, "error", finishErr)
	}
}

type sqlScriptStatementError struct {
	problem *httpx.Error
}

func (e *sqlScriptStatementError) Error() string { return e.problem.Error() }
func (e *sqlScriptStatementError) Unwrap() error { return e.problem }

func runError(err error) *httpx.Error {
	if err == nil {
		return nil
	}
	var problem *httpx.Error
	if errors.As(err, &problem) {
		return problem
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return httpx.NewError(http.StatusInternalServerError, "sql_run_failed", "Could not complete the SQL run.")
}

func (s *SQLRunService) executeRun(ctx context.Context, run *SQLRun, emit func(datasource.SQLResult) error) error {
	actor, err := s.user(ctx, run.actorID)
	if err != nil {
		return err
	}
	if actor == nil || actor.Status != domain.StatusActive || actor.MustChangePassword {
		return httpx.ErrForbidden
	}
	if run.surface == "admin" {
		return s.executeAdmin(ctx, actor, run, emit)
	}
	plan, _, err := s.datasetPlan(ctx, actor, run)
	if err != nil {
		return err
	}
	if plan.answerKey() != run.binding {
		return changedSQLBinding()
	}
	// Fetch one extra row to distinguish an exact preview from a truncated result.
	if !plan.question.LimitZero && (plan.question.Limit <= 0 || plan.question.Limit > run.MaxRows) {
		if plan.local {
			plan.question.Limit = run.MaxRows + 1
		} else {
			plan.query.Limit = run.MaxRows + 1
		}
	}
	answer, err := s.sources.executeChecked(ctx, actor, plan, "dataset_sql", datasource.Limits{
		MaxRows: run.MaxRows, MaxBytes: datasource.SQLResultBytes, Timeout: time.Duration(run.TimeoutSeconds) * time.Second,
		CancelStarRocks: datasource.Engine(run.Engine) == datasource.StarRocks,
	})
	if err != nil {
		return err
	}
	result := datasource.SQLResult{Kind: "table", Columns: answer.Columns, Truncated: answer.Truncated}
	if !plan.local {
		result.Rows = answer.Rows
		return emit(result)
	}
	size := 0
	for _, row := range answer.Rows {
		encoded, err := json.Marshal(row)
		if err != nil {
			return err
		}
		if len(result.Rows) >= run.MaxRows || size+len(encoded)+1 > datasource.SQLResultBytes {
			result.Truncated = true
			break
		}
		size += len(encoded) + 1
		result.Rows = append(result.Rows, row)
	}
	return emit(result)
}

func (s *SQLRunService) executeAdmin(ctx context.Context, actor *domain.User, run *SQLRun, emit func(datasource.SQLResult) error) error {
	source, err := s.adminSource(ctx, actor, run.SourceID)
	if err != nil {
		return err
	}
	if rawSQLBinding(source) != run.binding {
		return changedSQLBinding()
	}
	source, conn, err := s.sources.openFor(ctx, personOf(actor), source, true)
	if err != nil {
		return err
	}
	log, err := s.repo.StartQuery(ctx, domain.Query{ActorID: actor.ID, Source: "datasource_sql",
		DataSourceID: source.ID, DataSourceSlug: source.Slug, Statement: run.SQL})
	if err != nil {
		return err
	}
	begin := time.Now()
	count, truncated := 0, false
	var saveError error
	err = datasource.RunSQL(ctx, conn, datasource.Engine(source.Engine), run.SQL, run.Script, run.MaxRows, func(result datasource.SQLResult) error {
		count += len(result.Rows)
		truncated = truncated || result.Truncated
		saveError = emit(result)
		return saveError
	})
	timedOut := datasource.Engine(source.Engine) == datasource.StarRocks && datasource.StarRocksQueryTimedOut(err)
	state, message := domain.QueryOK, ""
	if err != nil {
		state, message = domain.QueryFailed, err.Error()
		if ctx.Err() != nil || timedOut {
			state = domain.QueryCancelled
		}
	}
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err := s.repo.FinishQuery(finish, log.ID, state, message, count, truncated, time.Since(begin)); err != nil {
		slog.Error("finish SQL run audit", "run_id", run.ID, "error", err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if timedOut {
		return httpx.NewError(http.StatusFailedDependency, "query_timeout", err.Error())
	}
	if saveError != nil {
		return saveError
	}
	if err != nil {
		problem := httpx.NewError(http.StatusUnprocessableEntity, "statement_refused", err.Error())
		var pg *pgconn.PgError
		if errors.As(err, &pg) {
			if pg.Position > 0 {
				problem.Fields = map[string]string{"position": fmt.Sprint(pg.Position)}
			}
			if run.Script && (pg.SeverityUnlocalized == "ERROR" || pg.SeverityUnlocalized == "" && pg.Severity == "ERROR") {
				return &sqlScriptStatementError{problem: problem}
			}
		}
		return problem
	}
	return nil
}

func (s *SQLRunService) sweep(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := s.repo.sweepSQLRuns(ctx); err != nil && ctx.Err() == nil {
			slog.Error("clean up SQL runs", "error", err)
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
}
