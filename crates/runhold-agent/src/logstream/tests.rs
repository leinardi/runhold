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

//! Go: `internal/agent/logstream/logstream_test.go` and `agentlogs_test.go`.

use std::sync::{Arc, Mutex};

use futures_util::future::BoxFuture;
use jiff::Timestamp;
use runhold_docker::{
    CallContext, ErrorKind, LogDriver, LogStreamOptions, ServiceLogInfo, ServiceLogOptions,
};
use runhold_protocol::wire::{ErrorCode, LogsChunkPayload, LogsEndPayload, Message};
use tokio::sync::watch;

use super::{Chunks, LogSource, LogStreams};
use crate::engine::Failure;
use crate::logger::{MAX_LINE_BYTES, Ring};
use crate::outbound::Outbound;
use crate::test_support::wait_for;

/// Go's `errSimulatedStreamFailure`.
const STREAM_FAILURE: &str = "read tcp: connection reset by peer";

/// Go's `mockLogStreamer`: a read blocks until [`FakeSource::complete`], [`FakeSource::fail`]
/// or its context ends.
struct FakeSource {
    state: Mutex<Seen>,
    ended: watch::Sender<Option<Result<(), Failure>>>,
    driver: LogDriver,
    service_info: Result<ServiceLogInfo, Failure>,
}

#[derive(Default)]
struct Seen {
    called: bool,
    service_called: bool,
    service_options: Option<ServiceLogOptions>,
}

impl Default for FakeSource {
    fn default() -> Self {
        Self {
            state: Mutex::default(),
            ended: watch::Sender::new(None),
            driver: LogDriver {
                driver: String::new(),
                readable: true,
            },
            service_info: Ok(ServiceLogInfo {
                readable: true,
                multiplexed: true,
                ..ServiceLogInfo::default()
            }),
        }
    }
}

impl FakeSource {
    fn seen<T>(&self, read: impl FnOnce(&Seen) -> T) -> T {
        read(&self.state.lock().expect("lock"))
    }

    fn complete(&self) {
        self.ended.send_replace(Some(Ok(())));
    }

    fn fail(&self, failure: Failure) {
        self.ended.send_replace(Some(Err(failure)));
    }

    /// The read's outcome: the one given, or the context's own error.
    async fn block(&self, cx: &CallContext, cancelled: &str) -> Result<(), Failure> {
        let mut ended = self.ended.subscribe();
        tokio::select! {
            why = cx.done() => Err(Failure::new(ErrorKind::Cancelled, format!("{cancelled}{why}"))),
            outcome = ended.wait_for(Option::is_some) => {
                outcome.expect("the fake lives").clone().expect("an outcome")
            }
        }
    }
}

impl LogSource for FakeSource {
    fn container_log_driver<'call>(
        &'call self,
        _cx: &'call CallContext,
        _container_id: &'call str,
    ) -> BoxFuture<'call, Result<LogDriver, Failure>> {
        Box::pin(async move { Ok(self.driver.clone()) })
    }

    fn stream_container_logs<'call>(
        &'call self,
        cx: &'call CallContext,
        _container_id: &'call str,
        _options: &'call LogStreamOptions,
        _chunks: &'call Chunks,
    ) -> BoxFuture<'call, Result<(), Failure>> {
        Box::pin(async move {
            self.state.lock().expect("lock").called = true;
            self.block(cx, "").await
        })
    }

    fn service_log_target<'call>(
        &'call self,
        _cx: &'call CallContext,
        _service_id: &'call str,
    ) -> BoxFuture<'call, Result<ServiceLogInfo, Failure>> {
        Box::pin(async move { self.service_info.clone() })
    }

    fn stream_service_logs<'call>(
        &'call self,
        cx: &'call CallContext,
        _service_id: &'call str,
        options: &'call ServiceLogOptions,
        _info: &'call ServiceLogInfo,
        _chunks: &'call Chunks,
    ) -> BoxFuture<'call, Result<(), Failure>> {
        Box::pin(async move {
            {
                let mut seen = self.state.lock().expect("lock");
                seen.service_called = true;
                seen.service_options = Some(options.clone());
            }
            self.block(cx, "service logs: ").await
        })
    }
}

