package data

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/schema"
	"github.com/facetivo/facetivo/server/internal/business/data/sharding"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

func shardRouteProblem(field, message string) error {
	return httpx.ValidationError(map[string]string{field: message})
}

func (s *DatasetService) bindShardRoute(ctx context.Context, actor *domain.User, write DatasetWrite, columns []domain.DatasetColumn) error {
	if write.ShardRoute == nil {
		return nil
	}
	if len(write.ShardKeys) == 0 {
		return shardRouteProblem("shardKeys", "Declare the source columns used by the route function.")
	}
	if _, err := s.shardScripts.Compile(write.ShardRoute.Script); err != nil {
		return shardRouteProblem("shardRoute.script", err.Error())
	}
	sources, err := s.bindShardTables(ctx, actor, write.ShardRoute)
	if err != nil {
		return err
	}
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	for _, target := range write.ShardRoute.Tables {
		group.Go(func() error {
			if err := s.checkShardTableColumns(ctx, actor, sources[target.DataSourceID], target, columns); err != nil {
				return shardRouteProblem("shardRoute.tables", fmt.Sprintf("%s/%s/%s: %s", target.DataSource, target.Database, target.Table, err))
			}
			return nil
		})
	}
	return group.Wait()
}

func (s *DatasetService) bindShardTables(ctx context.Context, actor *domain.User, route *domain.DatasetShardRoute) (map[string]*domain.DataSource, error) {
	if len(route.Tables) == 0 {
		return nil, shardRouteProblem("shardRoute.tables", "Allow at least one physical table.")
	}
	route.Engine = ""
	sources := make(map[string]*domain.DataSource)
	seen := make(map[domain.ShardCoordinate]bool, len(route.Tables))
	for i, target := range route.Tables {
		id, err := uuid.Parse(target.DataSourceID)
		if err != nil {
			return nil, shardRouteProblem("shardRoute.tables", "Select a data source for every allowed table.")
		}
		target.DataSourceID = id.String()
		source := sources[target.DataSourceID]
		if source == nil {
			source, err = s.sources.Lookup(ctx, target.DataSourceID)
			if errors.Is(err, platformdb.ErrNotFound) {
				return nil, shardRouteProblem("shardRoute.tables", "An allowed table's data source no longer exists.")
			}
			if err != nil {
				return nil, err
			}
			if err := s.sources.CheckDatasetSource(ctx, actor, source); err != nil {
				return nil, err
			}
			if source.Restricted {
				allowed, err := s.sources.CanPublishOn(ctx, actor, source)
				if err != nil {
					return nil, err
				}
				if !allowed {
					return nil, shardRouteProblem("shardRoute.tables", fmt.Sprintf("Publishing requires access to data source %q.", source.Slug))
				}
			}
			if route.Engine == "" {
				route.Engine = source.Engine
			}
			if route.Engine != source.Engine {
				return nil, shardRouteProblem("shardRoute.tables", "All allowed tables must use the same database engine.")
			}
			sources[target.DataSourceID] = source
		}
		target, err = normalizeShardTable(target, source)
		if err != nil {
			return nil, shardRouteProblem("shardRoute.tables", err.Error())
		}
		if seen[target.ShardCoordinate] {
			return nil, shardRouteProblem("shardRoute.tables", "List each physical table coordinate once.")
		}
		seen[target.ShardCoordinate] = true
		route.Tables[i] = target
	}
	return sources, nil
}

func normalizeShardTable(target domain.ShardTable, source *domain.DataSource) (domain.ShardTable, error) {
	for _, part := range []*string{&target.Database, &target.Catalog, &target.Schema, &target.Table} {
		*part = strings.TrimSpace(*part)
	}
	target.DataSource = source.Slug
	if target.Database == "" {
		target.Database = source.Database
	}
	if target.Catalog == "" {
		target.Catalog = source.Catalog
	}
	if source.Engine == string(datasource.PostgreSQL) {
		if target.Database != source.Database || !dialect.PlainName(target.Schema) {
			return target, fmt.Errorf("select the PostgreSQL connection's database and an explicit schema")
		}
	} else if target.Schema != "" {
		return target, fmt.Errorf("specify the table's database directly on %s", source.Engine)
	}
	if !dialect.PlainName(target.DataSource) || !dialect.PlainName(target.Database) || !dialect.PlainName(target.Table) {
		return target, fmt.Errorf("select an explicit data source, database and table")
	}
	if message := catalogProblem(source, target.Catalog, target.Database); message != "" {
		return target, errors.New(message)
	}
	return target, nil
}

func shardNamespace(target domain.ShardTable) string {
	if target.Schema != "" {
		return target.Schema
	}
	return target.Database
}

func (s *DatasetService) checkShardTableColumns(ctx context.Context, actor *domain.User, source *domain.DataSource, target domain.ShardTable, columns []domain.DatasetColumn) error {
	found, err := s.suggestShardColumns(ctx, actor, source, target)
	if err != nil {
		return err
	}
	return checkShardColumns(columns, found)
}

func (s *DatasetService) suggestShardColumns(ctx context.Context, actor *domain.User, source *domain.DataSource, target domain.ShardTable) ([]domain.DatasetColumn, error) {
	physical, err := s.sources.ShardTableColumns(ctx, actor, source, target.Catalog, shardNamespace(target)+"."+target.Table)
	if err != nil {
		return nil, err
	}
	return schema.Suggest(physical)
}

func checkShardColumns(declared, actual []domain.DatasetColumn) error {
	byName := make(map[string]*domain.DatasetColumn, len(actual))
	for i := range actual {
		byName[actual[i].Name] = &actual[i]
	}
	for _, column := range declared {
		if column.Expression != "" {
			continue
		}
		if !compatibleShardColumn(&column, byName[column.Name]) {
			return fmt.Errorf("column %q is missing or differs from the published type %q", column.Name, column.DataType)
		}
	}
	return nil
}

