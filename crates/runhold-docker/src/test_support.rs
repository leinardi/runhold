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

//! The fake engine the crate's tests run against: rust-common's `FakeEngine` on a unix socket,
//! answering moby's ping as Docker 27 (API 1.47, the version Go's wire pins were recorded at),
//! and a client built for it the way `Client::from_env` builds one.

use std::sync::Arc;

use docker_client::test_util::{FakeEngine, Reply, Request};

use crate::client::Client;
use crate::context::CallContext;
use crate::error::Error;

/// The API version the fake engine answers negotiation with (Go's `pinnedAPIVersion`).
pub(crate) const PINNED_API_VERSION: &str = "1.47";

/// The wall time every `CollectedAt` reads in tests.
pub(crate) const NOW: &str = "2026-11-15T10:00:00Z";

/// Go's `pinInfo`: `GET /info` at API 1.47, trimmed to what that daemon sends for the fields read,
/// plus a few the projection must drop.
pub(crate) const PIN_INFO: &str = include_str!("../testdata/pin-info.json");

/// A fake engine and a client for it.
pub(crate) struct Engine {
    engine: FakeEngine,
    client: Client,
}

impl Engine {
    /// An engine answering `routes` (and `/_ping`), with a client whose environment is only
    /// `DOCKER_HOST`.
    pub(crate) fn start(routes: &[(&str, Reply)]) -> Self {
        Self::start_with_env(routes, &[])
    }

    /// The same, with `env` as more of the client's environment.
    pub(crate) fn start_with_env(routes: &[(&str, Reply)], env: &[(&str, &str)]) -> Self {
        Self::try_start_with_env(routes, env).unwrap()
    }

    /// The same, answering what `Client::from_env` refuses.
    pub(crate) fn try_start_with_env(
        routes: &[(&str, Reply)],
        env: &[(&str, &str)],
    ) -> Result<Self, Error> {
        let mut all: Vec<(&str, Reply)> = routes.to_vec();
        all.push(("/_ping", ping_reply(PINNED_API_VERSION)));
        let engine = FakeEngine::start(&all).unwrap();
        let host = format!("unix://{}", engine.socket().display());
        let env: Vec<(String, String)> = env
            .iter()
            .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
            .chain([("DOCKER_HOST".to_owned(), host)])
            .collect();
        let client = Client::from_env(
            |name| {
                env.iter()
                    .find(|(key, _)| key == name)
                    .map(|(_, value)| value.clone())
            },
            Arc::new(|| NOW.parse::<jiff::Timestamp>().unwrap()),
        )?;
        Ok(Self { engine, client })
    }

    pub(crate) const fn client(&self) -> &Client {
        &self.client
    }

    /// A context with no deadline, one per call as Go's tests take `t.Context()`.
    #[expect(
        clippy::unused_self,
        reason = "read as the engine's, so each test names one engine for its calls"
    )]
    pub(crate) fn cx(&self) -> CallContext {
        CallContext::new()
    }

    /// Every request but the ping's, as `METHOD target`.
    pub(crate) fn sent(&self) -> Vec<String> {
        self.requests()
            .iter()
            .filter(|request| request.path() != "/_ping")
            .map(|request| format!("{} {}", request.method, request.raw_path()))
            .collect()
    }

    /// Every request received, the negotiation's included.
    pub(crate) fn requests(&self) -> Vec<Request> {
        self.engine.requests()
    }
}

/// The engine's answer to moby's ping, offering `version`.
pub(crate) fn ping_reply(version: &str) -> Reply {
    Reply::Raw(
        format!(
            "HTTP/1.1 200 OK\r\nApi-Version: {version}\r\nContent-Type: text/plain\r\n\
             Connection: close\r\nContent-Length: 2\r\n\r\nOK"
        )
        .into_bytes(),
    )
}