/// The frames a stream sent.
#[derive(Clone)]
struct Frames(Arc<Mutex<Vec<Message>>>);

impl Frames {
    fn ends(&self) -> Vec<LogsEndPayload> {
        self.0
            .lock()
            .expect("lock")
            .iter()
            .filter_map(|message| {
                if let Message::LogsEnd(end) = message {
                    Some(end.clone())
                } else {
                    None
                }
            })
            .collect()
    }

    fn chunks(&self) -> Vec<LogsChunkPayload> {
        self.0
            .lock()
            .expect("lock")
            .iter()
            .filter_map(|message| {
                if let Message::LogsChunk(chunk) = message {
                    Some(chunk.clone())
                } else {
                    None
                }
            })
            .collect()
    }

    fn lines(&self) -> Vec<String> {
        self.chunks()
            .into_iter()
            .flat_map(|chunk| chunk.lines.unwrap_or_default())
            .map(|line| line.line)
            .collect()
    }

    /// The one end frame, once it came.
    async fn end(&self) -> LogsEndPayload {
        wait_for("the end frame", || !self.ends().is_empty()).await;
        let ends = self.ends();
        assert_eq!(
            ends.len(),
            1,
            "the stream ended {} times, want once",
            ends.len()
        );
        ends[0].clone()
    }
}

fn recorder() -> (Outbound, Frames) {
    let (outbound, sent) = Outbound::recording(None);
    (outbound, Frames(sent))
}

fn streams(source: &Arc<FakeSource>) -> LogStreams {
    LogStreams::new(Arc::clone(source) as Arc<dyn LogSource>)
}

fn assert_end(end: &LogsEndPayload, reason: &str, code: &ErrorCode) {
    assert_eq!((end.reason.as_str(), &end.code), (reason, code), "{end:?}");
}

/// Starts a container stream and waits for its read.
async fn start(source: &Arc<FakeSource>, stream_id: &str) -> (LogStreams, Frames) {
    let streams = streams(source);
    let (outbound, frames) = recorder();
    streams.start(
        &CallContext::new(),
        stream_id,
        "container-1",
        LogStreamOptions::default(),
        outbound,
    );
    wait_for("the stream to start", || source.seen(|seen| seen.called)).await;
    (streams, frames)
}

/// Go's `startService`: a service stream, once its read began.
async fn start_service(
    source: &Arc<FakeSource>,
    stream_id: &str,
    options: ServiceLogOptions,
) -> (LogStreams, Frames) {
    let streams = streams(source);
    let (outbound, frames) = recorder();
    streams.start_service(
        &CallContext::new(),
        stream_id,
        "service-1",
        options,
        outbound,
    );
    wait_for("the service stream to start", || {
        source.seen(|seen| seen.service_called)
    })
    .await;
    (streams, frames)
}

/// Go: `TestManager_Stop_SendsStoppedEnd`
#[tokio::test]
async fn manager_stop_sends_stopped_end() {
    let source = Arc::new(FakeSource::default());
    let (streams, frames) = start(&source, "stream-1").await;
    streams.stop("stream-1");
    assert_end(&frames.end().await, "stopped", &ErrorCode::default());
}

/// Go: `TestManager_NaturalEnd_SendsEOFEnd`
#[tokio::test]
async fn manager_natural_end_sends_eof_end() {
    let source = Arc::new(FakeSource::default());
    let (_streams, frames) = start(&source, "stream-2").await;
    source.complete();
    assert_end(&frames.end().await, "eof", &ErrorCode::default());
}

/// Go: `TestManager_StreamError_SendsErrorEnd`
#[tokio::test]
async fn manager_stream_error_sends_error_end() {
    let source = Arc::new(FakeSource::default());
    let (_streams, frames) = start(&source, "stream-error").await;
    source.fail(Failure::other(STREAM_FAILURE));
    let end = frames.end().await;
    assert_end(&end, "error", &ErrorCode::Internal);
    assert_eq!(end.message, STREAM_FAILURE, "the underlying stream error");
}

