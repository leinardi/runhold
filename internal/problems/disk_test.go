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

package problems_test

import (
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/problems"
)

func reading(available bool, total, used int64) *db.AgentTelemetry {
	sample := &db.AgentTelemetry{
		AgentID:       testAgentID,
		DiskAvailable: available,
		DockerRootDir: "/var/lib/docker",
		CollectedAt:   testNow.Format(time.RFC3339),
	}

	if available {
		sample.DiskTotalBytes = number(total)
		sample.DiskUsedBytes = number(used)
	}

	return sample
}

func diskSnapshot(reading *db.AgentTelemetry) *problems.Snapshot {
	return &problems.Snapshot{
		Agents:    []db.Agent{{AgentID: testAgentID, Hostname: "worker-1", Status: "online"}},
		Nodes:     []db.Node{{NodeID: "node1", AgentID: text(testAgentID), Hostname: "worker-1"}},
		Telemetry: []db.AgentTelemetry{*reading},
	}
}

func TestDiskPressureThresholds(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		used     int64
		reported bool
		severity problems.Severity
	}{
		{"below warn", 80, false, ""},
		{"at warn", 85, true, problems.SeverityWarn},
		{"between", 90, true, problems.SeverityWarn},
		{"at critical", 95, true, problems.SeverityDanger},
	}

	for _, tc := range cases {
		found := problems.Project(diskSnapshot(reading(true, 100, tc.used)), testOptions())

		if !tc.reported {
			if has(found, problems.KindNodeDiskPressure) {
				t.Errorf("%s: must not be reported", tc.name)
			}

			continue
		}

		prob := find(t, found, problems.KindNodeDiskPressure)
		if prob.Severity != tc.severity {
			t.Errorf("%s: severity = %q, want %q", tc.name, prob.Severity, tc.severity)
		}

		if prob.TargetType != "node" || prob.TargetID != "node1" {
			t.Errorf("%s: target = %s/%s, want node/node1", tc.name, prob.TargetType, prob.TargetID)
		}

		if prob.NodeID != "node1" {
			t.Errorf("%s: nodeId = %q", tc.name, prob.NodeID)
		}
	}
}

// A reading the agent could not take is not a full disk.
func TestDiskUnavailableIsNotPressure(t *testing.T) {
	t.Parallel()

	if has(
		problems.Project(diskSnapshot(reading(false, 0, 0)), testOptions()),
		problems.KindNodeDiskPressure,
	) {
		t.Error("an unavailable reading must not be read as a full disk")
	}

	if has(
		problems.Project(diskSnapshot(reading(true, 0, 0)), testOptions()),
		problems.KindNodeDiskPressure,
	) {
		t.Error("a zero total is a division, not a full disk")
	}
}

// A telemetry row is only ever written by its own agent, so once that agent's session is gone the
// reading freezes at whatever it last said — the same rule the container rows carry. The offline
// agent is reported instead, which is the honest answer about a host nobody can currently see.
func TestOfflineAgentDiskReadingIsNotReported(t *testing.T) {
	t.Parallel()

	snap := diskSnapshot(reading(true, 100, 99))
	snap.Agents[0].Status = "offline"

	found := problems.Project(snap, testOptions())

	if has(found, problems.KindNodeDiskPressure) {
		t.Errorf("a frozen reading must not be reported as current pressure: %v", kinds(found))
	}

	if !has(found, problems.KindAgentOffline) {
		t.Error("the offline agent must still be reported")
	}
}

// A degraded agent's reading is frozen for the same reason an offline agent's is.
func TestDegradedAgentDiskReadingIsNotReported(t *testing.T) {
	t.Parallel()

	snap := diskSnapshot(reading(true, 100, 99))
	snap.Agents[0].Status = "degraded"

	found := problems.Project(snap, testOptions())

	if has(found, problems.KindNodeDiskPressure) {
		t.Errorf("a frozen reading must not be reported as current pressure: %v", kinds(found))
	}

	if !has(found, problems.KindAgentDegraded) {
		t.Error("the degraded agent must still be reported")
	}
}

// An unconfigured ladder must not manufacture a cluster-wide alarm.
func TestDiskThresholdsUnconfigured(t *testing.T) {
	t.Parallel()

	opts := testOptions()
	opts.DiskWarnPercent = 0
	opts.DiskCriticalPercent = 0

	if has(
		problems.Project(diskSnapshot(reading(true, 100, 99)), opts),
		problems.KindNodeDiskPressure,
	) {
		t.Error("zero thresholds are not thresholds")
	}
}

// A host running no Swarm has no node record to point at.
func TestDiskPressureWithoutNodeRecord(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		Agents:    []db.Agent{{AgentID: testAgentID, Hostname: "standalone", Status: "online"}},
		Telemetry: []db.AgentTelemetry{*reading(true, 100, 99)},
	}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindNodeDiskPressure)
	if prob.TargetType != "agent" || prob.TargetID != testAgentID {
		t.Errorf("target = %s/%s, want agent/%s", prob.TargetType, prob.TargetID, testAgentID)
	}

	if prob.NodeID != "" {
		t.Errorf("nodeId = %q, want empty", prob.NodeID)
	}

	if prob.Detail != "disk 99% used on /var/lib/docker" {
		t.Errorf("detail = %q", prob.Detail)
	}

	// Nothing records when the disk crossed the threshold, and the sample time would move forward
	// on every upsert — so the row is deliberately undated.
	if prob.Since != "" {
		t.Errorf("since = %q, want empty", prob.Since)
	}
}

// TestDiskPressureStaleReading: an online agent whose sampling stopped leaves its last row behind.
// Past telemetry.disk.stale_after it raises nothing; at the boundary and with a timestamp slightly
// ahead of the controller's clock it is still current.
func TestDiskPressureStaleReading(t *testing.T) {
	t.Parallel()

	window := testOptions().DiskStaleAfter

	cases := []struct {
		name     string
		age      time.Duration
		reported bool
	}{
		{"fresh", time.Minute, true},
		{"exactly at the window", window, true},
		{"one second past the window", window + time.Second, false},
		{"long stale", 24 * time.Hour, false},
		{"collected in the future", -2 * time.Minute, true},
	}

	for _, tc := range cases {
		sample := reading(true, 100, 99)
		sample.CollectedAt = testNow.Add(-tc.age).Format(time.RFC3339)

		found := problems.Project(diskSnapshot(sample), testOptions())

		if got := has(found, problems.KindNodeDiskPressure); got != tc.reported {
			t.Errorf("%s: reported = %v, want %v", tc.name, got, tc.reported)
		}
	}
}

// TestDiskPressureUndatableReading: a reading nobody can date is not known to be current.
func TestDiskPressureUndatableReading(t *testing.T) {
	t.Parallel()

	sample := reading(true, 100, 99)
	sample.CollectedAt = "not a time"

	if has(problems.Project(diskSnapshot(sample), testOptions()), problems.KindNodeDiskPressure) {
		t.Error("a reading with an unparsable collected_at must not raise a problem")
	}
}
