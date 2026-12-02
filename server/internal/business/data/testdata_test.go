package data

import (
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	"database/sql"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
)

// testDeps is the module's collaborators over whatever database a test provides: its own
// repository, the authorization source, and the group questions it asks.
func testData(db *sql.DB) (*Repo, authorization.Overrides, groupScope) {
	accountsRepo := accounts.NewRepo(db)
	users := accounts.NewUserService(accountsRepo, "", true)
	return NewRepo(db, audit.NewRepo(db)), accountsRepo, groups.New(groups.NewRepo(db), users, accountsRepo)
}

// testRegistry is the catalogue these tools are offered through: the same one a run holds, built
// from what this module contributes and nothing else.
func testRegistry(t *testing.T) *tooling.ToolRegistry {
	t.Helper()
	return tooling.NewToolRegistry(nil, DatasetTools(NewDatasets(nil, nil, nil, nil)))
}
