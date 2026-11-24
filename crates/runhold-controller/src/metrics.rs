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

//! The controller's metric calls (`internal/metrics`). M4 makes the calls M4's code makes, at the
//! places Go makes them, through [`Recorder`]; the implementation is [`Noop`] until M5 plugs in
//! the real Prometheus families (docs/rust-port.md, decision 10 of the M4 plan). Keeping the call
//! sites from the start means M5 only adds families, never hunts for where to count.

use jiff::Timestamp;

/// The metric calls of the agent hub, the dispatcher, the terminal manager and the image checks.
pub trait Recorder: Send + Sync + std::fmt::Debug {
    /// `SetAgentConnected`: the agent's session went up or down.
    fn set_agent_connected(&self, agent_id: &str, connected: bool);
    /// `SetAgentLastSeen`: a heartbeat arrived.
    fn set_agent_last_seen(&self, agent_id: &str, seen_at: Timestamp);
    /// `RecordServiceRestart`: a service restart was dispatched and succeeded.
    fn record_service_restart(&self);
    /// `RecordServiceRemoval`: a service removal was dispatched and succeeded.
    fn record_service_removal(&self);
    /// `IncTerminalSessions`: a terminal session started.
    fn inc_terminal_sessions(&self);
    /// `DecTerminalSessions`: a terminal session ended.
    fn dec_terminal_sessions(&self);
    /// `RecordImageScan`: one registry image check ran.
    fn record_image_scan(&self);
    /// `RecordReleaseCheck`: release detection answered one image reference.
    fn record_release_check(&self);
    /// `RecordDigestRefresh`: one digest refresh was recorded, `failed` when its outcome needs
    /// attention (the refresh and refresh-failure counters).
    fn record_digest_refresh(&self, failed: bool);
    /// `RecordPruneRun`: one node prune was dispatched (the prune-run and prune-failure counters).
    fn record_prune_run(&self, failed: bool);
    /// `AddPruneReclaimedBytes`: what a real prune freed.
    fn add_prune_reclaimed_bytes(&self, bytes: u64);
    /// `RecordRollbackDetected`: a service update rolled back; called by the notifier.
    fn record_rollback_detected(&self);
}

/// A recorder that records nothing.
#[derive(Debug, Clone, Copy, Default)]
pub struct Noop;

impl Recorder for Noop {
    fn set_agent_connected(&self, _agent_id: &str, _connected: bool) {}

    fn set_agent_last_seen(&self, _agent_id: &str, _seen_at: Timestamp) {}

    fn record_service_restart(&self) {}

    fn record_service_removal(&self) {}

    fn inc_terminal_sessions(&self) {}

    fn dec_terminal_sessions(&self) {}

    fn record_image_scan(&self) {}

    fn record_release_check(&self) {}

    fn record_digest_refresh(&self, _failed: bool) {}

    fn record_prune_run(&self, _failed: bool) {}

    fn add_prune_reclaimed_bytes(&self, _bytes: u64) {}

    fn record_rollback_detected(&self) {}
}
