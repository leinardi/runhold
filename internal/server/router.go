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

package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/auth/apitoken"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/auth/localadmin"
	"github.com/leinardi/runhold/internal/auth/rbac"
	"github.com/leinardi/runhold/internal/auth/reverseproxy"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/wsticket"
)

func (srv *Server) buildRouter() *chi.Mux {
	authMW := srv.buildAuthMiddleware()

	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(middleware.Recoverer)
	router.Use(srv.withOperationTracker)
	router.Use(securityHeaders)
	// HEAD runs the GET handler of any API route, as it does for any HTTP resource. Mounted here
	// rather than on the /api subrouter: GetHead asks the context's router whether a HEAD route
	// exists, which from inside the subrouter is this one, whose SPA catch-all answers every method.
	router.Use(middleware.GetHead)

	router.Get("/healthz", srv.handleHealthz)
	router.Get("/readyz", srv.handleReadyz)

	// The Prometheus endpoint is unauthenticated, so it is mounted only when an operator
	// explicitly enables it (metrics.md §7.8). Collectors are always registered; not serving
	// them is what keeps them private.
	if srv.metricsCfg.Prometheus.Enabled {
		metricsPath := srv.metricsCfg.Prometheus.Path
		if metricsPath == "" {
			metricsPath = defaultMetricsPath
		}

		router.Get(metricsPath, promhttp.Handler().ServeHTTP)
	}

	router.Route("/api", func(apiRouter chi.Router) {
		apiRouter.Use(noStore)
		apiRouter.NotFound(apiNotFound)
		apiRouter.MethodNotAllowed(apiMethodNotAllowed(router))

		// Public endpoints — no auth.
		apiRouter.Post("/agents/enroll", srv.handlers.agents.Enroll)
		apiRouter.Get("/agents/connect", srv.hub.ConnectHandler)

		// WebSocket endpoints — authenticated by a single-use ticket from POST
		// /api/stream/tickets instead of the auth middleware, then role-checked as usual on the
		// ticket's identity. Nothing else in /api accepts a credential in the URL.
		apiRouter.Group(func(eventsRouter chi.Router) {
			eventsRouter.Use(ticketAuth(srv.wsTickets, wsticket.RouteEvents))
			eventsRouter.Use(rbac.RequireRole(identity.RoleViewer))
			eventsRouter.Get("/stream/events", srv.handlers.stream.EventsHandler)
		})
		apiRouter.Group(func(terminalRouter chi.Router) {
			terminalRouter.Use(ticketAuth(srv.wsTickets, wsticket.RouteTerminal))
			// Terminal sessions (v0.3) — admin role required (roadmap §16.3).
			terminalRouter.Use(rbac.RequireRole(identity.RoleAdmin))
			terminalRouter.Get("/stream/terminal", srv.handlers.terminal.StreamHandler)
		})

		// Protected endpoints — require authentication.
		apiRouter.Group(func(protectedRouter chi.Router) {
			protectedRouter.Use(authMW)
			// After auth, so the identity's source is known: ambient credentials (Basic auth,
			// proxy cookies) need a CSRF header on every unsafe method, log-stream lifecycle
			// routes included.
			protectedRouter.Use(requireCSRFHeader)

			protectedRouter.Get("/me", srv.handleMe)
			// Any viewer may ask: the answer is the controller's own health, and a client that
			// cannot read it has no way to tell "degraded" from "gone".
			protectedRouter.Get("/controller/status", srv.handlers.controllerStatus.Status)

			// _debug/audit lets any authenticated viewer write an arbitrary successful audit
			// event — it exists only so e2e tests can generate audit rows without driving a
			// real mutating action end-to-end. It is deliberately absent from api/openapi.yaml
			// and must never be reachable in a real deployment, so it is gated behind an
			// undocumented env var that nothing in config.go or the docs ever sets.
			if debugEndpointsEnabled() {
				protectedRouter.Post("/_debug/audit", srv.handleDebugAudit)
			}

			protectedRouter.Get("/agents", srv.handlers.agents.List)
			protectedRouter.Get("/nodes", srv.handlers.nodes.List)
			protectedRouter.Get("/nodes/{id}", srv.handlers.nodes.Get)
			protectedRouter.Get("/services", srv.handlers.services.List)
			protectedRouter.Get("/services/{id}", srv.handlers.services.Get)
			protectedRouter.Get("/tasks", srv.handlers.tasks.List)
			protectedRouter.Get("/tasks/{id}", srv.handlers.tasks.Get)
			protectedRouter.Get("/containers", srv.handlers.containers.List)
			protectedRouter.Get("/containers/{id}", srv.handlers.containers.Get)
			protectedRouter.Get("/workloads", srv.handlers.workloads.List)
			protectedRouter.Get("/workloads/{id}", srv.handlers.workloads.Get)
			protectedRouter.Get("/networks", srv.handlers.networks.List)
			protectedRouter.Get("/networks/{id}", srv.handlers.networks.Get)
			protectedRouter.Get("/volumes", srv.handlers.volumes.List)
			protectedRouter.Get("/volumes/{name}", srv.handlers.volumes.Get)
			protectedRouter.Get("/configs", srv.handlers.configs.List)
			protectedRouter.Get("/configs/{id}", srv.handlers.configs.Get)
			protectedRouter.Get("/secrets", srv.handlers.secrets.List)
			protectedRouter.Get("/secrets/{id}", srv.handlers.secrets.Get)

			protectedRouter.Get("/containers/{id}/inspect", srv.handlers.containers.Inspect)
			protectedRouter.Get("/services/{id}/inspect", srv.handlers.services.Inspect)
			protectedRouter.Get("/nodes/{id}/inspect", srv.handlers.nodes.Inspect)
			// Reads, like every inspect above: they return the daemon's own document, take no
			// lease and record no audit event, so they sit with the protected reads rather than
			// with the admin mutations on the same objects.
			protectedRouter.Get("/networks/{id}/inspect", srv.handlers.networks.Inspect)
			protectedRouter.Get("/volumes/{name}/inspect", srv.handlers.volumes.Inspect)
			protectedRouter.Get("/configs/{id}/inspect", srv.handlers.configs.Inspect)
			protectedRouter.Get("/secrets/{id}/inspect", srv.handlers.secrets.Inspect)

			// On-demand CPU/Mem (v0.5) — read-only sampling, viewer role sufficient.
			protectedRouter.Get("/containers/{id}/stats", srv.handlers.containers.Stats)
			protectedRouter.Get("/services/{id}/stats", srv.handlers.services.Stats)

			// Log stream and browser event stream — viewer role sufficient.
			protectedRouter.Post("/containers/{id}/logs", srv.handlers.logs.StartContainerLogs)
			protectedRouter.Post("/services/{id}/logs", srv.handlers.logs.StartServiceLogs)
			protectedRouter.Post("/agents/{agentId}/logs", srv.handlers.logs.StartAgentLogs)
			protectedRouter.Delete("/streams/{streamId}", srv.handlers.logs.StopStream)
			protectedRouter.Post("/streams/{streamId}/keepalive", srv.handlers.logs.RenewStream)
			// Viewer role: role checks for the ticket's route happen when it is redeemed.
			protectedRouter.Post("/stream/tickets", srv.handlers.streamTickets.Issue)

			// Audit log — viewer role sufficient.
			protectedRouter.Get("/audit", srv.handlers.audit.List)
			protectedRouter.Get("/audit/export", srv.handlers.audit.Export)
			protectedRouter.Get("/audit/{operationId}", srv.handlers.audit.Get)

			// Image aggregate endpoints (v0.2).
			protectedRouter.Get("/images", srv.handlers.images.List)
			protectedRouter.Get("/images/*", srv.handlers.images.GetOrHistory)
			// Explicit named route for OpenAPI parity with /api/images/{imageRef}/refresh-history.
			// chi prefers it over the wildcard, so it takes every reference that occupies one path
			// segment -- a short one like nginx:1.27, and any percent-encoded one. A reference
			// spelled with raw slashes has more segments than this pattern and falls to /images/*,
			// where GetOrHistory splits the suffix off the captured tail itself.
			protectedRouter.Get(
				"/images/{imageRef}/refresh-history",
				srv.handlers.images.RefreshHistoryByParam,
			)
			protectedRouter.Get(
				"/services/{id}/refresh-history",
				srv.handlers.services.RefreshHistory,
			)
			protectedRouter.Get("/services/{id}/timeline", srv.handlers.services.Timeline)
			protectedRouter.Get(
				"/images/refresh-history/failed",
				srv.handlers.images.RefreshHistoryFailed,
			)

			// Action quarantines (v0.6 Phase 3) — reading which targets are blocked is a
			// diagnostic, so viewer role suffices; clearing one is admin-only, below.
			protectedRouter.Get("/quarantines", srv.handlers.quarantines.List)

			// Current problems (v0.7) — a read-only projection over inventory, so viewer role
			// suffices: it says what is wrong, never what to do about it.
			protectedRouter.Get("/problems", srv.handlers.problems.List)

			// Maintenance jobs and run reports (v0.4a) — viewer role sufficient for reads.
			protectedRouter.Get("/jobs", srv.handlers.jobs.List)
			protectedRouter.Get("/maintenance/runs", srv.handlers.jobs.ListRuns)
			protectedRouter.Get("/maintenance/runs/{runId}", srv.handlers.jobs.GetRun)

			// Admin role required: every mutation, and the reads only an admin may see.
			protectedRouter.Group(func(adminRouter chi.Router) {
				adminRouter.Use(rbac.RequireRole(identity.RoleAdmin))

				// Settings is admin-only (security.md): the auth mode, the token names and roles
				// and the registry hosts are a map of the deployment's access, not something a
				// viewer needs to read the runtime. A read, but it belongs with the admin routes.
				adminRouter.Get("/server/info", srv.handleServerInfo)

				adminRouter.Post("/services/{id}/restart", srv.handlers.services.Restart)
				adminRouter.Post(
					"/services/{id}/refresh-digest",
					srv.handlers.services.RefreshDigest,
				)
				adminRouter.Post(
					"/workloads/{id}/refresh-digest",
					srv.handlers.workloads.RefreshDigest,
				)
				adminRouter.Delete("/services/{id}", srv.handlers.services.Remove)
				adminRouter.Post(
					"/quarantines/{targetType}/{targetId}/acknowledge",
					srv.handlers.quarantines.Acknowledge,
				)

				adminRouter.Post("/containers/{id}/restart", srv.handlers.containers.Restart)
				adminRouter.Post("/containers/{id}/stop", srv.handlers.containers.Stop)
				adminRouter.Delete("/containers/{id}", srv.handlers.containers.Remove)

				// Resource removal (v0.6). Routed by Docker scope at dispatch time, and
				// re-validated server-side against a fresh consumer projection: the client's
				// safeToRemove is advisory, and `unknown` never permits removal.
				adminRouter.Delete("/networks/{id}", srv.handlers.networks.Remove)
				adminRouter.Delete("/volumes/{name}", srv.handlers.volumes.Remove)
				adminRouter.Delete("/configs/{id}", srv.handlers.configs.Remove)
				adminRouter.Delete("/secrets/{id}", srv.handlers.secrets.Remove)

				// Image check endpoints (v0.2).
				adminRouter.Post("/images/check", srv.handlers.images.CheckAll)
				adminRouter.Post("/services/{id}/check", srv.handlers.images.CheckService)

				// Withdrawing an agent's credential: admin only, because it ends that host's
				// session and is what has to happen before its hostname can enroll again.
				adminRouter.Post("/agents/{agentId}/revoke", srv.handlers.agents.Revoke)

				// Maintenance job trigger (v0.4a).
				adminRouter.Post("/jobs/{jobName}/run", srv.handlers.jobs.Run)

				// Node-scoped prune plan preview (v0.4b) and its execution (v0.7). Both are admin
				// only: the preview dispatches a dry-run prune to the node, and the run reclaims
				// space on it.
				adminRouter.Post("/nodes/{id}/prune/plan", srv.handlers.nodes.PrunePlan)
				adminRouter.Post("/nodes/{id}/prune", srv.handlers.nodes.Prune)

				// Live-session visibility and the end action (roadmap §16.8). Ownership limits
				// who may attach; any admin may see a session and end it.
				adminRouter.Get("/terminal/sessions", srv.handlers.terminal.ListSessions)
				adminRouter.Delete(
					"/terminal/sessions/{sessionId}",
					srv.handlers.terminal.EndSession,
				)
			})
		})
	})

	// SPA fallback — must be registered after all /api/* routes.
	router.Handle("/*", spaHandler())

	return router
}

