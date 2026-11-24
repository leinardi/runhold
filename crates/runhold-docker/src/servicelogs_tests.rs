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

//! Go's `servicelogs_internal_test.go`, `servicelogs_daemon_internal_test.go` (the stream through
//! the engine) and the service half of `streamend_internal_test.go`. Go's tests feed bodies to an
//! injected source; these feed the frames docker-client's reader would hand over.

use std::collections::HashMap;
use std::convert::Infallible;
use std::sync::Mutex;

use docker_client::bollard::errors::Error as BollardError;
use docker_client::demux::Demuxer;
use docker_client::logs::StreamEnd;
use docker_client::test_util::Reply;

use super::*;
use crate::logstream::tests::{frame, held_reply};
use crate::test_support::{Engine, NOW};

const TASK_A: &str = "aaaaaaaaaaaaaaaaaaaaaaaa1";
const TASK_B: &str = "bbbbbbbbbbbbbbbbbbbbbbbb2";
const NODE: &str = "nnnnnnnnnnnnnnnnnnnnnnnn1";
const STAMP: &str = "2026-03-01T10:00:00.000000000Z";
const SERVICE: &str = "svc1";

/// A details token as the engine writes it: sorted keys, comma-joined.
fn details(task: &str, node: &str, extra: &[&str]) -> String {
    let mut pairs: Vec<String> = extra.iter().map(|pair| (*pair).to_owned()).collect();
    pairs.push(format!("com.docker.swarm.node.id={node}"));
    pairs.push("com.docker.swarm.service.id=ssssssssssssssssssssssss1".to_owned());
    pairs.push(format!("com.docker.swarm.task.id={task}"));
    pairs.join(",")
}

fn line(stamp: &str, details: &str, message: &str) -> String {
    format!("{stamp} {details} {message}")
}

/// The parser's one line, or none, for the cases that expect at most one.
fn single(
    timestamps: bool,
    until: Option<Timestamp>,
    text: &str,
    stream: &str,
) -> Result<Option<LogLine>, Error> {
    let mut lines = service_line_parser(timestamps, until)(text, stream)?;
    assert!(lines.len() <= 1, "more than one line: {lines:?}");
    Ok(lines.pop())
}

/// Go's `staticResolver`: answers from maps and counts every call.
#[derive(Default)]
struct StaticResolver {
    slots: HashMap<String, i64>,
    task_nodes: HashMap<String, String>,
    hosts: HashMap<String, String>,
    task_fails: bool,
    node_fails: bool,
    /// Whether a lookup under a finished context fails, as a real inspect would (`ctxResolver`).
    needs_live_context: bool,
    task_calls: Mutex<HashMap<String, usize>>,
    node_calls: Mutex<HashMap<String, usize>>,
}

impl StaticResolver {
    fn new() -> Self {
        Self {
            slots: HashMap::from([(TASK_A.to_owned(), 1), (TASK_B.to_owned(), 2)]),
            task_nodes: HashMap::from([
                (TASK_A.to_owned(), NODE.to_owned()),
                (TASK_B.to_owned(), NODE.to_owned()),
            ]),
            hosts: HashMap::from([(NODE.to_owned(), "worker-1.example".to_owned())]),
            ..Self::default()
        }
    }

    fn calls(map: &Mutex<HashMap<String, usize>>, key: &str) -> usize {
        map.lock().unwrap().get(key).copied().unwrap_or_default()
    }
}

fn resolver_down() -> Error {
    Error::new(ErrorKind::Other, "resolver: daemon returned 500")
}

impl LogResolver for StaticResolver {
    #[expect(
        clippy::unused_async_trait_impl,
        reason = "the fake answers at once, from its maps"
    )]
    async fn resolve_task(&self, cx: &CallContext, task_id: &str) -> Result<(i64, String), Error> {
        *self
            .task_calls
            .lock()
            .unwrap()
            .entry(task_id.to_owned())
            .or_default() += 1;
        if self.needs_live_context
            && let Some(why) = cx.err()
        {
            return Err(Error::new(ErrorKind::Other, format!("inspect task: {why}")));
        }
        if self.task_fails {
            return Err(resolver_down());
        }
        match self.slots.get(task_id) {
            Some(slot) => Ok((
                *slot,
                self.task_nodes.get(task_id).cloned().unwrap_or_default(),
            )),
            None => Err(Error::new(ErrorKind::NotFound, "task not found")),
        }
    }

    #[expect(
        clippy::unused_async_trait_impl,
        reason = "the fake answers at once, from its maps"
    )]
    async fn node_hostname(&self, cx: &CallContext, node_id: &str) -> Result<String, Error> {
        *self
            .node_calls
            .lock()
            .unwrap()
            .entry(node_id.to_owned())
            .or_default() += 1;
        if self.needs_live_context
            && let Some(why) = cx.err()
        {
            return Err(Error::new(ErrorKind::Other, format!("inspect node: {why}")));
        }
        if self.node_fails {
            return Err(resolver_down());
        }
        self.hosts
            .get(node_id)
            .cloned()
            .ok_or_else(|| Error::new(ErrorKind::NotFound, "node not found"))
    }
}

/// What the source serves.
#[derive(Clone)]
enum Body {
    /// These bytes, then the end of the stream.
    Static(Vec<u8>),
    /// Nothing until the stream's context ends, then the cancellation, as a quiet followed body.
    Blocking,
    /// Nothing until the stream's context ends, then these bytes and the end: a line that arrives
    /// as the until deadline fires.
    AfterDeadline(Vec<u8>),
    /// These bytes, then nothing until the stream's context ends.
    ThenQuiet(Vec<u8>),
}

