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

use std::time::Duration;

use jiff::SignedDuration;

use super::*;
use crate::config::{DigestRefresh, ImageScan, ImageScanNotify, Prune};

fn maintenance() -> Maintenance {
    Maintenance {
        timezone: "UTC".to_owned(),
        digest_refresh: DigestRefresh::default(),
        image_scan: ImageScan::default(),
        prune: Prune::default(),
    }
}

fn job(jobs: &[JobDefinition], name: &str) -> JobDefinition {
    jobs.iter()
        .find(|job| job.name == name)
        .cloned()
        .unwrap_or_else(|| panic!("no {name} job"))
}

/// Go: `TestJobsFromConfig_ReturnsAllJobsEvenWhenDisabled`
#[test]
fn every_job_is_returned_even_when_disabled() {
    let mut config = maintenance();
    config.digest_refresh.schedule = "0 4 * * *".to_owned();
    config.image_scan.schedule = "30 8 * * *".to_owned();
    config.prune.schedule = "30 4 * * 0".to_owned();
    let jobs = jobs_from_config(&config).expect("jobs");
    assert_eq!(jobs.len(), 3);
    let refresh = job(&jobs, JOB_NAME_DIGEST_REFRESH);
    assert!(!refresh.enabled);
    assert_eq!(refresh.job_type, JobType::DigestRefresh);
    assert_eq!(refresh.source, "file");
    assert_eq!(job(&jobs, JOB_NAME_IMAGE_SCAN).job_type, JobType::Scan);
    let prune = job(&jobs, JOB_NAME_PRUNE);
    assert!(!prune.enabled);
    assert_eq!(prune.job_type, JobType::Prune);
    assert_eq!(prune.source, "file");
}

/// Go: `TestJobsFromConfig_PruneCarriesConfigThrough`
#[test]
fn the_prune_carries_its_config_through() {
    let mut config = maintenance();
    config.prune.enabled = true;
    config.prune.schedule = "30 4 * * 0".to_owned();
    config.prune.targets.nodes = vec!["node-1".to_owned(), "node-2".to_owned()];
    config.prune.policy.until = SignedDuration::from_hours(168);
    config.prune.policy.containers = true;
    config.prune.concurrency_per_node = 2;
    config.prune.jitter = SignedDuration::from_mins(5);
    let prune = job(&jobs_from_config(&config).expect("jobs"), JOB_NAME_PRUNE);
    assert_eq!(prune.concurrency, 2);
    assert_eq!(prune.jitter, Duration::from_mins(5));
    assert_eq!(prune.prune_targets.nodes, ["node-1", "node-2"]);
    assert!(prune.prune_policy.containers);
    assert_eq!(prune.prune_policy.until, SignedDuration::from_hours(168));
}

/// Go: `TestJobsFromConfig_PruneDefaultsConcurrencyToOne`
#[test]
fn the_prune_concurrency_is_at_least_one() {
    let mut config = maintenance();
    config.prune.schedule = "30 4 * * 0".to_owned();
    config.prune.concurrency_per_node = 0;
    let prune = job(&jobs_from_config(&config).expect("jobs"), JOB_NAME_PRUNE);
    assert_eq!(prune.concurrency, 1);
}

/// Go: `TestJobsFromConfig_DefaultsConcurrencyToOne`
#[test]
fn the_refresh_concurrency_is_at_least_one() {
    let mut config = maintenance();
    config.digest_refresh.schedule = "0 4 * * *".to_owned();
    config.digest_refresh.concurrency = 0;
    let refresh = job(
        &jobs_from_config(&config).expect("jobs"),
        JOB_NAME_DIGEST_REFRESH,
    );
    assert_eq!(refresh.concurrency, 1);
}

/// The refresh carries its rollout timeout; the scan and the prune wait on no rollout.
#[test]
fn the_refresh_carries_its_rollout_timeout() {
    let mut config = maintenance();
    config.digest_refresh.rollout_timeout = SignedDuration::from_mins(7);
    let jobs = jobs_from_config(&config).expect("jobs");
    assert_eq!(
        job(&jobs, JOB_NAME_DIGEST_REFRESH).rollout_timeout,
        Duration::from_mins(7)
    );
    assert_eq!(
        job(&jobs, JOB_NAME_IMAGE_SCAN).rollout_timeout,
        Duration::ZERO
    );
    assert_eq!(job(&jobs, JOB_NAME_PRUNE).rollout_timeout, Duration::ZERO);
}

/// Go: `TestJobsFromConfig_InvalidTimezone`
#[test]
fn an_unknown_zone_is_refused() {
    let mut config = maintenance();
    config.timezone = "Not/A_Zone".to_owned();
    assert_eq!(
        jobs_from_config(&config)
            .map(drop)
            .map_err(|error| error.to_string()),
        Err("load maintenance timezone \"Not/A_Zone\": unknown time zone Not/A_Zone".to_owned())
    );
}

/// Go: `TestJobsFromConfig_ImageScanNotifyAndStaleAfterPropagate`
#[test]
fn the_scan_carries_its_notify_and_stale_after() {
    let mut config = maintenance();
    config.image_scan = ImageScan {
        enabled: true,
        schedule: "30 8 * * *".to_owned(),
        notify: ImageScanNotify {
            on_success: true,
            on_failure: true,
        },
        stale_after: SignedDuration::from_hours(24),
        ..ImageScan::default()
    };
    let scan = job(
        &jobs_from_config(&config).expect("jobs"),
        JOB_NAME_IMAGE_SCAN,
    );
    assert!(scan.notify.on_success);
    assert!(scan.notify.on_failure);
    assert_eq!(scan.stale_after, Duration::from_hours(24));
}

/// `LoadLocation`'s forms: the empty name and `UTC` are UTC, a zoneinfo name only as its file is
/// spelled.
#[test]
fn the_zone_is_read_as_go_loads_it() {
    assert_eq!(location(""), Ok(TimeZone::UTC));
    assert_eq!(location("UTC"), Ok(TimeZone::UTC));
    if jiff::tz::db().get("Europe/Berlin").is_ok() {
        assert!(location("Europe/Berlin").is_ok());
        assert!(location("europe/berlin").is_err());
    }
}

fn labels(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs
        .iter()
        .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
        .collect()
}

/// `matchesLabels`: every include, no exclude, an empty include matching everything.
#[test]
fn labels_match_as_go_matches_them() {
    let target = labels(&[("tier", "web"), ("team", "a")]);
    assert!(matches_labels(&target, &labels(&[]), &labels(&[])));
    assert!(matches_labels(
        &target,
        &labels(&[("tier", "web")]),
        &labels(&[])
    ));
    assert!(!matches_labels(
        &target,
        &labels(&[("tier", "db")]),
        &labels(&[])
    ));
    assert!(!matches_labels(
        &target,
        &labels(&[]),
        &labels(&[("team", "a")])
    ));
    assert!(matches_labels(
        &target,
        &labels(&[("missing", "")]),
        &labels(&[])
    ));
}
