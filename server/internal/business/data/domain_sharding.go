package data

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

func lockDatasetDomain(ctx context.Context, tx *sql.Tx, write DatasetWrite) error {
	if write.DomainVersion == 0 {
		return nil
	}
	var version int64
	err := tx.QueryRowContext(ctx, `SELECT version FROM dataset_domains WHERE id = $1 FOR SHARE`, write.DomainID).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) || err == nil && version != write.DomainVersion {
		return shardRouteProblem("domainId", "The data domain changed. Reload it before saving the dataset.")
	}
	return err
}

func (s *DatasetService) writeDomainBinding(ctx context.Context, actor *domain.User, id, name, description string, in datasetDomainInput) (domain.DatasetDomain, error) {
	var existing domain.DatasetDomain
	if id != "" {
		if _, err := uuid.Parse(id); err != nil {
			return existing, httpx.ErrNotFound
		}
		var err error
		existing, err = s.datasetDomainBinding(ctx, id)
		if err != nil {
			return existing, err
		}
		if existing.Version != in.ExpectedVersion {
			return existing, httpx.ErrConflict
		}
	}
	next := existing
	next.Name, next.Description = name, description
	if len(in.Sharding) != 0 {
		next.Sharding = nil
		decoder := json.NewDecoder(bytes.NewReader(in.Sharding))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&next.Sharding); err != nil {
			return next, shardRouteProblem("sharding", "Enter a valid sharding configuration.")
		}
	}
	if in.DataSourceID != "" {
		next.DataSourceID = strings.TrimSpace(in.DataSourceID)
	}
	next.Kind = domain.DatasetDomainSingle
	if next.Sharding != nil {
		next.Kind = domain.DatasetDomainSharded
	}
	if in.Kind != "" && in.Kind != next.Kind {
		return next, shardRouteProblem("kind", "A sharded domain requires a shard route. A single-connection domain uses one data source.")
	}
	if next.Kind == domain.DatasetDomainSharded {
		next.DataSourceID = ""
	} else {
		source, err := uuid.Parse(next.DataSourceID)
		if err != nil {
			return next, shardRouteProblem("dataSourceId", "Select a connection.")
		}
		next.DataSourceID = source.String()
	}

	var members map[string]int64
	switchingToSharded := next.Kind == domain.DatasetDomainSharded && existing.Kind != domain.DatasetDomainSharded
	changed := next.DataSourceID != existing.DataSourceID || !reflect.DeepEqual(next.Sharding, existing.Sharding)
	if changed {
		columns, err := s.bindDomainSharding(ctx, actor, next.Sharding)
		if err != nil {
			return next, err
		}
		if id != "" {
			members, err = domainPhysicalMembers(ctx, s.repo.db, id)
			if err != nil {
				return next, err
			}
			if len(members) > 0 && next.DataSourceID != existing.DataSourceID && !switchingToSharded {
				return next, shardRouteProblem("dataSourceId", "Move the existing source-backed datasets before switching this domain to a different single connection.")
			}
			if err := s.checkDomainMembers(ctx, next, members, columns); err != nil {
				return next, err
			}
		}
	}
	var encoded []byte
	if next.Sharding != nil {
		encoded, _ = json.Marshal(next.Sharding)
	}
	if id == "" {
		err := s.repo.db.QueryRowContext(ctx, `
			INSERT INTO dataset_domains (id, name, description, datasource_id, sharding)
			VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5)
			RETURNING id, version`, platformdb.NewID(), name, description, next.DataSourceID, encoded).
			Scan(&next.ID, &next.Version)
		return next, err
	}

	tx, err := s.repo.db.BeginTx(ctx, nil)
	if err != nil {
		return next, err
	}
	defer tx.Rollback()
	var version int64
	if err := tx.QueryRowContext(ctx, `SELECT version FROM dataset_domains WHERE id = $1 FOR UPDATE`, id).Scan(&version); err != nil {
		return next, err
	}
	if version != in.ExpectedVersion {
		return next, httpx.ErrConflict
	}
	if changed {
		current, err := domainPhysicalMembers(ctx, tx, id)
		if err != nil {
			return next, err
		}
		if !maps.Equal(members, current) {
			return next, httpx.ErrConflict
		}
		// Bindings and cached answers use dataset versions. A type change also affects local tables.
		typeChanged := existing.Kind != next.Kind
		if _, err := tx.ExecContext(ctx, `
			UPDATE datasets SET version = version + 1, updated_at = now(),
				datasource_id = CASE WHEN $2 AND kind = 'physical' THEN NULL ELSE datasource_id END,
				schema_name = CASE WHEN $2 AND kind = 'physical' THEN '' ELSE schema_name END,
				catalog_name = CASE WHEN $2 AND kind = 'physical' THEN '' ELSE catalog_name END
			WHERE domain_id = $1 AND (kind = 'physical' OR $3)`, id, switchingToSharded, typeChanged); err != nil {
			return next, err
		}
	}
	err = tx.QueryRowContext(ctx, `
		UPDATE dataset_domains SET name = $2, description = $3, datasource_id = NULLIF($4, '')::uuid,
			sharding = $5, version = version + 1
		WHERE id = $1 RETURNING id, version, (SELECT count(*) FROM datasets WHERE domain_id = $1)`,
		id, name, description, next.DataSourceID, encoded).
		Scan(&next.ID, &next.Version, &next.DatasetCount)
	if err != nil {
		return next, err
	}
	return next, tx.Commit()
}

