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

//! The orphaned Compose container flag (`orphan_flag_test.go`): what Runhold must have proved
//! before it says a container is a leftover, safe to delete.

use std::collections::HashMap;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use jiff::SignedDuration;
use sqlx::SqlitePool;

use super::compose_flags::{ComposeSeed, ORPHAN_FLAG, container_flags_for, seed_compose_container};
use super::{clock, set_agent_status};
use crate::db::repo::compose_declarations::{self, ProjectDeclaration, Snapshot};
use crate::db::stamp;
use crate::db::testing::memory;
use crate::inventory::consumers::{Projector, SessionSource};

/// `inventory.completeness_stale_after`'s default (`testStaleAfter`).
const TEST_STALE_AFTER: Duration = Duration::from_mins(15);

/// Each agent's live session; an agent absent from it has none (`consumerstest.FakeSessions`).
#[derive(Debug, Default)]
pub(super) struct FakeSessions(Mutex<HashMap<String, String>>);

impl FakeSessions {
    pub(super) fn set(&self, agent_id: &str, session_id: &str) {
        self.0
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .insert(agent_id.to_owned(), session_id.to_owned());
    }

    fn remove(&self, agent_id: &str) {
        self.0
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .remove(agent_id);
    }
}

impl SessionSource for FakeSessions {
    fn current_session_id(&self, agent_id: &str) -> Option<String> {
        self.0
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .get(agent_id)
            .cloned()
    }
}

/// One declaration envelope, as an agent publishes it (`declaration`).
struct Declaration<'a> {
    complete: bool,
    /// Backdated past the window when set; now otherwise.
    age: Option<SignedDuration>,
    projects: &'a [(&'a str, &'a [&'a str])],
}

/// The database and the sessions the projector reads (`orphanWorld`).
struct World {
    db: SqlitePool,
    sessions: Arc<FakeSessions>,
}

fn session_for(agent_id: &str) -> String {
    format!("session-{agent_id}")
}

impl World {
    async fn new() -> Self {
        Self {
            db: memory().await,
            sessions: Arc::default(),
        }
    }

    /// Seeds a container and brings its agent online on a live session
    /// (`addComposeContainer`).
    async fn add_compose_container(&self, seed: &ComposeSeed<'_>) {
        seed_compose_container(&self.db, seed).await;
        set_agent_status(&self.db, seed.agent_id, "online").await;
        self.sessions
            .set(seed.agent_id, &session_for(seed.agent_id));
    }

    /// Applies one envelope for `agent_id` on its current session (`declare`).
    async fn declare(&self, agent_id: &str, declaration: &Declaration<'_>) {
        let mut collected_at = clock().now();
        if let Some(age) = declaration.age {
            collected_at = collected_at.checked_sub(age).expect("a stamp");
        }
        let collected_at = stamp::rfc3339(collected_at);
        let projects = declaration
            .projects
            .iter()
            .map(|(project, services)| ProjectDeclaration {
                agent_id: agent_id.to_owned(),
                project: (*project).to_owned(),
                services: services
                    .iter()
                    .map(|service| (*service).to_owned())
                    .collect(),
                collected_at: collected_at.clone(),
                ..ProjectDeclaration::default()
            })
            .collect();
        let applied = compose_declarations::apply_compose_declarations(
            &self.db,
            &Snapshot {
                agent_id: agent_id.to_owned(),
                session_id: session_for(agent_id),
                generation: 1,
                complete: declaration.complete,
                collected_at,
                projects,
                ..Snapshot::default()
            },
            &stamp::rfc3339(clock().now()),
        )
        .await
        .expect("apply declarations");
        assert!(
            applied,
            "declarations for {agent_id:?} were rejected as stale"
        );
    }

    /// One container's badges, read through the list (`flags`).
    async fn flags(&self, container_id: &str) -> Vec<String> {
        let projector = Projector::new(
            self.db.clone(),
            Arc::clone(&self.sessions) as Arc<dyn SessionSource>,
            TEST_STALE_AFTER,
            clock(),
        );
        container_flags_for(&self.db, Some(projector), container_id).await
    }

    async fn orphaned(&self, container_id: &str) -> bool {
        self.flags(container_id)
            .await
            .iter()
            .any(|flag| flag == ORPHAN_FLAG)
    }
}

fn compose<'a>(
    agent_id: &'a str,
    id: &'a str,
    service: &'a str,
    status: &'a str,
) -> ComposeSeed<'a> {
    ComposeSeed {
        agent_id,
        id,
        name: id,
        project: "media",
        service,
        status,
    }
}

