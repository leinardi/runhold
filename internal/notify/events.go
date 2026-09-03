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

// Package notify implements the notification engine (notifications.md, roadmap §16.4c): a
// canonical event registry, in-memory dedup/flap-suppression, route matching, and delivery to
// pluggable channels. Channel implementations (email, webhook, gotify, apprise) ship in v0.4c
// phase C3; this package defines the Channel seam they satisfy.
package notify

// EventName is a canonical notification event identifier (notifications.md "Canonical Event
// Names"). Values are stable API surface: used in routing config (`notifications.routes[].match.event`),
// audit linkage, and the payload's `event` field — never renamed once shipped.
type EventName string

// Canonical event names, verbatim from notifications.md, in the order documented there.
const (
	EventDigestRefreshApplied EventName = "digest_refresh.applied"
	EventDigestRefreshSkipped EventName = "digest_refresh.skipped"
	EventDigestRefreshFailed  EventName = "digest_refresh.failed"
	EventImageScanCompleted   EventName = "image_scan.completed"
	EventImageScanFailed      EventName = "image_scan.failed"
	// EventImageCheckStale fires when an image has had no successful registry check within the
	// configured staleness threshold (images.md §9.10.4) — emitted by the check engine at the end
	// of each scan run, not derived from a RunReport like the other scan events.
	EventImageCheckStale EventName = "image_check.stale"

	// EventReleaseMajorAvailable and EventReleaseMinorPatchAvailable are registered here so
	// routing config can reference them today, but nothing emits them yet — release detection
	// ships in v0.7 (roadmap deferral, see Emitted).
	EventReleaseMajorAvailable      EventName = "release.major_available"
	EventReleaseMinorPatchAvailable EventName = "release.minor_patch_available"

	EventPruneCompleted         EventName = "prune.completed"
	EventPruneThresholdExceeded EventName = "prune.threshold_exceeded"
	EventPruneFailed            EventName = "prune.failed"

	// EventServiceUpdateFailed and EventServiceRolledBack are derived from Docker's own
	// swarm.UpdateStatus.State on inventory ingest (hub.publishServiceUpdateStatus,
	// notify.handleServiceUpdateStatus) — v0.5 drift detection.
	EventServiceUpdateFailed EventName = "service.update_failed"
	EventServiceRolledBack   EventName = "service.rolled_back"

	EventAgentOffline  EventName = "agent.offline"
	EventNodeUnhealthy EventName = "node.unhealthy"
)

// EventNames lists every canonical event name, in the order documented in notifications.md.
var EventNames = []EventName{
	EventDigestRefreshApplied,
	EventDigestRefreshSkipped,
	EventDigestRefreshFailed,
	EventImageScanCompleted,
	EventImageScanFailed,
	EventImageCheckStale,
	EventReleaseMajorAvailable,
	EventReleaseMinorPatchAvailable,
	EventPruneCompleted,
	EventPruneThresholdExceeded,
	EventPruneFailed,
	EventServiceUpdateFailed,
	EventServiceRolledBack,
	EventAgentOffline,
	EventNodeUnhealthy,
}

// unemittedEvents have no runtime emitter yet in this release — they exist only so operators can
// pre-configure routing. Empty as of v0.7: release.* gained their emitter with release detection.
var unemittedEvents = map[EventName]bool{}

// explicitRouteEvents are delivered only to a route that names them.
//
// Release notifications are informational and repeat: a repository publishes a new version, and
// Runhold says so without ever adopting it. An operator who routes every `info` notification, or
// everything about images, is asking about things that happened to their deployment — not to be
// told about every upstream release of every image they run. Requiring the event name means the
// noisiest event Runhold has cannot arrive by accident, and turning it on is one line of config.
var explicitRouteEvents = map[EventName]bool{
	EventReleaseMajorAvailable:      true,
	EventReleaseMinorPatchAvailable: true,
}

// RequiresExplicitRoute reports whether this event is delivered only to a route that names it, so
// a severity-only or resource-type-only route never catches it.
func (event EventName) RequiresExplicitRoute() bool {
	return explicitRouteEvents[event]
}

// Emitted reports whether this event has a runtime emitter wired in the current release.
func (event EventName) Emitted() bool {
	return !unemittedEvents[event]
}

// Severity classifies a Notification for routing (`notifications.routes[].match.severity`).
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

// criticalEvents and warningEvents back DefaultSeverity; any event absent from both is SeverityInfo.
var criticalEvents = map[EventName]bool{
	EventDigestRefreshFailed: true,
	EventImageScanFailed:     true,
	EventPruneFailed:         true,
	EventServiceUpdateFailed: true,
}

var warningEvents = map[EventName]bool{
	EventImageCheckStale:        true,
	EventPruneThresholdExceeded: true,
	EventAgentOffline:           true,
	EventNodeUnhealthy:          true,
	EventServiceRolledBack:      true,
}

// DefaultSeverity returns this event's severity for routing purposes. Severity is derived from the
// event itself, not configurable per route.
func (event EventName) DefaultSeverity() Severity {
	switch {
	case criticalEvents[event]:
		return SeverityCritical
	case warningEvents[event]:
		return SeverityWarning
	default:
		return SeverityInfo
	}
}
