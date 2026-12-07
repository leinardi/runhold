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

use std::convert::Infallible;
use std::time::Duration;

use docker_client::bollard::errors::Error as BollardError;
use docker_client::test_util::Reply;

use super::*;
use crate::test_support::Engine;

const CONTAINER: &str = "c1c1c1c1c1c1";

/// A multiplexed frame: stream byte, three zeros, the big-endian length, the payload.
pub(crate) fn frame(stream: u8, payload: &[u8]) -> Vec<u8> {
    let mut bytes = vec![stream, 0, 0, 0];
    bytes.extend_from_slice(&u32::try_from(payload.len()).unwrap().to_be_bytes());
    bytes.extend_from_slice(payload);
    bytes
}

/// The head of a `200` stream response of `content_type`, the connection closed after the body.
fn stream_head(content_type: &str) -> Vec<u8> {
    format!("HTTP/1.1 200 OK\r\nContent-Type: {content_type}\r\nConnection: close\r\n\r\n")
        .into_bytes()
}

/// A `200` stream response with `body`, the connection closed after it.
pub(crate) fn stream_reply(content_type: &str, body: &[u8]) -> Reply {
    let mut bytes = stream_head(content_type);
    bytes.extend_from_slice(body);
    Reply::Raw(bytes)
}

/// The same, the connection then held open: a followed stream gone quiet.
pub(crate) fn held_reply(content_type: &str, body: &[u8]) -> Reply {
    let mut bytes = stream_head(content_type);
    bytes.extend_from_slice(body);
    Reply::Held(bytes)
}

pub(crate) const MULTIPLEXED: &str = "application/vnd.docker.multiplexed-stream";
const RAW: &str = "application/vnd.docker.raw-stream";

/// An engine answering the container's inspect, a TTY one when `tty`, and its log with `logs`.
fn logs_engine(tty: bool, logs: Reply) -> Engine {
    Engine::start(&[
        (
            &format!("/containers/{CONTAINER}/json"),
            Reply::ok(&format!(
                r#"{{"Id":"{CONTAINER}","Config":{{"Tty":{tty}}}}}"#
            )),
        ),
        (&format!("/containers/{CONTAINER}/logs"), logs),
    ])
}

/// Every line a container's log stream delivered, as `(stream, line)`, and how it ended.
async fn container_lines(
    engine: &Engine,
) -> (
    Vec<(String, String)>,
    Result<(), LogStreamError<Infallible>>,
) {
    let mut lines = Vec::new();
    let outcome = engine
        .client()
        .stream_container_logs(
            &engine.cx(),
            CONTAINER,
            &LogStreamOptions::default(),
            |batch: Vec<LogLine>| {
                lines.extend(batch.into_iter().map(|line| (line.stream, line.line)));
                std::future::ready(Ok::<(), Infallible>(()))
            },
        )
        .await;
    (lines, outcome)
}

/// A receiver holding `items`, its sender gone.
fn items_of(items: Vec<LogItem>) -> mpsc::Receiver<LogItem> {
    let (sender, receiver) = mpsc::channel(items.len().max(1));
    for item in items {
        sender.try_send(item).unwrap();
    }
    receiver
}

fn container_parser(timestamps: bool) -> impl Fn(&str, &str) -> Result<Vec<LogLine>, Error> {
    move |text: &str, stream: &str| Ok(vec![container_line(text, stream, timestamps)])
}

/// Every batch `deliver_lines` hands over, and how it ended.
async fn deliver(
    cx: &CallContext,
    items: mpsc::Receiver<LogItem>,
) -> (Vec<Vec<LogLine>>, Result<(), LogStreamError<Infallible>>) {
    let mut batches = Vec::new();
    let parse = container_parser(false);
    let outcome = deliver_lines(cx, items, &parse, |lines| {
        batches.push(lines);
        std::future::ready(Ok(()))
    })
    .await;
    (batches, outcome)
}

fn stdout(bytes: &[u8]) -> LogItem {
    LogItem::Frame(Frame {
        pipe: Pipe::Stdout,
        bytes: bytes.to_vec().into(),
    })
}

fn stderr(bytes: &[u8]) -> LogItem {
    LogItem::Frame(Frame {
        pipe: Pipe::Stderr,
        bytes: bytes.to_vec().into(),
    })
}

