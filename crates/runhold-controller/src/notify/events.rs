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
 *
 */

//! The canonical event names and their severities (`events.go`, notifications.md "Canonical Event
//! Names"). The names are stable API surface: routing config, audit linkage and the payload's
//! `event` field read them.

use std::fmt;

/// A canonical notification event (`EventName`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
#[non_exhaustive]
pub enum EventName {
    /// `digest_refresh.applied`.
    DigestRefreshApplied,
    /// `digest_refresh.skipped`.
    DigestRefreshSkipped,
    /// `digest_refresh.failed`.
    DigestRefreshFailed,
    /// `image_scan.completed`.
    ImageScanCompleted,
    /// `image_scan.failed`.
    ImageScanFailed,
    /// `image_check.stale`: no successful registry check within the staleness threshold.
    ImageCheckStale,
    /// `release.major_available`.
    ReleaseMajorAvailable,
    /// `release.minor_patch_available`.
    ReleaseMinorPatchAvailable,
    /// `prune.completed`.
    PruneCompleted,
    /// `prune.threshold_exceeded`.
    PruneThresholdExceeded,
    /// `prune.failed`.
    PruneFailed,
    /// `service.update_failed`: Docker paused a rollout.
    ServiceUpdateFailed,
    /// `service.rolled_back`: Docker finished rolling a service back.
    ServiceRolledBack,
    /// `agent.offline`.
    AgentOffline,
    /// `node.unhealthy`.
    NodeUnhealthy,
}

/// Every canonical event, in notifications.md's order (`EventNames`).
pub const EVENT_NAMES: [EventName; 15] = [
    EventName::DigestRefreshApplied,
    EventName::DigestRefreshSkipped,
    EventName::DigestRefreshFailed,
    EventName::ImageScanCompleted,
    EventName::ImageScanFailed,
    EventName::ImageCheckStale,
    EventName::ReleaseMajorAvailable,
    EventName::ReleaseMinorPatchAvailable,
    EventName::PruneCompleted,
    EventName::PruneThresholdExceeded,
    EventName::PruneFailed,
    EventName::ServiceUpdateFailed,
    EventName::ServiceRolledBack,
    EventName::AgentOffline,
    EventName::NodeUnhealthy,
];

impl EventName {
    /// The canonical name.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::DigestRefreshApplied => "digest_refresh.applied",
            Self::DigestRefreshSkipped => "digest_refresh.skipped",
            Self::DigestRefreshFailed => "digest_refresh.failed",
            Self::ImageScanCompleted => "image_scan.completed",
            Self::ImageScanFailed => "image_scan.failed",
            Self::ImageCheckStale => "image_check.stale",
            Self::ReleaseMajorAvailable => "release.major_available",
            Self::ReleaseMinorPatchAvailable => "release.minor_patch_available",
            Self::PruneCompleted => "prune.completed",
            Self::PruneThresholdExceeded => "prune.threshold_exceeded",
            Self::PruneFailed => "prune.failed",
            Self::ServiceUpdateFailed => "service.update_failed",
            Self::ServiceRolledBack => "service.rolled_back",
            Self::AgentOffline => "agent.offline",
            Self::NodeUnhealthy => "node.unhealthy",
        }
    }

    /// Whether only a route that names this event receives it (`RequiresExplicitRoute`): a
    /// release is informational and repeats, so a severity-only or resource-type-only route never
    /// catches one by accident.
    #[must_use]
    pub const fn requires_explicit_route(self) -> bool {
        matches!(
            self,
            Self::ReleaseMajorAvailable | Self::ReleaseMinorPatchAvailable
        )
    }

    /// Whether the event has a runtime emitter in this release (`Emitted`); every one does since
    /// release detection landed.
    #[must_use]
    pub const fn emitted(self) -> bool {
        true
    }

    /// The event's routing severity (`DefaultSeverity`); it is not configurable per route.
    #[must_use]
    pub const fn default_severity(self) -> Severity {
        match self {
            Self::DigestRefreshFailed
            | Self::ImageScanFailed
            | Self::PruneFailed
            | Self::ServiceUpdateFailed => Severity::Critical,
            Self::ImageCheckStale
            | Self::PruneThresholdExceeded
            | Self::AgentOffline
            | Self::NodeUnhealthy
            | Self::ServiceRolledBack => Severity::Warning,
            Self::DigestRefreshApplied
            | Self::DigestRefreshSkipped
            | Self::ImageScanCompleted
            | Self::ReleaseMajorAvailable
            | Self::ReleaseMinorPatchAvailable
            | Self::PruneCompleted => Severity::Info,
        }
    }
}

impl fmt::Display for EventName {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

/// A notification's routing class (`Severity`, `notifications.routes[].match.severity`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Severity {
    /// `info`.
    Info,
    /// `warning`.
    Warning,
    /// `critical`.
    Critical,
}

impl Severity {
    /// The configuration's spelling.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Info => "info",
            Self::Warning => "warning",
            Self::Critical => "critical",
        }
    }
}

impl fmt::Display for Severity {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

#[cfg(test)]
mod tests;
