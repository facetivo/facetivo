package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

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
	askDefaultLimit = 1000
	askMaxLimit     = 20000
	// Sources nested this deep are refused. A `with` chain is nesting too — every step reads the
	// one before it — so the number has to hold a chain somebody would actually write, not only the
	// brackets they typed.
	askMaxDepth          = 12
	sourceDataset        = "dataset"
	answerTTL            = 60 * time.Second
	answerCacheLimit     = 256 * 1024
	queryCompilerVersion = "lineage-v6-bound-plan"
	answerSemantics      = "olap-calculation-v1"
)

type askedQuestion struct {
	source  *domain.DataSource
	written dialect.Dialect
	query   dialect.Asked
	plan    queryplan.Bound
	// question is what was asked, before it was written out. The answer is remembered against this and
	// not against the statement, because a window of time is written as the instant it means: the
	// statement of "the last seven days" is a different string every second, and the question is not.
	question domain.Question
	read     *scopeSet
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
func (s *DatasetService) requireQueryGroup(ctx context.Context, actor *domain.User, groupID string) error {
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

// runCachedDatasetQuery runs an authorized query tree using its declaration snapshot.
func (s *DatasetService) runCachedDatasetQuery(ctx context.Context, actor *domain.User, question domain.Question,
	declared map[string]*domain.Dataset, domainID string) (*domain.QueryResult, error) {
	// Authorize and bind before cache reads; caching never replaces permission checks.
	asked, err := s.prepareBound(ctx, actor, question, declared, domainID)
	if err != nil {
		return nil, err
	}
	// A local answer has no statement: rendering one only to throw it away would put a sentence in
	// the log that nothing ever ran.
	key := digestAnswer([2]string{answerSemantics, asked.answerKey()})
	if cached, err := s.repo.CachedAnswer(ctx, key); err == nil && cached != nil {
		s.refreshBehind(ctx, actor, key, cached, asked)
		return cached, nil
	}
	return s.answerLocked(ctx, key, asked.read.timeoutOf(), func() (*domain.QueryResult, error) {
		answer, err := s.sources.queryChecked(ctx, actor, asked)
		if err != nil {
			return nil, err
		}
		answer.Source = asked.source.Slug
		s.remember(ctx, key, answer, asked.read.answerTTLOf())
		return answer, nil
	})
}

func (s *DatasetService) answerLocked(ctx context.Context, key string, wait time.Duration, run func() (*domain.QueryResult, error)) (*domain.QueryResult, error) {
	unlock, err := s.repo.LockAnswer(ctx, key, wait)
	if err != nil {
		if errors.Is(err, ErrAnswerBusy) {
			return nil, httpx.NewError(http.StatusConflict, "answer_busy", "another reader has been computing this answer for longer than the query timeout; the next attempt will read what they wrote")
		}
		return nil, err
	}
	defer unlock()
	if cached, err := s.repo.CachedAnswer(ctx, key); err == nil && cached != nil {
		return cached, nil
	}
	return run()
}

func (s *DatasetService) refreshBehind(ctx context.Context, actor *domain.User, key string, cached *domain.QueryResult, asked *askedQuestion) {
	if asked.read.refreshOf() <= 0 || cached.ComputedAt.IsZero() || time.Since(cached.ComputedAt) < asked.read.refreshOf() {
		return
	}
	background, cancel := context.WithTimeout(context.WithoutCancel(ctx), asked.read.timeoutOf())
	go func() {
		defer cancel()
		unlock, err := s.repo.LockAnswer(background, key, 0)
		if err != nil {
			return
		}
		defer unlock()
		if current, err := s.repo.CachedAnswer(background, key); err == nil && current != nil && time.Since(current.ComputedAt) < asked.read.refreshOf() {
			return
		}
		answer, err := s.sources.queryChecked(background, actor, asked)
		if err != nil {
			return
		}
		answer.Source = asked.source.Slug
		s.remember(background, key, answer, asked.read.answerTTLOf())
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
	scope, fields := bindQuestion(&question, declared)
	if len(fields) != 0 {
		return nil, httpx.ValidationError(fields)
	}
	scope.enumerating = enumerating
	sourceID, message := scope.connection(domainID)
	if message != "" {
		return nil, httpx.ValidationError(map[string]string{"from.dataset": message})
	}
	local := sourceID == ""
	var source *domain.DataSource
	var written dialect.Dialect
	if local {
		// Rows the platform keeps are answered in this process: the statement is a select over values
		// written into it, so there is no connection to open and nothing to send anywhere.
		source = &domain.DataSource{}
		written = dialect.Local()
	} else {
		loaded, err := s.repo.GetDataSource(ctx, sourceID)
		if err != nil {
			return nil, err
		}
		source = loaded
		var ok bool
		written, ok = dialect.For(datasource.Engine(source.Engine))
		if !ok {
			return nil, httpx.NewError(422, "dialect_unknown", fmt.Sprintf("this build cannot write %s", source.Engine))
		}
		for slug, item := range scope.bound {
			if item.Kind == domain.DatasetPhysical && item.SourceCatalog != "" && item.Schema == "" {
				physical := *item
				physical.Schema = source.Database
				scope.bound[slug] = &physical
			}
		}
	}
	var compiled compiledQuestion
	if local {
		compiled, fields = prepareQueryPlan(&question, written.Name, 1, scope)
	} else {
		compiled, fields = compileQuestion(&question, written, 1, scope)
	}
	if len(fields) != 0 {
		return nil, httpx.ValidationError(fields)
	}
	if local {
		item := scope.singleDataset()
		if err := validateFramePlan(compiled.plan, item != nil && item.ResultMode == domain.DatasetResultAggregate); err != nil {
			return nil, httpx.ValidationError(map[string]string{"sql": err.Error()})
		}
	}
	return &askedQuestion{source: source, written: written, query: compiled.asked, plan: compiled.plan,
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
	}{queryCompilerVersion, q.question, q.source.ID, q.source.Version, q.written.Name, q.read.versions})
}

type scopeSet struct {
	enumerating bool
	versions    map[string]int64
	bound       map[string]*domain.Dataset
	timeout     time.Duration
	ttl         time.Duration
	ttlSet      bool
	refresh     time.Duration
	refreshSet  bool
}

func newScope() *scopeSet {
	return &scopeSet{versions: map[string]int64{}, bound: map[string]*domain.Dataset{}}
}

// bindQuestion collects every dataset referenced by the query before dialect compilation.
func bindQuestion(question *domain.Question, declared map[string]*domain.Dataset) (*scopeSet, map[string]string) {
	scope := newScope()
	if err := scope.bindSources(question, declared, 1); err != nil {
		return nil, map[string]string{"from.dataset": err.Error()}
	}
	if len(scope.bound) == 0 {
		return nil, map[string]string{"from.dataset": "A question starts from a dataset."}
	}
	return scope, nil
}

func (s *scopeSet) bindSources(question *domain.Question, declared map[string]*domain.Dataset, depth int) error {
	if question == nil || depth > askMaxDepth {
		return errors.New("this question is written out of too many others")
	}
	for _, named := range question.With {
		if err := s.bindSources(named.Query, declared, depth+1); err != nil {
			return err
		}
	}
	for _, branch := range question.UnionAll {
		if err := s.bindSources(branch, declared, depth+1); err != nil {
			return err
		}
	}
	if err := s.bindSource(question.From, declared, depth); err != nil {
		return err
	}
	for _, join := range question.Joins {
		if err := s.bindSource(join.Source, declared, depth); err != nil {
			return err
		}
	}
	return nil
}

func (s *scopeSet) bindSource(source domain.Source, declared map[string]*domain.Dataset, depth int) error {
	if source.Query != nil {
		return s.bindSources(source.Query, declared, depth+1)
	}
	if source.Dataset == "" || s.bound[source.Dataset] != nil {
		return nil
	}
	item := declared[source.Dataset]
	if item == nil || item.Slug != source.Dataset {
		return fmt.Errorf("no authorized dataset named %q", source.Dataset)
	}
	return s.add(item)
}

// connection validates the whole binding. Inline tables contribute their domain but need no connection.
func (s *scopeSet) connection(expectedDomain string) (string, string) {
	domains := map[string]struct{}{}
	connections := map[string]struct{}{}
	sourceID := ""
	for _, item := range s.bound {
		domains[item.DomainID] = struct{}{}
		if item.DataSourceID != "" {
			connections[item.DataSourceID] = struct{}{}
			sourceID = item.DataSourceID
		}
	}
	if expectedDomain == "" && len(s.versions) > 1 {
		return "", "Select a data domain to query multiple datasets."
	}
	if _, standalone := domains[""]; standalone && len(s.versions) > 1 {
		return "", "A standalone dataset cannot be combined with another dataset."
	}
	if len(domains) > 1 {
		return "", "All datasets in a query must belong to the same data domain."
	}
	if _, matches := domains[expectedDomain]; expectedDomain != "" && !matches {
		return "", "All datasets in a query must belong to the selected data domain."
	}
	if len(connections) > 1 {
		return "", "A query cannot read datasets on another connection."
	}
	return sourceID, ""
}

func (s *scopeSet) singleDataset() *domain.Dataset {
	if len(s.versions) == 1 {
		for _, item := range s.bound {
			return item
		}
	}
	return nil
}

func (s *scopeSet) recordDatasets(record *domain.Query) {
	if item := s.singleDataset(); item != nil {
		record.DatasetID, record.DatasetSlug = item.ID, item.Slug
		return
	}
	for id := range s.versions {
		record.DatasetIDs = append(record.DatasetIDs, id)
	}
	for slug := range s.bound {
		record.DatasetSlugs = append(record.DatasetSlugs, slug)
	}
	slices.Sort(record.DatasetSlugs)
}

func datasetIdentity(item *domain.Dataset) string {
	if item.ID != "" {
		return item.ID
	}
	return "slug:" + item.Slug
}

func (s *scopeSet) add(item *domain.Dataset) error {
	if s == nil || item == nil {
		return nil
	}
	id := datasetIdentity(item)
	if was, ok := s.versions[id]; ok && was != item.Version {
		return fmt.Errorf("dataset %q changed version while binding (%d != %d)", item.Slug, was, item.Version)
	}
	if was, ok := s.bound[item.Slug]; item.Slug != "" && ok && (datasetIdentity(was) != id || was.Version != item.Version) {
		return fmt.Errorf("dataset %q changed identity or version while binding", item.Slug)
	}
	s.versions[id] = item.Version
	if item.Slug != "" {
		s.bound[item.Slug] = item
	}
	if item.QueryTimeoutSeconds != nil && item.Kind != domain.DatasetTable {
		seconds := time.Duration(*item.QueryTimeoutSeconds) * time.Second
		if s.timeout == 0 || seconds < s.timeout {
			s.timeout = seconds
		}
	}
	// A dataset that keeps its own rows issues no query, so it does not decide how long an answer is
	// kept or when it is refreshed: those are facts about the connection, and it has none.
	if item.AnswerTTLSeconds != nil && item.Kind != domain.DatasetTable {
		seconds := time.Duration(*item.AnswerTTLSeconds) * time.Second
		if !s.ttlSet || seconds < s.ttl {
			s.ttl, s.ttlSet = seconds, true
		}
	}
	if item.RefreshSeconds != nil && item.Kind != domain.DatasetTable {
		seconds := time.Duration(*item.RefreshSeconds) * time.Second
		if !s.refreshSet || seconds < s.refresh {
			s.refresh, s.refreshSet = seconds, true
		}
	}
	return nil
}

func (s *scopeSet) timeoutOf() time.Duration {
	if s.timeout > 0 {
		return s.timeout
	}
	return queryTimeout
}

func (s *scopeSet) refreshOf() time.Duration {
	if s != nil && s.refreshSet {
		return s.refresh
	}
	return 0
}
func (s *scopeSet) answerTTLOf() time.Duration {
	if s != nil && s.ttlSet {
		return s.ttl
	}
	return answerTTL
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
	_ = s.repo.CacheAnswer(ctx, key, *answer, len(payload), computedAt, computedAt.Add(ttl))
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

// momentOf is how a column's moments are read: its type says whether the value is an instant or a
// reading, and the one thing left for a person to say is which clock a reading came from — an
// instant carries its own zone, so nothing is asked of it.
func grainsFor(column domain.DatasetColumn) []string {
	if !column.Temporal {
		return nil
	}
	switch column.DataType {
	case datasource.TypeDate:
		return []string{domain.GrainDay, domain.GrainWeek, domain.GrainMonth, domain.GrainQuarter, domain.GrainYear}
	case datasource.TypeTime:
		return []string{domain.GrainSecond, domain.GrainMinute, domain.GrainHour}
	case datasource.TypeDateTime, datasource.TypeInstant, datasource.TypeNumber:
		return domain.Grains()
	case datasource.TypeText:
		return []string{domain.GrainDay, domain.GrainMonth, domain.GrainYear}
	}
	return nil
}
func grainFits(column domain.DatasetColumn, grain string) bool {
	for _, one := range grainsFor(column) {
		if one == grain {
			return true
		}
	}
	return false
}
func knownOp(op string) bool {
	for _, one := range domain.Ops() {
		if one == op {
			return true
		}
	}
	return false
}
func oneSided(op string) bool {
	return op == domain.OpNot || op == domain.OpIsNull || op == domain.OpIsNotNull
}

func prefixedFields(prefix string, fields map[string]string) map[string]string {
	out := make(map[string]string, len(fields))
	for path, message := range fields {
		if path != "" {
			path = "." + path
		}
		out[prefix+path] = message
	}
	return out
}

func clampLimit(asked int) int {
	if asked <= 0 {
		return askDefaultLimit
	}
	if asked > askMaxLimit {
		return askMaxLimit
	}
	return asked
}

func clampOffset(asked int) int {
	if asked < 0 {
		return 0
	}
	return asked
}

func selectionKey(one domain.Select) string {
	if key := strings.TrimSpace(one.Key); key != "" {
		return key
	}
	if key := strings.TrimSpace(one.As); key != "" {
		return key
	}
	return strings.TrimSpace(one.Expr.OutputName())
}

func baseOf(item *domain.Dataset) queryplan.Base[*queryplan.Expr] {
	if item.Kind == domain.DatasetTable {
		// Rows the platform keeps: written as constants, so the engine reads them like any small table.
		return queryplan.Base[*queryplan.Expr]{Local: localOf(item)}
	}
	if item.Statement != "" {
		return queryplan.Base[*queryplan.Expr]{SQL: item.Statement}
	}
	return queryplan.Base[*queryplan.Expr]{Catalog: item.SourceCatalog, Schema: item.Schema, Table: item.Table}
}

// localOf is a table dataset as the dialect reads it: the columns it declares, and the rows it holds,
// in the order the columns are declared.
func localOf(item *domain.Dataset) *dialect.LocalTable {
	columns := make([]dialect.LocalColumn, len(item.Columns))
	for i, column := range item.Columns {
		columns[i] = dialect.LocalColumn{Name: column.Name, Type: column.DataType}
	}
	return &dialect.LocalTable{Columns: columns, Rows: item.Rows}
}
