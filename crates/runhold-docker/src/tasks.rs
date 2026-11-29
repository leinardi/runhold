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

//! Swarm tasks (`internal/dockerclient/tasks.go`).

use runhold_protocol::go_json::GoTime;
use serde::Deserialize;

use crate::client::{Client, ObjectVersion, rfc3339, swarm_time};
use crate::context::CallContext;
use crate::error::Error;

/// One Swarm task's facts (`TaskInfo`). Manager-only.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct TaskInfo {
    /// The task's ID.
    pub task_id: String,
    /// Its service.
    pub service_id: String,
    /// The node it is placed on.
    pub node_id: String,
    /// Its slot; 0 for a global service's task.
    pub slot: i64,
    /// The image reference without its digest.
    pub image_ref: String,
    /// The digest the reference was pinned to, empty for none.
    pub image_digest: String,
    /// The state it is in.
    pub current_state: String,
    /// The state Swarm wants it in.
    pub desired_state: String,
    /// Why it failed, as Swarm says.
    pub error: String,
    /// The container's exit code, once the task has ended.
    pub exit_code: Option<i64>,
    /// Its container's ID.
    pub container_id: String,
    /// When this was read, RFC 3339 UTC.
    pub collected_at: String,
    /// When it was created, RFC 3339 UTC; empty for unknown.
    pub created_at: String,
    /// When it started, RFC 3339 UTC; empty for unknown.
    pub started_at: String,
    /// When it ended, RFC 3339 UTC; empty for unknown.
    pub finished_at: String,
    /// Swarm's raft object version.
    pub version: i64,
}

