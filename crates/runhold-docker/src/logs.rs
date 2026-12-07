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

//! What reading a container's or a service's logs back needs to know before it asks: the
//! logging driver (`internal/dockerclient/logs.go`), and the read side of
//! `internal/dockerclient/servicelogs.go`: the service's log target, a task's slot and node, a
//! node's hostname. Service logs are served by a manager's engine only; nothing here writes.

use std::collections::HashMap;

use serde::Deserialize;

use crate::client::Client;
use crate::context::CallContext;
use crate::error::{Error, ErrorKind};

/// The engine's `daemon/logger.ErrReadLogsNotSupported` text: the daemon's own refusal of a read.
pub(crate) const READ_LOGS_NOT_SUPPORTED_TEXT: &str =
    "configured logging driver does not support reading";

/// The engine's built-in drivers that forward logs and cannot read them back themselves, so only
/// the dual-logging cache serves a read of theirs.
const FORWARDING_LOG_DRIVERS: [&str; 8] = [
    "awslogs",
    "etwlogs",
    "fluentd",
    "gcplogs",
    "gelf",
    "logentries",
    "splunk",
    "syslog",
];

/// Whether a log read can succeed, as far as the driver and its options tell. Since Engine 20.10
/// the engine writes a local dual-logging cache, which the API reads back, for every driver that
/// cannot read logs itself, unless its `cache-disabled` option turns that off; `none` keeps
/// nothing at all. A plugin may read its own logs back (Loki's does) whatever the cache, which only
/// the engine knows, so a plugin is left to the read. So is an engine older than dual logging, or a
/// cache disabled daemon-wide: the daemon refuses those itself, and [`driver_refusal`] reads the
/// refusal as the same answer.
fn readable(driver: &str, options: Option<&HashMap<String, String>>) -> bool {
    if driver == "none" {
        return false;
    }
    !(FORWARDING_LOG_DRIVERS.contains(&driver)
        && options
            .and_then(|options| options.get("cache-disabled"))
            .is_some_and(|value| parse_bool(value)))
}

/// Go's `strconv.ParseBool` true spellings, which the daemon reads `cache-disabled` with.
fn parse_bool(value: &str) -> bool {
    matches!(value, "1" | "t" | "T" | "TRUE" | "true" | "True")
}

/// The daemon refusing a read for the logging driver, as [`ErrorKind::LogDriverUnsupported`] with
/// its own words; any other error unchanged.
pub(crate) fn driver_refusal(error: Error) -> Error {
    if error.kind() == ErrorKind::LogDriverUnsupported
        || !error.to_string().contains(READ_LOGS_NOT_SUPPORTED_TEXT)
    {
        return error;
    }
    Error::new(
        ErrorKind::LogDriverUnsupported,
        READ_LOGS_NOT_SUPPORTED_TEXT,
    )
}

/// A container's logging driver, and whether the Engine API reads its output back.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct LogDriver {
    /// The driver's name; empty when the engine sent no host config.
    pub driver: String,
    /// Whether a log read can succeed.
    pub readable: bool,
}

