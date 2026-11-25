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

//! `internal/metrics`'s tests, on a recorder of their own rather than Go's default registry, and
//! the exposition's shape (difference 6).

use jiff::Timestamp;

use super::testing::Scrape;
use super::{CONTENT_TYPE, Prometheus, Recorder};

/// Go: `TestCanonicalMetricSetRegistered`
#[test]
fn canonical_metric_set_registered() {
    let recorder = Prometheus::new();
    // The two agent vectors only produce a series once an agent is observed.
    recorder.set_agent_connected("agent-1", true);
    recorder.set_agent_last_seen("agent-1", Timestamp::from_second(1).expect("a timestamp"));
    let scrape = Scrape::of(&recorder);
    for name in [
        "runhold_agent_connected",
        "runhold_agent_last_seen_timestamp_seconds",
        "runhold_image_scans_total",
        "runhold_release_checks_total",
        "runhold_image_digest_refreshes_total",
        "runhold_image_digest_refresh_failures_total",
        "runhold_prune_runs_total",
        "runhold_prune_failures_total",
        "runhold_prune_reclaimed_bytes_total",
        "runhold_terminal_sessions_active",
        "runhold_service_restarts_total",
        "runhold_service_removals_total",
        "runhold_rollback_detected_total",
    ] {
        assert!(scrape.has(name), "metric {name} is not registered");
    }
}

/// Go: `TestSetAgentConnected`
#[test]
fn set_agent_connected() {
    let recorder = Prometheus::new();
    let agent = "agent-connected-test";
    recorder.set_agent_connected(agent, true);
    assert_eq!(
        Scrape::of(&recorder).value("runhold_agent_connected", agent),
        "1"
    );
    // The series survives a disconnect at 0: a disappearing series reads as "no data" rather
    // than "agent down".
    recorder.set_agent_connected(agent, false);
    let scrape = Scrape::of(&recorder);
    assert!(
        scrape
            .samples
            .iter()
            .any(|sample| sample.name == "runhold_agent_connected"
                && sample.labels == [("agent_id".to_owned(), agent.to_owned())])
    );
    assert_eq!(scrape.value("runhold_agent_connected", agent), "0");
}

/// Go: `TestSetAgentLastSeen`
#[test]
fn set_agent_last_seen() {
    let recorder = Prometheus::new();
    let agent = "agent-last-seen-test";
    let seen_at = Timestamp::from_second(1_750_000_000).expect("a timestamp");
    recorder.set_agent_last_seen(agent, seen_at);
    assert_eq!(
        Scrape::of(&recorder).value("runhold_agent_last_seen_timestamp_seconds", agent),
        "1750000000"
    );
    // Before the epoch a fraction rounds down, as Go's Time.Unix does.
    let before = Timestamp::new(-2, -500_000_000).expect("a timestamp");
    recorder.set_agent_last_seen(agent, before);
    assert_eq!(
        Scrape::of(&recorder).value("runhold_agent_last_seen_timestamp_seconds", agent),
        "-3"
    );
}

/// Go: `TestRecordDigestRefresh`
#[test]
fn record_digest_refresh() {
    let recorder = Prometheus::new();
    recorder.record_digest_refresh(false);
    recorder.record_digest_refresh(true);
    let scrape = Scrape::of(&recorder);
    assert_eq!(
        scrape.value("runhold_image_digest_refreshes_total", ""),
        "2"
    );
    assert_eq!(
        scrape.value("runhold_image_digest_refresh_failures_total", ""),
        "1"
    );
}

/// Go: `TestRecordPruneRun`
#[test]
fn record_prune_run() {
    let recorder = Prometheus::new();
    recorder.record_prune_run(false);
    recorder.add_prune_reclaimed_bytes(1024);
    recorder.record_prune_run(true);
    let scrape = Scrape::of(&recorder);
    assert_eq!(scrape.value("runhold_prune_runs_total", ""), "2");
    assert_eq!(scrape.value("runhold_prune_failures_total", ""), "1");
    assert_eq!(
        scrape.value("runhold_prune_reclaimed_bytes_total", ""),
        "1024"
    );
}

/// Go: `TestActionCounters`
#[test]
fn action_counters() {
    let recorder = Prometheus::new();
    recorder.record_service_restart();
    recorder.record_service_removal();
    recorder.record_rollback_detected();
    recorder.record_image_scan();
    recorder.record_release_check();
    let scrape = Scrape::of(&recorder);
    for name in [
        "runhold_service_restarts_total",
        "runhold_service_removals_total",
        "runhold_rollback_detected_total",
        "runhold_image_scans_total",
        "runhold_release_checks_total",
    ] {
        assert_eq!(scrape.value(name, ""), "1", "{name}");
    }
}