/// `GET /tasks` items, the fields read, as moby's `swarm.Task`.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct Task {
    #[serde(rename = "ID")]
    pub(crate) id: String,
    version: ObjectVersion,
    created_at: GoTime,
    spec: TaskSpec,
    #[serde(rename = "ServiceID")]
    pub(crate) service_id: String,
    pub(crate) slot: i64,
    #[serde(rename = "NodeID")]
    pub(crate) node_id: String,
    status: TaskStatus,
    desired_state: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct TaskSpec {
    container_spec: Option<ContainerSpec>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ContainerSpec {
    image: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct TaskStatus {
    timestamp: GoTime,
    state: String,
    err: String,
    container_status: Option<ContainerStatus>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ContainerStatus {
    #[serde(rename = "ContainerID")]
    container_id: String,
    exit_code: i64,
}

impl Client {
    /// Every Swarm task (`ListTasks`). Manager-only.
    ///
    /// # Errors
    ///
    /// When the list fails (`task list: …`).
    pub async fn list_tasks(&self, cx: &CallContext) -> Result<Vec<TaskInfo>, Error> {
        let tasks = self
            .get::<Option<Vec<Task>>>(cx, "task list", "/tasks", "")
            .await?
            .unwrap_or_default();
        let now = rfc3339(self.now());
        Ok(tasks
            .iter()
            .map(|task| task_info_from_swarm(task, &now))
            .collect())
    }
}

fn task_info_from_swarm(task: &Task, collected_at: &str) -> TaskInfo {
    let (image_ref, image_digest) = resolve_task_image(task);
    let terminal = is_terminal_task_state(&task.status.state);
    let (exit_code, container_id) =
        task.status
            .container_status
            .as_ref()
            .map_or((None, String::new()), |status| {
                // Swarm reports a zero exit code beside a container that still runs; only an ended
                // task has one.
                (
                    terminal.then_some(status.exit_code),
                    status.container_id.clone(),
                )
            });
    let stamp = || (!task.status.timestamp.is_zero()).then(|| swarm_time(&task.status.timestamp));
    // The timestamp is when the task entered its current state, so it is a start only on a
    // snapshot taken while the task ran as Swarm wanted. A task that ran and ended between two
    // snapshots, a short job's above all, is never seen running and so has no start (QA-160): its
    // finish is not one.
    let started_at = if ran_as_asked(task) { stamp() } else { None };
    let finished_at = if terminal { stamp() } else { None };
    TaskInfo {
        task_id: task.id.clone(),
        service_id: task.service_id.clone(),
        node_id: task.node_id.clone(),
        slot: task.slot,
        image_ref,
        image_digest,
        current_state: task.status.state.clone(),
        desired_state: task.desired_state.clone(),
        error: task.status.err.clone(),
        exit_code,
        container_id,
        collected_at: collected_at.to_owned(),
        created_at: if task.created_at.is_zero() {
            String::new()
        } else {
            swarm_time(&task.created_at)
        },
        started_at: started_at.unwrap_or_default(),
        finished_at: finished_at.unwrap_or_default(),
        version: task.version.as_i64(),
    }
}

/// Whether the task runs with Swarm still wanting it to: desired running, or complete for a job's
/// task (`ranAsAsked`).
fn ran_as_asked(task: &Task) -> bool {
    task.status.state == "running"
        && (task.desired_state == "running" || task.desired_state == "complete")
}

/// Whether a task in `state` has ended and will not run again (`isTerminalTaskState`).
fn is_terminal_task_state(state: &str) -> bool {
    matches!(
        state,
        "complete" | "failed" | "shutdown" | "rejected" | "orphaned" | "remove"
    )
}

/// The task's image reference and the digest it was pinned to, split at the first `@`.
fn resolve_task_image(task: &Task) -> (String, String) {
    let Some(spec) = &task.spec.container_spec else {
        return (String::new(), String::new());
    };
    spec.image.split_once('@').map_or_else(
        || (spec.image.clone(), String::new()),
        |(reference, digest)| (reference.to_owned(), digest.to_owned()),
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    fn task(value: &serde_json::Value) -> Task {
        serde_json::from_value(value.clone()).unwrap()
    }

    /// Go: `TestTaskInfoFromSwarm_ExitCodeOnlyOnceTheTaskEnded`
    #[test]
    fn task_info_from_swarm_exit_code_only_once_the_task_ended() {
        let cases = [
            ("running", 0, None),
            ("starting", 0, None),
            ("preparing", 0, None),
            ("complete", 0, Some(0)),
            ("failed", 3, Some(3)),
            ("shutdown", 137, Some(137)),
            ("rejected", 0, Some(0)),
        ];
        for (state, exit_code, want) in cases {
            let info = task_info_from_swarm(
                &task(&serde_json::json!({
                    "ID": "task-1",
                    "Status": {
                        "State": state,
                        "Timestamp": "2026-10-23T12:00:00Z",
                        "ContainerStatus": {"ContainerID": "ctr-1", "ExitCode": exit_code},
                    },
                })),
                "2026-10-23T12:00:00Z",
            );
            assert_eq!(info.container_id, "ctr-1", "{state}");
            assert_eq!(info.exit_code, want, "{state}");
            assert_eq!(!info.finished_at.is_empty(), want.is_some(), "{state}");
        }
    }

    /// Go: `TestTaskInfoFromSwarm_StartOnlyWhileRunningAsAsked`
    #[test]
    fn task_info_from_swarm_start_only_while_running_as_asked() {
        let cases = [
            (
                "service task running as desired",
                "running",
                "running",
                1,
                true,
            ),
            (
                "replicated-job task running to completion",
                "running",
                "complete",
                1,
                true,
            ),
            (
                "global-job task running to completion",
                "running",
                "complete",
                0,
                true,
            ),
            (
                "running task told to shut down",
                "running",
                "shutdown",
                0,
                false,
            ),
            (
                "running task with desired remove",
                "running",
                "remove",
                0,
                false,
            ),
            ("task still preparing", "preparing", "running", 0, false),
            ("rejected task", "rejected", "shutdown", 0, false),
        ];
        for (name, state, desired, slot, want_start) in cases {
            let info = task_info_from_swarm(
                &task(&serde_json::json!({
                    "ID": "task-1",
                    "Slot": slot,
                    "NodeID": "node-1",
                    "DesiredState": desired,
                    "Status": {"State": state, "Timestamp": "2026-10-23T12:00:00Z"},
                })),
                "2026-10-23T12:00:00Z",
            );
            assert_eq!(!info.started_at.is_empty(), want_start, "{name}");
        }
    }
}
