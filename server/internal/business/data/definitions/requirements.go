package definitions

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// Serialize dependency checks with revision writes and retirement. A referenced
// condition cannot disappear between validation and insertion of the metric.
func lockDefinitions(ctx context.Context, tx *sql.Tx, datasetID string) error {
	return tx.QueryRowContext(ctx, "SELECT id FROM datasets WHERE id = $1 FOR NO KEY UPDATE", datasetID).Scan(&datasetID)
}

func prepareRequirements(ctx context.Context, tx *sql.Tx, scope Scope, datasetID string, item *domain.DataDefinition, previous int64) ([]byte, error) {
	if previous != 0 {
		var kind string
		var old []byte
		err := tx.QueryRowContext(ctx, `SELECT kind, requires FROM dataset_definition_versions
            WHERE scope_type = $1 AND scope_id = $2 AND dataset_id = $3 AND name = $4 AND version = $5`,
			scope.Kind, scope.ID, datasetID, item.Name, previous).Scan(&kind, &old)
		if err != nil {
			return nil, err
		}
		if kind == "filter" && item.Kind != "filter" {
			if err := checkDependents(ctx, tx, scope, datasetID, item.Name); err != nil {
				return nil, err
			}
		}
		if kind == "metric" && item.Kind != "metric" && old != nil {
			return nil, httpx.ValidationError(map[string]string{"kind": "Remove the metric requirements before changing its type."})
		}
		// Preserve constraints when an older client updates other properties.
		// An explicit empty selection removes the constraint.
		if item.Requires == nil && old != nil {
			if err = json.Unmarshal(old, &item.Requires); err != nil {
				return nil, err
			}
		}
	}
	rule := item.Requires
	if rule == nil {
		return nil, nil
	}
	invalid := func(message string) ([]byte, error) {
		return nil, httpx.ValidationError(map[string]string{"requires": message})
	}
	if item.Kind != "metric" || (rule.Mode != "all" && rule.Mode != "any") || rule.Conditions == nil {
		return invalid("Select all or any required conditions for a metric.")
	}
	if len(rule.Conditions) == 0 {
		item.Requires = nil
		return nil, nil
	}
	seen := make(map[string]bool)
	for _, name := range rule.Conditions {
		if !sqlparse.ValidDataDefinitionName(name) || name == item.Name || seen[name] {
			return invalid("Choose distinct conditions from this dataset.")
		}
		seen[name] = true
	}
	encoded, err := json.Marshal(rule)
	if err != nil {
		return nil, err
	}
	var count int
	err = tx.QueryRowContext(ctx, `SELECT count(*)`+dataDefinitionJoin+`
        AND NOT d.retired AND v.version = d.version AND v.kind = 'filter'
        AND d.name IN (SELECT jsonb_array_elements_text($4::jsonb->'conditions'))`,
		scope.Kind, scope.ID, datasetID, encoded).Scan(&count)
	if err != nil {
		return nil, err
	}
	if count != len(rule.Conditions) {
		return invalid("Choose active conditions in this workspace and dataset.")
	}
	return encoded, nil
}

func checkDependents(ctx context.Context, tx *sql.Tx, scope Scope, datasetID, name string) error {
	var metric string
	err := tx.QueryRowContext(ctx, "SELECT v.name"+dataDefinitionJoin+`
        AND NOT d.retired AND v.version = d.version AND v.requires->'conditions' ? $4
        ORDER BY v.name LIMIT 1`, scope.Kind, scope.ID, datasetID, name).Scan(&metric)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return httpx.ValidationError(map[string]string{"requires": fmt.Sprintf("Metric @%s still requires @%s. Remove the dependency before retiring this condition.", metric, name)})
}
