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

//! What a run is expected to prove, beyond its own tally: the run [`Mode`], read from
//! [`ENV_IDENTITY_ONLY`] and [`ENV_EXPECT_MANIFEST`] before the cluster comes up.
//!
//! A cell of the port matrix whose controller serves only part of the API runs the tests it
//! should pass and nothing else. A `--run` pattern alone cannot certify that: a test that skips
//! passes the tally, and a pattern that drifts from the list runs more or fewer tests than meant.
//! A [`Manifest`] names the cell's tests, and the run fails unless every listed test ran and
//! passed and no other test ran ([`Manifest::check_outcomes`]). The runner records each test's
//! [`Outcome`] itself ([`run_recorded`]), so the check does not depend on parsing the run's log.
//!
//! # Manifest format
//!
//! One top-level test name per line, each exactly the name of a test of the suite, with no
//! leading or trailing whitespace and no `\r`. Blank lines, comments and duplicates are refused,
//! as is a file that lists no test; the final newline is optional. Order does not matter. A
//! manifest that does not parse, or cannot be read, is refused before any test starts.

use std::collections::BTreeSet;
use std::path::{Path, PathBuf};

use testenv_core::context::Context;
use testenv_core::run_filter::RunFilter;
use testenv_core::testing::{Outcome, Runner, Tally, TallyStyle, Test};

use crate::Error;

/// `true` proves each binary's identity and exits without sweeping, starting the cluster or
/// running any test; unset, empty or `false` runs the suite.
pub const ENV_IDENTITY_ONLY: &str = "RUNHOLD_TEST_IDENTITY_ONLY";
/// The path of a [`Manifest`] the run must match exactly.
pub const ENV_EXPECT_MANIFEST: &str = "RUNHOLD_TEST_EXPECT_MANIFEST";

/// The exact line an identity-only run prints once the identities are proved, for a caller to
/// check that the mode it asked for is the one that ran.
pub const IDENTITY_ONLY_LINE: &str = "identity only";

/// What a run does after the binaries have proved their identity.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Mode {
    /// The selected tests, judged by their tally.
    Suite,
    /// Nothing: the run ends after the identity check.
    IdentityOnly,
    /// The selected tests, which must be exactly the manifest's and must all pass.
    Manifest(Manifest),
}

impl Mode {
    /// The mode `getenv` describes, for a suite whose tests are `known`. `getenv` returns
    /// `None` for an unset variable only; a value that is not Unicode should reach it lossily, so
    /// that it is refused rather than read as unset.
    ///
    /// # Errors
    ///
    /// An [`ENV_IDENTITY_ONLY`] value other than `true`, `false` or empty; an
    /// [`ENV_EXPECT_MANIFEST`] that is set but empty, cannot be read or does not parse
    /// ([`Manifest::read`]); or both modes at once.
    pub fn from_env(
        getenv: impl Fn(&str) -> Option<String>,
        known: &[&str],
    ) -> Result<Self, Error> {
        // As RUNHOLD_TEST_KEEP_ON_FAILURE: a typo is refused, never read as either value.
        let identity_only = match getenv(ENV_IDENTITY_ONLY).as_deref() {
            None | Some("" | "false") => false,
            Some("true") => true,
            Some(other) => {
                return Err(Error::new(format!(
                    "{ENV_IDENTITY_ONLY}={other:?}: must be true or false"
                )));
            }
        };
        // Unlike the other variables, an empty value is not read as unset: a manifest path
        // that expanded to nothing would otherwise turn the check off without a word.
        let manifest = match getenv(ENV_EXPECT_MANIFEST) {
            None => None,
            Some(path) if path.is_empty() => {
                return Err(Error::new(format!(
                    "{ENV_EXPECT_MANIFEST} is set but empty: name a manifest or unset it"
                )));
            }
            Some(path) => Some(Manifest::read(Path::new(&path), known)?),
        };
        match (identity_only, manifest) {
            (true, Some(_)) => Err(Error::new(format!(
                "{ENV_IDENTITY_ONLY}=true runs no test, so {ENV_EXPECT_MANIFEST} cannot be met: \
                 set one of them"
            ))),
            (true, None) => Ok(Self::IdentityOnly),
            (false, Some(manifest)) => Ok(Self::Manifest(manifest)),
            (false, None) => Ok(Self::Suite),
        }
    }
}

/// The top-level tests a run must run and pass, and only those.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Manifest {
    path: PathBuf,
    names: BTreeSet<String>,
}

impl Manifest {
    /// Reads and parses the manifest at `path` ([`Manifest::parse`]).
    ///
    /// # Errors
    ///
    /// It cannot be read as UTF-8 text, or does not parse.
    pub fn read(path: &Path, known: &[&str]) -> Result<Self, Error> {
        let text = std::fs::read_to_string(path).map_err(|error| {
            Error::new(format!(
                "{ENV_EXPECT_MANIFEST}: read {}: {error}",
                path.display()
            ))
        })?;
        Self::parse(path, &text, known)
    }

