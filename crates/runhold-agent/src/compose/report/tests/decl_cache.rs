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

//! Go's `declcache_test.go`: a project's declared sets are reused while its inputs are
//! unchanged. Linux only in Go, as here: off Linux there is no stamp to cache on.

use std::collections::{BTreeMap, HashMap};
use std::path::Path;
use std::sync::{Arc, Mutex};

use clock::Clock;
use futures_util::future::BoxFuture;
use jiff::{SignedDuration, Timestamp};
use runhold_docker::CallContext;
use runhold_protocol::wire::ComposeProjectsSnapshot;

use super::{COMPOSE_FILE, Change, Scratch, change, executable, write};
use crate::compose::probe::{ProbeError, Runner};
use crate::compose::report::{Builder, Options};
use crate::compose::scan::Limits;
use crate::config::ComposeProject;

/// One change to a harness's inputs.
type Mutation = fn(&DeclHarness);

/// A step taken on one call of a [`StepClock`], given the call's index.
type Hook = Arc<dyn Fn(i64) + Send + Sync>;

/// A clock that starts a minute past the files a test wrote and moves one millisecond per call
/// (`stepClock`); its hook, when set, runs on every call.
struct StepClock {
    state: Mutex<(Timestamp, i64)>,
    hook: Mutex<Option<Hook>>,
}

impl StepClock {
    fn new(base: Timestamp) -> Self {
        Self {
            state: Mutex::new((base, 0)),
            hook: Mutex::new(None),
        }
    }

    fn call_count(&self) -> i64 {
        self.state.lock().expect("lock").1
    }

    /// The index of the call that returned `instant`.
    fn call_of(&self, instant: Timestamp) -> i64 {
        let base = self.state.lock().expect("lock").0;
        instant
            .duration_since(base)
            .as_millis()
            .try_into()
            .expect("in range")
    }

    /// The time the next call would return, without making one.
    fn peek(&self) -> Timestamp {
        let (base, calls) = *self.state.lock().expect("lock");
        base + SignedDuration::from_millis(calls + 1)
    }

    fn set_hook(&self, hook: Option<Hook>) {
        *self.hook.lock().expect("lock") = hook;
    }

    fn advance(&self, by: SignedDuration) {
        let mut state = self.state.lock().expect("lock");
        state.0 += by;
    }
}

impl Clock for StepClock {
    fn now(&self) -> Timestamp {
        let (now, call) = {
            let mut state = self.state.lock().expect("lock");
            state.1 += 1;
            (state.0 + SignedDuration::from_millis(state.1), state.1)
        };
        let hook = self.hook.lock().expect("lock").clone();
        if let Some(hook) = hook {
            hook(call);
        }
        now
    }
}

/// A step taken while a fork runs, given the project it enumerates.
type During = Arc<dyn Fn(&str) + Send + Sync>;

/// Answers the three name lists, counts forks per project, and lets a test act during a fork or
/// fail one (`enumerator`).
struct Enumerator {
    clock: Arc<StepClock>,
    forks: Mutex<HashMap<String, usize>>,
    last_fork: Mutex<Option<Timestamp>>,
    during: Mutex<Option<During>>,
    fail_for: Mutex<String>,
    canceled: Mutex<bool>,
}

impl Enumerator {
    fn count(&self, project: &str) -> usize {
        self.forks
            .lock()
            .expect("lock")
            .get(project)
            .copied()
            .unwrap_or_default()
    }
}

impl Runner for Enumerator {
    fn run<'call>(
        &'call self,
        cx: &'call CallContext,
        _name: &'call str,
        args: &'call [&'call str],
    ) -> BoxFuture<'call, Result<Vec<u8>, ProbeError>> {
        Box::pin(async move {
            let project = args
                .windows(2)
                .find(|pair| pair[0] == "--project-name")
                .map_or("", |pair| pair[1])
                .to_owned();
            *self
                .forks
                .lock()
                .expect("lock")
                .entry(project.clone())
                .or_default() += 1;
            *self.last_fork.lock().expect("lock") = Some(self.clock.peek());
            let during = self.during.lock().expect("lock").clone();
            let failing = *self.fail_for.lock().expect("lock") == project;
            if let Some(during) = during {
                during(&project);
            }
            if failing {
                return Err(ProbeError::Failed(
                    if *self.canceled.lock().expect("lock") {
                        "enumerate: context deadline exceeded".to_owned()
                    } else {
                        "exit status 1".to_owned()
                    },
                ));
            }
            if let Some(why) = cx.err() {
                return Err(ProbeError::Failed(format!("enumerate: {}", why.text())));
            }
            Ok(match args.last().copied() {
                Some("--services") => b"web\n".to_vec(),
                Some("--networks") => b"default\n".to_vec(),
                _ => b"data\n".to_vec(),
            })
        })
    }
}

