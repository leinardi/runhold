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
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/notify"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/scheduler"
	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/wsticket"
)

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
		// Only the bus: a sink-backed inner auditor has already fanned this event out from its own
		// Record, and announcing it again here would deliver it to every sink twice.
		ba.publishBus(evt)
	}

	return err //nolint:wrapcheck // pass-through; the inner auditor already provides error context
}

// PublishAudit announces an already-recorded audit event, satisfying dispatcher.AuditPublisher.
//
// The dispatcher appends its own events inside the settle transaction rather than through Record,
// so that exactly one event exists per operation even when a completing action races the sweep.
// That bypass is also why the sink fan-out is repeated here: Record's own fan-out never ran for
// these events, so without this a container restart, removal, prune or digest refresh would reach
// no webhook or syslog sink at all.
func (ba *busAuditor) PublishAudit(evt *audit.Event) {
	ba.publishBus(evt)

	fanout, ok := ba.inner.(audit.SinkFanout)
	if ok {
		fanout.Fanout(evt)
	}
}

// publishBus publishes the safe projection of evt — never the Event itself, which carries
// PrevState (security.md §5.7).
func (ba *busAuditor) publishBus(evt *audit.Event) {
	ba.bus.Publish(eventbus.Event{
		Type:    eventbus.EventAuditEvent,
		Payload: audit.NewStreamEvent(evt),
	})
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

// maintenanceJobs builds the scheduled maintenance jobs and the location they are scheduled in. An
// invalid maintenance configuration is logged and leaves scheduling disabled rather than failing
// startup.
//
// It works on a copy of cfg, so nothing the jobs hold aliases the caller's configuration.
func maintenanceJobs(cfg *config.MaintenanceConfig) ([]maintenance.JobDefinition, *time.Location) {
	maintenanceCfg := *cfg

	jobs, jobsErr := maintenance.JobsFromConfig(&maintenanceCfg)
	if jobsErr != nil {
		logger.L().Error("invalid maintenance config — maintenance scheduling disabled",
			slog.String("err", jobsErr.Error()))
	}

	loc := time.UTC
	if len(jobs) > 0 {
		loc = jobs[0].Location
	}

	return jobs, loc
}

// newNotifier builds the notification engine over a copy of cfg, so the notifier never aliases the
// caller's configuration.
func newNotifier(
	bus *eventbus.Bus,
	cfg *config.NotificationsConfig,
	queries *db.Queries,
) *notify.Notifier {
	notificationsCfg := *cfg

	notifier := notify.NewNotifier(
		bus,
		&notificationsCfg,
		notify.BuildChannels(&notificationsCfg.Channels),
		notifyDispatchRecorder{queries: queries},
	)
	// The watermark is what stops a release being announced on every scan for as long as it
	// exists — and it moves only once the notification has actually been delivered.
	notifier.SetReleaseWatermarkRecorder(releaseWatermarkRecorder{queries: queries})

	return notifier
}

// New constructs a Server wired with all routes from the controller configuration.
func New(
	cfg *config.Config,
	auditor audit.Auditor,
	queries *db.Queries,
	regClient registry.Client,
) *Server {
	registryHosts := configuredRegistryHosts(cfg.Registries)
	clientIP := clientip.New(cfg.Server.TrustedProxyPrefixes())
	bus := eventbus.New()
	agentHub := hub.New(
		queries,
		bus,
		hub.WithPingConfig(cfg.Agents.PingInterval, cfg.Agents.PingTimeout),
	)
	wrappedAuditor := &busAuditor{inner: auditor, bus: bus}
	agentDispatcher := dispatcher.New(agentHub, wrappedAuditor, queries)
	agentsHdl := agents.New(
		queries,
		cfg.Auth.BootstrapToken,
		newEnrollLimiter(clientIP),
		agentHub,
		wrappedAuditor,
	)
	engine := imagecheck.New(queries, regClient, bus, labels.Defaults{
		Update:       labels.UpdatePolicy(cfg.Image.UpdatePolicy),
		ReleaseCheck: labels.ReleaseCheckPolicy(cfg.Image.ReleaseCheck),
	})
	wireReleaseDetection(engine, regClient, cfg.Image)
	imagesHdl := apiImages.New(queries, engine)
	imagesHdl.SetScanRunDiagnostics(bus, cfg.Maintenance.ImageScan.StaleAfter, registryHosts)
	// Removal dispatch, and every read only a manager can answer, is routed by the object's Docker
	// scope against live session state, never by the inventory row's agent_id — that column names
	// whoever reported the object last. Removals go to the confirmed manager, reads to the leader
	// claimant.
	swarmRouter := dispatcher.NewRouter(agentHub)
	servicesHdl := services.New(queries, agentDispatcher, swarmRouter, engine, bus, wrappedAuditor)
	tasksHdl := tasks.New(queries)
	// One projector shared by the four resource handlers and by both container-workload views: it
	// holds no mutable state, the consumer answer for a network is derived from the same evidence
	// as the one for a volume, and the declared Compose project model behind orphan classification
	// is fenced by the same session-and-freshness rules.
	consumerProjector := consumers.New(
		queries,
		agentHub,
		cfg.Inventory.CompletenessStaleAfter,
		cfg.Resources.ReclaimCandidateAfter,
	)
	// Projection of services, tasks and containers into deployable units (v0.6), plus the one
	// mutation a workload has of its own: the Compose digest refresh, which no other resource
	// endpoint can express because its target is a project's service rather than any single
	// container.
	workloadsHdl := workloads.New(queries, engine, consumerProjector)
	containersHdl := containers.New(queries, agentDispatcher, wrappedAuditor, consumerProjector)
	networksHdl := networks.New(
		queries,
		consumerProjector,
		agentDispatcher,
		swarmRouter,
		wrappedAuditor,
	)
	volumesHdl := volumes.New(
		queries,
		consumerProjector,
		agentDispatcher,
		swarmRouter,
		wrappedAuditor,
	)
	configsHdl := configs.New(
		queries,
		consumerProjector,
		agentDispatcher,
		swarmRouter,
		wrappedAuditor,
	)
	secretsHdl := secrets.New(
		queries,
		consumerProjector,
		agentDispatcher,
		swarmRouter,
		wrappedAuditor,
	)
	quarantinesHdl := quarantines.New(queries, wrappedAuditor)
	// The problems feed derives a refresh target's current image state exactly as the workload
	// surfaces do, so it reads the same engine defaults rather than a second copy of the policy.
	problemsHdl := apiProblems.New(queries, engine, apiProblems.Thresholds{
		DiskWarnPercent:     cfg.Telemetry.Disk.WarnUsedPercent,
		DiskCriticalPercent: cfg.Telemetry.Disk.CriticalUsedPercent,
		DiskStaleAfter:      cfg.Telemetry.Disk.StaleAfter,
		RestartWindow:       cfg.Telemetry.Container.RestartRecentWindow,
	})
	logsHdl := apiLogs.New(queries, agentHub, swarmRouter)
	streamHdl := stream.New(bus)
	wsTickets := wsticket.New()
	terminalMgr := terminal.New(queries, agentHub, wrappedAuditor, bus, cfg.Terminal)
	terminalHdl := apiTerminal.New(terminalMgr, cfg.Terminal)
	auditHdl := apiAudit.New(queries)
	controllerStatusHdl, sinkStatus := newControllerStatus(queries, auditor)

	jobs, loc := maintenanceJobs(&cfg.Maintenance)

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
	nodesHdl := nodes.New(queries, agentDispatcher, runner, cfg.Telemetry.Disk.StaleAfter)

	schedErr := sched.Register(jobs)
	if schedErr != nil {
		logger.L().Error("register maintenance jobs", slog.String("err", schedErr.Error()))
	}

	notifier := newNotifier(bus, &cfg.Notifications, queries)

	srv := &Server{
		ops:                opctx.NewTracker(),
		auditor:            wrappedAuditor,
		authCfg:            cfg.Auth,
		clientIP:           clientIP,
		wsTickets:          wsTickets,
		metricsCfg:         cfg.Metrics,
		imagePolicyDefault: cfg.Image.UpdatePolicy,
		registryHosts:      registryHosts,
		queries:            queries,
		terminalMgr:        terminalMgr,
		sinkStatus:         sinkStatus,
		engine:             engine,
		hub:                agentHub,
		dispatcher:         agentDispatcher,
		runner:             runner,
		bus:                bus,
		scheduler:          sched,
		notifier:           notifier,
		handlers: handlers{
			agents:           agentsHdl,
			nodes:            nodesHdl,
			services:         servicesHdl,
			tasks:            tasksHdl,
			containers:       containersHdl,
			workloads:        workloadsHdl,
			networks:         networksHdl,
			volumes:          volumesHdl,
			configs:          configsHdl,
			secrets:          secretsHdl,
			quarantines:      quarantinesHdl,
			problems:         problemsHdl,
			logs:             logsHdl,
			stream:           streamHdl,
			streamTickets:    stream.NewTicketHandler(wsTickets),
			terminal:         terminalHdl,
			audit:            auditHdl,
			controllerStatus: controllerStatusHdl,
			images:           imagesHdl,
			jobs:             jobsHdl,
		},
	}
	srv.httpSrv = &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           srv.buildRouter(),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}

	return srv
}

// configuredRegistryHosts is the registries[].host list, in configuration order, that the server
// advertises and checks tracked images against.
func configuredRegistryHosts(registries []config.RegistryConfig) []string {
	registryHosts := make([]string, len(registries))
	for i, reg := range registries {
		registryHosts[i] = reg.Host
	}

	return registryHosts
}
