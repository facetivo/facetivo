package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/sources"

	"github.com/facetivo/facetivo/server/internal/business/data/sqlruns"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"

	"github.com/facetivo/facetivo/server/internal/business/analytics"
	"github.com/facetivo/facetivo/server/internal/business/audit"
	"github.com/facetivo/facetivo/server/internal/business/briefs"

	"github.com/facetivo/facetivo/server/internal/business/agents"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"

	"github.com/facetivo/facetivo/server/internal/business/conversations"

	"github.com/facetivo/facetivo/server/internal/business/presets"
	"github.com/facetivo/facetivo/server/internal/business/promquery"

	"github.com/facetivo/facetivo/server/internal/business/memories"
	"github.com/facetivo/facetivo/server/internal/business/notes"
	"github.com/facetivo/facetivo/server/internal/business/providers"
	"github.com/facetivo/facetivo/server/internal/business/titles"

	"github.com/facetivo/facetivo/server/internal/business/data"

	"github.com/facetivo/facetivo/server/internal/business/dashboards"
	"github.com/facetivo/facetivo/server/internal/business/documents"
	"github.com/facetivo/facetivo/server/internal/business/externals"

	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/business/handbook"
	"github.com/facetivo/facetivo/server/internal/business/integrations"
	"github.com/facetivo/facetivo/server/internal/business/mcptools"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/objects"

	"github.com/facetivo/facetivo/server/internal/api"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/auth"
	"github.com/facetivo/facetivo/server/internal/platform/config"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// How long the query log stays in the database. A statement record is read for "what touched this
// table" over the last weeks; older than that it is volume, not evidence.
const queryLogRetentionDays = 30

// Activity events and per-account token usage share the same retention window.
const eventRetentionDays = 90

// How long an object survives the call that produced it. Long enough that tidying a conversation is
// not losing what was put away out of it yesterday; past that, nothing points at it and nothing will.
const objectGraceDays = 7

