package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/answers"

	"github.com/facetivo/facetivo/server/internal/business/data/queryscope"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/business/data/localquery"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/google/uuid"
)

const (
	sourceDataset        = "dataset"
	answerCacheLimit     = 256 * 1024
	queryCompilerVersion = "lineage-v6-bound-plan"
	// Older answers can reflect a discarded time zone or fractional second.
	// Version cached results independently of the bindings used by queued SQL.
	answerSemantics = "olap-calculation-v2"
)

type askedQuestion struct {
	source  *domain.DataSource
	shards  *shardQuery
	written dialect.Dialect
	query   dialect.Asked
	plan    queryplan.Bound
	// question is what was asked, before it was written out. The answer is remembered against this and
	// not against the statement, because a window of time is written as the instant it means: the
	// statement of "the last seven days" is a different string every second, and the question is not.
	question domain.Question
	read     *queryscope.Scope
	// local is true when nothing in the question reads a connection: every dataset in it keeps its
	// own rows, so this process answers — no server is opened and nothing is sent.
	local bool
}

// statement writes the question, wrapped in one more layer when conditions arrive.
//
// A condition is about what the picture shows, not about the rows it read: it names a column of the
// answer and is applied outside, so a grouped question, a nested one and a flat one all behave the
// same way. The layer is what makes `orders >= 100` mean the number on the chart rather than a count
// that was never selected.
func (q *askedQuestion) statement() (string, error) {
	written, err := dialect.Render(q.query, q.written)
	if err != nil {
		return "", httpx.NewError(422, "unsupported", err.Error())
	}
	return written, nil
}

func queryDomainID(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return "", httpx.ValidationError(map[string]string{"domainId": "Select a dataset domain."})
	}
	return id.String(), nil
}

// Group membership is independent of role, ownership, dataset grants and management capabilities.
func (s *DatasetService) RequireQueryGroup(ctx context.Context, actor *domain.User, groupID string) error {
	if actor == nil {
		return httpx.NewError(http.StatusForbidden, "forbidden", "A dataset query needs an authenticated user.")
	}
	if run, ok := tooling.RuntimeFrom(ctx); ok && (run.ConversationID != "" || run.DataScopeAgentID != "") &&
		(run.Actor == nil || run.Actor.ID != actor.ID || run.GroupID != groupID) {
		return httpx.ErrForbidden
	}
	if groupID == "" {
		return nil
	}
	// Asking is reading: a space open to everyone is a space anybody may ask in, without a membership
	// row to join first.
	seen, err := s.groups.CanSee(ctx, groupID, actor.ID)
	if err != nil {
		return err
	}
	if !seen {
		return httpx.NewError(http.StatusForbidden, "forbidden", "A dataset query in a group requires membership of that group.")
	}
	return nil
}

// runDatasetQuery uses the same authorized plan for cached and fresh reads.
func (s *DatasetService) runDatasetQuery(ctx context.Context, actor *domain.User, question domain.Question,
	declared map[string]*domain.Dataset, domainID string, fresh bool) (*domain.QueryResult, error) {
	// Authorize and bind before cache reads; caching never replaces permission checks.
	asked, err := s.prepareBound(ctx, actor, question, declared, domainID)
	if err != nil {
		return nil, err
	}
	if rt, ok := tooling.RuntimeFrom(ctx); ok && rt.BindResult != nil {
		rt.BindResult(asked.answerKey())
	}
	read := func() (*domain.QueryResult, error) {
		answer, err := s.queryChecked(ctx, actor, asked)
		if err != nil {
			return nil, err
		}
		answer.Source = asked.source.Slug
		return answer, nil
	}
	if fresh {
		return read()
	}
	// A local answer has no statement: rendering one only to throw it away would put a sentence in
	// the log that nothing ever ran.
	key := digestAnswer([2]string{answerSemantics, asked.answerKey()})
	if cached, err := s.repo.answers.CachedAnswer(ctx, key); err == nil && cached != nil {
		s.refreshBehind(ctx, actor, key, cached, asked)
		return cached, nil
	}
	return s.answerLocked(ctx, key, asked.read.Timeout(), func() (*domain.QueryResult, error) {
		answer, err := read()
		if err != nil {
			return nil, err
		}
		s.remember(ctx, key, answer, asked.read.AnswerTTL())
		return answer, nil
	})
}

