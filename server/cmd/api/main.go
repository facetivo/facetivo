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
	"github.com/facetivo/facetivo/server/internal/secret"
	"github.com/facetivo/facetivo/server/internal/service"
	"github.com/facetivo/facetivo/server/internal/store"
)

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
	users := service.NewUserService(userStore)
	groups := service.NewGroupService(userStore)
	roles := service.NewRoleService(userStore)
	issuer := auth.NewIssuer(cfg.JWTSecret, cfg.TokenTTL)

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

	// The catalogue: the harness's own two tools, then whatever the domains offer. A domain that
	// is not listed here simply does not exist to a run — which is the whole point of the
	// boundary: this line is the inventory, and no tool reaches the model by being named in the
	// prompt instead.
	memory, notes := service.NewMemoryService(userStore), service.NewNoteService(userStore)
	toolset := service.NewToolRegistry(service.HarnessTools(),
		service.MemoryTools(memory), service.NoteTools(notes), service.DataSourceTools(datasources))

	conversations := service.NewConversationService(userStore, providers, toolset)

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
			}
		}
	}()

	// Only the admin process owns the schema and the first account; a workbench
	// process joins an existing database.
	if cfg.HasRole(config.RoleAdmin) {
		if err := db.Migrate(ctx, cfg.DatabaseURL); err != nil {
			logger.Error("migration failed", "error", err)
			os.Exit(1)
		}
		if err := users.Bootstrap(ctx, cfg.BootstrapUsername, cfg.BootstrapEmail, cfg.BootstrapPassword, cfg.BootstrapName); err != nil {
			logger.Error("bootstrap failed", "error", err)
			os.Exit(1)
		}
	}

	server := &http.Server{
		Addr: cfg.Addr,
		Handler: api.New(cfg, users, groups, roles, providers, datasources, conversations,
			service.NewMemoryService(userStore), service.NewNoteService(userStore),
			issuer).Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		logger.Info("api listening", "addr", cfg.Addr, "env", cfg.Env, "roles", strings.Join(cfg.Roles, ","), "database", cfg.SafeDatabaseURL())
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
