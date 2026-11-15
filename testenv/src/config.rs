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
 * Adapted from swarm-scheduler-exporter/testenv/src/config.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! What this suite passes testenv-core: the envid's length, label and resource-name prefix, the
//! labels that record a run's owner and whether a failed run kept it, what a run leaves on the
//! host daemon, and the variable that sets the sweep's stale-after window. They are Go's
//! (`internal/testenv/{envid,owner,sweep}.go`), so a leak of either suite is found by the other's
//! sweep and by `make sweep-test-leaks`. Free of the Docker SDK and of the `integration` feature,
//! so the test that pins them runs in a plain `cargo test`.

use testenv_core::envid::EnvIds;
use testenv_core::sweep_rules::{Labels, Resources};

/// Four random bytes (eight hex characters) under `runhold.it.envid`, and resources named
/// `runhold-it-<envid>-<base>`, as Go's `GenerateEnvID` and `ResourceName`.
pub const ENV_IDS: EnvIds = EnvIds {
    bytes: 4,
    label: "runhold.it.envid",
    prefix: "runhold-it",
};

/// The envid label, then `<hostname>:<pid>` of the test process that created the resource and
/// when the environment came up (RFC 3339), as Go writes them, and the owner's PID namespace
/// (`pid:[4026531836]`), which Go does not write. A Go environment therefore carries no
/// namespace, and testenv-core's sweep keeps it ("another or unknown PID namespace"): a Go leak
/// waits for Go's sweep or `make sweep-test-leaks`, never removed on a guess.
pub const LABELS: Labels = Labels {
    env_id: ENV_IDS.label,
    owner: "runhold.it.owner",
    started: "runhold.it.started",
    pid_namespace: "runhold.it.pidns",
};

/// `true` on every resource of a run brought up with [`crate::ENV_KEEP_ON_FAILURE`], as Go's
/// `LabelKeep`: the sweep never removes such an environment, `make sweep-test-leaks` does.
pub const KEEP_LABEL: &str = "runhold.it.keep";

/// The value [`KEEP_LABEL`] carries when set.
pub const KEEP_VALUE: &str = "true";

/// A run leaves containers, with their anonymous `/var/lib/docker` volumes, and networks. Go
/// removes the containers without their volumes; removing them too leaves nothing of a run.
pub const RESOURCES: Resources = Resources {
    remove_volumes: true,
    networks: true,
    images: false,
};

/// Overrides how old an abandoned environment must be before the sweep removes it (an hour,
/// testenv-core's `DEFAULT_STALE_AFTER`), as Go's `EnvStaleAfter`.
pub const ENV_STALE_AFTER: &str = "RUNHOLD_TEST_STALE_AFTER";

/// A shell command that removes every container (with its volumes) and network of the run
/// `env_id` from the host.
#[must_use]
pub fn cleanup_command(env_id: &str) -> String {
    RESOURCES.cleanup_command(&ENV_IDS.cli_filter(env_id))
}

#[cfg(test)]
mod tests {
    use super::{ENV_IDS, ENV_STALE_AFTER, KEEP_LABEL, KEEP_VALUE, LABELS, cleanup_command};

    /// The names and labels are Go's, so `make sweep-test-leaks` (which selects
    /// `label=runhold.it.envid`) and Go's sweep find a Rust run's resources, and the cleanup
    /// command removes exactly one run.
    #[test]
    fn names_and_labels_are_go_s() {
        let id = ENV_IDS.generate().unwrap();
        assert_eq!(id.len(), 8, "{id}");
        assert!(id.chars().all(|digit| digit.is_ascii_hexdigit()), "{id}");
        assert_eq!(
            ENV_IDS.resource_name("1a2b3c4d", "manager-0"),
            "runhold-it-1a2b3c4d-manager-0"
        );
        assert_eq!(
            ENV_IDS.label_filter("1a2b3c4d"),
            "runhold.it.envid=1a2b3c4d"
        );
        assert_eq!(
            [
                LABELS.env_id,
                LABELS.owner,
                LABELS.started,
                LABELS.pid_namespace,
                KEEP_LABEL,
                KEEP_VALUE,
            ],
            [
                "runhold.it.envid",
                "runhold.it.owner",
                "runhold.it.started",
                "runhold.it.pidns",
                "runhold.it.keep",
                "true",
            ]
        );
        assert_eq!(ENV_STALE_AFTER, "RUNHOLD_TEST_STALE_AFTER");
        assert_eq!(
            cleanup_command("1a2b3c4d"),
            "docker ps -aq --filter label=runhold.it.envid=1a2b3c4d | xargs -r docker rm -fv; \
             docker network ls -q --filter label=runhold.it.envid=1a2b3c4d | xargs -r docker \
             network rm"
        );
    }
}
