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

//! The whole refresh against a fake engine and a script standing in for the plugin
//! (`refresh_test.go`). `TestRefreshNeedsAGate` has no port: a [`Request`] holds its [`Gate`] by
//! value, so a refresh without one cannot be built, which is what that test asserted at run time.

use std::collections::BTreeMap;
use std::path::PathBuf;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use runhold_docker::{CallContext, ContainerHealth, ContainerInfo, NetworkInfo, VolumeInfo};
use runhold_protocol::labels::compose;

use super::super::preflight::Admission;
use super::super::refresh::refuse_self;
use super::super::refusal::Error;
use super::super::{
    AGENT_BUDGET, Answer, AuditResult, CLI_BUDGET, Cause, Determination, Escalation, Facts,
    FailureKind, Gate, HistoryOutcome, Node, Outcome, Quiescence, REAP_WAIT, Reason, Request,
    TERMINATE_GRACE, Timings, refresh,
};
use super::{THE_HASH, World, labels, spawning, text};
use crate::compose::probe::Environment;
use crate::engine::Failure;

/// The digest the instances run before the command (`digestOld`).
pub(super) const DIGEST_OLD: &str =
    "nginx@sha256:1111111111111111111111111111111111111111111111111111111111111111";
/// The digest a pull lands (`digestNew`).
pub(super) const DIGEST_NEW: &str =
    "nginx@sha256:2222222222222222222222222222222222222222222222222222222222222222";

/// A changing healthcheck answer (`healthOverride`).
type HealthOverride = Arc<dyn Fn(&str) -> ContainerHealth + Send + Sync>;

/// A fake engine and a fake plugin (`node`): what the refresh sees before the command, what it
/// sees afterwards, and a script that flips between the two by writing a marker.
pub(super) struct Setup {
    pub(super) world: World,
    pub(super) after: Facts,
    pub(super) health: BTreeMap<String, ContainerHealth>,
    pub(super) script: Option<String>,
    pub(super) exit_code: i32,
    /// Mutates the second observation, the one immediately before the command.
    pub(super) before_command: Option<fn(&mut Facts)>,
    pub(super) health_override: Option<HealthOverride>,
    pub(super) observe_error: Option<Failure>,
}

impl Setup {
    /// `newNode`: the instance runs a digest, and a project volume nothing declares is in the
    /// snapshot on the strength of its Compose labels alone.
    pub(super) fn new(mut world: World) -> Self {
        world.container_mut(0).image_digest = DIGEST_OLD.to_owned();
        world.facts.volumes = vec![VolumeInfo {
            volume_name: "media_data".to_owned(),
            driver: "local".to_owned(),
            mountpoint: "/var/lib/docker/volumes/media_data/_data".to_owned(),
            created_at: "2026-09-01T10:00:00Z".to_owned(),
            labels: Some(labels(&[
                (compose::PROJECT, "media"),
                (compose::VOLUME, "data"),
            ])),
            ..VolumeInfo::default()
        }];
        let after = world.facts.clone();
        Self {
            world,
            after,
            health: BTreeMap::new(),
            script: None,
            exit_code: 0,
            before_command: None,
            health_override: None,
            observe_error: None,
        }
    }

    /// What a recreate looks like: a new container, the same Compose number, the pulled digest.
    pub(super) fn replace_instance(&mut self, id: &str, digest: &str) {
        self.after.containers.clear();
        self.add_after_instance(id, digest, "1");
    }

    pub(super) fn add_after_instance(&mut self, id: &str, digest: &str, number: &str) {
        self.after.containers.push(ContainerInfo {
            image_digest: digest.to_owned(),
            ..super::instance(id, "nginx:1", THE_HASH, number)
        });
    }

    fn marker(&self) -> PathBuf {
        self.world.path("ran")
    }

