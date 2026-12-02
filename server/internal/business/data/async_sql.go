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
	BoundSQL string
	Timeout  time.Duration
	plan     *askedQuestion
}

// PrepareDatasetSQL authorizes and binds one governed statement for an asynchronous run.
func (s *DatasetService) PrepareDatasetSQL(ctx context.Context, actor *domain.User, groupID, domainID, statement string) (*PreparedDatasetSQL, error) {
	pins := map[int]int64{}
	question, declared, domainID, err := s.resolveSQLWithPins(ctx, actor, groupID, domainID, statement, pins)
	if err != nil {
		return nil, err
	}
	plan, err := s.prepareBound(ctx, actor, *question, declared, domainID)
	if err != nil {
		return nil, err
	}
	if !plan.local {
		if err := s.sources.CheckDatasetSource(ctx, actor, plan.source); err != nil {
			return nil, err
		}
	}
	var saved string
	if len(pins) != 0 {
		saved = pinDefinitions(statement, pins)
	}
	return &PreparedDatasetSQL{DomainID: domainID, SourceID: plan.source.ID, Engine: plan.source.Engine,
		Binding: plan.answerKey(), BoundSQL: saved, Timeout: plan.read.ConfiguredTimeout(), plan: plan}, nil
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