/// A builder over one project per name, each in its own directory with a compose.yaml whose
/// service reads web.env and no env file configured, so `<working_dir>/.env` is an input
/// (`declHarness`).
struct DeclHarness {
    builder: Builder,
    clock: Arc<StepClock>,
    runner: Arc<Enumerator>,
    plugin: String,
    root: std::path::PathBuf,
    projects: BTreeMap<String, ComposeProject>,
    _scratch: Scratch,
}

impl DeclHarness {
    fn new(names: &[&str]) -> Self {
        let mut scratch = Scratch::default();
        let plugin = scratch.plugin();
        let mut projects = BTreeMap::new();
        for name in names {
            let dir = scratch.dir();
            write(&dir.join("compose.yaml"), COMPOSE_FILE);
            write(&dir.join("web.env"), "TZ=UTC\n");
            projects.insert((*name).to_owned(), super::project(name, &dir));
        }
        let clock = Arc::new(StepClock::new(
            scratch.file_now() + SignedDuration::from_mins(1),
        ));
        let runner = Arc::new(Enumerator {
            clock: Arc::clone(&clock),
            forks: Mutex::default(),
            last_fork: Mutex::default(),
            during: Mutex::default(),
            fail_for: Mutex::default(),
            canceled: Mutex::default(),
        });
        let root = scratch.native_root();
        let builder = Self::builder(&projects, &runner, &plugin, &root, &clock);
        Self {
            builder,
            clock,
            runner,
            plugin,
            root,
            projects,
            _scratch: scratch,
        }
    }

    fn builder(
        projects: &BTreeMap<String, ComposeProject>,
        runner: &Arc<Enumerator>,
        plugin: &str,
        root: &Path,
        clock: &Arc<StepClock>,
    ) -> Builder {
        Builder::new(Options {
            projects: projects.clone(),
            runner: Arc::clone(runner) as Arc<dyn Runner>,
            plugin_path: plugin.to_owned(),
            root: root.to_owned(),
            mounts: None,
            docker_config_dir: String::new(),
            docker_host: String::new(),
            limits: Limits::DEFAULT,
            clock: Arc::clone(clock) as Arc<dyn Clock>,
        })
    }

    /// A builder over the harness's projects as they are now.
    fn rebuild(&mut self) {
        self.builder = Self::builder(
            &self.projects,
            &self.runner,
            &self.plugin,
            &self.root,
            &self.clock,
        );
    }

    async fn cycle(&self) -> ComposeProjectsSnapshot {
        self.builder.declared(&CallContext::new(), 1).await
    }

    fn file(&self, project: &str, name: &str) -> std::path::PathBuf {
        self.projects[project].working_dir.join(name)
    }

    fn set_during(&self, during: Option<During>) {
        *self.runner.during.lock().expect("lock") = during;
    }

    #[track_caller]
    fn require_forks(&self, project: &str, want: usize, why: &str) {
        assert_eq!(self.runner.count(project), want, "{project}: {why}");
    }
}

/// The names placed in a snapshot.
fn placed(snapshot: &ComposeProjectsSnapshot) -> Vec<&str> {
    snapshot
        .projects
        .iter()
        .map(|declared| declared.project.as_str())
        .collect()
}

/// A compose.yaml that differs from [`COMPOSE_FILE`].
fn rewritten() -> String {
    format!("{COMPOSE_FILE}    restart: always\n")
}

