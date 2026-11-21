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

//! Whether Runhold supports removing a resource at all (`internal/removal`), a different question
//! from whether anything uses it: an unused `global`-scope or plugin-driver resource is safe to
//! remove from Docker's side and still not removable through Runhold.
//!
//! The policy is an allowlist: a driver or a scope Runhold has not reasoned about is refused, never
//! removed on the assumption that it behaves like the known ones. The controller's API answers
//! with these verdicts, and the agent's removals re-check them against the live object before
//! acting; both binaries ask this one module.

use crate::go_text::quote;

/// Docker's `local` scope.
pub const SCOPE_LOCAL: &str = "local";
/// Docker's `swarm` scope.
pub const SCOPE_SWARM: &str = "swarm";
/// Docker's `global` scope.
pub const SCOPE_GLOBAL: &str = "global";

/// Docker's built-in volume driver, spelled as the local scope but of another vocabulary.
const DRIVER_LOCAL: &str = "local";

/// The network drivers whose removal Runhold supports: the built-ins only, since a plugin driver
/// can do anything on removal.
const REMOVABLE_NETWORK_DRIVERS: [&str; 4] = ["bridge", "overlay", "macvlan", "ipvlan"];

/// Docker's predefined networks, which the engine refuses to remove.
const PREDEFINED_NETWORK_NAMES: [&str; 3] = ["bridge", "host", "none"];

/// The bridge Swarm creates on every node for its tasks' outside traffic: a consumer check reads
/// it as unused, and removing it would cut every task on the node off.
const SWARM_GATEWAY_BRIDGE: &str = "docker_gwbridge";

/// One resource's removal-support answer (`removal.Verdict`).
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Verdict {
    /// Runhold supports removing it.
    Eligible,
    /// It does not, with the reason the console shows as it is.
    Blocked(String),
}

impl Verdict {
    /// Whether Runhold supports removing the resource.
    #[must_use]
    pub const fn is_eligible(&self) -> bool {
        matches!(self, Self::Eligible)
    }

    /// Why not, or `None` when it is eligible.
    #[must_use]
    pub fn blocked_reason(&self) -> Option<&str> {
        match self {
            Self::Eligible => None,
            Self::Blocked(reason) => Some(reason),
        }
    }
}

/// Removal support for one network (`removal.Network`), decided by name, then by driver, then by
/// scope: the scope is one of a closed set, where drivers are arbitrary plugin names.
#[must_use]
pub fn network(name: &str, driver: &str, scope: &str, ingress: bool) -> Verdict {
    if PREDEFINED_NETWORK_NAMES.contains(&name) {
        return Verdict::Blocked(format!(
            "{} is one of Docker's predefined networks and cannot be removed",
            quote(name)
        ));
    }
    if ingress {
        return Verdict::Blocked(
            "the Swarm ingress network is managed by Docker and is not removable through Runhold"
                .to_owned(),
        );
    }
    if name == SWARM_GATEWAY_BRIDGE {
        return Verdict::Blocked(format!(
            "{} is the Swarm gateway bridge, managed by Docker, and is not removable through \
             Runhold",
            quote(name)
        ));
    }
    if !REMOVABLE_NETWORK_DRIVERS.contains(&driver) {
        return Verdict::Blocked(format!(
            "network driver {} is not one Runhold supports removing (bridge, overlay, macvlan, \
             ipvlan)",
            quote(driver)
        ));
    }
    if scope != SCOPE_LOCAL && scope != SCOPE_SWARM {
        return Verdict::Blocked(format!(
            "networks of scope {} are not removable through Runhold",
            quote(scope)
        ));
    }
    Verdict::Eligible
}