/// Go: `TestManager_StopAll_CancelsAllStreams`, with both streams on one manager.
#[tokio::test]
async fn manager_stop_all_cancels_all_streams() {
    let source = Arc::new(FakeSource::default());
    let streams = streams(&source);
    let (first_out, first) = recorder();
    let (second_out, second) = recorder();
    let cx = CallContext::new();
    streams.start(&cx, "s1", "c1", LogStreamOptions::default(), first_out);
    streams.start(&cx, "s2", "c2", LogStreamOptions::default(), second_out);
    wait_for("both streams to be registered and reading", || {
        source.seen(|seen| seen.called) && streams.streams().len() == 2
    })
    .await;
    streams.stop_all();
    assert_end(&first.end().await, "stopped", &ErrorCode::default());
    assert_end(&second.end().await, "stopped", &ErrorCode::default());
    wait_for("both entries to go", || streams.streams().is_empty()).await;
}

/// Go: `TestManager_UnsupportedDriver_EndsWithoutStreaming`
#[tokio::test]
async fn manager_unsupported_driver_ends_without_streaming() {
    let source = Arc::new(FakeSource {
        driver: LogDriver {
            driver: "none".to_owned(),
            readable: false,
        },
        ..FakeSource::default()
    });
    let streams = streams(&source);
    let (outbound, frames) = recorder();
    streams.start(
        &CallContext::new(),
        "stream-unsupported",
        "container-unsupported",
        LogStreamOptions::default(),
        outbound,
    );
    let end = frames.end().await;
    assert_end(&end, "unsupported", &ErrorCode::LogDriverUnsupported);
    assert_eq!(
        end.message,
        "logging driver \"none\" does not support reading logs back"
    );
    assert!(
        !source.seen(|seen| seen.called),
        "an unreadable driver was read"
    );
}

/// A driver the pre-check passed but the daemon refused to read ends `unsupported` in the
/// daemon's words, not `error`.
#[tokio::test]
async fn manager_container_read_refused_by_driver() {
    let source = Arc::new(FakeSource::default());
    let daemon = "configured logging driver does not support reading";
    source.fail(Failure::new(ErrorKind::LogDriverUnsupported, daemon));
    let streams = streams(&source);
    let (outbound, frames) = recorder();
    streams.start(
        &CallContext::new(),
        "stream-refused",
        "container-refused",
        LogStreamOptions::default(),
        outbound,
    );
    let end = frames.end().await;
    assert_end(&end, "unsupported", &ErrorCode::LogDriverUnsupported);
    assert_eq!(end.message, daemon, "the daemon's own text");
}

/// Go: `TestManager_Stop_Noop_UnknownStream`
#[tokio::test]
async fn manager_stop_noop_unknown_stream() {
    streams(&Arc::new(FakeSource::default())).stop("nonexistent-stream");
}

/// Go: `TestManager_Service_NaturalEndIsEOF`
#[tokio::test]
async fn manager_service_natural_end_is_eof() {
    let source = Arc::new(FakeSource::default());
    let options = ServiceLogOptions {
        tail: "5".to_owned(),
        follow: true,
        ..ServiceLogOptions::default()
    };
    let (_streams, frames) = start_service(&source, "svc-eof", options.clone()).await;
    source.complete();
    assert_end(&frames.end().await, "eof", &ErrorCode::default());
    assert_eq!(
        source.seen(|seen| seen.service_options.clone()),
        Some(options)
    );
    assert!(
        !source.seen(|seen| seen.called),
        "a service stream read a container's logs"
    );
}

/// Go: `TestManager_Service_UntilDeadlineIsEOF`
#[tokio::test]
async fn manager_service_until_deadline_is_eof() {
    let until: Timestamp = "2026-11-16T10:01:00Z".parse().expect("a timestamp");
    let source = Arc::new(FakeSource::default());
    let options = ServiceLogOptions {
        follow: true,
        until: Some(until),
        ..ServiceLogOptions::default()
    };
    let (_streams, frames) = start_service(&source, "svc-until", options).await;
    source.complete();
    assert_end(&frames.end().await, "eof", &ErrorCode::default());
    assert_eq!(
        source.seen(|seen| seen
            .service_options
            .as_ref()
            .and_then(|options| options.until)),
        Some(until),
        "until handed to the streamer"
    );
}

