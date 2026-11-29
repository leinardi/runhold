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

//! Go's `prune_internal_test.go`, the prune pins of `computedpin_internal_test.go` and
//! `TestPrunePlan_SameFiguresInBothResponseShapes`. The wire is moby v0.6.2's own, as a Go run
//! recorded it before the Go pins' allowances: no `filters` for an empty set (W4), and
//! `verbose=1` on the disk usage (W6).

use docker_client::test_util::Reply;

use super::*;
use crate::test_support::{Engine, NOW};

const DAY: Duration = Duration::from_hours(24);

const PIN_CONTAINERS: &str = include_str!("../testdata/pin-containers.json");
const PIN_IMAGES: &str = include_str!("../testdata/pin-images.json");
const PIN_NETWORKS: &str = include_str!("../testdata/pin-networks.json");
const PIN_DISK_USAGE: &str = include_str!("../testdata/disk-usage-1.47.json");
const MODERN_DISK_USAGE: &str = include_str!("../testdata/disk-usage-1.52.json");

/// `label!` and `until` as moby escapes them in a query.
const PROTECT_FILTER: &str = "%22label%21%22%3A%7B%22runhold.prune.protect%3Dtrue%22%3Atrue%7D";
const UNTIL_FILTER: &str = "%22until%22%3A%7B%2224h0m0s%22%3Atrue%7D";

fn now() -> Timestamp {
    NOW.parse().unwrap()
}

fn network(name: &str, scope: &str) -> NetworkEntry {
    NetworkEntry {
        name: name.to_owned(),
        scope: scope.to_owned(),
        ..NetworkEntry::default()
    }
}

fn protect_label() -> BTreeMap<String, String> {
    BTreeMap::from([(KEY_PRUNE_PROTECT.to_owned(), "true".to_owned())])
}

fn values<'filters>(filters: &'filters Filters, key: &str) -> Vec<&'filters str> {
    filters
        .0
        .get(key)
        .map(|values| values.iter().map(String::as_str).collect())
        .unwrap_or_default()
}

/// Go: `TestPruneCutoff_ZeroUntil_ReturnsZeroTime`
#[test]
fn prune_cutoff_zero_until_returns_none() {
    assert_eq!(prune_cutoff(now(), Duration::ZERO), None);
}

/// Go: `TestPruneCutoff_PositiveUntil_ReturnsPastTime`, exact on the injected clock.
#[test]
fn prune_cutoff_positive_until_returns_past_time() {
    assert_eq!(
        prune_cutoff(now(), DAY),
        Some("2026-11-14T10:00:00Z".parse().unwrap())
    );
}

/// Go: `TestTooRecent`
#[test]
fn too_recent_cases() {
    let cutoff = now() - SignedDuration::from_hours(24);
    let hour = SignedDuration::from_hours(1);
    for (name, created, cutoff, want) in [
        ("no cutoff never keeps anything", now(), None, false),
        (
            "created before cutoff is prune-eligible",
            cutoff - hour,
            Some(cutoff),
            false,
        ),
        (
            "created after cutoff is kept",
            cutoff + hour,
            Some(cutoff),
            true,
        ),
    ] {
        assert_eq!(too_recent(created, cutoff), want, "{name}");
    }
}

/// Go: `TestPruneRealFilters_ProtectLabelAlwaysPresent`
#[test]
fn prune_real_filters_protect_label_always_present() {
    let filters = prune_real_filters(&PrunePolicy::default(), true);
    assert_eq!(values(&filters, "label!"), ["runhold.prune.protect=true"]);
    assert!(!filters.0.contains_key("until"));
}

/// Go: `TestPruneRealFilters_UntilOmittedWhenNotIncluded`
#[test]
fn prune_real_filters_until_omitted_when_not_included() {
    let policy = PrunePolicy {
        until: 7 * DAY,
        ..PrunePolicy::default()
    };
    assert!(!prune_real_filters(&policy, false).0.contains_key("until"));
    assert_eq!(
        values(&prune_real_filters(&policy, true), "until"),
        ["168h0m0s"]
    );
}

