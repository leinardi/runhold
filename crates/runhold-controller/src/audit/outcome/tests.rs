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

use serde_json::Value;

use super::*;

fn sixty_four(character: char) -> String {
    character.to_string().repeat(64)
}

/// Go: `TestParseOutcome_Accepts`
#[test]
fn parse_outcome_accepts() {
    let digest = format!(
        r#"{{"kind":"digest","digest":{{"change":"refreshed","from":"sha256:{}","to":"sha256:{}","instances":{{"total":3,"refreshed":3,"settled":3}}}}}}"#,
        sixty_four('a'),
        sixty_four('b')
    );
    let cases = [
        (
            "lifecycle",
            r#"{"kind":"lifecycle","lifecycle":{"op":"remove","objectKind":"container","priorState":"exited"}}"#,
            "lifecycle",
        ),
        ("digest", digest.as_str(), "digest"),
        (
            "prune",
            r#"{"kind":"prune","prune":{"reclaimedBytes":1974108262,"removed":12,"containers":12}}"#,
            "prune",
        ),
        (
            "run",
            r#"{"kind":"run","run":{"scanned":4,"updated":1,"skipped":3,"failed":0}}"#,
            "run",
        ),
        (
            "reason",
            r#"{"kind":"reason","reason":{"phase":"policy","reason":"auth-failed","registryHost":"registry.local:5000"}}"#,
            "reason",
        ),
        (
            "terminal",
            r#"{"kind":"terminal","terminal":{"event":"end","node":"pollux","durationMs":240000,"exitCode":0}}"#,
            "terminal",
        ),
        (
            "terminal end with its process outcome",
            r#"{"kind":"terminal","terminal":{"event":"end","exitCode":0,"processOutcome":"exited"}}"#,
            "terminal",
        ),
        (
            "terminal with a negative exit code",
            r#"{"kind":"terminal","terminal":{"event":"end","node":"pollux","exitCode":-1}}"#,
            "terminal",
        ),
        (
            "reason naming a bracketed IPv6 registry",
            r#"{"kind":"reason","reason":{"phase":"policy","reason":"auth-failed","registryHost":"[::1]:5000"}}"#,
            "reason",
        ),
        (
            "error",
            r#"{"kind":"error","error":{"code":"timeout"}}"#,
            "error",
        ),
        (
            "error refusing a service update",
            r#"{"kind":"error","error":{"code":"service_update_unsupported"}}"#,
            "error",
        ),
    ];
    for (name, raw, kind) in cases {
        let outcome = parse_outcome(raw.as_bytes())
            .unwrap_or_else(|| panic!("{name}: rejected a valid outcome: {raw}"));
        assert_eq!(outcome.kind(), kind, "{name}");
    }
}

