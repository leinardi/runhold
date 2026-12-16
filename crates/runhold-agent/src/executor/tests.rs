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

//! Go: `internal/agent/executor/executor_test.go`, and the result texts of the phase's portgen
//! run.

use std::collections::{BTreeMap, HashMap};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::future::BoxFuture;
use runhold_docker::{
    CallContext, ContainerStats, ErrorKind, ExpectedImage, PruneCategoryResult, PrunePolicy,
    PruneResult, RolloutKind, Written,
};
use runhold_protocol::go_json;
use runhold_protocol::wire::{
    self, ActionRequestPayload, ActionResultPayload, ActionStatus, ActionType,
    ComposeRefreshRequest, ComposeRefreshResult, ErrorCode, ServiceUpdateResult, UpdateLanded,
};
use tokio::sync::Notify;

use super::operations::Refreshed;
use super::{ActionExecutor, ComposeRefresher, Document, Done, Operations};
use crate::engine::Failure;

/// Go's `errDockerFail`.
const DOCKER_ERROR: &str = "docker error";

type PruneFn = Box<dyn Fn(PrunePolicy) -> Result<PruneResult, Failure> + Send + Sync>;

/// Go's `mockOps`: each call is recorded as `<method>:<target>`; a method answers the failure
/// set for it, else success (an inspect `{"ID":"<kind>"}` unless a document is set).
#[derive(Default)]
struct FakeOps {
    calls: Mutex<Vec<String>>,
    failures: HashMap<&'static str, Failure>,
    documents: HashMap<&'static str, Vec<u8>>,
    prune: Option<PruneFn>,
    stats: Option<Vec<ContainerStats>>,
    /// Holds a stats call until notified, after saying it started.
    stats_gate: Option<(Arc<Notify>, Arc<Notify>)>,
    /// What a digest refresh says it wrote; a rolling update at version 7 when unset.
    written: Option<Written>,
}

impl FakeOps {
    fn failing(method: &'static str, failure: Failure) -> Self {
        Self {
            failures: HashMap::from([(method, failure)]),
            ..Self::default()
        }
    }

    fn calls(&self) -> Vec<String> {
        self.calls.lock().expect("lock").clone()
    }

    fn change(&self, method: &'static str, target: &str) -> Result<(), Failure> {
        self.calls
            .lock()
            .expect("lock")
            .push(format!("{method}:{target}"));
        self.failures.get(method).cloned().map_or(Ok(()), Err)
    }

    fn document(&self, method: &'static str, target: &str) -> Result<Vec<u8>, Failure> {
        self.change(method, target)?;
        Ok(self
            .documents
            .get(method)
            .cloned()
            .unwrap_or_else(|| format!(r#"{{"ID":"{method}"}}"#).into_bytes()))
    }
}

macro_rules! fake_changes {
    ($($name:ident -> $answer:ident;)*) => {
        $(
            fn $name<'call>(
                &'call self,
                _cx: &'call CallContext,
                id: &'call str,
            ) -> fake_changes!(@type $answer) {
                Box::pin(async move { self.$answer(stringify!($name), id) })
            }
        )*
    };
    (@type change) => { Done<'call> };
    (@type document) => { Document<'call> };
}

impl Operations for FakeOps {
    fake_changes! {
        restart_container -> change;
        stop_container -> change;
        remove_container -> change;
        restart_service -> change;
        remove_service -> change;
        remove_network -> change;
        remove_volume -> change;
        remove_config -> change;
        remove_secret -> change;
        inspect_container_json -> document;
        inspect_service_json -> document;
        inspect_network_json -> document;
        inspect_volume_json -> document;
        inspect_config_json -> document;
        inspect_secret_json -> document;
    }

    fn refresh_service_image_digest<'call>(
        &'call self,
        _cx: &'call CallContext,
        id: &'call str,
        digest: &'call str,
        expected: Option<ExpectedImage<'call>>,
    ) -> Refreshed<'call> {
        let target = match expected {
            None => format!("{id}@{digest}"),
            Some(expected) => format!(
                "{id}@{digest} if {}@{}",
                expected.reference, expected.digest
            ),
        };
        Box::pin(async move {
            self.change("refresh_service_image_digest", &target)?;
            Ok(self.written.clone().unwrap_or_else(|| Written {
                at_version: 7,
                old_image: "registry.example/app:1@sha256:old".to_owned(),
                new_image: format!("registry.example/app:1@{digest}"),
                rollout: RolloutKind::Rolling,
            }))
        })
    }

    fn engine_inspect<'call>(&'call self, _cx: &'call CallContext) -> Document<'call> {
        Box::pin(async move { self.document("engine_inspect", "") })
    }

    fn container_stats<'call>(
        &'call self,
        _cx: &'call CallContext,
        ids: &'call [String],
    ) -> BoxFuture<'call, Result<Vec<ContainerStats>, Failure>> {
        Box::pin(async move {
            self.change("container_stats", &ids.join(","))?;
            if let Some((started, release)) = &self.stats_gate {
                let released = release.notified();
                started.notify_one();
                released.await;
            }
            Ok(self.stats.clone().unwrap_or_default())
        })
    }

