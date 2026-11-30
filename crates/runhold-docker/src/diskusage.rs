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

//! What a prune would free (`internal/dockerclient/diskusage.go`), read from `GET /system/df` in
//! either of its shapes, as moby's `DiskUsage` reads it.

use std::collections::BTreeMap;

use runhold_protocol::go_json::GoTime;
use serde::Deserialize;

use crate::client::{Client, Negotiation, less_than};
use crate::context::CallContext;
use crate::error::Error;

/// A running container's state: its writable layer is not reclaimable.
const CONTAINER_STATE_RUNNING: &str = "running";

/// The API from which `GET /system/df` answers per category (moby's `versions.LessThan(…,
/// "1.52")`).
const CATEGORY_SHAPE_API_VERSION: &str = "1.52";

/// What each prune category would free on this engine, in bytes (`ReclaimableUsage`).
///
/// A plan, not a measurement of the disk: what Docker believes it could release, computed as
/// `docker system df` computes reclaimable. An object in use is not reclaimable, and bytes another
/// category already counted are not counted again.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct ReclaimableUsage {
    /// Image layers no container uses.
    pub images: i64,
    /// Stopped containers' writable layers.
    pub containers: i64,
    /// Unreferenced volumes of known size; zero when not asked for.
    pub volumes: i64,
    /// Unused build-cache records with bytes of their own.
    pub build_cache: i64,
}

/// What one [`Client::disk_usage`] call measures (`DiskUsageOptions`).
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct DiskUsageOptions {
    /// Includes the volume category. Sizing volumes makes the daemon walk every volume directory,
    /// almost the whole cost of the call; left out, `volumes` reads zero, which is no measurement.
    pub volumes: bool,
}

