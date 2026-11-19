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

//! Starting a session (`start_test.go`).

use std::sync::Arc;
use std::time::Duration;

use tokio::time::timeout;

use super::{
    CONTAINER, Harness, alice, await_entered, detail_str, details_of, enabled_config, far,
    start_params,
};
use crate::audit::{Outcome, TerminalEvent, marshal_outcome};
use crate::config::Terminal;
use crate::hub::testing::wait_for;
use crate::terminal::TerminalError;

/// The `terminal.start` record is written before anything reaches the agent, so an accepted
/// session is never invisible.
/// Go: `TestStart_AuditsAcceptanceBeforeDispatch`
#[tokio::test]
async fn start_audits_acceptance_before_dispatch() {
    let harness = Arc::new(Harness::new(enabled_config()).await);
    let (entered, release) = harness.auditor.hold_on("terminal.start");
    let starting = {
        let harness = Arc::clone(&harness);
        tokio::spawn(async move {
            let _ = harness
                .manager
                .start(&alice(), start_params(CONTAINER, ""))
                .await;
        })
    };
    await_entered(&entered, "the terminal.start audit write").await;
    assert!(
        harness.hub.sent().is_empty(),
        "terminal.start reached the agent before its audit record was written"
    );
    release.cancel();
    starting.await.expect("the start");
    assert_eq!(harness.auditor.count_of("terminal.start"), 1);
    assert_eq!(harness.hub.sent().len(), 1, "dispatched envelopes");
}

/// No record, no session, and the reservation given back.
/// Go: `TestStart_AuditFailureDispatchesNothing`
#[tokio::test]
async fn start_audit_failure_dispatches_nothing() {
    let harness = Harness::new(enabled_config()).await;
    harness.auditor.fail_next("terminal.start", 1);
    let result = harness
        .manager
        .start(&alice(), start_params(CONTAINER, ""))
        .await;
    assert!(
        matches!(result, Err(TerminalError::Audit { .. })),
        "Start: {result:?}"
    );
    assert!(harness.hub.sent().is_empty(), "a start was dispatched");
    assert!(
        harness.manager.sessions(far()).await.is_empty(),
        "a session survived a failed start audit"
    );
    let _ = harness.start(&alice()).await;
}

/// A dispatch the hub refuses closes the recorded acceptance with an end record.
/// Go: `TestStart_SendFailureRecordsStartAndEnd`
#[tokio::test]
async fn start_send_failure_records_start_and_end() {
    let harness = Harness::new(enabled_config()).await;
    harness.hub.fail_sends();
    let result = harness
        .manager
        .start(&alice(), start_params(CONTAINER, ""))
        .await;
    assert!(
        matches!(result, Err(TerminalError::Send { .. })),
        "Start: {result:?}"
    );
    harness.manager.close(far()).await.expect("Close");
    assert_eq!(
        (
            harness.auditor.count_of("terminal.start"),
            harness.auditor.count_of("terminal.end")
        ),
        (1, 1),
        "audit actions {:?}",
        harness.auditor.actions()
    );
    let end = harness.auditor.last_of("terminal.end").expect("an end");
    assert_eq!(detail_str(&end, "reason"), "start_failed");
}

/// A validation failure before the dispatch is 404-shaped and not audited.
/// Go: `TestStart_UnknownContainerIsNotAudited`
#[tokio::test]
async fn start_unknown_container_is_not_audited() {
    let harness = Harness::new(enabled_config()).await;
    let result = harness
        .manager
        .start(&alice(), start_params("no-such-container", ""))
        .await;
    assert!(
        matches!(result, Err(TerminalError::ContainerNotFound)),
        "Start: {result:?}"
    );
    assert!(harness.auditor.actions().is_empty());
}

/// Go: `TestStart_DisabledIsRefused`
#[tokio::test]
async fn start_disabled_is_refused() {
    let harness = Harness::new(Terminal {
        enabled: false,
        ..enabled_config()
    })
    .await;
    let result = harness
        .manager
        .start(&alice(), start_params(CONTAINER, ""))
        .await;
    assert!(
        matches!(result, Err(TerminalError::Disabled)),
        "Start: {result:?}"
    );
}