func (s *DatasetService) answerLocked(ctx context.Context, key string, wait time.Duration, run func() (*domain.QueryResult, error)) (*domain.QueryResult, error) {
	unlock, err := s.repo.answers.LockAnswer(ctx, key, wait)
	if err != nil {
		if errors.Is(err, answers.ErrBusy) {
			return nil, httpx.NewError(http.StatusConflict, "answer_busy", "another reader has been computing this answer for longer than the query timeout; the next attempt will read what they wrote")
		}
		return nil, err
	}
	defer unlock()
	if cached, err := s.repo.answers.CachedAnswer(ctx, key); err == nil && cached != nil {
		return cached, nil
	}
	return run()
}

func (s *DatasetService) refreshBehind(ctx context.Context, actor *domain.User, key string, cached *domain.QueryResult, asked *askedQuestion) {
	if asked.read.Refresh() <= 0 || cached.ComputedAt.IsZero() || time.Since(cached.ComputedAt) < asked.read.Refresh() {
		return
	}
	background, cancel := context.WithTimeout(context.WithoutCancel(ctx), asked.read.Timeout())
	go func() {
		defer cancel()
		unlock, err := s.repo.answers.LockAnswer(background, key, 0)
		if err != nil {
			return
		}
		defer unlock()
		if current, err := s.repo.answers.CachedAnswer(background, key); err == nil && current != nil && time.Since(current.ComputedAt) < asked.read.Refresh() {
			return
		}
		answer, err := s.queryChecked(background, actor, asked)
		if err != nil {
			return
		}
		answer.Source = asked.source.Slug
		s.remember(background, key, answer, asked.read.AnswerTTL())
	}()
}

func (s *DatasetService) prepareBound(ctx context.Context, actor *domain.User, question domain.Question,
	declared map[string]*domain.Dataset, domainID string) (*askedQuestion, error) {
	return s.prepareResult(ctx, actor, question, declared, domainID, false)
}

func (s *DatasetService) prepareResult(ctx context.Context, actor *domain.User, question domain.Question,
	declared map[string]*domain.Dataset, domainID string, enumerating bool) (*askedQuestion, error) {
	if actor == nil {
		return nil, httpx.NewError(http.StatusForbidden, "forbidden", "A dataset query needs an authenticated user.")
	}
	scope, fields := queryscope.Bind(&question, declared)
	if len(fields) != 0 {
		return nil, httpx.ValidationError(fields)
	}
	sourceID, message := scope.Connection(domainID)
	if message != "" {
		return nil, httpx.ValidationError(map[string]string{"from.dataset": message})
	}
	item := scope.SingleDataset()
	routed := item != nil && item.ShardRoute != nil
	local := sourceID == "" && !routed
	var source *domain.DataSource
	var written dialect.Dialect
	var resolver compiler.ShardResolver
	var routeErr error
	var merge compiler.ShardMerge
	if routed {
		written, routeErr = s.datasetDialect(ctx, item)
		if routeErr != nil {
			return nil, routeErr
		}
		resolver = func(dataset *domain.Dataset, predicates map[string]*queryplan.Expr, found compiler.ShardMerge) (queryplan.Base[*queryplan.Expr], error) {
			merge = found
			if merge != compiler.ShardSingle {
				return queryplan.Base[*queryplan.Expr]{Table: "facetivo_shard"}, nil
			}
			var target domain.ShardTable
			source, target, routeErr = s.routeShard(ctx, actor, dataset, predicates)
			return queryplan.Base[*queryplan.Expr]{Catalog: target.Catalog, Schema: shardNamespace(target), Table: target.Table}, routeErr
		}
	} else if local {
		// Rows the platform keeps are answered in this process: the statement is a select over values
		// written into it, so there is no connection to open and nothing to send anywhere.
		source = &domain.DataSource{}
		written = dialect.Local()
	} else {
		loaded, err := s.sources.Lookup(ctx, sourceID)
		if err != nil {
			return nil, err
		}
		source = loaded
		var ok bool
		written, ok = dialect.For(datasource.Engine(source.Engine))
		if !ok {
			return nil, httpx.NewError(422, "dialect_unknown", fmt.Sprintf("this build cannot write %s", source.Engine))
		}
		for slug, item := range scope.Datasets() {
			if item.Kind == domain.DatasetPhysical && item.SourceCatalog != "" && item.Schema == "" {
				physical := *item
				physical.Schema = source.Database
				scope.Datasets()[slug] = &physical
			}
		}
	}
	plan, fields := prepareQueryPlan(&question, written.Name, scope.Datasets(), enumerating, resolver)
	if routeErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, httpx.NewError(422, "shard_route_failed", "The dataset's route could not select an available allowed table for these shard keys.")
	}
	if len(fields) != 0 {
		return nil, httpx.ValidationError(fields)
	}
	var shards *shardQuery
	if merge != compiler.ShardSingle {
		var err error
		shards, err = s.prepareShardQuery(ctx, actor, item, merge, &plan)
		if err != nil {
			return nil, err
		}
		source = &domain.DataSource{Engine: item.ShardRoute.Engine, Slug: item.Slug}
	}
	var asked dialect.Asked
	if routed && source == nil {
		return nil, httpx.NewError(422, "shard_route_failed", "The dataset has no resolved physical table.")
	}
	if local {
		item := scope.SingleDataset()
		if err := localquery.Validate(plan, item != nil && item.ResultMode == domain.DatasetResultAggregate); err != nil {
			return nil, httpx.ValidationError(map[string]string{"sql": err.Error()})
		}
	} else {
		asked, fields = dialect.Lower(plan, written)
		if len(fields) != 0 {
			return nil, httpx.ValidationError(fields)
		}
	}
	return &askedQuestion{source: source, shards: shards, written: written, query: asked, plan: plan,
		question: question, read: scope, local: local}, nil
}

