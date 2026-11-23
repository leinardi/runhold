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

//! The container stats (`stats_flow_test.go`), on a served hub whose agent answers the reading,
//! and every body of a Go run of the same agent answers.

use serde::Deserialize;
use serde_json::Value;

use super::{clock, dispatcher, seed_container};
use crate::api::containers::Handler;
use crate::api::testing::{Read, answer_once, read};
use crate::db::repo::containers::UpsertContainer;
use crate::hub::testing::{self, Fixture};

/// The container of [`stats`] (`setupContainerDB`'s).
const CONTAINER_ID: &str = "c-stats";

/// A served hub whose agent owns [`CONTAINER_ID`], named `stats-c`, answering the next action
/// with `inline`; the stats answer, and the parameters the agent was asked with.
async fn stats(inline: &str) -> (Read, Value) {
    let fixture: Fixture = testing::setup(testing::Options::default()).await;
    seed_container(
        &fixture.db,
        UpsertContainer {
            container_id: CONTAINER_ID.to_owned(),
            agent_id: Some(fixture.agent_id.to_owned()),
            name: "stats-c".to_owned(),
            image_ref: "nginx:latest".to_owned(),
            status: "running".to_owned(),
            ..UpsertContainer::default()
        },
    )
    .await;
    let client = fixture.dial(fixture.agent_id).await;
    let asked = answer_once(client, inline.as_bytes().to_vec());
    let handler = Handler::new(
        fixture.db.clone(),
        dispatcher(&fixture.db, fixture.hub.clone()),
        None,
        clock(),
    );
    let answer = read(handler.stats(CONTAINER_ID).await).await;
    let asked = asked.await.expect("the agent answered");
    assert_eq!(
        (asked.action.as_str(), asked.target_id.as_str()),
        ("stats.containers", CONTAINER_ID)
    );
    (answer, asked.params)
}

/// An unconfirmed reading keeps its figures and names why they may cover the whole engine; only
/// the agent's confirmation clears the warning, so a reading from an agent that predates the
/// check is unchecked; a failed sample has no figures to qualify.
/// Go: `TestContainerStats_AccountingWarning`
#[tokio::test]
async fn container_stats_accounting_warning() {
    let cases = [
        (
            "confirmed",
            r#"{"memoryBytes":100,"accounting":"confirmed"}"#,
            true,
            None,
        ),
        (
            "cgroup driver none",
            r#"{"memoryBytes":100,"accounting":"cgroup_driver_none"}"#,
            true,
            Some("cgroup_driver_none"),
        ),
        (
            "engine info failed",
            r#"{"memoryBytes":100,"accounting":"engine_info_failed"}"#,
            true,
            Some("engine_info_failed"),
        ),
        (
            "agent predates the check",
            r#"{"memoryBytes":100}"#,
            true,
            Some("agent_unchecked"),
        ),
        (
            "unrecognized value",
            r#"{"memoryBytes":100,"accounting":"something_new"}"#,
            true,
            Some("agent_unchecked"),
        ),
        (
            "failed sample",
            r#"{"err":"no such container"}"#,
            false,
            None,
        ),
    ];
    for (name, sample, want_figures, want_warning) in cases {
        let sample = sample.replacen('{', r#"{"containerId":"c-stats","#, 1);
        let (answer, params) = stats(&format!("[{sample}]")).await;
        assert_eq!(answer.status, 200, "{name}: {}", answer.body);
        assert_eq!(params["container_ids"], CONTAINER_ID, "{name}");
        let body = answer.json();
        let figures = body["cpuPercent"].is_number() && body["memoryBytes"].is_number();
        assert_eq!(figures, want_figures, "{name}: {body}");
        if !want_figures {
            assert!(
                body["error"]
                    .as_str()
                    .is_some_and(|error| !error.is_empty()),
                "{name}: the failure is carried: {body}"
            );
        }
        assert_eq!(body["accountingWarning"].as_str(), want_warning, "{name}");
    }
}

/// An answer that holds no reading is a reading that could not be taken: `null` and an empty
/// list as Go reads them, and a `null` element as a zero reading.
#[tokio::test]
async fn container_stats_empty_answers() {
    for inline in ["null", "[]"] {
        let (answer, _) = stats(inline).await;
        let body = answer.json();
        assert_eq!(answer.status, 200, "{inline}");
        assert_eq!(
            body["error"], "agent returned no sample",
            "{inline}: {body}"
        );
        assert!(body["cpuPercent"].is_null(), "{inline}: {body}");
    }
    let (answer, _) = stats("[null]").await;
    let body = answer.json();
    assert_eq!(
        (body["containerId"].as_str(), body["cpuPercent"].as_f64()),
        (Some(""), Some(0.0)),
        "{body}"
    );
}

/// One row of the Go run.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct GoRow {
    inline: String,
    status: u16,
    content_type: String,
    body: String,
}

/// Every agent answer of the Go run gives Go's bytes: `json.Marshal`'s, with no newline, its
/// floats laid out as Go's, the name taken from the row when the sample has none, and the
/// figures null beside a failure.
#[tokio::test]
async fn container_stats_bodies_are_gos() {
    let rows: Vec<GoRow> = include_str!("../../testdata/container_stats_go_bodies.jsonl")
        .lines()
        .map(|line| serde_json::from_str(line).expect("a Go row"))
        .collect();
    assert_eq!(rows.len(), 8, "every row of the Go run");
    for row in rows {
        let (answer, _) = stats(&row.inline).await;
        assert_eq!(
            (
                answer.status,
                answer.content_type.as_str(),
                answer.body.as_str()
            ),
            (row.status, row.content_type.as_str(), row.body.as_str()),
            "{}",
            row.inline
        );
    }
}

/// A container no agent reports answers 200 with no figures and the reason.
#[tokio::test]
async fn container_stats_without_an_agent_is_unavailable() {
    let db = crate::db::testing::memory().await;
    seed_container(
        &db,
        UpsertContainer {
            container_id: "ctr-orphan".to_owned(),
            name: "orphan".to_owned(),
            status: "running".to_owned(),
            ..UpsertContainer::default()
        },
    )
    .await;
    let handler = super::handler(&db, None);
    let answer = read(handler.stats("ctr-orphan").await).await;
    assert_eq!(
        answer.body,
        r#"{"containerId":"ctr-orphan","name":"orphan","cpuPercent":null,"memoryBytes":null,"memoryLimitBytes":null,"sampledAt":"2026-11-18T10:00:00Z","error":"container has no associated agent"}"#
    );
    assert_eq!(read(handler.stats("missing").await).await.status, 404);
}
