package queryscope

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"

	"github.com/facetivo/facetivo/server/internal/domain"
)

type Scope struct {
	versions   map[string]int64
	datasets   map[string]*domain.Dataset
	timeout    time.Duration
	ttl        time.Duration
	ttlSet     bool
	refresh    time.Duration
	refreshSet bool
	hasJoin    bool
}

func newScope() *Scope {
	return &Scope{versions: map[string]int64{}, datasets: map[string]*domain.Dataset{}}
}

// Bind collects every dataset referenced by the query before dialect compilation.
func Bind(question *domain.Question, declared map[string]*domain.Dataset) (*Scope, map[string]string) {
	scope := newScope()
	if err := scope.bindSources(question, declared, 1); err != nil {
		return nil, map[string]string{"from.dataset": err.Error()}
	}
	if len(scope.datasets) == 0 {
		return nil, map[string]string{"from.dataset": "A question starts from a dataset."}
	}
	return scope, nil
}

func (s *Scope) bindSources(question *domain.Question, declared map[string]*domain.Dataset, depth int) error {
	if question == nil || depth > compiler.MaxDepth {
		return errors.New("this question is written out of too many others")
	}
	s.hasJoin = s.hasJoin || len(question.Joins) > 0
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

func (s *Scope) bindSource(source domain.Source, declared map[string]*domain.Dataset, depth int) error {
	if source.Query != nil {
		return s.bindSources(source.Query, declared, depth+1)
	}
	if source.Dataset == "" || s.datasets[source.Dataset] != nil {
		return nil
	}
	item := declared[source.Dataset]
	if item == nil || item.Slug != source.Dataset {
		return fmt.Errorf("no authorized dataset named %q", source.Dataset)
	}
	return s.add(item)
}

// connection validates the whole binding. Inline tables contribute their domain but need no connection.
func (s *Scope) Connection(expectedDomain string) (string, string) {
	domains := map[string]struct{}{}
	connections := map[string]struct{}{}
	sourceID := ""
	for _, item := range s.datasets {
		if item.DomainKind == domain.DatasetDomainSharded || item.ShardRoute != nil {
			if s.hasJoin {
				return "", "Sharded domains do not support JOIN, including self-joins."
			}
			if len(s.versions) > 1 {
				return "", "Query one dataset at a time in a sharded domain."
			}
		}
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

func (s *Scope) SingleDataset() *domain.Dataset {
	if len(s.versions) == 1 {
		for _, item := range s.datasets {
			return item
		}
	}
	return nil
}

func (s *Scope) RecordDatasets(record *domain.Query) {
	if item := s.SingleDataset(); item != nil {
		record.DatasetID, record.DatasetSlug = item.ID, item.Slug
		return
	}
	for id := range s.versions {
		record.DatasetIDs = append(record.DatasetIDs, id)
	}
	for slug := range s.datasets {
		record.DatasetSlugs = append(record.DatasetSlugs, slug)
	}
	slices.Sort(record.DatasetSlugs)
}

func (s *Scope) add(item *domain.Dataset) error {
	if s == nil || item == nil {
		return nil
	}
	id := item.BindingIdentity()
	if was, ok := s.versions[id]; ok && was != item.Version {
		return fmt.Errorf("dataset %q changed version while binding (%d != %d)", item.Slug, was, item.Version)
	}
	if was, ok := s.datasets[item.Slug]; item.Slug != "" && ok && (was.BindingIdentity() != id || was.Version != item.Version) {
		return fmt.Errorf("dataset %q changed identity or version while binding", item.Slug)
	}
	s.versions[id] = item.Version
	if item.Slug != "" {
		s.datasets[item.Slug] = item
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

func (s *Scope) Timeout() time.Duration {
	if s.timeout > 0 {
		return s.timeout
	}
	return datasource.DefaultQueryTimeout
}

func (s *Scope) Refresh() time.Duration {
	if s != nil && s.refreshSet {
		return s.refresh
	}
	return 0
}
func (s *Scope) AnswerTTL() time.Duration {
	if s != nil && s.ttlSet {
		return s.ttl
	}
	return defaultAnswerTTL
}

const defaultAnswerTTL = 60 * time.Second

// Datasets returns the declaration snapshot indexed by query-visible name.
func (s *Scope) Datasets() map[string]*domain.Dataset { return s.datasets }

// Versions identifies every declaration in the query for result caching and revalidation.
func (s *Scope) Versions() map[string]int64 { return s.versions }

// ConfiguredTimeout is zero when the query only uses the platform defaults.
func (s *Scope) ConfiguredTimeout() time.Duration { return s.timeout }
