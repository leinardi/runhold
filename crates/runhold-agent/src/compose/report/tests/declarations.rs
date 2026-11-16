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

//! Go's `declarations_test.go`: what the declared project set carries.

use std::collections::BTreeMap;
use std::fmt::Write as _;
use std::sync::{Arc, Mutex};

use runhold_docker::CallContext;
use runhold_protocol::wire::{COMPOSE_PROJECTS_SNAPSHOT_VERSION, ComposeProjectsSnapshot};

use super::{Scratch, missing_cli, project, runner};
use crate::compose::decl::{MAX_NAME_BYTES, MAX_PROJECTS, MAX_VOLUME_KEYS, fits_wire};
use crate::compose::probe::{ProbeError, Runner};
use crate::compose::report::{Builder, Options};
use crate::config::ComposeProject;

/// Answers each name list with what a project of that shape declares, recording every argv
/// (`listingCLI`).
pub(super) fn listing_cli(recorded: &Arc<Mutex<Vec<Vec<String>>>>) -> Arc<dyn Runner> {
    let recorded = Arc::clone(recorded);
    runner(
        move |_: &CallContext, _: &str, args: &[&str]| -> Result<Vec<u8>, ProbeError> {
            recorded
                .lock()
                .expect("lock")
                .push(args.iter().map(ToString::to_string).collect());
            Ok(match args.last().copied() {
                Some("--services") => b"web\napi\n".to_vec(),
                Some("--networks") => b"default\nbackend\n".to_vec(),
                Some("--volumes") => b"data\n".to_vec(),
                _ => b"2.40.0\n".to_vec(),
            })
        },
    )
}

/// The declared set for `options` (`declare`).
async fn declare(options: Options, generation: i64) -> ComposeProjectsSnapshot {
    Builder::new(options)
        .declared(&CallContext::new(), generation)
        .await
}

/// Go: `TestDeclarationsReportsWhatEachProjectDeclares`
#[tokio::test]
async fn declarations_reports_what_each_project_declares() {
    let recorded = Arc::default();
    let mut scratch = Scratch::default();
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    options.runner = listing_cli(&recorded);
    let snapshot = declare(options, 3).await;

    assert_eq!(snapshot.version, COMPOSE_PROJECTS_SNAPSHOT_VERSION);
    assert_eq!(snapshot.generation, 3);
    assert!(snapshot.complete && snapshot.incomplete_reason.is_empty());
    assert_eq!(snapshot.projects.len(), 1, "{:?}", snapshot.projects);
    let declared = &snapshot.projects[0];
    assert_eq!(declared.project, "media");
    assert_eq!(declared.services, ["web", "api"]);
    assert_eq!(declared.network_keys, ["default", "backend"]);
    assert_eq!(declared.volume_keys, ["data"]);

    // Only the name-list forms are ever run.
    for argv in recorded.lock().expect("lock").iter() {
        let joined = argv.join(" ");
        assert!(
            ["config --services", "config --networks", "config --volumes"]
                .iter()
                .any(|form| joined.contains(form)),
            "ran {joined:?}"
        );
    }
}

/// Go: `TestDeclarationsArgvCarriesTheProjectsOwnIdentity`
#[tokio::test]
async fn declarations_argv_carries_the_projects_own_identity() {
    let recorded = Arc::default();
    let mut scratch = Scratch::default();
    let (dir, _) = scratch.working_project();
    let projects = BTreeMap::from([(
        "media".to_owned(),
        ComposeProject {
            env_files: vec!["web.env".to_owned()],
            profiles: vec!["heavy".to_owned()],
            ..project("media", &dir)
        },
    )]);
    let mut options = scratch.options(projects);
    options.runner = listing_cli(&recorded);
    declare(options, 1).await;

    let recorded = recorded.lock().expect("lock");
    let argv = recorded.first().expect("an invocation").join(" ");
    let dir = super::text(&dir);
    // Every profile, not the configured ones, and absolute files.
    for want in [
        "--project-name media".to_owned(),
        format!("--project-directory {dir}"),
        format!("--file {dir}/compose.yaml"),
        format!("--env-file {dir}/web.env"),
        "--profile *".to_owned(),
    ] {
        assert!(argv.contains(&want), "argv {argv:?} is missing {want:?}");
    }
    assert!(!argv.contains("--profile heavy"), "{argv:?}");
}

