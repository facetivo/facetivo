package data

import (
	"context"
	"encoding/json"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// PreparedDatasetSQL carries the provenance checked again before execution or result access.
type PreparedDatasetSQL struct {
	DomainID string
	SourceID string
	Engine   string
	Binding  string
	Timeout  time.Duration
	plan     *askedQuestion
}

// MatchesBinding accepts the expanded-query fingerprint used by runs queued before SQL run
// provenance was separated from the answer cache key.
func (p *PreparedDatasetSQL) MatchesBinding(binding string) bool {
	return binding == p.Binding || binding == p.plan.answerKey()
}

// PrepareDatasetSQL authorizes and binds one governed statement for an asynchronous run.
func (s *DatasetService) PrepareDatasetSQL(ctx context.Context, actor *domain.User, groupID, domainID, statement string) (*PreparedDatasetSQL, error) {
	question, declared, domainID, err := s.resolveSQL(ctx, actor, groupID, domainID, statement)
	if err != nil {
		return nil, err
	}
	plan, err := s.prepareBound(ctx, actor, *question, declared, domainID)
	if err != nil {
		return nil, err
	}
	if !plan.local && plan.shards == nil {
		if err := s.sources.CheckDatasetSource(ctx, actor, plan.source); err != nil {
			return nil, err
		}
	}
	// Every worker prepares and checks the current expressions. Compare the underlying dataset and
	// connection versions so revising a workspace definition does not invalidate the queued SQL.
	binding := "dataset-sql-v2:" + digestAnswer(struct {
		Compiler      string
		Statement     string
		GroupID       string
		DomainID      string
		Source        string
		SourceVersion int64
		Engine        string
		Versions      map[string]int64
		ShardBinding  string `json:",omitempty"`
	}{queryCompilerVersion, statement, groupID, domainID, plan.source.ID, plan.source.Version,
		plan.written.Name, plan.read.Versions(), plan.shardBinding()})
	return &PreparedDatasetSQL{DomainID: domainID, SourceID: plan.source.ID, Engine: plan.source.Engine,
		Binding: binding, Timeout: plan.read.ConfiguredTimeout(), plan: plan}, nil
}

// RunDatasetSQL executes a prepared governed query without reading or writing the answer cache.
func (s *DatasetService) RunDatasetSQL(ctx context.Context, actor *domain.User, prepared *PreparedDatasetSQL, maxRows int, timeout time.Duration) (datasource.SQLResult, error) {
	plan := prepared.plan
	// Fetch one extra row to distinguish an exact preview from a truncated result.
	if !plan.question.LimitZero && (plan.question.Limit <= 0 || plan.question.Limit > maxRows) {
		if plan.local {
			plan.question.Limit = maxRows + 1
		} else {
			plan.query.Limit = maxRows + 1
		}
	}
	answer, err := s.executeChecked(ctx, actor, plan, "dataset_sql", datasource.Limits{
		MaxRows: maxRows, MaxBytes: datasource.SQLResultBytes, Timeout: timeout,
		CancelStarRocks: datasource.Engine(prepared.Engine) == datasource.StarRocks,
	})
	if err != nil {
		return datasource.SQLResult{}, err
	}
	result := datasource.SQLResult{Kind: "table", Columns: answer.Columns, Truncated: answer.Truncated}
	if !plan.local {
		result.Rows = answer.Rows
		return result, nil
	}
	size := 0
	for _, row := range answer.Rows {
		encoded, err := json.Marshal(row)
		if err != nil {
			return datasource.SQLResult{}, err
		}
		if len(result.Rows) >= maxRows || size+len(encoded)+1 > datasource.SQLResultBytes {
			result.Truncated = true
			break
		}
		size += len(encoded) + 1
		result.Rows = append(result.Rows, row)
	}
	return result, nil
}
