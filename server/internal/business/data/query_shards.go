package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
	"golang.org/x/sync/errgroup"
)

const (
	shardParallelism = 4
	shardWindowMax   = 200_000
	shardBatchBytes  = 16 << 20
	shardMergeBytes  = 64 << 20
)

type shardQueryTarget struct {
	table  domain.ShardTable
	source *domain.DataSource
}

type shardQuery struct {
	merge   compiler.ShardMerge
	targets []shardQueryTarget
	order   []shardSort
	columns []string
}

func (s *DatasetService) prepareShardQuery(ctx context.Context, actor *domain.User, item *domain.Dataset,
	merge compiler.ShardMerge, plan *queryplan.Bound) (*shardQuery, error) {
	prepared := &shardQuery{merge: merge}
	for _, one := range plan.Select {
		prepared.columns = append(prepared.columns, one.Alias)
	}
	if merge == compiler.ShardConcat {
		order, err := prepareShardOrder(plan, item)
		if err != nil {
			return nil, httpx.ValidationError(map[string]string{"order": err.Error()})
		}
		prepared.order = order
		for i := range prepared.order {
			prepared.order[i].index = len(prepared.columns) + i
		}
	}
	connections := make(map[string]*domain.DataSource)
	for _, table := range item.ShardRoute.Tables {
		source := connections[table.DataSourceID]
		if source == nil {
			loaded, err := s.sources.Lookup(ctx, table.DataSourceID)
			if err != nil {
				return nil, shardQueryUnavailable()
			}
			source = loaded
			connections[table.DataSourceID] = source
		}
		if err := s.checkShardTarget(ctx, actor, item, source, table); err != nil {
			return nil, shardQueryUnavailable()
		}
		prepared.targets = append(prepared.targets, shardQueryTarget{table, source})
	}
	if len(prepared.targets) == 0 {
		return nil, shardQueryUnavailable()
	}
	return prepared, nil
}

func shardQueryUnavailable() error {
	return httpx.NewError(http.StatusFailedDependency, "shard_unavailable", "A published shard is unavailable. No partial result was returned.")
}

func (q *askedQuestion) shardBinding() string {
	if q.shards == nil {
		return ""
	}
	type binding struct {
		Table         domain.ShardTable
		SourceVersion int64
	}
	targets := make([]binding, len(q.shards.targets))
	for i, target := range q.shards.targets {
		targets[i] = binding{target.table, target.source.Version}
	}
	return "shard-v1:" + digestAnswer(targets)
}

func (s *DatasetService) executeShardQuery(ctx context.Context, actor *domain.User, plan *askedQuestion,
	origin string, limits datasource.Limits) (*domain.QueryResult, error) {
	if limits.Timeout == 0 {
		limits.Timeout = plan.read.Timeout()
	}
	budget, cancel := context.WithTimeout(ctx, limits.Timeout)
	defer cancel()
	statement, err := plan.statement()
	if err != nil {
		return nil, err
	}
	record := domain.Query{ActorID: actor.ID, Source: origin,
		Statement: fmt.Sprintf("-- Dataset query across %d physical tables\n%s", len(plan.shards.targets), statement)}
	plan.read.RecordDatasets(&record)
	logged, err := s.repo.audit.StartQuery(budget, record)
	if err != nil {
		return nil, err
	}
	start := time.Now().UTC()
	answer, runErr := s.readShards(budget, actor, plan, origin, limits)
	elapsed := time.Since(start)
	status, failure := domain.QueryOK, ""
	rows, truncated := 0, false
	if runErr != nil {
		status, failure = domain.QueryFailed, runErr.Error()
		if budget.Err() != nil || errors.Is(runErr, context.Canceled) {
			status = domain.QueryCancelled
		}
	} else {
		rows, truncated = answer.RowCount, answer.Truncated
	}
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err := s.repo.audit.FinishQuery(finish, logged.ID, status, failure, rows, truncated, elapsed); err != nil {
		httpx.Logger(ctx).Warn("could not finish the multi-shard query record", "query_id", logged.ID, "error", err)
	}
	if runErr != nil {
		return nil, runErr
	}
	answer.QueryID, answer.ComputedAt, answer.ElapsedMS = logged.ID, start, elapsed.Milliseconds()
	return answer, nil
}

