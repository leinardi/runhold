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

// Package metrics owns Runhold's canonical Prometheus metric set
// (docs/features/observability/metrics.md).
//
// Collectors register on the default registry at package init, but registering is not
// exposing: the HTTP endpoint that serves them is gated by config
// (metrics.prometheus.enabled, off by default), so importing this package never publishes
// anything on its own.
//
// Labels are deliberately kept to bounded-cardinality identifiers — only agent_id, whose
// value set is the enrolled agent list. No metric here carries an image reference, a
// registry credential, a terminal command, or log content.
package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

const (
	namespace    = "runhold"
	labelAgentID = "agent_id"
)

var agentConnected = promauto.NewGaugeVec(prometheus.GaugeOpts{
	Namespace: namespace,
	Name:      "agent_connected",
	Help:      "1 while an agent holds a live controller WebSocket session, 0 once it disconnects.",
}, []string{labelAgentID})

var agentLastSeen = promauto.NewGaugeVec(prometheus.GaugeOpts{
	Namespace: namespace,
	Name:      "agent_last_seen_timestamp_seconds",
	Help:      "Unix timestamp of the last heartbeat the controller received from an agent.",
}, []string{labelAgentID})

var imageScans = promauto.NewCounter(prometheus.CounterOpts{
	Namespace: namespace,
	Name:      "image_scans_total",
	Help: "Registry image checks performed, whether by the scheduled scan job, a digest-refresh " +
		"evaluation, or an on-demand check.",
})

var releaseChecks = promauto.NewCounter(prometheus.CounterOpts{
	Namespace: namespace,
	Name:      "release_checks_total",
	Help: "Release checks computed for one image reference, whether from a freshly fetched tag " +
		"list or a cached one. Counted separately from image scans: release detection is " +
		"informational and never sits on the digest path.",
})

var imageDigestRefreshes = promauto.NewCounter(prometheus.CounterOpts{
	Namespace: namespace,
	Name:      "image_digest_refreshes_total",
	Help:      "Same-reference image digest refreshes dispatched to an agent, successful or not.",
})

var imageDigestRefreshFailures = promauto.NewCounter(prometheus.CounterOpts{
	Namespace: namespace,
	Name:      "image_digest_refresh_failures_total",
	Help:      "Subset of runhold_image_digest_refreshes_total that failed.",
})

var pruneRuns = promauto.NewCounter(prometheus.CounterOpts{
	Namespace: namespace,
	Name:      "prune_runs_total",
	Help:      "Node prune dispatches (one per targeted node, dry runs included), successful or not.",
})

var pruneFailures = promauto.NewCounter(prometheus.CounterOpts{
	Namespace: namespace,
	Name:      "prune_failures_total",
	Help:      "Subset of runhold_prune_runs_total that failed.",
})

var pruneReclaimedBytes = promauto.NewCounter(prometheus.CounterOpts{
	Namespace: namespace,
	Name:      "prune_reclaimed_bytes_total",
	Help:      "Bytes reclaimed by real (non-dry-run) node prunes, summed over every prune category.",
})

var serviceRestarts = promauto.NewCounter(prometheus.CounterOpts{
	Namespace: namespace,
	Name:      "service_restarts_total",
	Help:      "Service restart actions that completed successfully.",
})

var serviceRemovals = promauto.NewCounter(prometheus.CounterOpts{
	Namespace: namespace,
	Name:      "service_removals_total",
	Help:      "Service removal actions that completed successfully.",
})

var rollbacksDetected = promauto.NewCounter(prometheus.CounterOpts{
	Namespace: namespace,
	Name:      "rollback_detected_total",
	Help:      "Times a service was observed entering a Swarm rollback state.",
})

var terminalSessions = promauto.NewGauge(prometheus.GaugeOpts{
	Namespace: namespace,
	Name:      "terminal_sessions_active",
	Help:      "Number of currently active browser terminal sessions.",
})

// SetAgentConnected records whether agentID currently holds a controller WebSocket session.
// The series is kept (at 0) after a disconnect so a scrape can tell "agent gone" apart from
// "agent never enrolled".
func SetAgentConnected(agentID string, connected bool) {
	value := 0.0
	if connected {
		value = 1
	}

	agentConnected.WithLabelValues(agentID).Set(value)
}

// SetAgentLastSeen records the time of the most recent heartbeat from agentID.
func SetAgentLastSeen(agentID string, seenAt time.Time) {
	agentLastSeen.WithLabelValues(agentID).Set(float64(seenAt.Unix()))
}

// RecordImageScan counts one registry image check.
func RecordImageScan() {
	imageScans.Inc()
}

// RecordReleaseCheck counts one image reference answered by release detection.
func RecordReleaseCheck() {
	releaseChecks.Inc()
}

// RecordDigestRefresh counts one dispatched digest refresh, and its failure when failed is set,
// so the two counters can never drift apart.
func RecordDigestRefresh(failed bool) {
	imageDigestRefreshes.Inc()

	if failed {
		imageDigestRefreshFailures.Inc()
	}
}

// RecordPruneRun counts one node prune dispatch, and its failure when failed is set.
func RecordPruneRun(failed bool) {
	pruneRuns.Inc()

	if failed {
		pruneFailures.Inc()
	}
}

// AddPruneReclaimedBytes adds the space a real prune reclaimed. Dry runs must not call it —
// nothing was reclaimed.
func AddPruneReclaimedBytes(reclaimed uint64) {
	pruneReclaimedBytes.Add(float64(reclaimed))
}

// RecordServiceRestart counts one successful service restart.
func RecordServiceRestart() {
	serviceRestarts.Inc()
}

// RecordServiceRemoval counts one successful service removal.
func RecordServiceRemoval() {
	serviceRemovals.Inc()
}

// RecordRollbackDetected counts one observed transition of a service into a Swarm rollback state.
func RecordRollbackDetected() {
	rollbacksDetected.Inc()
}

// IncTerminalSessions records a terminal session becoming active.
func IncTerminalSessions() {
	terminalSessions.Inc()
}

// DecTerminalSessions records a terminal session ending.
func DecTerminalSessions() {
	terminalSessions.Dec()
}