/// Go's `readerSource`: serves its body once and records the `follow` it was opened with.
struct Source {
    body: Body,
    multiplexed: bool,
    follow: Mutex<Vec<bool>>,
}

impl Source {
    fn new(body: Body, multiplexed: bool) -> Self {
        Self {
            body,
            multiplexed,
            follow: Mutex::new(Vec::new()),
        }
    }

    fn opened(&self) -> Vec<bool> {
        self.follow.lock().unwrap().clone()
    }

    /// The items docker-client's reader would send for `bytes`: its frames, then the
    /// demultiplexer's failure or nothing.
    fn items(&self, bytes: &[u8]) -> (Vec<LogItem>, Option<StreamEnd>) {
        let framing = if self.multiplexed {
            Framing::Multiplexed
        } else {
            Framing::Raw
        };
        let mut demuxer = Demuxer::new(framing, crate::client::LIMITS.output_frame);
        demuxer.push(bytes);
        let mut items = Vec::new();
        loop {
            match demuxer.next_frame() {
                Ok(Some(frame)) => items.push(LogItem::Frame(frame)),
                Ok(None) => return (items, None),
                Err(error) => {
                    let failed = docker_client::Error::from(BollardError::DockerStreamError {
                        error: error.to_string(),
                    });
                    return (items, Some(StreamEnd::Failed(failed)));
                }
            }
        }
    }

    fn open(&self, follow: bool, stream: &CallContext) -> mpsc::Receiver<LogItem> {
        self.follow.lock().unwrap().push(follow);
        let (sender, receiver) = mpsc::channel(1024);
        let stream = stream.clone();
        match self.body.clone() {
            Body::Static(bytes) => {
                let (items, end) = self.items(&bytes);
                for item in items {
                    sender.try_send(item).unwrap();
                }
                sender
                    .try_send(LogItem::End(end.unwrap_or(StreamEnd::Eof)))
                    .unwrap();
            }
            Body::Blocking => {
                tokio::spawn(async move {
                    stream.done().await;
                    let _ = sender.send(LogItem::End(StreamEnd::Cancelled)).await;
                });
            }
            Body::AfterDeadline(bytes) => {
                let (items, end) = self.items(&bytes);
                tokio::spawn(async move {
                    stream.done().await;
                    for item in items {
                        let _ = sender.send(item).await;
                    }
                    let _ = sender
                        .send(LogItem::End(end.unwrap_or(StreamEnd::Eof)))
                        .await;
                });
            }
            Body::ThenQuiet(bytes) => {
                let (items, _) = self.items(&bytes);
                for item in items {
                    sender.try_send(item).unwrap();
                }
                tokio::spawn(async move {
                    stream.done().await;
                    drop(sender);
                });
            }
        }
        receiver
    }
}

/// The batches a run handed over.
#[derive(Default)]
struct Collected {
    batches: Vec<Vec<LogLine>>,
}

impl Collected {
    fn all(&self) -> Vec<LogLine> {
        self.batches.concat()
    }

    fn texts(&self) -> Vec<String> {
        self.all().into_iter().map(|line| line.line).collect()
    }
}

/// Go's `runServiceStream`: the stream with a 10 ms grace, `NOW` as the clock's time.
async fn run(
    cx: &CallContext,
    source: &Source,
    resolver: &StaticResolver,
    options: &ServiceLogOptions,
    collected: &mut Collected,
) -> Result<(), LogStreamError<Infallible>> {
    stream_service_logs(
        cx,
        Stream {
            source: |follow: bool, stream: CallContext| {
                std::future::ready(Ok(source.open(follow, &stream)))
            },
            resolver,
            options,
            now: now(),
            grace: Duration::from_millis(10),
        },
        |lines| {
            collected.batches.push(lines);
            std::future::ready(Ok(()))
        },
    )
    .await
}

fn now() -> Timestamp {
    NOW.parse().unwrap()
}

/// How far ahead a test puts `until` when it needs the deadline path (`untilWindow`).
fn until_window() -> Timestamp {
    now() + jiff::SignedDuration::from_millis(200)
}

fn mux(frames: &[(u8, &str)]) -> Vec<u8> {
    frames
        .iter()
        .flat_map(|(stream, text)| frame(*stream, text.as_bytes()))
        .collect()
}

fn kind_of<E>(outcome: &Result<(), LogStreamError<E>>) -> Option<ErrorKind> {
    match outcome {
        Err(LogStreamError::Docker(error)) => Some(error.kind()),
        _ => None,
    }
}

fn text_of<E: std::fmt::Display>(outcome: &Result<(), LogStreamError<E>>) -> String {
    outcome
        .as_ref()
        .err()
        .map(ToString::to_string)
        .unwrap_or_default()
}

/// Go: `TestServiceLineParser_ExtractsTaskAndNode`
#[test]
fn service_line_parser_extracts_task_and_node() {
    let got = single(
        true,
        None,
        &line(STAMP, &details(TASK_A, NODE, &[]), "hello world"),
        "stderr",
    )
    .unwrap()
    .unwrap();
    assert_eq!(
        got,
        LogLine {
            ts: STAMP.to_owned(),
            stream: "stderr".to_owned(),
            line: "hello world".to_owned(),
            task: TASK_A.to_owned(),
            node: NODE.to_owned(),
            ..LogLine::default()
        }
    );
}

