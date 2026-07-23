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

package metrics_test

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/leinardi/runhold/internal/metrics"
)

// sampleValue returns the value of the unlabeled series named name, or 0 when the metric has no
// series yet.
func sampleValue(t *testing.T, name string) float64 {
	t.Helper()

	return sampleValueFor(t, name, "")
}

// sampleValueFor returns the value of the series named name carrying agent_id=agentID (or the
// first series when agentID is empty), or 0 when there is no such series.
func sampleValueFor(t *testing.T, name, agentID string) float64 {
	t.Helper()

	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}

	for _, family := range families {
		if family.GetName() != name {
			continue
		}

		for _, metric := range family.GetMetric() {
			if agentID != "" && !hasAgentLabel(metric, agentID) {
				continue
			}

			if metric.GetCounter() != nil {
				return metric.GetCounter().GetValue()
			}

			return metric.GetGauge().GetValue()
		}
	}

	return 0
}

func hasAgentLabel(metric *dto.Metric, agentID string) bool {
	for _, label := range metric.GetLabel() {
		if label.GetName() == "agent_id" && label.GetValue() == agentID {
			return true
		}
	}

	return false
}

// TestCanonicalMetricSetRegistered pins the metric names against metrics.md §7.8 — a rename is
// a breaking change for every dashboard and alert built on them.
func TestCanonicalMetricSetRegistered(t *testing.T) {
	// The two agent vectors only produce a series once an agent is observed.
	metrics.SetAgentConnected("agent-1", true)
	metrics.SetAgentLastSeen("agent-1", time.Unix(1, 0))

	want := []string{
		"runhold_agent_connected",
		"runhold_agent_last_seen_timestamp_seconds",
		"runhold_image_scans_total",
		"runhold_image_digest_refreshes_total",
		"runhold_image_digest_refresh_failures_total",
		"runhold_prune_runs_total",
		"runhold_prune_failures_total",
		"runhold_prune_reclaimed_bytes_total",
		"runhold_terminal_sessions_active",
		"runhold_service_restarts_total",
		"runhold_service_removals_total",
		"runhold_rollback_detected_total",
	}

	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}

	registered := make(map[string]bool, len(families))
	for _, family := range families {
		registered[family.GetName()] = true
	}

	for _, name := range want {
		if !registered[name] {
			t.Errorf("metric %q is not registered", name)
		}
	}
}

func TestSetAgentConnected(t *testing.T) {
	const agentID = "agent-connected-test"

	metrics.SetAgentConnected(agentID, true)

	if got := sampleValueFor(t, "runhold_agent_connected", agentID); got != 1 {
		t.Errorf("runhold_agent_connected = %v, want 1", got)
	}

	// The series must survive a disconnect at 0 — a disappearing series reads as "no data"
	// rather than "agent down".
	metrics.SetAgentConnected(agentID, false)

	if got := sampleValueFor(t, "runhold_agent_connected", agentID); got != 0 {
		t.Errorf("runhold_agent_connected after disconnect = %v, want 0", got)
	}
}

func TestSetAgentLastSeen(t *testing.T) {
	const agentID = "agent-last-seen-test"

	seenAt := time.Unix(1750000000, 0)
	metrics.SetAgentLastSeen(agentID, seenAt)

	got := sampleValueFor(t, "runhold_agent_last_seen_timestamp_seconds", agentID)
	if got != float64(seenAt.Unix()) {
		t.Errorf("runhold_agent_last_seen_timestamp_seconds = %v, want %v", got, seenAt.Unix())
	}
}

// TestRecordDigestRefresh proves the failure counter is a strict subset of the total: a failed
// refresh bumps both, a successful one bumps only the total.
func TestRecordDigestRefresh(t *testing.T) {
	totalBefore := sampleValue(t, "runhold_image_digest_refreshes_total")
	failBefore := sampleValue(t, "runhold_image_digest_refresh_failures_total")

	metrics.RecordDigestRefresh(false)
	metrics.RecordDigestRefresh(true)

	total := sampleValue(t, "runhold_image_digest_refreshes_total") - totalBefore
	if total != 2 {
		t.Errorf("runhold_image_digest_refreshes_total delta = %v, want 2", total)
	}

	failed := sampleValue(t, "runhold_image_digest_refresh_failures_total") - failBefore
	if failed != 1 {
		t.Errorf("runhold_image_digest_refresh_failures_total delta = %v, want 1", failed)
	}
}

func TestRecordPruneRun(t *testing.T) {
	runsBefore := sampleValue(t, "runhold_prune_runs_total")
	failBefore := sampleValue(t, "runhold_prune_failures_total")
	bytesBefore := sampleValue(t, "runhold_prune_reclaimed_bytes_total")

	metrics.RecordPruneRun(false)
	metrics.AddPruneReclaimedBytes(1024)
	metrics.RecordPruneRun(true)

	runs := sampleValue(t, "runhold_prune_runs_total") - runsBefore
	if runs != 2 {
		t.Errorf("runhold_prune_runs_total delta = %v, want 2", runs)
	}

	failed := sampleValue(t, "runhold_prune_failures_total") - failBefore
	if failed != 1 {
		t.Errorf("runhold_prune_failures_total delta = %v, want 1", failed)
	}

	reclaimed := sampleValue(t, "runhold_prune_reclaimed_bytes_total") - bytesBefore
	if reclaimed != 1024 {
		t.Errorf("runhold_prune_reclaimed_bytes_total delta = %v, want 1024", reclaimed)
	}
}

func TestActionCounters(t *testing.T) {
	restartsBefore := sampleValue(t, "runhold_service_restarts_total")
	removalsBefore := sampleValue(t, "runhold_service_removals_total")
	rollbacksBefore := sampleValue(t, "runhold_rollback_detected_total")
	scansBefore := sampleValue(t, "runhold_image_scans_total")

	metrics.RecordServiceRestart()
	metrics.RecordServiceRemoval()
	metrics.RecordRollbackDetected()
	metrics.RecordImageScan()

	cases := []struct {
		name   string
		before float64
	}{
		{name: "runhold_service_restarts_total", before: restartsBefore},
		{name: "runhold_service_removals_total", before: removalsBefore},
		{name: "runhold_rollback_detected_total", before: rollbacksBefore},
		{name: "runhold_image_scans_total", before: scansBefore},
	}

	for _, testCase := range cases {
		got := sampleValue(t, testCase.name) - testCase.before
		if got != 1 {
			t.Errorf("%s delta = %v, want 1", testCase.name, got)
		}
	}
}

func TestTerminalSessionsGauge(t *testing.T) {
	before := sampleValue(t, "runhold_terminal_sessions_active")

	metrics.IncTerminalSessions()

	if got := sampleValue(t, "runhold_terminal_sessions_active"); got != before+1 {
		t.Errorf("runhold_terminal_sessions_active = %v, want %v", got, before+1)
	}

	metrics.DecTerminalSessions()

	if got := sampleValue(t, "runhold_terminal_sessions_active"); got != before {
		t.Errorf("runhold_terminal_sessions_active = %v, want %v", got, before)
	}
}
