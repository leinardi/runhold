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
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/eventbus"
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
	swarmUpdateStatePaused         = "paused"
	swarmUpdateStateRollbackPrefix = "rollback_"
)

// defaultDedupWindow and defaultFlapSuppressionWindow apply when NotificationsConfig leaves the
// corresponding duration at zero (notifications.md "Throttling and Deduplication" defaults).
const (
	defaultDedupWindow           = 15 * time.Minute
	defaultFlapSuppressionWindow = 5 * time.Minute
)

// Notifier subscribes to the event bus and delivers batched, deduplicated notifications to
// configured channels (notifications.md). It holds no DB state — dedup and flap-suppression
// windows are in-memory only, matching the single-controller architecture (notifications.md
// "Throttling and Deduplication": "Single-controller architecture → no DB state needed").
type Notifier struct {
	bus      *eventbus.Bus
	routes   []config.NotificationRouteConfig
	channels map[string]Channel

	dedup      *dedupTracker
	flap       *flapTracker
	flapWindow time.Duration

	sub    *eventbus.Subscription
	cancel context.CancelFunc
	wg     sync.WaitGroup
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
) *Notifier {
	dedupWindow := cfg.DedupWindow
	if dedupWindow <= 0 {
		dedupWindow = defaultDedupWindow
	}

	flapWindow := cfg.FlapSuppressionWindow
	if flapWindow <= 0 {
		flapWindow = defaultFlapSuppressionWindow
	}

	return &Notifier{
		bus:        bus,
		routes:     cfg.Routes,
		channels:   channels,
		dedup:      newDedupTracker(dedupWindow),
		flap:       newFlapTracker(flapWindow),
		flapWindow: flapWindow,
	}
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
}

// Stop unsubscribes from the bus, cancels the consume loop's context, and waits for it to exit.
func (notifier *Notifier) Stop() {
	if notifier.sub != nil {
		notifier.sub.Unsubscribe()
	}

	if notifier.cancel != nil {
		notifier.cancel()
	}

	notifier.wg.Wait()
}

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
	case eventbus.EventAgentStatusChanged:
		payload, ok := evt.Payload.(map[string]string)
		if ok {
			notifier.handleAgentStatus(ctx, payload["agentId"], payload["status"])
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

	switch {
	case state == swarmUpdateStatePaused && previousState != swarmUpdateStatePaused:
		notifier.dispatch(ctx, &Notification{
			Event:        EventServiceUpdateFailed,
			Severity:     EventServiceUpdateFailed.DefaultSeverity(),
			ResourceType: resourceTypeService,
			ResourceID:   serviceID,
			Summary:      fmt.Sprintf("service %s update failed: %s", name, payload["message"]),
			Link:         serviceLink(serviceID),
			OccurredAt:   time.Now(),
		})
	case strings.HasPrefix(state, swarmUpdateStateRollbackPrefix) &&
		!strings.HasPrefix(previousState, swarmUpdateStateRollbackPrefix):
		// Counted here rather than at the hub because this is where entering a rollback (as
		// opposed to staying in one) is detected; the counter is independent of whether a
		// route ends up delivering the notification below.
		metrics.RecordRollbackDetected()

		notifier.dispatch(ctx, &Notification{
			Event:        EventServiceRolledBack,
			Severity:     EventServiceRolledBack.DefaultSeverity(),
			ResourceType: resourceTypeService,
			ResourceID:   serviceID,
			Summary:      fmt.Sprintf("service %s rolled back automatically (%s)", name, state),
			Link:         serviceLink(serviceID),
			OccurredAt:   time.Now(),
		})
	}
}

// dispatch applies routing, then dedup, then delivers to every resolved channel. Route matching
// runs first so an unrouted notification never consumes a dedup slot.
func (notifier *Notifier) dispatch(ctx context.Context, note *Notification) {
	sendTo, matched := resolveChannels(notifier.routes, note)
	if !matched {
		return
	}

	if !notifier.dedup.allow(note.Event, note.ResourceID) {
		return
	}

	for _, name := range sendTo {
		if name == channelUIOnly {
			continue
		}

		channel, ok := notifier.channels[name]
		if !ok {
			logger.L().Warn("notification route references unknown channel",
				slog.String("channel", name), slog.String("event", string(note.Event)))

			continue
		}

		err := channel.Send(ctx, note)
		if err != nil {
			logger.L().Warn("send notification",
				slog.String("channel", name), slog.String("event", string(note.Event)),
				slog.String("err", err.Error()))
		}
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
