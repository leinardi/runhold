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
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"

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
	"github.com/leinardi/runhold/internal/auth/apitoken"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/auth/localadmin"
	"github.com/leinardi/runhold/internal/auth/rbac"
	"github.com/leinardi/runhold/internal/auth/reverseproxy"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dispatchroute"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/notify"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/scheduler"
	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/transport/hub"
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

// Server wraps an http.Server with chi routing.
type Server struct {
	httpSrv             *http.Server
	auditor             audit.Auditor
	authCfg             config.AuthConfig
	metricsCfg          config.MetricsConfig
	imagePolicyDefault  string
	registryHosts       []string
	queries             *db.Queries
	agentsHdl           *agents.Handler
	nodesHdl            *nodes.Handler
	servicesHdl         *services.Handler
	tasksHdl            *tasks.Handler
	containersHdl       *containers.Handler
	workloadsHdl        *workloads.Handler
	networksHdl         *networks.Handler
	volumesHdl          *volumes.Handler
	configsHdl          *configs.Handler
	secretsHdl          *secrets.Handler
	quarantinesHdl      *quarantines.Handler
	problemsHdl         *apiProblems.Handler
	logsHdl             *apiLogs.Handler
	streamHdl           *stream.Handler
	terminalHdl         *apiTerminal.Handler
	terminalMgr         *terminal.Manager
	auditHdl            *apiAudit.Handler
	controllerStatusHdl *controllerstatus.Handler
	imagesHdl           *apiImages.Handler
	jobsHdl             *apiJobs.Handler
	engine              *imagecheck.Engine
	hub                 *hub.Hub
	dispatcher          *dispatcher.Dispatcher
	runner              *maintenance.Runner
	scheduler           *scheduler.Scheduler
	notifier            *notify.Notifier
	sinkStatus          audit.SinkStatusProvider
	bus                 *eventbus.Bus
}

// newControllerStatus builds the controller-status handler and, when the auditor can report sink
// health, hands it the same provider /readyz reads — so an authenticated diagnostic and the
// unauthenticated probe answer with one set of facts rather than two.
//
// startedAt is taken here rather than in main: this is the moment the controller became able to
// serve, which is what an uptime read off a status endpoint should mean.
//
//nolint:ireturn // the sink provider is an interface by design; this returns what the server holds
func newControllerStatus(
	queries *db.Queries,
	auditor audit.Auditor,
) (*controllerstatus.Handler, audit.SinkStatusProvider) {
	provider, _ := auditor.(audit.SinkStatusProvider)
	hdl := controllerstatus.New(queries, queries, provider, time.Now())

	return hdl, provider
}

// busAuditor wraps an Auditor and publishes audit events to the event bus
// so the browser stream receives real-time audit notifications.
type busAuditor struct {
	inner audit.Auditor
	bus   *eventbus.Bus
}

func (ba *busAuditor) Record(ctx context.Context, evt *audit.Event) error {
	err := ba.inner.Record(ctx, evt)
	if err == nil {
		ba.PublishAudit(evt)
	}

	return err //nolint:wrapcheck // pass-through; the inner auditor already provides error context
}

// PublishAudit announces an already-recorded audit event, satisfying dispatcher.AuditPublisher.
//
// The dispatcher appends its own events inside the settle transaction rather than through Record,
// so that exactly one event exists per operation even when a completing action races the sweep;
// this is how those events still reach the browser stream.
func (ba *busAuditor) PublishAudit(evt *audit.Event) {
	ba.bus.Publish(eventbus.Event{Type: eventbus.EventAuditEvent, Payload: *evt})
}

