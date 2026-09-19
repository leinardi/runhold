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

package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/metrics"
)

// resourceTypeAgent and resourceTypeNode are the notification resource types for agent-derived
// events. A node's health is reported through its one agent, so both currently key off agentID —
// there is no separate node lookup here (the Notifier is deliberately DB-free; see Notifier's
// doc comment).
const (
	resourceTypeAgent   = "agent"
	resourceTypeNode    = "node"
	resourceTypeService = "service"
	resourceTypeImage   = "image"
)

// swarmNodeStateReady is Docker's NodeState value for a healthy node (github.com/docker/docker
// api/types/swarm.NodeStateReady); any other value ("down", "disconnected", "unknown") is
// node.unhealthy.
const swarmNodeStateReady = "ready"

// swarmUpdateStatePaused and swarmUpdateStateRollbackPrefix are Docker's own swarm.UpdateStatus.State
// values (github.com/docker/docker api/types/swarm): "paused" is how Swarm reports an update that
// stopped due to failure or breach of its update config; "rollback_*" covers the three rollback
// phases (rollback_started/paused/completed). Mirrors internal/api/services/handler.go's
// rollbackStatePrefix.
const (
	swarmUpdateStatePaused           = "paused"
	swarmUpdateStateRollbackPrefix   = "rollback_"
	swarmUpdateStateRollbackComplete = "rollback_completed"
)

// defaultDedupWindow and defaultFlapSuppressionWindow apply when NotificationsConfig leaves the
// corresponding duration at zero (notifications.md "Throttling and Deduplication" defaults).
const (
	defaultDedupWindow           = 15 * time.Minute
	defaultFlapSuppressionWindow = 5 * time.Minute
)

// recordQueueSize bounds the dispatch-record queue between the consume loop and the recorder
// worker: a burst larger than this drops the oldest-pending records' successors rather than ever
// blocking the consume loop (roadmap §16.5 "non-blocking"). recordWriteTimeout bounds each
// individual persistence attempt, so a wedged DB cannot stall the recorder worker (or, at
// shutdown, Stop's drain) indefinitely.
const (
	recordQueueSize    = 128
	recordWriteTimeout = 5 * time.Second
)

// ReleaseWatermarkRecorder remembers that a release notification was delivered, so the same
// release is not announced again on every scan.
//
// It is an interface for the reason DispatchRecorder is: notify owns what a delivery means, the
// controller owns where that is written.
type ReleaseWatermarkRecorder interface {
	// MarkReleaseNotified records version as delivered for one image reference and kind
	// ("major" or "minor_patch").
	MarkReleaseNotified(ctx context.Context, imageRef, kind, version string) error
}

// uiToastEvents are the events whose `ui-only` route produces a browser toast.
//
// For everything else `ui-only` stays the documented no-op it has always been: the browser already
// reflects the underlying job and audit events, so a second copy would be noise. A newer release is
// the exception — nothing else on the stream says one exists.
var uiToastEvents = map[EventName]bool{
	EventReleaseMajorAvailable:      true,
	EventReleaseMinorPatchAvailable: true,
}

// uiPublishTimeout is the per-subscriber budget for a toast publish, so one slow browser
// connection cannot hold up the notifier or the scan run behind it.
const uiPublishTimeout = 2 * time.Second

// uiPublishBatchDeadline is the whole-batch ceiling on toast publishing for one release.detected
// payload, matching the deadline the emitter puts on publishing that payload in the first place.
//
// uiPublishTimeout alone bounds a single publish, not a batch of them: a payload carries up to 100
// releases, so a wedged subscriber would otherwise cost that budget once per release while the
// notifier's consume loop is blocked. Releases past the ceiling fail to deliver, keep their
// watermark, and are offered again on the next pass.
const uiPublishBatchDeadline = 10 * time.Second

// uiPublishBudget is the toast-publishing time left in a batch.
//
// It is a budget rather than a deadline on purpose. A wall-clock context created before the loop
// would also run while external channels are being sent to — those happen in the same sequential
// loop — so a route naming `ui-only` alongside a merely unhurried webhook would exhaust the toast
// budget on time no publish ever spent, and every later release in the batch would be recorded as
// a failed toast delivery. The watermark would then never advance for those releases and each scan
// would re-deliver them to the external channel forever, which is the one outcome the watermark
// exists to prevent. Charging only measured publish time keeps the protection (a wedged subscriber
// still costs the batch at most uiPublishBatchDeadline) without the coupling.
type uiPublishBudget struct {
	remaining time.Duration
}