    /// Assembles the refresh (`request`), writing the script that stands in for the plugin. The
    /// waits are short: what is under test is which branch is taken.
    pub(super) fn request(mut self) -> (Request, Probe) {
        let marker = self.marker();
        let argv = self.world.path("argv");
        let script = self.script.take().unwrap_or_else(|| {
            format!(
                "#!/bin/sh\necho \"$@\" > {}\ntouch {}\nexit {}\n",
                argv.display(),
                marker.display(),
                self.exit_code
            )
        });
        self.world.plugin_path = self.world.write_file("docker-compose-run", &script, 0o700);
        let health_samples = Arc::new(AtomicUsize::new(0));
        let node = FakeNode {
            marker: marker.clone(),
            before: self.world.facts.clone(),
            after: self.after,
            health: self.health,
            before_command: self.before_command,
            health_override: self.health_override,
            observe_error: self.observe_error,
            observations: AtomicUsize::new(0),
            health_samples: Arc::clone(&health_samples),
        };
        let request = Request {
            options: self.world.options(),
            target: self.world.target.clone(),
            binding: self.world.binding.clone(),
            node: Arc::new(node),
            gate: Gate::new(),
            docker_host: "unix:///var/run/docker.sock".to_owned(),
            quiescence: Quiescence::default(),
            timings: Timings {
                wait: Duration::from_millis(50),
                ..Timings::default()
            },
        };
        let probe = Probe {
            marker,
            argv,
            dir: text(self.world.dir.path()),
            health_samples,
            _dir: self.world.dir,
        };
        (request, probe)
    }
}

/// What a test reads back after the refresh: whether the plugin ran, with which argv.
pub(super) struct Probe {
    marker: PathBuf,
    argv: PathBuf,
    pub(super) dir: String,
    pub(super) health_samples: Arc<AtomicUsize>,
    _dir: tempfile::TempDir,
}

impl Probe {
    pub(super) fn ran(&self) -> bool {
        self.marker.exists()
    }

    pub(super) fn argv(&self) -> String {
        std::fs::read_to_string(&self.argv).expect("the recorded argv")
    }
}

struct FakeNode {
    marker: PathBuf,
    before: Facts,
    after: Facts,
    health: BTreeMap<String, ContainerHealth>,
    before_command: Option<fn(&mut Facts)>,
    health_override: Option<HealthOverride>,
    observe_error: Option<Failure>,
    observations: AtomicUsize,
    health_samples: Arc<AtomicUsize>,
}

/// The second observation is the one taken immediately before the command.
const BEFORE_COMMAND_OBSERVATION: usize = 2;

impl Node for FakeNode {
    /// The world before the command until the plugin has run, the world after it once it has.
    fn observe<'call>(&'call self, _: &'call CallContext) -> Answer<'call, Facts> {
        let answer = if let Some(error) = &self.observe_error {
            Err(error.clone())
        } else {
            let observation = self.observations.fetch_add(1, Ordering::SeqCst) + 1;
            if self.marker.exists() {
                Ok(self.after.clone())
            } else {
                let mut facts = self.before.clone();
                if let (BEFORE_COMMAND_OBSERVATION, Some(mutate)) =
                    (observation, self.before_command)
                {
                    mutate(&mut facts);
                }
                Ok(facts)
            }
        };
        Box::pin(async move { answer })
    }

    /// A running container with no healthcheck by default, which is what most images are.
    fn health<'call>(
        &'call self,
        _: &'call CallContext,
        container_id: &'call str,
    ) -> Answer<'call, ContainerHealth> {
        self.health_samples.fetch_add(1, Ordering::SeqCst);
        let health = match &self.health_override {
            Some(answer) => answer(container_id),
            None => self
                .health
                .get(container_id)
                .cloned()
                .unwrap_or(ContainerHealth {
                    running: true,
                    ..ContainerHealth::default()
                }),
        };
        Box::pin(async move { Ok(health) })
    }
}

async fn run(request: Request) -> Outcome {
    refresh(&CallContext::new(), request)
        .await
        .expect("the refresh reaches an outcome")
}

/// Go: `TestRefreshArgvIsTheOneCommand`
#[tokio::test]
async fn refresh_argv_is_the_one_command() {
    let _spawning = spawning().await;
    let mut world = World::new();
    world.project.profiles = vec!["gpu".to_owned()];
    world.project.env_files = vec![".env".to_owned()];
    world.write_file(".env", "TAG=1\n", 0o600);
    let (request, probe) = Setup::new(world).request();

    let outcome = run(request).await;

    assert_eq!(
        outcome.determination,
        Determination::Unchanged,
        "an unmoved digest ({:?})",
        outcome.cause
    );
    let argv = probe.argv();
    let dir = &probe.dir;
    for expected in [
        "--project-name media".to_owned(),
        format!("--project-directory {dir}"),
        format!("--file {dir}/compose.yaml"),
        format!("--env-file {dir}/.env"),
        "--profile gpu".to_owned(),
        "up --detach --pull always --no-deps --no-build --scale web=1 web".to_owned(),
    ] {
        assert!(argv.contains(&expected), "argv {argv:?} lacks {expected:?}");
    }
    // The service is the last bare positional: a trailing flag would be another operation.
    assert!(
        argv.trim().ends_with(" web"),
        "argv {argv:?} ends elsewhere"
    );
}