/// Go: `TestDeclarationsAreEnumeratedOnceWhileInputsAreUnchanged`
#[tokio::test]
async fn declarations_are_enumerated_once_while_inputs_are_unchanged() {
    let harness = DeclHarness::new(&["alpha", "beta"]);
    for _ in 0..4 {
        let snapshot = harness.cycle().await;
        assert!(snapshot.complete, "{snapshot:?}");
        assert_eq!(placed(&snapshot), ["alpha", "beta"]);
    }
    harness.require_forks("alpha", 3, "four cycles over unchanged inputs");
    harness.require_forks("beta", 3, "four cycles over unchanged inputs");
}

/// Go: `TestDeclarationsAreReenumeratedWhenAnInputChanges`, one row per subtest.
#[tokio::test]
async fn declarations_are_reenumerated_when_an_input_changes() {
    let cases: [(&str, Mutation); 3] = [
        ("the config file is rewritten", |harness| {
            write(&harness.file("alpha", "compose.yaml"), &rewritten());
        }),
        (
            "a .env appears where no env file is configured",
            |harness| {
                write(&harness.file("alpha", ".env"), "TAG=2\n");
            },
        ),
        ("the plugin is replaced", |harness| {
            let plugin = Path::new(&harness.plugin);
            let replacement = plugin.with_extension("new");
            executable(&replacement, "#!/bin/sh\necho new\n");
            change(plugin, &Change::Rename { from: &replacement });
        }),
    ];
    for (name, mutate) in cases {
        let harness = DeclHarness::new(&["alpha"]);
        harness.cycle().await;
        harness.cycle().await;
        harness.require_forks("alpha", 3, &format!("{name}: unchanged so far"));
        mutate(&harness);
        let snapshot = harness.cycle().await;
        harness.require_forks("alpha", 6, &format!("{name}: an input changed"));
        assert!(
            snapshot.complete && snapshot.projects.len() == 1,
            "{name}: {snapshot:?}"
        );
    }
}

/// Go: `TestDeclarationsFollowAConfiguredEnvFile`
#[tokio::test]
async fn declarations_follow_a_configured_env_file() {
    let mut harness = DeclHarness::new(&["alpha"]);
    harness.projects.get_mut("alpha").expect("alpha").env_files = vec!["web.env".to_owned()];
    harness.rebuild();
    harness.cycle().await;
    harness.cycle().await;
    harness.require_forks("alpha", 3, "unchanged so far");
    write(&harness.file("alpha", "web.env"), "TZ=Europe/Rome\n");
    harness.cycle().await;
    harness.require_forks("alpha", 6, "the configured env file changed");
}

/// Go: `TestDeclarationsScanGate`: a project the scan refuses is enumerated every cycle and
/// never cached.
#[tokio::test]
async fn declarations_scan_gate() {
    let harness = DeclHarness::new(&["alpha"]);
    harness.cycle().await;
    harness.require_forks("alpha", 3, "the first cycle enumerates");
    change(&harness.file("alpha", "web.env"), &Change::Remove);
    harness.cycle().await;
    harness.cycle().await;
    harness.require_forks(
        "alpha",
        9,
        "a refused scan forks every cycle and caches nothing",
    );
}

/// Go: `TestDeclarationsNotCachedWhenAnInputMovesDuringTheForks`
#[tokio::test]
async fn declarations_not_cached_when_an_input_moves_during_the_forks() {
    let harness = DeclHarness::new(&["alpha"]);
    let compose = harness.file("alpha", "compose.yaml");
    let once = Arc::new(std::sync::Once::new());
    harness.set_during(Some(Arc::new(move |_: &str| {
        once.call_once(|| write(&compose, &rewritten()));
    })));
    harness.cycle().await;
    harness.set_during(None);
    // Past the racy window of that rewrite.
    harness.clock.advance(SignedDuration::from_mins(1));
    harness.cycle().await;
    harness.require_forks(
        "alpha",
        6,
        "an enumeration torn by a change must not be cached",
    );
    harness.cycle().await;
    harness.require_forks("alpha", 6, "the clean enumeration after it is");
}

