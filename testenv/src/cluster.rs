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
 *
 * Adapted from swarm-scheduler-exporter/testenv/src/cluster.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! The cluster's settings: the `RUNHOLD_TEST_*` variables read into testenv-core's
//! [`Spec`](testenv_core::dind::Spec), and the harness's log. The cluster's types are
//! testenv-core's (`testenv_core::dind`). The variables are Go's (`internal/testenv/provider.go`,
//! `dind.go`), so `make rust-test-integration` takes the same settings as `make
//! go-test-integration`.

use std::io::{self, Write as _};
use std::num::IntErrorKind;

use jiff::Timestamp;
use testenv_core::dind::{OnFailure, Spec};
use testenv_core::redact::Logger;

use crate::Error;
use crate::config::ENV_IDS;
use crate::dind::NAMES;

/// Overrides the pinned docker:dind image used for every node.
pub const ENV_DIND_IMAGE: &str = "RUNHOLD_TEST_DIND_IMAGE";
/// The number of manager nodes: only `1` is accepted, as the harness brings up one manager.
pub const ENV_MANAGERS: &str = "RUNHOLD_TEST_MANAGERS";
/// Overrides the number of worker nodes (default 2).
pub const ENV_WORKERS: &str = "RUNHOLD_TEST_WORKERS";
/// `true` keeps the cluster when bring-up or a test fails, for debugging, and labels every
/// resource [`KEEP_LABEL`](crate::config::KEEP_LABEL) so no sweep removes it.
pub const ENV_KEEP_ON_FAILURE: &str = "RUNHOLD_TEST_KEEP_ON_FAILURE";

const DEFAULT_WORKER_COUNT: usize = 2;

/// The docker:dind image every node runs unless [`ENV_DIND_IMAGE`] says otherwise: Go's
/// `defaultDinDImage`.
pub(crate) const DEFAULT_DIND_IMAGE: &str = "docker:27.5-dind";

/// The harness's log on stderr: one line per record, led by the time in UTC.
#[must_use]
pub fn new_logger() -> Logger {
    Logger::new(|line| {
        let _ = writeln!(io::stderr().lock(), "time={} {line}", Timestamp::now());
    })
}

/// A Spec built from the `RUNHOLD_TEST_*` variables `getenv` returns, with a freshly generated
/// envid, this suite's names and one manager.
///
/// # Errors
///
/// A manager count other than 1, a worker count that is not a non-negative integer, a
/// keep-on-failure value other than `true` or `false`, or no random source for the envid.
pub fn spec_from_env(getenv: impl Fn(&str) -> Option<String>) -> Result<Spec, Error> {
    let get = |key: &str| getenv(key).unwrap_or_default();

    let managers = get(ENV_MANAGERS);
    if !managers.is_empty() && managers != "1" {
        return Err(Error::new(format!(
            "{ENV_MANAGERS}={managers:?}: the harness brings up exactly one manager; unset it or \
             set it to 1"
        )));
    }

    let mut workers = DEFAULT_WORKER_COUNT;
    let raw_workers = get(ENV_WORKERS);
    if !raw_workers.is_empty() {
        let parsed: i64 = raw_workers
            .parse()
            .map_err(|error: std::num::ParseIntError| {
                let overflow = matches!(
                    error.kind(),
                    IntErrorKind::PosOverflow | IntErrorKind::NegOverflow
                );
                let reason = if overflow {
                    "value out of range"
                } else {
                    "invalid syntax"
                };
                Error::new(format!(
                    "parse {ENV_WORKERS}: strconv.Atoi: parsing {raw_workers:?}: {reason}"
                ))
            })?;
        workers = usize::try_from(parsed).map_err(|_| {
            Error::new(format!(
                "parse {ENV_WORKERS}={parsed}: worker count must not be negative"
            ))
        })?;
    }

    // Go keeps only on exactly `true` and reads anything else as false; a typo here would
    // silently remove the environment a failed run was asked to keep, so it is refused instead.
    let keep = match get(ENV_KEEP_ON_FAILURE).as_str() {
        "" | "false" => OnFailure::Remove,
        "true" => OnFailure::Keep,
        other => {
            return Err(Error::new(format!(
                "{ENV_KEEP_ON_FAILURE}={other:?}: must be true or false"
            )));
        }
    };

    let mut dind_image = get(ENV_DIND_IMAGE);
    if dind_image.is_empty() {
        DEFAULT_DIND_IMAGE.clone_into(&mut dind_image);
    }

    Ok(Spec {
        env_id: ENV_IDS.generate()?,
        dind_image,
        managers: 1,
        workers,
        keep,
        names: NAMES,
        logger: new_logger(),
    })
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;

    use testenv_core::dind::OnFailure;

    use super::spec_from_env;

    fn from_vars(vars: &[(&str, &str)]) -> Result<testenv_core::dind::Spec, String> {
        let vars: HashMap<String, String> = vars
            .iter()
            .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
            .collect();
        spec_from_env(|key| vars.get(key).cloned()).map_err(|error| error.to_string())
    }

    /// The defaults are Go's: two workers, the pinned image, nothing kept.
    #[test]
    fn defaults_are_go_s() {
        let spec = from_vars(&[]).unwrap();
        assert_eq!(spec.workers, 2);
        assert_eq!(spec.dind_image, "docker:27.5-dind");
        assert_eq!(spec.keep, OnFailure::Remove);
        // One manager and this suite's names, which testenv-core's own check accepts.
        assert_eq!(spec.managers, 1);
        assert_eq!(spec.names.keep_label, "runhold.it.keep");
        spec.check().unwrap();
    }

    /// The variables the make target exports are read; a second manager, a typo in the keep
    /// switch and a negative worker count are refused, naming the variable.
    #[test]
    fn variables_are_read_and_refused() {
        let spec = from_vars(&[
            ("RUNHOLD_TEST_MANAGERS", "1"),
            ("RUNHOLD_TEST_WORKERS", "0"),
            ("RUNHOLD_TEST_KEEP_ON_FAILURE", "true"),
            ("RUNHOLD_TEST_DIND_IMAGE", "docker:28-dind"),
        ])
        .unwrap();
        assert_eq!(spec.workers, 0);
        assert_eq!(spec.keep, OnFailure::Keep);
        assert_eq!(spec.dind_image, "docker:28-dind");
        for (key, value) in [
            ("RUNHOLD_TEST_MANAGERS", "3"),
            ("RUNHOLD_TEST_KEEP_ON_FAILURE", "1"),
            ("RUNHOLD_TEST_WORKERS", "-1"),
            ("RUNHOLD_TEST_WORKERS", "two"),
        ] {
            let error = from_vars(&[(key, value)]).unwrap_err();
            assert!(error.contains(key), "{key}={value}: {error}");
        }
    }
}