    fn prune_node<'call>(
        &'call self,
        _cx: &'call CallContext,
        policy: PrunePolicy,
    ) -> BoxFuture<'call, Result<PruneResult, Failure>> {
        Box::pin(async move {
            self.calls
                .lock()
                .expect("lock")
                .push(format!("prune_node:dry_run={}", policy.dry_run));
            self.prune
                .as_ref()
                .map_or_else(|| Ok(PruneResult::default()), |prune| prune(policy))
        })
    }
}

fn executor(ops: FakeOps) -> (ActionExecutor, Arc<FakeOps>) {
    let ops = Arc::new(ops);
    let executor = ActionExecutor::new(Arc::clone(&ops) as Arc<dyn Operations>, Arc::new(|| {}));
    (executor, ops)
}

/// Go's `makeReq`.
fn request(action: ActionType, target: &str) -> ActionRequestPayload {
    ActionRequestPayload {
        operation_id: "op-1".to_owned(),
        action,
        target_id: target.to_owned(),
        ..ActionRequestPayload::default()
    }
}

fn with_params(mut request: ActionRequestPayload, params: &[(&str, &str)]) -> ActionRequestPayload {
    request.params = params
        .iter()
        .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
        .collect::<BTreeMap<_, _>>();
    request
}

async fn execute(executor: &ActionExecutor, request: &ActionRequestPayload) -> ActionResultPayload {
    executor.run(&CallContext::new(), request).await
}

/// The result as Go's `json.Marshal` writes it.
fn json(result: &ActionResultPayload) -> String {
    go_json::to_string(result).expect("JSON")
}

fn inline(result: &ActionResultPayload) -> String {
    let output = result.output_ref.as_ref().expect("an output ref");
    String::from_utf8(output.inline.clone()).expect("UTF-8")
}

fn code(result: &ActionResultPayload) -> Option<ErrorCode> {
    result.error.as_ref().map(|error| error.code.clone())
}

/// Go: `TestExecute_ContainerRestart_Success`
#[tokio::test]
async fn execute_container_restart_success() {
    let (executor, ops) = executor(FakeOps::default());
    let result = execute(&executor, &request(ActionType::ContainerRestart, "c1")).await;
    assert_eq!(result.status, ActionStatus::Success);
    assert_eq!(result.operation_id, "op-1");
    assert_eq!(ops.calls(), ["restart_container:c1"]);
}

/// Go: `TestExecute`
#[tokio::test]
async fn execute_changes_succeed() {
    let cases = [
        (ActionType::ContainerStop, "c1", "stop_container:c1"),
        (ActionType::ContainerRemove, "c1", "remove_container:c1"),
        (ActionType::ServiceRestart, "svc1", "restart_service:svc1"),
        (ActionType::ServiceRemove, "svc1", "remove_service:svc1"),
    ];
    for (action, target, call) in cases {
        let (executor, ops) = executor(FakeOps::default());
        let result = execute(&executor, &request(action.clone(), target)).await;
        assert_eq!(result.status, ActionStatus::Success, "{action:?}");
        assert_eq!(ops.calls(), [call]);
    }
}

/// Go: `TestExecute_InventoryRefresh_CallsTrigger`
#[tokio::test]
async fn execute_inventory_refresh_calls_trigger() {
    let triggered = Arc::new(AtomicBool::new(false));
    let executor = {
        let triggered = Arc::clone(&triggered);
        ActionExecutor::new(
            Arc::new(FakeOps::default()),
            Arc::new(move || triggered.store(true, Ordering::SeqCst)),
        )
    };
    let result = execute(&executor, &request(ActionType::InventoryRefresh, "")).await;
    assert_eq!(
        json(&result),
        r#"{"operationId":"op-1","status":"success"}"#
    );
    assert!(
        triggered.load(Ordering::SeqCst),
        "refresh trigger not called"
    );
}