/// Go: `TestParseOutcome_Rejects`. Every input but the truncated one is well-formed JSON, and
/// part of what is stored originated in an agent's answer, so validation is semantic.
#[test]
fn parse_outcome_rejects() {
    let uppercase = format!(
        r#"{{"kind":"digest","digest":{{"change":"refreshed","to":"sha256:{}"}}}}"#,
        sixty_four('A')
    );
    let cases = [
        ("empty", ""),
        ("bare string", r#""secret""#),
        ("null", "null"),
        ("no kind", r#"{"error":{"code":"timeout"}}"#),
        (
            "unknown kind",
            r#"{"kind":"explosion","error":{"code":"timeout"}}"#,
        ),
        ("no arm", r#"{"kind":"error"}"#),
        (
            "mismatched arm",
            r#"{"kind":"error","prune":{"reclaimedBytes":0,"removed":0}}"#,
        ),
        (
            "two arms",
            r#"{"kind":"error","error":{"code":"timeout"},"run":{"scanned":1}}"#,
        ),
        (
            "agent-supplied error code of arbitrary prose",
            r#"{"kind":"error","error":{"code":"connect tcp://user:secret@host:2376 failed"}}"#,
        ),
        ("negative count", r#"{"kind":"run","run":{"scanned":-1}}"#),
        (
            "negative reclaimed bytes",
            r#"{"kind":"prune","prune":{"reclaimedBytes":-4,"removed":0}}"#,
        ),
        (
            "negative instance count",
            r#"{"kind":"digest","digest":{"change":"mixed","instances":{"total":-1}}}"#,
        ),
        (
            "malformed digest",
            r#"{"kind":"digest","digest":{"change":"refreshed","from":"sha256:beef"}}"#,
        ),
        ("uppercase digest", uppercase.as_str()),
        (
            "unknown lifecycle op",
            r#"{"kind":"lifecycle","lifecycle":{"op":"detonate","objectKind":"container"}}"#,
        ),
        (
            "unknown object kind",
            r#"{"kind":"lifecycle","lifecycle":{"op":"remove","objectKind":"reactor"}}"#,
        ),
        (
            "unknown prior state",
            r#"{"kind":"lifecycle","lifecycle":{"op":"remove","objectKind":"container","priorState":"melted"}}"#,
        ),
        (
            "unknown reason slug",
            r#"{"kind":"reason","reason":{"phase":"policy","reason":"because"}}"#,
        ),
        (
            "unknown phase",
            r#"{"kind":"reason","reason":{"phase":"vibes","reason":"auth-failed"}}"#,
        ),
        (
            "registry host carrying credentials",
            r#"{"kind":"reason","reason":{"phase":"policy","reason":"auth-failed","registryHost":"user:pass@registry.local"}}"#,
        ),
        (
            "unknown terminal event",
            r#"{"kind":"terminal","terminal":{"event":"screenshot"}}"#,
        ),
        (
            "unknown process outcome",
            r#"{"kind":"terminal","terminal":{"event":"end","processOutcome":"probably fine"}}"#,
        ),
        (
            "unknown end reason",
            r#"{"kind":"terminal","terminal":{"event":"end","endReason":"boredom"}}"#,
        ),
        (
            "node holding free text",
            r#"{"kind":"terminal","terminal":{"event":"start","node":"pollux (the fast one)"}}"#,
        ),
        (
            "unknown field",
            r#"{"kind":"error","error":{"code":"timeout","detail":"registry said no"}}"#,
        ),
        ("truncated", r#"{"kind":"error","error":{"code":"timeo"#),
        (
            "trailing content",
            r#"{"kind":"error","error":{"code":"timeout"}}{"kind":"run"}"#,
        ),
    ];
    for (name, raw) in cases {
        assert_eq!(
            parse_outcome(raw.as_bytes()),
            None,
            "{name}: accepted {raw}"
        );
    }
}

/// Go: `TestOutcomeArmMatchesKind`. The arm is structural in Rust; what is left to check is the
/// stored form: a `kind` naming another arm than the one present is refused.
#[test]
fn outcome_arm_matches_kind() {
    let arms = [
        Outcome::lifecycle(LifecycleOp::Remove, TargetType::Container, None, None),
        Outcome::Digest(DigestOutcome {
            change: DigestChange::Unchanged,
            from: String::new(),
            to: String::new(),
            instances: None,
        }),
        Outcome::Prune(PruneOutcome::default()),
        Outcome::Run(RunOutcome::default()),
        Outcome::Reason(ReasonOutcome {
            phase: ReasonPhase::Policy,
            reason: ReasonSlug::DryRun,
            registry_host: String::new(),
        }),
        Outcome::Terminal(TerminalOutcome {
            event: TerminalEvent::Start,
            node: String::new(),
            custom: false,
            takeover: false,
            duration_ms: 0,
            exit_code: None,
            end_reason: None,
            process_outcome: None,
        }),
        Outcome::error(ErrorCode::Timeout),
    ];
    for arm in &arms {
        for other in &arms {
            let mut stored: Value = serde_json::to_value(arm).unwrap();
            stored["kind"] = Value::from(other.kind());
            let data = serde_json::to_vec(&stored).unwrap();
            assert_eq!(
                parse_outcome(&data).is_some(),
                arm.kind() == other.kind(),
                "kind {} with the {} arm",
                other.kind(),
                arm.kind()
            );
        }
    }
}

/// Go: `TestMarshalOutcome`
#[test]
fn marshal_outcome_stores_only_a_valid_outcome() {
    // No outcome stores NULL.
    assert_eq!(marshal_outcome(None), None);

    // A valid outcome round-trips.
    let removed = Outcome::lifecycle(
        LifecycleOp::Remove,
        TargetType::Container,
        Some(PriorState::Exited),
        None,
    );
    let stored = marshal_outcome(Some(&removed)).expect("a valid outcome stored NULL");
    assert_eq!(parse_outcome(stored.as_bytes()), Some(removed));

    // A refused service update is the agent's code, carried through: stored and read back.
    let refused = Outcome::error(
        ErrorCode::from_wire(&wire::ErrorCode::ServiceUpdateUnsupported)
            .expect("the audit log names the code"),
    );
    let stored = marshal_outcome(Some(&refused)).expect("a refused update stored NULL");
    assert_eq!(parse_outcome(stored.as_bytes()), Some(refused));

    // An outcome that does not validate stores NULL. Go's example, an error code of prose, cannot
    // be built here (the code is a closed vocabulary, and an agent's prose maps to no code); its
    // counterpart is a shape Rust leaves open.
    assert_eq!(
        ErrorCode::from_wire(&wire::ErrorCode::from_text(
            "connect tcp://user:secret@host:2376 failed"
        )),
        None
    );
    let invalid = Outcome::Reason(ReasonOutcome {
        phase: ReasonPhase::Policy,
        reason: ReasonSlug::AuthFailed,
        registry_host: "connect tcp://user:secret@host:2376 failed".to_owned(),
    });
    assert_eq!(marshal_outcome(Some(&invalid)), None);
}

/// Go: `TestPriorStateOf`
#[test]
fn prior_state_of_maps_onto_the_vocabulary() {
    for (status, want) in [
        ("running", PriorState::Running),
        ("exited", PriorState::Exited),
        ("created", PriorState::Created),
        ("paused", PriorState::Paused),
        ("restarting", PriorState::Restarting),
        ("removing", PriorState::Removing),
        ("dead", PriorState::Dead),
        ("stopped", PriorState::Stopped),
        ("", PriorState::Unknown),
        ("hibernating", PriorState::Unknown),
        ("Running", PriorState::Unknown),
    ] {
        assert_eq!(prior_state_of(status), want, "{status:?}");
    }
}

/// Go: `TestLifecycle_Validates`
#[test]
fn lifecycle_validates() {
    for (name, outcome) in [
        (
            "container remove with prior state",
            Outcome::lifecycle(
                LifecycleOp::Remove,
                TargetType::Container,
                Some(PriorState::Exited),
                None,
            ),
        ),
        (
            "service rolling restart",
            Outcome::lifecycle(
                LifecycleOp::Restart,
                TargetType::Service,
                None,
                Some(LifecycleMode::Rolling),
            ),
        ),
        (
            "network remove without state or mode",
            Outcome::lifecycle(LifecycleOp::Remove, TargetType::Network, None, None),
        ),
    ] {
        assert!(outcome.is_valid(), "{name}");
        let stored = marshal_outcome(Some(&outcome)).expect("a valid outcome is stored");
        assert_eq!(parse_outcome(stored.as_bytes()), Some(outcome), "{name}");
    }
}

/// Go: `TestEndReasonOf`
#[test]
fn end_reason_of_filters_the_cause() {
    for (reason, want) in [
        ("ended_by_operator", Some(EndReason::EndedByOperator)),
        ("agent_disconnected", Some(EndReason::AgentDisconnected)),
        ("stopped", Some(EndReason::AgentStopped)),
        ("idle_timeout", Some(EndReason::IdleTimeout)),
        ("", None),
        ("because I said so", None),
        ("Ended_By_Operator", None),
    ] {
        assert_eq!(end_reason_of(reason), want, "{reason:?}");
    }
}

/// Go: `TestHostOrEmpty`
#[test]
fn host_or_empty_keeps_only_a_host() {
    for (name, want) in [
        ("pollux", "pollux"),
        ("pollux.lan", "pollux.lan"),
        ("registry.local:50", "registry.local:50"),
        ("[::1]:5000", "[::1]:5000"),
        ("", ""),
        ("pollux (lab)", ""),
        ("https://pollux", ""),
        ("user:pw@pollux", ""),
    ] {
        assert_eq!(host_or_empty(name), want, "{name:?}");
    }
}

/// Go's `hostPattern` at its edges, read from the regular expression: a label neither starts nor
/// ends with a hyphen, a port has one to five digits, a bracketed literal is hex, colons and dots.
#[test]
fn the_host_shape_is_gos_pattern() {
    for (name, valid) in [
        ("a", true),
        ("a-b.c", true),
        ("-a", false),
        ("a-", false),
        ("a..b", false),
        ("a.", false),
        ("a:", false),
        ("a:123456", false),
        ("a:12345", true),
        (":80", false),
        ("[]", false),
        ("[::1]", true),
        ("[::g]", false),
        ("[::1]x", false),
        ("a:1:2", false),
    ] {
        assert_eq!(valid_host(name), valid, "{name:?}");
    }
}

/// Go: `TestDigestRefresh_StoresTheBareDigest`
#[test]
fn digest_refresh_stores_the_bare_digest() {
    let digest = format!("sha256:{}", "3".repeat(64));
    for (name, input, want) in [
        ("bare", digest.clone(), digest.clone()),
        ("repo digest", format!("nginx@{digest}"), digest.clone()),
        (
            "registry with a port",
            format!("localhost:5000/team/app@{digest}"),
            digest.clone(),
        ),
        (
            "not a digest",
            "nginx@sha256:short".to_owned(),
            String::new(),
        ),
        ("empty", String::new(), String::new()),
    ] {
        let outcome = Outcome::digest_refresh(DigestChange::Refreshed, &input, &input, None);
        let Outcome::Digest(arm) = &outcome else {
            panic!("{name}: not a digest outcome");
        };
        assert_eq!(arm.from, want, "{name}");
        assert_eq!(arm.to, want, "{name}");
        assert!(outcome.is_valid(), "{name}");
    }
}

/// Go: `TestProcessOutcomeOf`
#[test]
fn process_outcome_of_is_unknown_unless_named() {
    for (reported, want) in [
        ("", ProcessOutcome::Unknown),
        ("exited", ProcessOutcome::Exited),
        ("running", ProcessOutcome::Running),
        ("not_started", ProcessOutcome::NotStarted),
        ("zombie", ProcessOutcome::Unknown),
    ] {
        assert_eq!(process_outcome_of(reported), want, "{reported:?}");
    }
}

/// Go's decode leaves the zero value for `null` and reads an empty optional text as unset, so both
/// are accepted where Go accepted them; a key must be written in its exact case (finding 133).
#[test]
fn null_and_empty_read_as_gos_zero_values() {
    for raw in [
        r#"{"kind":"lifecycle","lifecycle":{"op":"stop","objectKind":"container","priorState":""}}"#,
        r#"{"kind":"lifecycle","lifecycle":{"op":"stop","objectKind":"container","mode":null}}"#,
        r#"{"kind":"run","run":{"scanned":null,"updated":1}}"#,
        r#"{"kind":"digest","digest":{"change":"unknown","from":null,"instances":null}}"#,
        r#"{"kind":"error","lifecycle":null,"error":{"code":"internal","reason":""}}"#,
    ] {
        assert!(parse_outcome(raw.as_bytes()).is_some(), "{raw}");
    }
    assert_eq!(
        parse_outcome(br#"{"KIND":"error","error":{"code":"timeout"}}"#),
        None
    );
}

/// The stored form is Go's `json.Marshal` of the struct: the fields in Go's order, an `omitempty`
/// zero left out, the counts Go always writes kept.
#[test]
fn the_stored_form_is_gos() {
    let prune = Outcome::Prune(PruneOutcome {
        removed: 2,
        containers: 2,
        ..PruneOutcome::default()
    });
    assert_eq!(
        marshal_outcome(Some(&prune)).unwrap(),
        r#"{"kind":"prune","prune":{"reclaimedBytes":0,"removed":2,"containers":2}}"#
    );
    let terminal = Outcome::Terminal(TerminalOutcome {
        event: TerminalEvent::End,
        node: "pollux".to_owned(),
        custom: true,
        takeover: false,
        duration_ms: 5,
        exit_code: Some(0),
        end_reason: Some(EndReason::EndedByOperator),
        process_outcome: Some(ProcessOutcome::Exited),
    });
    assert_eq!(
        marshal_outcome(Some(&terminal)).unwrap(),
        r#"{"kind":"terminal","terminal":{"event":"end","node":"pollux","custom":true,"durationMs":5,"exitCode":0,"endReason":"ended_by_operator","processOutcome":"exited"}}"#
    );
}
