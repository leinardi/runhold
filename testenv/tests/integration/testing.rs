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
 * Adapted from swarm-scheduler-exporter/testenv/tests/integration/testing.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! What the Go suite took from the testing package is testenv-core's `testing` module: the test
//! handle with Go's `Errorf`, `Fatalf`, `Logf`, `Cleanup`, `Failed` and `Run`, and the verbose
//! output. What is this suite's own is here: its shared state, brought up once by the runner.

use testenv::Cluster;
use testenv::launcher::Binaries;
use testenv_core::bollard::Docker;
use testenv_core::context::Context;
use testenv_core::testing;
pub use testenv_core::testing::{Fatal, OrFatal, TestHandle, TestResult};

/// What every test shares: brought up once, before the first test.
pub struct Suite {
    /// The test Swarm.
    pub cluster: Cluster,
    /// A client of the Swarm's manager.
    pub swarm: Docker,
    /// The controller and agent under test, their identity already checked.
    pub binaries: Binaries,
    /// Ends at the suite deadline or on SIGINT or SIGTERM; every test's context derives from it.
    pub ctx: Context,
}

static SUITE: testing::Suite<Suite> = testing::Suite::new("the suite is used before bring-up");

/// Installs the suite; the runner calls it once, after bring-up.
pub fn install(suite: Suite) {
    SUITE.install(suite);
}

/// The suite.
pub fn suite() -> &'static Suite {
    SUITE.get()
}

/// The test Swarm.
pub fn cluster() -> &'static Cluster {
    &suite().cluster
}

/// A client of the Swarm's manager.
pub fn swarm() -> &'static Docker {
    &suite().swarm
}