/// Go: `TestExecute_DockerFailure_ReturnsFailure`, and every change's text from the portgen run.
#[tokio::test]
async fn execute_docker_failure_returns_failure() {
    let cases = [
        (
            ActionType::ContainerRestart,
            "restart_container",
            "restart container",
        ),
        (
            ActionType::ContainerStop,
            "stop_container",
            "stop container",
        ),
        (
            ActionType::ContainerRemove,
            "remove_container",
            "remove container",
        ),
        (
            ActionType::ServiceRestart,
            "restart_service",
            "restart service",
        ),
        (
            ActionType::ServiceDigestRefresh,
            "refresh_service_image_digest",
            "refresh service image digest",
        ),
        (
            ActionType::ServiceRemove,
            "remove_service",
            "remove service",
        ),
        (
            ActionType::NetworkRemove,
            "remove_network",
            "remove network",
        ),
        (ActionType::VolumeRemove, "remove_volume", "remove volume"),
        (ActionType::ConfigRemove, "remove_config", "remove config"),
        (ActionType::SecretRemove, "remove_secret", "remove secret"),
        (
            ActionType::InspectContainer,
            "inspect_container_json",
            "inspect",
        ),
        (ActionType::InspectNode, "engine_inspect", "inspect"),
        (
            ActionType::StatsContainers,
            "container_stats",
            "container stats",
        ),
    ];
    for (action, method, context) in cases {
        let (executor, _) = executor(FakeOps::failing(method, Failure::other(DOCKER_ERROR)));
        let result = execute(&executor, &request(action.clone(), "t1")).await;
        // A refresh also says the update did not land (Go's answer predates `serviceUpdate`).
        let landed = if action == ActionType::ServiceDigestRefresh {
            r#","serviceUpdate":{"landed":"no"}"#
        } else {
            ""
        };
        assert_eq!(
            json(&result),
            format!(
                r#"{{"operationId":"op-1","status":"failure","error":{{"code":"internal","message":"{context}: docker error"}}{landed}}}"#
            ),
            "{action:?}"
        );
    }
}

/// Go: `TestExecute_InspectContainer_Success`
#[tokio::test]
async fn execute_inspect_container_success() {
    let raw = br#"{"id":"c1","name":"mycontainer"}"#.to_vec();
    let (executor, _) = executor(FakeOps {
        documents: HashMap::from([("inspect_container_json", raw.clone())]),
        ..FakeOps::default()
    });
    let result = execute(&executor, &request(ActionType::InspectContainer, "c1")).await;
    assert_eq!(result.status, ActionStatus::Success);
    assert_eq!(inline(&result).as_bytes(), raw);
}

/// Go: `TestExecute_InspectNode_AnswersWithTheEngine`
#[tokio::test]
async fn execute_inspect_node_answers_with_the_engine() {
    let raw = br#"{"ID":"ENGINE","Name":"castor"}"#.to_vec();
    let (executor, ops) = executor(FakeOps {
        documents: HashMap::from([("engine_inspect", raw.clone())]),
        ..FakeOps::default()
    });
    let result = execute(&executor, &request(ActionType::InspectNode, "node-1")).await;
    assert_eq!(result.status, ActionStatus::Success);
    assert_eq!(ops.calls(), ["engine_inspect:"]);
    assert_eq!(inline(&result).as_bytes(), raw);
}

