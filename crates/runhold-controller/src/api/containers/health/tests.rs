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

//! QA-133: the health subset of an inspect document.

use super::*;

/// An inspect document whose health log holds `outputs`, one probe each, every one failing.
fn document(outputs: &[&str]) -> Vec<u8> {
    let log: Vec<serde_json::Value> = outputs
        .iter()
        .enumerate()
        .map(|(index, output)| {
            serde_json::json!({
                "Start": format!("2026-11-29T10:00:0{index}Z"),
                "End": format!("2026-11-29T10:00:0{index}.5Z"),
                "ExitCode": 1,
                "Output": output,
            })
        })
        .collect();
    serde_json::to_vec(&serde_json::json!({
        "Id": "c1",
        "Config": {"Env": ["SECRET=[redacted]"]},
        "State": {"Status": "running", "Health": {"Status": "unhealthy", "FailingStreak": 3, "Log": log}},
    }))
    .expect("JSON")
}

#[test]
fn the_health_subset_is_all_that_is_answered() {
    let health = health_of(&document(&["connection refused"])).expect("a document");
    assert_eq!(
        health,
        HealthJson {
            status: Some("unhealthy".to_owned()),
            failing_streak: Some(3),
            probes: vec![ProbeJson {
                start: Some("2026-11-29T10:00:00Z".to_owned()),
                end: Some("2026-11-29T10:00:00.5Z".to_owned()),
                exit_code: Some(1),
                output: "connection refused".to_owned(),
                truncated: false,
            }],
        }
    );
}

#[test]
fn a_container_with_no_healthcheck_answers_no_probes() {
    let health = health_of(br#"{"State": {"Status": "running"}}"#).expect("a document");
    assert_eq!(health, HealthJson::default());
}

#[test]
fn at_most_the_last_five_probes_are_answered() {
    let health = health_of(&document(&["1", "2", "3", "4", "5", "6", "7"])).expect("a document");
    let outputs: Vec<&str> = health
        .probes
        .iter()
        .map(|probe| probe.output.as_str())
        .collect();
    assert_eq!(outputs, ["3", "4", "5", "6", "7"]);
}

/// Docker's own cut: the first 4096 bytes and `...`. It is answered whole, start first, and
/// reported as cut.
#[test]
fn an_output_docker_cut_keeps_its_start_and_reads_as_cut() {
    let output = format!("Start of the probe {}...", "x".repeat(4096 - 19));
    assert_eq!(output.len(), OUTPUT_MAX_BYTES);
    let health = health_of(&document(&[&output])).expect("a document");
    let probe = &health.probes[0];
    assert!(probe.truncated);
    assert!(
        probe.output.starts_with("Start of the probe "),
        "{}",
        &probe.output[..40]
    );
    assert_eq!(probe.output.len(), 4096);
}

/// An output that merely ends in `...` is not one Docker cut.
#[test]
fn a_short_output_ending_in_dots_is_not_cut() {
    let health = health_of(&document(&["waiting..."])).expect("a document");
    let probe = &health.probes[0];
    assert!(!probe.truncated);
    assert_eq!(probe.output, "waiting...");
}

/// Docker cut inside a URL's userinfo: without its `@` the redactor would not see it, so the
/// open authority is dropped, scheme kept.
#[test]
fn a_credential_docker_cut_is_dropped() {
    let padding = "x".repeat(4096 - 40);
    let raw = format!("{padding} retrying postgres://admin:hunter2-sec...");
    assert!(raw.len() > 4096);
    let health = health_of(&document(&[&raw])).expect("a document");
    let probe = &health.probes[0];
    assert!(probe.truncated);
    assert!(
        !probe.output.contains("hunter2") && !probe.output.contains("admin"),
        "{}",
        &probe.output[probe.output.len() - 40..]
    );
    assert!(
        probe.output.ends_with(" retrying postgres://"),
        "{}",
        &probe.output[probe.output.len() - 40..]
    );
}

/// A complete credential before Docker's cut is redacted, and the rest of the output kept.
#[test]
fn a_complete_credential_before_the_cut_is_redacted() {
    let raw = format!(
        "probe failed: postgres://admin:hunter2@db:5432/app {}...",
        "x".repeat(4096)
    );
    let health = health_of(&document(&[&raw])).expect("a document");
    let probe = &health.probes[0];
    assert!(probe.truncated);
    assert!(
        probe
            .output
            .starts_with("probe failed: postgres://***@db:5432/app "),
        "{}",
        &probe.output[..60]
    );
}

/// The backstop for an engine that keeps more than Docker: redacted first, then cut, so a
/// credential across the cut is gone whole.
#[test]
fn a_longer_output_is_cut_after_redaction() {
    let padding = "x".repeat(OUTPUT_MAX_BYTES - 20);
    let output = format!("{padding} postgres://admin:hunter2-secret@db:5432/app");
    let health = health_of(&document(&[&output])).expect("a document");
    let probe = &health.probes[0];
    assert!(probe.truncated);
    assert!(
        probe.output.len() <= OUTPUT_MAX_BYTES,
        "{}",
        probe.output.len()
    );
    assert!(
        !probe.output.contains("hunter2"),
        "{}",
        &probe.output[probe.output.len() - 40..]
    );
}

#[test]
fn the_cut_ends_on_a_character() {
    let output = format!("{}é", "a".repeat(OUTPUT_MAX_BYTES - 1));
    let health = health_of(&document(&[&output])).expect("a document");
    let probe = &health.probes[0];
    assert!(probe.truncated);
    assert_eq!(probe.output, "a".repeat(OUTPUT_MAX_BYTES - 1));
}

#[test]
fn a_document_that_is_not_json_is_refused() {
    assert!(health_of(b"not json").is_err());
}