/// Go: `TestManager_Service_StreamErrorIsError`
#[tokio::test]
async fn manager_service_stream_error_is_error() {
    let source = Arc::new(FakeSource::default());
    let (_streams, frames) =
        start_service(&source, "svc-error", ServiceLogOptions::default()).await;
    source.fail(Failure::other(STREAM_FAILURE));
    let end = frames.end().await;
    assert_end(&end, "error", &ErrorCode::Internal);
    assert_eq!(
        end.message,
        format!("stream service logs: {STREAM_FAILURE}")
    );
}

/// Go: `TestManager_Service_StopIsStopped`
#[tokio::test]
async fn manager_service_stop_is_stopped() {
    let source = Arc::new(FakeSource::default());
    let options = ServiceLogOptions {
        follow: true,
        ..ServiceLogOptions::default()
    };
    let (streams, frames) = start_service(&source, "svc-stop", options).await;
    streams.stop("svc-stop");
    assert_end(&frames.end().await, "stopped", &ErrorCode::default());
}

/// Starts a service stream that is expected to end before any read.
async fn service_end(source: FakeSource, stream_id: &str) -> (LogsEndPayload, Arc<FakeSource>) {
    let source = Arc::new(source);
    let (outbound, frames) = recorder();
    streams(&source).start_service(
        &CallContext::new(),
        stream_id,
        "service-1",
        ServiceLogOptions::default(),
        outbound,
    );
    (frames.end().await, source)
}

/// Go: `TestManager_Service_UnreadableDriverBeforeStream`
#[tokio::test]
async fn manager_service_unreadable_driver_before_stream() {
    let (end, source) = service_end(
        FakeSource {
            service_info: Ok(ServiceLogInfo {
                driver: "none".to_owned(),
                ..ServiceLogInfo::default()
            }),
            ..FakeSource::default()
        },
        "svc-driver",
    )
    .await;
    assert_end(&end, "unsupported", &ErrorCode::LogDriverUnsupported);
    assert_eq!(
        end.message,
        "logging driver \"none\" does not support reading logs back"
    );
    assert!(
        !source.seen(|seen| seen.service_called),
        "an unreadable driver was read"
    );
}

/// Go: `TestManager_Service_UnreadableDriverMidStream`
#[tokio::test]
async fn manager_service_unreadable_driver_mid_stream() {
    let source = Arc::new(FakeSource::default());
    let options = ServiceLogOptions {
        follow: true,
        ..ServiceLogOptions::default()
    };
    let (_streams, frames) = start_service(&source, "svc-driver-mid", options).await;
    let daemon = "configured logging driver does not support reading";
    source.fail(Failure::new(ErrorKind::LogDriverUnsupported, daemon));
    let end = frames.end().await;
    assert_end(&end, "unsupported", &ErrorCode::LogDriverUnsupported);
    assert_eq!(end.message, daemon, "the daemon's own text");
}

/// Go: `TestManager_Service_NoContainerSpec`
#[tokio::test]
async fn manager_service_no_container_spec() {
    let (end, source) = service_end(
        FakeSource {
            service_info: Err(Failure::new(
                ErrorKind::ServiceLogsUnsupported,
                "service has no container, so it has no logs to read",
            )),
            ..FakeSource::default()
        },
        "svc-spec",
    )
    .await;
    assert_end(&end, "unsupported", &ErrorCode::ServiceLogsUnsupported);
    assert!(
        !source.seen(|seen| seen.service_called),
        "a service with no container was read"
    );
}

/// Go: `TestManager_Service_TargetLookupFailureIsError`
#[tokio::test]
async fn manager_service_target_lookup_failure_is_error() {
    let (end, _) = service_end(
        FakeSource {
            service_info: Err(Failure::other(STREAM_FAILURE)),
            ..FakeSource::default()
        },
        "svc-lookup",
    )
    .await;
    assert_end(&end, "error", &ErrorCode::Internal);
    assert_eq!(end.message, format!("service log target: {STREAM_FAILURE}"));
}