/// Go: `TestServiceLineParser_TimestampOnlyWhenAsked`
#[test]
fn service_line_parser_timestamp_only_when_asked() {
    let got = single(false, None, &line(STAMP, "", "hello"), "stdout")
        .unwrap()
        .unwrap();
    assert_eq!((got.ts.as_str(), got.line.as_str()), ("", "hello"));
}

/// Go: `TestServiceLineParser_OtherDetailsNeverEmitted`
#[test]
fn service_line_parser_other_details_never_emitted() {
    let token = details(
        TASK_A,
        NODE,
        &["API_TOKEN=s3cr3t-value", "team=payments-label"],
    );
    let got = single(true, None, &line(STAMP, &token, "ready"), "stdout")
        .unwrap()
        .unwrap();
    for field in [&got.ts, &got.stream, &got.line, &got.task, &got.node] {
        for secret in ["s3cr3t", "payments", "API_TOKEN", "service.id"] {
            assert!(!field.contains(secret), "detail leaked into {got:?}");
        }
    }
}

/// Go: `TestServiceLineParser_MalformedIDsRejected`
#[test]
fn service_line_parser_malformed_ids_rejected() {
    for bad in [
        "",
        "AAAAAAAAAAAAAAAAAAAAAAAA1",
        "aaaaaaaaaaaaaaaaaaaaaaaa",
        "aaaaaaaaaaaaaaaaaaaaaaaa12",
        "aaaaaaaaaaaaaaaaaaaaaaa-1",
        "aaaaaaaaaaaaaaaaaaaaaaaa%201",
    ] {
        let got = single(
            false,
            None,
            &line(STAMP, &details(bad, bad, &[]), "x"),
            "stdout",
        )
        .unwrap()
        .unwrap();
        assert_eq!((got.task.as_str(), got.node.as_str()), ("", ""), "{bad:?}");
    }
}

/// Go: `TestServiceLineParser_EmptyDetailsHasNoAttribution`
#[test]
fn service_line_parser_empty_details_has_no_attribution() {
    let got = single(
        false,
        None,
        &format!("{STAMP}  message with  spaces"),
        "stdout",
    )
    .unwrap()
    .unwrap();
    assert_eq!(
        got,
        LogLine {
            stream: "stdout".to_owned(),
            line: "message with  spaces".to_owned(),
            ..LogLine::default()
        }
    );
}

/// Go: `TestServiceLineParser_UnexpectedShapeFails`
#[test]
fn service_line_parser_unexpected_shape_fails() {
    for text in [
        String::new(),
        "plain application output".to_owned(),
        STAMP.to_owned(),
        format!("{STAMP} details-with-no-message"),
        format!("{STAMP} not-a-key-value-list message"),
        format!("{STAMP} %zz=value message"),
        format!(
            "2026-13-45T99:00:00Z {} message",
            details(TASK_A, NODE, &[])
        ),
    ] {
        let error = single(true, None, &text, "stdout").unwrap_err();
        assert_eq!(error.to_string(), SERVICE_LOG_FRAMING, "{text:?}");
    }
}

/// Go: `TestServiceLineParser_DaemonErrorLineIsAnError`
#[test]
fn service_line_parser_daemon_error_line_is_an_error() {
    let error = single(true, None, "Error grabbing logs: node went away", "stdout").unwrap_err();
    assert_eq!(
        error.to_string(),
        "daemon could not read a task's logs: Error grabbing logs: node went away"
    );
}

/// Go: `TestStreamServiceLogs_UnexpectedShapeEmitsNoLine`
#[tokio::test]
async fn stream_service_logs_unexpected_shape_emits_no_line() {
    for multiplexed in [true, false] {
        let text = "leaked=secret-looking detail line\n";
        let body = if multiplexed {
            mux(&[(1, text)])
        } else {
            text.as_bytes().to_vec()
        };
        let source = Source::new(Body::Static(body), multiplexed);
        let mut collected = Collected::default();
        let outcome = run(
            &CallContext::new(),
            &source,
            &StaticResolver::new(),
            &ServiceLogOptions::default(),
            &mut collected,
        )
        .await;
        assert_eq!(
            text_of(&outcome),
            SERVICE_LOG_FRAMING,
            "multiplexed={multiplexed}"
        );
        assert!(collected.all().is_empty());
    }
}

/// Go: `TestStreamServiceLogs_DriverUnsupportedClassifiedInBothFramings`
#[tokio::test]
async fn stream_service_logs_driver_unsupported_classified_in_both_framings() {
    let daemon = format!("{DAEMON_LOG_ERROR_PREFIX}{READ_LOGS_NOT_SUPPORTED_TEXT}\n");
    for (name, body, multiplexed) in [
        ("systemerr frame", mux(&[(3, &daemon)]), true),
        ("raw line", daemon.as_bytes().to_vec(), false),
    ] {
        let source = Source::new(Body::Static(body), multiplexed);
        let outcome = run(
            &CallContext::new(),
            &source,
            &StaticResolver::new(),
            &ServiceLogOptions::default(),
            &mut Collected::default(),
        )
        .await;
        assert_eq!(
            kind_of(&outcome),
            Some(ErrorKind::LogDriverUnsupported),
            "{name}"
        );
        assert_eq!(text_of(&outcome), READ_LOGS_NOT_SUPPORTED_TEXT, "{name}");
    }
}