fn huge() -> Vec<u8> {
    format!(r#"{{"data":"{}"}}"#, "x".repeat(256 * 1024 + 1)).into_bytes()
}

/// Go: `TestExecute_InspectNode_TooLarge`
#[tokio::test]
async fn execute_inspect_node_too_large() {
    let (executor, _) = executor(FakeOps {
        documents: HashMap::from([("engine_inspect", huge())]),
        ..FakeOps::default()
    });
    let result = execute(&executor, &request(ActionType::InspectNode, "node-1")).await;
    assert_eq!(code(&result), Some(ErrorCode::TooLarge));
}

/// Go: `TestExecute_InspectService_TooLarge`, with the portgen run's text, and a document of
/// exactly the cap, which still fits.
#[tokio::test]
async fn execute_inspect_service_too_large() {
    let exact = format!(r#""{}""#, "x".repeat(256 * 1024 - 2)).into_bytes();
    let (executor, _) = executor(FakeOps {
        documents: HashMap::from([
            ("inspect_service_json", huge()),
            ("inspect_container_json", exact),
        ]),
        ..FakeOps::default()
    });
    let result = execute(&executor, &request(ActionType::InspectService, "s")).await;
    assert_eq!(
        json(&result),
        r#"{"operationId":"op-1","status":"failure","error":{"code":"too_large","message":"inspect payload 262156 bytes exceeds 262144 byte cap"}}"#
    );
    let fits = execute(&executor, &request(ActionType::InspectContainer, "c")).await;
    assert_eq!(fits.status, ActionStatus::Success);
    assert_eq!(inline(&fits).len(), 262_144);
}

/// Go: `TestExecute_ResourceInspects_ReachTheirOwnReader`
#[tokio::test]
async fn execute_resource_inspects_reach_their_own_reader() {
    let cases = [
        (
            ActionType::InspectNetwork,
            "net-1",
            "inspect_network_json:net-1",
        ),
        (
            ActionType::InspectVolume,
            "data",
            "inspect_volume_json:data",
        ),
        (
            ActionType::InspectConfig,
            "cfg-1",
            "inspect_config_json:cfg-1",
        ),
        (
            ActionType::InspectSecret,
            "sec-1",
            "inspect_secret_json:sec-1",
        ),
    ];
    for (action, target, call) in cases {
        let (executor, ops) = executor(FakeOps::default());
        let result = execute(&executor, &request(action.clone(), target)).await;
        assert_eq!(result.status, ActionStatus::Success, "{action:?}");
        assert_eq!(ops.calls(), [call]);
        assert!(!inline(&result).is_empty(), "the daemon document inline");
    }
}

/// Go: `TestExecute_UnknownAction_ReturnsFailure`, and the portgen texts of the actions the link
/// serves itself and of a Compose refresh with no refresher.
#[tokio::test]
async fn execute_unknown_action_returns_failure() {
    let cases = [
        (
            ActionType::from("unknown.action"),
            "unknown action \\\"unknown.action\\\"",
        ),
        (ActionType::LogsStart, "log streaming not yet implemented"),
        (ActionType::LogsStop, "log streaming not yet implemented"),
        (
            ActionType::AgentLogsStart,
            "log streaming not yet implemented",
        ),
        (
            ActionType::ServiceLogsStart,
            "log streaming not yet implemented",
        ),
        (
            ActionType::TerminalStart,
            "terminal actions must not reach the executor",
        ),
        (
            ActionType::TerminalStop,
            "terminal actions must not reach the executor",
        ),
        (
            ActionType::ComposeDigestRefresh,
            "this agent cannot run Compose refreshes",
        ),
    ];
    for (action, message) in cases {
        let (executor, ops) = executor(FakeOps::default());
        let result = execute(&executor, &request(action.clone(), "x")).await;
        assert_eq!(
            json(&result),
            format!(
                r#"{{"operationId":"op-1","status":"failure","error":{{"code":"internal","message":"{message}"}}}}"#
            ),
            "{action:?}"
        );
        assert!(ops.calls().is_empty(), "{action:?} reached the engine");
    }
}

fn two_containers() -> PruneFn {
    Box::new(|_| {
        Ok(PruneResult {
            containers: Some(PruneCategoryResult {
                count: 2,
                space_reclaimed: 1024,
                protected_skipped: 0,
            }),
            images: Some(PruneCategoryResult {
                count: 1,
                space_reclaimed: 0,
                protected_skipped: 3,
            }),
            ..PruneResult::default()
        })
    })
}

/// Go: `TestExecute_NodePrune_Success_RealRun_ComputesPlanFirst`, the envelope as the portgen run
/// wrote it.
#[tokio::test]
async fn execute_node_prune_success_real_run_computes_plan_first() {
    let policies = Arc::new(Mutex::new(Vec::new()));
    let (executor, ops) = {
        let policies = Arc::clone(&policies);
        let answer = two_containers();
        executor(FakeOps {
            prune: Some(Box::new(move |policy| {
                policies.lock().expect("lock").push(policy);
                answer(policy)
            })),
            ..FakeOps::default()
        })
    };
    let prune = with_params(
        request(ActionType::NodePrune, ""),
        &[
            ("until", "168h"),
            ("containers", "1"),
            ("images", "T"),
            ("all_images", "True"),
            ("dry_run", "false"),
            ("protect_override", "t"),
        ],
    );
    let result = execute(&executor, &prune).await;
    assert_eq!(result.status, ActionStatus::Success);
    assert_eq!(
        ops.calls(),
        ["prune_node:dry_run=true", "prune_node:dry_run=false"]
    );
    let wanted = PrunePolicy {
        until: Duration::from_hours(168),
        containers: true,
        images: true,
        all_images: true,
        protect_override: true,
        ..PrunePolicy::default()
    };
    assert_eq!(
        *policies.lock().expect("lock"),
        [
            PrunePolicy {
                dry_run: true,
                ..wanted
            },
            wanted
        ]
    );
    assert_eq!(
        inline(&result),
        r#"{"plan":{"containers":{"count":2,"spaceReclaimed":1024},"images":{"count":1,"spaceReclaimed":0,"protectedSkipped":3}},"result":{"containers":{"count":2,"spaceReclaimed":1024},"images":{"count":1,"spaceReclaimed":0,"protectedSkipped":3}}}"#
    );
}

/// Go: `TestExecute_NodePrune_DryRun_NeverComputesASeparatePlan`
#[tokio::test]
async fn execute_node_prune_dry_run_never_computes_a_separate_plan() {
    let (executor, ops) = executor(FakeOps {
        prune: Some(two_containers()),
        ..FakeOps::default()
    });
    let prune = with_params(
        request(ActionType::NodePrune, ""),
        &[("containers", "true"), ("dry_run", "true")],
    );
    let result = execute(&executor, &prune).await;
    assert_eq!(result.status, ActionStatus::Success);
    assert_eq!(ops.calls(), ["prune_node:dry_run=true"]);
    assert_eq!(
        inline(&result),
        r#"{"result":{"containers":{"count":2,"spaceReclaimed":1024},"images":{"count":1,"spaceReclaimed":0,"protectedSkipped":3}}}"#
    );
}

/// Go: `TestExecute_NodePrune_RealRun_PlanFailure_ReturnsFailureBeforeExecuting`
#[tokio::test]
async fn execute_node_prune_real_run_plan_failure_returns_failure_before_executing() {
    let (executor, ops) = executor(FakeOps {
        prune: Some(Box::new(|_| Err(Failure::other(DOCKER_ERROR)))),
        ..FakeOps::default()
    });
    let prune = with_params(
        request(ActionType::NodePrune, ""),
        &[("containers", "true"), ("dry_run", "false")],
    );
    let result = execute(&executor, &prune).await;
    assert_eq!(
        json(&result),
        r#"{"operationId":"op-1","status":"failure","error":{"code":"internal","message":"compute prune plan: docker error"}}"#
    );
    assert_eq!(
        ops.calls(),
        ["prune_node:dry_run=true"],
        "only the plan attempt"
    );
}

/// Go: `TestExecute_NodePrune_InvalidParam_ReturnsFailure`, with the portgen run's texts.
#[tokio::test]
async fn execute_node_prune_invalid_param_returns_failure() {
    let cases = [
        (
            ("until", "not-a-duration"),
            r#"parse prune policy: parse \"until\" duration \"not-a-duration\": time: invalid duration \"not-a-duration\""#,
        ),
        (
            ("until", "10"),
            r#"parse prune policy: parse \"until\" duration \"10\": time: missing unit in duration \"10\""#,
        ),
        (
            ("volumes", "yes"),
            r#"parse prune policy: parse \"volumes\" bool \"yes\": strconv.ParseBool: parsing \"yes\": invalid syntax"#,
        ),
    ];
    for (param, message) in cases {
        let (executor, ops) = executor(FakeOps::default());
        let result = execute(
            &executor,
            &with_params(request(ActionType::NodePrune, ""), &[param]),
        )
        .await;
        assert_eq!(
            json(&result),
            format!(
                r#"{{"operationId":"op-1","status":"failure","error":{{"code":"internal","message":"{message}"}}}}"#
            )
        );
        assert!(ops.calls().is_empty(), "nothing pruned");
    }
}

/// Go: `TestExecute_NodePrune_DockerFailure_ReturnsFailure`; an empty parameter is its default.
#[tokio::test]
async fn execute_node_prune_docker_failure_returns_failure() {
    let (executor, ops) = executor(FakeOps {
        prune: Some(Box::new(|policy| {
            if policy.dry_run {
                Ok(PruneResult::default())
            } else {
                Err(Failure::other(DOCKER_ERROR))
            }
        })),
        ..FakeOps::default()
    });
    let prune = with_params(
        request(ActionType::NodePrune, ""),
        &[("containers", "true"), ("until", ""), ("images", "")],
    );
    let result = execute(&executor, &prune).await;
    assert_eq!(result.status, ActionStatus::Failure);
    assert_eq!(
        result.error.map(|error| error.message).as_deref(),
        Some("prune node: docker error")
    );
    assert_eq!(
        ops.calls(),
        ["prune_node:dry_run=true", "prune_node:dry_run=false"]
    );
}

/// Go: `TestExecute_ContainerStats_ParsesIDListAndReturnsSamples`, the samples as the portgen run
/// encoded them, and Go's `null` for no IDs.
#[tokio::test]
async fn execute_container_stats_parses_id_list_and_returns_samples() {
    let samples = vec![
        ContainerStats {
            container_id: "c1".to_owned(),
            cpu_percent: 12.5,
            memory_bytes: 100,
            sampled_at: "2026-01-02T03:04:05Z".to_owned(),
            accounting: "confirmed".to_owned(),
            ..ContainerStats::default()
        },
        ContainerStats {
            container_id: "c2".to_owned(),
            err: "no such container".to_owned(),
            ..ContainerStats::default()
        },
    ];
    let encoded = r#"[{"containerId":"c1","cpuPercent":12.5,"memoryBytes":100,"memoryLimitBytes":0,"sampledAt":"2026-01-02T03:04:05Z","accounting":"confirmed"},{"containerId":"c2","cpuPercent":0,"memoryBytes":0,"memoryLimitBytes":0,"sampledAt":"","err":"no such container"}]"#;
    for (ids, call) in [
        ("c1,c2", "container_stats:c1,c2"),
        (",", "container_stats:,"),
        ("c1,,c2", "container_stats:c1,,c2"),
    ] {
        let (executor, ops) = executor(FakeOps {
            stats: Some(samples.clone()),
            ..FakeOps::default()
        });
        let stats = with_params(
            request(ActionType::StatsContainers, "svc1"),
            &[("container_ids", ids)],
        );
        let result = execute(&executor, &stats).await;
        assert_eq!(result.status, ActionStatus::Success);
        assert_eq!(ops.calls(), [call]);
        assert_eq!(inline(&result), encoded);
    }
    let (executor, ops) = executor(FakeOps::default());
    let result = execute(&executor, &request(ActionType::StatsContainers, "svc1")).await;
    assert_eq!(ops.calls(), ["container_stats:"]);
    assert_eq!(inline(&result), "null");
}

/// Go: `TestExecute_ContainerStats_DoesNotBlockOtherActions`
#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn execute_container_stats_does_not_block_other_actions() {
    let (started, release) = (Arc::new(Notify::new()), Arc::new(Notify::new()));
    let (executor, _) = executor(FakeOps {
        stats_gate: Some((Arc::clone(&started), Arc::clone(&release))),
        ..FakeOps::default()
    });
    let executor = Arc::new(executor);
    let sampling = {
        let executor = Arc::clone(&executor);
        tokio::spawn(async move {
            let stats = with_params(
                request(ActionType::StatsContainers, "svc1"),
                &[("container_ids", "c1")],
            );
            execute(&executor, &stats).await
        })
    };
    started.notified().await;
    let restart = request(ActionType::ContainerRestart, "c1");
    let restarted = tokio::time::timeout(Duration::from_secs(2), execute(&executor, &restart))
        .await
        .expect("restart blocked behind an in-flight stats sample");
    assert_eq!(restarted.status, ActionStatus::Success);
    release.notify_one();
    sampling.await.expect("the sample ends");
}

/// The executor's mutex: a second change waits for the first, decision 4.
#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn execute_changes_take_the_executor_mutex() {
    let (executor, _) = executor(FakeOps::default());
    let executor = Arc::new(executor);
    let held = executor.serial.lock().await;
    let restart = {
        let executor = Arc::clone(&executor);
        tokio::spawn(async move {
            execute(&executor, &request(ActionType::ContainerRestart, "c1")).await
        })
    };
    tokio::time::sleep(Duration::from_millis(50)).await;
    assert!(!restart.is_finished(), "a change ran beside another");
    drop(held);
    let result = restart.await.expect("the restart ends");
    assert_eq!(result.status, ActionStatus::Success);
}

