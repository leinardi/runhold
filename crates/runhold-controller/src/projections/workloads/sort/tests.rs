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

//! The list order (`sort_test.go`).

use super::{Tier, attention_tier, sort_workloads};
use crate::projections::workloads::{
    STATUS_FAILED, STATUS_RUNNING, STATUS_SCALED_DOWN, STATUS_UPDATE_PAUSED, TYPE_COMPOSE,
    TYPE_STANDALONE, TYPE_SWARM, Workload,
};

fn names(all: &[Workload]) -> Vec<&str> {
    all.iter().map(|workload| workload.name.as_str()).collect()
}

fn named(name: &str) -> Workload {
    Workload {
        name: name.to_owned(),
        ..Workload::default()
    }
}

fn running() -> Workload {
    Workload {
        status: STATUS_RUNNING,
        ..Workload::default()
    }
}

fn rollout(status: &'static str, state: &str) -> Workload {
    Workload {
        status,
        rollout_state: state.to_owned(),
        ..Workload::default()
    }
}

fn update_state(state: &'static str) -> Workload {
    Workload {
        update_state: state,
        ..running()
    }
}

/// The tiers a rollout or a credential problem decides.
fn rollout_tier_cases() -> Vec<(&'static str, Workload, Tier)> {
    vec![
        (
            "failed",
            rollout(STATUS_FAILED, "rollback_started"),
            Tier::Failed,
        ),
        // A service scaled to zero is a state an operator chose (QA-132).
        (
            "scaled down",
            Workload {
                status: STATUS_SCALED_DOWN,
                ..Workload::default()
            },
            Tier::Steady,
        ),
        (
            "rolling back",
            rollout(STATUS_RUNNING, "rollback_started"),
            Tier::RollingBack,
        ),
        (
            "rollback paused",
            rollout(STATUS_RUNNING, "rollback_paused"),
            Tier::RollingBack,
        ),
        (
            "update paused",
            rollout(STATUS_RUNNING, "paused"),
            Tier::WaitingOnHuman,
        ),
        (
            "update-paused status, forward",
            rollout(STATUS_UPDATE_PAUSED, "paused"),
            Tier::WaitingOnHuman,
        ),
        (
            "update-paused status, rollback",
            rollout(STATUS_UPDATE_PAUSED, "rollback_paused"),
            Tier::RollingBack,
        ),
        (
            "auth failed",
            update_state("auth-failed"),
            Tier::WaitingOnHuman,
        ),
        ("forbidden", update_state("forbidden"), Tier::WaitingOnHuman),
        (
            "no credential",
            update_state("no-credential"),
            Tier::WaitingOnHuman,
        ),
        (
            "updating",
            rollout(STATUS_RUNNING, "updating"),
            Tier::InFlight,
        ),
        (
            "finished rollback is history",
            rollout(STATUS_RUNNING, "rollback_completed"),
            Tier::Steady,
        ),
    ]
}

/// The tiers a badge, an offline agent or a health verdict decides.
fn condition_tier_cases() -> Vec<(&'static str, Workload, Tier)> {
    let health = |verdict: &str| Workload {
        health: verdict.to_owned(),
        ..running()
    };
    vec![
        (
            "flagged",
            Workload {
                flags: vec!["image-digest-drift"],
                ..running()
            },
            Tier::StandingCondition,
        ),
        (
            "stale",
            Workload {
                stale: true,
                ..running()
            },
            Tier::StandingCondition,
        ),
        ("unhealthy", health("unhealthy"), Tier::StandingCondition),
        (
            "starting health is steady",
            health("starting"),
            Tier::Steady,
        ),
        (
            "flagged beats updating",
            Workload {
                flags: vec!["x"],
                ..rollout("", "updating")
            },
            Tier::StandingCondition,
        ),
        ("steady", running(), Tier::Steady),
    ]
}

/// Go: `TestAttentionTier`
#[test]
fn attention_tiers() {
    for (name, workload, want) in rollout_tier_cases()
        .into_iter()
        .chain(condition_tier_cases())
    {
        assert_eq!(attention_tier(&workload), want, "{name}");
    }
}

/// Go: `TestSortWorkloads_AttentionIsTheDefaultWithNameTiebreak`
#[test]
fn attention_is_the_default_with_a_name_tiebreak() {
    for key in ["", "attention", "bogus"] {
        let stale = |name: &str| Workload {
            stale: true,
            ..Workload {
                status: STATUS_RUNNING,
                ..named(name)
            }
        };
        let mut all = [
            Workload {
                status: STATUS_RUNNING,
                ..named("zeta")
            },
            stale("beta"),
            Workload {
                status: STATUS_RUNNING,
                ..named("Alpha")
            },
            Workload {
                status: STATUS_FAILED,
                ..named("omega")
            },
            stale("alpha-2"),
        ];
        sort_workloads(&mut all, key, "");
        assert_eq!(
            names(&all),
            ["omega", "alpha-2", "beta", "Alpha", "zeta"],
            "sort={key:?}"
        );
    }
}

/// Go: `TestSortWorkloads_Name`
#[test]
fn by_name() {
    let mut all = [named("web"), named("API"), named("db")];
    sort_workloads(&mut all, "name", "");
    assert_eq!(names(&all), ["API", "db", "web"]);
    sort_workloads(&mut all, "name", "desc");
    assert_eq!(names(&all), ["web", "db", "API"]);
}

/// Go: `TestSortWorkloads_ProjectMixesStacksAndProjectsStandaloneLast`
#[test]
fn project_mixes_stacks_and_projects_standalone_last() {
    let grouped = |name: &str, kind: &'static str, project: &str| Workload {
        kind,
        project: project.to_owned(),
        ..named(name)
    };
    let mut all = [
        grouped("solo", TYPE_STANDALONE, ""),
        grouped("web", TYPE_COMPOSE, "media"),
        grouped("api", TYPE_SWARM, "edge"),
        grouped("db", TYPE_SWARM, "media"),
    ];
    sort_workloads(&mut all, "project", "");
    assert_eq!(names(&all), ["api", "db", "web", "solo"]);
    sort_workloads(&mut all, "project", "desc");
    assert_eq!(names(&all), ["db", "web", "api", "solo"]);
}

/// Go: `TestSortWorkloads_LastActionNewestFirstNeverActedLast`
#[test]
fn last_action_newest_first_never_acted_last() {
    let acted = |name: &str, at: &str| Workload {
        last_action_at: at.to_owned(),
        ..named(name)
    };
    let mut all = [
        named("never"),
        acted("old", "2026-01-01T00:00:00Z"),
        acted("new", "2026-03-01T00:00:00Z"),
        named("also-never"),
    ];
    sort_workloads(&mut all, "lastAction", "");
    assert_eq!(names(&all), ["new", "old", "also-never", "never"]);
    sort_workloads(&mut all, "lastAction", "asc");
    assert_eq!(names(&all), ["old", "new", "also-never", "never"]);
}
