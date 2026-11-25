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

//! The manifest's controls: each way a run can miss its manifest fails it, each malformed or
//! unreadable manifest is refused, and the recorded run prints what rust-common's run prints.

use std::cell::RefCell;
use std::collections::HashMap;
use std::io::{self, Write};
use std::path::Path;
use std::rc::Rc;
use std::time::Duration;

use testenv_core::context::Context;
use testenv_core::run_filter::RunFilter;
use testenv_core::testing::{Outcome, Output, Runner, RunnerConfig, TallyStyle, Test, TimeoutRule};

use super::{ENV_EXPECT_MANIFEST, ENV_IDENTITY_ONLY, Manifest, Mode, run_recorded};

const KNOWN: &[&str] = &["TestA", "TestB", "TestC"];

fn manifest(text: &str) -> Result<Manifest, String> {
    Manifest::parse(Path::new("cell.txt"), text, KNOWN).map_err(|error| error.to_string())
}

fn outcomes_error(listed: &str, outcomes: &[(&str, Outcome)]) -> String {
    manifest(listed)
        .unwrap()
        .check_outcomes(outcomes)
        .unwrap_err()
        .to_string()
}

fn mode(vars: &[(&str, &str)]) -> Result<Mode, String> {
    let vars: HashMap<String, String> = vars
        .iter()
        .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
        .collect();
    Mode::from_env(|key| vars.get(key).cloned(), KNOWN).map_err(|error| error.to_string())
}

/// The manifest the rust-controller cells use parses, against the suite's names for the tests
/// it lists: M4's frozen one (the probe from M4 phase 4, enrollment, the agent's liveness and the
/// fake agent from phase 5, the container reads and event-stream tests the read slice of phase 8
/// lets run, and phase 9's audit stream and webhook export; finding 143), and the node read and
/// the three terminal tests that M5 phase 2's `GET /api/audit` lets pass (finding 142), the
/// two consumer-inventory tests M5 phase 3 ports with the resource reads, and the inventory read
/// and the service creation time that M5 phase 4's service reads let pass, and the six log
/// stream tests, the two inspect tests and the two stats tests M5 phase 5 ports with the
/// inspect, stats and log stream routes, and the four action tests, the roles test and the
/// Compose projection that M5 phase 6's restarts, stops and removals let pass, and the registry
/// client's own test M5 phase 7 adds, which starts no controller process but runs the
/// controller's registry client in the suite (finding 164), and the two release-detection tests
/// M5 phase 8 ports with the image routes (finding 165), and the maintenance jobs, the four prune
/// tests, the Swarm digest refresh and the two Compose refresh tests M5 phase 10 lets pass with
/// the digest refresh, prune and Compose plan routes, with the suite helpers' control, whose
/// registry digest refresh subtest those routes let pass, and the two notification tests M5
/// phase 11 ports with the notification engine, and the Docker-unavailable start M6 phase 5
/// lets pass by storing the agent's Docker error on a text change (finding 195).
#[test]
fn the_shipped_manifest_parses() {
    let text = include_str!("../../manifests/rust-controller.txt");
    let suite = [
        "TestActions_ContainerLifecycle",
        "TestActions_ProtectLabel",
        "TestActions_ResourceRemoval",
        "TestActions_RestartRemove",
        "TestAgent_DockerUnavailableAtStartup",
        "TestAgent_Enrollment",
        "TestAgent_PingPongKeepsSessionOnline",
        "TestAudit_WebhookSink",
        "TestAuth_RolesAndTokens",
        "TestCompose_DigestRefresh",
        "TestCompose_RefreshRefusesUnconfiguredProject",
        "TestController_Healthz",
        "TestDigestRefresh_SwarmService",
        "TestEngineInspect_DescribesTheEngineOnAnyNode",
        "TestHarness_FakeAgentHello",
        "TestHarness_SuiteHelpers",
        "TestInspect_RecordsNoAudit",
        "TestInventory_ContainerState",
        "TestInventory_MovedTagKeepsDeclaredReference",
        "TestInventory_NodesAndAudit",
        "TestInventory_Read",
        "TestLogs_AgentOwn",
        "TestLogs_Basic",
        "TestLogs_Service",
        "TestLogs_ServiceSinceUntil",
        "TestLogs_ServiceUnreadableDriver",
        "TestLogs_TailSinceUntilAndDriver",
        "TestMaintenance_Jobs",
        "TestNotifications_ServiceUpdateFailed",
        "TestNotifications_WebhookBatchAndDedup",
        "TestPrune_LockedByDigestRefresh",
        "TestPrune_NodeOfflineAgentIsRefused",
        "TestPrune_NodeOnRequest",
        "TestPrune_ScheduledJob",
        "TestRegistry_PrivateRegistryClient",
        "TestRelease_Detection",
        "TestRelease_PrivateRegistry",
        "TestResources_ComposeProjectCountedOnce",
        "TestResources_ConsumerInventory",
        "TestStats_NoCgroupAccounting",
        "TestStats_OnDemand",
        "TestStream_ContainerStartedAtAgentStartIsCollected",
        "TestStream_DockerEvents",
        "TestStream_ExecEventsAreNotForwarded",
        "TestStream_InventoryEvents",
        "TestTerminal_DetachedSessions",
        "TestTerminal_Session",
        "TestTerminal_StopLeavesNoShell",
        "TestWorkloads_ComposeProjection",
        "TestWorkloads_SwarmServiceCreatedAt",
    ];
    let parsed = Manifest::parse(Path::new("rust-controller.txt"), text, &suite).unwrap();
    assert_eq!(parsed.names().collect::<Vec<_>>(), suite);
}