fn clock() -> Arc<dyn clock::Clock> {
    Arc::new(|| {
        "2026-11-16T10:00:00Z"
            .parse::<Timestamp>()
            .expect("a timestamp")
    })
}

/// Go's `ringWith`.
fn ring_with(lines: &[&str], max_subscribers: usize) -> Ring {
    let ring =
        Ring::with_max_subscribers(crate::logger::DEFAULT_RING_BYTES, max_subscribers, clock());
    for line in lines {
        ring.append(line);
    }
    ring
}

/// Go's `requireFreeSubscriberSlots`: every reader a stream held was released.
async fn require_free_reader_slots(ring: &Ring, slots: usize) {
    wait_for("the ring's reader slots to be released", || {
        let held: Vec<_> = (0..slots).map_while(|_| ring.subscribe().ok()).collect();
        held.len() == slots
    })
    .await;
}

fn agent_streams() -> LogStreams {
    streams(&Arc::new(FakeSource::default()))
}

/// Go: `TestStartAgentLogs_SnapshotThenEOF`, the line as the wire carries it.
#[tokio::test]
async fn start_agent_logs_snapshot_then_eof() {
    let ring = ring_with(&["one", "two", "three"], 4);
    let (outbound, frames) = recorder();
    agent_streams()
        .start_agent_logs(&CallContext::new(), "s1", Some(&ring), 2, false, outbound)
        .await;
    assert_end(&frames.end().await, "eof", &ErrorCode::default());
    assert_eq!(frames.lines(), ["two", "three"]);
    let line = &frames.chunks()[0].lines.clone().expect("lines")[0];
    assert_eq!(
        (line.ts.as_str(), line.stream.as_str()),
        ("2026-11-16T10:00:00Z", "stdout")
    );
}

/// Go: `TestStartAgentLogs_FollowsUntilStoppedAndReleases`
#[tokio::test]
async fn start_agent_logs_follows_until_stopped_and_releases() {
    let ring = ring_with(&["before"], 4);
    let (outbound, frames) = recorder();
    let streams = agent_streams();
    streams
        .start_agent_logs(&CallContext::new(), "s1", Some(&ring), 0, true, outbound)
        .await;
    wait_for("the snapshot", || frames.lines().len() == 1).await;
    ring.append("after");
    wait_for("the followed line", || frames.lines().len() == 2).await;
    streams.stop("s1");
    assert_end(&frames.end().await, "stopped", &ErrorCode::default());
    require_free_reader_slots(&ring, 4).await;
}

/// Go: `TestStartAgentLogs_StopAllEndsEveryStreamOnDisconnect`
#[tokio::test]
async fn start_agent_logs_stop_all_ends_every_stream_on_disconnect() {
    let ring = ring_with(&["line"], 4);
    let streams = agent_streams();
    let (first_out, first) = recorder();
    let (second_out, second) = recorder();
    let cx = CallContext::new();
    streams
        .start_agent_logs(&cx, "s1", Some(&ring), 0, true, first_out)
        .await;
    streams
        .start_agent_logs(&cx, "s2", Some(&ring), 0, true, second_out)
        .await;
    streams.stop_all();
    for frames in [first, second] {
        assert_end(&frames.end().await, "stopped", &ErrorCode::default());
    }
    require_free_reader_slots(&ring, 4).await;
}