/// Go: `TestBuildCacheFilters`
#[test]
fn build_cache_filters_cases() {
    assert!(build_cache_filters(&PrunePolicy::default()).0.is_empty());
    let policy = PrunePolicy {
        until: DAY,
        ..PrunePolicy::default()
    };
    assert_eq!(values(&build_cache_filters(&policy), "until"), ["24h0m0s"]);
}

/// Go: `TestNetworkPassesStaticFilters`
#[test]
fn network_passes_static_filters_cases() {
    type Modify = fn(&mut NetworkEntry);
    let cases: [(&str, Modify, bool); 8] = [
        ("plain local network passes", |_| {}, true),
        (
            "config-only network excluded",
            |network| network.config_only = true,
            false,
        ),
        (
            "builtin bridge network excluded",
            |network| network.name = "bridge".to_owned(),
            false,
        ),
        (
            "builtin host network excluded",
            |network| network.name = "host".to_owned(),
            false,
        ),
        (
            "builtin none network excluded",
            |network| network.name = "none".to_owned(),
            false,
        ),
        (
            "swarm-scope network excluded",
            |network| network.scope = "swarm".to_owned(),
            false,
        ),
        (
            "global-scope network excluded",
            |network| network.scope = "global".to_owned(),
            false,
        ),
        (
            "protect-labeled network excluded",
            |network| network.labels = Some(protect_label()),
            false,
        ),
    ];
    for (name, modify, want) in cases {
        let mut entry = network("my-net", DOCKER_LOCAL_SCOPE);
        modify(&mut entry);
        assert_eq!(
            network_passes_static_filters(&entry, None, false),
            want,
            "{name}"
        );
    }
}

/// Go: `TestNetworkPassesStaticFilters_TooRecentExcluded`
#[test]
fn network_passes_static_filters_too_recent_excluded() {
    let entry = NetworkEntry {
        created: GoTime::utc(now()),
        ..network("my-net", DOCKER_LOCAL_SCOPE)
    };
    let cutoff = prune_cutoff(now(), DAY);
    assert!(!network_passes_static_filters(&entry, cutoff, false));
}

/// Go: `TestNetworkPassesStaticFilters_ProtectOverrideAllowsProtectedNetwork`
#[test]
fn network_passes_static_filters_protect_override_allows_protected_network() {
    let entry = NetworkEntry {
        labels: Some(protect_label()),
        ..network("my-net", DOCKER_LOCAL_SCOPE)
    };
    assert!(network_passes_static_filters(&entry, None, true));
}

/// Go: `TestPruneRealFilters_OverrideDropsProtectFilter`
#[test]
fn prune_real_filters_override_drops_protect_filter() {
    let policy = PrunePolicy {
        protect_override: true,
        ..PrunePolicy::default()
    };
    assert!(!prune_real_filters(&policy, true).0.contains_key("label!"));
}

/// Go: `TestPruneFilters_AreAddable`. Go's hazard, `Add` on a nil map, has no Rust form; what is
/// left is that an empty set takes a filter and then sends it.
#[test]
fn prune_filters_are_addable() {
    let override_only = PrunePolicy {
        protect_override: true,
        ..PrunePolicy::default()
    };
    for (name, mut filters) in [
        (
            "prune filters with nothing in them",
            prune_real_filters(&override_only, false),
        ),
        (
            "build cache filters with nothing in them",
            build_cache_filters(&PrunePolicy::default()),
        ),
    ] {
        assert_eq!(filters.query(), "", "{name}");
        filters.add("dangling", "true".to_owned());
        assert_eq!(
            filters.query(),
            "filters=%7B%22dangling%22%3A%7B%22true%22%3Atrue%7D%7D",
            "{name}"
        );
    }
}