/// Go: `TestExecutor_ResourceRemovals_DispatchToTheMatchingOperation`
#[tokio::test]
async fn executor_resource_removals_dispatch_to_the_matching_operation() {
    let cases = [
        (ActionType::NetworkRemove, "net-1", "remove_network:net-1"),
        (ActionType::VolumeRemove, "vol-1", "remove_volume:vol-1"),
        (ActionType::ConfigRemove, "cfg-1", "remove_config:cfg-1"),
        (ActionType::SecretRemove, "sec-1", "remove_secret:sec-1"),
    ];
    for (action, target, call) in cases {
        let (executor, ops) = executor(FakeOps::default());
        let result = execute(&executor, &request(action.clone(), target)).await;
        assert_eq!(result.status, ActionStatus::Success, "{action:?}");
        assert_eq!(ops.calls(), [call]);
    }
}

/// Go: `TestExecutor_ResourceRemoval_UnsupportedIsItsOwnErrorCode`, the portgen run's result.
#[tokio::test]
async fn executor_resource_removal_unsupported_is_its_own_error_code() {
    let refused = Failure::new(
        ErrorKind::RemovalUnsupported,
        "removal is not supported for this resource: volume driver \"some-plugin\" is not one \
         Runhold supports removing",
    );
    let (executor, _) = executor(FakeOps::failing("remove_volume", refused));
    let result = execute(&executor, &request(ActionType::VolumeRemove, "v")).await;
    assert_eq!(
        json(&result),
        r#"{"operationId":"op-1","status":"failure","error":{"code":"removal_unsupported","message":"removal is not supported for this resource: volume driver \"some-plugin\" is not one Runhold supports removing"}}"#
    );
}

