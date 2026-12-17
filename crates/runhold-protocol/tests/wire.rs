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

//! The tests of `internal/transport/wire/wire_test.go`, one for one.

use std::collections::BTreeMap;

use runhold_protocol::go_json;
use runhold_protocol::wire::{
    AGENT_REPORT_VERSION, ActionRequestPayload, ActionResultPayload, ActionStatus, ActionType,
    AgentReport, ConfigRecord, ContainerRecord, Envelope, ErrorCode, ErrorPayload,
    HeartbeatPayload, HelloPayload, InventoryKind, InventorySnapshotPayload, LogLine,
    LogsChunkPayload, LogsEndPayload, MessageType, MountRef, NetworkRecord, NodeRecord, ObjectRef,
    OutputRef, RolloutKind, SecretRecord, ServiceRecord, ServiceUpdateResult, TaskRecord,
    TerminalEndPayload, TerminalInputPayload, TerminalOutputPayload, TerminalResizePayload,
    TerminalStartParams, TerminalStartedPayload, UpdateLanded, VolumeRecord,
};
use serde::Serialize;
use serde::de::DeserializeOwned;
use serde_json::Value;
use serde_json::value::RawValue;

fn round_trip<T: Serialize + DeserializeOwned>(value: &T) -> T {
    let bytes = go_json::to_vec(value).unwrap_or_else(|error| panic!("encode: {error}"));
    serde_json::from_slice(&bytes).unwrap_or_else(|error| panic!("decode: {error}"))
}

fn object<T: Serialize>(value: &T) -> serde_json::Map<String, Value> {
    let bytes = go_json::to_vec(value).unwrap_or_else(|error| panic!("encode: {error}"));
    let value: Value =
        serde_json::from_slice(&bytes).unwrap_or_else(|error| panic!("decode: {error}"));
    value
        .as_object()
        .cloned()
        .unwrap_or_else(|| panic!("not an object: {value}"))
}