/// Go: `TestStreamServiceLogs_OtherDaemonErrorIsPlain`
#[tokio::test]
async fn stream_service_logs_other_daemon_error_is_plain() {
    let daemon = format!("{DAEMON_LOG_ERROR_PREFIX}node abc is not available\n");
    for multiplexed in [true, false] {
        let body = if multiplexed {
            mux(&[(3, &daemon)])
        } else {
            daemon.as_bytes().to_vec()
        };
        let source = Source::new(Body::Static(body), multiplexed);
        let outcome = run(
            &CallContext::new(),
            &source,
            &StaticResolver::new(),
            &ServiceLogOptions::default(),
            &mut Collected::default(),
        )
        .await;
        assert_eq!(
            kind_of(&outcome),
            Some(ErrorKind::Other),
            "multiplexed={multiplexed}"
        );
        assert!(
            text_of(&outcome).contains("node abc is not available"),
            "{}",
            text_of(&outcome)
        );
    }
}

/// Go: `TestStreamServiceLogs_LinesBeforeReadErrorStay`
#[tokio::test]
async fn stream_service_logs_lines_before_read_error_stay() {
    let body = format!(
        "{}\n{DAEMON_LOG_ERROR_PREFIX}boom\n",
        line(STAMP, &details(TASK_A, NODE, &[]), "before")
    );
    let source = Source::new(Body::Static(body.into_bytes()), false);
    let mut collected = Collected::default();
    let outcome = run(
        &CallContext::new(),
        &source,
        &StaticResolver::new(),
        &ServiceLogOptions::default(),
        &mut collected,
    )
    .await;
    assert!(
        text_of(&outcome).starts_with(DAEMON_LOG_READ),
        "{}",
        text_of(&outcome)
    );
    assert_eq!(collected.texts(), ["before"]);
}

/// Go: `TestStreamServiceLogs_RawNeverThroughStdcopy`: a raw line whose first byte, `2`, would be
/// a stream byte to a demultiplexer.
#[tokio::test]
async fn stream_service_logs_raw_never_through_stdcopy() {
    let body = format!(
        "{}\n",
        line(STAMP, &details(TASK_A, NODE, &[]), "tty line\r")
    );
    let source = Source::new(Body::Static(body.into_bytes()), false);
    let mut collected = Collected::default();
    run(
        &CallContext::new(),
        &source,
        &StaticResolver::new(),
        &ServiceLogOptions::default(),
        &mut collected,
    )
    .await
    .unwrap();
    let lines = collected.all();
    assert_eq!(lines.len(), 1);
    assert_eq!(
        (lines[0].line.as_str(), lines[0].stream.as_str()),
        ("tty line", "stdout")
    );
}

/// Go: `TestStreamServiceLogs_MultiplexedKeepsStreams`
#[tokio::test]
async fn stream_service_logs_multiplexed_keeps_streams() {
    let out = format!("{}\n", line(STAMP, &details(TASK_A, NODE, &[]), "out"));
    let err = format!("{}\n", line(STAMP, &details(TASK_B, NODE, &[]), "err"));
    let source = Source::new(Body::Static(mux(&[(1, &out), (2, &err)])), true);
    let mut collected = Collected::default();
    run(
        &CallContext::new(),
        &source,
        &StaticResolver::new(),
        &ServiceLogOptions::default(),
        &mut collected,
    )
    .await
    .unwrap();
    let streams: HashMap<String, String> = collected
        .all()
        .into_iter()
        .map(|line| (line.line, line.stream))
        .collect();
    assert_eq!(streams["out"], "stdout");
    assert_eq!(streams["err"], "stderr");
}

/// Go: `TestStreamServiceLogs_UntilFiltersEachLine`
#[tokio::test]
async fn stream_service_logs_until_filters_each_line() {
    let until: Timestamp = "2026-03-01T10:00:00Z".parse().unwrap();
    let stamp =
        |nanos: i64| GoTime::utc(until + jiff::SignedDuration::from_nanos(nanos)).rfc3339_nano();
    let token = details(TASK_A, NODE, &[]);
    // Out of order across tasks: a late line is followed by in-window ones, which must survive.
    let body: String = [
        line(&stamp(-3_000_000_000), &token, "in-1"),
        line(&stamp(5_000_000_000), &token, "late-1"),
        line(&stamp(-1_000_000_000), &token, "in-2"),
        line(&stamp(1), &token, "late-2"),
        line(&stamp(0), &token, "in-3"),
    ]
    .map(|line| line + "\n")
    .concat();
    let source = Source::new(Body::Static(body.into_bytes()), false);
    let mut collected = Collected::default();
    let options = ServiceLogOptions {
        until: Some(until),
        ..ServiceLogOptions::default()
    };
    run(
        &CallContext::new(),
        &source,
        &StaticResolver::new(),
        &options,
        &mut collected,
    )
    .await
    .unwrap();
    assert_eq!(collected.texts(), ["in-1", "in-2", "in-3"]);
}

/// Go: `TestStreamServiceLogs_PastUntilForcesFollowOff`
#[tokio::test]
async fn stream_service_logs_past_until_forces_follow_off() {
    let source = Source::new(Body::Static(Vec::new()), false);
    let options = ServiceLogOptions {
        follow: true,
        until: Some(now() - jiff::SignedDuration::from_mins(1)),
        ..ServiceLogOptions::default()
    };
    run(
        &CallContext::new(),
        &source,
        &StaticResolver::new(),
        &options,
        &mut Collected::default(),
    )
    .await
    .unwrap();
    assert_eq!(source.opened(), [false]);
}

