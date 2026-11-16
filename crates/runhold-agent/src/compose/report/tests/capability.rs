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

//! Go's `composereport_test.go`: what the capability report answers.

use std::collections::BTreeMap;
use std::sync::Arc;

use futures_util::future::BoxFuture;
use runhold_docker::CallContext;
use runhold_protocol::wire::COMPOSE_CAPABILITY_VERSION;

use super::{
    COMPOSE_FILE, Change, SOCKET_DENIED, Scratch, build, canceled, change, interrupted_cli,
    missing_cli, project, runner, write,
};
use crate::compose::probe::{LookupFailure, Mount, MountLookup};
use crate::compose::report::Builder;

/// A [`MountLookup`] that answers the same every time.
struct FixedMounts(Result<Vec<Mount>, &'static str>);

impl MountLookup for FixedMounts {
    fn mounts<'call>(
        &'call self,
        _cx: &'call CallContext,
        _container_id: &'call str,
    ) -> BoxFuture<'call, Result<Vec<Mount>, LookupFailure>> {
        let answer = self.0.clone().map_err(LookupFailure::from);
        Box::pin(async move { answer })
    }
}

/// An identity bind over `dir`, resolved as Go's `filepath.EvalSymlinks` resolves it.
pub(super) fn identity_bind(dir: &std::path::Path) -> Vec<Mount> {
    let resolved = std::fs::canonicalize(dir).expect("resolve");
    let resolved = super::text(&resolved);
    vec![Mount {
        mount_type: "bind".to_owned(),
        source: resolved.clone(),
        destination: resolved,
    }]
}

/// Go: `TestBuildReportsAProjectItCanRefresh`
#[tokio::test]
async fn build_reports_a_project_it_can_refresh() {
    let mut scratch = Scratch::default();
    let (_, projects) = scratch.working_project();
    let report = build(scratch.options(projects)).await;

    assert_eq!(report.version, COMPOSE_CAPABILITY_VERSION);
    assert_eq!(report.cli_version, "2.40.0");
    assert_eq!(report.projects.len(), 1, "{:?}", report.projects);
    assert!(report.projects[0].refresh_eligible && report.projects[0].reason.is_empty());
    assert!(report.capability_complete && report.credentials_complete);
}

/// Where a case of [`build_reports_why_a_project_cannot_be_refreshed`] runs.
#[derive(Clone, Copy)]
enum Root {
    Native,
    Container,
}

