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

//! The Engine calls the executor dispatches to (`executor.Operations`), one per action, and
//! their implementation on `runhold_docker::Client`. Every change goes through that client's
//! IaC-reviewed operations; nothing here builds a request.

use futures_util::future::BoxFuture;
use runhold_docker::{
    CallContext, Client, ContainerStats, ExpectedImage, PrunePolicy, PruneResult, Written,
};

use crate::engine::Failure;

/// What a call that changes something answers.
pub type Done<'call> = BoxFuture<'call, Result<(), Failure>>;
/// What a digest refresh answers: what it wrote.
pub type Refreshed<'call> = BoxFuture<'call, Result<Written, Failure>>;
/// What an inspect answers: the engine's document, as it sent it.
pub type Document<'call> = BoxFuture<'call, Result<Vec<u8>, Failure>>;

/// The Engine calls the executor makes (`executor.Operations`).
pub trait Operations: Send + Sync {
    /// Restarts a container.
    fn restart_container<'call>(&'call self, cx: &'call CallContext, id: &'call str)
    -> Done<'call>;
    /// Stops a container.
    fn stop_container<'call>(&'call self, cx: &'call CallContext, id: &'call str) -> Done<'call>;
    /// Removes a container.
    fn remove_container<'call>(&'call self, cx: &'call CallContext, id: &'call str) -> Done<'call>;
    /// Restarts a Swarm service.
    fn restart_service<'call>(&'call self, cx: &'call CallContext, id: &'call str) -> Done<'call>;
    /// Removes a Swarm service.
    fn remove_service<'call>(&'call self, cx: &'call CallContext, id: &'call str) -> Done<'call>;
    /// Removes a network.
    fn remove_network<'call>(&'call self, cx: &'call CallContext, id: &'call str) -> Done<'call>;
    /// Removes a volume.
    fn remove_volume<'call>(&'call self, cx: &'call CallContext, name: &'call str) -> Done<'call>;
    /// Removes a config.
    fn remove_config<'call>(&'call self, cx: &'call CallContext, id: &'call str) -> Done<'call>;
    /// Removes a secret.
    fn remove_secret<'call>(&'call self, cx: &'call CallContext, id: &'call str) -> Done<'call>;
    /// Re-pins a service's image to `digest`, its tag unchanged; with `expected`, only while the
    /// service still declares it.
    fn refresh_service_image_digest<'call>(
        &'call self,
        cx: &'call CallContext,
        id: &'call str,
        digest: &'call str,
        expected: Option<ExpectedImage<'call>>,
    ) -> Refreshed<'call>;
    /// A container's inspect document.
    fn inspect_container_json<'call>(
        &'call self,
        cx: &'call CallContext,
        id: &'call str,
    ) -> Document<'call>;
    /// A service's inspect document.
    fn inspect_service_json<'call>(
        &'call self,
        cx: &'call CallContext,
        id: &'call str,
    ) -> Document<'call>;
    /// The local engine's own description.
    fn engine_inspect<'call>(&'call self, cx: &'call CallContext) -> Document<'call>;
    /// A network's inspect document.
    fn inspect_network_json<'call>(
        &'call self,
        cx: &'call CallContext,
        id: &'call str,
    ) -> Document<'call>;
    /// A volume's inspect document.
    fn inspect_volume_json<'call>(
        &'call self,
        cx: &'call CallContext,
        name: &'call str,
    ) -> Document<'call>;
    /// A config's inspect document.
    fn inspect_config_json<'call>(
        &'call self,
        cx: &'call CallContext,
        id: &'call str,
    ) -> Document<'call>;
    /// A secret's inspect document, its metadata only: the engine never returns a value.
    fn inspect_secret_json<'call>(
        &'call self,
        cx: &'call CallContext,
        id: &'call str,
    ) -> Document<'call>;
    /// One sample of each container.
    fn container_stats<'call>(
        &'call self,
        cx: &'call CallContext,
        ids: &'call [String],
    ) -> BoxFuture<'call, Result<Vec<ContainerStats>, Failure>>;
    /// One prune run, real or a plan.
    fn prune_node<'call>(
        &'call self,
        cx: &'call CallContext,
        policy: PrunePolicy,
    ) -> BoxFuture<'call, Result<PruneResult, Failure>>;
}

/// Forwards each `(cx, id)` call to the client's method of the same name.
macro_rules! forward {
    ($($name:ident -> $output:ident;)*) => {
        $(
            fn $name<'call>(
                &'call self,
                cx: &'call CallContext,
                id: &'call str,
            ) -> $output<'call> {
                Box::pin(async move { Ok(Client::$name(self, cx, id).await?) })
            }
        )*
    };
}

impl Operations for Client {
    forward! {
        restart_container -> Done;
        stop_container -> Done;
        remove_container -> Done;
        restart_service -> Done;
        remove_service -> Done;
        remove_network -> Done;
        remove_volume -> Done;
        remove_config -> Done;
        remove_secret -> Done;
        inspect_container_json -> Document;
        inspect_service_json -> Document;
        inspect_network_json -> Document;
        inspect_volume_json -> Document;
        inspect_config_json -> Document;
        inspect_secret_json -> Document;
    }

    fn refresh_service_image_digest<'call>(
        &'call self,
        cx: &'call CallContext,
        id: &'call str,
        digest: &'call str,
        expected: Option<ExpectedImage<'call>>,
    ) -> Refreshed<'call> {
        Box::pin(async move {
            Ok(Self::refresh_service_image_digest(self, cx, id, digest, expected).await?)
        })
    }

    fn engine_inspect<'call>(&'call self, cx: &'call CallContext) -> Document<'call> {
        Box::pin(async move { Ok(Self::engine_inspect(self, cx).await?) })
    }

    fn container_stats<'call>(
        &'call self,
        cx: &'call CallContext,
        ids: &'call [String],
    ) -> BoxFuture<'call, Result<Vec<ContainerStats>, Failure>> {
        Box::pin(async move { Ok(Self::container_stats(self, cx, ids).await?) })
    }

    fn prune_node<'call>(
        &'call self,
        cx: &'call CallContext,
        policy: PrunePolicy,
    ) -> BoxFuture<'call, Result<PruneResult, Failure>> {
        Box::pin(async move { Ok(Self::prune_node(self, cx, &policy).await?) })
    }
}