/// Go: `TestQuiescenceFitsInsideTheAgentBudget`
#[test]
fn quiescence_fits_inside_the_agent_budget() {
    let kill_path = CLI_BUDGET + TERMINATE_GRACE + REAP_WAIT + Quiescence::default().window;

    assert!(
        kill_path < AGENT_BUDGET,
        "a force-killed refresh takes up to {kill_path:?}, past the agent's {AGENT_BUDGET:?}"
    );
}

/// One row of `TestRefreshPostcondition`.
struct Row {
    name: &'static str,
    exit_code: i32,
    arrange: fn(&mut Setup),
    determined: Determination,
    cause: Option<Cause>,
    history: HistoryOutcome,
    digest: &'static str,
    quarantine: bool,
}

const POSTCONDITIONS: &[Row] = &[
    Row {
        name: "every instance came back on a new digest",
        exit_code: 0,
        arrange: |setup| setup.replace_instance("container-2", DIGEST_NEW),
        determined: Determination::Refreshed,
        cause: None,
        history: HistoryOutcome::Applied,
        digest: DIGEST_NEW,
        quarantine: false,
    },
    Row {
        name: "nothing changed, because the tag still resolves to what is deployed",
        exit_code: 0,
        arrange: |_| {},
        determined: Determination::Unchanged,
        cause: None,
        history: HistoryOutcome::Skipped,
        digest: DIGEST_OLD,
        quarantine: false,
    },
    Row {
        name: "the command failed and the postcondition proves it changed nothing",
        exit_code: 1,
        arrange: |_| {},
        determined: Determination::Unchanged,
        cause: None,
        history: HistoryOutcome::Failed,
        digest: DIGEST_OLD,
        quarantine: false,
    },
    Row {
        name: "the command failed but the refresh landed anyway",
        exit_code: 1,
        arrange: |setup| setup.replace_instance("container-2", DIGEST_NEW),
        determined: Determination::Refreshed,
        cause: None,
        history: HistoryOutcome::Applied,
        digest: DIGEST_NEW,
        quarantine: false,
    },
    Row {
        name: "an instance came back unhealthy",
        exit_code: 0,
        arrange: |setup| {
            setup.replace_instance("container-2", DIGEST_NEW);
            setup.health.insert(
                "container-2".to_owned(),
                ContainerHealth {
                    running: true,
                    configured: true,
                    status: "unhealthy".to_owned(),
                },
            );
        },
        determined: Determination::Mixed,
        cause: Some(Cause::InstancesDiffer),
        history: HistoryOutcome::Partial,
        digest: DIGEST_NEW,
        quarantine: false,
    },
    Row {
        // `--scale` was pinned to the frozen count: a larger one is a scale change nobody asked
        // for.
        name: "more instances than the preflight froze",
        exit_code: 0,
        arrange: |setup| {
            setup.replace_instance("container-2", DIGEST_NEW);
            setup.add_after_instance("container-3", DIGEST_NEW, "2");
        },
        determined: Determination::Unauthorized,
        cause: Some(Cause::InstanceCountChanged),
        history: HistoryOutcome::Timeout,
        digest: "",
        quarantine: true,
    },
    Row {
        name: "an instance never came back",
        exit_code: 0,
        arrange: |setup| setup.after.containers.clear(),
        determined: Determination::Unevaluated,
        cause: Some(Cause::InstancesMissing),
        history: HistoryOutcome::Timeout,
        digest: "",
        quarantine: true,
    },
    Row {
        // A digest Runhold could not read is not evidence that nothing happened.
        name: "the digest cannot be read afterwards",
        exit_code: 0,
        arrange: |setup| setup.replace_instance("container-2", ""),
        determined: Determination::Unevaluated,
        cause: Some(Cause::DigestUnobservable),
        history: HistoryOutcome::Timeout,
        digest: "",
        quarantine: true,
    },
    Row {
        name: "the instance is running a different reference than the one authorized",
        exit_code: 0,
        arrange: |setup| {
            setup.replace_instance("container-2", DIGEST_NEW);
            if let Some(cont) = setup.after.containers.first_mut() {
                cont.image_ref = "nginx:2".to_owned();
            }
        },
        determined: Determination::Unauthorized,
        cause: Some(Cause::ImageReferenceChanged),
        history: HistoryOutcome::Timeout,
        digest: "",
        quarantine: true,
    },
    Row {
        // A network removed and recreated shares its name and nothing else.
        name: "the project network was replaced",
        exit_code: 0,
        arrange: |setup| {
            setup.replace_instance("container-2", DIGEST_NEW);
            if let Some(network) = setup.after.networks.first_mut() {
                network.network_id = "net-2".to_owned();
            }
        },
        determined: Determination::Unauthorized,
        cause: Some(Cause::NetworkChanged),
        history: HistoryOutcome::Timeout,
        digest: "",
        quarantine: true,
    },
    Row {
        name: "a project network was created",
        exit_code: 0,
        arrange: |setup| {
            setup.replace_instance("container-2", DIGEST_NEW);
            setup.after.networks.push(NetworkInfo {
                network_id: "net-9".to_owned(),
                name: "media_extra".to_owned(),
                labels: Some(labels(&[
                    (compose::PROJECT, "media"),
                    (compose::NETWORK, "extra"),
                ])),
                ..NetworkInfo::default()
            });
        },
        determined: Determination::Unauthorized,
        cause: Some(Cause::NetworkChanged),
        history: HistoryOutcome::Timeout,
        digest: "",
        quarantine: true,
    },
    Row {
        // Same name, driver and mount point, every byte gone: the creation time moves.
        name: "the project volume was replaced under the same name",
        exit_code: 0,
        arrange: |setup| {
            setup.replace_instance("container-2", DIGEST_NEW);
            if let Some(volume) = setup.after.volumes.first_mut() {
                volume.created_at = "2026-09-02T10:00:00Z".to_owned();
            }
        },
        determined: Determination::Unauthorized,
        cause: Some(Cause::VolumeChanged),
        history: HistoryOutcome::Timeout,
        digest: "",
        quarantine: true,
    },
];