func (s *DatasetService) readShards(ctx context.Context, actor *domain.User, plan *askedQuestion, origin string, limits datasource.Limits) (*domain.QueryResult, error) {
	shards := plan.shards
	answer := &domain.QueryResult{Columns: shards.columns, Rows: [][]any{}, Source: plan.source.Slug}
	if plan.query.LimitZero {
		return answer, nil
	}
	limit, offset := plan.query.Limit, plan.query.Offset
	take := limit
	if limits.MaxRows > 0 {
		take = min(limits.MaxRows, limit)
	}
	if shards.merge == compiler.ShardSumCounts && offset > 0 {
		return answer, nil
	}
	if offset > shardWindowMax-take {
		return nil, httpx.ValidationError(map[string]string{"offset": "The multi-shard result window is too large. Narrow the query or reduce OFFSET."})
	}
	probe := 0
	if take < limit {
		probe = 1
	}
	keep := offset + take + probe
	merge := shardMergeResult{query: shards, keep: keep, counts: make([]big.Int, len(shards.columns))}
	for batch := range slices.Chunk(shards.targets, shardParallelism) {
		results := make([]*domain.QueryResult, len(batch))
		group, run := errgroup.WithContext(ctx)
		for i, target := range batch {
			group.Go(func() error {
				result, err := s.readShard(run, actor, plan, origin, target, keep, limits)
				if err == nil {
					results[i] = result
				}
				return err
			})
		}
		if err := group.Wait(); err != nil {
			return nil, err
		}
		for _, result := range results {
			if err := merge.add(result); err != nil {
				return nil, err
			}
		}
	}
	answer.Rows, answer.Truncated = merge.page(offset, take)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limits.MaxBytes > 0 {
		size := 2
		for i, row := range answer.Rows {
			encoded, err := json.Marshal(row)
			if err != nil {
				return nil, err
			}
			size += len(encoded) + 1
			if size > limits.MaxBytes {
				answer.Rows, answer.Truncated = answer.Rows[:i], true
				break
			}
		}
	}
	answer.RowCount = len(answer.Rows)
	return answer, nil
}

func (s *DatasetService) readShard(ctx context.Context, actor *domain.User, plan *askedQuestion, origin string,
	target shardQueryTarget, keep int, limits datasource.Limits) (*domain.QueryResult, error) {
	if plan.shards.merge == compiler.ShardSumCounts {
		keep = 1
	}
	query := plan.query
	query.From = dialect.Base{Catalog: target.table.Catalog, Schema: shardNamespace(target.table), Table: target.table.Table}
	query.Order, query.Limit, query.Offset = nil, keep, 0
	if len(plan.shards.order) > 0 {
		query = shardOrderedSQL(query, plan.written, plan.shards.order, plan.shards.columns)
	}
	statement, err := dialect.Render(query, plan.written)
	if err != nil {
		return nil, err
	}
	limits.MaxRows, limits.MaxBytes = keep, shardBatchBytes
	result, err := s.executeDatasetStatement(ctx, actor, plan, target.source, origin, statement, limits)
	if err != nil {
		return nil, err
	}
	if result.Truncated {
		return nil, httpx.NewError(http.StatusUnprocessableEntity, "shard_result_too_large", "An intermediate shard result exceeded the byte limit. Narrow the query or select fewer columns.")
	}
	return result, nil
}

type shardMergeResult struct {
	query  *shardQuery
	keep   int
	rows   []shardSortRow
	counts []big.Int
	bytes  int
}

func (m *shardMergeResult) add(result *domain.QueryResult) error {
	if m.query.merge == compiler.ShardSumCounts {
		if len(result.Rows) != 1 || len(result.Rows[0]) != len(m.counts) {
			return fmt.Errorf("a shard did not return the expected distinct counts")
		}
		for i, value := range result.Rows[0] {
			count, ok := new(big.Int).SetString(fmt.Sprint(value), 10)
			if !ok || count.Sign() < 0 {
				return fmt.Errorf("a shard returned an invalid distinct count")
			}
			m.counts[i].Add(&m.counts[i], count)
		}
		return nil
	}
	for _, row := range result.Rows {
		if len(row) != len(m.query.columns)+len(m.query.order) {
			return fmt.Errorf("a shard returned an unexpected number of output columns")
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return err
		}
		prepared := shardSortRow{values: row[:len(m.query.columns)], bytes: len(encoded)}
		for _, order := range m.query.order {
			key, err := shardKeyValue(row[order.index], order.kind)
			if err != nil {
				return httpx.ValidationError(map[string]string{"order": err.Error()})
			}
			prepared.keys = append(prepared.keys, key)
		}
		m.rows = append(m.rows, prepared)
		m.bytes += prepared.bytes
	}
	if len(m.query.order) > 0 {
		slices.SortStableFunc(m.rows, m.query.compareRows)
	}
	if len(m.rows) > m.keep {
		for _, row := range m.rows[m.keep:] {
			m.bytes -= row.bytes
		}
		clear(m.rows[m.keep:])
		m.rows = m.rows[:m.keep]
	}
	if m.bytes > shardMergeBytes {
		return httpx.NewError(http.StatusUnprocessableEntity, "shard_result_too_large", "The multi-shard result exceeds the merge budget. Reduce LIMIT or OFFSET or select fewer columns.")
	}
	return nil
}

func (m *shardMergeResult) page(offset, take int) ([][]any, bool) {
	if m.query.merge == compiler.ShardSumCounts {
		row := make([]any, len(m.counts))
		for i, count := range m.counts {
			row[i] = json.Number(count.String())
		}
		return [][]any{row}, false
	}
	rows := m.rows[min(offset, len(m.rows)):]
	out := make([][]any, min(len(rows), take))
	for i := range out {
		out[i] = rows[i].values
	}
	return out, len(rows) > take
}
