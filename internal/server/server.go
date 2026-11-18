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
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/leinardi/runhold/internal/api/agents"
	apiAudit "github.com/leinardi/runhold/internal/api/audit"
	"github.com/leinardi/runhold/internal/api/configs"
	"github.com/leinardi/runhold/internal/api/containers"
	"github.com/leinardi/runhold/internal/api/controllerstatus"
	apiImages "github.com/leinardi/runhold/internal/api/images"
	apiJobs "github.com/leinardi/runhold/internal/api/jobs"
	apiLogs "github.com/leinardi/runhold/internal/api/logs"
	"github.com/leinardi/runhold/internal/api/networks"
	"github.com/leinardi/runhold/internal/api/nodes"
	apiProblems "github.com/leinardi/runhold/internal/api/problems"
	"github.com/leinardi/runhold/internal/api/quarantines"
	"github.com/leinardi/runhold/internal/api/secrets"
	"github.com/leinardi/runhold/internal/api/services"
	"github.com/leinardi/runhold/internal/api/stream"
	"github.com/leinardi/runhold/internal/api/tasks"
	apiTerminal "github.com/leinardi/runhold/internal/api/terminal"
	"github.com/leinardi/runhold/internal/api/volumes"
	"github.com/leinardi/runhold/internal/api/workloads"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/clientip"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/notify"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/scheduler"
	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/wsticket"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 30 * time.Second
	startupSweepDelay = 30 * time.Second
	idleTimeout       = 2 * time.Minute
	contentTypeJSON   = "application/json"
	// defaultMetricsPath is where the Prometheus endpoint mounts when metrics.prometheus.path
	// is left empty (it also matches the config default).
	defaultMetricsPath = "/metrics"
)

// handlers are the API handlers buildRouter mounts, one per resource.
type handlers struct {
	agents           *agents.Handler
	nodes            *nodes.Handler
	services         *services.Handler
	tasks            *tasks.Handler
	containers       *containers.Handler
	workloads        *workloads.Handler
	networks         *networks.Handler
	volumes          *volumes.Handler
	configs          *configs.Handler
	secrets          *secrets.Handler
	quarantines      *quarantines.Handler
	problems         *apiProblems.Handler
	logs             *apiLogs.Handler
	stream           *stream.Handler
	streamTickets    *stream.TicketHandler
	terminal         *apiTerminal.Handler
	audit            *apiAudit.Handler
	controllerStatus *controllerstatus.Handler
	images           *apiImages.Handler
	jobs             *apiJobs.Handler
}

// Server wraps an http.Server with chi routing.
type Server struct {
	httpSrv *http.Server
	auditor audit.Auditor
	authCfg config.AuthConfig
	// clientIP is the one answer to "is this peer a trusted proxy" and "who is the client",
	// built from server.trusted_proxies and shared by every consumer whatever the auth mode.
	clientIP *clientip.Resolver
	// wsTickets holds the single-use WebSocket tickets; in memory only, so a restart voids them.
	wsTickets          *wsticket.Store
	metricsCfg         config.MetricsConfig
	imagePolicyDefault string
	registryHosts      []string
	queries            *db.Queries
	handlers           handlers
	terminalMgr        *terminal.Manager
	engine             *imagecheck.Engine
	hub                *hub.Hub
	dispatcher         *dispatcher.Dispatcher
	runner             *maintenance.Runner
	scheduler          *scheduler.Scheduler
	notifier           *notify.Notifier
	sinkStatus         audit.SinkStatusProvider
	bus                *eventbus.Bus
	// ops tracks every detached operation a request or a scheduled run starts, so shutdown can
	// close admission, wake the dispatches still waiting by draining the agent sessions, and then
	// wait for them to settle before the database closes.
	ops *opctx.Tracker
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

// ReconcileAgentLiveness corrects persisted agent liveness left over from a previous process.
//
// It is synchronous and must be called before ListenAndServe: no agent session exists yet at that
// point, so every agent row still claiming "online" is by definition a leftover from a controller
// that stopped without running its disconnect handlers. Running it after the listener is up would
// race a reconnecting agent's own online transition and immediately mark a genuinely-connected
// agent offline. See db.Queries.ReconcileAgentLiveness for why the leftover matters: the
// agent_node_bindings 30-minute handoff reads exactly those columns.
//
// A failure here is logged, not fatal — the controller is still fully functional; only the
// unattended binding-handoff path degrades until the affected agents next connect and disconnect.
func (srv *Server) ReconcileAgentLiveness(ctx context.Context) {
	rows, err := srv.queries.ReconcileAgentLiveness(ctx, time.Now())
	if err != nil {
		logger.L().Warn("agent liveness reconciliation failed",
			slog.String("err", err.Error()))

		return
	}

	if rows > 0 {
		logger.L().Info("reconciled stale agent liveness at startup",
			slog.Int64("agents", rows))
	}
}

// StartupSweep runs a one-shot image-check sweep in the background after a short
// delay so agents have time to push their initial inventory snapshot.
func (srv *Server) StartupSweep(ctx context.Context) {
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(startupSweepDelay):
		}

		srv.RunStartupSweepNow(ctx)
	}()
}