/// Go: `TestDeclarationsFromAnAgentWithNoProjectsIsCompleteAndEmpty`
#[tokio::test]
async fn declarations_from_an_agent_with_no_projects_is_complete_and_empty() {
    let mut scratch = Scratch::default();
    let mut options = scratch.options(BTreeMap::new());
    options.runner = runner(
        |_: &CallContext, _: &str, _: &[&str]| -> Result<Vec<u8>, ProbeError> {
            panic!("the CLI was invoked for an agent with no projects")
        },
    );
    let snapshot = declare(options, 1).await;
    assert!(
        snapshot.complete && snapshot.projects.is_empty(),
        "{snapshot:?}"
    );
}

/// Go: `TestDeclarationsNeverPassesOffAFailureAsAnEmptyProject`, one row per subtest.
#[tokio::test]
async fn declarations_never_passes_off_a_failure_as_an_empty_project() {
    let too_many = runner(
        |_: &CallContext, _: &str, args: &[&str]| -> Result<Vec<u8>, ProbeError> {
            if args.last() != Some(&"--volumes") {
                return Ok(b"web\n".to_vec());
            }
            let mut listed = String::new();
            for index in 0..MAX_VOLUME_KEYS + 5 {
                writeln!(listed, "volume-{index}").expect("write to a String");
            }
            Ok(listed.into_bytes())
        },
    );
    for (name, failing) in [
        ("a subcommand that failed", runner(missing_cli)),
        ("more names than one project may declare", too_many),
    ] {
        let mut scratch = Scratch::default();
        let (_, projects) = scratch.working_project();
        let mut options = scratch.options(projects);
        options.runner = failing;
        let snapshot = declare(options, 1).await;
        // Omitted and incomplete, never reported as declaring nothing.
        assert!(
            snapshot.projects.is_empty(),
            "{name}: {:?}",
            snapshot.projects
        );
        assert!(!snapshot.complete, "{name}");
        assert!(
            snapshot.incomplete_reason.contains("media"),
            "{name}: {:?}",
            snapshot.incomplete_reason
        );
    }
}

/// Go: `TestDeclarationsRefusesToSendMoreThanTheWireAllows`
#[tokio::test]
async fn declarations_refuses_to_send_more_than_the_wire_allows() {
    let mut scratch = Scratch::default();
    let (dir, _) = scratch.working_project();
    let projects = (0..MAX_PROJECTS)
        .map(|index| {
            let key = format!("project-{index}");
            (key.clone(), project(&key, &dir))
        })
        .collect();
    // Every project declaring the maximum number of maximum-length names: within every per-item
    // cap, and far past what one envelope may carry.
    let long = "v".repeat(MAX_NAME_BYTES - 4);
    let mut options = scratch.options(projects);
    options.runner = runner(
        move |_: &CallContext, _: &str, args: &[&str]| -> Result<Vec<u8>, ProbeError> {
            if args.last() == Some(&"--services") {
                return Ok(b"web\n".to_vec());
            }
            let mut listed = String::new();
            for index in 0..MAX_VOLUME_KEYS {
                writeln!(listed, "{long}{index}").expect("write to a String");
            }
            Ok(listed.into_bytes())
        },
    );
    let snapshot = declare(options, 1).await;
    // Emptied and marked incomplete rather than dropping the connection.
    assert!(snapshot.projects.is_empty() && !snapshot.complete);
    assert!(fits_wire(&snapshot).fits);
}