func compatibleShardColumn(declared, actual *domain.DatasetColumn) bool {
	if declared == nil {
		return true
	}
	return actual != nil && declared.DataType == actual.DataType &&
		compatibleShardColumn(declared.Element, actual.Element) && compatibleShardColumn(declared.Key, actual.Key) &&
		compatibleShardColumn(declared.Value, actual.Value) && checkShardColumns(declared.Fields, actual.Fields) == nil
}

func (s *DatasetService) routeShard(ctx context.Context, actor *domain.User, item *domain.Dataset, predicates map[string]*queryplan.Expr) (*domain.DataSource, domain.ShardTable, error) {
	values := make(map[string]sharding.Value, len(predicates))
	for name, value := range predicates {
		values[name] = sharding.Value{Type: value.Type, Text: value.Value}
	}
	route, err := s.shardScripts.Compile(item.ShardRoute.Script)
	if err != nil {
		return nil, domain.ShardTable{}, err
	}
	target, err := sharding.Resolve(ctx, route, item.Table, item.ShardKeys, values, item.ShardRoute.Tables)
	if err != nil {
		return nil, domain.ShardTable{}, err
	}
	source, err := s.sources.Lookup(ctx, target.DataSourceID)
	if err != nil {
		return nil, domain.ShardTable{}, err
	}
	if err := s.checkShardTarget(ctx, actor, item, source, target); err != nil {
		return nil, domain.ShardTable{}, err
	}
	return source, target, nil
}

func (s *DatasetService) checkShardTarget(ctx context.Context, actor *domain.User, item *domain.Dataset, source *domain.DataSource, target domain.ShardTable) error {
	bound, err := normalizeShardTable(target, source)
	if err != nil || bound != target || source.Engine != item.ShardRoute.Engine {
		return fmt.Errorf("the selected shard connection changed")
	}
	return s.sources.CheckDatasetSource(ctx, actor, source)
}

type ShardRoutePreviewInput struct {
	Route     domain.DatasetShardRoute `json:"route"`
	Table     string                   `json:"table"`
	ShardKeys []string                 `json:"shardKeys"`
	Columns   []domain.DatasetColumn   `json:"columns"`
	KeysJSON  string                   `json:"keysJSON"`
}

func (s *DatasetService) PreviewShardRoute(ctx context.Context, actor *domain.User, in ShardRoutePreviewInput) (domain.ShardCoordinate, error) {
	var empty domain.ShardCoordinate
	if actor == nil {
		return empty, httpx.ErrForbidden
	}
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDatasetsCreate); err != nil {
		var refused *httpx.Error
		if !errors.As(err, &refused) || refused.Status != http.StatusForbidden {
			return empty, err
		}
		if err := authorization.Require(ctx, s.authz, actor, domain.PermDatasetsUpdate); err != nil {
			return empty, err
		}
	}
	if len(in.ShardKeys) == 0 {
		return empty, shardRouteProblem("shardKeys", "Declare the source columns used by the route function.")
	}
	route, err := s.shardScripts.Compile(in.Route.Script)
	if err != nil {
		return empty, shardRouteProblem("shardRoute.script", err.Error())
	}
	sources, err := s.bindShardTables(ctx, actor, &in.Route)
	if err != nil {
		return empty, err
	}
	if len(in.Columns) == 0 {
		target := in.Route.Tables[0]
		in.Columns, err = s.suggestShardColumns(ctx, actor, sources[target.DataSourceID], target)
		if err != nil {
			return empty, shardRouteProblem("shardRoute.tables", err.Error())
		}
	}
	if err := checkShardKeys(domain.DatasetPhysical, in.ShardKeys, in.Columns); err != nil {
		return empty, err
	}
	values, err := previewShardValues(in)
	if err != nil {
		return empty, shardRouteProblem("keys", err.Error())
	}
	target, err := sharding.Resolve(ctx, route, in.Table, in.ShardKeys, values, in.Route.Tables)
	if err != nil {
		return empty, shardRouteProblem("keys", err.Error())
	}
	return target.ShardCoordinate, nil
}

func previewShardValues(in ShardRoutePreviewInput) (map[string]sharding.Value, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(in.KeysJSON), &keys); err != nil || keys == nil {
		return nil, fmt.Errorf("enter a JSON object with the shard keys")
	}
	types := make(map[string]string, len(in.Columns))
	for _, column := range in.Columns {
		types[column.Name] = column.DataType
	}
	values := make(map[string]sharding.Value, len(in.ShardKeys))
	for _, key := range in.ShardKeys {
		var raw any
		decoder := json.NewDecoder(bytes.NewReader(keys[key]))
		decoder.UseNumber()
		if err := decoder.Decode(&raw); err != nil {
			return nil, fmt.Errorf("provide a value for shard key %q", key)
		}
		typ := types[key]
		text, valid := raw.(string)
		switch typ {
		case datasource.TypeNumber:
			number, ok := raw.(json.Number)
			text, valid = number.String(), ok
		case datasource.TypeBoolean:
			boolean, ok := raw.(bool)
			text, valid = fmt.Sprint(boolean), ok
		}
		if layout, temporal := queryplan.TemporalLiteralLayout(typ, text); temporal {
			_, err := time.Parse(layout, text)
			valid = valid && err == nil
		}
		if !valid || !querylang.ValidLiteral(typ, text) {
			return nil, fmt.Errorf("enter a %s value for shard key %q", typ, key)
		}
		values[key] = sharding.Value{Type: typ, Text: text}
	}
	if len(keys) != len(values) {
		return nil, fmt.Errorf("provide only the declared shard keys")
	}
	return values, nil
}
