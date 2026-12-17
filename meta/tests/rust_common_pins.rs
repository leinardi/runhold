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
 * Adapted from swarm-scheduler-exporter/meta/tests/rust_common_pins.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! The rust-common crates are pinned by release tag in the root `Cargo.toml`, one line each under
//! `[workspace.dependencies]`, and nothing in cargo checks that the lines agree: a tag-only bump
//! that leaves a `version` behind fails to resolve, and two tags lock two checkouts. The check is
//! `repo_meta::git_pins`'s, which holds its negative controls.

use repo_meta::git_pins::{RUST_COMMON_URL, root_git_pins};
use repo_meta::report;

/// Every rust-common dependency is pinned by one `vX.Y.Z` tag, with `version` its `X.Y`.
#[test]
fn rust_common_pins_agree() {
    let problems = root_git_pins(&meta::repo(), RUST_COMMON_URL);
    assert!(problems.is_empty(), "{}", report(&problems));
}