/// One name per line, in any order, with or without the final newline.
#[test]
fn names_are_read_one_per_line() {
    for text in ["TestB\nTestA\n", "TestB\nTestA"] {
        let parsed = manifest(text).unwrap();
        assert_eq!(
            parsed.names().collect::<Vec<_>>(),
            ["TestA", "TestB"],
            "{text:?}"
        );
        assert_eq!(parsed.path(), Path::new("cell.txt"));
    }
}

/// A manifest that lists no test is refused: it would certify a run of nothing.
#[test]
fn an_empty_manifest_is_refused() {
    for text in ["", "\n", "  \n\n"] {
        let error = manifest(text).unwrap_err();
        assert!(error.contains("lists no test"), "{text:?}: {error}");
        assert!(error.contains("cell.txt"), "{text:?}: {error}");
    }
}

/// Blank lines, comments, stray whitespace, CRLF endings, unknown names and duplicates are each
/// refused, naming the line.
#[test]
fn a_malformed_manifest_is_refused() {
    for (text, want) in [
        ("TestA\n\nTestB\n", "line 2 is blank"),
        ("TestA\n\n", "line 2 is blank"),
        ("# cell\nTestA\n", "line 1 is a comment"),
        (" TestA\n", "line 1: \" TestA\" is not a test of this suite"),
        ("TestA \n", "line 1: \"TestA \" is not a test of this suite"),
        (
            "TestA\r\n",
            "line 1: \"TestA\\r\" is not a test of this suite",
        ),
        (
            "TestA\nTestZ\n",
            "line 2: \"TestZ\" is not a test of this suite",
        ),
        ("^TestA$\n", "is not a test of this suite"),
        ("TestA\nTestA\n", "line 2: \"TestA\" is listed twice"),
    ] {
        let error = manifest(text).unwrap_err();
        assert!(error.contains(want), "{text:?}: {error}");
    }
}

/// A manifest that cannot be read (missing, a directory, not UTF-8) is refused, naming the path.
#[test]
fn an_unreadable_manifest_is_refused() {
    let dir = tempfile::tempdir().unwrap();
    let missing = dir.path().join("missing.txt");
    let binary = dir.path().join("binary.txt");
    std::fs::write(&binary, b"Test\xff\n").unwrap();
    for path in [missing.as_path(), dir.path(), binary.as_path()] {
        let error = Manifest::read(path, KNOWN).unwrap_err().to_string();
        assert!(
            error.starts_with(&format!("{ENV_EXPECT_MANIFEST}: read {}: ", path.display())),
            "{error}"
        );
    }
    let good = dir.path().join("good.txt");
    std::fs::write(&good, "TestC\n").unwrap();
    assert_eq!(
        Manifest::read(&good, KNOWN)
            .unwrap()
            .names()
            .collect::<Vec<_>>(),
        ["TestC"]
    );
}

