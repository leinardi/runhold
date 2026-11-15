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
 * Adapted from swarm-scheduler-exporter/testenv/src/cluster.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! The cluster's types: what is asked for ([`Spec`]), and what [`crate::up`] returns
//! ([`Cluster`], made of [`Node`]s). The variables are Go's (`internal/testenv/provider.go`,
//! `dind.go`), so `make rust-test-integration` takes the same settings as `make
//! go-test-integration`.

use std::collections::HashMap;
use std::io::{self, Write as _};
use std::num::IntErrorKind;

use bollard::Docker;
use jiff::Timestamp;
use testenv_core::redact::Logger;
use testenv_core::sweep_rules::Owner;

use crate::Error;
use crate::config::{ENV_IDS, KEEP_LABEL, KEEP_VALUE, LABELS};

/// Overrides the pinned docker:dind image used for every node.
pub const ENV_DIND_IMAGE: &str = "RUNHOLD_TEST_DIND_IMAGE";
/// The number of manager nodes: only `1` is accepted, as the harness brings up one manager.
pub const ENV_MANAGERS: &str = "RUNHOLD_TEST_MANAGERS";
/// Overrides the number of worker nodes (default 2).
pub const ENV_WORKERS: &str = "RUNHOLD_TEST_WORKERS";
/// `true` keeps the cluster when bring-up or a test fails, for debugging, and labels every
/// resource [`KEEP_LABEL`] so no sweep removes it.
pub const ENV_KEEP_ON_FAILURE: &str = "RUNHOLD_TEST_KEEP_ON_FAILURE";

const DEFAULT_WORKER_COUNT: usize = 2;

/// The docker:dind image every node runs unless [`ENV_DIND_IMAGE`] says otherwise: Go's
/// `defaultDinDImage`.
pub(crate) const DEFAULT_DIND_IMAGE: &str = "docker:27.5-dind";

/// The harness's log on stderr: one line per record, led by the time in UTC.
#[must_use]
pub fn new_logger() -> Logger {
    Logger::new(|line| {
        let _ = writeln!(io::stderr().lock(), "time={} {line}", Timestamp::now());
    })
}

/// The Swarm role a node was given.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum NodeRole {
    /// The Swarm manager.
    Manager,
    /// A Swarm worker.
    Worker,
}

/// Whether a failed run leaves its environment in place.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OnFailure {
    /// Remove everything, as a passing run does.
    Remove,
    /// Keep it for debugging, labelled [`KEEP_LABEL`].
    Keep,
}

/// The requested topology and runtime settings of a test cluster.
#[derive(Debug, Clone)]
pub struct Spec {
    /// Namespaces every resource of the run; [`spec_from_env`] generates one.
    pub env_id: String,
    /// The docker:dind image every node runs.
    pub dind_image: String,
    /// The number of worker nodes; there is always exactly one manager.
    pub workers: usize,
    /// What a failed bring-up or a failed run leaves.
    pub on_failure: OnFailure,
    /// Receives the harness's progress.
    pub logger: Logger,
}

impl Spec {
    /// Whether a failure keeps the environment.
    #[must_use]
    pub fn keeps_on_failure(&self) -> bool {
        self.on_failure == OnFailure::Keep
    }
}

/// A Spec built from the `RUNHOLD_TEST_*` variables `getenv` returns, with a freshly generated
/// envid.
///
/// # Errors
///
/// A manager count other than 1, a worker count that is not a non-negative integer, a
/// keep-on-failure value other than `true` or `false`, or no random source for the envid.
pub fn spec_from_env(getenv: impl Fn(&str) -> Option<String>) -> Result<Spec, Error> {
    let get = |key: &str| getenv(key).unwrap_or_default();

    let managers = get(ENV_MANAGERS);
    if !managers.is_empty() && managers != "1" {
        return Err(Error::new(format!(
            "{ENV_MANAGERS}={managers:?}: the harness brings up exactly one manager; unset it or \
             set it to 1"
        )));
    }

    let mut workers = DEFAULT_WORKER_COUNT;
    let raw_workers = get(ENV_WORKERS);
    if !raw_workers.is_empty() {
        let parsed: i64 = raw_workers
            .parse()
            .map_err(|error: std::num::ParseIntError| {
                let overflow = matches!(
                    error.kind(),
                    IntErrorKind::PosOverflow | IntErrorKind::NegOverflow
                );
                let reason = if overflow {
                    "value out of range"
                } else {
                    "invalid syntax"
                };
                Error::new(format!(
                    "parse {ENV_WORKERS}: strconv.Atoi: parsing {raw_workers:?}: {reason}"
                ))
            })?;
        workers = usize::try_from(parsed).map_err(|_| {
            Error::new(format!(
                "parse {ENV_WORKERS}={parsed}: worker count must not be negative"
            ))
        })?;
    }

    // Go keeps only on exactly `true` and reads anything else as false; a typo here would
    // silently remove the environment a failed run was asked to keep, so it is refused instead.
    let on_failure = match get(ENV_KEEP_ON_FAILURE).as_str() {
        "" | "false" => OnFailure::Remove,
        "true" => OnFailure::Keep,
        other => {
            return Err(Error::new(format!(
                "{ENV_KEEP_ON_FAILURE}={other:?}: must be true or false"
            )));
        }
    };

    let mut dind_image = get(ENV_DIND_IMAGE);
    if dind_image.is_empty() {
        DEFAULT_DIND_IMAGE.clone_into(&mut dind_image);
    }

    Ok(Spec {
        env_id: ENV_IDS.generate()?,
        dind_image,
        workers,
        on_failure,
        logger: new_logger(),
    })
}

