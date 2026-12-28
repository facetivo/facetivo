package api

func (a *API) mountAdmin(routes surfaceRoutes) {
	if h := a.prometheus; h != nil {
		routes.scoped("GET /prometheus/connections", a.requireAuth(h.Connections))
		routes.scoped("POST /prometheus/connections", a.requireAuth(h.SaveConnection))
		routes.scoped("PUT /prometheus/connections/{connectionID}", a.requireAuth(h.SaveConnection))
		routes.scoped("DELETE /prometheus/connections/{connectionID}", a.requireAuth(h.DeleteConnection))
		routes.scoped("POST /prometheus/connections/test", a.requireAuth(h.TestConnection))
		routes.scoped("POST /prometheus/connections/{connectionID}/test", a.requireAuth(h.TestConnection))
		routes.scoped("POST /prometheus/connections/{connectionID}/query", a.requireAuth(h.Debug))
	}

	routes.scoped("GET /datasources/{dataSourceID}/sql/catalog", a.requireAuth(a.sqlRuns.SQLCatalog))
	routes.scoped("GET /datasources/{dataSourceID}/sql/policy", a.requireAuth(a.sqlRuns.SQLPolicy))
	routes.scoped("PUT /datasources/{dataSourceID}/sql/policy", a.requireAuth(a.sqlRuns.SQLPolicy))
	routes.scoped("POST /datasources/{dataSourceID}/sql/runs", a.requireAuth(a.sqlRuns.SQLRuns("admin", "submit")))
	routes.scoped("GET /sql/runs", a.requireAuth(a.sqlRuns.SQLRuns("admin", "list")))
	routes.scoped("GET /sql/runs/{runID}", a.requireAuth(a.sqlRuns.SQLRuns("admin", "get")))
	routes.scoped("POST /sql/runs/{runID}/cancel", a.requireAuth(a.sqlRuns.SQLRuns("admin", "cancel")))
	routes.scoped("GET /sql/runs/{runID}/results/{position}", a.requireAuth(a.sqlRuns.SQLRuns("admin", "result")))

	routes.handle("GET /datasets", a.requireAuth(a.dataHandler.ListDatasets))
	routes.handle("GET /datasets/{datasetID}", a.requireAuth(a.dataHandler.GetDataset))
	routes.scoped("GET /dataset-domains", a.requireAuth(a.dataHandler.ListManagedDatasetDomains))
	routes.scoped("POST /dataset-domains", a.requireAuth(a.dataHandler.CreateDatasetDomain))
	routes.scoped("PATCH /dataset-domains/{domainID}", a.requireAuth(a.dataHandler.UpdateDatasetDomain))
	routes.scoped("DELETE /dataset-domains/{domainID}", a.requireAuth(a.dataHandler.DeleteDatasetDomain))
	routes.scoped("GET /dataset-domains/{domainID}/grants", a.requireAuth(a.dataHandler.DatasetDomainAccess))
	routes.scoped("PUT /dataset-domains/{domainID}/grants", a.requireAuth(a.dataHandler.DatasetDomainAccess))

	routes.handle("GET /overview", a.requireAuth(a.handleOverview))

	routes.handle("POST /users", a.requireAuth(a.handleCreateUser))
	routes.handle("GET /users/{userID}", a.requireAuth(a.handleGetUser))
	routes.handle("PATCH /users/{userID}", a.requireAuth(a.handleUpdateUser))
	routes.handle("DELETE /users/{userID}", a.requireAuth(a.handleDeleteUser))
	if a.cfg.IsStandalone() {
		// Somebody else's secret can only be replaced where secrets are the way in.
		routes.handle("POST /users/{userID}/password", a.requireAuth(a.handleResetPassword))
	}

	routes.handle("GET /roles", a.requireAuth(a.handleListRoles))
	routes.handle("POST /roles", a.requireAuth(a.handleCreateRole))
	routes.handle("PATCH /roles/{roleKey}", a.requireAuth(a.handleUpdateRole))
	routes.handle("DELETE /roles/{roleKey}", a.requireAuth(a.handleDeleteRole))
	routes.handle("GET /roles/{roleKey}/permissions", a.requireAuth(a.handleListRolePermissions))
	routes.handle("PUT /roles/{roleKey}/permissions", a.requireAuth(a.handleSetRolePermissions))
	routes.handle("GET /roles/{roleKey}/members", a.requireAuth(a.handleListRoleMembers))
	routes.handle("GET /permissions", a.requireAuth(a.handleListPermissions))

	routes.handle("GET /settings/title-model", a.requireAuth(a.titles.GetTitleModel))
	routes.handle("PUT /settings/title-model", a.requireAuth(a.titles.SetTitleModel))
	routes.scoped("GET /settings/content-language/review", a.requireAuth(a.reviewContentLanguage))
	routes.scoped("PUT /settings/content-language", a.requireAuth(a.setContentLanguage))

	routes.handle("POST /providers", a.requireAuth(a.providers.CreateProvider))
	routes.handle("GET /providers/{providerID}", a.requireAuth(a.providers.GetProvider))
	routes.handle("PATCH /providers/{providerID}", a.requireAuth(a.providers.UpdateProvider))
	routes.handle("DELETE /providers/{providerID}", a.requireAuth(a.providers.DeleteProvider))
	routes.handle("POST /providers/{providerID}/models", a.requireAuth(a.providers.DiscoverProviderModels))
	routes.handle("POST /providers/{providerID}/test", a.requireAuth(a.providers.TestProvider))
	routes.handle("POST /providers/discover", a.requireAuth(a.providers.DiscoverDraft))

	routes.handle("POST /datasources", a.requireAuth(a.sources.CreateDataSource))
	routes.handle("GET /datasources/dialects", a.requireAuth(a.sources.ListDialects))
	routes.handle("POST /datasources/test", a.requireAuth(a.sources.TestDataSourceDraft))
	routes.handle("GET /datasources/{slug}/catalogs", a.requireAuth(a.sources.ListDataSourceCatalogs))
	routes.handle("GET /datasources/{slug}/schemas", a.requireAuth(a.sources.ListDataSourceSchemas))
	routes.handle("GET /datasources/{slug}/tables", a.requireAuth(a.sources.ListDataSourceTables))
	routes.handle("GET /datasources/{dataSourceID}", a.requireAuth(a.sources.GetDataSource))
	routes.handle("PATCH /datasources/{dataSourceID}", a.requireAuth(a.sources.UpdateDataSource))
	routes.handle("DELETE /datasources/{dataSourceID}", a.requireAuth(a.sources.DeleteDataSource))
	routes.handle("POST /datasources/{dataSourceID}/test", a.requireAuth(a.sources.TestDataSource))
	routes.handle("POST /datasources/{dataSourceID}/query", a.requireAuth(a.sources.DebugSQL))
	routes.handle("GET /datasources/{dataSourceID}/grants", a.requireAuth(a.sources.ListDataSourceGrants))
	routes.handle("PUT /datasources/{dataSourceID}/grants", a.requireAuth(a.sources.SetDataSourceGrants))

	routes.handle("GET /audit/entities", a.requireAuth(a.audit.AuditEntities))
	routes.handle("GET /audit/queries", a.requireAuth(a.audit.AuditQueries))
	routes.handle("GET /audit/verify", a.requireAuth(a.audit.VerifyAudit))
	routes.handle("GET /analytics/insights", a.requireAuth(a.analytics.Insights))
	routes.handle("GET /analytics/people", a.requireAuth(a.analytics.People))
	routes.handle("GET /analytics/tokens", a.requireAuth(a.analytics.TokenUsage))
	routes.handle("GET /analytics/person/{actorID}", a.requireAuth(a.analytics.PersonDetail))
	routes.handle("GET /analytics/sessions", a.requireAuth(a.analytics.Sessions))
	routes.handle("GET /analytics/sessions/{sessionID}", a.requireAuth(a.analytics.SessionSequence))

	routes.handle("POST /datasets", a.requireAuth(a.dataHandler.CreateDataset))
	routes.handle("POST /datasets/suggest", a.requireAuth(a.dataHandler.SuggestDataset))
	routes.handle("POST /datasets/preview", a.requireAuth(a.dataHandler.PreviewDataset))
	routes.handle("POST /datasets/shard-route/preview", a.requireAuth(a.dataHandler.PreviewDatasetShardRoute))
	routes.handle("PATCH /datasets/{datasetID}", a.requireAuth(a.dataHandler.UpdateDataset))
	routes.handle("DELETE /datasets/{datasetID}", a.requireAuth(a.dataHandler.DeleteDataset))
	routes.handle("GET /datasets/{datasetID}/grants", a.requireAuth(a.dataHandler.ListDatasetGrants))
	routes.handle("PUT /datasets/{datasetID}/grants", a.requireAuth(a.dataHandler.SetDatasetGrants))
}