/// What a manager knows about reading a service's logs before it asks (`ServiceLogInfo`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ServiceLogInfo {
    /// The service's explicit logging driver, or empty when each node's daemon default applies.
    pub driver: String,
    /// False only for an explicit driver the Engine cannot read back. With none, each node's own
    /// default applies, which a manager cannot know for a worker: an unreadable node shows up as
    /// an in-band error instead.
    pub readable: bool,
    /// Whether the daemon frames the stream with stdcopy headers.
    pub multiplexed: bool,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ContainerInspect {
    host_config: Option<HostConfig>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct HostConfig {
    log_config: LogConfig,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct LogConfig {
    #[serde(rename = "Type")]
    driver: String,
    config: Option<HashMap<String, String>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct TaskInspect {
    slot: i64,
    #[serde(rename = "NodeID")]
    node_id: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct NodeInspect {
    description: NodeDescription,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct NodeDescription {
    hostname: String,
}

impl Client {
    /// The container's logging driver and whether its output can be read back
    /// (`ContainerLogDriver`). With no host config there is no driver to refuse the read.
    ///
    /// # Errors
    ///
    /// When the inspect fails (`inspect container "<id>": …`).
    pub async fn container_log_driver(
        &self,
        cx: &CallContext,
        container_id: &str,
    ) -> Result<LogDriver, Error> {
        let inspected: ContainerInspect = self
            .inspect(cx, "container", "containers", "/json", container_id)
            .await?;
        Ok(match inspected.host_config {
            None => LogDriver {
                driver: String::new(),
                readable: true,
            },
            Some(host_config) => {
                let LogConfig { driver, config } = host_config.log_config;
                LogDriver {
                    readable: readable(&driver, config.as_ref()),
                    driver,
                }
            }
        })
    }

    /// How the service's logs can be read (`ServiceLogTarget`).
    ///
    /// # Errors
    ///
    /// When the inspect fails (`inspect service "<id>": …`), or
    /// [`ErrorKind::ServiceLogsUnsupported`] for a service with no container.
    pub async fn service_log_target(
        &self,
        cx: &CallContext,
        service_id: &str,
    ) -> Result<ServiceLogInfo, Error> {
        let service: crate::services::Service = self
            .inspect(cx, "service", "services", "", service_id)
            .await?;
        service_log_info(&service.spec.task_template)
    }

    /// The task's replica slot (0 for a global task) and the node it was scheduled on
    /// (`ResolveTask`). The manager's engine still knows replaced tasks, within Swarm's
    /// task-history retention, and their old lines are still in the log.
    ///
    /// # Errors
    ///
    /// When the inspect fails (`inspect task "<id>": …`).
    pub async fn resolve_task(
        &self,
        cx: &CallContext,
        task_id: &str,
    ) -> Result<(i64, String), Error> {
        let task: TaskInspect = self.inspect(cx, "task", "tasks", "", task_id).await?;
        Ok((task.slot.max(0), task.node_id))
    }

    /// The hostname the node reports (`NodeHostname`).
    ///
    /// # Errors
    ///
    /// When the inspect fails (`inspect node "<id>": …`).
    pub async fn node_hostname(&self, cx: &CallContext, node_id: &str) -> Result<String, Error> {
        let node: NodeInspect = self.inspect(cx, "node", "nodes", "", node_id).await?;
        Ok(node.description.hostname)
    }
}

/// `serviceLogInfo`. The daemon multiplexes a service's log stream exactly when the service has
/// no TTY, on every API version (its swarm router hands `WriteLogStream` `!tty` as the mux flag).
fn service_log_info(template: &crate::services::TaskSpec) -> Result<ServiceLogInfo, Error> {
    let Some(spec) = &template.container_spec else {
        return Err(Error::new(
            ErrorKind::ServiceLogsUnsupported,
            "service has no container, so it has no logs to read",
        ));
    };
    let mut info = ServiceLogInfo {
        driver: String::new(),
        readable: true,
        multiplexed: !spec.tty,
    };
    if let Some(driver) = &template.log_driver
        && !driver.name.is_empty()
    {
        info.driver.clone_from(&driver.name);
        info.readable = readable(&driver.name, driver.options.as_ref());
    }
    Ok(info)
}

#[cfg(test)]
mod tests {
    use docker_client::test_util::Reply;
    use serde_json::json;

    use super::*;
    use crate::test_support::Engine;

    const SERVICE_ID: &str = "svcsvcsvcsvcsvcsvcsvcsvc1";
    const TASK_A: &str = "taskaaaaaaaaaaaaaaaaaaaaa";
    const TASK_B: &str = "taskbbbbbbbbbbbbbbbbbbbbb";
    const NODE: &str = "nodenodenodenodenodenode1";

    fn service(template: &serde_json::Value) -> String {
        json!({"ID": SERVICE_ID, "Spec": {"TaskTemplate": template}}).to_string()
    }

    async fn target(
        template: &serde_json::Value,
        env: &[(&str, &str)],
    ) -> Result<ServiceLogInfo, Error> {
        let path = format!("/services/{SERVICE_ID}");
        let body = service(template);
        let engine = Engine::start_with_env(&[(&path, Reply::ok(&body))], env);
        engine
            .client()
            .service_log_target(&engine.cx(), SERVICE_ID)
            .await
    }

    /// Go: `TestServiceLogTarget_Framing`
    #[tokio::test]
    async fn service_log_target_framing() {
        for (version, tty, want) in [
            ("1.41", false, true),
            ("1.42", false, true),
            ("1.41", true, false),
            ("1.42", true, false),
        ] {
            let template = json!({"ContainerSpec": {"TTY": tty}});
            let info = target(&template, &[("DOCKER_API_VERSION", version)])
                .await
                .unwrap();
            assert_eq!(info.multiplexed, want, "api {version} tty {tty}");
        }
    }

    /// Go: `TestServiceLogTarget_NoContainerSpec`
    #[tokio::test]
    async fn service_log_target_no_container_spec() {
        let error = target(&json!({}), &[]).await.unwrap_err();
        assert_eq!(error.kind(), ErrorKind::ServiceLogsUnsupported, "{error}");
    }

    /// Go: `TestServiceLogTarget_Driver`
    #[tokio::test]
    async fn service_log_target_driver() {
        for (name, driver, want_driver, want_readable) in [
            ("node default", None, "", true),
            ("empty name", Some(json!({})), "", true),
            ("readable", Some(json!({"Name": "local"})), "local", true),
            (
                "forwarding only",
                Some(json!({"Name": "none"})),
                "none",
                false,
            ),
            (
                "forwarding, cached",
                Some(json!({"Name": "fluentd", "Options": {"fluentd-address": "x"}})),
                "fluentd",
                true,
            ),
            (
                "forwarding, cache disabled",
                Some(json!({"Name": "gelf", "Options": {"cache-disabled": "1"}})),
                "gelf",
                false,
            ),
        ] {
            let mut template = json!({"ContainerSpec": {}});
            if let Some(driver) = driver {
                template["LogDriver"] = driver;
            }
            let info = target(&template, &[]).await.unwrap();
            assert_eq!(
                (info.driver.as_str(), info.readable),
                (want_driver, want_readable),
                "{name}"
            );
        }
    }

    /// Go: `TestResolveTaskAndNodeHostname_ThroughTheEngine`
    #[tokio::test]
    async fn resolve_task_and_node_hostname_through_the_engine() {
        let task = json!({"ID": TASK_A, "Slot": 2, "NodeID": NODE}).to_string();
        let node = json!({"ID": NODE, "Description": {"Hostname": "manager-1"}}).to_string();
        let task_path = format!("/tasks/{TASK_A}");
        let node_path = format!("/nodes/{NODE}");
        let gone_path = format!("/tasks/{TASK_B}");
        let engine = Engine::start(&[
            (&task_path, Reply::ok(&task)),
            (&node_path, Reply::ok(&node)),
            (&gone_path, Reply::error(404, "no such object")),
        ]);
        let client = engine.client();
        let resolved = client.resolve_task(&engine.cx(), TASK_A).await.unwrap();
        assert_eq!(resolved, (2, NODE.to_owned()));
        let host = client.node_hostname(&engine.cx(), NODE).await.unwrap();
        assert_eq!(host, "manager-1");
        // A task gone past Swarm's history retention is a not-found the attributor falls back on.
        let error = client.resolve_task(&engine.cx(), TASK_B).await.unwrap_err();
        assert!(error.is_not_found(), "{error}");
        assert_eq!(
            error.to_string(),
            format!("inspect task \"{TASK_B}\": Error response from daemon: no such object")
        );
    }

    /// A global task's slot reads 0, as Go's `max(slot, 0)` makes it.
    #[tokio::test]
    async fn a_negative_slot_reads_zero() {
        let task = json!({"ID": TASK_A, "Slot": -1, "NodeID": NODE}).to_string();
        let task_path = format!("/tasks/{TASK_A}");
        let engine = Engine::start(&[(&task_path, Reply::ok(&task))]);
        let resolved = engine
            .client()
            .resolve_task(&engine.cx(), TASK_A)
            .await
            .unwrap();
        assert_eq!(resolved.0, 0);
    }

    /// The daemon's refusal of a read is the driver's answer, in its own words; any other error
    /// passes through.
    #[test]
    fn driver_refusal_reads_the_daemon() {
        let refused = driver_refusal(Error::new(
            ErrorKind::Other,
            format!(
                "container logs \"c1\": Error response from daemon: {READ_LOGS_NOT_SUPPORTED_TEXT}"
            ),
        ));
        assert_eq!(refused.kind(), ErrorKind::LogDriverUnsupported);
        assert_eq!(refused.to_string(), READ_LOGS_NOT_SUPPORTED_TEXT);
        let other = driver_refusal(Error::new(ErrorKind::Other, "connection reset"));
        assert_eq!(other.kind(), ErrorKind::Other);
    }

    #[tokio::test]
    async fn container_log_driver_cases() {
        for (name, body, want_driver, want_readable) in [
            ("no host config", json!({}), "", true),
            (
                "json-file",
                json!({"HostConfig": {"LogConfig": {"Type": "json-file"}}}),
                "json-file",
                true,
            ),
            (
                "journald",
                json!({"HostConfig": {"LogConfig": {"Type": "journald"}}}),
                "journald",
                true,
            ),
            // A forwarding driver still reads back from the engine's dual-logging cache.
            (
                "syslog",
                json!({"HostConfig": {"LogConfig": {"Type": "syslog"}}}),
                "syslog",
                true,
            ),
            (
                "fluentd, null options",
                json!({"HostConfig": {"LogConfig": {"Type": "fluentd", "Config": null}}}),
                "fluentd",
                true,
            ),
            (
                "fluentd, cache kept",
                json!({"HostConfig": {"LogConfig": {"Type": "fluentd", "Config": {"cache-disabled": "false"}}}}),
                "fluentd",
                true,
            ),
            (
                "fluentd, cache disabled",
                json!({"HostConfig": {"LogConfig": {"Type": "fluentd", "Config": {"cache-disabled": "true"}}}}),
                "fluentd",
                false,
            ),
            // The cache is a native driver's own files, so the option changes nothing there.
            (
                "json-file, cache disabled",
                json!({"HostConfig": {"LogConfig": {"Type": "json-file", "Config": {"cache-disabled": "true"}}}}),
                "json-file",
                true,
            ),
            (
                "none",
                json!({"HostConfig": {"LogConfig": {"Type": "none"}}}),
                "none",
                false,
            ),
            // A plugin may read its own logs back whatever the cache: the read answers.
            (
                "plugin, cache disabled",
                json!({"HostConfig": {"LogConfig": {"Type": "loki", "Config": {"cache-disabled": "true"}}}}),
                "loki",
                true,
            ),
        ] {
            let body = body.to_string();
            let engine = Engine::start(&[("/containers/c1/json", Reply::ok(&body))]);
            let got = engine
                .client()
                .container_log_driver(&engine.cx(), "c1")
                .await
                .unwrap();
            assert_eq!(
                (got.driver.as_str(), got.readable),
                (want_driver, want_readable),
                "{name}"
            );
        }
    }
}