// newBatchUIPublishBudget is the budget for one release.detected payload.
func newBatchUIPublishBudget() *uiPublishBudget {
	return &uiPublishBudget{remaining: uiPublishBatchDeadline}
}

// newSingleUIPublishBudget is the budget for a notification that is not part of a batch: one
// publish, the full per-subscriber timeout, nothing to share it with.
func newSingleUIPublishBudget() *uiPublishBudget {
	return &uiPublishBudget{remaining: uiPublishTimeout}
}

// next is the per-subscriber timeout for the next publish: never more than uiPublishTimeout, never
// more than the batch has left. Zero once the batch is spent, which fails the publish rather than
// extending the stall.
func (budget *uiPublishBudget) next() time.Duration {
	return min(budget.remaining, uiPublishTimeout)
}

// spend charges a publish's measured duration against the batch.
func (budget *uiPublishBudget) spend(elapsed time.Duration) {
	budget.remaining = max(0, budget.remaining-elapsed)
}

// errUIPublishDropped reports a toast the bus would not accept: the subscriber's buffer stayed
// full for the whole budget, so nothing was shown.
var errUIPublishDropped = errors.New("ui-only notification was not accepted by the event bus")

// uiPublishError turns a publish outcome into the error a dispatch record carries.
func uiPublishError(delivered bool) error {
	if delivered {
		return nil
	}

	return errUIPublishDropped
}

// Notifier subscribes to the event bus and delivers batched, deduplicated notifications to
// configured channels (notifications.md). It holds no DB state — dedup and flap-suppression
// windows are in-memory only, matching the single-controller architecture (notifications.md
// "Throttling and Deduplication": "Single-controller architecture → no DB state needed").
type Notifier struct {
	bus      *eventbus.Bus
	routes   []config.NotificationRouteConfig
	channels map[string]Channel
	recorder DispatchRecorder
	// watermarks records that a release notification was actually delivered. Optional: a notifier
	// without one still delivers, it just cannot remember having done so, which makes every pass
	// re-deliver rather than silently forget.
	watermarks ReleaseWatermarkRecorder

	dedup      *dedupTracker
	flap       *flapTracker
	flapWindow time.Duration

	sub    *eventbus.Subscription
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// teardownOnce/teardownDone make Stop safe to call more than once, concurrently, and with a
	// caller-supplied deadline that must not gate the teardown itself — see Stop's doc comment.
	teardownOnce sync.Once
	teardownDone chan struct{}

	// recordCh decouples persisting a dispatch record from the consume loop that delivers
	// notifications: writing to notification_dispatches must never add latency to (or be able to
	// block) event handling. nil when recorder is nil.
	recordCh chan *DispatchRecord
	recordWG sync.WaitGroup
}

// NewNotifier builds a Notifier. channels is keyed by channel identifier ("email", "webhook",
// "gotify", "apprise") and matched against `notifications.routes[].send_to`; an identifier with no
// entry in channels (channel disabled, or unknown name) is logged and skipped at delivery time
// rather than rejected at construction, so routes can reference a channel added later without a
// restart-order dependency.
func NewNotifier(
	bus *eventbus.Bus,
	cfg *config.NotificationsConfig,
	channels map[string]Channel,
	recorder DispatchRecorder,
) *Notifier {
	dedupWindow := cfg.DedupWindow
	if dedupWindow <= 0 {
		dedupWindow = defaultDedupWindow
	}

	flapWindow := cfg.FlapSuppressionWindow
	if flapWindow <= 0 {
		flapWindow = defaultFlapSuppressionWindow
	}

	notifier := &Notifier{
		bus:          bus,
		routes:       cfg.Routes,
		channels:     channels,
		recorder:     recorder,
		dedup:        newDedupTracker(dedupWindow),
		flap:         newFlapTracker(flapWindow),
		flapWindow:   flapWindow,
		teardownDone: make(chan struct{}),
	}

	if recorder != nil {
		notifier.recordCh = make(chan *DispatchRecord, recordQueueSize)
	}

	return notifier
}