/// Go: `TestExecutor_ServiceUpdate_UnsupportedIsItsOwnErrorCode`, the portgen run's result.
#[tokio::test]
async fn executor_service_update_unsupported_is_its_own_error_code() {
    let refused = Failure::new(
        ErrorKind::ServiceUpdateUnsupported,
        "restart service \"svc-1\": service update is not supported for this service: redeploy \
         the service",
    );
    let failed = Failure::other(DOCKER_ERROR);
    let cases = [
        (
            ActionType::ServiceRestart,
            "restart_service",
            &refused,
            ErrorCode::ServiceUpdateUnsupported,
        ),
        (
            ActionType::ServiceDigestRefresh,
            "refresh_service_image_digest",
            &refused,
            ErrorCode::ServiceUpdateUnsupported,
        ),
        (
            ActionType::ServiceRestart,
            "restart_service",
            &failed,
            ErrorCode::Internal,
        ),
        (
            ActionType::ServiceDigestRefresh,
            "refresh_service_image_digest",
            &failed,
            ErrorCode::Internal,
        ),
    ];
    for (action, method, error, wanted) in cases {
        let (executor, ops) = executor(FakeOps::failing(method, error.clone()));
        let refresh = with_params(
            request(action.clone(), "svc-1"),
            &[("digest", "sha256:abc")],
        );
        let result = execute(&executor, &refresh).await;
        assert_eq!(result.status, ActionStatus::Failure);
        assert_eq!(code(&result), Some(wanted.clone()), "{action:?}");
        if wanted == ErrorCode::ServiceUpdateUnsupported {
            assert_eq!(
                result.error.map(|error| error.message).as_deref(),
                Some(refused.to_string().as_str()),
                "the remedy, verbatim"
            );
        }
        if action == ActionType::ServiceDigestRefresh {
            assert_eq!(
                ops.calls(),
                ["refresh_service_image_digest:svc-1@sha256:abc"]
            );
        }
    }
}

