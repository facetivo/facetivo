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
	"strings"
	"syscall"
	"time"

	"github.com/facetivo/facetivo/server/internal/api"
	"github.com/facetivo/facetivo/server/internal/auth"
	"github.com/facetivo/facetivo/server/internal/config"
	"github.com/facetivo/facetivo/server/internal/datasource"
	"github.com/facetivo/facetivo/server/internal/db"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/secret"
	"github.com/facetivo/facetivo/server/internal/service"
	"github.com/facetivo/facetivo/server/internal/store"
)

// How long the query log stays in the database. A statement record is read for "what touched this
// table" over the last weeks; older than that it is volume, not evidence.
const queryLogRetentionDays = 30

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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	conn, err := db.Open(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		logger.Error("database unavailable", "error", err)
		os.Exit(1)
	}
	defer conn.Close()

	userStore := store.New(conn)
	users := service.NewUserService(userStore, cfg.Issuer, cfg.IsStandalone())
	groups := service.NewGroupService(userStore)
	roles := service.NewRoleService(userStore)

	// Only the admin process owns the schema and the first account; a workbench
	// process joins an existing database. This runs before the sign-in source is
	// built, because that source checks the role it hands new accounts against
	// rows a migration has to have created.
	if cfg.HasRole(config.RoleAdmin) {
		if err := db.Migrate(ctx, cfg.DatabaseURL); err != nil {
			logger.Error("migration failed", "error", err)
			os.Exit(1)
		}
		if err := users.Bootstrap(ctx, cfg.BootstrapUsername, cfg.BootstrapEmail, cfg.BootstrapName,
			cfg.BootstrapSubject, cfg.BootstrapPassword); err != nil {
			logger.Error("bootstrap failed", "error", err)
			os.Exit(1)
		}
	}

	// The one way in. Built here so a key set that cannot be reached, or an
	// algorithm that cannot work with the key source, stops the process instead
	// of failing the first sign-in.
	signIn, session, err := authBridge(ctx, cfg, userStore)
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
	providers := service.NewProviderService(userStore, cipher)

	// One pool for every data source the platform talks to. Connections are
	// opened server-side and reused while the row is unchanged; the sweep keeps a
	// data source nobody touches from holding a socket open on someone else's
	// database. Built before the conversations, because a run reaches data through
	// this and the tool it reaches with is registered with the conversation service.
	sourcePool := datasource.NewPool(5*time.Minute, 4)
	defer sourcePool.Close()
	datasources := service.NewDataSourceService(userStore, cipher, sourcePool)
	datasets := service.NewDatasetService(userStore, datasources)

	// The catalogue: the harness's own two tools, then whatever the domains offer. A domain that
	// is not listed here simply does not exist to a run — which is the whole point of the
	// boundary: this line is the inventory, and no tool reaches the model by being named in the
	// prompt instead.
	memory, notes := service.NewMemoryService(userStore), service.NewNoteService(userStore)
	// Pages are built before the catalogue because a run may write one: the tools are the same
	// service the editor calls, so what a conversation can change is what its reader could change.
	documents := service.NewDocumentService(userStore)
	// Presets likewise: installing one from a run writes the same assembly the composer writes.
	presets := service.NewPresetService(userStore)
	toolset := service.NewToolRegistry(service.HarnessTools(),
		service.MemoryTools(memory), service.NoteTools(notes),
		service.DataSourceTools(datasources), service.DatasetTools(datasets),
		service.DocumentTools(documents), service.PresetTools(presets), service.ContextTools())

	titles := service.NewTitleService(userStore, providers)
	conversations := service.NewConversationService(userStore, providers, toolset).
		WithPresets(presets).WithTitles(titles)
	agents := service.NewAgentService(userStore, providers, toolset)

	// A stream that dies leaves its reply half-written: the row was reserved when the
	// turn opened, and the text lands in chunks. Compaction is the writer's job, so a
	// writer that is gone is nobody's job — hence a sweep. Every process runs it; the
	// version check keeps two of them from compacting the same reply.
	go func() {
		sweep := time.NewTicker(30 * time.Second)
		defer sweep.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-sweep.C:
				count, err := conversations.SweepStaleReplies(ctx, 2*time.Minute)
				if err != nil {
					logger.Error("sweep interrupted replies", "error", err)
				} else if count > 0 {
					logger.Info("compacted interrupted replies", "count", count)
				}
				if closed := sourcePool.Sweep(); closed > 0 {
					logger.Info("closed idle data source connections", "count", closed)
				}
				// The answer cache is a cache: rows are deleted for being old, not for being
				// wrong, and nothing reads them by name afterwards.
				if pruned, err := userStore.PruneAnswers(ctx); err != nil {
					logger.Warn("could not prune cached answers", "error", err)
				} else if pruned > 0 {
					logger.Info("pruned cached answers", "count", pruned)
				}
				// Thirty days of statements. The audit trail is deliberately not swept: it is a
				// digest chain, and its head is what makes the rest checkable — while it grows by a
				// handful of rows a week rather than thousands a day.
				if pruned, err := userStore.PruneQueries(ctx, time.Now().UTC().AddDate(0, 0, -queryLogRetentionDays)); err != nil {
					logger.Warn("could not prune the query log", "error", err)
				} else if pruned > 0 {
					logger.Info("pruned the query log", "rows", pruned, "days", queryLogRetentionDays)
				}
			}
		}
	}()

	server := &http.Server{
		Addr: cfg.Addr,
		Handler: api.New(cfg, users, groups, roles, providers, datasources, datasets, agents,
			documents, conversations, presets, titles,
			service.NewMemoryService(userStore), service.NewNoteService(userStore),
			signIn, session).Router(),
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
		logger.Info("api listening", "addr", cfg.Addr, "env", cfg.Env, "roles", strings.Join(cfg.Roles, ","),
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
func authBridge(ctx context.Context, cfg config.Config, users *store.Store) (*service.SignIn, *auth.Session, error) {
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

	policy := service.Policy{
		DefaultRole: domain.Role(cfg.DefaultRole),
		AllowGroups: cfg.AllowGroups,
	}
	// A subject seen for the first time becomes an account, so its role has to
	// exist before anyone arrives rather than at the moment someone does.
	if _, err := users.GetRole(ctx, cfg.DefaultRole); err != nil {
		return nil, nil, fmt.Errorf("APP_EXTERNAL_DEFAULT_ROLE %q is not a role: %w", cfg.DefaultRole, err)
	}
	return service.NewSignIn(verifier, users, policy), nil, nil
}