/// Go: `TestStreamServiceLogs_FutureUntilKeepsFollow`
#[tokio::test]
async fn stream_service_logs_future_until_keeps_follow() {
    let source = Source::new(Body::Static(Vec::new()), false);
    let options = ServiceLogOptions {
        follow: true,
        until: Some(now() + jiff::SignedDuration::from_hours(1)),
        ..ServiceLogOptions::default()
    };
    run(
        &CallContext::new(),
        &source,
        &StaticResolver::new(),
        &options,
        &mut Collected::default(),
    )
    .await
    .unwrap();
    assert_eq!(source.opened(), [true]);
}

/// Go: `TestStreamServiceLogs_UntilDeadlineReturnsNil`
#[tokio::test]
async fn stream_service_logs_until_deadline_returns_nil() {
    for multiplexed in [true, false] {
        let source = Source::new(Body::Blocking, multiplexed);
        let options = ServiceLogOptions {
            follow: true,
            until: Some(until_window()),
            ..ServiceLogOptions::default()
        };
        let outcome = run(
            &CallContext::new(),
            &source,
            &StaticResolver::new(),
            &options,
            &mut Collected::default(),
        )
        .await;
        assert!(
            outcome.is_ok(),
            "multiplexed={multiplexed}: {}",
            text_of(&outcome)
        );
    }
}

/// Go: `TestStreamServiceLogs_ParentCancelKeepsItsError`
#[tokio::test]
async fn stream_service_logs_parent_cancel_keeps_its_error() {
    let cx = CallContext::new();
    let source = Source::new(Body::Blocking, false);
    let options = ServiceLogOptions {
        follow: true,
        until: Some(now() + jiff::SignedDuration::from_hours(1)),
        ..ServiceLogOptions::default()
    };
    let cancel = cx.clone();
    tokio::spawn(async move { cancel.cancel() });
    let outcome = run(
        &cx,
        &source,
        &StaticResolver::new(),
        &options,
        &mut Collected::default(),
    )
    .await;
    assert_eq!(
        kind_of(&outcome),
        Some(ErrorKind::Cancelled),
        "{}",
        text_of(&outcome)
    );
}

/// Go: `TestStreamServiceLogs_ErrorAtDeadlineIsNotEOF`: an error that is not the deadline's own
/// stands, even when it arrives as the deadline fires.
#[tokio::test]
async fn stream_service_logs_error_at_deadline_is_not_eof() {
    let good = format!(
        "{}\n",
        line(STAMP, &details(TASK_A, NODE, &[]), "late but in window")
    );
    let failing = StaticResolver {
        task_fails: true,
        ..StaticResolver::new()
    };
    let driver = format!("{DAEMON_LOG_ERROR_PREFIX}{READ_LOGS_NOT_SUPPORTED_TEXT}\n");
    for (name, body, resolver, want) in [
        (
            "framing",
            "garbage\n".to_owned(),
            StaticResolver::new(),
            SERVICE_LOG_FRAMING,
        ),
        (
            "driver unsupported",
            driver,
            StaticResolver::new(),
            READ_LOGS_NOT_SUPPORTED_TEXT,
        ),
        (
            "resolver",
            good,
            failing,
            "attribute service log line: resolver: daemon returned 500",
        ),
    ] {
        let source = Source::new(Body::AfterDeadline(body.into_bytes()), false);
        let options = ServiceLogOptions {
            follow: true,
            until: Some(until_window()),
            ..ServiceLogOptions::default()
        };
        let outcome = run(
            &CallContext::new(),
            &source,
            &resolver,
            &options,
            &mut Collected::default(),
        )
        .await;
        assert_eq!(text_of(&outcome), want, "{name}");
    }
}

/// Go: `TestServiceLogAttributor_ResolvesOncePerTaskAndNode`
#[tokio::test]
async fn service_log_attributor_resolves_once_per_task_and_node() {
    let tokens = [details(TASK_A, NODE, &[]), details(TASK_B, NODE, &[])];
    let body: String = (0..300)
        .map(|index| line(STAMP, &tokens[index % 2], &format!("line {index}")) + "\n")
        .collect();
    let source = Source::new(Body::Static(body.into_bytes()), false);
    let resolver = StaticResolver::new();
    let mut collected = Collected::default();
    run(
        &CallContext::new(),
        &source,
        &resolver,
        &ServiceLogOptions::default(),
        &mut collected,
    )
    .await
    .unwrap();
    assert!(
        collected.batches.len() >= 2,
        "{} batches",
        collected.batches.len()
    );
    for line in collected.all() {
        let want = if line.task == TASK_A { 1 } else { 2 };
        assert_eq!(
            (line.slot, line.node.as_str()),
            (want, "worker-1.example"),
            "{line:?}"
        );
    }
    assert_eq!(StaticResolver::calls(&resolver.task_calls, TASK_A), 1);
    assert_eq!(StaticResolver::calls(&resolver.task_calls, TASK_B), 1);
    assert_eq!(StaticResolver::calls(&resolver.node_calls, NODE), 1);
}

