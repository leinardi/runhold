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
 * Adapted from swarm-scheduler-exporter/testenv/src/dind.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! Bring-up, teardown and the sweep, on testenv-core's `DinD` Swarm (`testenv_core::dind`, which
//! was extracted from this file): this crate passes it the suite's names and keep label, the host's
//! client and sweep rules. Checked against Go's `internal/testenv/dind.go`: the same bridge
//! network, privileged nodes with plain TCP on 2375, Swarm init and join, the two readiness
//! phases, and a keep-aware sweep before anything is created. `DinD` only (Go's Multipass
//! provider is not ported) and one manager. Go loads no workload image and creates no overlay
//! network, so neither does this: the nodes pull what a test deploys.

use jiff::Timestamp;
use testenv_core::bollard::Docker;
use testenv_core::context::Context;
use testenv_core::dind::{self, Cluster, IMAGE_TRANSFER_TIMEOUT, Names, Spec};
use testenv_core::host;
use testenv_core::redact::Logger;
use testenv_core::sweep_rules::{
    DEFAULT_STALE_AFTER, Owner, SweepRules, current_owner, stale_after_from_env,
};

use crate::Error;
use crate::cluster::DEFAULT_DIND_IMAGE;
use crate::config::{ENV_IDS, ENV_STALE_AFTER, KEEP_LABEL, LABELS, RESOURCES};

/// The suite's names: its envid, labels, keep label and what a run leaves on the host.
pub const NAMES: Names = Names {
    env_ids: ENV_IDS,
    labels: LABELS,
    keep_label: KEEP_LABEL,
    resources: RESOURCES,
};

/// Brings up a fresh cluster for `spec`: a bridge network, one manager and `spec.workers` workers
/// as privileged `DinD` containers, and a Swarm whose nodes are all Ready. Before anything is
/// created, the environments earlier runs abandoned are swept, keeping those a failed run kept
/// ([`KEEP_LABEL`]). If bring-up fails, everything it created is removed, unless the spec keeps
/// it on failure: then it is left in place and the cleanup command is logged.
///
/// # Errors
///
/// The step that failed, with the envid.
pub async fn up(ctx: &Context, mut spec: Spec) -> Result<Cluster, Error> {
    if spec.dind_image.is_empty() {
        DEFAULT_DIND_IMAGE.clone_into(&mut spec.dind_image);
    }
    let owner = current_owner()?;
    let host = dind::Host {
        rules: default_sweep_rules(&spec.env_id, &owner)?,
        client: host_client()?,
        owner,
    };
    let (cluster, ()) = dind::up(ctx, spec, host, async |_, _| Ok(())).await?;
    Ok(cluster)
}

/// The host daemon's client, from the environment by bollard's rules, which are narrower than
/// Go's `client.FromEnv`: `DOCKER_HOST` (the local socket by default), and TLS only when
/// `DOCKER_TLS_VERIFY` is set, with the certificates from `DOCKER_CERT_PATH` (or `~/.docker`).
/// Go also turns TLS on, unverified, when `DOCKER_CERT_PATH` alone is set, and honours a
/// `DOCKER_API_VERSION` pin; bollard does neither, and the harness needs neither.
///
/// There is no version negotiation, here or in the nodes' clients, and none is needed: bollard
/// builds each URL as `/v<version><path>` and then joins the absolute path onto it, which drops
/// the version prefix (bollard 0.21.1, `uri.rs`), so every request goes out unversioned and the
/// daemon serves it at its own API version. An older daemon therefore never sees a client
/// version that is too new, and `negotiate_version` would change nothing on the wire.
///
/// Its own timeout is set to the longest of the harness's, so the harness's deadlines are the
/// ones that apply.
fn host_client() -> Result<Docker, Error> {
    Docker::connect_with_defaults()
        .map(|client| client.with_timeout(IMAGE_TRANSFER_TIMEOUT))
        .map_err(|error| Error::new(format!("connect to host Docker daemon: {error}")))
}

/// The sweep rules for this process: now, this host, the configured window
/// ([`ENV_STALE_AFTER`], an hour by default) and a PID check on this host.
fn default_sweep_rules(self_id: &str, owner: &Owner) -> Result<SweepRules, Error> {
    let now = Timestamp::now();
    let stale_after = stale_after_from_env(ENV_STALE_AFTER, DEFAULT_STALE_AFTER, |key| {
        std::env::var(key).ok()
    })?;
    Ok(host::sweep_rules(now, stale_after, self_id, owner))
}

/// The sweep [`up`] runs before bring-up, on its own: the environments the rules for a run
/// `self_id` find abandoned are removed, every environment a failed run kept is left.
///
/// # Errors
///
/// No owner for this process, a bad [`ENV_STALE_AFTER`], or no host client.
pub async fn sweep(ctx: &Context, self_id: &str, log: &Logger) -> Result<(), Error> {
    let owner = current_owner()?;
    let rules = default_sweep_rules(self_id, &owner)?;
    let host_client = host_client()?;
    NAMES
        .host_sweep()
        .sweep_keeping(ctx, &host_client, &rules, KEEP_LABEL, log)
        .await;
    Ok(())
}

/// Removes every container (with its volumes) and network of the run `env_id` from the host.
///
/// # Errors
///
/// No host client, or every removal that failed, joined.
pub async fn cleanup(ctx: &Context, env_id: &str) -> Result<(), Error> {
    NAMES
        .host_sweep()
        .cleanup(ctx, &host_client()?, env_id)
        .await
}
