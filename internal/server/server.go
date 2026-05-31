/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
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

	"github.com/leinardi/driftlock/internal/api/agents"
	"github.com/leinardi/driftlock/internal/api/nodes"
	"github.com/leinardi/driftlock/internal/audit"
	"github.com/leinardi/driftlock/internal/config"
	"github.com/leinardi/driftlock/internal/db"
	"github.com/leinardi/driftlock/internal/transport/hub"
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
	httpSrv   *http.Server
	auditor   audit.Auditor
	agentsHdl *agents.Handler
	nodesHdl  *nodes.Handler
	hub       *hub.Hub
}

// New constructs a Server wired with all v0.1 routes.
func New(
	cfg config.ServerConfig,
	auditor audit.Auditor,
	queries *db.Queries,
	bootstrapToken string,
) *Server {
	agentHub := hub.New(queries)
	agentsHdl := agents.New(queries, bootstrapToken)
	nodesHdl := nodes.New(queries)
	srv := &Server{
		auditor:   auditor,
		agentsHdl: agentsHdl,
		nodesHdl:  nodesHdl,
		hub:       agentHub,
	}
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
		apiRouter.Post("/agents/enroll", srv.agentsHdl.Enroll)
		apiRouter.Get("/agents", srv.agentsHdl.List)
		apiRouter.Get("/agents/connect", srv.hub.ConnectHandler)
		apiRouter.Get("/nodes", srv.nodesHdl.List)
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
