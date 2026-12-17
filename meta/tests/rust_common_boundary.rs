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
//! The crates whose types cross rust-common's public API are one package each in this workspace's
//! graph, and the ones rust-common re-exports are taken through the re-export, not declared here:
//! prometheus-client, tokio-util and tower-service as `service_kit::prometheus_client`,
//! `service_kit::tokio_util` and `service_kit::tower_service`, tracing-subscriber as
//! `tracing_setup::tracing_subscriber`, bollard as `testenv_core::bollard`. jiff, a 1.x crate
//! rust-common does not re-export, is declared by the crates that use it at the version clock uses.
//! Two copies compile apart and fail at the boundary with E0277 or E0308. The check is
//! `repo_meta::boundary`'s, which holds its negative controls, on
//! `cargo metadata --locked --all-features`.

use repo_meta::boundary::check;
use repo_meta::git_pins::RUST_COMMON_URL;
use repo_meta::report;

#[test]
fn every_boundary_crate_is_one_package_and_none_is_declared_beside_its_reexport() {
    let problems = check(meta::repo().root(), RUST_COMMON_URL, &[]);
    assert!(problems.is_empty(), "{}", report(&problems));
}
