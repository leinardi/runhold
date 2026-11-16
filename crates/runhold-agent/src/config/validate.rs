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

//! Go's rules (`validateController`, `validateTelemetry`, `validateComposeProjects`), each
//! refused rather than clamped: an operator who wrote a value is owed the answer that it was not
//! accepted. Go stops at the first; every one is reported here (difference 5). The rule texts are
//! Go's, a duration written in config-layer's form (difference 3).

use std::collections::BTreeMap;
use std::path::Path;

use config_layer::text::{duration, quote};
use config_layer::{Problem, Problems};
use jiff::SignedDuration;

use super::decode::Decoded;

/// The floor on `controller.heartbeat_interval`: below it an agent re-reports, every few seconds,
/// facts that change on the timescale of minutes, and every heartbeat costs the controller a
/// write. The controller's own liveness probe is what detects a dead socket quickly.
const MIN_HEARTBEAT_INTERVAL: SignedDuration = SignedDuration::from_secs(5);

/// The floor on a non-zero `telemetry.disk_interval`: a reading costs a statfs plus a full
/// `docker system df`, for a number that moves on the timescale of an image pull.
const MIN_DISK_INTERVAL: SignedDuration = SignedDuration::from_secs(60);

const INVALID_PROJECT: &str = "invalid compose project";

pub(super) fn validate(decoded: &Decoded, problems: &mut Problems) {
    let mut report = Report { decoded, problems };
    validate_controller(&mut report);
    validate_telemetry(&mut report);
    validate_compose_projects(&mut report);
}

struct Report<'run> {
    decoded: &'run Decoded,
    problems: &'run mut Problems,
}

impl Report<'_> {
    /// A problem at `path`, from where its value came, else the first of `fallbacks` read.
    fn push(&mut self, path: &str, fallbacks: &[&str], message: String) {
        let source = self.decoded.source(path, fallbacks);
        self.problems.push(Problem::new(path, source, message));
    }
}

fn validate_controller(report: &mut Report<'_>) {
    let heartbeat = report.decoded.config.controller.heartbeat_interval;
    if heartbeat < MIN_HEARTBEAT_INTERVAL {
        let message = format!(
            "{}: must be at least {}",
            quoted(heartbeat),
            duration(MIN_HEARTBEAT_INTERVAL)
        );
        report.push("controller.heartbeat_interval", &[], message);
    }
}

/// Zero is accepted for both intervals and means disabled: an operator who wants no sampling has
/// to be able to say so. Volumes are sized at most once per disk sample, so a positive
/// `volume_interval` shorter than a non-zero `disk_interval` claims a cadence the agent cannot
/// keep.
fn validate_telemetry(report: &mut Report<'_>) {
    let telemetry = &report.decoded.config.telemetry;
    let (disk, volume) = (telemetry.disk_interval, telemetry.volume_interval);
    let volume_rule = if volume.is_negative() {
        Some("must be 0 (disabled) or positive".to_owned())
    } else if volume.is_positive() && disk.is_positive() && volume < disk {
        Some(format!(
            "must be 0 (disabled) or at least telemetry.disk_interval ({})",
            duration(disk)
        ))
    } else {
        None
    };
    if let Some(rule) = volume_rule {
        let message = format!(
            "invalid telemetry.volume_interval {}: {rule}",
            quoted(volume)
        );
        report.push("telemetry.volume_interval", &[], message);
    }
    if !disk.is_zero() && disk < MIN_DISK_INTERVAL {
        let message = format!(
            "{}: must be 0 (disabled) or at least {}",
            quoted(disk),
            duration(MIN_DISK_INTERVAL)
        );
        report.push("telemetry.disk_interval", &[], message);
    }
}

/// Everything is refused at load rather than at refresh time: an agent that starts with a
/// malformed entry has already advertised a capability it cannot honor. Every configured path is
/// relative, so it can only resolve beneath `working_dir`.
fn validate_compose_projects(report: &mut Report<'_>) {
    let projects = &report.decoded.config.compose_projects;
    // In key order, as Go walks them, so a duplicate names the first entry that claimed the name.
    let mut seen: BTreeMap<&str, &str> = BTreeMap::new();
    for (key, project) in projects {
        let entry = format!("compose_projects.{key}");
        let mut invalid = |field: &str, message: String| {
            let path = format!("{entry}.{field}");
            report.push(
                &path,
                &[entry.as_str()],
                format!("{INVALID_PROJECT}: {message}"),
            );
        };

        let name = project.project_name.as_str();
        if name.is_empty() {
            invalid("project_name", "project_name is required".to_owned());
        } else if let Some(first) = seen.get(name) {
            invalid(
                "project_name",
                format!(
                    "project_name {} is already declared by compose_projects.{first}",
                    quote(name)
                ),
            );
        } else {
            seen.insert(name, key);
        }

        if !project.working_dir.is_absolute() {
            invalid(
                "working_dir",
                format!(
                    "working_dir {} must be absolute — a relative one resolves against the agent's \
                     working directory, which is not a property of the project",
                    quote(&project.working_dir.to_string_lossy())
                ),
            );
        }

        if project.config_files.is_empty() {
            invalid(
                "config_files",
                "config_files must name at least one file".to_owned(),
            );
        }
        for (list, paths) in [
            ("config_files", &project.config_files),
            ("env_files", &project.env_files),
        ] {
            for (index, path) in paths.iter().enumerate() {
                let item = format!("{list}[{index}]");
                if path.is_empty() {
                    invalid(&item, format!("{list} contains an empty entry"));
                } else if Path::new(path).is_absolute() {
                    let message = format!(
                        "{list} entry {} must be relative to working_dir",
                        quote(path)
                    );
                    invalid(&item, message);
                }
            }
        }
    }
}

fn quoted(value: SignedDuration) -> String {
    quote(&duration(value))
}