/// Go: `TestServiceLogAttributor_Fallbacks`
#[tokio::test]
async fn service_log_attributor_fallbacks() {
    const GONE_TASK: &str = "gggggggggggggggggggggggg1";
    const GONE_NODE: &str = "gggggggggggggggggggggggg2";
    const ODD_HOST_NODE: &str = "oooooooooooooooooooooooo1";
    const TASK_NO_NODE: &str = "tttttttttttttttttttttttt1";
    const GLOBAL_TASK: &str = "gggggggggggggggggggggggg3";
    const STRAY_NODE: &str = "ssssssssssssssssssssssss9";
    let mut resolver = StaticResolver::new();
    resolver.slots.insert(TASK_NO_NODE.to_owned(), 3);
    resolver
        .task_nodes
        .insert(TASK_NO_NODE.to_owned(), STRAY_NODE.to_owned());
    resolver
        .hosts
        .insert(STRAY_NODE.to_owned(), "from-task".to_owned());
    resolver.slots.insert(GLOBAL_TASK.to_owned(), 0);
    resolver
        .task_nodes
        .insert(GLOBAL_TASK.to_owned(), NODE.to_owned());
    resolver
        .hosts
        .insert(ODD_HOST_NODE.to_owned(), "bad host;name".to_owned());
    let attributed = |task: &str, node: &str, text: &str| LogLine {
        task: task.to_owned(),
        node: node.to_owned(),
        line: text.to_owned(),
        ..LogLine::default()
    };
    let mut lines = vec![
        attributed(GONE_TASK, NODE, ""),
        attributed(TASK_A, GONE_NODE, ""),
        attributed(TASK_A, ODD_HOST_NODE, ""),
        attributed(TASK_NO_NODE, "", ""),
        attributed(GLOBAL_TASK, NODE, ""),
        attributed("", NODE, ""),
        attributed(GONE_TASK, NODE, ""),
        attributed("", "", "no attr"),
    ];
    Attributor::new(&resolver)
        .attribute(&CallContext::new(), &mut lines)
        .await
        .unwrap();
    let with_slot = |slot: i64, line: LogLine| LogLine { slot, ..line };
    let want = vec![
        attributed(GONE_TASK, "worker-1.example", ""),
        with_slot(1, attributed(TASK_A, GONE_NODE, "")),
        with_slot(1, attributed(TASK_A, ODD_HOST_NODE, "")),
        with_slot(3, attributed(TASK_NO_NODE, "from-task", "")),
        attributed(GLOBAL_TASK, "worker-1.example", ""),
        attributed("", "worker-1.example", ""),
        attributed(GONE_TASK, "worker-1.example", ""),
        attributed("", "", "no attr"),
    ];
    assert_eq!(lines, want);
    assert_eq!(StaticResolver::calls(&resolver.task_calls, GONE_TASK), 1);
}

/// Go: `TestServiceLogAttributor_BadTaskCarriesNoSlot`
#[tokio::test]
async fn service_log_attributor_bad_task_carries_no_slot() {
    let body = format!("{}\n", line(STAMP, &details("NOT-A-TASK", NODE, &[]), "x"));
    let source = Source::new(Body::Static(body.into_bytes()), false);
    let resolver = StaticResolver::new();
    let mut collected = Collected::default();
    run(
        &CallContext::new(),
        &source,
        &resolver,
        &ServiceLogOptions::default(),
        &mut collected,
    )
    .await
    .unwrap();
    let lines = collected.all();
    assert_eq!(lines.len(), 1);
    assert_eq!((lines[0].task.as_str(), lines[0].slot), ("", 0));
    assert!(resolver.task_calls.lock().unwrap().is_empty());
}

/// Go: `TestServiceLogAttributor_LookupFailureEndsStream`
#[tokio::test]
async fn service_log_attributor_lookup_failure_ends_stream() {
    for which in ["task", "node"] {
        let resolver = StaticResolver {
            task_fails: which == "task",
            node_fails: which == "node",
            ..StaticResolver::new()
        };
        let mut lines = vec![LogLine {
            task: TASK_A.to_owned(),
            node: NODE.to_owned(),
            ..LogLine::default()
        }];
        let error = Attributor::new(&resolver)
            .attribute(&CallContext::new(), &mut lines)
            .await
            .unwrap_err();
        assert_eq!(
            error.to_string(),
            "attribute service log line: resolver: daemon returned 500",
            "{which}"
        );
    }
}

/// Go: `TestServiceLineParser_JoinsPartials`
#[test]
fn service_line_parser_joins_partials() {
    let token = details(TASK_A, NODE, &["API_TOKEN=s3cr3t-value"]);
    let offset_stamp = "2026-03-01T12:00:00.000000000+02:00";
    for (name, text, want) in [
        (
            "two parts",
            line(STAMP, &token, "part1") + &line(STAMP, &token, "part2"),
            "part1part2",
        ),
        (
            "three parts",
            line(STAMP, &token, "a ") + &line(STAMP, &token, "b ") + &line(STAMP, &token, "c"),
            "a b c",
        ),
        (
            "offset stamp",
            line(STAMP, &token, "x") + &line(offset_stamp, &token, "y"),
            "xy",
        ),
        (
            "empty last part",
            line(STAMP, &token, "only") + &line(STAMP, &token, ""),
            "only",
        ),
    ] {
        let got = single(true, None, &text, "stdout").unwrap().unwrap();
        assert_eq!(
            (got.line.as_str(), got.task.as_str(), got.ts.as_str()),
            (want, TASK_A, STAMP),
            "{name}"
        );
        assert!(
            !got.line.contains("s3cr3t") && !got.line.contains("API_TOKEN"),
            "{name}"
        );
    }
}

/// Go: `TestServiceLineParser_OtherTaskAfterPartial`
#[test]
fn service_line_parser_other_task_after_partial() {
    let token_a = details(TASK_A, NODE, &["API_TOKEN=s3cr3t-value"]);
    let token_b = details(TASK_B, NODE, &["API_TOKEN=s3cr3t-value"]);
    let later = "2026-03-01T10:00:01.000000000Z";
    let text = line(STAMP, &token_a, "partA1")
        + &line(STAMP, &token_a, "partA2")
        + &line(later, &token_b, "lineB");
    let lines = service_line_parser(true, None)(&text, "stdout").unwrap();
    let attributed = |ts: &str, text: &str, task: &str| LogLine {
        ts: ts.to_owned(),
        stream: "stdout".to_owned(),
        line: text.to_owned(),
        task: task.to_owned(),
        node: NODE.to_owned(),
        ..LogLine::default()
    };
    assert_eq!(
        lines,
        [
            attributed(STAMP, "partA1partA2", TASK_A),
            attributed(later, "lineB", TASK_B),
        ]
    );
}

