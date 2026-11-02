/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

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

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/apitoken"
	"github.com/leinardi/runhold/internal/auth/localadmin"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
	"github.com/leinardi/runhold/internal/terminal"
)

const shutdownGracePeriod = 30 * time.Second

// terminalShutdownBudget is the terminal manager's share of the grace period: the budget it needs to
// wait out an agent's late terminal.end and still record it. Capping it keeps a stuck agent from
// consuming the whole grace period and leaving nothing for the scheduler, the notifier and the
// HTTP server.
const terminalShutdownBudget = terminal.CloseBudget

func main() {
	err := run()
	if err != nil {
		fmt.Fprintf(
			os.Stderr,
			"controller: %v\n",
			err,
		)
		os.Exit(1)
	}
}

// startBackgroundWork performs the controller's one-shot startup corrections and then launches
// every long-running background loop. Call it after server.New and before ListenAndServe — the
// ordering constraints below are not cosmetic.
func startBackgroundWork(ctx context.Context, srv *server.Server, cfg *config.Config) {
	// Synchronous, and deliberately before everything else here and before ListenAndServe: it
	// rewrites persisted agent liveness left behind by a previous process, which is only sound
	// while no agent session can exist yet. See Server.ReconcileAgentLiveness.
	srv.ReconcileAgentLiveness(ctx)

	// Also before the listener: a crash can leave an action intent holding a target's dispatch
	// lease, and the startup pass settles every one of them — regardless of age, since none can
	// belong to this process — into indeterminate outcomes plus quarantines. Running it before
	// accepting requests means no caller sees a target leased by a dead operation.
	// See Server.StartIntentSweep.
	srv.StartIntentSweep(ctx)

	// StartNotifications must run before StartupSweep: the sweep can publish image_check.stale
	// (images.md §9.10.4) once its timer fires, and the notifier only sees events published after
	// it has subscribed — the bus has no history/replay, so a sweep that publishes before the
	// notifier is listening would lose that notification permanently, with no signal that it
	// happened. The sweep's delay before firing is just timing, not a synchronization guarantee,
	// so this only actually works if construction order puts the subscribe first.
	srv.StartNotifications(ctx)
	srv.StartupSweep(ctx)
	srv.StartEventRetention(ctx, cfg.Events)
	srv.StartTaskRetention(ctx, cfg.Tasks)
	srv.StartServiceUpdateHistoryRetention(ctx, cfg.ServiceUpdateHistory)
	srv.StartMaintenance(ctx)
	srv.StartNotificationRetention(ctx, &cfg.Notifications)
}

func run() error {
	var configPath string

	flag.StringVar(&configPath, "config", "", "path to YAML config file")
	flag.Parse()

	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}

	log := logger.L()

	database, err := db.Open(context.Background(), cfg.DB.Path)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}

	defer database.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Before the rest of startup, so a profile can be taken of it, and returning the error so a
	// refused address stops the process instead of leaving an operator profiling nothing.
	err = startPprof(ctx)
	if err != nil {
		return err
	}

	err = db.Migrate(ctx, database)
	if err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	queries := db.New(database)

	auditor, closeAuditor, auditErr := buildAuditor(queries, cfg.Audit)
	if auditErr != nil {
		return auditErr
	}

	defer closeAuditor()

	regClient, regErr := buildRegistry(cfg.Registries, cfg.Image, queries)
	if regErr != nil {
		return regErr
	}

	srv := server.New(cfg, auditor, queries, regClient)
	startBackgroundWork(ctx, srv, cfg)

	log.Info("listening", slog.String("addr", cfg.Server.Addr))

	errCh := make(chan error, 1)

	go func() {
		serveErr := srv.ListenAndServe()
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}

		close(errCh)
	}()

	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			return fmt.Errorf("server: %w", serveErr)
		}
	case <-ctx.Done():
		log.Info("shutdown signal received")
	}

	err = shutdownServer(srv)
	if err != nil {
		return err
	}

	// errCh closes once ListenAndServe returns; a serve failure that raced the shutdown is still a
	// failure to report, not a clean stop.
	serveErr := <-errCh
	if serveErr != nil {
		return fmt.Errorf("server: %w", serveErr)
	}

	log.Info("controller stopped")

	return nil
}

