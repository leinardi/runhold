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
//! Digest resolution: the cache, the digest-only guard, platform matching and the image size
//! (`registry_test.go`, `size_test.go`).

use std::sync::Arc;
use std::time::Duration;

use clock::FakeClock;
use jiff::SignedDuration;
use runhold_protocol::platform::{self, Platform};
use serde_json::json;

use super::super::{Kind, MemoryBackoffStore, manifest, platform_label, platform_matches};
use super::{
    FakeImage, FakeRegistry, client, client_with, linux, push_small, reference, serve, start,
};

/// Go: `TestDigestCache_HitWithinTTL`, through the client: a second resolution within the TTL
/// reaches the registry not at all.
#[tokio::test]
async fn digest_cache_hit_within_ttl() {
    let registry = FakeRegistry::default();
    let stub = serve(&registry).await;
    let image = format!("{}/test/app:1.0.0", stub.host());
    push_small(&registry, "test/app", "1.0.0");
    let clock = Arc::new(FakeClock::new(start()));
    let client = client_with(&Arc::new(MemoryBackoffStore::new()), &clock);

    let first = client
        .resolve_digest(&reference(&image), &linux("amd64"))
        .await
        .unwrap();
    registry.reset();
    clock.advance(SignedDuration::from_mins(4));
    let second = client
        .resolve_digest(&reference(&image), &linux("amd64"))
        .await
        .unwrap();
    assert_eq!(first, second);
    assert_eq!(
        registry.count(),
        0,
        "a cached digest must not reach the registry"
    );
}

/// Go: `TestDigestCache_MissAfterTTL`
#[tokio::test]
async fn digest_cache_miss_after_ttl() {
    let registry = FakeRegistry::default();
    let stub = serve(&registry).await;
    let image = format!("{}/test/app:1.0.0", stub.host());
    push_small(&registry, "test/app", "1.0.0");
    let clock = Arc::new(FakeClock::new(start()));
    let client = client_with(&Arc::new(MemoryBackoffStore::new()), &clock);

    client
        .resolve_digest(&reference(&image), &linux("amd64"))
        .await
        .unwrap();
    registry.reset();
    clock.advance(SignedDuration::from_mins(6));
    client
        .resolve_digest(&reference(&image), &linux("amd64"))
        .await
        .unwrap();
    assert!(
        registry.count() > 0,
        "an expired entry must be fetched again"
    );
}

/// Go: `TestResolveDigest_DigestOnlyRefRejected`
#[tokio::test]
async fn resolve_digest_digest_only_ref_rejected() {
    let image =
        reference("nginx@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");
    assert!(image.has_digest && !image.has_tag);
    let error = client()
        .resolve_digest(&image, &linux("amd64"))
        .await
        .unwrap_err();
    assert_eq!(error.kind(), Kind::ManifestMismatch, "{error}");
}

fn entry(os: &str, architecture: &str, variant: &str) -> manifest::Platform {
    serde_json::from_value(json!({"os": os, "architecture": architecture, "variant": variant}))
        .expect("a platform")
}

fn want(arch: &str, variant: &str) -> Platform {
    Platform {
        variant: variant.to_owned(),
        ..linux(arch)
    }
}

/// Go: `TestPlatformMatches`
#[test]
fn platform_matches_cases() {
    assert!(
        !platform_matches(None, &want("amd64", "")),
        "no entry never matches"
    );
    for (name, entry, want, matches) in [
        (
            "exact match amd64",
            entry("linux", "amd64", ""),
            want("amd64", ""),
            true,
        ),
        (
            "arch mismatch",
            entry("linux", "arm64", ""),
            want("amd64", ""),
            false,
        ),
        (
            "correct variant",
            entry("linux", "arm", "v7"),
            want("arm", "v7"),
            true,
        ),
        (
            "wrong variant",
            entry("linux", "arm", "v8"),
            want("arm", "v7"),
            false,
        ),
        (
            "no variant wanted, entry has one",
            entry("linux", "arm", "v7"),
            want("arm", ""),
            true,
        ),
        (
            "no variant either side",
            entry("linux", "amd64", ""),
            want("amd64", ""),
            true,
        ),
    ] {
        assert_eq!(platform_matches(Some(&entry), &want), matches, "{name}");
    }
}

