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
//! The per-host gate shared by digest resolution and tag listing (`tags_test.go`).

use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use futures_util::future::join_all;

use super::super::testing::handler;
use super::tags::FakeTags;
use super::{FakeRegistry, Stub, client, linux, push_small, reference};

/// Go: `TestResolveDigest_PerHostGate`
#[tokio::test]
async fn resolve_digest_per_host_gate() {
    let registry = FakeRegistry::default();
    let in_flight = Arc::new(Mutex::new((0_usize, 0_usize)));
    let (upstream, seen) = (registry.clone(), Arc::clone(&in_flight));
    let stub = Stub::start(handler(move |request| {
        let (upstream, seen) = (upstream.clone(), Arc::clone(&seen));
        async move {
            if !request.path.contains("/manifests/") {
                return upstream.answer(&request);
            }
            {
                let mut counts = seen.lock().unwrap_or_else(PoisonError::into_inner);
                counts.0 += 1;
                counts.1 = counts.1.max(counts.0);
            }
            tokio::time::sleep(Duration::from_millis(20)).await;
            let reply = upstream.answer(&request);
            seen.lock().unwrap_or_else(PoisonError::into_inner).0 -= 1;
            reply
        }
    }))
    .await;
    push_small(&registry, "test/app", "1.0.0");
    let image = reference(&format!("{}/test/app:1.0.0", stub.host()));
    let client = client();
    let platform = linux("amd64");

    let results = join_all((0..8).map(|_| client.resolve_digest(&image, &platform))).await;
    assert!(results.iter().all(Result::is_ok), "{results:?}");
    let highest = in_flight.lock().unwrap_or_else(PoisonError::into_inner).1;
    assert!(
        highest <= 2,
        "one host saw {highest} concurrent manifest requests"
    );
    assert!(highest > 0);
}

/// Go: `TestGate_ListingDoesNotBlockDigestResolution`: both of a host's slots are taken by
/// listings, and the digest resolution a refresh depends on is still served before either ends,
/// since the gate is taken per page.
#[tokio::test]
async fn gate_listing_does_not_block_digest_resolution() {
    let fake = FakeTags::new(20, 2).delayed(Duration::from_millis(20));
    let registry = FakeRegistry::default();
    let listings_finished = Arc::new(AtomicUsize::new(0));
    let finished_at_digest = Arc::new(AtomicUsize::new(usize::MAX));
    let digest_served = Arc::new(AtomicBool::new(false));
    let stub = {
        let (fake, registry) = (fake.clone(), registry.clone());
        let (finished, at_digest, served) = (
            Arc::clone(&listings_finished),
            Arc::clone(&finished_at_digest),
            Arc::clone(&digest_served),
        );
        Stub::start(handler(move |request| {
            let (fake, registry) = (fake.clone(), registry.clone());
            let (finished, at_digest, served) = (
                Arc::clone(&finished),
                Arc::clone(&at_digest),
                Arc::clone(&served),
            );
            async move {
                if request.path.ends_with("/tags/list") {
                    return fake.answer(&request).await;
                }
                let read = request.method == "GET" || request.method == "HEAD";
                if read
                    && request.path.contains("/manifests/")
                    && !served.swap(true, Ordering::SeqCst)
                {
                    at_digest.store(finished.load(Ordering::SeqCst), Ordering::SeqCst);
                }
                registry.answer(&request)
            }
        }))
        .await
    };
    push_small(&registry, "test/app", "1.0.0");
    let image = reference(&format!("{}/test/app:1.0.0", stub.host()));
    let client = client();
    let platform = linux("amd64");

    let listing = || async {
        client.list_tags(&image).await.expect("a listing");
        listings_finished.fetch_add(1, Ordering::SeqCst);
    };
    let resolving = async {
        client
            .resolve_digest(&image, &platform)
            .await
            .expect("a resolution");
    };
    tokio::join!(listing(), listing(), resolving);

    assert!(
        digest_served.load(Ordering::SeqCst),
        "the digest fetch must reach the registry"
    );
    assert_eq!(
        finished_at_digest.load(Ordering::SeqCst),
        0,
        "the digest fetch must be served while both listings are still paging"
    );
}