// RunStartupSweepNow is StartupSweep's synchronous body, split out so tests can trigger it directly
// without waiting on startupSweepDelay's timer.
func (srv *Server) RunStartupSweepNow(ctx context.Context) {
	logger.L().Info("starting startup image-check sweep")

	// Run once before CheckAll: CheckAll's registry work has no bounded startup deadline, so a
	// stalled or unreachable registry could otherwise suppress this config-sanity warning
	// indefinitely. This warning is a static comparison of configured hosts against
	// already-persisted service/container image refs — it does not depend on this sweep's own
	// outcome — so running it first costs nothing and cannot be starved by CheckAll hanging.
	imagecheck.WarnUnmatchedRegistryHosts(ctx, srv.queries, srv.registryHosts)

	// Also deferred so it runs again after this sweep's CheckAll returns, regardless of outcome:
	// the startup sweep is itself a scan run (images.md §9.10.1), and the frozen contract calls
	// for the warning once at startup *and* after every scan run — the startup sweep is both.
	defer imagecheck.WarnUnmatchedRegistryHosts(ctx, srv.queries, srv.registryHosts)

	// Sweep, not CheckAll: the startup sweep is a scan run (images.md §9.10.1), and a scan run
	// answers the release question too. On an install that never enables the scheduled scan job
	// this is the only scan run that ever happens, so skipping it here would mean release
	// detection never runs at all on such a deployment.
	summary, releases, err := srv.engine.Sweep(ctx)
	if err != nil {
		logger.L().Warn("startup image-check sweep failed", slog.String("err", err.Error()))

		return
	}

	logger.L().Info("startup image-check sweep complete",
		slog.Int("checked", summary.Checked),
		slog.Int("updateAvailable", summary.UpdateAvailable),
		slog.Int("authFailed", summary.AuthFailed),
		slog.Int("releasesChecked", releases.Checked),
		slog.Int("majorAvailable", releases.MajorAvailable))

	// The startup sweep is itself a scan run (images.md §9.10.4's "end of each scan run"), and —
	// unlike the unmatched-host warning above — staleness reflects state CheckAll just wrote, so
	// it belongs after CheckAll succeeds, not before. This matters in particular because
	// maintenance.image_scan (the scheduled job) defaults to disabled: for an operator who never
	// enables it, this startup sweep is the only scan run that ever happens, and skipping the
	// check here would mean image_check.stale never fires at all on such an install. staleAfter
	// comes from the same normalized job config the scheduled scan job uses, so both share one
	// source of truth (maintenance.image_scan.stale_after).
	staleAfter := time.Duration(0)
	if job, ok := srv.runner.Job(maintenance.JobNameImageScan); ok {
		staleAfter = job.StaleAfter
	}

	imagecheck.PublishStaleImageChecks(ctx, srv.queries, srv.bus, staleAfter)
}

// StartIntentSweep starts the orphaned-action-intent sweep.
//
// Every mutating action writes an intent before dispatching, and that row is the target's dispatch
// lease. A controller that dies between dispatching and settling therefore leaves the lease held
// with nobody to release it; the sweep converts such an intent into an indeterminate audit event
// plus a quarantine, in one transaction, so the target is never momentarily unguarded.
//
// The startup pass settles every intent, not just expired ones: this process has not dispatched
// anything yet, so any intent already in the table was left by a previous controller and no live
// operation owns it. Waiting out IntentExpiry would instead leave those targets leased — and every
// caller 409'd — for up to fifteen more minutes after a crash.
func (srv *Server) StartIntentSweep(ctx context.Context) {
	srv.dispatcher.SweepAllIntents(ctx, time.Now().UTC())
	srv.dispatcher.StartIntentSweep(ctx)
}