/// Go: `TestRefreshPostcondition` (its subtests are the rows of [`POSTCONDITIONS`])
#[tokio::test]
async fn refresh_postcondition() {
    let _spawning = spawning().await;
    for row in POSTCONDITIONS {
        let name = row.name;
        let mut setup = Setup::new(World::new());
        setup.exit_code = row.exit_code;
        (row.arrange)(&mut setup);
        let (request, _probe) = setup.request();

        let outcome = run(request).await;

        assert_eq!(outcome.determination, row.determined, "{name}: {outcome:?}");
        if row.cause.is_some() {
            assert_eq!(outcome.cause, row.cause, "{name}");
        }
        assert_eq!(outcome.state.history, row.history, "{name}");
        assert_eq!(outcome.state.quarantine, row.quarantine, "{name}");
        // History is written from what was observed, never from what was expected.
        if !row.digest.is_empty() {
            assert_eq!(outcome.digest, row.digest, "{name}");
        }
    }
}

/// Go: `TestRefreshMixedInstances`
#[tokio::test]
async fn refresh_mixed_instances() {
    let _spawning = spawning().await;
    let mut world = World::new();
    world.add_instance("container-2", "nginx:1", THE_HASH, "2");
    world.container_mut(1).image_digest = DIGEST_OLD.to_owned();
    let mut setup = Setup::new(world);
    setup.replace_instance("container-3", DIGEST_NEW);
    setup.add_after_instance("container-2", DIGEST_OLD, "2");
    let (request, _probe) = setup.request();

    let outcome = run(request).await;

    assert_eq!(outcome.determination, Determination::Mixed, "{outcome:?}");
    // An observation, not the absence of one.
    assert_eq!(outcome.state.audit, AuditResult::Partial);
    assert!(!outcome.state.quarantine, "nothing here is unknown");
    let refreshed: Vec<bool> = outcome
        .instances
        .iter()
        .map(|instance| instance.refreshed)
        .collect();
    assert_eq!(refreshed, [true, false], "number 1 refreshed, number 2 not");
    // No single digest history could record.
    assert_eq!(outcome.digest, "");
}

