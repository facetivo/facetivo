package sqlruns

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (r *Repo) sqlRunPolicy(ctx context.Context, sourceID, engine string) (SQLRunPolicy, error) {
	policy := defaultSQLRunPolicy(engine)
	if sourceID == "" {
		return policy, nil
	}
	err := r.db.QueryRowContext(ctx, `SELECT concurrency, queue_timeout_seconds, execution_timeout_seconds
		FROM sql_run_policies WHERE source_id=$1`, sourceID).Scan(&policy.Concurrency, &policy.QueueTimeout, &policy.ExecutionTimeout)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return policy, err
}

func (r *Repo) saveSQLRunPolicy(ctx context.Context, sourceID string, policy SQLRunPolicy) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO sql_run_policies (source_id,concurrency,queue_timeout_seconds,execution_timeout_seconds)
		VALUES ($1,$2,$3,$4) ON CONFLICT (source_id) DO UPDATE SET concurrency=EXCLUDED.concurrency,
		queue_timeout_seconds=EXCLUDED.queue_timeout_seconds, execution_timeout_seconds=EXCLUDED.execution_timeout_seconds`,
		sourceID, policy.Concurrency, policy.QueueTimeout, policy.ExecutionTimeout)
	return err
}

const sqlRunColumns = `id::text, actor_id::text, surface, group_id, domain_id, source_id, engine,
	statement, script, max_rows, binding, timeout_seconds, status, queued_at, started_at, finished_at,
	error, results_truncated`

// The execution worker only needs the fields shared by both registrations.
const datasetQueryColumns = `id::text, actor_id::text, ''::text, group_id, domain_id, source_id, engine,
	statement, false, max_rows, binding, timeout_seconds, status, queued_at, started_at, finished_at,
	error, false`

func runTable(temporary bool) string {
	if temporary {
		return "dataset_query_runs"
	}
	return "sql_runs"
}

func scanSQLRun(row interface{ Scan(...any) error }, temporary bool) (*SQLRun, error) {
	run := SQLRun{temporary: temporary}
	var failure []byte
	if err := row.Scan(&run.ID, &run.actorID, &run.surface, &run.GroupID, &run.DomainID, &run.SourceID,
		&run.Engine, &run.SQL, &run.Script, &run.MaxRows, &run.binding, &run.TimeoutSeconds, &run.Status,
		&run.QueuedAt, &run.StartedAt, &run.FinishedAt, &failure, &run.ResultsTruncated); err != nil {
		return nil, err
	}
	if len(failure) > 0 {
		if err := json.Unmarshal(failure, &run.Error); err != nil {
			return nil, err
		}
	}
	if run.FinishedAt != nil {
		retention := sqlRunRetention
		if run.temporary {
			retention = queryRetention
		}
		expiry := run.FinishedAt.Add(retention)
		run.ExpiresAt = &expiry
	}
	return &run, nil
}

func (r *Repo) enqueueSQLRun(ctx context.Context, run SQLRun, key string) (*SQLRun, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(671215292, hashtext($1))`, run.actorID); err != nil {
		return nil, err
	}
	var row *sql.Row
	if run.temporary {
		row = tx.QueryRowContext(ctx, `SELECT `+datasetQueryColumns+`
			FROM dataset_query_runs WHERE actor_id=$1 AND submit_key=$2`, run.actorID, key)
	} else {
		row = tx.QueryRowContext(ctx, `SELECT `+sqlRunColumns+`
			FROM sql_runs WHERE actor_id=$1 AND surface=$2 AND submit_key=$3`, run.actorID, run.surface, key)
	}
	found, err := scanSQLRun(row, run.temporary)
	if err == nil {
		if found.SQL != run.SQL || found.GroupID != run.GroupID || found.DomainID != run.DomainID ||
			found.SourceID != run.SourceID || found.Script != run.Script || found.MaxRows != run.MaxRows {
			return nil, httpx.ErrConflict
		}
		return found, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var pending int
	err = tx.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM sql_runs WHERE actor_id=$1 AND status IN ('queued','running','cancelling')) +
		(SELECT count(*) FROM dataset_query_runs WHERE actor_id=$1 AND status IN ('queued','running'))`, run.actorID).Scan(&pending)
	if err != nil {
		return nil, err
	}
	if pending >= 12 {
		return nil, httpx.NewError(http.StatusTooManyRequests, "sql_queue_full", "Finish or cancel a query before submitting another.")
	}
	if run.temporary {
		row = tx.QueryRowContext(ctx, `INSERT INTO dataset_query_runs
			(id, actor_id, group_id, domain_id, source_id, engine, statement, max_rows, binding, timeout_seconds, submit_key, queue_timeout_seconds)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING `+datasetQueryColumns,
			run.ID, run.actorID, run.GroupID, run.DomainID, run.SourceID, run.Engine, run.SQL, run.MaxRows,
			run.binding, run.TimeoutSeconds, key, run.queueTimeout)
	} else {
		row = tx.QueryRowContext(ctx, `INSERT INTO sql_runs
			(id, actor_id, surface, group_id, domain_id, source_id, engine, statement, script, max_rows,
			binding, timeout_seconds, submit_key, queue_timeout_seconds) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
			RETURNING `+sqlRunColumns, run.ID, run.actorID, run.surface, run.GroupID, run.DomainID,
			run.SourceID, run.Engine, run.SQL, run.Script, run.MaxRows, run.binding, run.TimeoutSeconds, key, run.queueTimeout)
	}
	found, err = scanSQLRun(row, run.temporary)
	if err != nil {
		return nil, err
	}
	return found, tx.Commit()
}

func (r *Repo) claimSQLRun(ctx context.Context) (*SQLRun, time.Time, error) {
	var lease time.Time
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, lease, err
	}
	defer tx.Rollback()
	var locked bool
	if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(671215292, 1)`).Scan(&locked); err != nil || !locked {
		return nil, lease, err
	}
	// The advisory lock makes this admission decision shared by every worker and both queues.
	var id string
	var temporary bool
	err = tx.QueryRowContext(ctx, `WITH active AS MATERIALIZED (
			SELECT source_id FROM sql_runs WHERE status IN ('running','cancelling') AND lease_until > now()
			UNION ALL
			SELECT source_id FROM dataset_query_runs WHERE status='running' AND lease_until > now()
		), queued AS (
			SELECT id, source_id, queued_at, false AS temporary FROM sql_runs
			WHERE status='queued' AND queued_at > now()-make_interval(secs => queue_timeout_seconds)
			UNION ALL
			SELECT id, source_id, queued_at, true AS temporary FROM dataset_query_runs
			WHERE status='queued' AND queued_at > now()-make_interval(secs => queue_timeout_seconds)
		)
		SELECT id, temporary FROM queued
		WHERE (SELECT count(*) FROM active) < $1
		  AND (SELECT count(*) FROM active WHERE active.source_id=queued.source_id) <
			COALESCE((SELECT concurrency FROM sql_run_policies WHERE source_id=NULLIF(queued.source_id,'')::uuid), 2)
		ORDER BY queued_at, id LIMIT 1`, sqlWorkers).Scan(&id, &temporary)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, lease, nil
	}
	if err != nil {
		return nil, lease, err
	}
	table, columns := runTable(temporary), sqlRunColumns
	if temporary {
		columns = datasetQueryColumns
	}
	run, err := scanSQLRun(tx.QueryRowContext(ctx, `UPDATE `+table+` SET status='running', started_at=now(),
		lease_until=now() + make_interval(secs => $2)
		WHERE id IN (SELECT id FROM `+table+` WHERE id=$1 AND status='queued' FOR UPDATE SKIP LOCKED)
		RETURNING `+columns, id, sqlRunLease.Seconds()), temporary)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, lease, nil
	}
	if err != nil {
		return nil, lease, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT lease_until FROM `+table+` WHERE id=$1`, run.ID).Scan(&lease); err != nil {
		return nil, lease, err
	}
	if err := tx.Commit(); err != nil {
		return nil, lease, err
	}
	return run, lease, nil
}

func (r *Repo) heartbeatSQLRun(ctx context.Context, run *SQLRun, lease time.Time) (time.Time, string, error) {
	var renewed time.Time
	var state string
	err := r.db.QueryRowContext(ctx, `UPDATE `+runTable(run.temporary)+` SET lease_until=now()+make_interval(secs => $3)
		WHERE id=$1 AND lease_until=$2 AND lease_until > now() AND status IN ('running','cancelling')
		RETURNING lease_until, status`, run.ID, lease, sqlRunLease.Seconds()).Scan(&renewed, &state)
	return renewed, state, err
}

func (r *Repo) leasedSQLRunStatus(ctx context.Context, run *SQLRun, lease time.Time) (string, error) {
	var state string
	err := r.db.QueryRowContext(ctx, `SELECT status FROM `+runTable(run.temporary)+`
		WHERE id=$1 AND lease_until=$2 AND lease_until > now()`, run.ID, lease).Scan(&state)
	return state, err
}

func (r *Repo) finishSQLRun(ctx context.Context, id, state string, failure *httpx.Error, truncated bool, errorResult *SQLRunResult) error {
	problem, err := json.Marshal(failure)
	if err != nil {
		return err
	}
	var metadata any
	position := 0
	if errorResult != nil {
		encoded, err := json.Marshal(errorResult)
		if err != nil {
			return err
		}
		position, metadata = errorResult.Position, string(encoded)
	}
	_, err = r.db.ExecContext(ctx, `WITH finished AS (
		UPDATE sql_runs SET
			status=CASE WHEN status='cancelling' AND $2='failed' AND $3::jsonb='null'::jsonb THEN 'cancelled' ELSE $2 END,
			error=NULLIF($3::jsonb,'null'::jsonb),
			results_truncated=$4, finished_at=now(), lease_until=NULL
		WHERE id=$1 AND lease_until > now() AND status IN ('running','cancelling')
		RETURNING id
	)
	INSERT INTO sql_run_results(run_id,position,info,rows)
	SELECT id,$5,$6::jsonb,'[]'::jsonb FROM finished WHERE $6::jsonb IS NOT NULL`,
		id, state, string(problem), truncated, position, metadata)
	return err
}

func (r *Repo) cancelSQLRun(ctx context.Context, run *SQLRun) error {
	_, err := r.db.ExecContext(ctx, `UPDATE sql_runs
		SET status=CASE WHEN status='queued' THEN 'cancelled' ELSE 'cancelling' END,
		    finished_at=CASE WHEN status='queued' THEN now() ELSE finished_at END
		WHERE id=$1 AND status IN ('queued','running')`, run.ID)
	return err
}

func (r *Repo) getSQLRun(ctx context.Context, id, actorID, surface string) (*SQLRun, error) {
	run, err := scanSQLRun(r.db.QueryRowContext(ctx, `SELECT `+sqlRunColumns+
		` FROM sql_runs WHERE id=$1 AND actor_id=$2 AND surface=$3`, id, actorID, surface), false)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	return run, err
}

func (r *Repo) listSQLRuns(ctx context.Context, actorID, surface, groupID, sourceID string, cursor *uuid.UUID, limit int) ([]SQLRun, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+sqlRunColumns+` FROM sql_runs
		WHERE actor_id=$1 AND surface=$2 AND group_id=$3 AND ($4='' OR source_id=$4)
		AND ($5::uuid IS NULL OR (queued_at, id) < (
			SELECT queued_at, id FROM sql_runs WHERE id=$5 AND actor_id=$1
			  AND surface=$2 AND group_id=$3 AND ($4='' OR source_id=$4)
		))
		ORDER BY queued_at DESC, id DESC LIMIT $6`, actorID, surface, groupID, sourceID, cursor, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]SQLRun, 0)
	for rows.Next() {
		run, err := scanSQLRun(rows, false)
		if err != nil {
			return nil, err
		}
		runs = append(runs, *run)
	}
	return runs, rows.Err()
}

func (r *Repo) appendSQLResult(ctx context.Context, id string, info SQLRunResult, rows []byte) error {
	metadata, err := json.Marshal(info)
	if err != nil {
		return err
	}
	result, err := r.db.ExecContext(ctx, `INSERT INTO sql_run_results(run_id,position,info,rows)
		SELECT id,$2,$3::jsonb,$4::jsonb FROM sql_runs
		WHERE id=$1 AND lease_until > now() AND status='running'`, id, info.Position, string(metadata), string(rows))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return context.Canceled
	}
	return err
}

func (r *Repo) sqlResultInfo(ctx context.Context, id string) ([]SQLRunResult, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT info FROM sql_run_results WHERE run_id=$1 ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SQLRunResult
	for rows.Next() {
		var info SQLRunResult
		var metadata []byte
		if err := rows.Scan(&metadata); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(metadata, &info); err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, rows.Err()
}

func (r *Repo) sqlResultPage(ctx context.Context, id string, position, offset, limit int) (json.RawMessage, int, error) {
	var page json.RawMessage
	var total int
	err := r.db.QueryRowContext(ctx, `SELECT jsonb_array_length(res.rows),
		(SELECT coalesce(jsonb_agg(row.value ORDER BY row.ordinality),'[]'::jsonb)
		 FROM jsonb_array_elements(res.rows) WITH ORDINALITY AS row
		 WHERE row.ordinality > $3 AND row.ordinality <= $3+$4)
		FROM sql_run_results res WHERE run_id=$1 AND position=$2`, id, position, offset, limit).Scan(&total, &page)
	if errors.Is(err, sql.ErrNoRows) {
		err = httpx.ErrNotFound
	}
	return page, total, err
}

func (r *Repo) getDatasetQuery(ctx context.Context, id, actorID string) (*SQLRun, error) {
	run, err := scanSQLRun(r.db.QueryRowContext(ctx, `SELECT `+datasetQueryColumns+
		` FROM dataset_query_runs WHERE id=$1 AND actor_id=$2`, id, actorID), true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	return run, err
}

type queryAnswer struct {
	Columns   []string        `json:"columns"`
	Rows      json.RawMessage `json:"rows"`
	RowCount  int             `json:"rowCount"`
	Truncated bool            `json:"truncated"`
	ElapsedMS int64           `json:"elapsedMs"`
}

func (r *Repo) finishDatasetQuery(ctx context.Context, run *SQLRun, state string, failure *httpx.Error, answer *queryAnswer) error {
	problem, err := json.Marshal(failure)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `UPDATE dataset_query_runs
		SET status=$2, error=NULLIF($3::jsonb,'null'::jsonb),
		    answer=CASE WHEN $2='succeeded' THEN $4::jsonb END, finished_at=now(), lease_until=NULL
		WHERE id=$1 AND lease_until > now() AND status='running'`, run.ID, state, string(problem), string(payload))
	return err
}

func (r *Repo) datasetQueryAnswer(ctx context.Context, run *SQLRun) (*queryAnswer, error) {
	var payload []byte
	err := r.db.QueryRowContext(ctx, `SELECT answer FROM dataset_query_runs
		WHERE id=$1 AND actor_id=$2 AND status='succeeded' AND answer IS NOT NULL`, run.ID, run.actorID).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var answer queryAnswer
	if err := json.Unmarshal(payload, &answer); err != nil {
		return nil, err
	}
	if run.StartedAt != nil && run.FinishedAt != nil {
		answer.ElapsedMS = max(0, run.FinishedAt.Sub(*run.StartedAt).Milliseconds())
	}
	return &answer, nil
}

func (r *Repo) releaseQuery(ctx context.Context, run *SQLRun) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM dataset_query_runs WHERE id=$1 AND actor_id=$2 AND finished_at IS NOT NULL`,
		run.ID, run.actorID)
	return err
}

func (r *Repo) sweepSQLRuns(ctx context.Context) error {
	for _, table := range []string{runTable(false), runTable(true)} {
		if _, err := r.db.ExecContext(ctx, `UPDATE `+table+`
			SET status=CASE WHEN status='queued' THEN 'timed_out' ELSE 'interrupted' END,
			    finished_at=now(), lease_until=NULL
			WHERE (status='queued' AND queued_at <= now()-make_interval(secs => queue_timeout_seconds))
			   OR (status IN ('running','cancelling') AND lease_until < now())`); err != nil {
			return err
		}
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM sql_run_results WHERE run_id IN
		(SELECT id FROM sql_runs WHERE finished_at < now()-make_interval(secs => $1))`, sqlRunRetention.Seconds()); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM sql_runs WHERE finished_at < now()-interval '30 days'`); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM dataset_query_runs WHERE finished_at < now()-make_interval(secs => $1)`, queryRetention.Seconds())
	return err
}

type Repo struct {
	db    platformdb.Conn
	audit *audit.Repo
}

func NewRepo(pool *sql.DB, log *audit.Repo) *Repo {
	return &Repo{db: platformdb.Fenced(pool), audit: log}
}