/// Go: `TestTerminalSessionsGauge`
#[test]
fn terminal_sessions_gauge() {
    let recorder = Prometheus::new();
    recorder.inc_terminal_sessions();
    assert_eq!(
        Scrape::of(&recorder).value("runhold_terminal_sessions_active", ""),
        "1"
    );
    recorder.dec_terminal_sessions();
    assert_eq!(
        Scrape::of(&recorder).value("runhold_terminal_sessions_active", ""),
        "0"
    );
}

/// Difference 6: OpenMetrics text ending in `# EOF`, the families' Go help texts and types, the
/// process collector's families, and no `go_*` or `promhttp_*` family.
#[test]
fn the_exposition_is_openmetrics_with_the_process_families() {
    let recorder = Prometheus::new();
    let exposition = recorder.exposition();
    assert_eq!(exposition.content_type, CONTENT_TYPE);
    let text = String::from_utf8(exposition.body).expect("text");
    assert!(Scrape::parse(&text).ended, "{text}");
    for line in [
        "# HELP runhold_image_digest_refresh_failures Subset of \
         runhold_image_digest_refreshes_total that failed.",
        "# TYPE runhold_image_digest_refresh_failures counter",
        "# TYPE runhold_terminal_sessions_active gauge",
        "# HELP runhold_terminal_sessions_active Number of currently active browser terminal \
         sessions.",
        "runhold_image_scans_total 0",
    ] {
        assert!(
            text.lines().any(|written| written == line),
            "{line} in {text}"
        );
    }
    if cfg!(target_os = "linux") {
        assert!(text.contains("process_resident_memory_bytes"), "{text}");
    }
    assert!(!text.contains("go_"), "{text}");
    assert!(!text.contains("promhttp_"), "{text}");
    // A family with labels has no series, and no lines, until it is recorded.
    assert!(!text.contains("runhold_agent_connected"), "{text}");
}

/// The exposition as the scrape golden holds it. A label-keyed family keeps its series in a hash
/// map, so its series are put in the order of their labels (`le` aside); within a series (a
/// histogram's buckets, `_count` and `_sum`) and in a family without labels, the lines keep the
/// encoder's order. The `process_*` families (read from /proc) keep their HELP and TYPE
/// lines only. Every line is otherwise byte for byte what a scrape answers.
fn canonical_scrape(body: &str) -> String {
    /// The labels of a sample line, without the `le` a histogram bucket adds last.
    fn series_key(line: &str) -> &str {
        let labels = match (line.find('{'), line.rfind('}')) {
            (Some(open), Some(close)) if open < close => &line[open + 1..close],
            _ => "",
        };
        if labels.starts_with("le=\"") {
            ""
        } else if let Some(at) = labels.rfind(",le=\"") {
            &labels[..at]
        } else {
            labels
        }
    }
    fn flush(series: &mut Vec<(&str, Vec<&str>)>, out: &mut String) {
        series.sort_by(|left, right| left.0.cmp(right.0));
        for line in series.drain(..).flat_map(|(_, lines)| lines) {
            out.push_str(line);
            out.push('\n');
        }
    }
    let mut out = String::new();
    let mut series: Vec<(&str, Vec<&str>)> = Vec::new();
    let mut process = false;
    for line in body.lines() {
        if line.starts_with('#') {
            flush(&mut series, &mut out);
            process = line.starts_with("# HELP process_") || line.starts_with("# TYPE process_");
            out.push_str(line);
            out.push('\n');
        } else if !process {
            let key = series_key(line);
            match series.iter_mut().find(|(known, _)| *known == key) {
                Some((_, lines)) => lines.push(line),
                None => series.push((key, vec![line])),
            }
        }
    }
    flush(&mut series, &mut out);
    out
}

/// A scrape after a fixed sequence (two agents, one with an escaped id, and every counter and the
/// gauge moved) is byte for byte the committed golden (in the canonical form above), taken before
/// the move to rust-common v4.0.0 and prometheus-client 0.26: the names, help texts, label
/// escaping, value formatting and `# EOF` do not move with them.
#[test]
fn the_scrape_is_the_golden_byte_for_byte() {
    let recorder = Prometheus::new();
    recorder.set_agent_connected("agent-b", true);
    recorder.set_agent_connected("agent \"a\" back\\slash\nnewline", false);
    recorder.set_agent_last_seen(
        "agent-b",
        Timestamp::from_second(1_700_000_000).expect("a timestamp"),
    );
    recorder.record_image_scan();
    recorder.record_image_scan();
    recorder.record_release_check();
    recorder.record_digest_refresh(false);
    recorder.record_digest_refresh(true);
    recorder.record_prune_run(false);
    recorder.record_prune_run(true);
    recorder.add_prune_reclaimed_bytes(4096);
    recorder.record_service_restart();
    recorder.record_service_removal();
    recorder.record_rollback_detected();
    recorder.inc_terminal_sessions();
    recorder.inc_terminal_sessions();
    recorder.dec_terminal_sessions();
    let body = String::from_utf8(recorder.exposition().body).expect("text");
    assert_eq!(
        canonical_scrape(&body),
        include_str!("testdata/scrape.golden")
    );
}
