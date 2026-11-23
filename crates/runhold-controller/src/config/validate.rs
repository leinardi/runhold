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

//! Go's rules (`internal/config/validate.go`), each refused rather than clamped: an operator who
//! wrote a value is owed the answer that it was not accepted. Go stops at the first; every one is
//! reported here (difference 5), each at the key it names, with Go's rule text after the key (a
//! duration written in config-layer's form, difference 3). A value that did not read is already a
//! problem, and no rule is checked on it. The four values Go's validators rewrite (an empty
//! time zone, a concurrency below 1, an empty scan mode) are rewritten first, as Go reads them.

mod auth;
pub(crate) mod cron;
mod hostnorm;
mod maintenance;
mod notifications;
mod sinks;
mod terminal;
mod url;

#[cfg(test)]
mod helper_tests;

use config_layer::text::{duration, quote};
use config_layer::{Problem, Problems};
use jiff::SignedDuration;

use super::decode::Decoded;
use super::prefix::IpPrefix;

/// The floor on `image.release_check_interval`: below it, tag listing becomes a crawl of every
/// repository.
const MIN_RELEASE_CHECK_INTERVAL: SignedDuration = SignedDuration::from_secs(15 * 60);

/// The floor on `image.release_tag_hard_limit`, above what a normal repository publishes, so the
/// limit only fires on the pathological case it exists for.
const MIN_RELEASE_TAG_HARD_LIMIT: i64 = 1000;

/// The floor on `agents.ping_interval`, so a session is not a per-second probe exchange.
const MIN_AGENT_PING_INTERVAL: SignedDuration = SignedDuration::from_secs(5);

/// The floor on `agents.ping_timeout`, so a loaded agent can plausibly answer in time.
const MIN_AGENT_PING_TIMEOUT: SignedDuration = SignedDuration::from_secs(1);

/// The disk-pressure percentages a reading can cross: 0 would flag every node, 101 none.
const DISK_USED_PERCENT: std::ops::RangeInclusive<i64> = 1..=100;

/// Controller routes a metrics endpoint may not shadow.
const RESERVED_METRICS_PATHS: &[&str] = &["/healthz", "/readyz"];

pub(super) fn validate(decoded: &mut Decoded, problems: &mut Problems) {
    maintenance::normalize(&mut decoded.config.maintenance);
    let mut report = Report { decoded, problems };
    validate_server(&mut report);
    auth::validate(&mut report);
    validate_image(&mut report);
    validate_agents(&mut report);
    validate_telemetry(&mut report);
    maintenance::validate(&mut report);
    notifications::validate(&mut report);
    validate_retentions(&mut report);
    terminal::validate(&mut report);
    validate_metrics(&mut report);
    sinks::validate_audit(&mut report);
    sinks::validate_registries(&mut report);
}

struct Report<'run> {
    decoded: &'run Decoded,
    problems: &'run mut Problems,
}

impl<'run> Report<'run> {
    /// A problem at `path`, from where its value came, else the first of `fallbacks` read;
    /// nothing when `path` did not read.
    fn push(&mut self, path: &str, fallbacks: &[&str], message: impl Into<String>) {
        if self.decoded.is_refused(path) {
            return;
        }
        let source = self.decoded.source(path, fallbacks);
        self.problems.push(Problem::new(path, source, message));
    }

    /// Whether every one of `paths` read, so a rule across them can be checked.
    fn all_read(&self, paths: &[&str]) -> bool {
        paths.iter().all(|path| !self.decoded.is_refused(path))
    }

    /// The configuration, borrowed for the whole run rather than from the report, so a rule can
    /// read it and push problems.
    const fn config(&self) -> &'run super::ControllerConfig {
        &self.decoded.config
    }

    /// A rule that `value` (at `path`) is positive, in Go's words.
    fn positive(&mut self, path: &str, value: SignedDuration) {
        if !value.is_positive() {
            self.push(
                path,
                &[],
                format!("{}: must be a positive duration", quoted(value)),
            );
        }
    }

    /// A rule that `value` (at `path`) is at least `floor`, in Go's words.
    fn at_least(&mut self, path: &str, value: SignedDuration, floor: SignedDuration) -> bool {
        if value < floor {
            let message = format!("{}: must be at least {}", quoted(value), duration(floor));
            self.push(path, &[], message);
            return false;
        }
        true
    }
}

/// A duration as Go's `%q` writes one, in config-layer's form (difference 3).
fn quoted(value: SignedDuration) -> String {
    quote(&duration(value))
}