    /// Parses `text`, the manifest at `path`, against the suite's tests `known`; see the
    /// module's format.
    ///
    /// # Errors
    ///
    /// It lists no test, or a line is blank, a comment, a duplicate or not the name of a test
    /// in `known`; the error names the path and the line.
    pub fn parse(path: &Path, text: &str, known: &[&str]) -> Result<Self, Error> {
        let refuse = |message: String| {
            Error::new(format!(
                "{ENV_EXPECT_MANIFEST}: manifest {}: {message}",
                path.display()
            ))
        };
        if text.trim().is_empty() {
            return Err(refuse("lists no test".to_owned()));
        }
        let body = text.strip_suffix('\n').unwrap_or(text);
        let mut names = BTreeSet::new();
        for (index, line) in body.split('\n').enumerate() {
            let number = index + 1;
            if line.is_empty() {
                return Err(refuse(format!("line {number} is blank")));
            }
            if line.starts_with('#') {
                return Err(refuse(format!(
                    "line {number} is a comment; a manifest lists test names only"
                )));
            }
            if !known.contains(&line) {
                return Err(refuse(format!(
                    "line {number}: {line:?} is not a test of this suite"
                )));
            }
            if !names.insert(line.to_owned()) {
                return Err(refuse(format!("line {number}: {line:?} is listed twice")));
            }
        }
        Ok(Self {
            path: path.to_path_buf(),
            names,
        })
    }

    /// Where it was read from.
    #[must_use]
    pub fn path(&self) -> &Path {
        &self.path
    }

    /// The listed tests, sorted.
    pub fn names(&self) -> impl Iterator<Item = &str> {
        self.names.iter().map(String::as_str)
    }

    /// Checks, before the cluster comes up, that `selected` (the tests `--run` selected) are
    /// exactly the listed ones, so a run that cannot meet the manifest fails without one.
    ///
    /// # Errors
    ///
    /// Every listed test not selected and every selected test not listed.
    pub fn check_selection(&self, selected: &[&str]) -> Result<(), Error> {
        let mut problems = Vec::new();
        for name in self.names() {
            if !selected.contains(&name) {
                problems.push(format!("{name}: listed but not selected by --run"));
            }
        }
        for name in selected {
            if !self.names.contains(*name) {
                problems.push(format!("{name}: selected by --run but not listed"));
            }
        }
        self.verdict(&problems)
    }

    /// Checks how the run went: every listed test ran and passed, and no other test ran.
    ///
    /// # Errors
    ///
    /// Every listed test that did not run, skipped or failed, and every unlisted test that
    /// ran, whatever its outcome.
    pub fn check_outcomes(&self, outcomes: &[(&str, Outcome)]) -> Result<(), Error> {
        let mut problems = Vec::new();
        for name in self.names() {
            match outcomes.iter().find(|(ran, _)| *ran == name) {
                None => problems.push(format!("{name}: listed but did not run")),
                Some((_, Outcome::Passed)) => {}
                Some((_, Outcome::Skipped)) => {
                    problems.push(format!("{name}: listed but skipped"));
                }
                Some((_, Outcome::Failed)) => problems.push(format!("{name}: listed and failed")),
            }
        }
        for (name, _) in outcomes {
            if !self.names.contains(*name) {
                problems.push(format!("{name}: ran but is not listed"));
            }
        }
        self.verdict(&problems)
    }

    fn verdict(&self, problems: &[String]) -> Result<(), Error> {
        if problems.is_empty() {
            return Ok(());
        }
        Err(Error::new(format!(
            "manifest {} not met:\n  {}",
            self.path.display(),
            problems.join("\n  ")
        )))
    }
}

/// [`Runner::run_tests`], which returns counts only, with each test's [`Outcome`] kept for
/// [`Manifest::check_outcomes`]: `tests` run one after another under `ctx`, then the same tally
/// line is printed.
pub async fn run_recorded(
    runner: &Runner,
    tests: &[&Test],
    ctx: &Context,
    filter: &RunFilter,
) -> (Tally, Vec<(&'static str, Outcome)>) {
    let mut tally = Tally {
        selected: tests.len(),
        passed: 0,
        skipped: 0,
        failed: 0,
    };
    let mut outcomes = Vec::with_capacity(tests.len());
    for test in tests {
        let outcome = runner.run_test(test.name, ctx, filter, test.run).await;
        match outcome {
            Outcome::Passed => tally.passed += 1,
            Outcome::Skipped => tally.skipped += 1,
            Outcome::Failed => tally.failed += 1,
        }
        outcomes.push((test.name, outcome));
    }
    // rust-common's wording, which the matrix target reads its skip count from.
    runner.say(&match runner.config().tally {
        TallyStyle::PassedFailed => format!(
            "{} selected, {} passed, {} failed",
            tally.selected,
            tally.selected - tally.failed,
            tally.failed
        ),
        TallyStyle::WithSkipped => format!(
            "{} selected, {} passed, {} skipped, {} failed",
            tally.selected, tally.passed, tally.skipped, tally.failed
        ),
    });
    (tally, outcomes)
}

#[cfg(test)]
mod tests;