// SetReleaseWatermarkRecorder installs the seam that remembers a delivered release notification.
//
// It is a setter rather than a constructor argument for the same reason the runner's collaborators
// are: every caller that does not route release notifications has no use for it, and a constructor
// demanding one would make them supply a value they never read. Call it during wiring, before
// Start.
func (notifier *Notifier) SetReleaseWatermarkRecorder(recorder ReleaseWatermarkRecorder) {
	notifier.watermarks = recorder
}

// Start subscribes to the bus and begins processing events in a background goroutine. The
// returned lifetime is Notifier's own (derived from ctx but cancelable independently via Stop),
// so Stop reliably terminates the consume loop regardless of whether or when the caller's ctx is
// ever canceled — it is also reused for offline-flap callbacks that fire minutes after the
// triggering event. Call Stop to unsubscribe and wait for the consume loop to exit.
func (notifier *Notifier) Start(ctx context.Context) {
	runCtx, cancel := context.WithCancel(ctx)
	notifier.cancel = cancel

	notifier.sub = notifier.bus.Subscribe()

	notifier.wg.Add(1)

	go notifier.consume(runCtx)

	if notifier.recordCh != nil {
		notifier.recordWG.Add(1)

		// persistDispatch deliberately does not use runCtx: runCtx is canceled by Stop before
		// the record queue is drained, and an already-canceled context would fail every write
		// attempted during shutdown (see Stop and persistDispatch).
		go notifier.runRecorder() //nolint:contextcheck // see comment above
	}
}

// Stop unsubscribes from the bus, cancels the consume loop's context, and waits for it to exit,
// then winds down the flap-timer and dispatch-record-recording background work — both bounded by
// ctx, so a caller on a shutdown deadline (e.g. cmd/controller's shutdownGracePeriod) is never
// blocked indefinitely by a wedged notification channel or a stalled DB write.
// Stop unsubscribes from the bus, cancels the consume loop's context, and waits for it to exit,
// then winds down the flap-timer and dispatch-record-recording background work — all bounded by
// ctx, so a caller on a shutdown deadline (e.g. cmd/controller's shutdownGracePeriod) is never
// blocked indefinitely by a wedged Channel implementation or a stalled DB write. Safe to call more
// than once, or concurrently: only the first call's ctx governs the teardown, and later/concurrent
// calls block until it completes rather than re-running it (a second run would double-close
// recordCh and panic).
// Stop unsubscribes from the bus and tears down the flap-timer and dispatch-record-recording
// background work exactly once, via a goroutine that is independent of any particular caller's
// context. That matters because Channel is a plain interface: Stop cannot force an implementation
// to honor ctx cancellation, so the consume loop it waits on may still be blocked in a Send call
// when a caller's deadline hits. If teardown itself were bounded by that caller's ctx, hitting the
// deadline would either abandon teardown permanently (a later Stop call would find the work
// already "done" and skip it) or force every concurrent caller to share one ctx via sync.Once.Do,
// ignoring their own deadlines. Instead, teardown always runs to completion in the background, and
// each Stop(ctx) call independently waits for it up to its own ctx — calling Stop again after an
// earlier call's deadline expired retries nothing but still observes teardown's eventual
// completion (or its own new deadline).
func (notifier *Notifier) Stop(ctx context.Context) {
	notifier.teardownOnce.Do(func() {
		go notifier.teardown()
	})

	select {
	case <-notifier.teardownDone:
	case <-ctx.Done():
		logger.L().Warn("notifier stop: shutdown deadline hit before teardown finished; " +
			"teardown continues in the background")
	}
}

// teardown runs the actual shutdown sequence exactly once, unbounded by any Stop caller's
// deadline (see Stop's doc comment) — every step here waits for real completion, not a timeout.
// Ordering matters: flap timers must be fully stopped, including any fire callback already in
// flight, before recordCh is closed, since a fire callback delivers a notification and could
// otherwise still be enqueuing onto that channel — closing it first would let that enqueue race
// the close and panic.
func (notifier *Notifier) teardown() {
	defer close(notifier.teardownDone)

	if notifier.sub != nil {
		notifier.sub.Unsubscribe()
	}

	if notifier.cancel != nil {
		notifier.cancel()
	}

	notifier.wg.Wait()

	notifier.flap.stopAll()

	if notifier.recordCh != nil {
		close(notifier.recordCh)
		notifier.recordWG.Wait()
	}
}