// wireReleaseDetection installs what release detection needs on the image-check engine.
//
// It reads repositories through the same registry client the digest path uses, so a tag listing
// and a digest resolution share one per-host budget rather than competing as strangers. Both are
// installed here rather than taken by the constructor because release detection is optional: an
// engine without a lister still performs every digest check, which is the part a same-reference
// refresh depends on.
func wireReleaseDetection(
	engine *imagecheck.Engine,
	regClient registry.Client,
	imageCfg config.ImageConfig,
) {
	lister, ok := registry.TagListerFrom(regClient)
	if ok {
		engine.SetTagLister(lister)
	} else {
		// Never in production — the default client implements both — but a silent no-op here
		// would disable release detection entirely with nothing anywhere to explain why.
		logger.L().Warn("registry client cannot list tags; release detection is disabled")
	}

	engine.SetReleaseCheckInterval(imageCfg.ReleaseCheckInterval)
}

// wireRunnerInputs installs the collaborators a job run needs beyond the runner's own tables.
//
// Each is optional by construction: a runner without them still runs, which is what keeps every
// caller that needs none of them — every test that builds a runner directly — from having to
// supply values it has no use for.
func wireRunnerInputs(
	runner *maintenance.Runner,
	engine *imagecheck.Engine,
	agentHub *hub.Hub,
	registryHosts []string,
) {
	runner.SetRegistryHosts(registryHosts)

	// What the Compose half of a digest-refresh job needs: the label policy an image state is read
	// with, and which agents are connected right now — a capability report that cannot be tied to
	// a live connection is not evidence about the node.
	runner.SetComposeInputs(engine, agentHub)

	// The release pass is its own seam rather than part of the refresher's checker: a refresh
	// evaluation must never be able to wait on a tag list.
	runner.SetReleaseChecker(engine)
}

