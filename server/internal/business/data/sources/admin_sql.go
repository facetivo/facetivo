package sources

import (
	"context"
	"database/sql"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

// AdminSQLSource authorizes direct SQL on an explicitly selected connection.
func (s *SourceService) AdminSQLSource(ctx context.Context, actor *domain.User, sourceID string) (*domain.DataSource, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesQuery); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(sourceID); err != nil {
		return nil, httpx.ErrNotFound
	}
	source, err := s.Get(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	return source, s.checkSourceAccess(ctx, personOf(actor), source, true)
}

// OpenAdminSQL rechecks the direct SQL grant before opening the connection.
func (s *SourceService) OpenAdminSQL(ctx context.Context, actor *domain.User, source *domain.DataSource) (*domain.DataSource, *sql.DB, error) {
	return s.openFor(ctx, personOf(actor), source, true)
}

// AdminSQLCatalog reads schema, table or column metadata through the direct SQL grant.
func (s *SourceService) AdminSQLCatalog(ctx context.Context, actor *domain.User, sourceID, schema, table string, tables bool) (any, error) {
	source, err := s.AdminSQLSource(ctx, actor, sourceID)
	if err != nil {
		return nil, err
	}
	source, db, err := s.OpenAdminSQL(ctx, actor, source)
	if err != nil {
		return nil, err
	}
	switch {
	case table != "":
		columns, err := s.tableColumnsOn(ctx, actor, source, db, table)
		type column struct {
			Name string `json:"name"`
			Type string `json:"type"`
		}
		result := make([]column, 0, len(columns))
		for _, one := range columns {
			result = append(result, column{Name: one.Name, Type: one.Type})
		}
		return result, err
	case tables:
		return s.tablesOn(ctx, actor, source, db, namespaceOf(source), schema)
	default:
		return s.schemasOn(ctx, actor, source, db, namespaceOf(source))
	}
}

// CheckDatasetSource verifies that an already bound dataset's connection is enabled.
func (s *SourceService) CheckDatasetSource(ctx context.Context, actor *domain.User, source *domain.DataSource) error {
	return s.checkSourceAccess(ctx, personOf(actor), source, false)
}

// CanPublishOn checks the grant required when publishing a dataset on a restricted source.
func (s *SourceService) CanPublishOn(ctx context.Context, actor *domain.User, source *domain.DataSource) (bool, error) {
	return s.repo.CanQueryDatasourceFor(ctx, source.ID, string(domain.PrincipalUser), actor.ID)
}

// Lookup reads source metadata and lets dataset callers retain their own error translation.
func (s *SourceService) Lookup(ctx context.Context, id string) (*domain.DataSource, error) {
	return s.repo.GetDataSource(ctx, id)
}