// waitBounded runs wait (expected to block until some background work finishes) on its own
// goroutine and reports whether it completed before ctx was done. If the deadline wins, that
// goroutine is left running to finish on its own — safe because everything wait is used for here
// (flapTracker.stopAll, a WaitGroup.Wait) is self-contained background work, not something that
// needs joining for correctness.

func (notifier *Notifier) consume(ctx context.Context) {
	defer notifier.wg.Done()

	for {
		select {
		case <-ctx.Done():
			return
		case evt, ok := <-notifier.sub.C():
			if !ok {
				return
			}

			notifier.handle(ctx, evt)
		}
	}
}

// handle dispatches one bus event to the matching notification path. job.run_skipped
// (lock-conflict skips) has no canonical event in notifications.md and is intentionally not
// surfaced here — see notifications.md "Notification Philosophy": "Do not spam". Every other
// event type is irrelevant to notifications and is silently ignored.
func (notifier *Notifier) handle(ctx context.Context, evt eventbus.Event) {
	switch evt.Type { //nolint:exhaustive // every other event type is irrelevant to notifications
	case eventbus.EventJobRunCompleted:
		report, ok := evt.Payload.(*maintenance.RunReport)
		if ok {
			notifier.handleRunReport(ctx, report)
		}
	case eventbus.EventAgentStatusChanged, eventbus.EventAgentRevoked:
		payload, ok := evt.Payload.(map[string]string)
		if ok {
			notifier.handleAgentEvent(ctx, evt.Type, payload)
		}
	case eventbus.EventNodeStatusChanged:
		payload, ok := evt.Payload.(map[string]string)
		if ok {
			notifier.handleNodeStatus(ctx, payload["nodeId"], payload["status"])
		}
	case eventbus.EventServiceUpdateStatusChanged:
		payload, ok := evt.Payload.(map[string]string)
		if ok {
			notifier.handleServiceUpdateStatus(ctx, payload)
		}
	case eventbus.EventImageCheckStale:
		payload, ok := evt.Payload.([]imagecheck.StaleImage)
		if ok {
			notifier.handleImageCheckStale(ctx, payload)
		}
	case eventbus.EventReleaseDetected:
		payload, ok := evt.Payload.([]imagecheck.ReleaseEvent)
		if ok {
			notifier.handleReleaseDetected(ctx, payload)
		}
	default:
	}
}

func (notifier *Notifier) handleRunReport(ctx context.Context, report *maintenance.RunReport) {
	event, summary, ok := classifyRunReport(report)
	if !ok {
		return
	}

	notifier.dispatch(ctx, &Notification{
		Event:        event,
		Severity:     event.DefaultSeverity(),
		ResourceType: resourceTypeJob,
		ResourceID:   report.JobName,
		Summary:      summary,
		Link:         runLink(report.JobName, report.RunID),
		OccurredAt:   report.Ended,
	})
}

// handleAgentStatus reacts to agent.status_changed (internal/transport/hub publishes
// map[string]string{"agentId": ..., "status": "online"|"offline"|"degraded"}) — the agent WS
// connection and local Docker daemon health, not Swarm's view of the node (see
// handleNodeStatus/EventNodeStatusChanged for that). "offline" starts (or restarts) the
// flap-suppression timer; every other status (including "degraded") cancels a pending one, since
// only a genuine reconnect ("online") or a still-offline timeout should decide agent.offline.
func (notifier *Notifier) handleAgentStatus(ctx context.Context, agentID, status string) {
	if agentID == "" {
		return
	}

	if status == "offline" {
		notifier.flap.offline(agentID, func() {
			notifier.dispatch(ctx, &Notification{
				Event:        EventAgentOffline,
				Severity:     EventAgentOffline.DefaultSeverity(),
				ResourceType: resourceTypeAgent,
				ResourceID:   agentID,
				Summary: fmt.Sprintf(
					"agent %s has been offline for at least %s", agentID, notifier.flapWindow,
				),
				OccurredAt: time.Now(),
			})
		})

		return
	}

	notifier.flap.cancel(agentID)
}

