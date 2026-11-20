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
 */

//! The authority's own answers, apart from the rows it is built from (the rows' rules are
//! `api::containers`' orphan flag tests, ported from Go's).

use std::collections::{HashMap, HashSet};

use super::{ComposeAuthority, ProjectRef};

fn authority(services: &[&str]) -> ComposeAuthority {
    let declared: HashSet<String> = services
        .iter()
        .map(|service| (*service).to_owned())
        .collect();
    ComposeAuthority {
        declared_services: HashMap::from([(
            ProjectRef {
                agent_id: "agent-1".to_owned(),
                project: "media".to_owned(),
            },
            declared,
        )]),
    }
}

/// Only a configured project that no longer declares the service proves an orphan; a missing
/// label, another agent's project and an unconfigured project prove nothing.
#[test]
fn only_a_configured_project_missing_the_service_proves_an_orphan() {
    let authority = authority(&["web", "db"]);
    assert!(authority.orphaned_compose_container("agent-1", "media", "cache"));
    assert!(!authority.orphaned_compose_container("agent-1", "media", "web"));
    assert!(!authority.orphaned_compose_container("agent-2", "media", "cache"));
    assert!(!authority.orphaned_compose_container("agent-1", "shop", "cache"));
    for (agent, project, service) in [
        ("", "media", "cache"),
        ("agent-1", "", "cache"),
        ("agent-1", "media", ""),
    ] {
        assert!(
            !authority.orphaned_compose_container(agent, project, service),
            "{agent:?} {project:?} {service:?}"
        );
    }
}

/// A project declaring no services at all is an acquisition that went wrong, never proof that
/// every one of its containers is an orphan.
#[test]
fn a_project_declaring_no_services_proves_nothing() {
    assert!(!authority(&[]).orphaned_compose_container("agent-1", "media", "cache"));
    assert!(!ComposeAuthority::default().orphaned_compose_container("agent-1", "media", "cache"));
}
