/*
 * Copyright 2026 Roberto Leinardi.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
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

	"github.com/leinardi/driftlock/internal/audit"
	"github.com/leinardi/driftlock/internal/config"
	"github.com/leinardi/driftlock/internal/db"
	"github.com/leinardi/driftlock/internal/logger"
	"github.com/leinardi/driftlock/internal/server"
)

const shutdownGracePeriod = 30 * time.Second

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

func run() error {
	var configPath string

	flag.StringVar(&configPath, "config", "", "path to YAML config file")
	flag.Parse()

	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger.Configure(cfg.Log.Format, cfg.Log.Level, cfg.Log.IncludeTime)

	log := logger.L()
	log.Info("driftlock controller starting")

	database, err := db.Open(context.Background(), cfg.DB.Path)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}

	defer database.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	err = db.Migrate(ctx, database)
	if err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	queries := db.New(database)
	auditor := audit.New(queries)
	srv := server.New(cfg.Server, auditor)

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

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownGracePeriod)
	defer shutdownCancel()

	err = srv.Shutdown(shutdownCtx)
	if err != nil {
		return fmt.Errorf("server shutdown: %w", err)
	}

	<-errCh

	log.Info("controller stopped")

	return nil
}