/// Every listed test passing, and nothing else running, meets the manifest.
#[test]
fn a_run_of_exactly_the_listed_tests_passes() {
    let listed = manifest("TestA\nTestB\n").unwrap();
    listed
        .check_outcomes(&[("TestB", Outcome::Passed), ("TestA", Outcome::Passed)])
        .unwrap();
    listed.check_selection(&["TestA", "TestB"]).unwrap();
}

/// A listed test that did not run fails the run.
#[test]
fn a_listed_test_that_did_not_run_fails() {
    let error = outcomes_error("TestA\nTestB\n", &[("TestA", Outcome::Passed)]);
    assert_eq!(
        error,
        "manifest cell.txt not met:\n  TestB: listed but did not run"
    );
}

/// A listed test that skipped fails the run, though the tally counts it apart from failures.
#[test]
fn a_listed_test_that_skipped_fails() {
    let error = outcomes_error(
        "TestA\nTestB\n",
        &[("TestA", Outcome::Passed), ("TestB", Outcome::Skipped)],
    );
    assert_eq!(
        error,
        "manifest cell.txt not met:\n  TestB: listed but skipped"
    );
}

/// A listed test that failed fails the run.
#[test]
fn a_listed_test_that_failed_fails() {
    let error = outcomes_error("TestA\n", &[("TestA", Outcome::Failed)]);
    assert_eq!(
        error,
        "manifest cell.txt not met:\n  TestA: listed and failed"
    );
}

/// An unlisted test that ran fails the run, even when it passed.
#[test]
fn an_unlisted_test_that_ran_fails() {
    for outcome in [Outcome::Passed, Outcome::Skipped, Outcome::Failed] {
        let error = outcomes_error("TestA\n", &[("TestA", Outcome::Passed), ("TestC", outcome)]);
        assert_eq!(
            error, "manifest cell.txt not met:\n  TestC: ran but is not listed",
            "{outcome:?}"
        );
    }
}

/// Every problem is listed, not only the first.
#[test]
fn every_problem_is_reported() {
    let error = outcomes_error(
        "TestA\nTestB\n",
        &[("TestB", Outcome::Skipped), ("TestC", Outcome::Passed)],
    );
    assert_eq!(
        error,
        "manifest cell.txt not met:\n  TestA: listed but did not run\n  TestB: listed but \
         skipped\n  TestC: ran but is not listed"
    );
}

/// A `--run` selection that differs from the manifest is refused before the cluster comes up.
#[test]
fn a_selection_other_than_the_manifest_is_refused() {
    let listed = manifest("TestA\nTestB\n").unwrap();
    let error = listed
        .check_selection(&["TestA", "TestC"])
        .unwrap_err()
        .to_string();
    assert_eq!(
        error,
        "manifest cell.txt not met:\n  TestB: listed but not selected by --run\n  TestC: \
         selected by --run but not listed"
    );
}

/// Unset, empty and `false` run the suite; `true` is identity only; any other value is refused.
#[test]
fn identity_only_takes_true_or_false() {
    assert_eq!(mode(&[]).unwrap(), Mode::Suite);
    for value in ["", "false"] {
        assert_eq!(mode(&[(ENV_IDENTITY_ONLY, value)]).unwrap(), Mode::Suite);
    }
    assert_eq!(
        mode(&[(ENV_IDENTITY_ONLY, "true")]).unwrap(),
        Mode::IdentityOnly
    );
    for value in ["1", "TRUE", "True", "yes", " true", "true\n"] {
        let error = mode(&[(ENV_IDENTITY_ONLY, value)]).unwrap_err();
        assert!(error.starts_with(ENV_IDENTITY_ONLY), "{value:?}: {error}");
    }
}