fn validate_server(report: &mut Report<'_>) {
    let proxies = &report.config().server.trusted_proxies;
    for (index, cidr) in proxies.iter().enumerate() {
        if let Err(error) = IpPrefix::parse(cidr) {
            let path = format!("server.trusted_proxies[{index}]");
            let message = format!("{}: must be a CIDR network: {error}", quote(cidr));
            report.push(&path, &[], message);
        }
    }
}

fn validate_image(report: &mut Report<'_>) {
    let image = &report.config().image;
    report.at_least(
        "image.release_check_interval",
        image.release_check_interval,
        MIN_RELEASE_CHECK_INTERVAL,
    );
    if image.release_tag_hard_limit < MIN_RELEASE_TAG_HARD_LIMIT {
        let message = format!(
            "{}: must be at least {MIN_RELEASE_TAG_HARD_LIMIT}",
            image.release_tag_hard_limit
        );
        report.push("image.release_tag_hard_limit", &[], message);
    }
}

/// The timeout stays strictly below the interval: a probe still awaiting its answer when the
/// next one is sent would make "two consecutive misses" count overlapping probes.
fn validate_agents(report: &mut Report<'_>) {
    let (interval_path, timeout_path) = ("agents.ping_interval", "agents.ping_timeout");
    let agents = &report.config().agents;
    let interval = report.at_least(interval_path, agents.ping_interval, MIN_AGENT_PING_INTERVAL);
    let timeout = report.at_least(timeout_path, agents.ping_timeout, MIN_AGENT_PING_TIMEOUT);
    if interval
        && timeout
        && report.all_read(&[interval_path, timeout_path])
        && agents.ping_timeout >= agents.ping_interval
    {
        let message = format!(
            "{}: must be less than agents.ping_interval {}",
            quoted(agents.ping_timeout),
            quoted(agents.ping_interval)
        );
        report.push(timeout_path, &[], message);
    }
}

/// Equal thresholds would leave the warn band empty, so an operator would only ever be told once
/// the disk is already critical.
fn validate_telemetry(report: &mut Report<'_>) {
    let telemetry = &report.config().telemetry;
    let disk = &telemetry.disk;
    let mut in_range = true;
    for (key, value) in [
        ("warn_used_percent", disk.warn_used_percent),
        ("critical_used_percent", disk.critical_used_percent),
    ] {
        if !DISK_USED_PERCENT.contains(&value) {
            in_range = false;
            let message = format!(
                "{value}: must be between {} and {}",
                DISK_USED_PERCENT.start(),
                DISK_USED_PERCENT.end()
            );
            report.push(&format!("telemetry.disk.{key}"), &[], message);
        }
    }
    let (warn, critical) = (
        "telemetry.disk.warn_used_percent",
        "telemetry.disk.critical_used_percent",
    );
    if in_range
        && report.all_read(&[warn, critical])
        && disk.warn_used_percent >= disk.critical_used_percent
    {
        let message = format!(
            "{}: must be less than critical_used_percent {}",
            disk.warn_used_percent, disk.critical_used_percent
        );
        report.push(warn, &[], message);
    }
    report.positive("telemetry.disk.stale_after", disk.stale_after);
    report.positive(
        "telemetry.container.restart_recent_window",
        telemetry.container.restart_recent_window,
    );
}

/// Zero is not "disabled" for any of these: an unbounded retention lets its table grow without
/// limit, and a zero freshness or observation window removes the guard it exists for.
fn validate_retentions(report: &mut Report<'_>) {
    let config = report.config();
    report.positive(
        "inventory.completeness_stale_after",
        config.inventory.completeness_stale_after,
    );
    report.positive(
        "resources.reclaim_candidate_after",
        config.resources.reclaim_candidate_after,
    );
    for (name, sweep) in [
        ("events", config.events),
        ("tasks", config.tasks),
        ("service_update_history", config.service_update_history),
    ] {
        report.positive(&format!("{name}.retention"), sweep.retention);
        report.positive(&format!("{name}.prune_interval"), sweep.prune_interval);
    }
}

/// A disabled endpoint is never mounted, so its path is not checked.
fn validate_metrics(report: &mut Report<'_>) {
    let prometheus = &report.config().metrics.prometheus;
    if !prometheus.enabled {
        return;
    }
    let path = prometheus.path.as_str();
    let rule = if !path.starts_with('/') {
        "must be an absolute path starting with /"
    } else if RESERVED_METRICS_PATHS.contains(&path) || path == "/api" || path.starts_with("/api/")
    {
        "must not shadow a controller route (/healthz, /readyz, /api/*)"
    } else {
        return;
    };
    report.push(
        "metrics.prometheus.path",
        &["metrics.prometheus.enabled"],
        format!("{}: {rule}", quote(path)),
    );
}