/// Go: `TestDemuxLogs_PropagatesStreamError`: a stream that fails is an error, never a clean end.
#[tokio::test]
async fn demux_logs_propagates_stream_error() {
    let failure = docker_client::Error::from(BollardError::DockerStreamError {
        error: "simulated stream read failure".to_owned(),
    });
    let (_, outcome) = deliver(
        &CallContext::new(),
        items_of(vec![LogItem::End(StreamEnd::Failed(failure))]),
    )
    .await;
    let error = outcome.unwrap_err().to_string();
    assert!(error.contains("simulated stream read failure"), "{error}");
}

/// Go: `TestDemuxLogs_CleanEOFReturnsNilError`
#[tokio::test]
async fn demux_logs_clean_eof_returns_nil_error() {
    let (batches, outcome) = deliver(
        &CallContext::new(),
        items_of(vec![LogItem::End(StreamEnd::Eof)]),
    )
    .await;
    outcome.unwrap();
    assert!(batches.is_empty());
}

/// Go: `TestScanLines_TimestampPrefix`: the timestamp split only when asked, never on a short line.
#[test]
fn scan_lines_timestamp_prefix() {
    const STAMP: &str = "2026-01-01T00:00:00.123456789Z";
    let mut cases = vec![
        (format!("{STAMP} hello"), true, STAMP, "hello".to_owned()),
        (
            "2026-01-01T00:00:00Z ready".to_owned(),
            false,
            "",
            "2026-01-01T00:00:00Z ready".to_owned(),
        ),
        (
            "not-a-time T message".to_owned(),
            true,
            "",
            "not-a-time T message".to_owned(),
        ),
    ];
    for length in [0, 30, 31, 32, 33, 34, 35, 36] {
        let text = "T".repeat(length);
        for timestamps in [true, false] {
            cases.push((text.clone(), timestamps, "", text.clone()));
        }
    }
    for (text, timestamps, ts, line) in cases {
        let mut pipe = Scanner::default();
        let lines = pipe.push(format!("{text}\n").as_bytes());
        assert_eq!(lines.len(), 1, "{text:?}");
        let got = container_line(&lines[0], "stdout", timestamps);
        assert_eq!(
            (got.ts.as_str(), got.line.as_str(), got.stream.as_str()),
            (ts, line.as_str(), "stdout"),
            "{text:?} timestamps={timestamps}"
        );
    }
}

/// Go: `TestDemuxLogs_LinesBeforeSystemErrorAllDelivered`: every line written before the daemon's
/// error frame is delivered, the error after them.
#[tokio::test]
async fn demux_logs_lines_before_system_error_all_delivered() {
    const PER_STREAM: usize = 500;
    let mut body = Vec::new();
    for index in 0..PER_STREAM {
        body.extend(frame(1, format!("out {index}\n").as_bytes()));
        body.extend(frame(2, format!("err {index}\n").as_bytes()));
    }
    body.extend(frame(3, b"Error grabbing logs: boom\n"));
    let engine = logs_engine(false, stream_reply(MULTIPLEXED, &body));
    let mut count = 0;
    let outcome = engine
        .client()
        .stream_container_logs(
            &engine.cx(),
            CONTAINER,
            &LogStreamOptions::default(),
            |lines: Vec<LogLine>| {
                count += lines.len();
                std::future::ready(Ok::<(), Infallible>(()))
            },
        )
        .await;
    let error = outcome.unwrap_err().to_string();
    assert_eq!(
        error,
        "scan stdout: error from daemon in stream: Error grabbing logs: boom\n"
    );
    assert_eq!(count, 2 * PER_STREAM);
}

/// Go: `TestStreamContainerLogs_CancelledReturnsContextError` (`streamend_internal_test.go`)
#[tokio::test]
async fn stream_container_logs_cancelled_returns_context_error() {
    let engine = logs_engine(false, held_reply(MULTIPLEXED, &frame(1, b"hello\n")));
    let cx = engine.cx();
    let options = LogStreamOptions {
        follow: true,
        ..LogStreamOptions::default()
    };
    let outcome = engine
        .client()
        .stream_container_logs(&cx, CONTAINER, &options, |_: Vec<LogLine>| {
            cx.cancel();
            std::future::ready(Ok::<(), Infallible>(()))
        })
        .await;
    let Err(LogStreamError::Docker(error)) = outcome else {
        panic!("want the context's error, got {outcome:?}")
    };
    assert_eq!(error.kind(), ErrorKind::Cancelled);
    assert_eq!(
        error.to_string(),
        "scan stdout: read stream: context canceled"
    );
}

