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

//! `disk_test.go`.

use jiff::SignedDuration;

use super::{TEST_AGENT_ID, agent, find, has, kinds, node, now, options, reading};
use crate::db::repo::agent_telemetry::AgentTelemetry;
use crate::db::stamp;
use crate::problems::{Kind, Severity, Snapshot, project};

/// `diskSnapshot`.
fn disk_snapshot(reading: AgentTelemetry) -> Snapshot {
    Snapshot {
        agents: vec![agent(TEST_AGENT_ID, "worker-1", "online")],
        nodes: vec![node("node1", TEST_AGENT_ID, "worker-1")],
        telemetry: vec![reading],
        ..Snapshot::default()
    }
}

/// Go: `TestDiskPressureThresholds`
#[test]
fn disk_pressure_thresholds() {
    let cases = [
        ("below warn", 80, None),
        ("at warn", 85, Some(Severity::Warn)),
        ("between", 90, Some(Severity::Warn)),
        ("at critical", 95, Some(Severity::Danger)),
    ];
    for (name, used, severity) in cases {
        let found = project(&disk_snapshot(reading(true, 100, used)), &options());
        let Some(severity) = severity else {
            assert!(
                !has(&found, Kind::NodeDiskPressure),
                "{name}: must not be reported"
            );
            continue;
        };
        let problem = find(&found, Kind::NodeDiskPressure);
        assert_eq!(problem.severity, severity, "{name}");
        assert_eq!(
            (problem.target_type.as_str(), problem.target_id.as_str()),
            ("node", "node1"),
            "{name}"
        );
        assert_eq!(problem.node_id, "node1", "{name}");
    }
}

/// A reading the agent could not take is not a full disk.
/// Go: `TestDiskUnavailableIsNotPressure`
#[test]
fn disk_unavailable_is_not_pressure() {
    assert!(
        !has(
            &project(&disk_snapshot(reading(false, 0, 0)), &options()),
            Kind::NodeDiskPressure
        ),
        "an unavailable reading must not be read as a full disk"
    );
    assert!(
        !has(
            &project(&disk_snapshot(reading(true, 0, 0)), &options()),
            Kind::NodeDiskPressure
        ),
        "a zero total is a division, not a full disk"
    );
}

/// Go: `TestOfflineAgentDiskReadingIsNotReported`
#[test]
fn offline_agent_disk_reading_is_not_reported() {
    let mut snapshot = disk_snapshot(reading(true, 100, 99));
    snapshot.agents[0].status = "offline".to_owned();
    let found = project(&snapshot, &options());
    assert!(!has(&found, Kind::NodeDiskPressure), "{:?}", kinds(&found));
    assert!(
        has(&found, Kind::AgentOffline),
        "the offline agent must still be reported"
    );
}

/// Go: `TestDegradedAgentDiskReadingIsNotReported`
#[test]
fn degraded_agent_disk_reading_is_not_reported() {
    let mut snapshot = disk_snapshot(reading(true, 100, 99));
    snapshot.agents[0].status = "degraded".to_owned();
    let found = project(&snapshot, &options());
    assert!(!has(&found, Kind::NodeDiskPressure), "{:?}", kinds(&found));
    assert!(
        has(&found, Kind::AgentDegraded),
        "the degraded agent must still be reported"
    );
}

/// An unconfigured ladder must not manufacture a cluster-wide alarm.
/// Go: `TestDiskThresholdsUnconfigured`
#[test]
fn disk_thresholds_unconfigured() {
    let mut options = options();
    options.disk_warn_percent = 0;
    options.disk_critical_percent = 0;
    assert!(!has(
        &project(&disk_snapshot(reading(true, 100, 99)), &options),
        Kind::NodeDiskPressure
    ));
}

/// A host running no Swarm has no node record to point at.
/// Go: `TestDiskPressureWithoutNodeRecord`
#[test]
fn disk_pressure_without_node_record() {
    let snapshot = Snapshot {
        agents: vec![agent(TEST_AGENT_ID, "standalone", "online")],
        telemetry: vec![reading(true, 100, 99)],
        ..Snapshot::default()
    };
    let problem = find(&project(&snapshot, &options()), Kind::NodeDiskPressure);
    assert_eq!(
        (problem.target_type.as_str(), problem.target_id.as_str()),
        ("agent", TEST_AGENT_ID)
    );
    assert_eq!(problem.node_id, "");
    assert_eq!(problem.detail, "disk 99% used on /var/lib/docker");
    // Nothing records when the disk crossed the threshold.
    assert_eq!(problem.since, "");
}

/// Past `telemetry.disk.stale_after` a reading raises nothing; at the boundary, and slightly
/// ahead of the controller's clock, it is current.
/// Go: `TestDiskPressureStaleReading`
#[test]
fn disk_pressure_stale_reading() {
    let window = options().disk_stale_after;
    let cases = [
        ("fresh", SignedDuration::from_mins(1), true),
        ("exactly at the window", window, true),
        (
            "one second past the window",
            window + SignedDuration::from_secs(1),
            false,
        ),
        ("long stale", SignedDuration::from_hours(24), false),
        (
            "collected in the future",
            SignedDuration::from_mins(-2),
            true,
        ),
    ];
    for (name, age, reported) in cases {
        let sample = AgentTelemetry {
            collected_at: stamp::rfc3339(now() - age),
            ..reading(true, 100, 99)
        };
        let found = project(&disk_snapshot(sample), &options());
        assert_eq!(has(&found, Kind::NodeDiskPressure), reported, "{name}");
    }
}

/// A reading nobody can date is not known to be current.
/// Go: `TestDiskPressureUndatableReading`
#[test]
fn disk_pressure_undatable_reading() {
    let sample = AgentTelemetry {
        collected_at: "not a time".to_owned(),
        ..reading(true, 100, 99)
    };
    assert!(!has(
        &project(&disk_snapshot(sample), &options()),
        Kind::NodeDiskPressure
    ));
}

/// The percentage rounds as Go's `%.0f` does, half to even (a portgen run of `diskDetail`).
#[test]
fn disk_detail_rounds_as_go() {
    for (percent, want) in [
        (85.5, "disk 86% used"),
        (86.5, "disk 86% used"),
        (99.5, "disk 100% used"),
        (0.5, "disk 0% used"),
    ] {
        assert_eq!(
            crate::problems::disk::detail(percent, ""),
            want,
            "{percent}"
        );
    }
}