/// Go: `TestRefreshForcedKillIsUnknown`
#[tokio::test]
async fn refresh_forced_kill_is_unknown() {
    let _spawning = spawning().await;
    let mut setup = Setup::new(World::new());
    setup.script = Some("#!/bin/sh\nsleep 30\n".to_owned());
    // The instances come back perfectly: the observation is favorable and the outcome still
    // unknown.
    setup.replace_instance("container-2", DIGEST_NEW);
    let (mut request, _probe) = setup.request();
    request.timings.escalation = Escalation {
        budget: Duration::from_millis(150),
        grace: Duration::from_millis(20),
        reap: Duration::from_millis(20),
    };
    request.quiescence = Quiescence {
        window: Duration::from_millis(50),
        interval: Duration::from_millis(10),
        stable: 3,
    };

    let outcome = run(request).await;

    assert_eq!(outcome.determination, Determination::Unknown);
    assert!(outcome.state.quarantine, "a forced kill did not quarantine");
    assert_eq!(outcome.state.audit, AuditResult::Indeterminate);
    assert_eq!(outcome.failure, FailureKind::Timeout);
}

/// Go: `TestRefreshRefusesADuplicate`
#[tokio::test]
async fn refresh_refuses_a_duplicate() {
    let _spawning = spawning().await;
    let (request, probe) = Setup::new(World::new()).request();
    let _claim = request
        .gate
        .acquire(&request.target)
        .expect("the first claim");

    let outcome = run(request).await;

    assert_eq!(outcome.determination, Determination::Refused);
    assert_eq!(outcome.refusal, Some(Reason::RefreshInFlight));
    assert!(!probe.ran(), "the duplicate ran the command anyway");
}

/// Go: `TestRefreshReportsAPreflightRefusalAsAnOutcome`
#[tokio::test]
async fn refresh_reports_a_preflight_refusal_as_an_outcome() {
    let _spawning = spawning().await;
    let mut world = World::new();
    world.facts.networks.clear();
    let (request, probe) = Setup::new(world).request();

    let outcome = run(request).await;

    assert_eq!(outcome.refusal, Some(Reason::DeclaredResourceMissing));
    assert!(!outcome.detail.is_empty(), "a reason code alone");
    assert!(!probe.ran(), "a refused preflight ran the command");
}

/// Go: `TestRefreshRefusesWhenTheInstancesChangedUnderIt`
#[tokio::test]
async fn refresh_refuses_when_the_instances_changed_under_it() {
    let _spawning = spawning().await;
    let mut setup = Setup::new(World::new());
    // The observation immediately before the command sees a container recreated in the gap.
    setup.before_command = Some(|facts| {
        if let Some(cont) = facts.containers.first_mut() {
            cont.container_id = "container-9".to_owned();
        }
    });
    let (request, probe) = setup.request();

    let outcome = run(request).await;

    assert_eq!(outcome.refusal, Some(Reason::InstancesChanged));
    assert!(!probe.ran(), "the command ran against unchecked instances");
}

/// Go: `TestRefreshReportsAnInterruptionAsAnError`
#[tokio::test]
async fn refresh_reports_an_interruption_as_an_error() {
    let _spawning = spawning().await;
    let mut setup = Setup::new(World::new());
    setup.observe_error = Some(Failure::other("context canceled"));
    let (request, _probe) = setup.request();

    let error = refresh(&CallContext::new(), request)
        .await
        .expect_err("an interruption reached a verdict");

    assert_eq!(error.reason(), None, "{error}");
    assert_eq!(
        error.to_string(),
        "observe the node before the preflight: context canceled"
    );
}

/// Go: `TestRefreshRefusesAnUnreadableDigestBeforeRunning`
#[tokio::test]
async fn refresh_refuses_an_unreadable_digest_before_running() {
    let _spawning = spawning().await;
    let mut setup = Setup::new(World::new());
    setup.world.container_mut(0).image_digest.clear();
    let (request, probe) = setup.request();

    let outcome = run(request).await;

    assert_eq!(outcome.refusal, Some(Reason::DigestUnreadable));
    assert!(
        !outcome.state.quarantine,
        "a refusal quarantined the target"
    );
    assert!(!probe.ran(), "the command ran with no digest to compare");
}