/// Go: `TestServiceLineParser_OtherTaskOutsideUntil`
#[test]
fn service_line_parser_other_task_outside_until() {
    let until: Timestamp = "2026-03-01T10:00:00Z".parse().unwrap();
    let text = line(STAMP, &details(TASK_A, NODE, &[]), "in")
        + &line(
            "2026-03-01T10:00:05.000000000Z",
            &details(TASK_B, NODE, &[]),
            "late",
        );
    let lines = service_line_parser(false, Some(until))(&text, "stdout").unwrap();
    let texts: Vec<&str> = lines.iter().map(|line| line.line.as_str()).collect();
    assert_eq!(texts, ["in"]);
}

/// Go: `TestServiceLineParser_ApplicationTextMentioningTheKey`
#[test]
fn service_line_parser_application_text_mentioning_the_key() {
    let token = details(TASK_A, NODE, &[]);
    for message in [
        "labels: com.docker.swarm.task.id=abc com.docker.swarm.node.id=def".to_owned(),
        "com.docker.swarm.task.id=".to_owned(),
        format!("filter {STAMP} not=a,list com.docker.swarm.task.id=x%zz y"),
    ] {
        let got = single(false, None, &line(STAMP, &token, &message), "stdout")
            .unwrap()
            .unwrap();
        assert_eq!(got.line, message);
    }
}

/// Go: `TestServiceLineParser_TrailingTokenFailsClosed`
#[test]
fn service_line_parser_trailing_token_fails_closed() {
    let token = details(TASK_A, NODE, &["API_TOKEN=s3cr3t-value"]);
    let text = line(STAMP, &token, "part1") + STAMP + " " + &token;
    let error = service_line_parser(true, None)(&text, "stdout").unwrap_err();
    assert_eq!(error.to_string(), SERVICE_LOG_FRAMING);
}

/// Go: `TestStreamServiceLogs_MultiplexedFailureEndsQuietStream`
#[tokio::test]
async fn stream_service_logs_multiplexed_failure_ends_quiet_stream() {
    let good = format!("{}\n", line(STAMP, &details(TASK_B, NODE, &[]), "before"));
    let source = Source::new(Body::ThenQuiet(mux(&[(2, &good), (1, "garbage\n")])), true);
    let mut collected = Collected::default();
    let options = ServiceLogOptions {
        follow: true,
        ..ServiceLogOptions::default()
    };
    let outcome = tokio::time::timeout(
        Duration::from_secs(5),
        run(
            &CallContext::new(),
            &source,
            &StaticResolver::new(),
            &options,
            &mut collected,
        ),
    )
    .await
    .expect("the stream ends on the framing error");
    assert_eq!(text_of(&outcome), SERVICE_LOG_FRAMING);
    assert!(collected.texts().iter().all(|text| text == "before"));
}

/// Go: `TestStreamServiceLogs_LinesAtDeadlineStillAttributed`
#[tokio::test]
async fn stream_service_logs_lines_at_deadline_still_attributed() {
    let good = format!(
        "{}\n",
        line(STAMP, &details(TASK_A, NODE, &[]), "in window")
    );
    let source = Source::new(Body::AfterDeadline(good.into_bytes()), false);
    let resolver = StaticResolver {
        needs_live_context: true,
        ..StaticResolver::new()
    };
    let options = ServiceLogOptions {
        follow: true,
        until: Some(until_window()),
        ..ServiceLogOptions::default()
    };
    let mut collected = Collected::default();
    run(
        &CallContext::new(),
        &source,
        &resolver,
        &options,
        &mut collected,
    )
    .await
    .unwrap();
    let lines = collected.all();
    assert_eq!(lines.len(), 1);
    assert_eq!(
        (lines[0].slot, lines[0].node.as_str()),
        (1, "worker-1.example")
    );
}

/// The engine's routes of a service, its task and its node, and its log stream held open.
fn engine_routes(logs: Reply) -> Vec<(String, Reply)> {
    vec![
        (
            format!("/tasks/{TASK_A}"),
            Reply::ok(&format!(
                r#"{{"ID": "{TASK_A}", "Slot": 1, "NodeID": "{NODE}"}}"#
            )),
        ),
        (
            format!("/nodes/{NODE}"),
            Reply::ok(&format!(
                r#"{{"ID": "{NODE}", "Description": {{"Hostname": "manager-1"}}}}"#
            )),
        ),
        (format!("/services/{SERVICE}/logs"), logs),
    ]
}

fn engine_with(routes: &[(String, Reply)]) -> Engine {
    let routes: Vec<(&str, Reply)> = routes
        .iter()
        .map(|(path, reply)| (path.as_str(), reply.clone()))
        .collect();
    Engine::start(&routes)
}

