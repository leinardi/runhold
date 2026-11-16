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

use runhold_docker::EngineInfo;
use runhold_protocol::wire::PROTOCOL_VERSION;

use super::build_hello;
use crate::buildinfo;

/// Go: `TestBuildHelloReportsTheBuild`: with or without a reachable engine.
#[test]
fn build_hello_reports_the_build() {
    let with_engine = build_hello(
        &Ok(EngineInfo {
            hostname: "castor".to_owned(),
            ..EngineInfo::default()
        }),
        || unreachable!("the engine named the host"),
    );
    let without_engine = build_hello(&Err("no engine".to_owned()), || "pollux".to_owned());
    for hello in [&with_engine, &without_engine] {
        assert_eq!(hello.version, buildinfo::version());
        assert_eq!(hello.protocol_version, PROTOCOL_VERSION);
    }
    assert_eq!(
        (with_engine.hostname.as_str(), with_engine.docker_available),
        ("castor", true)
    );
    assert_eq!(
        (
            without_engine.hostname.as_str(),
            without_engine.docker_error.as_str(),
            without_engine.swarm_role.as_str(),
            without_engine.docker_available,
        ),
        ("pollux", "no engine", "none", false)
    );
}