// buildAuthMiddleware returns the auth middleware for the configured mode.
// Only mode "none" (development) gets the passthrough that injects an admin identity; an empty
// or unknown mode denies every request.
//
// Local admin and API tokens compare a credential, so each sits behind the failed-authentication
// limiter; reverse proxy compares nothing and trusts only its configured peers.
func (srv *Server) buildAuthMiddleware() func(http.Handler) http.Handler {
	switch srv.authCfg.Mode {
	case config.AuthModeReverseProxy:
		return reverseproxy.Middleware(reverseproxy.Config{
			TrustedHeaderUser: srv.authCfg.ReverseProxy.TrustedHeaderUser,
			RoleMap:           srv.authCfg.ReverseProxy.RoleMap,
			Peers:             srv.clientIP,
		})

	case config.AuthModeLocalAdmin:
		return localadmin.Middleware(localadmin.Config{
			PasswordFile: srv.authCfg.LocalAdmin.PasswordFile,
			Gate:         newFailedAuthLimiter(srv.clientIP),
		})

	case config.AuthModeAPITokens:
		tokens := make([]apitoken.TokenConfig, 0, len(srv.authCfg.APITokens))

		for _, tc := range srv.authCfg.APITokens {
			tokens = append(tokens, apitoken.TokenConfig{
				Name:      tc.Name,
				Role:      identity.Role(tc.Role),
				TokenFile: tc.TokenFile,
			})
		}

		return apitoken.Middleware(apitoken.Config{
			Tokens: tokens,
			Gate:   newFailedAuthLimiter(srv.clientIP),
		})

	case config.AuthModeNone:
		// Authentication explicitly disabled (development only) — inject an admin identity.
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
				ident := identity.Identity{Actor: "anon", Role: identity.RoleAdmin, Source: "none"}
				next.ServeHTTP(resp, req.WithContext(identity.NewContext(req.Context(), ident)))
			})
		}

	default:
		// Empty or unknown mode. Config validation refuses both, so this is reached only by a
		// caller that built the server around validation; it fails closed rather than guessing.
		return func(http.Handler) http.Handler {
			return http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
				apierr.WriteUnauthenticated(resp)
			})
		}
	}
}
