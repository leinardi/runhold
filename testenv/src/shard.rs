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
//! One part of the suite, for a CI that runs the parts side by side: [`ENV_SHARD`]`=<k>/<n>` runs
//! the kth of n shards of the selected tests. The shards deal the tests out in turn, so together
//! they are the whole selection and no test is in two, whatever the suite gains or loses.

use std::fmt;

use crate::Error;
use crate::manifest::Mode;

/// `<k>/<n>`, with k from 1 to n; unset runs every selected test.
pub const ENV_SHARD: &str = "RUNHOLD_TEST_SHARD";

/// One of `count` shards.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Shard {
    /// From 0.
    index: usize,
    count: usize,
}

impl Shard {
    /// The shard [`ENV_SHARD`] names for a run in `mode`, or `None` when it is unset. `getenv`
    /// returns `None` for an unset variable only.
    ///
    /// # Errors
    ///
    /// A value that is not `<k>/<n>`, or a k outside 1 to n. An empty value is refused too: a
    /// shard that expanded to nothing would run the whole suite without a word. And any shard in a
    /// mode other than [`Mode::Suite`]: a manifest names the whole selection and an identity-only
    /// run has none, so neither can be met by a part.
    pub fn from_env(
        getenv: impl Fn(&str) -> Option<String>,
        mode: &Mode,
    ) -> Result<Option<Self>, Error> {
        let Some(value) = getenv(ENV_SHARD) else {
            return Ok(None);
        };
        let shard = Self::parse(&value)?;
        if *mode != Mode::Suite {
            return Err(Error::new(format!(
                "{ENV_SHARD}={shard} cannot be combined with an identity-only run or a manifest"
            )));
        }
        Ok(Some(shard))
    }

    fn parse(value: &str) -> Result<Self, Error> {
        // Digits only: usize's own parser also takes a leading plus sign.
        let number = |text: &str| {
            text.bytes()
                .all(|byte| byte.is_ascii_digit())
                .then(|| text.parse::<usize>().ok())
                .flatten()
        };
        value
            .split_once('/')
            .and_then(|(shard, count)| Some((number(shard)?, number(count)?)))
            .filter(|(shard, count)| (1..=*count).contains(shard))
            .map(|(shard, count)| Self {
                index: shard - 1,
                count,
            })
            .ok_or_else(|| {
                Error::new(format!(
                    "{ENV_SHARD}={value:?}: must be <k>/<n>, with k from 1 to n"
                ))
            })
    }

    /// The shard's part of `tests`, in their order.
    ///
    /// # Errors
    ///
    /// The part is empty: the run would pass on nothing.
    pub fn select<T: Copy>(self, tests: &[T]) -> Result<Vec<T>, Error> {
        let part: Vec<T> = tests
            .iter()
            .skip(self.index)
            .step_by(self.count)
            .copied()
            .collect();
        if part.is_empty() {
            return Err(Error::new(format!(
                "{ENV_SHARD}={self}: no test is left of the {} selected",
                tests.len()
            )));
        }
        Ok(part)
    }
}

impl fmt::Display for Shard {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(formatter, "{}/{}", self.index + 1, self.count)
    }
}

#[cfg(test)]
mod tests {
    use std::path::Path;

    use super::{ENV_SHARD, Shard};
    use crate::manifest::{Manifest, Mode};

    fn shard(value: &str) -> Result<Option<Shard>, String> {
        shard_in(value, &Mode::Suite)
    }

    fn shard_in(value: &str, mode: &Mode) -> Result<Option<Shard>, String> {
        Shard::from_env(|key| (key == ENV_SHARD).then(|| value.to_owned()), mode)
            .map_err(|error| error.to_string())
    }

    /// Every test is in exactly one shard, for any number of tests and shards.
    #[test]
    fn the_shards_are_the_whole_suite_once() {
        for tests in 1..=20_usize {
            let all: Vec<usize> = (0..tests).collect();
            for count in 1..=tests {
                let mut dealt: Vec<usize> = Vec::new();
                for number in 1..=count {
                    let part = shard(&format!("{number}/{count}"))
                        .unwrap()
                        .unwrap()
                        .select(&all)
                        .unwrap();
                    assert!(part.is_sorted(), "{number}/{count} keeps the order");
                    dealt.extend(part);
                }
                dealt.sort_unstable();
                assert_eq!(dealt, all, "{tests} tests in {count} shards");
            }
        }
    }

    #[test]
    fn unset_runs_everything() {
        for mode in [Mode::Suite, Mode::IdentityOnly] {
            assert_eq!(Shard::from_env(|_| None, &mode).unwrap(), None);
        }
    }

    #[test]
    fn a_shard_of_another_mode_is_refused() {
        let manifest = Manifest::parse(Path::new("cell.txt"), "TestA\n", &["TestA"]).unwrap();
        for mode in [Mode::IdentityOnly, Mode::Manifest(manifest)] {
            let error = shard_in("1/2", &mode).unwrap_err();
            assert!(
                error.contains("1/2 cannot be combined"),
                "{mode:?}: {error}"
            );
        }
    }

    #[test]
    fn malformed_shards_are_refused() {
        for value in [
            "", "1", "/", "1/", "/2", "0/2", "3/2", "0/0", "-1/2", "+1/2", "1/2/3", " 1/2", "a/b",
        ] {
            let error = shard(value).unwrap_err();
            assert!(error.contains("must be <k>/<n>"), "{value:?}: {error}");
        }
    }

    #[test]
    fn an_empty_shard_is_refused() {
        let error = shard("3/3")
            .unwrap()
            .unwrap()
            .select(&["TestA", "TestB"])
            .unwrap_err()
            .to_string();
        assert!(
            error.contains("3/3: no test is left of the 2 selected"),
            "{error}"
        );
    }
}