// loadConfig loads and validates the configuration, configures the logger from it, and checks the
// credential files the auth mode reads, so a controller that could authenticate nobody stops before
// it opens the database.
func loadConfig(configPath string) (*config.Config, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}

	logger.Configure(cfg.Log.Format, cfg.Log.Level, cfg.Log.IncludeTime)

	log := logger.L()

	for _, warning := range cfg.Warnings() {
		log.Warn(warning)
	}

	log.Info("runhold controller starting")

	err = checkAuthFiles(&cfg.Auth)
	if err != nil {
		return nil, err
	}

	return cfg, nil
}

// checkAuthFiles refuses to start a controller whose credential files cannot authenticate anyone.
// Validation only checks that the paths are set; a password file that is missing, empty or holds the
// plaintext password, or a token file that is missing or empty, would otherwise start a controller
// that rejects every request — or every request carrying that token — with nothing but a Warn to
// say why. The error names the key and the path, never the content.
func checkAuthFiles(auth *config.AuthConfig) error {
	switch auth.Mode {
	case config.AuthModeLocalAdmin:
		_, err := localadmin.LoadHash(auth.LocalAdmin.PasswordFile)
		if err != nil {
			return fmt.Errorf("auth.local_admin.password_file: %w", err)
		}
	case config.AuthModeAPITokens:
		tokens := make([]apitoken.TokenConfig, 0, len(auth.APITokens))
		for _, tokenCfg := range auth.APITokens {
			tokens = append(
				tokens,
				apitoken.TokenConfig{Name: tokenCfg.Name, TokenFile: tokenCfg.TokenFile},
			)
		}

		_, err := apitoken.LoadTokens(apitoken.Config{Tokens: tokens})
		if err != nil {
			return fmt.Errorf("auth.api_tokens: %w", err)
		}
	}

	return nil
}

// buildRegistry constructs the registry client from the configured registries.
//
//nolint:ireturn // registry.Client interface returned for dependency injection into the server
func buildRegistry(
	registries []config.RegistryConfig,
	imageCfg config.ImageConfig,
	queries *db.Queries,
) (registry.Client, error) {
	credStore, err := registry.NewCredentialStore(registries)
	if err != nil {
		return nil, fmt.Errorf("build credential store: %w", err)
	}

	// Host backoff is persisted: a controller that restarts mid-backoff would
	// otherwise resume asking a rate-limited registry immediately, which is the
	// behavior the registry was objecting to.
	regClient := registry.New(
		credStore,
		0,
		registry.WithBackoffStore(registry.NewDBBackoffStore(queries)),
		registry.WithTagHardLimit(imageCfg.ReleaseTagHardLimit),
	)

	return regClient, nil
}

// buildAuditor returns the DB-backed auditor, wrapped with external sink fan-out when any audit
// sink is configured. The returned cleanup drains the sink workers on shutdown; it is a no-op when
// no sinks are configured.
//
//nolint:ireturn // Auditor interface returned for dependency injection into the server
func buildAuditor(queries *db.Queries, auditCfg config.AuditConfig) (audit.Auditor, func(), error) {
	auditor := audit.New(queries)

	sinks, err := audit.SinksFromConfig(auditCfg)
	if err != nil {
		return nil, nil, fmt.Errorf("build audit sinks: %w", err)
	}

	if len(sinks) == 0 {
		return auditor, func() {}, nil
	}

	sinkAuditor := audit.NewSinkAuditor(auditor, sinks)

	return sinkAuditor, sinkAuditor.Close, nil
}

// shutdownServer stops the terminal sessions, the maintenance scheduler, the notification engine,
// and the HTTP server in turn, each within shutdownGracePeriod.
//
// Terminal sessions go first, on their own sub-budget. Ending one means asking its agent to detach
// over the agent WebSocket, which the HTTP server owns, so it cannot run after srv.Shutdown; and
// its own budget keeps it from starving what follows.
func shutdownServer(srv *server.Server) error {
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownGracePeriod)
	defer shutdownCancel()

	terminalCtx, terminalCancel := context.WithTimeout(shutdownCtx, terminalShutdownBudget)
	srv.StopTerminal(terminalCtx)
	terminalCancel()

	srv.StopMaintenance(shutdownCtx)
	srv.StopNotifications(shutdownCtx)

	err := srv.Shutdown(shutdownCtx)
	if err != nil {
		return fmt.Errorf("server shutdown: %w", err)
	}

	return nil
}