/// Go: `TestDeclarationsDropAProjectThatChangedAfterItWasEnumerated`
#[tokio::test]
async fn declarations_drop_a_project_that_changed_after_it_was_enumerated() {
    let harness = DeclHarness::new(&["alpha", "beta"]);
    let compose = harness.file("alpha", "compose.yaml");
    let once = Arc::new(std::sync::Once::new());
    harness.set_during(Some(Arc::new(move |project: &str| {
        if project == "beta" {
            once.call_once(|| write(&compose, &rewritten()));
        }
    })));
    let snapshot = harness.cycle().await;
    harness.set_during(None);
    assert_eq!(placed(&snapshot), ["beta"], "alpha dropped");
    assert!(
        !snapshot.complete && snapshot.incomplete_reason.contains("alpha"),
        "{snapshot:?}"
    );
    harness.clock.advance(SignedDuration::from_mins(1));
    harness.cycle().await;
    harness.require_forks(
        "alpha",
        6,
        "alpha's entry is gone, so the retry enumerates it again",
    );
    harness.require_forks("beta", 3, "beta was unchanged and cached");
}

/// Go: `TestDeclarationsNeverCacheAFailure`, one row per subtest (timed out or not).
#[tokio::test]
async fn declarations_never_cache_a_failure() {
    for timed_out in [false, true] {
        let harness = DeclHarness::new(&["alpha"]);
        "alpha".clone_into(&mut harness.runner.fail_for.lock().expect("lock"));
        *harness.runner.canceled.lock().expect("lock") = timed_out;
        let snapshot = harness.cycle().await;
        assert!(
            !snapshot.complete && snapshot.projects.is_empty(),
            "timed out {timed_out}: {snapshot:?}"
        );
        harness.runner.fail_for.lock().expect("lock").clear();
        harness.cycle().await;
        harness.cycle().await;
        // One failed fork, then three for the retry, then nothing.
        harness.require_forks(
            "alpha",
            4,
            &format!("timed out {timed_out}: the failure is not cached; the success is"),
        );
    }
}

/// Go: `TestDeclarationsAreReenumeratedAtLeastHourly`
#[tokio::test]
async fn declarations_are_reenumerated_at_least_hourly() {
    let harness = DeclHarness::new(&["alpha"]);
    harness.cycle().await;
    harness.clock.advance(SignedDuration::from_mins(59));
    harness.cycle().await;
    harness.require_forks("alpha", 3, "inside the hour");
    harness.clock.advance(SignedDuration::from_mins(1));
    harness.cycle().await;
    harness.require_forks("alpha", 6, "at the hour");
}

/// Go: `TestDeclarationsCollectedAtOrdering`: `collected_at` is taken after the last fork and
/// before every project's final re-stamp, so a change landing at that very instant is caught.
#[tokio::test]
async fn declarations_collected_at_ordering() {
    let harness = DeclHarness::new(&["alpha"]);
    let collected = |snapshot: &ComposeProjectsSnapshot| {
        snapshot
            .collected_at
            .timestamp()
            .expect("a collection time")
    };

    let first = harness.cycle().await;
    let last_fork = harness
        .runner
        .last_fork
        .lock()
        .expect("lock")
        .expect("a fork");
    assert!(
        collected(&first) >= last_fork,
        "collected before the last fork"
    );

    // A cached cycle, to learn which of its clock calls is collected_at: every cached cycle
    // makes the same calls in the same order.
    let start = harness.clock.call_count();
    let learn = harness.cycle().await;
    let offset = harness.clock.call_of(collected(&learn)) - start;
    harness.require_forks("alpha", 3, "the second cycle was served from the cache");

    let start = harness.clock.call_count();
    let compose = harness.file("alpha", "compose.yaml");
    harness.clock.set_hook(Some(Arc::new(move |call| {
        if call == start + offset {
            write(&compose, &rewritten());
        }
    })));
    let third = harness.cycle().await;
    harness.clock.set_hook(None);
    assert_eq!(
        harness.clock.call_of(collected(&third)) - start,
        offset,
        "the cached cycle's calls changed order; the interruption missed collected_at"
    );
    assert!(
        third.projects.is_empty() && !third.complete,
        "alpha must be dropped: its re-stamp must follow collected_at: {third:?}"
    );
}