// handleAgentEvent routes the two events that describe an agent leaving: a status change, which
// may be an outage, and a revocation, which never is.
func (notifier *Notifier) handleAgentEvent(
	ctx context.Context,
	eventType eventbus.EventType,
	payload map[string]string,
) {
	if eventType == eventbus.EventAgentRevoked {
		notifier.handleAgentRevoked(payload["agentId"])

		return
	}

	notifier.handleAgentStatus(ctx, payload["agentId"], payload["status"])
}

// handleAgentRevoked reacts to agent.revoked (internal/transport/hub publishes
// map[string]string{"agentId": ...} when an admin withdraws a credential). An intentional removal
// is not an outage, so no notification is emitted and any pending agent.offline timer for that
// agent is canceled: the agent may well have been offline — and its flap window already
// running — when the operator decided to revoke it, and firing "has been offline for at least …"
// afterwards would page someone about a host nobody is waiting for any more.
func (notifier *Notifier) handleAgentRevoked(agentID string) {
	if agentID == "" {
		return
	}

	notifier.flap.cancel(agentID)
}

// handleNodeStatus reacts to node.status_changed (internal/transport/hub publishes
// map[string]string{"nodeId": ..., "status": ...} whenever a node's Swarm NodeState — ready/down
// /disconnected/unknown, from inventory — changes). Any non-"ready" status is a node.unhealthy
// notification; no flap suppression is specified for it in notifications.md.
func (notifier *Notifier) handleNodeStatus(ctx context.Context, nodeID, status string) {
	if nodeID == "" || status == swarmNodeStateReady {
		return
	}

	notifier.dispatch(ctx, &Notification{
		Event:        EventNodeUnhealthy,
		Severity:     EventNodeUnhealthy.DefaultSeverity(),
		ResourceType: resourceTypeNode,
		ResourceID:   nodeID,
		Summary:      fmt.Sprintf("node %s reported Swarm status %q", nodeID, status),
		OccurredAt:   time.Now(),
	})
}

// handleServiceUpdateStatus turns a swarm.UpdateStatus.State transition (published by
// hub.publishServiceUpdateStatus on inventory ingest) into service.update_failed /
// service.rolled_back — firing only on entry into the failed/rollback state, not on every
// snapshot while it persists (dedup also catches repeats via (event_type, resource_id)).
func (notifier *Notifier) handleServiceUpdateStatus(
	ctx context.Context,
	payload map[string]string,
) {
	serviceID, name := payload["serviceId"], payload["name"]
	state, previousState := payload["state"], payload["previousState"]

	if serviceID == "" {
		return
	}

	if state == swarmUpdateStatePaused && previousState != swarmUpdateStatePaused {
		notifier.dispatch(ctx, &Notification{
			Event:        EventServiceUpdateFailed,
			Severity:     EventServiceUpdateFailed.DefaultSeverity(),
			ResourceType: resourceTypeService,
			ResourceID:   serviceID,
			Summary:      fmt.Sprintf("service %s update failed: %s", name, payload["message"]),
			Link:         serviceLink(serviceID),
			OccurredAt:   time.Now(),
		})
	}

	// These two conditions are independent, not mutually exclusive: a service can be first
	// observed already at rollback_completed (e.g. a freshly enrolled agent, or a rebuilt DB),
	// in which case both the metric and the notification must fire from the same transition —
	// an exclusive switch would let the metric branch consume it and starve the notification.
	if strings.HasPrefix(state, swarmUpdateStateRollbackPrefix) &&
		!strings.HasPrefix(previousState, swarmUpdateStateRollbackPrefix) {
		// A rollback was detected (entered rollback_started/paused/completed) — count it
		// immediately, independent of whether it goes on to complete or itself gets stuck
		// paused. This is where entering a rollback (as opposed to staying in one) is
		// detected, so it's the right place to increment the metric even though the
		// service.rolled_back notification below waits for completion.
		metrics.RecordRollbackDetected()
	}

	if state == swarmUpdateStateRollbackComplete &&
		previousState != swarmUpdateStateRollbackComplete {
		// service.rolled_back means the rollback actually finished (notifications.md: "Swarm
		// service rolled back automatically"), not merely started — a rollback can itself
		// pause or fail, so firing on rollback_started would report success prematurely.
		notifier.dispatch(ctx, &Notification{
			Event:        EventServiceRolledBack,
			Severity:     EventServiceRolledBack.DefaultSeverity(),
			ResourceType: resourceTypeService,
			ResourceID:   serviceID,
			Summary:      fmt.Sprintf("service %s rolled back automatically", name),
			Link:         serviceLink(serviceID),
			OccurredAt:   time.Now(),
		})
	}
}