/// Go: `TestEndingStream`: a failure while the context lives is the transport's, after it the
/// context's own, the cancellation's or the deadline's.
#[tokio::test]
async fn ending_stream() {
    let closed = docker_client::Error::from(BollardError::DockerStreamError {
        error: "http: read on closed response body".to_owned(),
    });
    let live = CallContext::new();
    let cancelled = CallContext::new();
    cancelled.cancel();
    let deadline = CallContext::new().with_timeout(Duration::ZERO);
    tokio::time::sleep(Duration::from_millis(1)).await;
    assert!(
        failed_stream(&live, &closed)
            .to_string()
            .contains("http: read on closed response body")
    );
    assert_eq!(
        failed_stream(&cancelled, &closed).kind(),
        ErrorKind::Cancelled
    );
    assert_eq!(
        failed_stream(&cancelled, &closed).to_string(),
        "scan stdout: read stream: context canceled"
    );
    assert_eq!(failed_stream(&deadline, &closed).kind(), ErrorKind::Timeout);
    assert_eq!(
        failed_stream(&deadline, &closed).to_string(),
        "scan stdout: read stream: context deadline exceeded"
    );
}

/// Go: `TestWirePin_ContainerLogs`. moby v0.6.2 sends no `tail` for `all` (finding 35), where
/// Go's pin shows `tail=all` through its recorder's allowance.
#[tokio::test]
async fn wire_pin_container_logs() {
    for (name, options, want) in [
        (
            "tail all",
            LogStreamOptions {
                tail: "all".to_owned(),
                ..LogStreamOptions::default()
            },
            "stderr=1&stdout=1",
        ),
        (
            "tail empty is the package default",
            LogStreamOptions::default(),
            "stderr=1&stdout=1&tail=100",
        ),
        (
            "numeric tail, window, follow and timestamps",
            LogStreamOptions {
                tail: "7".to_owned(),
                follow: true,
                timestamps: true,
                since: "2026-01-01T00:00:00Z".to_owned(),
                until: "2026-01-02T00:00:00Z".to_owned(),
            },
            "follow=1&since=1767225600.000000000&stderr=1&stdout=1&tail=7&timestamps=1\
             &until=1767312000.000000000",
        ),
    ] {
        let engine = logs_engine(false, stream_reply(MULTIPLEXED, b""));
        engine
            .client()
            .stream_container_logs(&engine.cx(), CONTAINER, &options, |_: Vec<LogLine>| {
                std::future::ready(Ok::<(), Infallible>(()))
            })
            .await
            .unwrap();
        assert_eq!(
            engine.sent(),
            [
                format!("GET /v1.47/containers/{CONTAINER}/json"),
                format!("GET /v1.47/containers/{CONTAINER}/logs?{want}")
            ],
            "{name}"
        );
    }
}

/// A `since` or `until` the engine cannot read is refused before anything is sent.
#[tokio::test]
async fn an_unreadable_window_is_refused_before_sending() {
    let engine = Engine::start(&[]);
    let options = LogStreamOptions {
        since: "yesterday".to_owned(),
        ..LogStreamOptions::default()
    };
    let error = engine
        .client()
        .stream_container_logs(&engine.cx(), CONTAINER, &options, |_: Vec<LogLine>| {
            std::future::ready(Ok::<(), Infallible>(()))
        })
        .await
        .unwrap_err();
    assert_eq!(
        error.to_string(),
        format!(
            "container logs \"{CONTAINER}\": invalid value for \"since\": failed to parse value \
             as time or duration: \"yesterday\""
        )
    );
    assert!(engine.sent().is_empty());
}

/// moby's `GetTimestamp` for the forms that reach it: a zoned RFC 3339 time, with or without a
/// fraction, and a Unix timestamp as it is.
#[test]
fn engine_timestamps() {
    for (value, want) in [
        ("", None),
        ("2026-01-01T00:00:00Z", Some("1767225600.000000000")),
        ("2026-01-01T00:00:00.5Z", Some("1767225600.500000000")),
        ("2026-01-01T01:00:00+01:00", Some("1767225600.000000000")),
        ("1767225600", Some("1767225600")),
        ("1767225600.25", Some("1767225600.25")),
    ] {
        assert_eq!(
            engine_timestamp("since", value).unwrap().as_deref(),
            want,
            "{value}"
        );
    }
    assert!(engine_timestamp("until", "1.2.3").is_err());
}