func digestAnswer(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// answerKey is what an answer is remembered by: the question, the declarations it was resolved
// against, and the compiler that wrote it. The statement is deliberately not part of it. A moving
// window is written as the moment it stands for, so the same panel a second later is the same
// question with a different statement — keyed by the statement it would never read its own answer.
// The conditions are part of the question: a narrowed answer and a whole one are two answers.
func (q *askedQuestion) answerKey() string {
	return digestAnswer(struct {
		Compiler      string
		Question      domain.Question
		Source        string
		SourceVersion int64
		Engine        string
		Versions      map[string]int64
		ShardBinding  string `json:",omitempty"`
	}{queryCompilerVersion, q.question, q.source.ID, q.source.Version, q.written.Name, q.read.Versions(), q.shardBinding()})
}

func (s *DatasetService) remember(ctx context.Context, key string, answer *domain.QueryResult, ttl time.Duration) {
	if key == "" || answer == nil || ttl <= 0 {
		return
	}
	payload, err := json.Marshal(answer)
	if err != nil || len(payload) > answerCacheLimit {
		return
	}
	computedAt := answer.ComputedAt
	if computedAt.IsZero() {
		computedAt = time.Now().UTC()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = s.repo.answers.CacheAnswer(ctx, key, *answer, len(payload), computedAt, computedAt.Add(ttl))
}

func (s *DatasetService) loadDataset(ctx context.Context, actor *domain.User, slug, groupID string) (*domain.Dataset, error) {
	return s.loadDatasetProjection(ctx, actor, slug, groupID, true)
}

func (s *DatasetService) loadDatasetMetadata(ctx context.Context, actor *domain.User, slug, groupID string) (*domain.Dataset, error) {
	return s.loadDatasetProjection(ctx, actor, slug, groupID, false)
}

func (s *DatasetService) loadDatasetProjection(ctx context.Context, actor *domain.User, slug, groupID string, content bool) (*domain.Dataset, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	var item *domain.Dataset
	var err error
	if content {
		item, err = s.repo.DatasetBySlug(ctx, slug)
	} else {
		item, err = s.repo.DatasetMetadataBySlug(ctx, slug)
	}
	if err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			return nil, httpx.NewError(404, "dataset_not_found", fmt.Sprintf("no dataset named %q", slug))
		}
		return nil, err
	}
	if !item.Enabled {
		return nil, httpx.NewError(409, "dataset_disabled", fmt.Sprintf("dataset %q is turned off", item.Slug))
	}
	if item.Restricted || groupID != "" || datasetExecutionScope(ctx, actor.ID, groupID).DataScopeAgentID != "" {
		allowed, err := s.repo.CanQueryDataset(ctx, item, actor.ID, groupID)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, datasetUnavailable()
		}
	}
	return item, nil
}

func datasetUnavailable() *httpx.Error {
	return httpx.NewError(http.StatusForbidden, "dataset_unavailable", "This dataset is unavailable in the current workspace. Check its Access and group data admission.")
}

func prepareQueryPlan(question *domain.Question, engine string, datasets map[string]*domain.Dataset, enumerate bool, resolver compiler.ShardResolver) (queryplan.Bound, map[string]string) {
	plan, fields := compiler.BindRouted(question, engine, datasets, enumerate, resolver)
	if len(fields) == 0 {
		fields = queryplan.RewriteTime(plan, time.Now())
	}
	return plan, fields
}