/// The labels every resource of a run carries: the envid, the owner and start time testenv-core
/// writes, and [`KEEP_LABEL`] when a failure keeps the run, as Go's `envLabels`.
#[must_use]
pub fn run_labels(spec: &Spec, owner: &Owner, started_at: Timestamp) -> HashMap<String, String> {
    let mut labels = LABELS.run_labels(&spec.env_id, owner, started_at);
    if spec.keeps_on_failure() {
        labels.insert(KEEP_LABEL.to_owned(), KEEP_VALUE.to_owned());
    }
    labels
}

/// One member of the cluster.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Node {
    /// The `DinD` container name on the host.
    pub name: String,
    /// The `DinD` container ID on the host.
    pub container_id: String,
    /// The container hostname, which Swarm reports as the node hostname and the agent enrolls
    /// with.
    pub hostname: String,
    /// The Swarm role the node was given at bring-up.
    pub role: NodeRole,
    /// The node's ID inside the test Swarm.
    pub swarm_node_id: String,
    /// The `DOCKER_HOST` value that reaches the node's daemon from the host.
    pub docker_host: String,
    /// The node's address on the run's bridge network, which Swarm advertises.
    pub(crate) bridge_ip: String,
}

/// A running test Swarm returned by [`crate::up`]. Callers own it and must call
/// [`Cluster::down`].
#[derive(Debug)]
pub struct Cluster {
    /// What was asked for.
    pub spec: Spec,
    /// The manager, also first in [`Cluster::nodes`].
    pub manager: Node,
    /// The manager first, then the workers in order.
    pub nodes: Vec<Node>,
    /// When bring-up began, the start time its labels carry.
    pub started_at: Timestamp,
    pub(crate) host_client: Docker,
    /// The test process that brought the cluster up, recorded in the owner label.
    pub(crate) owner: Owner,
}

impl Cluster {
    /// The labels every resource of the cluster carries ([`run_labels`]). Label what a test
    /// creates beside the cluster with them, so `down` removes it even when the test's own
    /// cleanup never runs.
    #[must_use]
    pub fn labels(&self) -> HashMap<String, String> {
        run_labels(&self.spec, &self.owner, self.started_at)
    }

    /// The client of the host daemon the nodes run on.
    #[must_use]
    pub fn host_client(&self) -> &Docker {
        &self.host_client
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;

    use super::{OnFailure, spec_from_env};

    fn from_vars(vars: &[(&str, &str)]) -> Result<super::Spec, String> {
        let vars: HashMap<String, String> = vars
            .iter()
            .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
            .collect();
        spec_from_env(|key| vars.get(key).cloned()).map_err(|error| error.to_string())
    }

    /// The defaults are Go's: two workers, the pinned image, nothing kept.
    #[test]
    fn defaults_are_go_s() {
        let spec = from_vars(&[]).unwrap();
        assert_eq!(spec.workers, 2);
        assert_eq!(spec.dind_image, "docker:27.5-dind");
        assert_eq!(spec.on_failure, OnFailure::Remove);
    }

    /// The variables the make target exports are read; a second manager, a typo in the keep
    /// switch and a negative worker count are refused, naming the variable.
    #[test]
    fn variables_are_read_and_refused() {
        let spec = from_vars(&[
            ("RUNHOLD_TEST_MANAGERS", "1"),
            ("RUNHOLD_TEST_WORKERS", "0"),
            ("RUNHOLD_TEST_KEEP_ON_FAILURE", "true"),
            ("RUNHOLD_TEST_DIND_IMAGE", "docker:28-dind"),
        ])
        .unwrap();
        assert_eq!(spec.workers, 0);
        assert_eq!(spec.on_failure, OnFailure::Keep);
        assert_eq!(spec.dind_image, "docker:28-dind");
        for (key, value) in [
            ("RUNHOLD_TEST_MANAGERS", "3"),
            ("RUNHOLD_TEST_KEEP_ON_FAILURE", "1"),
            ("RUNHOLD_TEST_WORKERS", "-1"),
            ("RUNHOLD_TEST_WORKERS", "two"),
        ] {
            let error = from_vars(&[(key, value)]).unwrap_err();
            assert!(error.contains(key), "{key}={value}: {error}");
        }
    }
}