// handleImageCheckStale turns an image_check.stale bus event — one batched event per scan run,
// carrying every currently-stale row (imagecheck.PublishStaleImageChecks) — into one notification
// per row. Dedup identity is (imageRef, platform) — the image_checks primary key (images.md
// §9.10.4) — via imageCheckResourceID, so the standard dedup window governs repeats rather than
// any suppression here: a persistently stale image keeps reporting once per window, and there is
// no "recovered" event — staleness simply stops being reported once a later check advances
// last_success_at.
func (notifier *Notifier) handleImageCheckStale(
	ctx context.Context,
	staleImages []imagecheck.StaleImage,
) {
	for idx := range staleImages {
		stale := &staleImages[idx]
		if stale.ImageRef == "" {
			continue
		}

		summary := fmt.Sprintf(
			"%s (%s) has had no successful registry check within the staleness threshold",
			stale.ImageRef, stale.Platform,
		)

		if stale.LastSuccessAt != "" {
			summary = fmt.Sprintf(
				"%s (%s) last succeeded at %s, beyond the staleness threshold",
				stale.ImageRef, stale.Platform, stale.LastSuccessAt,
			)
		}

		notifier.dispatch(ctx, &Notification{
			Event:        EventImageCheckStale,
			Severity:     EventImageCheckStale.DefaultSeverity(),
			ResourceType: resourceTypeImage,
			ResourceID:   imageCheckResourceID(stale.ImageRef, stale.Platform),
			Summary:      summary,
			Link:         imageLink(),
			OccurredAt:   time.Now(),
		})
	}
}

// handleReleaseDetected turns each detected release into a notification, and remembers the ones
// that were actually delivered.
//
// The watermark moves only on full delivery. Publishing proved the bus accepted the event and
// nothing more, so a release that reached no channel stays outstanding and the next pass offers it
// again — the alternative records it as sent and it is never mentioned to anyone.
func (notifier *Notifier) handleReleaseDetected(
	ctx context.Context,
	events []imagecheck.ReleaseEvent,
) {
	// One toast-publishing budget for the whole payload, not one per release: see
	// uiPublishBatchDeadline. External channels are unaffected — their own client timeouts bound
	// them, and their time is not charged here.
	budget := newBatchUIPublishBudget()

	for idx := range events {
		release := &events[idx]
		if release.ImageRef == "" || release.LatestTag == "" {
			continue
		}

		event, ok := releaseEventForKind(release.Kind)
		if !ok {
			// A kind neither watermark column recognizes: delivering it would record nothing, and
			// the release would be announced again on every scan forever. Refusing to deliver at
			// least keeps the two halves consistent.
			logger.L().Warn("release detection reported an unrecognized kind",
				slog.String("imageRef", release.ImageRef),
				slog.String("kind", release.Kind))

			continue
		}

		note := &Notification{
			Event:        event,
			Severity:     event.DefaultSeverity(),
			ResourceType: resourceTypeImage,
			ResourceID:   release.ImageRef,
			Summary: fmt.Sprintf(
				"%s: %s available (%s) — informational; adopt via IaC",
				release.ImageRef, release.LatestTag, release.Kind,
			),
			Link:       imageLink(),
			OccurredAt: time.Now(),
		}

		delivered := notifier.deliver(ctx, budget, note)
		if !delivered {
			continue
		}

		notifier.markReleaseNotified(ctx, release)
	}
}

// releaseEventForKind maps a detected release's kind to its notification event.
//
// One mapping for both halves: the event decides who is told, and the same kind string selects
// which watermark records it. A kind that maps to an event but not to a column would deliver a
// notification and remember nothing, which is the one outcome the watermark exists to prevent.
func releaseEventForKind(kind string) (EventName, bool) {
	switch kind {
	case imagecheck.ReleaseKindMajor:
		return EventReleaseMajorAvailable, true
	case imagecheck.ReleaseKindMinorPatch:
		return EventReleaseMinorPatchAvailable, true
	default:
		return "", false
	}
}

