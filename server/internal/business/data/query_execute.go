package data

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/sources"

	"github.com/facetivo/facetivo/server/internal/business/data/localquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Only the checked plan can enter the dataset execution path; arbitrary SQL must use Query.
func (s *DatasetService) queryChecked(ctx context.Context, actor *domain.User,
	plan *askedQuestion) (*domain.QueryResult, error) {
	return s.executeChecked(ctx, actor, plan, sourceDataset, datasource.Limits{MaxRows: sources.QueryRows})
}

func (s *DatasetService) executeChecked(ctx context.Context, actor *domain.User, plan *askedQuestion,
	origin string, limits datasource.Limits) (*domain.QueryResult, error) {
	if actor == nil || plan == nil || plan.source == nil || plan.read == nil || len(plan.read.Datasets()) == 0 {
		return nil, httpx.NewError(http.StatusForbidden, "unchecked_query", "A dataset query needs a checked plan.")
	}
	if plan.local {
		return s.localQuery(ctx, actor, plan, origin)
	}
	if plan.shards != nil {
		return s.executeShardQuery(ctx, actor, plan, origin, limits)
	}
	statement, err := plan.statement()
	if err != nil {
		return nil, err
	}
	if limits.Timeout == 0 {
		limits.Timeout = plan.read.Timeout()
	}
	return s.executeDatasetStatement(ctx, actor, plan, plan.source, origin, statement, limits)
}

func (s *DatasetService) executeDatasetStatement(ctx context.Context, actor *domain.User, plan *askedQuestion,
	source *domain.DataSource, origin, statement string, limits datasource.Limits) (*domain.QueryResult, error) {
	opened, db, err := s.sources.OpenDataset(ctx, actor, source.Slug)
	if err != nil {
		return nil, err
	}
	if opened.ID != source.ID || opened.Version != source.Version {
		return nil, httpx.NewError(http.StatusConflict, "query_binding_changed", "The connection changed after this query was checked; ask again.")
	}
	record := domain.Query{ActorID: actor.ID, DataSourceID: opened.ID, DataSourceSlug: opened.Slug, Source: origin, Statement: statement}
	plan.read.RecordDatasets(&record)
	return s.sources.Execute(ctx, opened, db, record, limits)
}

// localQuery answers a question about rows the platform keeps.
//
// There is no engine here at all: the rows are already in memory, so the question is run over them
// the way a dataframe would be — filter, group, project, order. Nothing is opened, nothing is sent,
// and the answer never leaves this process.
func (s *DatasetService) localQuery(ctx context.Context, actor *domain.User,
	plan *askedQuestion, origin string) (*domain.QueryResult, error) {
	item := plan.read.SingleDataset()
	if item == nil {
		return nil, httpx.NewError(422, "local_query_refused", "A query over multiple local datasets needs an external connection.")
	}
	record := domain.Query{
		ActorID:   actor.ID,
		Source:    origin,
		Statement: fmt.Sprintf("read in process: %d rows of %s", len(item.Rows), item.Slug),
	}
	plan.read.RecordDatasets(&record)
	recorded, err := s.repo.audit.StartQuery(ctx, record)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	columns, rows, runErr := localquery.Execute(plan.plan)
	elapsed := time.Since(start)

	status, failure := domain.QueryOK, ""
	if runErr != nil {
		status, failure = domain.QueryFailed, runErr.Error()
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.repo.audit.FinishQuery(finishCtx, recorded.ID, status, failure, len(rows), false, elapsed); err != nil {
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
