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

//! Why a refresh is blocked (`refresh_blocked_test.go`).

use jiff::Timestamp;
use runhold_protocol::labels::Defaults;
use runhold_protocol::wire::PROTOCOL_VERSION_COMPOSE_CAPABILITY;

use super::{blocked_reason, sentence_case};
use crate::compose_plan::cap;
use crate::image::checkmodel::{
    STATE_CURRENT, STATE_MAJOR_AVAILABLE, STATE_MONITOR, STATE_PINNED, STATE_SEMVER_PINNED,
    STATE_UPDATE_AVAILABLE,
};
use crate::projections::workloads::snapshot::{Lookups, Snapshot};
use crate::projections::workloads::{
    IMAGE_MIXED, IMAGE_UNIFORM, TYPE_COMPOSE, TYPE_STANDALONE, TYPE_SWARM, Workload,
};

const AGENT_ID: &str = "agent-1";
const PROJECT: &str = "media";

/// Lookups over nothing (`&lookups{}`).
fn empty(snapshot: &Snapshot) -> Lookups<'_> {
    Lookups::new(
        snapshot,
        Defaults::default(),
        None,
        Timestamp::UNIX_EPOCH,
        None,
    )
}

fn swarm(update_state: &'static str) -> Workload {
    Workload {
        kind: TYPE_SWARM,
        image_state: IMAGE_UNIFORM,
        update_state,
        ..Workload::default()
    }
}

/// Go: `TestRefreshBlockedReason_MajorAvailable`
#[test]
fn major_available_is_current_on_its_reference() {
    let snapshot = Snapshot::default();
    let reason = blocked_reason(&swarm(STATE_MAJOR_AVAILABLE), &empty(&snapshot));
    assert!(
        reason.contains("Already current on its reference"),
        "{reason}"
    );
    assert!(reason.contains("IaC change"), "{reason}");
}

/// Go: `TestRefreshBlockedReason_CurrentIsNotBlocked`
#[test]
fn current_is_not_blocked() {
    let snapshot = Snapshot::default();
    assert_eq!(blocked_reason(&swarm(STATE_CURRENT), &empty(&snapshot)), "");
}

/// Go: `TestRefreshBlockedReason_StandaloneBeforePins`
#[test]
fn standalone_answers_before_pins() {
    let snapshot = Snapshot::default();
    for state in [
        STATE_PINNED,
        STATE_SEMVER_PINNED,
        STATE_MONITOR,
        STATE_MAJOR_AVAILABLE,
        STATE_UPDATE_AVAILABLE,
    ] {
        let workload = Workload {
            kind: TYPE_STANDALONE,
            image_state: IMAGE_UNIFORM,
            update_state: state,
            stale: true,
            ..Workload::default()
        };
        assert_eq!(
            blocked_reason(&workload, &empty(&snapshot)),
            "Unavailable \u{2014} nothing declares a standalone container",
            "{state}"
        );
    }
}

/// One Compose agent on a live session (`composeLookups`).
fn compose_lookups(
    snapshot: &Snapshot,
    protocol: i64,
    capability: Option<cap::Capability>,
) -> Lookups<'_> {
    let mut lookups = empty(snapshot);
    lookups.agent_protocol.insert(AGENT_ID, protocol);
    if let Some(capability) = capability {
        lookups
            .compose_capability
            .insert(AGENT_ID.to_owned(), capability);
    }
    lookups.compose_report_session.insert(AGENT_ID, "session-1");
    lookups
        .compose_session
        .insert(AGENT_ID, "session-1".to_owned());
    lookups
}

fn compose() -> Workload {
    Workload {
        kind: TYPE_COMPOSE,
        image_state: IMAGE_UNIFORM,
        update_state: STATE_UPDATE_AVAILABLE,
        agent_ids: vec![AGENT_ID.to_owned()],
        project: PROJECT.to_owned(),
        registry_host: "ghcr.io".to_owned(),
        ..Workload::default()
    }
}

fn reported(projects: Vec<cap::Project>) -> cap::Capability {
    cap::Capability {
        capability_complete: true,
        credentials_complete: true,
        projects,
        ..cap::Capability::default()
    }
}