// markReleaseNotified advances the delivery watermark for one release.
func (notifier *Notifier) markReleaseNotified(
	ctx context.Context,
	release *imagecheck.ReleaseEvent,
) {
	if notifier.watermarks == nil {
		return
	}

	err := notifier.watermarks.MarkReleaseNotified(
		ctx,
		release.ImageRef,
		release.Kind,
		release.LatestTag,
	)
	if err != nil {
		// Logged, never propagated: the notification did go out, and failing to remember that
		// costs a duplicate on the next pass — which is the safe direction to fail in.
		logger.L().Warn("record release notification watermark",
			slog.String("imageRef", release.ImageRef),
			slog.String("kind", release.Kind),
			slog.String("err", err.Error()))
	}
}

// dispatch applies routing, then dedup, then delivers to every resolved channel. Route matching
// runs first so an unrouted notification never consumes a dedup slot.
func (notifier *Notifier) dispatch(ctx context.Context, note *Notification) {
	_ = notifier.deliver(ctx, newSingleUIPublishBudget(), note)
}

// deliver is dispatch with an answer: whether this notification reached every channel its route
// named.
//
// "Every" is the whole point. A route naming two channels where one fails has not delivered the
// notification — half the operators who asked to be told were not — so a caller that remembers
// deliveries must treat that as a failure and offer it again. The channels that did succeed then
// see a duplicate, which is the lesser of the two mistakes available.
//
// A route that names no channel at all (`send_to: []`) delivers nothing by construction, and a
// suppressed duplicate is not a delivery either.
//
// budget is the time left for `ui-only` toast publishing. A caller delivering a whole batch passes
// one shared budget so a wedged subscriber cannot cost the per-publish timeout once per
// notification; a caller with a single notification passes a single-publish budget.
func (notifier *Notifier) deliver(
	ctx context.Context,
	budget *uiPublishBudget,
	note *Notification,
) bool {
	sendTo, matched := resolveChannels(notifier.routes, note)
	if !matched {
		return false
	}

	if !notifier.dedup.allow(note.Event, note.ResourceID) {
		return false
	}

	if len(sendTo) == 0 {
		return false
	}

	delivered := true

	for _, name := range sendTo {
		if !notifier.deliverOne(ctx, budget, note, name) {
			delivered = false
		}
	}

	return delivered
}

// deliverOne sends to one channel and reports whether it accepted the notification.
//
// A name with no built channel is a failure rather than a skip: the route says an operator wants
// this somewhere, the channel is configured off or misspelled, and reporting success would record
// a delivery to nobody. Enabling the channel then delivers what was outstanding.
func (notifier *Notifier) deliverOne(
	ctx context.Context,
	budget *uiPublishBudget,
	note *Notification,
	name string,
) bool {
	if name == channelUIOnly {
		return notifier.deliverUIOnly(ctx, budget, note)
	}

	channel, ok := notifier.channels[name]
	if !ok {
		logger.L().Warn("notification route references unknown channel",
			slog.String("channel", name), slog.String("event", string(note.Event)))

		return false
	}

	err := channel.Send(ctx, note)
	if err != nil {
		logger.L().Warn("send notification",
			slog.String("channel", name), slog.String("event", string(note.Event)),
			slog.String("err", err.Error()))
	}

	notifier.enqueueDispatchRecord(note, name, err)

	return err == nil
}