const fn complete<'a>(projects: &'a [(&'a str, &'a [&'a str])]) -> Declaration<'a> {
    Declaration {
        complete: true,
        age: None,
        projects,
    }
}

/// The one case that earns the badge.
/// Go: `TestOrphanFlag_ServiceRemovedFromConfiguredProject`
#[tokio::test]
async fn orphan_flag_service_removed_from_configured_project() {
    let world = World::new().await;
    world
        .add_compose_container(&compose("agent-1", "ctr-old", "cache", "running"))
        .await;
    world
        .declare("agent-1", &complete(&[("media", &["web", "db"])]))
        .await;
    assert!(world.orphaned("ctr-old").await);
}

/// `docker compose stop` leaves the project declaring every exited container.
/// Go: `TestOrphanFlag_StoppedProjectStillDeclaredIsNotOrphaned`
#[tokio::test]
async fn orphan_flag_stopped_project_still_declared_is_not_orphaned() {
    let world = World::new().await;
    world
        .add_compose_container(&compose("agent-1", "ctr-stopped", "web", "exited"))
        .await;
    world
        .declare("agent-1", &complete(&[("media", &["web", "db"])]))
        .await;
    assert!(!world.orphaned("ctr-stopped").await);
}

/// A project Runhold was never told about is one it knows nothing about.
/// Go: `TestOrphanFlag_UnconfiguredProjectIsNeverFlagged`
#[tokio::test]
async fn orphan_flag_unconfigured_project_is_never_flagged() {
    let world = World::new().await;
    world
        .add_compose_container(&ComposeSeed {
            project: "shop",
            ..compose("agent-1", "ctr-unconfigured", "web", "exited")
        })
        .await;
    world
        .declare("agent-1", &complete(&[("media", &["web"])]))
        .await;
    assert!(!world.orphaned("ctr-unconfigured").await);
}

/// One node's declarations never classify another node's containers.
/// Go: `TestOrphanFlag_AuthorityIsPerNode`
#[tokio::test]
async fn orphan_flag_authority_is_per_node() {
    let world = World::new().await;
    world
        .add_compose_container(&compose("agent-1", "ctr-a", "cache", "running"))
        .await;
    world
        .add_compose_container(&compose("agent-2", "ctr-b", "cache", "running"))
        .await;
    world
        .declare("agent-2", &complete(&[("media", &["web"])]))
        .await;
    assert!(!world.orphaned("ctr-a").await);
    assert!(world.orphaned("ctr-b").await);
}

/// The project label alone does not mean Compose owns the container.
/// Go: `TestOrphanFlag_ProjectLabelWithoutServiceLabel`
#[tokio::test]
async fn orphan_flag_project_label_without_service_label() {
    let world = World::new().await;
    world
        .add_compose_container(&compose("agent-1", "ctr-labeled", "", "running"))
        .await;
    world
        .declare("agent-1", &complete(&[("media", &["web"])]))
        .await;
    assert!(!world.orphaned("ctr-labeled").await);
}

/// A service behind a profile is declared when the agent enumerates every profile.
/// Go: `TestOrphanFlag_ProfiledServiceIsDeclaredAndNotOrphaned`
#[tokio::test]
async fn orphan_flag_profiled_service_is_declared_and_not_orphaned() {
    let world = World::new().await;
    world
        .add_compose_container(&compose("agent-1", "ctr-gpu", "gpu-worker", "running"))
        .await;
    world
        .declare("agent-1", &complete(&[("media", &["gpu-worker", "web"])]))
        .await;
    assert!(!world.orphaned("ctr-gpu").await);
}

/// Every way an agent's statement can fail to be current evidence proves nothing.
/// Go: `TestOrphanFlag_UnusableEnvelopesProveNothing`
#[tokio::test]
async fn orphan_flag_unusable_envelopes_prove_nothing() {
    const MEDIA_WEB: &[(&str, &[&str])] = &[("media", &["web"])];
    let cases = [
        "no declarations at all",
        "incomplete envelope",
        "envelope from a superseded session",
        "agent has no live session",
        "agent offline",
        "agent degraded",
        "stale envelope",
        "project declaring no services at all",
    ];
    for case in cases {
        let world = World::new().await;
        world
            .add_compose_container(&compose("agent-1", "ctr-cache", "cache", "running"))
            .await;
        match case {
            "no declarations at all" => {}
            "incomplete envelope" => {
                let declaration = Declaration {
                    complete: false,
                    ..complete(MEDIA_WEB)
                };
                world.declare("agent-1", &declaration).await;
            }
            "envelope from a superseded session" => {
                world.declare("agent-1", &complete(MEDIA_WEB)).await;
                world.sessions.set("agent-1", "session-reconnected");
            }
            "agent has no live session" => {
                world.declare("agent-1", &complete(MEDIA_WEB)).await;
                world.sessions.remove("agent-1");
            }
            "agent offline" | "agent degraded" => {
                world.declare("agent-1", &complete(MEDIA_WEB)).await;
                let status = case.strip_prefix("agent ").expect("a status");
                set_agent_status(&world.db, "agent-1", status).await;
            }
            "stale envelope" => {
                let declaration = Declaration {
                    age: Some(SignedDuration::from_hours(1)),
                    ..complete(MEDIA_WEB)
                };
                world.declare("agent-1", &declaration).await;
            }
            _ => world.declare("agent-1", &complete(&[("media", &[])])).await,
        }
        assert!(!world.orphaned("ctr-cache").await, "{case}");
    }
}