/// A pinned refresh hands the checked reference and digest to the engine call, and a spec
/// redeployed since is its own code, never a generic failure.
#[tokio::test]
async fn a_pinned_refresh_passes_the_checked_image_and_reports_a_changed_spec() {
    let params = [
        ("digest", "sha256:new"),
        ("expected_ref", "registry.example/app:1"),
        ("expected_old_digest", "sha256:old"),
    ];
    let (pinning, ops) = executor(FakeOps::default());
    let refresh = with_params(
        request(ActionType::ServiceDigestRefreshPinned, "svc-1"),
        &params,
    );
    let result = execute(&pinning, &refresh).await;
    assert_eq!(result.status, ActionStatus::Success);
    assert_eq!(
        ops.calls(),
        ["refresh_service_image_digest:svc-1@sha256:new if registry.example/app:1@sha256:old"]
    );

    let changed = Failure::new(ErrorKind::SpecChanged, "spec image changed");
    let (refusing, _) = executor(FakeOps::failing("refresh_service_image_digest", changed));
    let result = execute(&refusing, &refresh).await;
    assert_eq!(result.status, ActionStatus::Failure);
    assert_eq!(code(&result), Some(ErrorCode::SpecChanged));
}

/// A refresh reports what it wrote, read from the spec the engine inspected, so the controller
/// can wait for the rollout, or know a service scaled to zero has none.
#[tokio::test]
async fn a_refresh_reports_what_it_wrote() {
    let (rolling, _) = executor(FakeOps::default());
    let refresh = with_params(
        request(ActionType::ServiceDigestRefresh, "svc-1"),
        &[("digest", "sha256:new")],
    );
    let result = execute(&rolling, &refresh).await;
    assert_eq!(result.status, ActionStatus::Success);
    assert_eq!(
        result.service_update,
        Some(ServiceUpdateResult {
            written_at_version: Some(7),
            old_image: "registry.example/app:1@sha256:old".to_owned(),
            new_image: "registry.example/app:1@sha256:new".to_owned(),
            rollout: wire::RolloutKind::Rolling,
            ..ServiceUpdateResult::default()
        })
    );

    let (scaled_down, _) = executor(FakeOps {
        written: Some(Written {
            at_version: 3,
            old_image: "app:1".to_owned(),
            new_image: "app:1@sha256:new".to_owned(),
            rollout: RolloutKind::None,
        }),
        ..FakeOps::default()
    });
    let result = execute(&scaled_down, &refresh).await;
    let update = result.service_update.expect("serviceUpdate");
    assert_eq!(update.rollout, wire::RolloutKind::None);
    assert_eq!(update.written_at_version, Some(3));
}

