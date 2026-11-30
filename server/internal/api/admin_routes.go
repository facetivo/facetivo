package api

func (a *API) mountAdmin(routes surfaceRoutes) {
	routes.scoped("GET /datasources/{dataSourceID}/sql/catalog", a.requireAuth(a.dataHandler.SQLCatalog))
	routes.scoped("GET /datasources/{dataSourceID}/sql/policy", a.requireAuth(a.dataHandler.SQLPolicy))
	routes.scoped("PUT /datasources/{dataSourceID}/sql/policy", a.requireAuth(a.dataHandler.SQLPolicy))
	routes.scoped("POST /datasources/{dataSourceID}/sql/runs", a.requireAuth(a.dataHandler.SQLRuns("admin", "submit")))
	routes.scoped("GET /sql/runs", a.requireAuth(a.dataHandler.SQLRuns("admin", "list")))
	routes.scoped("GET /sql/runs/{runID}", a.requireAuth(a.dataHandler.SQLRuns("admin", "get")))
	routes.scoped("POST /sql/runs/{runID}/cancel", a.requireAuth(a.dataHandler.SQLRuns("admin", "cancel")))
	routes.scoped("GET /sql/runs/{runID}/results/{position}", a.requireAuth(a.dataHandler.SQLRuns("admin", "result")))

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

	routes.handle("POST /providers", a.requireAuth(a.providers.CreateProvider))
	routes.handle("GET /providers/{providerID}", a.requireAuth(a.providers.GetProvider))
	routes.handle("PATCH /providers/{providerID}", a.requireAuth(a.providers.UpdateProvider))
	routes.handle("DELETE /providers/{providerID}", a.requireAuth(a.providers.DeleteProvider))
	routes.handle("POST /providers/{providerID}/models", a.requireAuth(a.providers.DiscoverProviderModels))
	routes.handle("POST /providers/{providerID}/test", a.requireAuth(a.providers.TestProvider))
	routes.handle("POST /providers/discover", a.requireAuth(a.providers.DiscoverDraft))

	routes.handle("POST /datasources", a.requireAuth(a.dataHandler.CreateDataSource))
	routes.handle("GET /datasources/dialects", a.requireAuth(a.dataHandler.ListDialects))
	routes.handle("POST /datasources/test", a.requireAuth(a.dataHandler.TestDataSourceDraft))
	routes.handle("GET /datasources/{slug}/schemas", a.requireAuth(a.dataHandler.ListDataSourceSchemas))
	routes.handle("GET /datasources/{slug}/tables", a.requireAuth(a.dataHandler.ListDataSourceTables))
	routes.handle("GET /datasources/{dataSourceID}", a.requireAuth(a.dataHandler.GetDataSource))
	routes.handle("PATCH /datasources/{dataSourceID}", a.requireAuth(a.dataHandler.UpdateDataSource))
	routes.handle("DELETE /datasources/{dataSourceID}", a.requireAuth(a.dataHandler.DeleteDataSource))
	routes.handle("POST /datasources/{dataSourceID}/test", a.requireAuth(a.dataHandler.TestDataSource))
	routes.handle("POST /datasources/{dataSourceID}/query", a.requireAuth(a.dataHandler.DebugSQL))
	routes.handle("GET /datasources/{dataSourceID}/grants", a.requireAuth(a.dataHandler.ListDataSourceGrants))
	routes.handle("PUT /datasources/{dataSourceID}/grants", a.requireAuth(a.dataHandler.SetDataSourceGrants))

	routes.handle("GET /audit/entities", a.requireAuth(a.dataHandler.AuditEntities))
	routes.handle("GET /audit/queries", a.requireAuth(a.dataHandler.AuditQueries))
	routes.handle("GET /audit/verify", a.requireAuth(a.dataHandler.VerifyAudit))
	routes.handle("GET /analytics/insights", a.requireAuth(a.dataHandler.Insights))
	routes.handle("GET /analytics/people", a.requireAuth(a.dataHandler.People))
	routes.handle("GET /analytics/person/{actorID}", a.requireAuth(a.dataHandler.PersonDetail))
	routes.handle("GET /analytics/sessions", a.requireAuth(a.dataHandler.Sessions))
	routes.handle("GET /analytics/sessions/{sessionID}", a.requireAuth(a.dataHandler.SessionSequence))

	routes.handle("POST /datasets", a.requireAuth(a.dataHandler.CreateDataset))
	routes.handle("POST /datasets/suggest", a.requireAuth(a.dataHandler.SuggestDataset))
	routes.handle("POST /datasets/preview", a.requireAuth(a.dataHandler.PreviewDataset))
	routes.handle("PATCH /datasets/{datasetID}", a.requireAuth(a.dataHandler.UpdateDataset))
	routes.handle("DELETE /datasets/{datasetID}", a.requireAuth(a.dataHandler.DeleteDataset))
	routes.handle("GET /datasets/{datasetID}/grants", a.requireAuth(a.dataHandler.ListDatasetGrants))
	routes.handle("PUT /datasets/{datasetID}/grants", a.requireAuth(a.dataHandler.SetDatasetGrants))
}