/// Go's `bufio.ScanLines`: a trailing `\r` dropped, the last line kept without its newline.
#[tokio::test]
async fn lines_are_scanned_as_go_scans_them() {
    let (batches, outcome) = deliver(
        &CallContext::new(),
        items_of(vec![
            stdout(b"one\r\ntw"),
            stderr(b"e1\n"),
            stdout(b"o\n\nthree"),
            LogItem::End(StreamEnd::Eof),
        ]),
    )
    .await;
    outcome.unwrap();
    let lines: Vec<(String, String)> = batches
        .concat()
        .into_iter()
        .map(|line| (line.stream, line.line))
        .collect();
    let want = [
        ("stdout", "one"),
        ("stderr", "e1"),
        ("stdout", "two"),
        ("stdout", ""),
        ("stdout", "three"),
    ];
    assert_eq!(
        lines,
        want.map(|(stream, line)| (stream.to_owned(), line.to_owned()))
    );
}

/// A line of 64 KiB or more ends the stream as Go's scanner does, after the lines before it.
#[tokio::test]
async fn a_line_too_long_ends_the_stream() {
    let long = vec![b'x'; MAX_SCAN_TOKEN_SIZE];
    let (batches, outcome) = deliver(
        &CallContext::new(),
        items_of(vec![stdout(b"before\n"), stdout(&long), stdout(b"\n")]),
    )
    .await;
    assert_eq!(
        outcome.unwrap_err().to_string(),
        "scan stdout: bufio.Scanner: token too long"
    );
    assert_eq!(batches.concat().len(), 1);
    // One byte less fits.
    let fits = vec![b'x'; MAX_SCAN_TOKEN_SIZE - 1];
    let (batches, outcome) = deliver(
        &CallContext::new(),
        items_of(vec![
            stdout(&fits),
            stdout(b"\n"),
            LogItem::End(StreamEnd::Eof),
        ]),
    )
    .await;
    outcome.unwrap();
    assert_eq!(batches.concat()[0].line.len(), MAX_SCAN_TOKEN_SIZE - 1);
    // The same in one frame with its newline: the line still fails, after the line before it.
    let mut frame = b"before\n".to_vec();
    frame.extend_from_slice(&long);
    frame.extend_from_slice(b"\nafter\n");
    let (batches, outcome) = deliver(&CallContext::new(), items_of(vec![stdout(&frame)])).await;
    assert_eq!(
        outcome.unwrap_err().to_string(),
        "scan stdout: bufio.Scanner: token too long"
    );
    let lines: Vec<String> = batches.concat().into_iter().map(|line| line.line).collect();
    assert_eq!(lines, ["before"]);
    let mut frame = fits.clone();
    frame.extend_from_slice(b"\n");
    let (batches, outcome) = deliver(
        &CallContext::new(),
        items_of(vec![stdout(&frame), LogItem::End(StreamEnd::Eof)]),
    )
    .await;
    outcome.unwrap();
    assert_eq!(batches.concat()[0].line.len(), MAX_SCAN_TOKEN_SIZE - 1);
}

/// Batches hold at most 100 lines.
#[tokio::test]
async fn batches_hold_at_most_a_hundred_lines() {
    let text = (0..250).fold(String::new(), |mut text, index| {
        text.push_str(&index.to_string());
        text.push('\n');
        text
    });
    let (batches, outcome) = deliver(
        &CallContext::new(),
        items_of(vec![stdout(text.as_bytes()), LogItem::End(StreamEnd::Eof)]),
    )
    .await;
    outcome.unwrap();
    let sizes: Vec<usize> = batches.iter().map(Vec::len).collect();
    assert_eq!(sizes, [100, 100, 50]);
}

/// A quiet stream's partial batch goes out within the flush interval.
#[tokio::test]
async fn a_quiet_stream_is_flushed() {
    let (sender, receiver) = mpsc::channel(4);
    sender.send(stdout(b"quiet\n")).await.unwrap();
    let cx = CallContext::new();
    let stopper = cx.clone();
    // docker-client's reader: the stream stays open until the context ends, then says so.
    let reader = cx.clone();
    tokio::spawn(async move {
        reader.done().await;
        let _ = sender.send(LogItem::End(StreamEnd::Cancelled)).await;
    });
    let parse = container_parser(false);
    let mut seen = Vec::new();
    let outcome = deliver_lines(&cx, receiver, &parse, |lines| {
        seen.extend(lines);
        stopper.cancel();
        std::future::ready(Ok::<(), LogStreamError<Infallible>>(()))
    })
    .await;
    assert_eq!(seen.len(), 1);
    assert_eq!(
        outcome.err().map(|error| error.to_string()),
        Some("scan stdout: read stream: context canceled".to_owned())
    );
}