/// A refresh whose instances include the agent's own container is refused before anything is
/// pulled: `up` would stop the process carrying the refresh out, and the target would be
/// quarantined for an outcome nobody was left to report. The environment names the container
/// without the containerized flag only so the path proof, which needs mounts, stays out of the
/// way; [`refuse_self`] reads the ID either way.
#[tokio::test]
async fn refresh_refuses_to_replace_the_agent_running_it() {
    let _spawning = spawning().await;
    let mut setup = Setup::new(World::new());
    let own = setup.world.container_mut(0).container_id.clone();
    setup.world.environment = Environment {
        container_id: own,
        ..Environment::default()
    };
    let (request, probe) = setup.request();

    let outcome = run(request).await;

    assert_eq!(outcome.refusal, Some(Reason::SelfRefresh));
    assert!(
        !outcome.state.quarantine,
        "a refusal quarantined the target"
    );
    assert!(
        !probe.ran(),
        "the command ran against the agent's own container"
    );
}

#[test]
fn refuse_self_needs_the_agents_container_to_be_named() {
    let own = "3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809";
    let admission = Admission {
        container_ids: vec!["aaaa".to_owned(), own[..12].to_owned()],
        ..Admission::default()
    };
    let refused = |environment: &Environment| match refuse_self(environment, &admission) {
        Err(Error::Refused(refusal)) => Some(refusal.reason()),
        Err(Error::Failed(text)) => panic!("not a refusal: {text}"),
        Ok(()) => None,
    };
    // Its own container among the instances, by full ID or the short one inventory may carry.
    assert_eq!(
        refused(&Environment {
            containerized: true,
            container_id: own.to_owned(),
            ..Environment::default()
        }),
        Some(Reason::SelfRefresh)
    );
    // In a container it could not name: nothing shows the set excludes it.
    assert_eq!(
        refused(&Environment {
            containerized: true,
            ..Environment::default()
        }),
        Some(Reason::SelfRefresh)
    );
    // Another container, or a native agent: nothing to refuse.
    assert_eq!(
        refused(&Environment {
            containerized: true,
            container_id: "b".repeat(64),
            ..Environment::default()
        }),
        None
    );
    assert_eq!(refused(&Environment::default()), None);
}

/// Go: `TestRefreshRefusesAVolumeItCannotTellApartFromAReplacement`
#[tokio::test]
async fn refresh_refuses_a_volume_it_cannot_tell_apart_from_a_replacement() {
    let _spawning = spawning().await;
    let mut setup = Setup::new(World::new());
    if let Some(volume) = setup.world.facts.volumes.first_mut() {
        volume.created_at.clear();
    }
    let (request, probe) = setup.request();

    let outcome = run(request).await;

    assert_eq!(outcome.refusal, Some(Reason::ResourceIdentityUnprovable));
    assert!(!probe.ran(), "the command ran against an unprovable volume");
}

/// Go: `TestRefreshWaitsForAHealthcheckToReport`
#[tokio::test]
async fn refresh_waits_for_a_healthcheck_to_report() {
    let _spawning = spawning().await;
    let mut setup = Setup::new(World::new());
    setup.replace_instance("container-2", DIGEST_NEW);
    let counted = Arc::new(Mutex::new(0_u32));
    setup.health_override = Some(Arc::new(move |_| {
        let mut count = counted.lock().expect("the sample count");
        *count += 1;
        ContainerHealth {
            running: true,
            configured: true,
            status: if *count == 1 { "starting" } else { "healthy" }.to_owned(),
        }
    }));
    let (mut request, probe) = setup.request();
    request.timings.wait = Duration::from_secs(1);
    request.timings.poll = Duration::from_millis(5);

    let outcome = run(request).await;

    assert_eq!(
        outcome.determination,
        Determination::Refreshed,
        "{:?}",
        outcome.cause
    );
    let sampled = probe.health_samples.load(Ordering::SeqCst);
    assert!(
        sampled >= 2,
        "health sampled {sampled} time(s); no second poll"
    );
}
