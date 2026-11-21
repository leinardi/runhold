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

//! The one reading of a container's state (`internal/containerstate`) that the workloads list,
//! the containers list and the problems feed share: Docker's raw `exited` means a clean finish, a
//! deliberate stop, a task Swarm replaced or a crash, and reading it per surface is how a card and
//! its detail page came to disagree.

use crate::db::repo::containers::Container;

#[cfg(test)]
mod tests;

/// What a container's state means (`containerstate.Reading`), in the vocabulary the console's
/// status badge renders.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Reading {
    /// Running.
    Running,
    /// Restarting.
    Restarting,
    /// Paused.
    Paused,
    /// Created and not started yet.
    Pending,
    /// Exited cleanly.
    Complete,
    /// Stopped the way `docker stop` stops one.
    Stopped,
    /// A Swarm task Swarm shut down to replace it.
    Replaced,
    /// Anything else, unknown included: unknown is not success.
    Failed,
}

impl Reading {
    /// The text the console renders.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Running => "running",
            Self::Restarting => "restarting",
            Self::Paused => "paused",
            Self::Pending => "pending",
            Self::Complete => "complete",
            Self::Stopped => "stopped",
            Self::Replaced => "replaced",
            Self::Failed => "failed",
        }
    }
}

impl std::fmt::Display for Reading {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.write_str(self.as_str())
    }
}

const STATUS_RUNNING: &str = "running";
const STATUS_RESTARTING: &str = "restarting";
const STATUS_PAUSED: &str = "paused";
const STATUS_CREATED: &str = "created";
const STATUS_DEAD: &str = "dead";

/// A healthy health check (`HealthHealthy`).
pub const HEALTH_HEALTHY: &str = "healthy";
/// A health check still starting (`HealthStarting`).
pub const HEALTH_STARTING: &str = "starting";
/// A failing health check (`HealthUnhealthy`).
pub const HEALTH_UNHEALTHY: &str = "unhealthy";

const TASK_FAILED: &str = "failed";
const TASK_REJECTED: &str = "rejected";
const TASK_SHUTDOWN: &str = "shutdown";

/// The exit code of a process ended by SIGKILL, which is how `docker stop` ends one that ignores
/// SIGTERM.
const EXIT_SIGKILL: i64 = 137;
/// The exit code of a process ended by SIGTERM.
const EXIT_SIGTERM: i64 = 143;

/// Reads a container's state with its Swarm task's current and desired state, empty when it has
/// none (`Classify`).
///
/// The order is fixed, and a failure outranks every neutral reading: an OOM kill or a failed task
/// is failed whatever the exit code says, since Swarm's own replacement of a failed task also ends
/// in shutdown and a SIGKILL. Only then is a clean exit complete, a task Swarm shut down replaced,
/// and a SIGKILL or SIGTERM with nothing else to explain it a deliberate stop.
#[must_use]
pub fn classify(container: &Container, task_state: &str, task_desired: &str) -> Reading {
    match container.status.as_str() {
        STATUS_RUNNING => return Reading::Running,
        STATUS_RESTARTING => return Reading::Restarting,
        STATUS_PAUSED => return Reading::Paused,
        STATUS_CREATED if !start_failed(container) => return Reading::Pending,
        _ => {}
    }
    classify_ended(container, task_state, task_desired)
}

fn classify_ended(container: &Container, task_state: &str, task_desired: &str) -> Reading {
    if container.status == STATUS_DEAD || start_failed(container) {
        return Reading::Failed;
    }
    if container.oom_killed.is_some_and(|killed| killed != 0) {
        return Reading::Failed;
    }
    if task_state == TASK_FAILED || task_state == TASK_REJECTED {
        return Reading::Failed;
    }
    if container.exit_code == Some(0) {
        return Reading::Complete;
    }
    if task_desired == TASK_SHUTDOWN && task_state == TASK_SHUTDOWN {
        return Reading::Replaced;
    }
    if deliberate_stop(container) {
        return Reading::Stopped;
    }
    Reading::Failed
}

/// Whether the container ended the way `docker stop` ends one, with no Engine error to say
/// something else killed it (`deliberateStop`).
fn deliberate_stop(container: &Container) -> bool {
    if container
        .error
        .as_deref()
        .is_some_and(|error| !error.is_empty())
    {
        return false;
    }
    matches!(container.exit_code, Some(EXIT_SIGKILL | EXIT_SIGTERM))
}

/// Whether a created container never ran because its start failed (`StartFailed`): Docker leaves
/// it in `created` with the reason in its error, and a non-zero exit code when the runtime got as
/// far as the process. An unknown code or error says nothing either way.
#[must_use]
pub fn start_failed(container: &Container) -> bool {
    if container.status != STATUS_CREATED {
        return false;
    }
    container
        .error
        .as_deref()
        .is_some_and(|error| !error.is_empty())
        || container.exit_code.is_some_and(|code| code != 0)
}

/// Whether the engine is running the container now (`Live`), which is what makes its health
/// verdict and its restart counter say something about now: Docker keeps a stopped container's
/// last verdict, and a restart total stops moving when the container does.
#[must_use]
pub fn live(status: &str) -> bool {
    status == STATUS_RUNNING || status == STATUS_RESTARTING
}

/// Whether a live container's health check is failing (`Unhealthy`); a container that is not
/// live is never unhealthy.
#[must_use]
pub fn unhealthy(container: &Container) -> bool {
    live(&container.status) && container.health_status.as_deref() == Some(HEALTH_UNHEALTHY)
}

/// A live container's health verdict (`LiveHealth`): unhealthy, starting or healthy, and empty
/// when it has no health check or is not live.
#[must_use]
pub fn live_health(container: &Container) -> &str {
    if !live(&container.status) {
        return "";
    }
    container
        .health_status
        .as_deref()
        .filter(|health| matches!(*health, HEALTH_UNHEALTHY | HEALTH_STARTING | HEALTH_HEALTHY))
        .unwrap_or_default()
}

/// The worse of two verdicts (`WorseHealth`): unhealthy, then starting, then healthy, then none,
/// so a workload's health is that of its least healthy live instance.
#[must_use]
pub fn worse_health<'health>(current: &'health str, next: &'health str) -> &'health str {
    if health_rank(next) > health_rank(current) {
        next
    } else {
        current
    }
}

fn health_rank(health: &str) -> u8 {
    match health {
        HEALTH_UNHEALTHY => 3,
        HEALTH_STARTING => 2,
        HEALTH_HEALTHY => 1,
        _ => 0,
    }
}