// deliverUIOnly delivers a notification whose route asked for no external delivery.
//
// For most events that is a documented no-op: the browser already reflects the underlying job and
// audit events. Release notifications are different — nothing else on the stream says a newer
// version exists — so those are published as a toast, and the publish is what delivery means.
//
// PublishBlocking rather than Publish: a plain publish drops the event the instant any subscriber's
// buffer is momentarily full, which would lose the toast and still record the release as delivered.
// A false result is a failed channel.
//
// The notifier's own subscription is excluded, because it is drained by the loop making this call:
// blocking on it would burn the whole budget and then report a failure for a toast every browser
// received. What is left is the honest question — did this reach the consumers it was for.
//
// One limit worth naming: with no browser connected there may be no such consumer at all, and an
// empty audience delivers trivially. "ui-only delivered" therefore means the toast was published,
// not that anybody saw it. Runhold cannot know the latter, and the alternative — refusing to
// record a delivery until someone is watching — would re-announce every release on every scan for
// as long as the console is closed.
// The per-subscriber timeout comes from budget, which a batching caller shares across the payload:
// what this publish actually takes is charged back to it, so the batch is bounded by publishing
// time and by nothing else.
func (notifier *Notifier) deliverUIOnly(
	ctx context.Context,
	budget *uiPublishBudget,
	note *Notification,
) bool {
	if !uiToastEvents[note.Event] {
		return true
	}

	start := time.Now()

	delivered := notifier.bus.PublishBlockingExcept(ctx, eventbus.Event{
		Type: eventbus.EventNotificationUI,
		Payload: map[string]string{
			"event":    string(note.Event),
			"summary":  note.Summary,
			"link":     note.Link,
			"imageRef": note.ResourceID,
		},
	}, budget.next(), notifier.sub)

	budget.spend(time.Since(start))

	if !delivered {
		logger.L().Warn("ui-only notification may not have reached every subscriber",
			slog.String("event", string(note.Event)))
	}

	notifier.enqueueDispatchRecord(note, channelUIOnly, uiPublishError(delivered))

	return delivered
}

// recordDispatch persists one delivery attempt (success or failure) to the notification history,
// so dispatched notifications are observable after the fact (roadmap §16.5). It is best-effort:
// a persistence failure is logged but never propagated, so it cannot block the notifier or the
// runtime operation that triggered the notification.
func (notifier *Notifier) enqueueDispatchRecord(note *Notification, channel string, sendErr error) {
	if notifier.recordCh == nil {
		return
	}

	outcome := dispatchOutcomeSuccess
	if sendErr != nil {
		outcome = dispatchOutcomeFailure
	}

	rec := &DispatchRecord{
		Event:      note.Event,
		Severity:   note.Severity,
		TargetType: note.ResourceType,
		TargetID:   note.ResourceID,
		Channel:    channel,
		Outcome:    outcome,
		ErrorClass: classifyDeliveryError(sendErr),
		Summary:    note.Summary,
		At:         time.Now(),
	}

	select {
	case notifier.recordCh <- rec:
	default:
		logger.L().Warn("notification dispatch history queue full; dropping record",
			slog.String("channel", channel), slog.String("event", string(note.Event)))
	}
}

// runRecorder drains recordCh and persists each record, decoupled from the consume loop that
// enqueues them (enqueueDispatchRecord never blocks). It exits once Stop closes recordCh after
// the consume loop has already exited, so every record enqueued before shutdown is still attempted.
func (notifier *Notifier) runRecorder() {
	defer notifier.recordWG.Done()

	for rec := range notifier.recordCh {
		notifier.persistDispatch(rec)
	}
}

// persistDispatch writes one record using a fresh, independently-timed context rather than the
// consume loop's context (see Start's comment on why).
func (notifier *Notifier) persistDispatch(rec *DispatchRecord) {
	ctx, cancel := context.WithTimeout(context.Background(), recordWriteTimeout)
	defer cancel()

	err := notifier.recorder.RecordDispatch(ctx, rec)
	if err != nil {
		logger.L().Warn("record notification dispatch",
			slog.String("channel", rec.Channel), slog.String("event", string(rec.Event)),
			slog.String("err", err.Error()))

		return
	}

	// The timeline's notify lane can only reflect a dispatch once it is persisted — publishing
	// before the insert would let a browser refetch race the write and see nothing new.
	if notifier.bus != nil && rec.TargetType == resourceTypeService {
		notifier.bus.Publish(eventbus.Event{
			Type:    eventbus.EventNotificationDispatched,
			Payload: map[string]string{"serviceId": rec.TargetID},
		})
	}
}

// runLink builds the deep link included in a run-summary notification's payload
// (notifications.md "Notification Routing": "Include maintenance run-report links").
func runLink(jobName, runID string) string {
	return fmt.Sprintf("/maintenance/%s?runId=%s", jobName, runID)
}

func serviceLink(serviceID string) string {
	return "/workloads/" + serviceID
}

func imageLink() string {
	return "/resources/images"
}

// imageCheckResourceID builds the dedup/routing resource identity for an image_checks row —
// (image_ref, platform), the table's primary key — so two platforms of the same image ref dedup
// independently.
func imageCheckResourceID(imageRef, platform string) string {
	return imageRef + "@" + platform
}