func main() {
	envFile := flag.String("envfile", "", "read variables from this dotenv file before the environment (default ./.env when present)")
	flag.Parse()

	cfg, err := config.Load(*envFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "facetivo:", err)
		os.Exit(1)
	}

	level := slog.LevelDebug
	if cfg.IsProduction() {
		level = slog.LevelInfo
	}
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	if err := cfg.Validate(); err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	var mcpOrigin, mcpWorkbenchOrigin string
	if cfg.MCPOAuthPublicOrigin != "" {
		mcpOrigin, err = mcptools.CanonicalOrigin(cfg.MCPOAuthPublicOrigin)
		if err != nil {
			logger.Error("invalid APP_MCP_OAUTH_PUBLIC_ORIGIN", "error", err)
			os.Exit(1)
		}
	}
	if cfg.MCPOAuthWorkbenchOrigin != "" {
		mcpWorkbenchOrigin, err = mcptools.CanonicalOrigin(cfg.MCPOAuthWorkbenchOrigin)
		if err != nil {
			logger.Error("invalid APP_MCP_OAUTH_WORKBENCH_ORIGIN", "error", err)
			os.Exit(1)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	conn, err := db.Open(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		logger.Error("database unavailable", "error", err)
		os.Exit(1)
	}
	defer conn.Close()

	// Accounts owns its own tables; the store keeps the modules that have not moved yet, and asks
	// accounts where role permission overrides are read instead of querying them a second time.
	accountsRepo := accounts.NewRepo(conn)
	groupsRepo := groups.NewRepo(conn)
	users := accounts.NewUserService(accountsRepo, cfg.Issuer, cfg.IsStandalone())
	groupsService := groups.New(groupsRepo, users, accountsRepo)
	roles := accounts.NewRoleService(accountsRepo)

	// The API initializes the schema and owner before building the sign-in service.
	if err := db.Migrate(ctx, cfg.DatabaseURL); err != nil {
		logger.Error("migration failed", "error", err)
		os.Exit(1)
	}
	if err := users.Bootstrap(ctx, cfg.BootstrapUsername, cfg.BootstrapEmail, cfg.BootstrapName,
		cfg.BootstrapSubject, cfg.BootstrapPassword); err != nil {
		logger.Error("bootstrap failed", "error", err)
		os.Exit(1)
	}

	// The one way in. Built here so a key set that cannot be reached, or an
	// algorithm that cannot work with the key source, stops the process instead
	// of failing the first sign-in.
	signIn, session, err := authBridge(ctx, cfg, accountsRepo)
	if err != nil {
		logger.Error("auth is misconfigured", "error", err)
		os.Exit(1)
	}

	// Built even when no provider exists: a wrong APP_ENCRYPTION_KEY must fail at
	// boot, not the first time someone saves a key and finds it unreadable.
	cipher, err := secret.NewCipher(cfg.EncryptionKey)
	if err != nil {
		logger.Error("invalid APP_ENCRYPTION_KEY", "error", err,
			"hint", "generate one with: openssl rand -base64 32")
		os.Exit(1)
	}
	providerRepo := providers.NewRepo(conn)
	providersService := providers.NewService(providerRepo, accountsRepo, cipher)
	externalTools, err := externals.New(conn, groupsService, cipher, cfg.ExternalToolsPrivateHosts,
		cfg.ExternalToolsWorkloadIdentities, cfg.ExternalToolsOAuthCallback)
	if err != nil {
		logger.Error("external tools are misconfigured", "error", err)
		os.Exit(1)
	}

	// One pool for every data source the platform talks to. Connections are
	// opened server-side and reused while the row is unchanged; the sweep keeps a
	// data source nobody touches from holding a socket open on someone else's
	// database. Built before the conversations, because a run reaches data through
	// this and the tool it reaches with is registered with the conversation service.
	sourcePool := datasource.NewPool(5*time.Minute, 4)
	defer sourcePool.Close()
	auditRepo := audit.NewRepo(conn)
	analyticsRepo := analytics.NewRepo(conn)
	dataRepo := data.NewRepo(conn, auditRepo)
	sourceService := sources.NewSources(sources.NewRepo(conn, auditRepo), accountsRepo, groupsService, cipher, sourcePool)
	datasets := data.NewDatasets(dataRepo, accountsRepo, groupsService, sourceService)
	prometheus := promquery.New(conn, cipher, accountsRepo, groupsService.CanSee)
	sqlRuns := sqlruns.New(sqlruns.NewRepo(conn, auditRepo), sourceService, datasets, accountsRepo, accountsRepo.GetByID)
	sqlRunContext, stopSQLRuns := context.WithCancel(ctx)
	waitSQLRuns := sqlRuns.Start(sqlRunContext)
	defer func() {
		stopSQLRuns()
		waitSQLRuns()
	}()

	// The catalogue: the harness's own two tools, then whatever the domains offer. A domain that
	// is not listed here simply does not exist to a run — which is the whole point of the
	// boundary: this line is the inventory, and no tool reaches the model by being named in the
	// prompt instead.
	memory := memories.New(memories.NewRepo(conn))
	// Pages are built before the catalogue because a run may write one: the tools are the same
	// service the editor calls, so what a conversation can change is what its reader could change.
	documentRepo := documents.NewRepo(conn)
	documentsService := documents.New(documentRepo, accountsRepo, groupsService)
	// Presets likewise: installing one from a run writes the same assembly the composer writes.
	presetRepo := presets.NewRepo(conn)
	presetsService := presets.New(presetRepo, groupsService)
	briefsService := briefs.New(briefs.NewRepo(conn), groupsService)
	// Dashboards are pages of answers rather than a capability: a panel asks its datasets when it is
	// drawn, so a dashboard nobody may read a column of is a dashboard of refusals, not a leak.
	dashboardsRepo := dashboards.NewRepo(conn)
	dashboardsService := dashboards.New(dashboardsRepo, groupsService, datasets, prometheus)
	// The catalogue holds the preset tools, and installing a preset writes a conversation's record of
	// what it works under — so the conversation exists before the catalogue that can change it.
	threads := conversations.New(store.NewRepo(conn), providersService, nil, users).
		WithPresets(presetsService).
		WithBriefs(briefsService).
		WithSpaces(groupsService)
	// A note belongs to a thread, and the thread decides who may read it.
	notesService := notes.New(notes.NewRepo(conn), threads)
	// Bytes a run put away. Stored by a call that says something is going to refer to them, read back
	// by whatever does — so this is built before the tools that offer it.
	objectsRepo := objects.NewRepo(conn)
	if cfg.ObjectsS3Bucket != "" {
		bucket, bucketErr := objects.NewS3Bucket(ctx, objects.S3Config{
			Bucket:    cfg.ObjectsS3Bucket,
			Region:    cfg.ObjectsS3Region,
			Endpoint:  cfg.ObjectsS3Endpoint,
			Prefix:    cfg.ObjectsS3Prefix,
			AccessKey: cfg.ObjectsS3AccessKey,
			SecretKey: cfg.ObjectsS3SecretKey,
		})
		if bucketErr != nil {
			logger.Error("objects cannot reach their bucket", "error", bucketErr)
			os.Exit(1)
		}
		if ensureErr := bucket.Ensure(ctx); ensureErr != nil {
			logger.Error("objects cannot use their bucket", "error", ensureErr)
			os.Exit(1)
		}
		// Two places, one table: an object over the threshold goes to the bucket, everything else
		// stays in its row, and each row says which it is. Rows written before this keep working
		// for the same reason.
		threshold := cfg.ObjectsS3Threshold
		if threshold == 0 {
			threshold = objects.DefaultThreshold
		}
		objectsRepo.Storing(bucket, threshold)
		logger.Info("object bytes are kept in a bucket", "bucket", cfg.ObjectsS3Bucket)
	}
	objectsService := objects.New(objectsRepo, groupsService)
	// Bytes a call puts away, and bytes a turn carries in: the same store, read from both ends.
	threads.WithPutter(objectsService).WithPictures(objectsService).WithObjects(objectsService)
	toolset := tooling.NewToolRegistry(harness.HarnessTools(),
		memories.MemoryTools(memory), notes.NoteTools(notesService),
		data.DatasetTools(datasets), promquery.Tools(prometheus),
		objects.Tools(objectsService),
		documents.DocumentTools(documentsService), conversations.PresetTools(presetsService, threads),
		conversations.BriefTools(briefsService),
		dashboards.DashboardProvider(dashboardsService),
		harness.ContextTools())
	threads.WithTools(toolset)
	mcpServer := mcptools.New(conn, users, threads, mcpOrigin, mcpWorkbenchOrigin)

	titleRepo := titles.NewRepo(conn)
	titlesService := titles.New(titleRepo, accountsRepo, providersService)
	threads.WithTitles(titlesService)
	agentRepo := agents.NewRepo(conn)
	agentsService := agents.New(agentRepo, providersService, toolset, users, groupsService, accountsRepo).
		WithExternalTools(externalTools.ValidateSelection)
	handbookService := handbook.New(handbook.NewRepo(conn), groupsService, agentsService)
	// A thread started from an agent inherits that agent's configuration, so the conversation asks
	// the agent module — after both exist.
	threads.WithAgents(agentsService).WithHandbookDefaults(handbookService).
		WithExternalTools(externalTools.Tools).WithMCPExternalTools(externalTools.WorkspaceTools)
	connectorRepo := connectors.NewRepo(conn)
	connectorsService := connectors.New(ctx, connectorRepo, cipher)
	integrationService := integrations.New(conn, threads, func(ctx context.Context, actorID, id string) (*domain.Connector, error) {
		return connectorRepo.Connector(ctx, id, actorID)
	}, cipher)
	reminders := newConversationReminders(conn, threads)
	wireIntegrations(threads, connectorsService, integrationService, reminders, users)
	go threads.RunExecutor(ctx)
	connectorsService.Start()
	connectorsService.StartConversationReplies(ctx, threads.ChannelFinalReply)
	integrationService.Start(ctx)
	reminders.Start(ctx)

	// Closing a socket is bookkeeping over a map held in this process: no SQL, no
	// round trip, so it can run often and should, because the TTL it enforces is
	// measured in minutes.
	go func() {
		sweep := time.NewTicker(30 * time.Second)
		defer sweep.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-sweep.C:
				if closed := sourcePool.Sweep(); closed > 0 {
					logger.Info("closed idle data source connections", "count", closed)
				}
			}
		}
	}()

	// Authentication checks expiration on use. The hourly sweep reclaims expired rows.
	go func() {
		sweep := time.NewTicker(time.Hour)
		defer sweep.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-sweep.C:
				if err := mcpServer.Prune(ctx); err != nil {
					logger.Warn("could not prune expired MCP OAuth credentials", "error", err)
				}
				// The answer cache is a cache: rows are deleted for being old, not for being
				// wrong, and nothing reads them by name afterwards.
				if pruned, err := datasets.PruneAnswers(ctx); err != nil {
					logger.Warn("could not prune cached answers", "error", err)
				} else if pruned > 0 {
					logger.Info("pruned cached answers", "count", pruned)
				}
				// An object outlives what it came from, but not forever: the reference goes null when
				// that call does, and a null that has stood for a week is a row nothing has a reason
				// to hold. Nothing here reads the bodies, so the sweep is one indexed delete over an
				// index that only holds the orphans.
				if pruned, err := objectsService.Sweep(ctx,
					time.Now().UTC().AddDate(0, 0, -objectGraceDays)); err != nil {
					logger.Warn("could not sweep orphaned objects", "error", err)
				} else if pruned > 0 {
					logger.Info("swept objects nothing refers to", "count", pruned)
				}
				// Thirty days of statements. The audit trail is deliberately not swept: it is a
				// digest chain, and its head is what makes the rest checkable — while it grows by a
				// handful of rows a week rather than thousands a day.
				if pruned, err := auditRepo.PruneQueries(ctx, time.Now().UTC().AddDate(0, 0, -queryLogRetentionDays)); err != nil {
					logger.Warn("could not prune the query log", "error", err)
				} else if pruned > 0 {
					logger.Info("pruned the query log", "rows", pruned, "days", queryLogRetentionDays)
				}
				cutoff := time.Now().UTC().AddDate(0, 0, -eventRetentionDays)
				if pruned, err := analyticsRepo.PruneEvents(ctx, cutoff); err != nil {
					logger.Warn("could not prune events", "error", err)
				} else if pruned > 0 {
					logger.Info("pruned events", "rows", pruned, "days", eventRetentionDays)
				}
				if pruned, err := analyticsRepo.PruneTokenUsage(ctx, cutoff); err != nil {
					logger.Warn("could not prune token usage", "error", err)
				} else if pruned > 0 {
					logger.Info("pruned token usage", "rows", pruned, "days", eventRetentionDays)
				}
			}
		}
	}()

	server := &http.Server{
		Addr: cfg.Addr,
		Handler: api.New(cfg, users, groupsService, roles, providers.NewHandler(providersService),
			data.NewHandler(datasets), sources.NewHandler(sourceService), dashboards.NewHandler(dashboardsService), sqlruns.NewHandler(sqlRuns),
			audit.NewHandler(audit.New(auditRepo, accountsRepo)), analytics.NewHandler(analytics.New(analyticsRepo, accountsRepo)),
			agents.NewHandler(agentsService, threads),
			documents.NewHandler(documentsService), threads, presetsService, titles.NewHandler(titlesService),
			memories.NewHandler(memory), notes.NewHandler(notesService),
			objects.NewHandler(objectsService),
			signIn, session).WithConnectors(connectorsService).WithIntegrations(integrationService).WithContentLanguage(contentlanguage.New(conn, accountsRepo)).
			WithBriefs(briefs.NewHandler(briefsService)).WithHandbook(handbook.NewHandler(handbookService)).WithPrometheus(prometheus).
			WithExternalTools(externalTools).WithMCPTools(mcpServer).Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// A turn is a stream, and a stream is as long as the work: a write deadline here would
		// cut every reply at a minute, silently, because the handler keeps working after its
		// connection is gone. Liveness is kept by the periodic comment line instead, and a client
		// that has walked away is noticed by the write failing or by the cancel poll.
		WriteTimeout: 0,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		logger.Info("api listening", "addr", cfg.Addr, "env", cfg.Env,
			"mode", cfg.AuthMode, "issuer", cfg.Issuer, "database", cfg.SafeDatabaseURL())
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server stopped unexpectedly", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
}