func domainPhysicalMembers(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, id string) (map[string]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT id::text, version FROM datasets WHERE domain_id = $1 AND kind <> 'table'`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	members := map[string]int64{}
	for rows.Next() {
		var id string
		var version int64
		if err := rows.Scan(&id, &version); err != nil {
			return nil, err
		}
		members[id] = version
	}
	return members, rows.Err()
}

type shardTableSchema struct {
	address domain.ShardTable
	columns []domain.DatasetColumn
}

func (s *DatasetService) bindDomainSharding(ctx context.Context, actor *domain.User, cfg *domain.DomainSharding) (map[string][]shardTableSchema, error) {
	if cfg == nil {
		return nil, nil
	}
	if len(cfg.Keys) == 0 {
		return nil, shardRouteProblem("shardKeys", "Declare at least one shard key for the data domain.")
	}
	seen := map[string]bool{}
	for i, key := range cfg.Keys {
		key = strings.TrimSpace(key)
		if !dialect.PlainName(key) || seen[key] {
			return nil, shardRouteProblem("shardKeys", "List distinct shard key column names.")
		}
		cfg.Keys[i], seen[key] = key, true
	}
	if len(cfg.Tables) == 0 {
		return nil, shardRouteProblem("shardRoute.tables", "Add at least one logical table with allowed physical tables.")
	}
	script, err := s.shardScripts.Compile(cfg.Script)
	if err != nil {
		return nil, shardRouteProblem("shardRoute.script", err.Error())
	}
	if len(cfg.Tables) > 1 && script.NumParams() != 2 {
		return nil, shardRouteProblem("shardRoute.script", "Use def route(table, keys) when the domain has multiple logical tables.")
	}
	cfg.Engine = ""
	schemas := make(map[string][]shardTableSchema, len(cfg.Tables))
	for _, name := range slices.Sorted(maps.Keys(cfg.Tables)) {
		if !dialect.PlainName(name) {
			return nil, shardRouteProblem("shardRoute.tables", fmt.Sprintf("%q is not a logical table name.", name))
		}
		route := cfg.Route(name)
		if route == nil {
			return nil, shardRouteProblem("shardRoute.tables", fmt.Sprintf("Allow a physical table for logical table %q.", name))
		}
		sources, err := s.bindShardTables(ctx, actor, route)
		if err != nil {
			return nil, err
		}
		if cfg.Engine != "" && cfg.Engine != route.Engine {
			return nil, shardRouteProblem("shardRoute.tables", "All shard connections in one domain must use the same engine.")
		}
		cfg.Engine = route.Engine
		for _, target := range route.Tables {
			columns, err := s.suggestShardColumns(ctx, actor, sources[target.DataSourceID], target)
			if err == nil {
				err = checkShardKeys(domain.DatasetPhysical, cfg.Keys, columns)
			}
			if err != nil {
				return nil, shardRouteProblem("shardRoute.tables", fmt.Sprintf("%s/%s: %s", target.DataSource, target.Table, err))
			}
			schemas[name] = append(schemas[name], shardTableSchema{address: target, columns: columns})
		}
	}
	return schemas, nil
}

func (s *DatasetService) checkDomainMembers(ctx context.Context, next domain.DatasetDomain, members map[string]int64, schemas map[string][]shardTableSchema) error {
	if next.Sharding == nil {
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(members)) {
		item, err := s.repo.GetDatasetMetadata(ctx, id)
		if errors.Is(err, platformdb.ErrNotFound) {
			return httpx.ErrConflict
		}
		if err != nil {
			return err
		}
		if item.Kind != domain.DatasetPhysical {
			return shardRouteProblem("kind", fmt.Sprintf("Move query dataset %q to a single-connection domain before changing the domain type.", item.Name))
		}
		if err := checkShardKeys(item.Kind, next.Sharding.Keys, item.Columns); err != nil {
			return shardRouteProblem("shardKeys", fmt.Sprintf("%s: %s", item.Name, err))
		}
		if len(schemas[item.Table]) == 0 {
			return shardRouteProblem("shardRoute.tables", fmt.Sprintf("Logical table %q is used by dataset %q.", item.Table, item.Name))
		}
		for _, target := range schemas[item.Table] {
			if err := checkShardColumns(item.Columns, target.columns); err != nil {
				return shardRouteProblem("shardRoute.tables", fmt.Sprintf("%s on %s/%s: %s", item.Name, target.address.DataSource, target.address.Table, err))
			}
		}
	}
	return nil
}