/// Go's `Duration.String`, the values from a Go run (portgen).
#[test]
fn go_duration_writes_go_text() {
    for (nanos, want) in [
        (0, "0s"),
        (1, "1ns"),
        (999, "999ns"),
        (1_000, "1\u{b5}s"),
        (1_500, "1.5\u{b5}s"),
        (999_999, "999.999\u{b5}s"),
        (1_000_000, "1ms"),
        (1_500_000, "1.5ms"),
        (999_999_999, "999.999999ms"),
        (1_000_000_000, "1s"),
        (1_500_000_000, "1.5s"),
        (60_000_000_000, "1m0s"),
        (90_000_000_000, "1m30s"),
        (3_600_000_000_000, "1h0m0s"),
        (86_400_000_000_000, "24h0m0s"),
        (604_800_000_000_000, "168h0m0s"),
        (93_784_000_000_005, "26h3m4.000000005s"),
        (9_223_372_036_854_775_807, "2562047h47m16.854775807s"),
    ] {
        assert_eq!(go_duration(Duration::from_nanos(nanos)), want, "{nanos}");
    }
}

/// Go's `pinNetworkInspect`: a network with no endpoint, or one with a container attached.
fn network_inspect(name: &str, id: &str, attached: bool) -> Reply {
    let containers = if attached {
        r#"{"c-run": {"Name": "shop-web-1", "EndpointID": "ep1", "MacAddress": "02:42:ac:15:00:02",
            "IPv4Address": "172.21.0.2/16", "IPv6Address": ""}}"#
    } else {
        "{}"
    };
    Reply::ok(&format!(
        r#"{{"Name": "{name}", "Id": "{id}", "Created": "2026-01-01T00:00:00Z", "Scope": "local",
            "Driver": "bridge", "EnableIPv6": false,
            "IPAM": {{"Driver": "default", "Options": null, "Config": []}}, "Internal": false,
            "Attachable": false, "Ingress": false, "ConfigFrom": {{"Network": ""}},
            "ConfigOnly": false, "Containers": {containers}, "Options": {{}}, "Labels": {{}}}}"#
    ))
}