/// The reasons that need no lookups.
fn plain_cases() -> Vec<(&'static str, Workload, &'static str)> {
    vec![
        (
            "mixed images",
            Workload {
                kind: TYPE_SWARM,
                image_state: IMAGE_MIXED,
                ..Workload::default()
            },
            "The backing instances run different images",
        ),
        (
            "offline agent",
            Workload {
                stale: true,
                ..swarm("")
            },
            "An agent backing this workload is offline",
        ),
        (
            "digest-pinned",
            swarm(STATE_PINNED),
            "The image is digest-pinned",
        ),
        (
            "semver-pinned",
            swarm(STATE_SEMVER_PINNED),
            "The image is semver-pinned",
        ),
        (
            "monitor-only",
            swarm(STATE_MONITOR),
            "This workload is monitor-only",
        ),
        (
            "newer major",
            swarm(STATE_MAJOR_AVAILABLE),
            "Already current on its reference",
        ),
        (
            "standalone",
            Workload {
                kind: TYPE_STANDALONE,
                image_state: IMAGE_UNIFORM,
                ..Workload::default()
            },
            "Unavailable \u{2014} nothing declares a standalone container",
        ),
        (
            "compose on more than one node",
            Workload {
                kind: TYPE_COMPOSE,
                image_state: IMAGE_UNIFORM,
                agent_ids: vec!["a".to_owned(), "b".to_owned()],
                ..Workload::default()
            },
            "This workload's instances are not all on one node",
        ),
        (
            "compose image with no registry",
            Workload {
                kind: TYPE_COMPOSE,
                image_state: IMAGE_UNIFORM,
                agent_ids: vec![AGENT_ID.to_owned()],
                ..Workload::default()
            },
            "This workload's image reference names no usable registry",
        ),
    ]
}

/// The Compose reasons: what the node reported, or that it did not.
fn compose_cases(snapshot: &Snapshot) -> Vec<(&'static str, Lookups<'_>, &'static str)> {
    let current = PROTOCOL_VERSION_COMPOSE_CAPABILITY;
    let project = |reason: &str, refresh_eligible| cap::Project {
        project_name: PROJECT.to_owned(),
        refresh_eligible,
        reason: reason.to_owned(),
        ..cap::Project::default()
    };
    vec![
        (
            // The capability check's own sentence, lower-case at its source.
            "compose: no registry credential",
            compose_lookups(snapshot, current, Some(reported(vec![project("", true)]))),
            "The agent holds no registry credential for ghcr.io",
        ),
        (
            "compose: no configuration for the project",
            compose_lookups(snapshot, current, Some(reported(Vec::new()))),
            "The agent has no Compose configuration for this project",
        ),
        (
            // The agent's own words about its project, lower-case as it sent them.
            "compose: agent-supplied reason",
            compose_lookups(
                snapshot,
                current,
                Some(reported(vec![project(
                    "the pinned plugin is not usable",
                    false,
                )])),
            ),
            "The pinned plugin is not usable",
        ),
        (
            "compose: agent predates refresh",
            compose_lookups(snapshot, 0, None),
            "This node's agent predates Compose refresh",
        ),
        (
            "compose: not reported",
            compose_lookups(snapshot, current, None),
            "This node's agent has not reported its Compose capability yet",
        ),
    ]
}

fn assert_sentence(name: &str, got: &str, want: &str) {
    assert!(
        got.starts_with(want),
        "{name}: {got:?}, want it to start {want:?}"
    );
    assert!(
        got.chars().next().is_some_and(char::is_uppercase),
        "{name}: {got:?} starts lower-case"
    );
}

/// Go: `TestRefreshBlockedReason_SentenceCase`
#[test]
fn reasons_read_as_sentences() {
    let snapshot = Snapshot::default();
    for (name, workload, want) in plain_cases() {
        assert_sentence(name, &blocked_reason(&workload, &empty(&snapshot)), want);
    }
    for (name, lookups, want) in compose_cases(&snapshot) {
        assert_sentence(name, &blocked_reason(&compose(), &lookups), want);
    }
}

/// Go: `TestSentenceCase`
#[test]
fn sentence_case_upper_cases_the_first_letter_only() {
    for (input, want) in [
        ("", ""),
        (
            "the agent holds no credential for ghcr.io",
            "The agent holds no credential for ghcr.io",
        ),
        ("Already a sentence", "Already a sentence"),
        ("\u{e9}lan vital", "\u{c9}lan vital"),
    ] {
        assert_eq!(sentence_case(input), want, "{input:?}");
    }
}

/// Go's `sentenceCase` on the same inputs (the portgen program in the commit body): the
/// simple upper-case mapping, so `ß` stays and a title-case digraph takes its upper form.
#[test]
fn sentence_case_upper_cases_the_first_letter_as_go_does() {
    let cases = [
        ("", ""),
        ("a", "A"),
        ("agent offline", "Agent offline"),
        ("\u{e9}lan", "\u{c9}lan"),
        ("\u{1c6}emal", "\u{1c4}emal"),
        ("\u{df}tra\u{df}e", "\u{df}tra\u{df}e"),
        ("\u{fb01}le", "\u{fb01}le"),
        ("\u{1fb3}", "\u{1fbc}"),
        ("\u{1c5}", "\u{1c4}"),
        ("1st", "1st"),
        ("Already", "Already"),
    ];
    for (reason, want) in cases {
        assert_eq!(sentence_case(reason), want, "{reason:?}");
    }
}
