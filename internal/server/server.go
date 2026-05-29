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

package server

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/leinardi/driftlock/internal/audit"
	"github.com/leinardi/driftlock/internal/config"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 2 * time.Minute
	contentTypeJSON   = "application/json"
)

// Server wraps an http.Server with chi routing.
type Server struct {
	httpSrv *http.Server
	auditor audit.Auditor
}

// New constructs a Server wired with all v0.1 routes.
func New(cfg config.ServerConfig, auditor audit.Auditor) *Server {
	srv := &Server{auditor: auditor}
	srv.httpSrv = &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.buildRouter(),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}

	return srv
}

// Handler returns the underlying http.Handler (useful for testing without starting a listener).
func (srv *Server) Handler() http.Handler {
	return srv.httpSrv.Handler
}

// ListenAndServe starts the HTTP listener.
func (srv *Server) ListenAndServe() error {
	err := srv.httpSrv.ListenAndServe()
	if err != nil {
		return fmt.Errorf("listen and serve: %w", err)
	}

	return nil
}

// Shutdown gracefully drains in-flight requests.
func (srv *Server) Shutdown(ctx context.Context) error {
	err := srv.httpSrv.Shutdown(ctx)
	if err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}

	return nil
}

func (srv *Server) buildRouter() *chi.Mux {
	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(middleware.Recoverer)

	router.Get("/healthz", srv.handleHealthz)
	router.Get("/readyz", srv.handleReadyz)
	router.Handle("/metrics", promhttp.Handler())

	router.Route("/api", func(apiRouter chi.Router) {
		apiRouter.Post("/_debug/audit", srv.handleDebugAudit)
	})

	return router
}

func (*Server) handleHealthz(resp http.ResponseWriter, _ *http.Request) {
	resp.WriteHeader(http.StatusOK)
}

func (*Server) handleReadyz(resp http.ResponseWriter, _ *http.Request) {
	resp.WriteHeader(http.StatusOK)
}

func (srv *Server) handleDebugAudit(resp http.ResponseWriter, req *http.Request) {
	now := time.Now().UTC()
	evt := &audit.Event{
		Trigger:    audit.TriggerManual,
		Actor:      "debug",
		TargetType: audit.TargetService,
		TargetID:   "debug-target",
		Action:     "debug_write",
		Result:     audit.ResultSuccess,
		StartedAt:  now,
		EndedAt:    now,
	}

	err := srv.auditor.Record(req.Context(), evt)
	if err != nil {
		http.Error(resp, "failed to record audit event", http.StatusInternalServerError)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.WriteHeader(http.StatusCreated)
	_, _ = resp.Write([]byte(`{"status":"ok"}`))
}