// StartMaintenance recovers any run left in "running" status by a previous crash — this must
// happen before the scheduler starts dispatching, so a crash never leaves a stale row masking a
// real in-flight run (maintenance.md §10.11) — then starts the maintenance scheduler.
func (srv *Server) StartMaintenance(ctx context.Context) {
	err := srv.runner.RecoverOrphans(ctx)
	if err != nil {
		logger.L().Error("recover orphaned maintenance runs", slog.String("err", err.Error()))
	}

	// The scheduler's runs dispatch on contexts derived from this one, so carrying the tracker
	// here is what makes a scheduled mutation one shutdown waits for.
	srv.scheduler.Start(opctx.WithTracker(ctx, srv.ops))
}

// StopMaintenance halts the maintenance scheduler, waiting for any in-flight run to finish up to
// ctx's deadline.
func (srv *Server) StopMaintenance(ctx context.Context) {
	err := srv.scheduler.Stop(ctx)
	if err != nil {
		logger.L().Error("stop maintenance scheduler", slog.String("err", err.Error()))
	}
}

// StopTerminal ends every live terminal session and drains their audit records.
//
// It runs first at shutdown, before the maintenance scheduler, the notifier and the HTTP server.
// The order is not cosmetic: ending a session means asking its agent to end it, and the agent
// sockets are the HTTP server's — once that is shut down there is nothing left to ask through.
func (srv *Server) StopTerminal(ctx context.Context) {
	err := srv.terminalMgr.Close(ctx)
	if err != nil {
		logger.L().Error("stop terminal sessions", slog.String("err", err.Error()))
	}
}

// DrainAgentSessions closes every connected agent's WebSocket and waits for each session's
// teardown — the offline status write, the compose-capability clear, log-stream and terminal-sink
// cleanup — to finish, or for ctx to expire.
//
// It belongs after the HTTP server has stopped accepting: those handlers are hijacked connections,
// which http.Server.Shutdown and httptest.Server.Close both decline to wait for, so without this
// their DB writes race whatever closes the database. Each session's teardown also finishes the
// actions still waiting on it as disconnected, which is what lets WaitOperations end promptly.
// cmd/controller's shutdownServer runs it after CloseAdmission and before WaitOperations.
func (srv *Server) DrainAgentSessions(ctx context.Context) error {
	err := srv.hub.DrainSessions(ctx)
	if err != nil {
		return fmt.Errorf("drain agent sessions: %w", err)
	}

	return nil
}

// CloseAdmission stops admitting new operations: from here on a mutating request answers 503
// shutting_down and starts nothing. It returns at once.
func (srv *Server) CloseAdmission() {
	srv.ops.CloseAdmission()
}

// WaitOperations waits for every detached operation to settle, or for ctx to end. On a deadline
// the error names the operations still open; their intents stay for the startup intent sweep.
func (srv *Server) WaitOperations(ctx context.Context) error {
	err := srv.ops.Wait(ctx)
	if err != nil {
		return fmt.Errorf("wait for operations: %w", err)
	}

	return nil
}

// StartNotifications subscribes the notification engine to the event bus (notifications.md,
// roadmap §16.4c).
func (srv *Server) StartNotifications(ctx context.Context) {
	srv.notifier.Start(ctx)
}

// StopNotifications unsubscribes the notification engine from the event bus. ctx bounds how long
// it waits for pending flap-timer callbacks and queued dispatch records to finish (Notifier.Stop),
// so a caller on a shutdown deadline is never held hostage by a wedged notification channel or a
// stalled DB write.
func (srv *Server) StopNotifications(ctx context.Context) {
	srv.notifier.Stop(ctx)
}

// Shutdown gracefully drains in-flight requests.
func (srv *Server) Shutdown(ctx context.Context) error {
	err := srv.httpSrv.Shutdown(ctx)
	if err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}

	return nil
}

// withOperationTracker puts the server's operation tracker on every request, so an operation a
// handler or the dispatcher detaches from it is admitted, and waited for, by shutdown.
func (srv *Server) withOperationTracker(next http.Handler) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		next.ServeHTTP(resp, req.WithContext(opctx.WithTracker(req.Context(), srv.ops)))
	})
}