/// Removal support for one volume (`removal.Volume`): the `local` driver at `local` scope only,
/// since a plugin's volume may live in storage whose lifecycle the plugin owns.
#[must_use]
pub fn volume(driver: &str, scope: &str) -> Verdict {
    if driver != DRIVER_LOCAL {
        return Verdict::Blocked(format!(
            "volume driver {} is not one Runhold supports removing (local only)",
            quote(driver)
        ));
    }
    if scope != SCOPE_LOCAL {
        return Verdict::Blocked(format!(
            "volumes of scope {} are not removable through Runhold",
            quote(scope)
        ));
    }
    Verdict::Eligible
}

/// Removal support for a Swarm config or secret (`removal.SwarmObject`): always eligible, asked
/// here so every caller asks one place rather than assuming it.
#[must_use]
pub const fn swarm_object() -> Verdict {
    Verdict::Eligible
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Go: `TestNetwork`
    #[test]
    fn network_verdicts() {
        for (case, name, driver, scope, ingress, want) in [
            (
                "user overlay network",
                "app_backend",
                "overlay",
                "swarm",
                false,
                None,
            ),
            (
                "user bridge network",
                "app_default",
                "bridge",
                "local",
                false,
                None,
            ),
            ("macvlan", "lan0", "macvlan", "local", false, None),
            ("ipvlan", "lan1", "ipvlan", "local", false, None),
            (
                "plugin driver",
                "weave0",
                "weaveworks/net-plugin",
                "local",
                false,
                Some(
                    "network driver \"weaveworks/net-plugin\" is not one Runhold supports \
                     removing (bridge, overlay, macvlan, ipvlan)",
                ),
            ),
            (
                "predefined bridge",
                "bridge",
                "bridge",
                "local",
                false,
                Some("\"bridge\" is one of Docker's predefined networks and cannot be removed"),
            ),
            (
                "predefined host",
                "host",
                "host",
                "local",
                false,
                Some("\"host\" is one of Docker's predefined networks and cannot be removed"),
            ),
            (
                "predefined none",
                "none",
                "null",
                "local",
                false,
                Some("\"none\" is one of Docker's predefined networks and cannot be removed"),
            ),
            (
                "ingress",
                "ingress",
                "overlay",
                "swarm",
                true,
                Some(
                    "the Swarm ingress network is managed by Docker and is not removable through \
                     Runhold",
                ),
            ),
            (
                "swarm gateway bridge",
                "docker_gwbridge",
                "bridge",
                "local",
                false,
                Some(
                    "\"docker_gwbridge\" is the Swarm gateway bridge, managed by Docker, and is \
                     not removable through Runhold",
                ),
            ),
            (
                "global scope",
                "spanning",
                "overlay",
                "global",
                false,
                Some("networks of scope \"global\" are not removable through Runhold"),
            ),
            (
                "unknown scope",
                "odd",
                "bridge",
                "somethingelse",
                false,
                Some("networks of scope \"somethingelse\" are not removable through Runhold"),
            ),
        ] {
            let got = network(name, driver, scope, ingress);
            assert_eq!(got.blocked_reason(), want, "{case}");
            assert_eq!(got.is_eligible(), want.is_none(), "{case}");
        }
    }

    /// Go: `TestVolume`
    #[test]
    fn volume_verdicts() {
        for (case, driver, scope, want) in [
            ("local driver, local scope", "local", "local", None),
            (
                "plugin driver",
                "rexray/ebs",
                "local",
                Some(
                    "volume driver \"rexray/ebs\" is not one Runhold supports removing (local \
                     only)",
                ),
            ),
            (
                "global scope",
                "local",
                "global",
                Some("volumes of scope \"global\" are not removable through Runhold"),
            ),
        ] {
            let got = volume(driver, scope);
            assert_eq!(got.blocked_reason(), want, "{case}");
            assert_eq!(got.is_eligible(), want.is_none(), "{case}");
        }
    }

    /// Go: `TestSwarmObject`
    #[test]
    fn swarm_objects_are_eligible() {
        assert_eq!(swarm_object(), Verdict::Eligible);
        assert_eq!(swarm_object().blocked_reason(), None);
    }
}