/// Go's `pruneRoutes`: every request a prune of every category can make. The fake engine routes
/// by path, so a network's inspect and its removal share an answer, which a removal ignores.
fn prune_routes() -> Vec<(&'static str, Reply)> {
    vec![
        ("/containers/json", Reply::ok(PIN_CONTAINERS)),
        ("/images/json", Reply::ok(PIN_IMAGES)),
        ("/networks", Reply::ok(PIN_NETWORKS)),
        ("/networks/n-free", network_inspect("free", "n-free", false)),
        ("/networks/n-busy", network_inspect("busy", "n-busy", true)),
        ("/networks/n-prot", network_inspect("prot", "n-prot", false)),
        ("/networks/n-new", network_inspect("new", "n-new", false)),
        ("/system/df", Reply::ok(PIN_DISK_USAGE)),
        (
            "/containers/prune",
            Reply::ok(r#"{"ContainersDeleted": ["c-old", "c-gone"], "SpaceReclaimed": 1000}"#),
        ),
        (
            "/images/prune",
            Reply::ok(
                r#"{"ImagesDeleted": [{"Untagged": "old:1"}, {"Deleted": "sha256:img-tagged"}],
                    "SpaceReclaimed": 5000}"#,
            ),
        ),
        (
            "/build/prune",
            Reply::ok(r#"{"CachesDeleted": ["b-free", "b-shared"], "SpaceReclaimed": 700}"#),
        ),
        (
            "/volumes/prune",
            Reply::ok(r#"{"VolumesDeleted": ["v-free"], "SpaceReclaimed": 700}"#),
        ),
    ]
}

const fn category(count: u64, space_reclaimed: u64, protected_skipped: u64) -> PruneCategoryResult {
    PruneCategoryResult {
        count,
        space_reclaimed,
        protected_skipped,
    }
}

const EVERY_CATEGORY: PrunePolicy = PrunePolicy {
    until: Duration::ZERO,
    containers: true,
    networks: true,
    images: true,
    build_cache: true,
    all_images: false,
    volumes: true,
    dry_run: false,
    protect_override: false,
};

fn pinned(wire: &[&str]) -> Vec<String> {
    wire.iter()
        .map(|line| line.replacen(' ', " /v1.47", 1))
        .collect()
}

/// Go: `TestComputedPin_PruneRealRun`
#[tokio::test]
async fn computed_pin_prune_real_run() {
    let containers_prune =
        format!("POST /containers/prune?filters=%7B{PROTECT_FILTER}%2C{UNTIL_FILTER}%7D");
    let images_prune = format!(
        "POST /images/prune?filters=%7B%22dangling%22%3A%7B%22false%22%3Atrue%7D%2C{PROTECT_FILTER}\
         %2C{UNTIL_FILTER}%7D"
    );
    let build_prune = format!("POST /build/prune?filters=%7B{UNTIL_FILTER}%7D");
    let volumes_prune = format!(
        "POST /volumes/prune?filters=%7B%22all%22%3A%7B%22true%22%3Atrue%7D%2C{PROTECT_FILTER}%7D"
    );
    let cases = [
        (
            "protected, with an until window, all images",
            PrunePolicy {
                until: DAY,
                all_images: true,
                ..EVERY_CATEGORY
            },
            vec![
                containers_prune.as_str(),
                "GET /containers/json?all=1",
                "GET /networks",
                "GET /networks/n-free",
                "DELETE /networks/n-free",
                "GET /networks/n-busy",
                images_prune.as_str(),
                "GET /containers/json?all=1",
                "GET /images/json",
                build_prune.as_str(),
                volumes_prune.as_str(),
            ],
            PruneResult {
                containers: Some(category(2, 1000, 1)),
                networks: Some(category(1, 0, 0)),
                images: Some(category(2, 5000, 1)),
                build_cache: Some(category(2, 700, 0)),
                volumes: Some(category(1, 700, 0)),
            },
        ),
        (
            "protect override, no window, dangling images only",
            PrunePolicy {
                protect_override: true,
                ..EVERY_CATEGORY
            },
            vec![
                "POST /containers/prune",
                "GET /networks",
                "GET /networks/n-free",
                "DELETE /networks/n-free",
                "GET /networks/n-busy",
                "GET /networks/n-prot",
                "DELETE /networks/n-prot",
                "GET /networks/n-new",
                "DELETE /networks/n-new",
                "POST /images/prune?filters=%7B%22dangling%22%3A%7B%22true%22%3Atrue%7D%7D",
                "POST /build/prune",
                "POST /volumes/prune?filters=%7B%22all%22%3A%7B%22true%22%3Atrue%7D%7D",
            ],
            PruneResult {
                containers: Some(category(2, 1000, 0)),
                networks: Some(category(3, 0, 0)),
                images: Some(category(2, 5000, 0)),
                build_cache: Some(category(2, 700, 0)),
                volumes: Some(category(1, 700, 0)),
            },
        ),
    ];
    for (name, policy, wire, want) in cases {
        let engine = Engine::start(&prune_routes());
        let got = engine
            .client()
            .prune_node(&engine.cx(), &policy)
            .await
            .unwrap();
        assert_eq!(engine.sent(), pinned(&wire), "{name}");
        assert_eq!(got, want, "{name}");
    }
}

/// Go: `TestComputedPin_PrunePlan`, but for the build cache's bytes, which leave out the shared
/// record's (QA-135; Go counted them, 720 and 780).
#[tokio::test]
async fn computed_pin_prune_plan() {
    let plan_reads = [
        "GET /containers/json?all=1&size=1",
        "GET /networks",
        "GET /networks/n-free",
        "GET /networks/n-busy",
    ];
    let disk_reads = [
        "GET /containers/json?all=1",
        "GET /images/json?shared-size=true",
        "GET /system/df?type=build-cache&verbose=1",
        "GET /system/df?type=volume&verbose=1",
    ];
    let cases = [
        (
            "protected, with an until window, dangling images only",
            PrunePolicy {
                until: DAY,
                dry_run: true,
                ..EVERY_CATEGORY
            },
            [plan_reads.as_slice(), disk_reads.as_slice()].concat(),
            PruneResult {
                containers: Some(category(1, 250, 1)),
                networks: Some(category(1, 0, 0)),
                images: Some(category(1, 300, 1)),
                build_cache: Some(category(3, 320, 0)),
                volumes: Some(category(1, 700, 0)),
            },
        ),
        (
            "protect override, no window, all images",
            PrunePolicy {
                all_images: true,
                protect_override: true,
                dry_run: true,
                ..EVERY_CATEGORY
            },
            [
                plan_reads.as_slice(),
                &["GET /networks/n-prot", "GET /networks/n-new"],
                disk_reads.as_slice(),
            ]
            .concat(),
            PruneResult {
                containers: Some(category(3, 287, 0)),
                networks: Some(category(3, 0, 0)),
                images: Some(category(4, 1549, 0)),
                build_cache: Some(category(4, 380, 0)),
                volumes: Some(category(2, 755, 0)),
            },
        ),
    ];
    for (name, policy, wire, want) in cases {
        let engine = Engine::start(&prune_routes());
        let got = engine
            .client()
            .prune_node(&engine.cx(), &policy)
            .await
            .unwrap();
        assert_eq!(engine.sent(), pinned(&wire), "{name}");
        assert_eq!(got, want, "{name}");
    }
}

/// Go: `TestPrunePlan_SameFiguresInBothResponseShapes`, with the build cache's bytes as
/// [`computed_pin_prune_plan`] reads them.
#[tokio::test]
async fn prune_plan_same_figures_in_both_response_shapes() {
    let disk_only = PrunePolicy {
        build_cache: true,
        volumes: true,
        dry_run: true,
        ..PrunePolicy::default()
    };
    let cases = [
        (
            "protected, with an until window",
            PrunePolicy {
                until: DAY,
                ..disk_only
            },
            PruneResult {
                build_cache: Some(category(3, 320, 0)),
                volumes: Some(category(1, 700, 0)),
                ..PruneResult::default()
            },
        ),
        (
            "protect override, no window",
            PrunePolicy {
                protect_override: true,
                ..disk_only
            },
            PruneResult {
                build_cache: Some(category(4, 380, 0)),
                volumes: Some(category(2, 755, 0)),
                ..PruneResult::default()
            },
        ),
    ];
    for (name, policy, want) in cases {
        for (version, body) in [
            ("1.47", PIN_DISK_USAGE),
            ("1.52", MODERN_DISK_USAGE),
            ("1.56", MODERN_DISK_USAGE),
        ] {
            let engine = Engine::start_with_env(
                &[("/system/df", Reply::ok(body))],
                &[("DOCKER_API_VERSION", version)],
            );
            let got = engine
                .client()
                .prune_node(&engine.cx(), &policy)
                .await
                .unwrap();
            assert_eq!(got, want, "{name} at API {version}");
        }
    }
}

/// QA-135, on a hand-built answer that pins the floor's meaning: two dangling images sharing a base no other image holds, one with no shared layer,
/// and an image a container uses. Each counts the bytes no other image shares: the shared base is
/// left out though the prune would free it, so the estimate is a floor; the unshared image counts
/// whole, and the image in use not at all.
#[tokio::test]
async fn an_image_preview_counts_only_the_bytes_no_other_image_shares() {
    let engine = Engine::start(&[
        (
            "/containers/json",
            Reply::ok(r#"[{"Id": "c-run", "ImageID": "sha256:img-run", "State": "running"}]"#),
        ),
        (
            "/images/json",
            Reply::ok(include_str!("../testdata/prune-images-shared.json")),
        ),
    ]);
    let policy = PrunePolicy {
        images: true,
        dry_run: true,
        ..PrunePolicy::default()
    };
    let got = engine
        .client()
        .prune_node(&engine.cx(), &policy)
        .await
        .unwrap();
    assert_eq!(
        engine.sent(),
        pinned(&[
            "GET /containers/json?all=1",
            "GET /images/json?shared-size=true"
        ])
    );
    assert_eq!(got.images, Some(category(3, 500 + 800 + 700, 0)));
}

/// QA-135: the build-cache preview counts every record the prune would evict, shared ones
/// included, but only the bytes of the records neither shared nor in use.
#[tokio::test]
async fn a_build_cache_preview_counts_shared_records_but_not_their_bytes() {
    let engine = Engine::start(&[(
        "/system/df",
        Reply::ok(include_str!("../testdata/prune-build-cache-shared.json")),
    )]);
    let policy = PrunePolicy {
        build_cache: true,
        dry_run: true,
        ..PrunePolicy::default()
    };
    let got = engine
        .client()
        .prune_node(&engine.cx(), &policy)
        .await
        .unwrap();
    assert_eq!(got.build_cache, Some(category(2, 300, 0)));
}

/// QA-135, on `/images/json?shared-size=true` as a real engine (API 1.57, queried at 1.47)
/// answered it, trimmed to five entries with their labels dropped and the tagged image renamed:
/// with `shared-size=true` every `SharedSize` is computed, so no image falls back to its whole
/// size, and the four dangling ones count `Size - SharedSize`.
#[tokio::test]
async fn an_image_preview_on_a_captured_engine_answer_counts_unshared_bytes() {
    let images = include_str!("../testdata/prune-images-captured.json");
    let listed: Vec<ImageEntry> = serde_json::from_str(images).unwrap();
    assert!(
        listed.iter().all(|image| image.shared_size >= 0),
        "the engine computed every shared size"
    );
    let engine = Engine::start(&[
        (
            "/containers/json",
            Reply::ok(
                r#"[{"Id": "c-run", "ImageID": "sha256:fe055d16316590caf6d6bf43a1006c2acdad1d81c15653141ad4d33b46f76526", "State": "running"}]"#,
            ),
        ),
        ("/images/json", Reply::ok(images)),
    ]);
    let policy = PrunePolicy {
        images: true,
        dry_run: true,
        ..PrunePolicy::default()
    };
    let got = engine
        .client()
        .prune_node(&engine.cx(), &policy)
        .await
        .unwrap();
    assert_eq!(got.images, Some(category(4, 39_032_464, 0)));
}

/// QA-135, on `/system/df?type=build-cache` as the same engine answered it, trimmed to two shared
/// and two unshared records with their descriptions blanked: all four are evicted, and only the
/// unshared ones' bytes count.
#[tokio::test]
async fn a_build_cache_preview_on_a_captured_engine_answer_leaves_shared_bytes_out() {
    let engine = Engine::start(&[(
        "/system/df",
        Reply::ok(include_str!("../testdata/prune-build-cache-captured.json")),
    )]);
    let policy = PrunePolicy {
        build_cache: true,
        dry_run: true,
        ..PrunePolicy::default()
    };
    let got = engine
        .client()
        .prune_node(&engine.cx(), &policy)
        .await
        .unwrap();
    assert_eq!(got.build_cache, Some(category(4, 233_280_706, 0)));
}

/// How a failing route answers.
#[derive(Clone, Copy)]
enum Answer {
    Refusal,
    Undecodable,
    Body(&'static str),
}

/// A policy pruning (or planning) one category.
fn only(category: &str, dry_run: bool) -> PrunePolicy {
    PrunePolicy {
        containers: category == "containers",
        networks: category == "networks",
        images: category == "images",
        build_cache: category == "build cache",
        volumes: category == "volumes",
        dry_run,
        ..PrunePolicy::default()
    }
}

/// Runs each case with its route answering as given; a `want` ending in `": "` is a decode
/// failure, whose decoder words are serde's, so only moby's prefix is compared.
async fn assert_failures(cases: &[(&str, bool, &'static str, Answer, &str)]) {
    for &(category, dry_run, path, answer, want) in cases {
        let reply = match answer {
            Answer::Refusal => Reply::error(500, "boom"),
            Answer::Undecodable => Reply::ok(r#"{"SpaceReclaimed":"x"}"#),
            Answer::Body(body) => Reply::ok(body),
        };
        let mut routes = prune_routes();
        routes.retain(|(route, _)| *route != path);
        routes.push((path, reply));
        let engine = Engine::start(&routes);
        let error = engine
            .client()
            .prune_node(&engine.cx(), &only(category, dry_run))
            .await
            .unwrap_err()
            .to_string();
        if want.ends_with(": ") {
            assert!(error.starts_with(want), "{path}: {error}");
        } else {
            assert_eq!(error, want, "{path}");
        }
    }
}

/// A real run's failures under the names Go puts on them, the texts from a Go run (portgen).
#[tokio::test]
async fn prune_failures_read_as_go_writes_them() {
    use Answer::{Refusal, Undecodable};
    assert_failures(&[
        (
            "containers",
            false,
            "/containers/prune",
            Refusal,
            "prune containers: containers prune: Error response from daemon: boom",
        ),
        (
            "containers",
            false,
            "/containers/prune",
            Undecodable,
            "prune containers: containers prune: Error retrieving disk usage: ",
        ),
        (
            "containers",
            false,
            "/containers/json",
            Refusal,
            "prune containers: count protected containers: list containers: Error response from \
             daemon: boom",
        ),
        (
            "images",
            false,
            "/images/prune",
            Refusal,
            "prune images: images prune: Error response from daemon: boom",
        ),
        (
            "images",
            false,
            "/images/prune",
            Undecodable,
            "prune images: images prune: Error retrieving disk usage: ",
        ),
        (
            "images",
            false,
            "/containers/json",
            Refusal,
            "prune images: count protected images: list containers: Error response from daemon: \
             boom",
        ),
        (
            "images",
            false,
            "/images/json",
            Refusal,
            "prune images: count protected images: list images: Error response from daemon: boom",
        ),
        (
            "build cache",
            false,
            "/build/prune",
            Refusal,
            "prune build cache: build cache prune: Error response from daemon: boom",
        ),
        (
            "build cache",
            false,
            "/build/prune",
            Undecodable,
            "prune build cache: build cache prune: error retrieving disk usage: ",
        ),
        (
            "volumes",
            false,
            "/volumes/prune",
            Refusal,
            "prune volumes: volumes prune: Error response from daemon: boom",
        ),
        (
            "volumes",
            false,
            "/volumes/prune",
            Undecodable,
            "prune volumes: volumes prune: error retrieving volume prune report: ",
        ),
    ])
    .await;
}

/// A network prune's failures, the same way.
#[tokio::test]
async fn prune_network_failures_read_as_go_writes_them() {
    use Answer::{Body, Refusal};
    assert_failures(&[
        (
            "networks",
            false,
            "/networks",
            Refusal,
            "prune networks: list networks: Error response from daemon: boom",
        ),
        (
            "networks",
            false,
            "/networks/n-free",
            Refusal,
            "prune networks: inspect network \"free\": network inspect: Error response from \
             daemon: boom",
        ),
        (
            "networks",
            false,
            "/networks",
            Body(r#"[{"Name":"x","Id":"n-x","Created":"yesterday","Scope":"local"}]"#),
            "prune networks: list networks: ",
        ),
    ])
    .await;
}

/// A plan's failures, the same way.
#[tokio::test]
async fn prune_plan_failures_read_as_go_writes_them() {
    use Answer::{Body, Refusal};
    assert_failures(&[
        (
            "containers",
            true,
            "/containers/json",
            Refusal,
            "prune containers: list containers: Error response from daemon: boom",
        ),
        (
            "images",
            true,
            "/images/json",
            Body("{}"),
            "prune images: list images: ",
        ),
        (
            "images",
            true,
            "/containers/json",
            Refusal,
            "prune images: list containers: Error response from daemon: boom",
        ),
        (
            "build cache",
            true,
            "/system/df",
            Refusal,
            "prune build cache: disk usage: Error response from daemon: boom",
        ),
        (
            "volumes",
            true,
            "/system/df",
            Refusal,
            "prune volumes: disk usage: Error response from daemon: boom",
        ),
    ])
    .await;
}

/// The result as the agent reports it: Go's JSON names, a disabled category and a zero
/// protected count left out.
#[test]
fn prune_result_json() {
    let result = PruneResult {
        containers: Some(category(2, 1000, 1)),
        build_cache: Some(category(0, 0, 0)),
        ..PruneResult::default()
    };
    assert_eq!(
        serde_json::to_string(&result).unwrap(),
        r#"{"containers":{"count":2,"spaceReclaimed":1000,"protectedSkipped":1},"buildCache":{"count":0,"spaceReclaimed":0}}"#
    );
}