/// A manifest variable that is set is read; set but empty, or naming an unreadable or empty
/// file, it is refused; it cannot be combined with identity only.
#[test]
fn the_manifest_variable_is_read_or_refused() {
    let dir = tempfile::tempdir().unwrap();
    let good = dir.path().join("good.txt");
    std::fs::write(&good, "TestA\n").unwrap();
    let empty = dir.path().join("empty.txt");
    std::fs::write(&empty, "").unwrap();
    let good = good.to_str().unwrap();

    let Mode::Manifest(listed) = mode(&[(ENV_EXPECT_MANIFEST, good)]).unwrap() else {
        panic!("{ENV_EXPECT_MANIFEST}={good} is not the manifest mode");
    };
    assert_eq!(listed.names().collect::<Vec<_>>(), ["TestA"]);

    let error = mode(&[(ENV_EXPECT_MANIFEST, "")]).unwrap_err();
    assert!(error.contains("set but empty"), "{error}");
    let missing = dir.path().join("missing.txt");
    for path in [missing.to_str().unwrap(), empty.to_str().unwrap()] {
        let error = mode(&[(ENV_EXPECT_MANIFEST, path)]).unwrap_err();
        assert!(error.starts_with(ENV_EXPECT_MANIFEST), "{path}: {error}");
    }
    let error = mode(&[(ENV_EXPECT_MANIFEST, good), (ENV_IDENTITY_ONLY, "true")]).unwrap_err();
    assert!(error.contains("cannot be met"), "{error}");
    let Mode::Manifest(_) =
        mode(&[(ENV_EXPECT_MANIFEST, good), (ENV_IDENTITY_ONLY, "false")]).unwrap()
    else {
        panic!("{ENV_IDENTITY_ONLY}=false turned the manifest off");
    };
}

/// A buffer the runner writes to and the test reads back.
#[derive(Clone, Default)]
struct Shared(Rc<RefCell<Vec<u8>>>);

impl Write for Shared {
    fn write(&mut self, bytes: &[u8]) -> io::Result<usize> {
        self.0.borrow_mut().extend_from_slice(bytes);
        Ok(bytes.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

impl Shared {
    /// The output, each `--- VERDICT: name (0.00s)` line without its seconds.
    fn text(&self) -> String {
        let text = String::from_utf8(self.0.borrow().clone()).unwrap();
        text.lines()
            .map(|line| match line.rfind(" (") {
                Some(at) if line.trim_start().starts_with("--- ") => &line[..at],
                Some(_) | None => line,
            })
            .collect::<Vec<_>>()
            .join("\n")
    }
}

const CONFIG: RunnerConfig = RunnerConfig {
    prefix: "[it]",
    usage: "usage: integration [--run <pattern>]",
    timeout_env: "RUNHOLD_TEST_SUITE_TIMEOUT",
    default_timeout: Duration::from_mins(10),
    timeout_rule: TimeoutRule::Clamped,
    deadline_check: false,
    tally: TallyStyle::WithSkipped,
};

const RECORDED: &[Test] = &[
    Test {
        name: "TestA",
        run: |_test| Box::pin(async { Ok(()) }),
    },
    Test {
        name: "TestB",
        run: |test| Box::pin(async move { Err(test.skip("not here")) }),
    },
    Test {
        name: "TestC",
        run: |test| Box::pin(async move { Err(test.fatal("broken")) }),
    },
];

/// The recorded run keeps each test's outcome and prints what `Runner::run_tests` prints, in
/// both tally styles, so the matrix target's skip count still reads the same line.
#[tokio::test]
async fn the_recorded_run_prints_what_run_tests_prints() {
    let tests: Vec<&Test> = RECORDED.iter().collect();
    let filter = RunFilter::parse("").unwrap();
    for tally in [TallyStyle::WithSkipped, TallyStyle::PassedFailed] {
        let config = RunnerConfig { tally, ..CONFIG };
        let (theirs, ours) = (Shared::default(), Shared::default());
        let want = Runner::with_output(config, Output::to(theirs.clone()))
            .run_tests(&tests, &Context::background(), &filter)
            .await;
        let (got, outcomes) = run_recorded(
            &Runner::with_output(config, Output::to(ours.clone())),
            &tests,
            &Context::background(),
            &filter,
        )
        .await;
        assert_eq!(got, want, "{tally:?}");
        assert_eq!(ours.text(), theirs.text(), "{tally:?}");
        assert_eq!(
            outcomes,
            [
                ("TestA", Outcome::Passed),
                ("TestB", Outcome::Skipped),
                ("TestC", Outcome::Failed)
            ],
            "{tally:?}"
        );
    }
}