/// moby's `DiskUsageResult`, the parts read here.
#[derive(Debug, Default)]
pub(crate) struct DiskUsage {
    /// Every layer on disk: `LayersSize` before API 1.52, the image category's `TotalSize` from it.
    pub(crate) images_total_size: i64,
    /// The daemon's own image figure, `ImageUsage.Reclaimable`, from API 1.52; none before it.
    pub(crate) images_reclaimable: Option<i64>,
    pub(crate) images: Vec<ImageSummary>,
    pub(crate) containers: Vec<ContainerSummary>,
    pub(crate) volumes: Vec<Volume>,
    pub(crate) build_cache: Vec<CacheRecord>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct ImageSummary {
    pub(crate) containers: i64,
    pub(crate) size: i64,
    pub(crate) shared_size: i64,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct ContainerSummary {
    pub(crate) state: String,
    pub(crate) size_rw: i64,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct Volume {
    pub(crate) driver: String,
    pub(crate) options: Option<BTreeMap<String, String>>,
    pub(crate) labels: Option<BTreeMap<String, String>>,
    pub(crate) usage_data: Option<UsageData>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct UsageData {
    pub(crate) ref_count: i64,
    pub(crate) size: i64,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct CacheRecord {
    pub(crate) in_use: bool,
    pub(crate) shared: bool,
    pub(crate) size: i64,
    pub(crate) created_at: GoTime,
    pub(crate) last_used_at: Option<GoTime>,
}

/// The answer before API 1.52 (moby's `legacyDiskUsage`).
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct LegacyAnswer {
    layers_size: i64,
    images: Option<Vec<ImageSummary>>,
    containers: Option<Vec<ContainerSummary>>,
    volumes: Option<Vec<Volume>>,
    build_cache: Option<Vec<CacheRecord>>,
}

/// The answer from API 1.52 (moby's `system.DiskUsage`): one object per category.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct CategoryAnswer {
    #[serde(rename = "ImageUsage")]
    images: Option<Category<ImageSummary>>,
    #[serde(rename = "ContainerUsage")]
    containers: Option<Category<ContainerSummary>>,
    #[serde(rename = "VolumeUsage")]
    volumes: Option<Category<Volume>>,
    #[serde(rename = "BuildCacheUsage")]
    build_cache: Option<Category<CacheRecord>>,
}

#[derive(Debug, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Category<T> {
    total_size: i64,
    reclaimable: Option<i64>,
    items: Option<Vec<T>>,
}

impl<T> Default for Category<T> {
    fn default() -> Self {
        Self {
            total_size: 0,
            reclaimable: None,
            items: None,
        }
    }
}

impl Client {
    /// What a prune would free, per category (`DiskUsage`). Read-only, and one call, since the
    /// daemon computes the whole answer in one pass; the volume category joins it only when
    /// asked for.
    ///
    /// # Errors
    ///
    /// When the engine refuses or its answer does not decode (`disk usage: …`).
    pub async fn disk_usage(
        &self,
        cx: &CallContext,
        options: DiskUsageOptions,
    ) -> Result<ReclaimableUsage, Error> {
        let usage = self
            .system_df(cx, "disk usage", disk_usage_query(options.volumes))
            .await?;
        let containers = usage
            .containers
            .iter()
            .filter(|container| container.state != CONTAINER_STATE_RUNNING)
            .map(|container| container.size_rw)
            .sum();
        // A volume of unknown size is left out rather than counted as free space.
        let volumes = usage
            .volumes
            .iter()
            .filter_map(|volume| volume.usage_data.as_ref())
            .filter(|data| data.ref_count == 0 && data.size > 0)
            .map(|data| data.size)
            .sum();
        Ok(ReclaimableUsage {
            images: reclaimable_image_bytes(&usage),
            containers,
            volumes,
            build_cache: reclaimable_build_cache_bytes(&usage),
        })
    }

    /// moby's `DiskUsage` with the categories and the verbose flag `query` names, as moby writes
    /// them. A query must name its categories (one that names none makes the daemon walk them all,
    /// volumes included) and ask for verbose, which makes an API 1.52+ daemon list the objects
    /// every figure is computed from.
    pub(crate) async fn system_df(
        &self,
        cx: &CallContext,
        context: &str,
        query: &str,
    ) -> Result<DiskUsage, Error> {
        let settled = self.settled(cx, Negotiation::Lenient).await?;
        let body = self
            .send(cx, context, &settled, "/system/df", query)
            .await?;
        let version = settled.version.as_str();
        // moby wraps a decode failure as "retrieving disk usage: %v".
        let decode =
            |error: serde_json::Error| Error::decode("retrieving disk usage", &error).wrap(context);
        if less_than(version, CATEGORY_SHAPE_API_VERSION) {
            let answer: LegacyAnswer = crate::client::first_value(&body).map_err(decode)?;
            return Ok(DiskUsage {
                images_total_size: answer.layers_size,
                images_reclaimable: None,
                images: answer.images.unwrap_or_default(),
                containers: answer.containers.unwrap_or_default(),
                volumes: answer.volumes.unwrap_or_default(),
                build_cache: answer.build_cache.unwrap_or_default(),
            });
        }
        let answer: CategoryAnswer = crate::client::first_value(&body).map_err(decode)?;
        let images = answer.images.unwrap_or_default();
        Ok(DiskUsage {
            images_total_size: images.total_size,
            images_reclaimable: images.reclaimable,
            images: images.items.unwrap_or_default(),
            containers: items(answer.containers),
            volumes: items(answer.volumes),
            build_cache: items(answer.build_cache),
        })
    }
}

fn items<T>(category: Option<Category<T>>) -> Vec<T> {
    category
        .and_then(|category| category.items)
        .unwrap_or_default()
}

/// The query moby writes for `diskUsageRequest(opts)`: the categories in its order, then
/// `verbose=1`.
fn disk_usage_query(volumes: bool) -> &'static str {
    if volumes {
        "type=container&type=image&type=volume&type=build-cache&verbose=1"
    } else {
        "type=container&type=image&type=build-cache&verbose=1"
    }
}

/// `docker system df`'s build-cache figure: the unused records holding bytes of their own. A
/// shared record's bytes are image layers the image figure already counted
/// (`reclaimableBuildCacheBytes`).
fn reclaimable_build_cache_bytes(usage: &DiskUsage) -> i64 {
    usage
        .build_cache
        .iter()
        .filter(|record| !record.in_use && !record.shared && record.size > 0)
        .map(|record| record.size)
        .sum()
}

/// `docker system df`'s image figure. From API 1.52 the daemon computes it and `docker system df`
/// prints the daemon's (QA-200): summed from the listed images, the in-use images' shared layers
/// read as reclaimable, 20 GB too many on a busy engine. Before it, the CLI's own sum: every layer
/// on disk, less what the images in use occupy on their own, clamped at zero
/// (`reclaimableImageBytes`). A size of -1, never computed, is skipped.
fn reclaimable_image_bytes(usage: &DiskUsage) -> i64 {
    if let Some(reclaimable) = usage.images_reclaimable {
        return reclaimable.max(0);
    }
    let in_use: i64 = usage
        .images
        .iter()
        .filter(|image| image.containers > 0 && image.size > 0)
        .map(|image| {
            let exclusive = image.size - image.shared_size.max(0);
            exclusive.max(0)
        })
        .sum();
    (usage.images_total_size - in_use).max(0)
}

#[cfg(test)]
mod tests {
    use docker_client::test_util::Reply;

    use super::*;
    use crate::test_support::Engine;

    const GIB: i64 = 1 << 30;

    /// Go's `pinDiskUsage`: an API 1.47 answer.
    const LEGACY: &str = include_str!("../testdata/disk-usage-1.47.json");
    /// Go's `modernDiskUsage`: the same state in the API 1.52+ shape, its daemon totals set to
    /// figures nothing should agree with. Only the image category's `Reclaimable` is read
    /// (QA-200).
    const CATEGORIES: &str = include_str!("../testdata/disk-usage-1.52.json");

    fn image(size: i64, shared_size: i64, containers: i64) -> ImageSummary {
        ImageSummary {
            containers,
            size,
            shared_size,
        }
    }

    fn record(size: i64, in_use: bool, shared: bool) -> CacheRecord {
        CacheRecord {
            in_use,
            shared,
            size,
            ..CacheRecord::default()
        }
    }

    /// Go: `TestReclaimableImageBytes`
    #[test]
    fn reclaimable_image_bytes_cases() {
        let cases = [
            (
                "a shared layer is counted once, not once per image",
                6 * GIB,
                vec![image(5 * GIB, 4 * GIB, 1), image(5 * GIB, 4 * GIB, 0)],
                5 * GIB,
            ),
            (
                "an image with no container is entirely reclaimable",
                3 * GIB,
                vec![image(3 * GIB, 0, 0)],
                3 * GIB,
            ),
            (
                "an image with a stopped container is not reclaimable",
                3 * GIB,
                vec![image(3 * GIB, 0, 1)],
                0,
            ),
            (
                "an uncomputed size is skipped rather than subtracted",
                2 * GIB,
                vec![image(-1, -1, 1)],
                2 * GIB,
            ),
            (
                "a disagreement between the totals clamps at zero",
                GIB,
                vec![image(4 * GIB, 0, 1)],
                0,
            ),
            (
                "an engine with no images has nothing to reclaim",
                0,
                vec![],
                0,
            ),
        ];
        for (name, total, images, want) in cases {
            let usage = DiskUsage {
                images_total_size: total,
                images,
                ..DiskUsage::default()
            };
            assert_eq!(reclaimable_image_bytes(&usage), want, "{name}");
        }
    }

    /// Go: `TestReclaimableBuildCacheBytes`
    #[test]
    fn reclaimable_build_cache_bytes_cases() {
        let cases = [
            (
                "a shared record is left to the image figure that already counted it",
                vec![record(6 * GIB, false, true), record(3 * GIB, false, false)],
                3 * GIB,
            ),
            (
                "an unused private record is reclaimable",
                vec![record(2 * GIB, false, false)],
                2 * GIB,
            ),
            (
                "a record in use is not reclaimable",
                vec![record(2 * GIB, true, false)],
                0,
            ),
            (
                "a record both in use and shared is skipped once",
                vec![record(2 * GIB, true, true)],
                0,
            ),
            (
                "records with no size of their own contribute nothing",
                vec![
                    record(0, false, false),
                    record(-1, false, false),
                    record(GIB, false, false),
                ],
                GIB,
            ),
            (
                "an engine with no build cache has nothing to reclaim",
                vec![],
                0,
            ),
        ];
        for (name, build_cache, want) in cases {
            let usage = DiskUsage {
                build_cache,
                ..DiskUsage::default()
            };
            assert_eq!(reclaimable_build_cache_bytes(&usage), want, "{name}");
        }
    }

    /// Go: `TestDiskUsageRequest`, as the query it puts on the wire.
    ///
    /// Go: `TestWirePin_DiskUsage`, in moby's own order of the values (Go's pin sorts them, W11).
    #[tokio::test]
    async fn disk_usage_request() {
        for (volumes, want) in [
            (
                false,
                "GET /v1.47/system/df?type=container&type=image&type=build-cache&verbose=1",
            ),
            (
                true,
                "GET /v1.47/system/df?type=container&type=image&type=volume&type=build-cache&verbose=1",
            ),
        ] {
            let engine = Engine::start(&[("/system/df", Reply::ok(LEGACY))]);
            engine
                .client()
                .disk_usage(&engine.cx(), DiskUsageOptions { volumes })
                .await
                .unwrap();
            assert_eq!(engine.sent(), [want], "volumes {volumes}");
        }
    }

    /// Go: `TestComputedPin_DiskUsage`
    #[tokio::test]
    async fn computed_pin_disk_usage() {
        let engine = Engine::start(&[("/system/df", Reply::ok(LEGACY))]);
        let got = engine
            .client()
            .disk_usage(&engine.cx(), DiskUsageOptions { volumes: true })
            .await
            .unwrap();
        assert_eq!(got, PIN_WANT);
    }

    const PIN_WANT: ReclaimableUsage = ReclaimableUsage {
        images: 5000,
        containers: 287,
        volumes: 766,
        build_cache: 380,
    };

    /// Go: `TestDiskUsage_SameFiguresInBothResponseShapes`, but for images: from API 1.52 the
    /// image figure is the daemon's `ImageUsage.Reclaimable`, the one `docker system df` prints
    /// (QA-200). Every other category is still summed from the listed objects.
    #[tokio::test]
    async fn disk_usage_same_figures_in_both_response_shapes() {
        for version in ["1.52", "1.56"] {
            let engine = Engine::start_with_env(
                &[("/system/df", Reply::ok(CATEGORIES))],
                &[("DOCKER_API_VERSION", version)],
            );
            let got = engine
                .client()
                .disk_usage(&engine.cx(), DiskUsageOptions { volumes: true })
                .await
                .unwrap();
            let want = ReclaimableUsage {
                images: 987_654_321,
                ..PIN_WANT
            };
            assert_eq!(got, want, "API {version}");
        }
    }

    #[tokio::test]
    async fn an_undecodable_answer_reads_as_moby_writes_it() {
        let engine = Engine::start(&[("/system/df", Reply::ok(r#"{"LayersSize":"6000"}"#))]);
        let error = engine
            .client()
            .disk_usage(&engine.cx(), DiskUsageOptions::default())
            .await
            .unwrap_err();
        assert!(
            error
                .to_string()
                .starts_with("disk usage: retrieving disk usage: "),
            "{error}"
        );
    }
}