/// A failed refresh says whether the update may have landed: an answer lost after the request
/// went out is `unknown`, a refusal before it is `no`.
#[tokio::test]
async fn a_failed_refresh_says_whether_it_may_have_landed() {
    let lost = Failure::new(ErrorKind::Timeout, "context deadline exceeded").maybe_landed();
    let refused = Failure::new(ErrorKind::SpecChanged, "spec image changed");
    let cases = [
        (lost, ErrorCode::Internal, UpdateLanded::Maybe),
        (refused, ErrorCode::SpecChanged, UpdateLanded::No),
    ];
    let params = [
        ("digest", "sha256:new"),
        ("expected_ref", "registry.example/app:1"),
        ("expected_old_digest", "sha256:old"),
    ];
    for (failure, wanted_code, wanted_landed) in cases {
        let (failing, _) = executor(FakeOps::failing("refresh_service_image_digest", failure));
        let refresh = with_params(
            request(ActionType::ServiceDigestRefreshPinned, "svc-1"),
            &params,
        );
        let result = execute(&failing, &refresh).await;
        assert_eq!(result.status, ActionStatus::Failure);
        assert_eq!(code(&result), Some(wanted_code));
        assert_eq!(
            result.service_update,
            Some(ServiceUpdateResult {
                landed: wanted_landed,
                ..ServiceUpdateResult::default()
            })
        );
    }
}

/// A pinned refresh that names no reference is refused before the engine is asked.
#[tokio::test]
async fn a_pinned_refresh_without_a_reference_is_refused() {
    let (executor, ops) = executor(FakeOps::default());
    let refresh = with_params(
        request(ActionType::ServiceDigestRefreshPinned, "svc-1"),
        &[("digest", "sha256:new")],
    );
    let result = execute(&executor, &refresh).await;
    assert_eq!(result.status, ActionStatus::Failure);
    assert_eq!(code(&result), Some(ErrorCode::Internal));
    assert_eq!(
        result.service_update.map(|update| update.landed),
        Some(UpdateLanded::No)
    );
    assert!(ops.calls().is_empty());
}

/// Go: `TestExecutor_ResourceRemoval_DaemonRefusalIsAFailure`
#[tokio::test]
async fn executor_resource_removal_daemon_refusal_is_a_failure() {
    let (executor, _) = executor(FakeOps::failing(
        "remove_network",
        Failure::other(DOCKER_ERROR),
    ));
    let result = execute(&executor, &request(ActionType::NetworkRemove, "net-inuse")).await;
    assert_eq!(result.status, ActionStatus::Failure);
    assert_eq!(code(&result), Some(ErrorCode::Internal));
}

/// Answers every Compose refresh with `answer`, recording the request it was handed.
struct FakeCompose {
    answer: Result<ComposeRefreshResult, String>,
    seen: Mutex<Vec<Option<ComposeRefreshRequest>>>,
}

impl ComposeRefresher for FakeCompose {
    fn refresh<'call>(
        &'call self,
        _cx: &'call CallContext,
        request: Option<&'call ComposeRefreshRequest>,
    ) -> BoxFuture<'call, Result<ComposeRefreshResult, String>> {
        self.seen.lock().expect("lock").push(request.cloned());
        let answer = self.answer.clone();
        Box::pin(async move { answer })
    }
}

/// A wired refresher's result is carried as it is, its status read from its own determination
/// (`dispatchComposeRefresh`, `composeStatus`): one this build cannot resolve is `partial`, and a
/// refresher that could not run fails as `internal`, wrapped as Go wraps it.
#[tokio::test]
async fn executor_compose_refresh_reports_the_refreshers_terminal_state() {
    let refused = ComposeRefreshResult {
        determination: "refused".to_owned(),
        ..ComposeRefreshResult::default()
    };
    let unknown = ComposeRefreshResult {
        determination: "from-a-later-build".to_owned(),
        ..ComposeRefreshResult::default()
    };
    let cases = [
        (Ok(refused.clone()), ActionStatus::Failure, Some(refused)),
        (Ok(unknown.clone()), ActionStatus::Partial, Some(unknown)),
        (Err("boom".to_owned()), ActionStatus::Failure, None),
    ];
    for (answer, status, carried) in cases {
        let compose = Arc::new(FakeCompose {
            answer: answer.clone(),
            seen: Mutex::new(Vec::new()),
        });
        let (executor, _) = executor(FakeOps::default());
        let executor =
            executor.with_compose_refresh(Arc::clone(&compose) as Arc<dyn ComposeRefresher>);
        let mut action = request(ActionType::ComposeDigestRefresh, "");
        action.compose_refresh = Some(ComposeRefreshRequest {
            project: "media".to_owned(),
            ..ComposeRefreshRequest::default()
        });
        let result = executor.run(&CallContext::new(), &action).await;
        assert_eq!(result.status, status, "{answer:?}");
        assert_eq!(result.compose_refresh, carried, "{answer:?}");
        assert_eq!(result.operation_id, "op-1");
        if answer.is_err() {
            assert_eq!(
                result.error.map(|error| (error.code, error.message)),
                Some((
                    ErrorCode::Internal,
                    "compose digest refresh: boom".to_owned()
                ))
            );
        }
        assert_eq!(
            compose.seen.lock().expect("lock").clone(),
            vec![action.compose_refresh.clone()]
        );
    }
}