// authBridge builds the one door this deployment has. Exactly one of the two is
// constructed: a standalone process signs its own sessions and has nobody to
// verify against, an external one verifies and holds no session at all.
func authBridge(ctx context.Context, cfg config.Config, users *accounts.Repo) (*accounts.SignIn, *auth.Session, error) {
	if cfg.IsStandalone() {
		return nil, auth.NewSession(cfg.JWTSecret, cfg.TokenTTL), nil
	}

	verifier, err := auth.NewVerifier(auth.VerifierConfig{
		Issuer:       cfg.Issuer,
		Audience:     cfg.Audience,
		JWKSURL:      cfg.JWKSURL,
		Secret:       cfg.HMACSecret,
		Algs:         cfg.Algs,
		SubjectClaim: cfg.SubjectClaim,
		EmailClaim:   cfg.EmailClaim,
		NameClaim:    cfg.NameClaim,
		GroupsClaim:  cfg.GroupsClaim,
	})
	if err != nil {
		return nil, nil, err
	}
	// The set is read once above, so a broken URL stops the boot; this keeps it fresh afterwards
	// without making any request wait for the fetch.
	verifier.Watch(ctx)

	policy := accounts.Policy{
		DefaultRole: domain.Role(cfg.DefaultRole),
		AllowGroups: cfg.AllowGroups,
	}
	// A subject seen for the first time becomes an account, so its role has to
	// exist before anyone arrives rather than at the moment someone does.
	if _, err := users.GetRole(ctx, cfg.DefaultRole); err != nil {
		return nil, nil, fmt.Errorf("APP_EXTERNAL_DEFAULT_ROLE %q is not a role: %w", cfg.DefaultRole, err)
	}
	return accounts.NewSignIn(verifier, users, policy), nil, nil
}