/// A close between the record and the dispatch refuses the start, dispatches nothing, closes
/// the acceptance with an end, and does not return before the start settled.
/// Go: `TestStart_CloseBetweenAuditAndDispatch`
#[tokio::test]
async fn start_close_between_audit_and_dispatch() {
    let harness = Arc::new(Harness::new(enabled_config()).await);
    let (entered, release) = harness.auditor.hold_on("terminal.start");
    let starting = {
        let harness = Arc::clone(&harness);
        tokio::spawn(async move {
            harness
                .manager
                .start(&alice(), start_params(CONTAINER, ""))
                .await
                .map(drop)
        })
    };
    await_entered(&entered, "the terminal.start audit write").await;
    let closing = {
        let harness = Arc::clone(&harness);
        tokio::spawn(async move { harness.manager.close(far()).await })
    };
    wait_for(Duration::from_secs(5), "the close to begin", || {
        harness.manager.inner.is_closing()
    })
    .await;
    release.cancel();
    let started = timeout(Duration::from_secs(10), starting)
        .await
        .expect("Start never returned")
        .expect("the start task");
    assert!(
        matches!(started, Err(TerminalError::Closing)),
        "Start: {started:?}"
    );
    timeout(Duration::from_secs(15), closing)
        .await
        .expect("Close did not return")
        .expect("the close task")
        .expect("Close");
    assert!(harness.hub.sent().is_empty(), "a start was dispatched");
    assert_eq!(harness.auditor.count_of("terminal.end"), 1);
    let end = harness.auditor.last_of("terminal.end").expect("an end");
    assert_eq!(detail_str(&end, "reason"), "controller_shutdown");
}

/// The record says a session was accepted and whether a custom command was asked for; the
/// command stays in the details, which never reach the API.
/// Go: `TestStart_OutcomeCarriesNeitherCommandNorShell`
#[tokio::test]
async fn start_outcome_carries_neither_command_nor_shell() {
    const SECRET_CMD: &str = "mysql -phunter2";
    let harness = Harness::new(enabled_config()).await;
    harness
        .manager
        .start(&alice(), start_params(CONTAINER, SECRET_CMD))
        .await
        .expect("Start");
    let event = harness
        .auditor
        .last_of("terminal.start")
        .expect("a terminal.start");
    let Some(Outcome::Terminal(terminal)) = &event.outcome else {
        panic!("outcome {:?}, want a terminal arm", event.outcome);
    };
    assert_eq!(terminal.event, TerminalEvent::Start);
    assert!(terminal.custom, "custom: a command was asked for");
    assert_eq!(terminal.node, "term-test-host");
    let outcome = event.outcome.as_ref().expect("an outcome");
    assert!(outcome.is_valid(), "the outcome must validate");
    let encoded = marshal_outcome(Some(outcome)).expect("an encoded outcome");
    for forbidden in [SECRET_CMD, "hunter2", "/bin/bash", "/bin/sh"] {
        assert!(
            !encoded.contains(forbidden),
            "outcome {encoded} carries {forbidden}"
        );
    }
    assert!(
        event.prev_state.contains(SECRET_CMD),
        "prev_state {}",
        event.prev_state
    );
}

/// A custom start records its command and no shells; a default one the joined shells and no
/// command.
/// Go: `TestStart_DetailsNameCmdOrShells`
#[tokio::test]
async fn start_details_name_cmd_or_shells() {
    for (cmd, want_cmd, want_shell) in [
        ("/bin/ash -l", Some("/bin/ash -l"), None),
        ("", None, Some("/bin/bash,/bin/sh")),
    ] {
        let harness = Harness::new(enabled_config()).await;
        harness
            .manager
            .start(&alice(), start_params(CONTAINER, cmd))
            .await
            .expect("Start");
        let event = harness
            .auditor
            .last_of("terminal.start")
            .expect("a terminal.start");
        let details = details_of(&event);
        assert_eq!(
            details.get("cmd").and_then(serde_json::Value::as_str),
            want_cmd,
            "{cmd:?}"
        );
        assert_eq!(
            details.get("shell").and_then(serde_json::Value::as_str),
            want_shell,
            "{cmd:?}"
        );
    }
}