/// Go: `TestEnvelope_RoundTrip`
#[test]
fn envelope_round_trip() {
    let envelope = Envelope {
        message_type: MessageType::Heartbeat,
        id: "abc-123".to_owned(),
        payload: Some(RawValue::from_string(r#"{"key":"val"}"#.to_owned()).unwrap()),
        ..Envelope::default()
    };
    let got = round_trip(&envelope);
    assert_eq!(got.message_type, envelope.message_type);
    assert_eq!(got.id, envelope.id);
}

/// Go: `TestEnvelope_UnknownType_Tolerated`
#[test]
fn envelope_unknown_type_tolerated() {
    let raw = r#"{"type":"future.type","id":"x","ts":"2026-01-01T00:00:00Z","payload":{}}"#;
    let envelope: Envelope = serde_json::from_str(raw).unwrap();
    assert_eq!(envelope.message_type.as_str(), "future.type");
    assert!(matches!(
        envelope.message().unwrap(),
        runhold_protocol::wire::Message::Unknown(name) if name == "future.type"
    ));
}

fn build_test_snapshot() -> InventorySnapshotPayload {
    InventorySnapshotPayload {
        nodes: Some(vec![NodeRecord {
            node_id: "n1".to_owned(),
            hostname: "host1".to_owned(),
            role: "manager".to_owned(),
            ..NodeRecord::default()
        }]),
        containers: Some(vec![ContainerRecord {
            container_id: "c1".to_owned(),
            name: "web".to_owned(),
            status: "running".to_owned(),
            ..ContainerRecord::default()
        }]),
        services: Some(vec![ServiceRecord {
            service_id: "s1".to_owned(),
            name: "svc".to_owned(),
            mode: "replicated".to_owned(),
            ..ServiceRecord::default()
        }]),
        tasks: Some(vec![TaskRecord {
            task_id: "t1".to_owned(),
            service_id: "s1".to_owned(),
            current_state: "running".to_owned(),
            ..TaskRecord::default()
        }]),
        networks: Some(vec![NetworkRecord {
            network_id: "net1".to_owned(),
            name: "overlay".to_owned(),
            driver: "overlay".to_owned(),
            ..NetworkRecord::default()
        }]),
        volumes: Some(vec![VolumeRecord {
            volume_name: "vol1".to_owned(),
            driver: "local".to_owned(),
            ..VolumeRecord::default()
        }]),
        configs: Some(vec![ConfigRecord {
            config_id: "cfg1".to_owned(),
            name: "app.conf".to_owned(),
            ..ConfigRecord::default()
        }]),
        secrets: Some(vec![SecretRecord {
            secret_id: "sec1".to_owned(),
            name: "db-pass".to_owned(),
            ..SecretRecord::default()
        }]),
        ..InventorySnapshotPayload::default()
    }
}

/// Go: `TestInventorySnapshotPayload_RoundTrip`
#[test]
fn inventory_snapshot_payload_round_trip() {
    let got = round_trip(&build_test_snapshot());
    assert_eq!(got.nodes.unwrap()[0].node_id, "n1");
    assert_eq!(got.containers.unwrap()[0].container_id, "c1");
    assert_eq!(got.services.unwrap()[0].service_id, "s1");
    assert_eq!(got.tasks.unwrap()[0].task_id, "t1");
}

/// Go: `TestInventorySnapshotPayload_NetworksVolumesConfigsSecrets`
#[test]
fn inventory_snapshot_payload_networks_volumes_configs_secrets() {
    let got = round_trip(&build_test_snapshot());
    assert_eq!(got.networks.unwrap()[0].network_id, "net1");
    assert_eq!(got.volumes.unwrap()[0].volume_name, "vol1");
    assert_eq!(got.configs.unwrap()[0].config_id, "cfg1");
    assert_eq!(got.secrets.unwrap()[0].secret_id, "sec1");
}

/// Go: `TestInventorySnapshotPayload_GenerationAndCompleteness_RoundTrip`
#[test]
fn inventory_snapshot_payload_generation_and_completeness_round_trip() {
    let mut snapshot = build_test_snapshot();
    snapshot.generation = 42;
    snapshot.kinds = Some(vec![InventoryKind::Node, InventoryKind::Container]);
    snapshot.completeness = BTreeMap::from([
        (InventoryKind::Node, true),
        (InventoryKind::Container, false),
    ]);
    let got = round_trip(&snapshot);
    assert_eq!(got.generation, 42);
    assert_eq!(got.completeness.get(&InventoryKind::Node), Some(&true));
    assert_eq!(
        got.completeness.get(&InventoryKind::Container),
        Some(&false)
    );
}

/// Go: `TestHelloPayload_SelfNodeID_RoundTrip`
#[test]
fn hello_payload_self_node_id_round_trip() {
    let hello = HelloPayload {
        hostname: "manager-1".to_owned(),
        docker_available: true,
        swarm_role: "manager".to_owned(),
        self_node_id: "node-abc".to_owned(),
        ..HelloPayload::default()
    };
    assert_eq!(round_trip(&hello).self_node_id, "node-abc");
}

/// Go: `TestHeartbeatPayload_AgentReport_RoundTrip`
#[test]
fn heartbeat_payload_agent_report_round_trip() {
    let heartbeat = HeartbeatPayload {
        docker_available: true,
        report: AgentReport {
            version: AGENT_REPORT_VERSION,
            self_node_id: "node-xyz".to_owned(),
            ..AgentReport::default()
        },
        ..HeartbeatPayload::default()
    };
    let got = round_trip(&heartbeat);
    assert_eq!(got.report.version, AGENT_REPORT_VERSION);
    assert_eq!(got.report.self_node_id, "node-xyz");
}

/// Go: `TestHeartbeatPayload_PreV06_ReportDecodesToZeroValue`
#[test]
fn heartbeat_payload_pre_v06_report_decodes_to_zero_value() {
    let heartbeat: HeartbeatPayload = serde_json::from_str(r#"{"dockerAvailable":true}"#).unwrap();
    assert_eq!(heartbeat.report, AgentReport::default());
}

/// Go: `TestSecretRecord_NoValueField`
#[test]
fn secret_record_no_value_field() {
    let record = object(&SecretRecord {
        secret_id: "sec1".to_owned(),
        name: "password".to_owned(),
        ..SecretRecord::default()
    });
    for forbidden in ["value", "data", "spec"] {
        assert!(!record.contains_key(forbidden), "{forbidden}");
    }
}

/// Go: `TestConfigRecord_NoValueField`
#[test]
fn config_record_no_value_field() {
    let record = object(&ConfigRecord {
        config_id: "cfg1".to_owned(),
        name: "app.conf".to_owned(),
        ..ConfigRecord::default()
    });
    for forbidden in ["value", "data", "spec"] {
        assert!(!record.contains_key(forbidden), "{forbidden}");
    }
}

/// Go: `TestActionRequestPayload_RoundTrip`
#[test]
fn action_request_payload_round_trip() {
    let payload = ActionRequestPayload {
        operation_id: "op-001".to_owned(),
        action: ActionType::ContainerRestart,
        target_id: "ctr-abc".to_owned(),
        params: BTreeMap::from([("timeout".to_owned(), "30".to_owned())]),
        ..ActionRequestPayload::default()
    };
    let got = round_trip(&payload);
    assert_eq!(got.operation_id, payload.operation_id);
    assert_eq!(got.action, payload.action);
    assert_eq!(got.params["timeout"], "30");
}

/// Go: `TestActionResultPayload_RoundTrip`
#[test]
fn action_result_payload_round_trip() {
    let payload = ActionResultPayload {
        operation_id: "op-001".to_owned(),
        status: ActionStatus::Success,
        output_ref: Some(OutputRef {
            inline: br#"{"id":"svc-1"}"#.to_vec(),
            ..OutputRef::default()
        }),
        ..ActionResultPayload::default()
    };
    let got = round_trip(&payload);
    assert_eq!(got.status, payload.status);
    assert!(got.error.is_none(), "error should be absent on success");
    assert_eq!(got.output_ref, payload.output_ref);
}

/// A refresh's `serviceUpdate` round-trips, is absent when unset (an old agent's answer, and
/// every other action), and a value a newer agent adds is kept rather than refused.
#[test]
fn action_result_payload_service_update() {
    let written = ActionResultPayload {
        operation_id: "op-003".to_owned(),
        status: ActionStatus::Success,
        service_update: Some(ServiceUpdateResult {
            written_at_version: Some(42),
            old_image: "app:1@sha256:old".to_owned(),
            new_image: "app:1@sha256:new".to_owned(),
            rollout: RolloutKind::Rolling,
            ..ServiceUpdateResult::default()
        }),
        ..ActionResultPayload::default()
    };
    assert_eq!(
        object(&written)["serviceUpdate"],
        serde_json::json!({
            "writtenAtVersion": 42,
            "oldImage": "app:1@sha256:old",
            "newImage": "app:1@sha256:new",
            "rollout": "rolling",
        })
    );
    assert_eq!(round_trip(&written), written);

    let failed = ActionResultPayload {
        status: ActionStatus::Failure,
        service_update: Some(ServiceUpdateResult {
            landed: UpdateLanded::Maybe,
            ..ServiceUpdateResult::default()
        }),
        ..ActionResultPayload::default()
    };
    assert_eq!(
        object(&failed)["serviceUpdate"],
        serde_json::json!({"landed": "unknown"})
    );
    assert_eq!(round_trip(&failed), failed);

    let legacy = ActionResultPayload::default();
    assert!(!object(&legacy).contains_key("serviceUpdate"));
    let newer: ActionResultPayload = serde_json::from_str(
        r#"{"status":"success","serviceUpdate":{"rollout":"canary","landed":"partly"}}"#,
    )
    .unwrap_or_else(|error| panic!("decode: {error}"));
    let update = newer.service_update.unwrap_or_default();
    assert_eq!(update.rollout, RolloutKind::from("canary"));
    assert_eq!(update.landed, UpdateLanded::from("partly"));
}

/// Go: `TestActionResultPayload_Failure_RoundTrip`
#[test]
fn action_result_payload_failure_round_trip() {
    let payload = ActionResultPayload {
        operation_id: "op-002".to_owned(),
        status: ActionStatus::Failure,
        error: Some(ErrorPayload {
            code: ErrorCode::Timeout,
            message: "action timed out after 30s".to_owned(),
        }),
        ..ActionResultPayload::default()
    };
    let got = round_trip(&payload);
    assert_eq!(got.error.unwrap().code, ErrorCode::Timeout);
}

/// Go: `TestLogsChunkPayload_RoundTrip`
#[test]
fn logs_chunk_payload_round_trip() {
    let line = |ts: &str, stream: &str, text: &str| LogLine {
        ts: ts.to_owned(),
        stream: stream.to_owned(),
        line: text.to_owned(),
        ..LogLine::default()
    };
    let payload = LogsChunkPayload {
        stream_id: "stream-001".to_owned(),
        lines: Some(vec![
            line("2026-01-01T00:00:00Z", "stdout", "hello"),
            line("2026-01-01T00:00:01Z", "stderr", "error"),
        ]),
    };
    let got = round_trip(&payload);
    assert_eq!(got.stream_id, payload.stream_id);
    let lines = got.lines.unwrap();
    assert_eq!(lines.len(), 2);
    assert_eq!(lines[0].stream, "stdout");
}

/// Go: `TestLogsEndPayload_RoundTrip`
#[test]
fn logs_end_payload_round_trip() {
    let payload = LogsEndPayload {
        stream_id: "stream-001".to_owned(),
        reason: "eof".to_owned(),
        ..LogsEndPayload::default()
    };
    let got = round_trip(&payload);
    assert_eq!(got.stream_id, payload.stream_id);
    assert_eq!(got.reason, "eof");
}

/// Go: `TestLogsEndPayload_RoundTrip_WithCodeAndMessage`
#[test]
fn logs_end_payload_round_trip_with_code_and_message() {
    let payload = LogsEndPayload {
        stream_id: "stream-002".to_owned(),
        reason: "unsupported".to_owned(),
        code: ErrorCode::LogDriverUnsupported,
        message: r#"logging driver "none" does not support reading logs back"#.to_owned(),
    };
    assert_eq!(round_trip(&payload), payload);
}

/// Go: `TestTerminalStartParams_RoundTrip`
#[test]
fn terminal_start_params_round_trip() {
    let params = TerminalStartParams {
        candidates: vec!["/bin/bash".to_owned(), "/bin/sh".to_owned()],
        cols: 80,
        rows: 24,
        ..TerminalStartParams::default()
    };
    let got = round_trip(&params);
    assert_eq!(got.candidates, params.candidates);
    assert_eq!((got.cols, got.rows), (80, 24));
    assert!(got.cmd.is_empty());
}

/// Go: `TestTerminalOutputPayload_RoundTrip_Base64Bytes`
#[test]
fn terminal_output_payload_round_trip_base64_bytes() {
    let payload = TerminalOutputPayload {
        session_id: "sess-1".to_owned(),
        data: Some(vec![0x00, 0xff, b'h', b'i']),
    };
    let data = object(&payload)["data"].clone();
    let Value::String(text) = data else {
        panic!("data is not a JSON string: {data}");
    };
    assert!(!text.is_empty(), "data must not be empty");
    assert_eq!(round_trip(&payload), payload);
}

/// Go: `TestTerminalInputPayload_RoundTrip`
#[test]
fn terminal_input_payload_round_trip() {
    let payload = TerminalInputPayload {
        session_id: "sess-1".to_owned(),
        data: Some(b"ls -la\n".to_vec()),
    };
    assert_eq!(round_trip(&payload).data, payload.data);
}

/// Go: `TestTerminalResizePayload_RoundTrip`
#[test]
fn terminal_resize_payload_round_trip() {
    let payload = TerminalResizePayload {
        session_id: "sess-1".to_owned(),
        cols: 120,
        rows: 40,
    };
    let got = round_trip(&payload);
    assert_eq!((got.cols, got.rows), (120, 40));
}

/// Go: `TestTerminalStartedPayload_RoundTrip`
#[test]
fn terminal_started_payload_round_trip() {
    let payload = TerminalStartedPayload {
        session_id: "sess-1".to_owned(),
        shell: "/bin/bash".to_owned(),
        ..TerminalStartedPayload::default()
    };
    assert_eq!(round_trip(&payload).shell, payload.shell);
}

/// Go: `TestTerminalEndPayload_RoundTrip_WithExitCode`
#[test]
fn terminal_end_payload_round_trip_with_exit_code() {
    let payload = TerminalEndPayload {
        session_id: "sess-1".to_owned(),
        reason: "eof".to_owned(),
        exit_code: Some(127),
        ..TerminalEndPayload::default()
    };
    assert_eq!(round_trip(&payload).exit_code, Some(127));
}

/// Go: `TestTerminalEndPayload_RoundTrip_ShellNotFound`
#[test]
fn terminal_end_payload_round_trip_shell_not_found() {
    let payload = TerminalEndPayload {
        session_id: "sess-1".to_owned(),
        reason: "shell_not_found".to_owned(),
        code: ErrorCode::ShellNotFound,
        message: "tried /bin/bash, /bin/sh: no shell found".to_owned(),
        ..TerminalEndPayload::default()
    };
    let got = round_trip(&payload);
    assert_eq!(got.code, ErrorCode::ShellNotFound);
    assert_eq!(got.exit_code, None);
}

/// Go: `TestErrorPayload_RoundTrip`
#[test]
fn error_payload_round_trip() {
    let payload = ErrorPayload {
        code: ErrorCode::DockerUnavailable,
        message: "Docker daemon unreachable".to_owned(),
    };
    assert_eq!(round_trip(&payload).code, payload.code);
}

/// Go: `TestContainerRecord_RoundTrip_NilVersusEmptyRefs`
#[test]
fn container_record_round_trip_nil_versus_empty_refs() {
    let empty = round_trip(&ContainerRecord {
        container_id: "c1".to_owned(),
        networks: Some(Vec::new()),
        mounts: Some(Vec::new()),
        ..ContainerRecord::default()
    });
    assert_eq!(
        empty.networks,
        Some(Vec::new()),
        "an empty list survives as empty"
    );
    assert_eq!(
        empty.mounts,
        Some(Vec::new()),
        "an empty list survives as empty"
    );
    let absent = round_trip(&ContainerRecord {
        container_id: "c2".to_owned(),
        ..ContainerRecord::default()
    });
    assert_eq!(absent.networks, None, "an unreported list stays nil");
    assert_eq!(absent.mounts, None, "an unreported list stays nil");
}

/// Go: `TestContainerRecord_RoundTrip_AttachmentsAndPlatform`
#[test]
fn container_record_round_trip_attachments_and_platform() {
    let got = round_trip(&ContainerRecord {
        container_id: "c1".to_owned(),
        networks: Some(vec![
            ObjectRef {
                id: "net-1".to_owned(),
                name: "frontend".to_owned(),
                ..ObjectRef::default()
            },
            ObjectRef {
                target: "undecidable-target".to_owned(),
                ..ObjectRef::default()
            },
        ]),
        mounts: Some(vec![MountRef {
            mount_type: "volume".to_owned(),
            name: "data".to_owned(),
            destination: "/d".to_owned(),
            driver: "local".to_owned(),
        }]),
        platform_os: "linux".to_owned(),
        platform_arch: "arm64".to_owned(),
        ..ContainerRecord::default()
    });
    let networks = got.networks.unwrap();
    assert_eq!(networks.len(), 2);
    assert_eq!(networks[0].id, "net-1");
    // An undecidable target survives as a target, never promoted to an ID or a name.
    assert_eq!(
        networks[1],
        ObjectRef {
            target: "undecidable-target".to_owned(),
            ..ObjectRef::default()
        }
    );
    let mounts = got.mounts.unwrap();
    assert_eq!(
        (mounts[0].name.as_str(), mounts[0].driver.as_str()),
        ("data", "local")
    );
    assert_eq!(
        (got.platform_os.as_str(), got.platform_arch.as_str()),
        ("linux", "arm64")
    );
}

/// Go: `TestMountRef_CarriesNoHostSource`
#[test]
fn mount_ref_carries_no_host_source() {
    let data = go_json::to_string(&MountRef {
        mount_type: "bind".to_owned(),
        destination: "/run/secrets".to_owned(),
        ..MountRef::default()
    })
    .unwrap();
    assert!(!data.to_lowercase().contains("source"), "{data}");
}

/// Go: `TestServiceRecord_RoundTrip_SanitizedRefs`
#[test]
fn service_record_round_trip_sanitized_refs() {
    let reference = |id: &str, name: &str| ObjectRef {
        id: id.to_owned(),
        name: name.to_owned(),
        ..ObjectRef::default()
    };
    let got = round_trip(&ServiceRecord {
        service_id: "s1".to_owned(),
        network_refs: Some(vec![reference("net-1", "")]),
        config_refs: Some(vec![reference("cfg-1", "nginx-conf")]),
        secret_refs: Some(vec![reference("sec-1", "db-password")]),
        ..ServiceRecord::default()
    });
    assert_eq!(got.network_refs.unwrap()[0].id, "net-1");
    assert_eq!(got.config_refs.unwrap()[0].name, "nginx-conf");
    assert_eq!(got.secret_refs.unwrap()[0].name, "db-password");
    let absent = round_trip(&ServiceRecord {
        service_id: "s2".to_owned(),
        ..ServiceRecord::default()
    });
    assert!(
        absent.config_refs.is_none()
            && absent.secret_refs.is_none()
            && absent.network_refs.is_none(),
        "unreported reference lists stay nil"
    );
}

/// Finding 98 (decision 7 of the M4 plan), the controller's side: with `arbitrary_precision` on
/// for the whole graph, an envelope carrying an engine integer past 2^53 and a fraction with no
/// exact binary form decodes and re-encodes to the same bytes, and its payload decodes to the
/// exact values, typed or untyped, and encodes back with Go's digits.
#[test]
fn engine_numbers_survive_decode_and_re_encode() {
    #[derive(Default, serde::Deserialize, Serialize)]
    #[serde(rename_all = "camelCase")]
    struct Sample {
        cpu_percent: f64,
        memory_bytes: u64,
        memory_limit_bytes: i64,
    }
    let text = r#"{"type":"action.result","id":"r-1","ts":"2026-11-18T10:00:00.5Z","payload":{"cpuPercent":0.1,"memoryBytes":18446744073709551615,"memoryLimitBytes":9007199254740993}}"#;
    let envelope: Envelope = serde_json::from_str(text).expect("an envelope");
    assert_eq!(go_json::to_string(&envelope).expect("an encoding"), text);

    let sample: Sample = envelope.payload().expect("a typed payload");
    assert_eq!(sample.memory_bytes, u64::MAX);
    assert_eq!(sample.memory_limit_bytes, 9_007_199_254_740_993);
    assert_eq!(sample.cpu_percent.to_bits(), 0.1_f64.to_bits());
    assert_eq!(
        go_json::to_string(&sample).expect("an encoding"),
        r#"{"cpuPercent":0.1,"memoryBytes":18446744073709551615,"memoryLimitBytes":9007199254740993}"#
    );

    let untyped: Value = envelope.payload().expect("an untyped payload");
    assert_eq!(
        go_json::to_string(&untyped).expect("an encoding"),
        r#"{"cpuPercent":0.1,"memoryBytes":18446744073709551615,"memoryLimitBytes":9007199254740993}"#
    );
}

/// A job's completed count travels only when there is one: the record of a service that is not a
/// job, or of an agent that predates the field, stays as it was (QA-160).
#[test]
fn service_record_carries_a_job_s_completed_count_only_when_set() {
    let job = ServiceRecord {
        mode: "replicated-job".to_owned(),
        completed_tasks: 2,
        ..ServiceRecord::default()
    };
    assert_eq!(object(&job).get("completedTasks"), Some(&Value::from(2)));
    assert_eq!(round_trip(&job).completed_tasks, 2);
    let service = ServiceRecord::default();
    assert!(!object(&service).contains_key("completedTasks"));
    let absent: ServiceRecord =
        serde_json::from_str(r#"{"serviceId":"svc-1"}"#).expect("a record without the count");
    assert_eq!(absent.completed_tasks, 0);
}