/// A handler's refusal stops the stream with the handler's own error.
#[tokio::test]
async fn a_refused_batch_stops_the_stream() {
    let parse = container_parser(false);
    let outcome = deliver_lines(
        &CallContext::new(),
        items_of(vec![stdout(b"a\n"), LogItem::End(StreamEnd::Eof)]),
        &parse,
        |_| std::future::ready(Err(LogStreamError::Chunk("gone"))),
    )
    .await;
    assert!(matches!(outcome, Err(LogStreamError::Chunk("gone"))));
}

/// Go's JSON encoder writes each byte of an invalid sequence as its own U+FFFD.
#[test]
fn invalid_utf8_is_replaced_byte_by_byte() {
    assert_eq!(go_text(b"a\xe2\x82b"), "a\u{FFFD}\u{FFFD}b");
    assert_eq!(go_text(b"\xed\xa0\x80"), "\u{FFFD}\u{FFFD}\u{FFFD}");
    assert_eq!(go_text(b"ok\xe2"), "ok\u{FFFD}");
    assert_eq!(go_text("é".as_bytes()), "é");
}

/// A reader that goes away without an end is a body cut short, never a clean end; the lines
/// before it are still delivered.
#[tokio::test]
async fn a_reader_gone_without_an_end_is_an_error() {
    let (batches, outcome) = deliver(&CallContext::new(), items_of(vec![stdout(b"one\n")])).await;
    assert_eq!(
        outcome.unwrap_err().to_string(),
        "scan stdout: read stream: unexpected EOF"
    );
    assert_eq!(batches.concat().len(), 1);
}

/// Finding 59: a TTY container's log is read raw, so its bytes are never taken for frame headers;
/// every line reads as `stdout`.
#[tokio::test]
async fn a_tty_container_log_is_read_raw() {
    let engine = logs_engine(true, stream_reply(RAW, b"tty one\r\ntty two\nlast"));
    let (lines, outcome) = container_lines(&engine).await;
    outcome.unwrap();
    let want = [
        ("stdout", "tty one"),
        ("stdout", "tty two"),
        ("stdout", "last"),
    ];
    assert_eq!(
        lines,
        want.map(|(stream, line)| (stream.to_owned(), line.to_owned()))
    );
}

/// A container without a TTY is still demultiplexed, its stderr kept apart.
#[tokio::test]
async fn a_container_without_a_tty_is_demultiplexed() {
    let mut body = frame(1, b"out\n");
    body.extend(frame(2, b"err\n"));
    let engine = logs_engine(false, stream_reply(MULTIPLEXED, &body));
    let (lines, outcome) = container_lines(&engine).await;
    outcome.unwrap();
    let want = [("stdout", "out"), ("stderr", "err")];
    assert_eq!(
        lines,
        want.map(|(stream, line)| (stream.to_owned(), line.to_owned()))
    );
}

/// A driver whose read the daemon refuses (a cache disabled daemon-wide, an engine older than dual
/// logging) is that answer, not a stream error.
#[tokio::test]
async fn a_refused_read_is_the_drivers_answer() {
    let engine = logs_engine(
        false,
        Reply::error(501, "configured logging driver does not support reading"),
    );
    let (lines, outcome) = container_lines(&engine).await;
    let Err(LogStreamError::Docker(error)) = outcome else {
        panic!("want the daemon's refusal, got {outcome:?}")
    };
    assert!(lines.is_empty());
    assert_eq!(error.kind(), ErrorKind::LogDriverUnsupported, "{error}");
    assert_eq!(
        error.to_string(),
        "configured logging driver does not support reading"
    );
}

/// An inspect that fails fails the request, under the log's context, and asks for no log.
#[tokio::test]
async fn a_failed_inspect_fails_the_request() {
    let engine = Engine::start(&[(
        &format!("/containers/{CONTAINER}/json"),
        Reply::error(404, &format!("No such container: {CONTAINER}")),
    )]);
    let (lines, outcome) = container_lines(&engine).await;
    let Err(LogStreamError::Docker(error)) = outcome else {
        panic!("want the inspect's error, got {outcome:?}")
    };
    assert!(lines.is_empty());
    assert!(error.is_not_found(), "{error}");
    assert!(
        error.to_string().starts_with(&format!(
            "container logs \"{CONTAINER}\": inspect container"
        )),
        "{error}"
    );
    assert_eq!(
        engine.sent(),
        [format!("GET /v1.47/containers/{CONTAINER}/json")]
    );
}