// New constructs a Server wired with all routes.
//
//nolint:gocritic // AuthConfig passed by value intentionally; callers use cfg.Auth or inline literals
func New(
	cfg config.ServerConfig,
	authCfg config.AuthConfig,
	imageCfg config.ImageConfig,
	terminalCfg config.TerminalConfig,
	maintenanceCfg config.MaintenanceConfig,
	inventoryCfg config.InventoryConfig,
	resourcesCfg config.ResourcesConfig,
	notificationsCfg config.NotificationsConfig,
	metricsCfg config.MetricsConfig,
	agentsCfg config.AgentsConfig,
	telemetryCfg config.TelemetryConfig,
	registryHosts []string,
	auditor audit.Auditor,
	queries *db.Queries,
	regClient registry.Client,
) *Server {
	bus := eventbus.New()
	agentHub := hub.New(
		queries,
		bus,
		hub.WithPingConfig(agentsCfg.PingInterval, agentsCfg.PingTimeout),
	)
	wrappedAuditor := &busAuditor{inner: auditor, bus: bus}
	agentDispatcher := dispatcher.New(agentHub, wrappedAuditor, queries)
	agentsHdl := agents.New(queries, authCfg.BootstrapToken)
	engine := imagecheck.New(queries, regClient, bus, labels.Defaults{
		Update:       labels.UpdatePolicy(imageCfg.UpdatePolicy),
		ReleaseCheck: labels.ReleaseCheckPolicy(imageCfg.ReleaseCheck),
	})
	wireReleaseDetection(engine, regClient, imageCfg)
	imagesHdl := apiImages.New(queries, engine)
	imagesHdl.SetScanRunDiagnostics(bus, maintenanceCfg.ImageScan.StaleAfter, registryHosts)
	servicesHdl := services.New(queries, agentDispatcher, engine, bus, wrappedAuditor)
	tasksHdl := tasks.New(queries)
	// One projector shared by the four resource handlers and by both container-workload views: it
	// holds no mutable state, the consumer answer for a network is derived from the same evidence
	// as the one for a volume, and the declared Compose project model behind orphan classification
	// is fenced by the same session-and-freshness rules.
	consumerProjector := consumers.New(
		queries,
		agentHub,
		inventoryCfg.CompletenessStaleAfter,
		resourcesCfg.ReclaimCandidateAfter,
	)
	// Projection of services, tasks and containers into deployable units (v0.6), plus the one
	// mutation a workload has of its own: the Compose digest refresh, which no other resource
	// endpoint can express because its target is a project's service rather than any single
	// container.
	workloadsHdl := workloads.New(queries, engine, consumerProjector)
	containersHdl := containers.New(queries, agentDispatcher, wrappedAuditor, consumerProjector)
	// Removal dispatch is routed by the object's Docker scope against live session state, never by
	// the inventory row's agent_id — that column names whoever reported the object last.
	removalRouter := dispatchroute.New(agentHub)
	networksHdl := networks.New(
		queries,
		consumerProjector,
		agentDispatcher,
		removalRouter,
		wrappedAuditor,
	)
	volumesHdl := volumes.New(
		queries,
		consumerProjector,
		agentDispatcher,
		removalRouter,
		wrappedAuditor,
	)
	configsHdl := configs.New(
		queries,
		consumerProjector,
		agentDispatcher,
		removalRouter,
		wrappedAuditor,
	)
	secretsHdl := secrets.New(
		queries,
		consumerProjector,
		agentDispatcher,
		removalRouter,
		wrappedAuditor,
	)
	quarantinesHdl := quarantines.New(queries, wrappedAuditor)
	// The problems feed derives a refresh target's current image state exactly as the workload
	// surfaces do, so it reads the same engine defaults rather than a second copy of the policy.
	problemsHdl := apiProblems.New(queries, engine, apiProblems.Thresholds{
		DiskWarnPercent:     telemetryCfg.Disk.WarnUsedPercent,
		DiskCriticalPercent: telemetryCfg.Disk.CriticalUsedPercent,
		RestartWindow:       telemetryCfg.Container.RestartRecentWindow,
	})
	logsHdl := apiLogs.New(queries, agentHub)
	streamHdl := stream.New(bus)
	terminalMgr := terminal.New(queries, agentHub, wrappedAuditor, bus, terminalCfg)
	terminalHdl := apiTerminal.New(terminalMgr, terminalCfg)
	auditHdl := apiAudit.New(queries)
	controllerStatusHdl, sinkStatus := newControllerStatus(queries, auditor)

	jobs, jobsErr := maintenance.JobsFromConfig(&maintenanceCfg)
	if jobsErr != nil {
		logger.L().Error("invalid maintenance config — maintenance scheduling disabled",
			slog.String("err", jobsErr.Error()))
	}

	loc := time.UTC
	if len(jobs) > 0 {
		loc = jobs[0].Location
	}

	refresher := maintenance.NewRefresher(queries, engine, agentDispatcher, bus)

	// The workload handler dispatches Compose refreshes through the same dispatcher every other
	// mutation uses and records them through the same refresher the scheduler writes with, so a
	// manual Compose refresh and a scheduled one leave the same trail.
	workloadsHdl.WithRefresh(agentDispatcher, refresher, agentHub)
	pruner := maintenance.NewPruner(agentDispatcher)
	locks := maintenance.NewLockManager()
	runner := maintenance.NewRunner(queries, refresher, pruner, wrappedAuditor, bus, locks, jobs)
	wireRunnerInputs(runner, engine, agentHub, registryHosts)
	sched := scheduler.New(loc, runner)
	jobsHdl := apiJobs.New(runner, sched, queries)
	nodesHdl := nodes.New(queries, agentDispatcher, runner)

	schedErr := sched.Register(jobs)
	if schedErr != nil {
		logger.L().Error("register maintenance jobs", slog.String("err", schedErr.Error()))
	}

	notifier := notify.NewNotifier(
		bus,
		&notificationsCfg,
		notify.BuildChannels(&notificationsCfg.Channels),
		notifyDispatchRecorder{queries: queries},
	)
	// The watermark is what stops a release being announced on every scan for as long as it
	// exists — and it moves only once the notification has actually been delivered.
	notifier.SetReleaseWatermarkRecorder(releaseWatermarkRecorder{queries: queries})

	srv := &Server{
		auditor:             wrappedAuditor,
		authCfg:             authCfg,
		metricsCfg:          metricsCfg,
		imagePolicyDefault:  imageCfg.UpdatePolicy,
		registryHosts:       registryHosts,
		queries:             queries,
		agentsHdl:           agentsHdl,
		nodesHdl:            nodesHdl,
		servicesHdl:         servicesHdl,
		tasksHdl:            tasksHdl,
		containersHdl:       containersHdl,
		workloadsHdl:        workloadsHdl,
		networksHdl:         networksHdl,
		volumesHdl:          volumesHdl,
		configsHdl:          configsHdl,
		secretsHdl:          secretsHdl,
		quarantinesHdl:      quarantinesHdl,
		problemsHdl:         problemsHdl,
		logsHdl:             logsHdl,
		streamHdl:           streamHdl,
		terminalHdl:         terminalHdl,
		terminalMgr:         terminalMgr,
		auditHdl:            auditHdl,
		controllerStatusHdl: controllerStatusHdl,
		sinkStatus:          sinkStatus,
		imagesHdl:           imagesHdl,
		jobsHdl:             jobsHdl,
		engine:              engine,
		hub:                 agentHub,
		dispatcher:          agentDispatcher,
		runner:              runner,
		bus:                 bus,
		scheduler:           sched,
		notifier:            notifier,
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

// StartEventRetention starts the background sweep that prunes persisted Docker daemon events
// older than the configured retention window (roadmap §16.5). The docker_events table is
// append-only and fed by every daemon event on every node, so it must be bounded. The first
// sweep runs immediately: a controller restarted after a long downtime should not carry the
// whole backlog until the first tick.
func (srv *Server) StartEventRetention(ctx context.Context, cfg config.EventsConfig) {
	startSweep(ctx, cfg.PruneInterval, func(sweepCtx context.Context) {
		srv.pruneDockerEvents(sweepCtx, cfg.Retention)
	})
}

// StartTaskRetention starts the background sweep that prunes terminal (complete/failed/
// shutdown/rejected/orphaned/remove) Swarm task rows older than the configured retention window
// (data-model.md "tasks": default 7 days). The first sweep runs immediately for the same reason
// StartEventRetention's does.
func (srv *Server) StartTaskRetention(ctx context.Context, cfg config.TasksConfig) {
	startSweep(ctx, cfg.PruneInterval, func(sweepCtx context.Context) {
		srv.pruneTasks(sweepCtx, cfg.Retention)
	})
}

// StartServiceUpdateHistoryRetention starts the background sweep that prunes persisted Swarm
// rollout-state transitions (service_update_transitions) older than the configured retention
// window. The first sweep runs immediately for the same reason StartEventRetention's does.
func (srv *Server) StartServiceUpdateHistoryRetention(
	ctx context.Context,
	cfg config.ServiceUpdateHistoryConfig,
) {
	startSweep(ctx, cfg.PruneInterval, func(sweepCtx context.Context) {
		srv.pruneServiceUpdateTransitions(sweepCtx, cfg.Retention)
	})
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

	srv.scheduler.Start(ctx)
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
// The order is not cosmetic: ending a session means asking its agent to detach, and the agent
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
// their DB writes race whatever closes the database. Deliberately not wired into Shutdown here —
// where it lands in cmd/controller's sequence is a separate decision. TODO: sequence it there.
func (srv *Server) DrainAgentSessions(ctx context.Context) error {
	err := srv.hub.DrainSessions(ctx)
	if err != nil {
		return fmt.Errorf("drain agent sessions: %w", err)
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

// StartNotificationRetention starts the background sweep that prunes persisted notification
// dispatch records older than the configured retention window (roadmap §16.5). Like the Docker
// event history, notification_dispatches is append-only, so it must be bounded. The first sweep
// runs immediately for the same reason StartEventRetention's does.
func (srv *Server) StartNotificationRetention(
	ctx context.Context,
	cfg *config.NotificationsConfig,
) {
	startSweep(ctx, cfg.HistoryPruneInterval, func(sweepCtx context.Context) {
		srv.pruneNotificationDispatches(sweepCtx, cfg.HistoryRetention)
	})
}

// startSweep runs sweep in the background: once immediately, then every interval until ctx is done.
// The first sweep does not wait for the first tick, so a controller restarted after a long downtime
// does not carry the whole backlog until then.
func startSweep(ctx context.Context, interval time.Duration, sweep func(ctx context.Context)) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			sweep(ctx)

			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (srv *Server) pruneNotificationDispatches(ctx context.Context, retention time.Duration) {
	err := srv.queries.DeleteStaleNotificationDispatches(ctx, time.Now().UTC().Add(-retention))
	if err != nil {
		logger.L().Warn("prune notification dispatches", slog.String("err", err.Error()))
	}
}

func (srv *Server) pruneDockerEvents(ctx context.Context, retention time.Duration) {
	err := srv.queries.DeleteStaleDockerEvents(ctx, time.Now().UTC().Add(-retention))
	if err != nil {
		logger.L().Warn("prune docker events", slog.String("err", err.Error()))
	}
}

func (srv *Server) pruneTasks(ctx context.Context, retention time.Duration) {
	before := time.Now().UTC().Add(-retention).Format(time.RFC3339)

	err := srv.queries.DeleteStaleTasks(ctx, before)
	if err != nil {
		logger.L().Warn("prune tasks", slog.String("err", err.Error()))
	}
}

func (srv *Server) pruneServiceUpdateTransitions(ctx context.Context, retention time.Duration) {
	err := srv.queries.DeleteStaleServiceUpdateTransitions(ctx, time.Now().UTC().Add(-retention))
	if err != nil {
		logger.L().Warn("prune service update transitions", slog.String("err", err.Error()))
	}
}

func (srv *Server) buildRouter() *chi.Mux {
	authMW := srv.buildAuthMiddleware()

	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(middleware.Recoverer)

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
		// Public endpoints — no auth.
		apiRouter.Post("/agents/enroll", srv.agentsHdl.Enroll)
		apiRouter.Get("/agents/connect", srv.hub.ConnectHandler)

		// Protected endpoints — require authentication.
		apiRouter.Group(func(protectedRouter chi.Router) {
			protectedRouter.Use(authMW)

			protectedRouter.Get("/me", srv.handleMe)
			protectedRouter.Get("/server/info", srv.handleServerInfo)
			// Any viewer may ask: the answer is the controller's own health, and a client that
			// cannot read it has no way to tell "degraded" from "gone".
			protectedRouter.Get("/controller/status", srv.controllerStatusHdl.Status)

			// _debug/audit lets any authenticated viewer write an arbitrary successful audit
			// event — it exists only so e2e tests can generate audit rows without driving a
			// real mutating action end-to-end. It is deliberately absent from api/openapi.yaml
			// and must never be reachable in a real deployment, so it is gated behind an
			// undocumented env var that nothing in config.go or the docs ever sets.
			if debugEndpointsEnabled() {
				protectedRouter.Post("/_debug/audit", srv.handleDebugAudit)
			}

			protectedRouter.Get("/agents", srv.agentsHdl.List)
			protectedRouter.Get("/nodes", srv.nodesHdl.List)
			protectedRouter.Get("/nodes/{id}", srv.nodesHdl.Get)
			protectedRouter.Get("/services", srv.servicesHdl.List)
			protectedRouter.Get("/services/{id}", srv.servicesHdl.Get)
			protectedRouter.Get("/tasks", srv.tasksHdl.List)
			protectedRouter.Get("/tasks/{id}", srv.tasksHdl.Get)
			protectedRouter.Get("/containers", srv.containersHdl.List)
			protectedRouter.Get("/containers/{id}", srv.containersHdl.Get)
			protectedRouter.Get("/workloads", srv.workloadsHdl.List)
			protectedRouter.Get("/workloads/{id}", srv.workloadsHdl.Get)
			protectedRouter.Get("/networks", srv.networksHdl.List)
			protectedRouter.Get("/networks/{id}", srv.networksHdl.Get)
			protectedRouter.Get("/volumes", srv.volumesHdl.List)
			protectedRouter.Get("/volumes/{name}", srv.volumesHdl.Get)
			protectedRouter.Get("/configs", srv.configsHdl.List)
			protectedRouter.Get("/configs/{id}", srv.configsHdl.Get)
			protectedRouter.Get("/secrets", srv.secretsHdl.List)
			protectedRouter.Get("/secrets/{id}", srv.secretsHdl.Get)

			protectedRouter.Get("/containers/{id}/inspect", srv.containersHdl.Inspect)
			protectedRouter.Get("/services/{id}/inspect", srv.servicesHdl.Inspect)
			protectedRouter.Get("/nodes/{id}/inspect", srv.nodesHdl.Inspect)
			// Reads, like every inspect above: they return the daemon's own document, take no
			// lease and record no audit event, so they sit with the protected reads rather than
			// with the admin mutations on the same objects.
			protectedRouter.Get("/networks/{id}/inspect", srv.networksHdl.Inspect)
			protectedRouter.Get("/volumes/{name}/inspect", srv.volumesHdl.Inspect)
			protectedRouter.Get("/configs/{id}/inspect", srv.configsHdl.Inspect)
			protectedRouter.Get("/secrets/{id}/inspect", srv.secretsHdl.Inspect)

			// On-demand CPU/Mem (v0.5) — read-only sampling, viewer role sufficient.
			protectedRouter.Get("/containers/{id}/stats", srv.containersHdl.Stats)
			protectedRouter.Get("/services/{id}/stats", srv.servicesHdl.Stats)

			// Log stream and browser event stream — viewer role sufficient.
			protectedRouter.Post("/containers/{id}/logs", srv.logsHdl.StartContainerLogs)
			protectedRouter.Post("/services/{id}/logs", srv.logsHdl.StartServiceLogs)
			protectedRouter.Delete("/streams/{streamId}", srv.logsHdl.StopStream)
			protectedRouter.Get("/stream/events", srv.streamHdl.EventsHandler)

			// Audit log — viewer role sufficient.
			protectedRouter.Get("/audit", srv.auditHdl.List)
			protectedRouter.Get("/audit/{operationId}", srv.auditHdl.Get)

			// Image aggregate endpoints (v0.2).
			protectedRouter.Get("/images", srv.imagesHdl.List)
			protectedRouter.Get("/images/*", srv.imagesHdl.GetOrHistory)
			// Explicit single-segment route for OpenAPI parity; multi-segment refs use /images/*.
			protectedRouter.Get(
				"/images/{imageRef}/refresh-history",
				srv.imagesHdl.RefreshHistoryByParam,
			)
			protectedRouter.Get("/services/{id}/refresh-history", srv.servicesHdl.RefreshHistory)
			protectedRouter.Get("/services/{id}/timeline", srv.servicesHdl.Timeline)
			protectedRouter.Get(
				"/images/refresh-history/failed",
				srv.imagesHdl.RefreshHistoryFailed,
			)

			// Action quarantines (v0.6 Phase 3) — reading which targets are blocked is a
			// diagnostic, so viewer role suffices; clearing one is admin-only, below.
			protectedRouter.Get("/quarantines", srv.quarantinesHdl.List)

			// Current problems (v0.7) — a read-only projection over inventory, so viewer role
			// suffices: it says what is wrong, never what to do about it.
			protectedRouter.Get("/problems", srv.problemsHdl.List)

			// Maintenance jobs and run reports (v0.4a) — viewer role sufficient for reads.
			protectedRouter.Get("/jobs", srv.jobsHdl.List)
			protectedRouter.Get("/maintenance/runs", srv.jobsHdl.ListRuns)
			protectedRouter.Get("/maintenance/runs/{runId}", srv.jobsHdl.GetRun)

			// Mutating endpoints — admin role required.
			protectedRouter.Group(func(adminRouter chi.Router) {
				adminRouter.Use(rbac.RequireRole(identity.RoleAdmin))

				adminRouter.Post("/services/{id}/restart", srv.servicesHdl.Restart)
				adminRouter.Post("/services/{id}/refresh-digest", srv.servicesHdl.RefreshDigest)
				adminRouter.Post(
					"/workloads/{id}/refresh-digest",
					srv.workloadsHdl.RefreshDigest,
				)
				adminRouter.Delete("/services/{id}", srv.servicesHdl.Remove)
				adminRouter.Post(
					"/quarantines/{targetType}/{targetId}/acknowledge",
					srv.quarantinesHdl.Acknowledge,
				)

				adminRouter.Post("/containers/{id}/restart", srv.containersHdl.Restart)
				adminRouter.Post("/containers/{id}/stop", srv.containersHdl.Stop)
				adminRouter.Delete("/containers/{id}", srv.containersHdl.Remove)

				// Resource removal (v0.6). Routed by Docker scope at dispatch time, and
				// re-validated server-side against a fresh consumer projection: the client's
				// safeToRemove is advisory, and `unknown` never permits removal.
				adminRouter.Delete("/networks/{id}", srv.networksHdl.Remove)
				adminRouter.Delete("/volumes/{name}", srv.volumesHdl.Remove)
				adminRouter.Delete("/configs/{id}", srv.configsHdl.Remove)
				adminRouter.Delete("/secrets/{id}", srv.secretsHdl.Remove)

				// Image check endpoints (v0.2).
				adminRouter.Post("/images/check", srv.imagesHdl.CheckAll)
				adminRouter.Post("/services/{id}/check", srv.imagesHdl.CheckService)

				// Maintenance job trigger (v0.4a).
				adminRouter.Post("/jobs/{jobName}/run", srv.jobsHdl.Run)

				// Node-scoped prune plan preview (v0.4b) and its execution (v0.7). Both are admin
				// only: the preview dispatches a dry-run prune to the node, and the run reclaims
				// space on it.
				adminRouter.Post("/nodes/{id}/prune/plan", srv.nodesHdl.PrunePlan)
				adminRouter.Post("/nodes/{id}/prune", srv.nodesHdl.Prune)

				// Terminal sessions (v0.3) — admin role required (roadmap §16.3).
				adminRouter.Get("/stream/terminal", srv.terminalHdl.StreamHandler)
				// Live-session visibility and the end action (roadmap §16.8). Ownership limits
				// who may attach; any admin may see a session and end it.
				adminRouter.Get("/terminal/sessions", srv.terminalHdl.ListSessions)
				adminRouter.Delete(
					"/terminal/sessions/{sessionId}",
					srv.terminalHdl.EndSession,
				)
			})
		})
	})

	// SPA fallback — must be registered after all /api/* routes.
	router.Handle("/*", spaHandler())

	return router
}

// buildAuthMiddleware returns the auth middleware for the configured mode.
// When mode is "" (development), a passthrough middleware is returned that
// injects an admin identity so all routes remain accessible.
func (srv *Server) buildAuthMiddleware() func(http.Handler) http.Handler {
	switch srv.authCfg.Mode {
	case config.AuthModeReverseProxy:
		return reverseproxy.Middleware(reverseproxy.Config{
			TrustedHeaderUser: srv.authCfg.ReverseProxy.TrustedHeaderUser,
			RoleMap:           srv.authCfg.ReverseProxy.RoleMap,
		})

	case config.AuthModeLocalAdmin:
		return localadmin.Middleware(localadmin.Config{
			PasswordFile: srv.authCfg.LocalAdmin.PasswordFile,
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

		return apitoken.Middleware(tokens)

	default:
		// No auth mode configured — inject admin identity to allow all access.
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
				ident := identity.Identity{Actor: "anon", Role: identity.RoleAdmin, Source: "none"}
				next.ServeHTTP(resp, req.WithContext(identity.NewContext(req.Context(), ident)))
			})
		}
	}
}

func (*Server) handleHealthz(resp http.ResponseWriter, _ *http.Request) {
	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.WriteHeader(http.StatusOK)
	_, _ = resp.Write([]byte(`{"status":"ok"}`))
}

func (srv *Server) handleReadyz(resp http.ResponseWriter, _ *http.Request) {
	type auditSinkJSON struct {
		Type        string     `json:"type"`
		Target      string     `json:"target"`
		Healthy     bool       `json:"healthy"`
		LastError   string     `json:"lastError,omitempty"`
		LastAttempt *time.Time `json:"lastAttempt,omitempty"`
		Dropped     int64      `json:"dropped,omitempty"`
	}

	type readyJSON struct {
		Status     string          `json:"status"`
		AuditSinks []auditSinkJSON `json:"auditSinks,omitempty"`
	}

	out := readyJSON{Status: "ready"}

	if srv.sinkStatus != nil {
		for _, status := range srv.sinkStatus.SinkStatus() {
			sink := auditSinkJSON{
				Type:      status.Type,
				Target:    status.Target,
				Healthy:   status.Healthy,
				LastError: status.LastError,
				Dropped:   status.Dropped,
			}
			if !status.LastAttempt.IsZero() {
				attempt := status.LastAttempt
				sink.LastAttempt = &attempt
			}

			out.AuditSinks = append(out.AuditSinks, sink)
		}
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(out)
	if encErr != nil {
		logger.L().Error("encode readyz response", slog.String("err", encErr.Error()))
	}
}

func (*Server) handleMe(resp http.ResponseWriter, req *http.Request) {
	ident, _ := identity.FromContext(req.Context())

	type meJSON struct {
		Subject     string `json:"subject"`
		DisplayName string `json:"displayName"`
		Role        string `json:"role"`
		Source      string `json:"source"`
	}

	out := meJSON{
		Subject:     ident.Actor,
		DisplayName: ident.Actor,
		Role:        string(ident.Role),
		Source:      ident.Source,
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(out)
	if encErr != nil {
		http.Error(resp, "encode error", http.StatusInternalServerError)

		return
	}
}

func (srv *Server) handleServerInfo(resp http.ResponseWriter, _ *http.Request) {
	type tokenInfoJSON struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}

	type serverInfoJSON struct {
		AuthMode           string            `json:"authMode"`
		RoleMap            map[string]string `json:"roleMap,omitempty"`
		APITokens          []tokenInfoJSON   `json:"apiTokens,omitempty"`
		ImagePolicyDefault string            `json:"imagePolicyDefault"`
		RegistryHosts      []string          `json:"registryHosts"`
	}

	out := serverInfoJSON{
		AuthMode:           srv.authCfg.Mode,
		ImagePolicyDefault: srv.imagePolicyDefault,
		RegistryHosts:      srv.registryHosts,
	}

	if srv.authCfg.Mode == config.AuthModeReverseProxy &&
		len(srv.authCfg.ReverseProxy.RoleMap) > 0 {
		out.RoleMap = srv.authCfg.ReverseProxy.RoleMap
	}

	if srv.authCfg.Mode == config.AuthModeAPITokens {
		tokens := make([]tokenInfoJSON, 0, len(srv.authCfg.APITokens))
		for _, t := range srv.authCfg.APITokens {
			tokens = append(tokens, tokenInfoJSON{Name: t.Name, Role: t.Role})
		}

		out.APITokens = tokens
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(out)
	if encErr != nil {
		http.Error(resp, "encode error", http.StatusInternalServerError)

		return
	}
}

// debugEndpointsEnvVar gates the test-only /_debug/audit route. Intentionally not part of
// config.go / RUNHOLD_ env parsing: it must stay off unless a test harness sets it directly.
const debugEndpointsEnvVar = "RUNHOLD_DEBUG_ENDPOINTS"

func debugEndpointsEnabled() bool {
	return os.Getenv(debugEndpointsEnvVar) == "true"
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