/// Go: `TestStartAgentLogs_SlowReaderEndsWithOverflow`: a controller that stops reading must not
/// block the logger; the reader is dropped and the stream says why.
#[tokio::test]
async fn start_agent_logs_slow_reader_ends_with_overflow() {
    let ring = ring_with(&["first"], 4);
    let (gate, opened) = watch::channel(false);
    let sent = Arc::new(Mutex::new(Vec::new()));
    let outbound = {
        let sent = Arc::clone(&sent);
        Outbound::new(move |message| {
            let (sent, mut opened) = (Arc::clone(&sent), opened.clone());
            Box::pin(async move {
                if matches!(message, Message::LogsChunk(_)) {
                    let _ = opened.wait_for(|open| *open).await;
                }
                sent.lock().expect("lock").push(message);
                Ok(())
            })
        })
    };
    agent_streams()
        .start_agent_logs(&CallContext::new(), "s1", Some(&ring), 0, true, outbound)
        .await;
    for line in 0..1000 {
        ring.append(&format!("burst {line}"));
    }
    gate.send_replace(true);
    let frames = Frames(sent);
    assert_end(&frames.end().await, "overflow", &ErrorCode::default());
    require_free_reader_slots(&ring, 4).await;
}

/// Go: `TestStartAgentLogs_RefusesPastTheRingsReaderCap`, the refusal sent before the start
/// returns.
#[tokio::test]
async fn start_agent_logs_refuses_past_the_rings_reader_cap() {
    let ring = ring_with(&["line"], 1);
    let streams = agent_streams();
    let cx = CallContext::new();
    let (held_out, held) = recorder();
    streams
        .start_agent_logs(&cx, "s1", Some(&ring), 0, true, held_out)
        .await;
    let (refused_out, refused) = recorder();
    streams
        .start_agent_logs(&cx, "s2", Some(&ring), 0, true, refused_out)
        .await;
    let ends = refused.ends();
    assert_eq!(ends.len(), 1, "refused at once");
    assert_eq!(
        (
            ends[0].reason.as_str(),
            &ends[0].code,
            ends[0].message.as_str()
        ),
        (
            "refused",
            &ErrorCode::TooManyStreams,
            "this agent already serves as many log readers as it allows"
        )
    );
    assert!(refused.lines().is_empty(), "a refused stream sent lines");
    streams.stop("s1");
    held.end().await;
}

/// Go: `TestStartAgentLogs_SplitsALargeSnapshot`
#[tokio::test]
async fn start_agent_logs_splits_a_large_snapshot() {
    let long = "x".repeat(MAX_LINE_BYTES);
    let ring = ring_with(&[], 4);
    for _ in 0..100 {
        ring.append(&long);
    }
    let (outbound, frames) = recorder();
    agent_streams()
        .start_agent_logs(&CallContext::new(), "s1", Some(&ring), 0, false, outbound)
        .await;
    frames.end().await;
    let chunks = frames.chunks();
    assert!(
        chunks.len() >= 2,
        "the snapshot sent as {} chunk(s)",
        chunks.len()
    );
    let mut total = 0;
    for chunk in chunks {
        let lines = chunk.lines.unwrap_or_default();
        let size: usize = lines.iter().map(|line| line.line.len()).sum();
        assert!(size <= 256 << 10, "a chunk carries {size} bytes of text");
        total += lines.len();
    }
    assert_eq!(total, 100);
}

/// Go: `TestStartAgentLogs_StopFreesTheReaderSlotAtOnce`
#[tokio::test]
async fn start_agent_logs_stop_frees_the_reader_slot_at_once() {
    let ring = ring_with(&["line"], 1);
    let streams = agent_streams();
    let (outbound, frames) = recorder();
    streams
        .start_agent_logs(&CallContext::new(), "s1", Some(&ring), 0, true, outbound)
        .await;
    streams.stop("s1");
    let subscription = ring
        .subscribe()
        .expect("a reader slot right after the stop");
    subscription.cancel();
    assert_end(&frames.end().await, "stopped", &ErrorCode::default());
}

/// An agent without a ring refuses its own log, as Go's does with a nil ring.
#[tokio::test]
async fn start_agent_logs_without_a_ring_refuses() {
    let (outbound, frames) = recorder();
    agent_streams()
        .start_agent_logs(&CallContext::new(), "s1", None, 0, true, outbound)
        .await;
    let ends = frames.ends();
    assert_eq!(ends.len(), 1);
    assert_end(&ends[0], "error", &ErrorCode::Internal);
    assert_eq!(ends[0].message, "this agent does not retain its logs");
}