/// Go: `TestStreamServiceLogs_ThroughTheEngine`: the query (timestamps and details always, no
/// `until`), the line attributed through the engine, and the stream ended at `until` without an
/// error.
#[tokio::test]
async fn stream_service_logs_through_the_engine() {
    let body = format!(
        "{}\n",
        line(
            &GoTime::utc(now()).rfc3339_nano(),
            &details(TASK_A, NODE, &[]),
            "hello"
        )
    );
    let engine = engine_with(&engine_routes(held_reply(
        "application/vnd.docker.raw-stream",
        body.as_bytes(),
    )));
    let options = ServiceLogOptions {
        tail: "7".to_owned(),
        since: "1700000000".to_owned(),
        follow: true,
        until: Some(now() + jiff::SignedDuration::from_millis(100)),
        ..ServiceLogOptions::default()
    };
    let mut lines = Vec::new();
    engine
        .client()
        .stream_service_logs(
            &engine.cx(),
            SERVICE,
            &options,
            &ServiceLogInfo {
                readable: true,
                ..ServiceLogInfo::default()
            },
            |batch: Vec<LogLine>| {
                lines.extend(batch);
                std::future::ready(Ok::<(), Infallible>(()))
            },
        )
        .await
        .unwrap();
    assert_eq!(lines.len(), 1, "{lines:?}");
    assert_eq!(
        (
            lines[0].line.as_str(),
            lines[0].slot,
            lines[0].node.as_str(),
            lines[0].ts.as_str()
        ),
        ("hello", 1, "manager-1", "")
    );
    let logs: Vec<String> = engine
        .sent()
        .into_iter()
        .filter(|sent| sent.contains("/logs"))
        .collect();
    assert_eq!(
        logs,
        [format!(
            "GET /v1.47/services/{SERVICE}/logs?details=1&follow=1&since=1700000000&stderr=1\
             &stdout=1&tail=7&timestamps=1"
        )]
    );
}

/// Go: `TestStreamServiceLogs_CancelledReturnsContextError` (`streamend_internal_test.go`)
#[tokio::test]
async fn stream_service_logs_cancelled_returns_context_error() {
    let body = format!(
        "{}\n",
        line(
            &GoTime::utc(now()).rfc3339_nano(),
            &details(TASK_A, NODE, &[]),
            "hello"
        )
    );
    let engine = engine_with(&engine_routes(held_reply(
        "application/vnd.docker.raw-stream",
        body.as_bytes(),
    )));
    let cx = engine.cx();
    let options = ServiceLogOptions {
        follow: true,
        ..ServiceLogOptions::default()
    };
    let outcome = engine
        .client()
        .stream_service_logs(
            &cx,
            SERVICE,
            &options,
            &ServiceLogInfo {
                readable: true,
                ..ServiceLogInfo::default()
            },
            |_: Vec<LogLine>| {
                cx.cancel();
                std::future::ready(Ok::<(), Infallible>(()))
            },
        )
        .await;
    assert_eq!(
        kind_of(&outcome),
        Some(ErrorKind::Cancelled),
        "{}",
        text_of(&outcome)
    );
}

/// Go: `TestWirePin_ServiceLogs`. moby v0.6.2 sends no `tail` for `all` (finding 35); `until` is
/// never sent.
#[tokio::test]
async fn wire_pin_service_logs() {
    for (name, options, want) in [
        (
            "tail all",
            ServiceLogOptions {
                tail: "all".to_owned(),
                ..ServiceLogOptions::default()
            },
            "details=1&stderr=1&stdout=1&timestamps=1",
        ),
        (
            "tail empty is the package default",
            ServiceLogOptions::default(),
            "details=1&stderr=1&stdout=1&tail=100&timestamps=1",
        ),
        (
            "numeric tail, since, until, follow and timestamps shown",
            ServiceLogOptions {
                tail: "7".to_owned(),
                follow: true,
                timestamps: true,
                since: "1767225600".to_owned(),
                until: Some(now() + jiff::SignedDuration::from_hours(1)),
            },
            "details=1&follow=1&since=1767225600&stderr=1&stdout=1&tail=7&timestamps=1",
        ),
        (
            "an RFC 3339 since as moby converts it",
            ServiceLogOptions {
                since: "2026-01-01T00:00:00.5Z".to_owned(),
                ..ServiceLogOptions::default()
            },
            "details=1&since=1767225600.500000000&stderr=1&stdout=1&tail=100&timestamps=1",
        ),
    ] {
        let engine = engine_with(&engine_routes(crate::logstream::tests::stream_reply(
            "application/vnd.docker.raw-stream",
            b"",
        )));
        engine
            .client()
            .stream_service_logs(
                &engine.cx(),
                SERVICE,
                &options,
                &ServiceLogInfo::default(),
                |_: Vec<LogLine>| std::future::ready(Ok::<(), Infallible>(())),
            )
            .await
            .unwrap();
        assert_eq!(
            engine.sent(),
            [format!("GET /v1.47/services/{SERVICE}/logs?{want}")],
            "{name}"
        );
    }
}

/// moby refuses a `since` it cannot read before sending anything, under Go's prefix.
#[tokio::test]
async fn an_unreadable_since_is_refused_before_sending() {
    let engine = Engine::start(&[]);
    let options = ServiceLogOptions {
        since: "yesterday".to_owned(),
        ..ServiceLogOptions::default()
    };
    let outcome = engine
        .client()
        .stream_service_logs(
            &engine.cx(),
            SERVICE,
            &options,
            &ServiceLogInfo::default(),
            |_: Vec<LogLine>| std::future::ready(Ok::<(), Infallible>(())),
        )
        .await;
    assert_eq!(
        text_of(&outcome),
        format!(
            "service logs \"{SERVICE}\": invalid value for \"since\": failed to parse value as \
             time or duration: \"yesterday\""
        )
    );
    assert!(engine.sent().is_empty());
}