/// Go: `TestNormalizePlatform`
#[test]
fn normalize_platform() {
    for (arch, want) in [
        ("x86_64", "linux/amd64"),
        ("aarch64", "linux/arm64"),
        ("armv7l", "linux/arm/v7"),
        ("armv6l", "linux/arm/v6"),
        ("i386", "linux/386"),
        ("i686", "linux/386"),
        ("amd64", "linux/amd64"),
        ("arm/v7", "linux/arm/v7"),
        ("riscv64", "linux/riscv64"),
    ] {
        assert_eq!(
            platform_label(&platform::normalize("linux", arch)),
            want,
            "arch {arch:?}"
        );
    }
}

/// Go: `TestResolveDigest_SizesASingleArchImage`
#[tokio::test]
async fn resolve_digest_sizes_a_single_arch_image() {
    let registry = FakeRegistry::default();
    let stub = serve(&registry).await;
    let image = FakeImage::new(1500, &[4096, 4096, 4096]);
    registry.push("test/app", "1.0.0", &image);

    let resolved = client()
        .resolve_digest(
            &reference(&format!("{}/test/app:1.0.0", stub.host())),
            &linux("amd64"),
        )
        .await
        .unwrap();
    assert_eq!(resolved.size_bytes, image.declared_size());
    assert!(
        !resolved.digest.is_empty(),
        "the digest is the answer a refresh depends on"
    );
}

/// Go: `TestResolveDigest_SizesThePlatformItResolved`
#[tokio::test]
async fn resolve_digest_sizes_the_platform_it_resolved() {
    let registry = FakeRegistry::default();
    let stub = serve(&registry).await;
    let (amd64_image, arm64_image) = (
        FakeImage::new(1500, &[4096, 4096, 4096]),
        FakeImage::new(900, &[1024]),
    );
    registry.push_index(
        "test/multi",
        "1.0.0",
        &[
            ("linux", "amd64", &amd64_image),
            ("linux", "arm64", &arm64_image),
        ],
    );
    let image = reference(&format!("{}/test/multi:1.0.0", stub.host()));

    let amd64 = client()
        .resolve_digest(&image, &linux("amd64"))
        .await
        .unwrap();
    let arm64 = client()
        .resolve_digest(&image, &linux("arm64"))
        .await
        .unwrap();
    assert_eq!(amd64.size_bytes, amd64_image.declared_size());
    assert_eq!(arm64.size_bytes, arm64_image.declared_size());
    assert_ne!(
        amd64.size_bytes, arm64.size_bytes,
        "two platforms are two images"
    );
    assert!(
        !amd64.index_digest.is_empty(),
        "an index resolution reports the index digest"
    );
}

/// Go: `TestResolveDigest_SizeIsCachedWithTheDigest`
#[tokio::test]
async fn resolve_digest_size_is_cached_with_the_digest() {
    let registry = FakeRegistry::default();
    let stub = serve(&registry).await;
    let image = FakeImage::new(1200, &[2048, 2048]);
    registry.push_index("test/multi", "1.0.0", &[("linux", "amd64", &image)]);
    let target = reference(&format!("{}/test/multi:1.0.0", stub.host()));
    let client = client();

    registry.reset();
    let first = client
        .resolve_digest(&target, &linux("amd64"))
        .await
        .unwrap();
    assert_eq!(first.size_bytes, image.declared_size());
    assert!(
        registry.count() > 0,
        "the first resolution of an index fetches the child manifest"
    );

    registry.reset();
    let second = tokio::time::timeout(
        Duration::from_secs(5),
        client.resolve_digest(&target, &linux("amd64")),
    )
    .await
    .expect("a cached answer is immediate")
    .unwrap();
    assert_eq!(first.size_bytes, second.size_bytes);
    assert_eq!(
        registry.count(),
        0,
        "a cached resolution must reach the registry not at all"
    );
}
