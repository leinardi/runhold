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
//! Go's `internal/registry` tests, against the stub registry of [`super::testing`].

mod auth;
mod credentials;
mod diagnostics;
mod gates;
mod go_keys;
mod resolve;
mod tags;
mod throttle;
mod tls;

use std::sync::Arc;

use clock::FakeClock;
use jiff::Timestamp;
use runhold_protocol::image::{self, Ref};
use runhold_protocol::platform::Platform;

use super::testing::{FakeImage, FakeRegistry, Stub};
use super::{BackoffStore, Client, MemoryBackoffStore};

/// The Go tests' `newStepClock` start: 2026-01-01T00:00:00Z.
fn start() -> Timestamp {
    "2026-01-01T00:00:00Z".parse().expect("a test instant")
}

/// `image.Parse` of a test reference.
fn reference(text: &str) -> Ref {
    image::parse(text).expect("a test reference")
}

/// `linux/<arch>`.
fn linux(arch: &str) -> Platform {
    Platform {
        os: "linux".to_owned(),
        arch: arch.to_owned(),
        variant: String::new(),
    }
}

/// `registry.New(nil, 0)`.
fn client() -> Client {
    Client::builder(None).build().expect("a client")
}

/// `registry.New(nil, 0, WithBackoffStore(store), WithClock(clock))`.
fn client_with(store: &Arc<MemoryBackoffStore>, clock: &Arc<FakeClock>) -> Client {
    Client::builder(None)
        .backoff_store(Arc::clone(store) as Arc<dyn BackoffStore>)
        .clock(Arc::clone(clock) as Arc<dyn clock::Clock>)
        .build()
        .expect("a client")
}

/// Go's `pushRandomImage`: a small one-layer image.
fn push_small(registry: &FakeRegistry, repository: &str, tag: &str) -> String {
    registry.push(repository, tag, &FakeImage::new(256, &[256]))
}

/// A registry stub serving `registry`.
async fn serve(registry: &FakeRegistry) -> Stub {
    Stub::start(registry.handler()).await
}