/// One row of [`build_reports_why_a_project_cannot_be_refreshed`].
struct Unrefreshable {
    name: &'static str,
    missing_cli: bool,
    /// Files rewritten in the project; an empty body removes the file.
    files: Vec<(&'static str, String)>,
    root: Root,
    mounts: Option<Result<Vec<Mount>, &'static str>>,
    reason: &'static str,
}

/// Go: `TestBuildReportsWhyAProjectCannotBeRefreshed`, one row per subtest.
#[tokio::test]
async fn build_reports_why_a_project_cannot_be_refreshed() {
    let row = |name, reason| Unrefreshable {
        name,
        missing_cli: false,
        files: Vec::new(),
        root: Root::Native,
        mounts: None,
        reason,
    };
    let cases = [
        // Reported per project, because that is where an operator would look for it.
        Unrefreshable {
            missing_cli: true,
            ..row("the Compose plugin is not installed", "compose")
        },
        Unrefreshable {
            files: vec![(
                "compose.yaml",
                format!("include:\n  - other.yaml\n{COMPOSE_FILE}"),
            )],
            ..row(
                "the project's shape is one Runhold does not follow",
                "include",
            )
        },
        Unrefreshable {
            files: vec![("web.env", String::new())],
            ..row(
                "a file the project names is not there",
                "cannot be resolved",
            )
        },
        // Containerized, identified, and no bind showing what it reads is what the daemon reads.
        Unrefreshable {
            root: Root::Container,
            mounts: Some(Ok(Vec::new())),
            ..row(
                "a containerized agent with no identity bind",
                "not covered by a bind",
            )
        },
        // Identified but unreadable: nothing can be proven.
        Unrefreshable {
            root: Root::Container,
            mounts: Some(Err(SOCKET_DENIED)),
            ..row(
                "a containerized agent whose own mounts cannot be read",
                "cannot identify its own container",
            )
        },
    ];
    for Unrefreshable {
        name,
        missing_cli: missing,
        files,
        root,
        mounts,
        reason,
    } in cases
    {
        let mut scratch = Scratch::default();
        let (dir, projects) = scratch.working_project();
        for (file, content) in files {
            if content.is_empty() {
                change(&dir.join(file), &Change::Remove);
            } else {
                write(&dir.join(file), &content);
            }
        }
        let mut options = scratch.options(projects);
        if missing {
            options.runner = runner(missing_cli);
        }
        if let Root::Container = root {
            options.root = scratch.container_root();
        }
        options.mounts = mounts.map(|answer| Arc::new(FixedMounts(answer)) as Arc<dyn MountLookup>);
        let report = build(options).await;
        assert_eq!(report.projects.len(), 1, "{name}: {:?}", report.projects);
        let found = &report.projects[0];
        assert!(
            !found.refresh_eligible,
            "{name}: {found:?} was reported eligible"
        );
        assert!(
            found.reason.contains(reason),
            "{name}: reason {:?} does not mention {reason:?}",
            found.reason
        );
    }
}

/// Go: `TestBuildReportsAnUnpinnableDaemonEndpoint`: a refresh pins its child to the endpoint the
/// agent's own client resolved, which only a unix socket allows; an agent on another endpoint
/// says so here rather than failing after a dispatch.
#[tokio::test]
async fn build_reports_an_unpinnable_daemon_endpoint() {
    for host in ["", "tcp://10.0.0.1:2376"] {
        let mut scratch = Scratch::default();
        let (_, projects) = scratch.working_project();
        let mut options = scratch.options(projects);
        options.docker_host = host.to_owned();
        let report = build(options).await;
        assert_eq!(report.projects.len(), 1, "host {host:?}");
        let found = &report.projects[0];
        assert!(!found.refresh_eligible, "host {host:?}: {found:?}");
        assert!(
            found.reason.contains("unix://") || found.reason.contains("not known"),
            "host {host:?}: reason {:?} does not name the endpoint problem",
            found.reason
        );
    }
}

/// Go: `TestBuildProvesPathIdentityForAContainerizedAgent`
#[tokio::test]
async fn build_proves_path_identity_for_a_containerized_agent() {
    let mut scratch = Scratch::default();
    let (dir, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    options.root = scratch.container_root();
    // A bind at its own path: only then does a path name one file to the agent and the daemon.
    options.mounts = Some(Arc::new(FixedMounts(Ok(identity_bind(&dir)))));
    let report = build(options).await;
    assert!(
        report.projects.len() == 1 && report.projects[0].refresh_eligible,
        "{:?}",
        report.projects
    );
}

/// Go: `TestBuildDoesNotReportAnInterruptedEvaluationAsADecision`, subtest "the CLI probe was
/// interrupted".
#[tokio::test]
async fn build_does_not_report_an_interrupted_evaluation_as_a_decision() {
    let mut scratch = Scratch::default();
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    options.runner = runner(interrupted_cli);
    let report = Builder::new(options).build(&canceled()).await;
    // A timeout says nothing about any project.
    assert!(report.projects.is_empty(), "{:?}", report.projects);
    assert!(!report.capability_complete && !report.capability_incomplete_reason.is_empty());
}

/// Go: `TestBuildDoesNotReportAnInterruptedEvaluationAsADecision`, subtest "the CLI probe was
/// interrupted while a permanent refusal stands".
#[tokio::test]
async fn build_does_not_report_an_interrupted_evaluation_while_a_refusal_stands() {
    let mut scratch = Scratch::default();
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    options.runner = runner(interrupted_cli);
    // An endpoint no child can be pinned to: permanent, and it does not become transient because
    // something else timed out alongside it.
    options.docker_host = "tcp://10.0.0.1:2376".to_owned();
    let report = Builder::new(options).build(&canceled()).await;
    assert_eq!(report.projects.len(), 1, "{:?}", report.projects);
    assert!(!report.projects[0].refresh_eligible);
    assert!(report.projects[0].reason.contains("unix://"));
}

/// Go: `TestBuildDoesNotReportAnInterruptedEvaluationAsADecision`, subtest "the CLI probe was
/// interrupted and no projects are configured".
#[tokio::test]
async fn build_does_not_report_an_interrupted_evaluation_with_no_projects() {
    let mut scratch = Scratch::default();
    let mut options = scratch.options(BTreeMap::new());
    options.runner = runner(interrupted_cli);
    let report = Builder::new(options).build(&canceled()).await;
    // An empty list is normally complete, but not when the evaluation was cut short.
    assert!(!report.capability_complete);
}

/// Go: `TestBuildDoesNotReportAnInterruptedEvaluationAsADecision`, subtest "one project could not
/// be evaluated".
#[tokio::test]
async fn build_does_not_report_a_project_it_could_not_evaluate() {
    let mut scratch = Scratch::default();
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    // The CLI answers, then the caller goes away: an agent shutting down mid-report.
    options.runner = runner(|cx: &CallContext, _: &str, _: &[&str]| {
        cx.cancel();
        Ok(b"2.40.0\n".to_vec())
    });
    let report = Builder::new(options).build(&CallContext::new()).await;
    assert!(report.projects.is_empty(), "{:?}", report.projects);
    assert!(!report.capability_complete);
    // Named: a project omitted on every heartbeat reads as transient forever otherwise.
    assert!(
        report.capability_incomplete_reason.contains("media"),
        "{:?}",
        report.capability_incomplete_reason
    );
}

/// Go: `TestBuildReportsAMissingCLIWhereAnAgentWithNoProjectsCanCarryIt`
#[tokio::test]
async fn build_reports_a_missing_cli_where_an_agent_with_no_projects_can_carry_it() {
    let mut scratch = Scratch::default();
    let mut options = scratch.options(BTreeMap::new());
    options.runner = runner(missing_cli);
    let report = build(options).await;
    assert_eq!(report.cli_version, "");
    assert!(
        report.cli_reason.contains("compose"),
        "{:?}",
        report.cli_reason
    );
    // A refusal is an answer, so the report stays authoritative.
    assert!(report.capability_complete);
}

/// Go: `TestBuildAlwaysAnswers`
#[tokio::test]
async fn build_always_answers() {
    let mut scratch = Scratch::default();
    let report = build(scratch.options(BTreeMap::new())).await;
    assert!(report.projects.is_empty());
    assert!(report.capability_complete);
}

/// A Docker config directory holding `config.json` with `body`.
fn docker_config(scratch: &mut Scratch, body: &str) -> String {
    let dir = scratch.dir();
    write(&dir.join("config.json"), body);
    super::text(&dir)
}

/// Go: `TestBuildAdvertisesOnlyRegistryHostsItCanActuallyAuthenticateTo`
#[tokio::test]
async fn build_advertises_only_registry_hosts_it_can_actually_authenticate_to() {
    let mut scratch = Scratch::default();
    // The helper-backed entry carries no inline material; three spellings of Docker Hub fold
    // into one before the cap.
    let config = docker_config(
        &mut scratch,
        r#"{
          "auths": {
            "ghcr.io": {"auth": "dGVzdDp0ZXN0"},
            "registry.example": {"username": "u", "password": "p"},
            "docker.io": {"auth": "dGVzdDp0ZXN0"},
            "index.docker.io": {"auth": "dGVzdDp0ZXN0"},
            "https://index.docker.io/v1/": {"auth": "dGVzdDp0ZXN0"},
            "helper-only.example": {}
          }
        }"#,
    );
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    options.docker_config_dir = config;
    let report = build(options).await;
    assert_eq!(
        report.credential_hosts,
        ["ghcr.io", "index.docker.io", "registry.example"]
    );
    assert!(report.credentials_complete);
    // A config carrying nothing but auths costs the project nothing.
    assert!(report.projects.len() == 1 && report.projects[0].refresh_eligible);
}

/// Go: `TestBuildRefusesEveryProjectWhenTheDockerConfigCarriesMoreThanAuths`, one row per
/// subtest.
#[tokio::test]
async fn build_refuses_every_project_when_the_docker_config_carries_more_than_auths() {
    for (name, body, named) in [
        (
            "a plugin directory the operator's file chooses",
            r#"{"auths": {}, "cliPluginsExtraDirs": ["/tmp/plugins"]}"#,
            "cliPluginsExtraDirs",
        ),
        (
            "a credential store",
            r#"{"auths": {"ghcr.io": {"auth": "dGVzdDp0ZXN0"}}, "credsStore": "desktop"}"#,
            "credsStore",
        ),
        (
            "proxy environment",
            r#"{"auths": {}, "proxies": {"default": {"httpProxy": "http://p:3128"}}}"#,
            "proxies",
        ),
        (
            "a field inside an auths entry that is not an inline credential",
            r#"{"auths": {"ghcr.io": {"auth": "dGVzdDp0ZXN0", "helper": "gcloud"}}}"#,
            "helper",
        ),
    ] {
        let mut scratch = Scratch::default();
        let config = docker_config(&mut scratch, body);
        let (_, projects) = scratch.working_project();
        let mut options = scratch.options(projects);
        options.docker_config_dir = config;
        let report = build(options).await;
        assert_eq!(report.projects.len(), 1, "{name}");
        assert!(!report.projects[0].refresh_eligible, "{name}");
        assert!(
            report.projects[0].reason.contains(named),
            "{name}: {:?}",
            report.projects[0].reason
        );
        assert!(
            !report.credentials_complete && report.credential_hosts.is_empty(),
            "{name}"
        );
    }
}

/// Go: `TestBuildOnTheDefaultImageIsUnavailableAndNothingElse`
#[tokio::test]
async fn build_on_the_default_image_is_unavailable_and_nothing_else() {
    let mut scratch = Scratch::default();
    let config = docker_config(
        &mut scratch,
        r#"{"auths": {"ghcr.io": {"auth": "dGVzdDp0ZXN0"}}}"#,
    );
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    options.runner = runner(missing_cli);
    options.docker_config_dir = config;
    let report = build(options).await;
    assert!(report.projects.len() == 1 && !report.projects[0].refresh_eligible);
    // Unavailable is a decision: complete, permanent, and it says why.
    assert!(report.capability_complete && report.capability_incomplete_reason.is_empty());
    assert!(!report.cli_reason.is_empty() && report.cli_version.is_empty());
    // The credential half is unaffected.
    assert_eq!(report.credential_hosts, ["ghcr.io"]);
    assert!(report.credentials_complete);
    assert_eq!(report.version, COMPOSE_CAPABILITY_VERSION);
}

/// Go: `TestBuildNeverMakesAMissingCredentialAProjectsProblem`
#[tokio::test]
async fn build_never_makes_a_missing_credential_a_projects_problem() {
    let mut scratch = Scratch::default();
    let config = docker_config(&mut scratch, r#"{"auths": {}}"#);
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    options.docker_config_dir = config;
    let report = build(options).await;
    // Capability is project-scoped, credentials registry-scoped.
    assert!(report.projects.len() == 1 && report.projects[0].refresh_eligible);
    for word in ["credential", "registry", "auth"] {
        assert!(!report.projects[0].reason.to_lowercase().contains(word));
    }
    // An empty complete set means the agent holds nothing.
    assert!(report.credential_hosts.is_empty() && report.credentials_complete);
}

/// Go: `TestBuildCarriesBothAgentRefusalsWhenBothHold`
#[tokio::test]
async fn build_carries_both_agent_refusals_when_both_hold() {
    let mut scratch = Scratch::default();
    let config = docker_config(&mut scratch, r#"{"auths": {}, "credsStore": "desktop"}"#);
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    options.runner = runner(missing_cli);
    options.docker_config_dir = config;
    let report = build(options).await;
    assert!(report.projects.len() == 1 && !report.projects[0].refresh_eligible);
    let reason = &report.projects[0].reason;
    for want in ["is not a docker command", "credsStore"] {
        assert!(
            reason.contains(want),
            "{reason:?} does not mention {want:?}"
        );
    }
    // One line: a reason is rendered where a second line simply disappears.
    assert!(!reason.contains('\n'), "{reason:?}");
}

/// Go: `TestBuildStillAnswersAPermanentConfigRefusalWhenTheCLIProbeTimesOut`
#[tokio::test]
async fn build_still_answers_a_permanent_config_refusal_when_the_cli_probe_times_out() {
    let mut scratch = Scratch::default();
    let config = docker_config(&mut scratch, r#"{"auths": {}, "credsStore": "desktop"}"#);
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    options.runner = runner(interrupted_cli);
    options.docker_config_dir = config;
    let report = Builder::new(options).build(&canceled()).await;
    assert!(!report.capability_complete);
    assert!(report.projects.len() == 1 && !report.projects[0].refresh_eligible);
    assert!(report.projects[0].reason.contains("credsStore"));
    assert!(report.capability_incomplete_reason.contains("in time"));
}

/// Go: `TestBuildDistinguishesNoCredentialsFromUnreadableOnes`, both subtests.
#[tokio::test]
async fn build_distinguishes_no_credentials_from_unreadable_ones() {
    // No config at all: a complete answer, the agent holds no credentials.
    let mut scratch = Scratch::default();
    let mut options = scratch.options(BTreeMap::new());
    options.docker_config_dir = super::text(&scratch.dir());
    let report = build(options).await;
    assert!(report.credential_hosts.is_empty() && report.credentials_complete);

    // A config that cannot be parsed: not complete, and its contents travel in no reason.
    let config = docker_config(
        &mut scratch,
        r#"{"auths": {"ghcr.io": {"auth": "c3VwZXItc2VjcmV0"}"#,
    );
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    options.docker_config_dir = config;
    let report = build(options).await;
    assert!(!report.credentials_complete);
    let quoted = format!(
        "{} {}",
        report.credentials_incomplete_reason, report.projects[0].reason
    );
    assert!(!quoted.contains("c3VwZXItc2VjcmV0"), "{quoted:?}");
}

/// Go: `TestBuildBoundsWhatItReports`
#[tokio::test]
async fn build_bounds_what_it_reports() {
    let mut scratch = Scratch::default();
    let (dir, _) = scratch.working_project();
    let projects: BTreeMap<String, _> = (0..200)
        .map(|index| {
            let key = format!("project-{index}");
            (key.clone(), project(&key, &dir))
        })
        .collect();
    let configured = projects.len();
    let report = build(scratch.options(projects)).await;
    assert!(report.projects.len() < configured);
    // The agent is the one that knows the report is partial, so it says so.
    assert!(report.capability_incomplete_reason.contains("more than"));
    assert!(!report.capability_complete);
}
