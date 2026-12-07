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

//! Log streams as batches of lines (`internal/dockerclient/logs.go` and `streamend.go`): a
//! container's here, a service's in `servicelogs.rs`, both read by [`deliver_lines`].
//!
//! The frames come from docker-client's `logs`, demultiplexed as moby's `stdcopy.StdCopy` does
//! (or raw, for a TTY container or service). Each pipe is scanned into lines as Go's `bufio.Scanner` scans it: a
//! trailing `\r` dropped, a last line without a newline kept at the end, and a line of 64 KiB or
//! more the end of the stream (`token too long`). The lines go out in batches of at most 100, a
//! partial batch after at most 50 ms, so a quiet followed stream still shows its lines.
//!
//! How a stream ended decides its error (`endingStream`): the end of the body is no error; a
//! failure once the caller's context has ended is the context's own error, so whoever reads the
//! stream can tell a closed view from a broken stream; any other failure is the transport's.

use std::fmt;
use std::time::Duration;

use docker_client::bollard::errors::Error as BollardError;
use docker_client::demux::{Frame, Framing, Pipe};
use docker_client::logs::{self, LogItem, StreamEnd};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::go_text::quote;
use runhold_protocol::wire::LogLine;
use serde::Deserialize;
use tokio::sync::mpsc;
use tokio::time::{Instant, MissedTickBehavior};

use crate::client::Client;
use crate::context::{CallContext, ContextError};
use crate::error::{Error, ErrorKind};

/// The tail asked for when the caller names none (`defaultLogTail`).
pub(crate) const DEFAULT_LOG_TAIL: &str = "100";
/// The most lines one batch holds (`logChunkMaxLines`).
const LOG_CHUNK_MAX_LINES: usize = 100;
/// The longest a partial batch waits (`logFlushInterval`).
const LOG_FLUSH_INTERVAL: Duration = Duration::from_millis(50);
/// `bufio.MaxScanTokenSize`: a line this long or longer, without its newline, ends the scan.
const MAX_SCAN_TOKEN_SIZE: usize = 64 * 1024;
/// The frames docker-client's reader may hold ahead of the scanner.
pub(crate) const FRAME_CAPACITY: usize = 64;

/// A container log stream's request (`LogStreamOptions`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct LogStreamOptions {
    /// The lines from the end, or `all`; empty is 100.
    pub tail: String,
    /// Whether the stream stays open for new lines.
    pub follow: bool,
    /// Whether each line carries its timestamp.
    pub timestamps: bool,
    /// RFC 3339; empty is unbounded.
    pub since: String,
    /// RFC 3339; empty is unbounded.
    pub until: String,
}

/// Why a log stream stopped with an error: the engine's side, or the caller's batch handler.
#[derive(Debug)]
pub enum LogStreamError<E> {
    /// The request, the stream or a line failed (Go's errors from `dockerclient`).
    Docker(Error),
    /// The handler refused a batch; streaming stopped there (Go's `chunkFn` error).
    Chunk(E),
}

impl<E: fmt::Display> fmt::Display for LogStreamError<E> {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Docker(error) => error.fmt(formatter),
            Self::Chunk(error) => error.fmt(formatter),
        }
    }
}

impl<E: fmt::Debug + fmt::Display> std::error::Error for LogStreamError<E> {}

impl<E> From<Error> for LogStreamError<E> {
    fn from(error: Error) -> Self {
        Self::Docker(error)
    }
}

impl Client {
    /// Streams a container's log (`StreamContainerLogs`), handing each batch to `chunk`.
    ///
    /// The engine sends a TTY container's log raw, every other one multiplexed, so the framing is
    /// picked from the container's `Config.Tty` (finding 59); raw lines all read as `stdout`.
    /// `since` and `until` go out as the engine reads them, `<seconds>.<nanoseconds>` (finding
    /// 35).
    ///
    /// # Errors
    ///
    /// [`LogStreamError::Chunk`] with the handler's error; [`LogStreamError::Docker`] with
    /// `container logs "<id>": …` when the inspect or the request fails, and `scan stdout: …`
    /// when the stream does, the context's own error when it ended first.
    pub async fn stream_container_logs<E, F, Fut>(
        &self,
        cx: &CallContext,
        id: &str,
        options: &LogStreamOptions,
        chunk: F,
    ) -> Result<(), LogStreamError<E>>
    where
        E: Send + 'static,
        F: FnMut(Vec<LogLine>) -> Fut + Send,
        Fut: Future<Output = Result<(), E>> + Send + 'static,
    {
        let context = format!("container logs {}", quote(id));
        let refused =
            |message: String| Error::new(ErrorKind::Other, format!("{context}: {message}"));
        let mut request = logs::ContainerLogsOptions::default();
        request.stdout = true;
        request.stderr = true;
        request.follow = options.follow;
        request.timestamps = options.timestamps;
        request.tail = Some(tail_or_default(&options.tail).to_owned());
        request.since = engine_timestamp("since", &options.since).map_err(refused)?;
        request.until = engine_timestamp("until", &options.until).map_err(refused)?;
        // A failed inspect fails the request: guessing a framing would misread the stream.
        let framing = self
            .container_log_framing(cx, id)
            .await
            .map_err(|error| Error::new(error.kind(), format!("{context}: {error}")))?;
        let config = self.config(cx).await?;
        let reading = cx.cancellation_at_deadline();
        // Ends the deadline's watcher with the call, however it ends, rather than at the deadline.
        let _watcher = reading.clone().drop_guard();
        let items = logs::container_logs(
            &config,
            id,
            &request,
            framing,
            cx.remaining(),
            FRAME_CAPACITY,
            reading,
        )
        .await
        .map_err(|error| {
            crate::logs::driver_refusal(Error::call(self.daemon_host(), &context, error))
        })?;
        let timestamps = options.timestamps;
        let parse = move |text: &str, stream: &str| -> Result<Vec<LogLine>, Error> {
            Ok(vec![container_line(text, stream, timestamps)])
        };
        deliver_lines(cx, items, &parse, Chunked(chunk)).await
    }
}

/// The part of a container's inspect that decides its log framing.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct TtyInspect {
    config: Option<TtyConfig>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct TtyConfig {
    tty: bool,
}

impl Client {
    /// How the engine frames the container's log: raw for a TTY container, else multiplexed. The
    /// inspect is decoded only for `Config.Tty`, as the health inspect is, so the rest of the
    /// document (its environment and command line) is never held.
    async fn container_log_framing(&self, cx: &CallContext, id: &str) -> Result<Framing, Error> {
        let inspected: TtyInspect = self
            .inspect(cx, "container", "containers", "/json", id)
            .await?;
        Ok(if inspected.config.is_some_and(|config| config.tty) {
            Framing::Raw
        } else {
            Framing::Multiplexed
        })
    }
}

/// `tail`, or the package's default for none.
pub(crate) fn tail_or_default(tail: &str) -> &str {
    if tail.is_empty() {
        DEFAULT_LOG_TAIL
    } else {
        tail
    }
}

/// `containerLineParser`: the timestamp split off only when it was asked for, since with them off
/// an application line starting with a time is the application's own text.
fn container_line(text: &str, stream: &str, timestamps: bool) -> LogLine {
    let (ts, line) = if timestamps {
        split_log_timestamp(text)
    } else {
        ("", text)
    };
    LogLine {
        ts: ts.to_owned(),
        stream: stream.to_owned(),
        line: line.to_owned(),
        ..LogLine::default()
    }
}

/// `splitLogTimestamp`: the first word as the timestamp when it parses as Go's RFC 3339, the
/// whole line otherwise.
pub(crate) fn split_log_timestamp(text: &str) -> (&str, &str) {
    match text.split_once(' ') {
        Some((prefix, rest)) if GoTime::parse_rfc3339(prefix).is_ok() => (prefix, rest),
        _ => ("", text),
    }
}

/// A `since` or `until` as moby's client sends it (`timestamp.GetTimestamp`): an RFC 3339 time
/// as `<seconds>.<nanoseconds>`, a Unix timestamp as it is, none as none.
///
/// The controller only ever forwards an RFC 3339 time (`parseOptionalTime`), so moby's other
/// forms, a duration against the clock and a time without a zone in the local one, are refused
/// with moby's text rather than ported (finding 60).
pub(crate) fn engine_timestamp(name: &str, value: &str) -> Result<Option<String>, String> {
    if value.is_empty() {
        return Ok(None);
    }
    if let Some(at) = GoTime::parse_rfc3339(value)
        .ok()
        .and_then(|time| time.timestamp())
    {
        return Ok(Some(format!(
            "{}.{:09}",
            at.as_second(),
            at.subsec_nanosecond()
        )));
    }
    if is_unix_timestamp(value) {
        return Ok(Some(value.to_owned()));
    }
    Err(format!(
        "invalid value for {}: failed to parse value as time or duration: {}",
        quote(name),
        quote(value)
    ))
}

/// moby's `parseTimestamp`: `<seconds>[.<nanoseconds>]`, each a Go `ParseInt`.
fn is_unix_timestamp(value: &str) -> bool {
    let (seconds, nanos) = value
        .split_once('.')
        .map_or((value, None), |(seconds, nanos)| (seconds, Some(nanos)));
    let integer = |text: &str| {
        let digits = text.strip_prefix(['+', '-']).unwrap_or(text);
        !digits.is_empty()
            && digits.bytes().all(|byte| byte.is_ascii_digit())
            && text.parse::<i64>().is_ok()
    };
    integer(seconds) && nanos.is_none_or(integer)
}

/// One pipe's bytes not yet scanned into a line.
#[derive(Default)]
struct Scanner {
    pending: Vec<u8>,
    /// A complete line reached the buffer's size, so the scan has failed.
    overflowed: bool,
}

impl Scanner {
    /// The complete lines in `pending` after `bytes`, without their `\n` and a trailing `\r`.
    /// A line of [`MAX_SCAN_TOKEN_SIZE`] bytes or more before its `\n` fails the scan, as Go's
    /// buffer fills before the newline is seen: the lines before it are returned and it is kept.
    fn push(&mut self, bytes: &[u8]) -> Vec<String> {
        self.pending.extend_from_slice(bytes);
        let mut lines = Vec::new();
        let mut start = 0;
        while let Some(offset) = self.pending[start..].iter().position(|&byte| byte == b'\n') {
            if offset >= MAX_SCAN_TOKEN_SIZE {
                self.overflowed = true;
                break;
            }
            lines.push(go_text(drop_cr(&self.pending[start..start + offset])));
            start += offset + 1;
        }
        self.pending.drain(..start);
        lines
    }

    /// Whether the line under way has outgrown the scanner's buffer.
    const fn too_long(&self) -> bool {
        self.overflowed || self.pending.len() >= MAX_SCAN_TOKEN_SIZE
    }

    /// The last line, without a newline, at the end of the stream.
    fn finish(&mut self) -> Option<String> {
        if self.pending.is_empty() {
            return None;
        }
        let line = go_text(drop_cr(&self.pending));
        self.pending.clear();
        Some(line)
    }
}

fn drop_cr(line: &[u8]) -> &[u8] {
    line.strip_suffix(b"\r").unwrap_or(line)
}

/// A Go string's bytes as the text Go's JSON encoder writes: each byte of an invalid sequence as
/// its own U+FFFD, where `from_utf8_lossy` writes one per sequence.
pub(crate) fn go_text(bytes: &[u8]) -> String {
    let mut text = String::with_capacity(bytes.len());
    let mut rest = bytes;
    loop {
        match std::str::from_utf8(rest) {
            Ok(valid) => {
                text.push_str(valid);
                return text;
            }
            Err(error) => {
                let (valid, invalid) = rest.split_at(error.valid_up_to());
                // A prefix up to valid_up_to is valid UTF-8 by construction.
                text.push_str(std::str::from_utf8(valid).unwrap_or_default());
                let bad = error.error_len().unwrap_or(invalid.len());
                text.extend(std::iter::repeat_n(char::REPLACEMENT_CHARACTER, bad));
                rest = invalid.get(bad..).unwrap_or_default();
            }
        }
    }
}

/// The name a pipe's lines carry.
const fn stream_name(pipe: Pipe) -> &'static str {
    match pipe {
        Pipe::Stdout => "stdout",
        Pipe::Stderr => "stderr",
    }
}

/// A line parser: one scanned line into the lines that are sent (none to drop it, several when it
/// held more than one message), or the end of the stream.
pub(crate) type LineParser<'parse> =
    dyn Fn(&str, &str) -> Result<Vec<LogLine>, Error> + Sync + 'parse;

/// Reads `items` to their end, scanning each pipe into lines through `parse` and handing them to
/// `chunk` in batches (`demuxLogs`, `rawLogs` and `deliverLines` together). Every line scanned
/// before a failure is delivered before the failure is returned. `cx` is the stream's context; its
/// end reaches the reading only through the source, which ends the stream after the frames it
/// already read, as Go's scanner reads its body to the body's own end: lines that arrive as an
/// until deadline fires are in the window and still delivered.
pub(crate) async fn deliver_lines<E>(
    cx: &CallContext,
    mut items: mpsc::Receiver<LogItem>,
    parse: &LineParser<'_>,
    mut chunk: impl Deliver<E>,
) -> Result<(), LogStreamError<E>> {
    let mut stdout = Scanner::default();
    let mut stderr = Scanner::default();
    let mut batch: Vec<LogLine> = Vec::new();
    let mut ticker =
        tokio::time::interval_at(Instant::now() + LOG_FLUSH_INTERVAL, LOG_FLUSH_INTERVAL);
    ticker.set_missed_tick_behavior(MissedTickBehavior::Delay);
    let outcome = loop {
        let item = tokio::select! {
            biased;
            item = items.recv() => item,
            _ = ticker.tick() => {
                flush(&mut batch, &mut chunk).await?;
                continue;
            }
        };
        let end = match item {
            Some(LogItem::Frame(Frame { pipe, bytes })) => {
                let scanner = match pipe {
                    Pipe::Stdout => &mut stdout,
                    Pipe::Stderr => &mut stderr,
                };
                let name = stream_name(pipe);
                let mut failed = None;
                for text in scanner.push(&bytes) {
                    match parse(&text, name) {
                        Ok(lines) => batch.extend(lines),
                        Err(error) => {
                            failed = Some(error);
                            break;
                        }
                    }
                    if batch.len() >= LOG_CHUNK_MAX_LINES {
                        flush(&mut batch, &mut chunk).await?;
                    }
                }
                if let Some(error) = failed {
                    break Err(error);
                }
                if scanner.too_long() {
                    let error = Error::new(
                        ErrorKind::Other,
                        format!("scan {name}: bufio.Scanner: token too long"),
                    );
                    tracing::warn!(stream = name, err = %error, "log scan error");
                    break Err(error);
                }
                continue;
            }
            Some(LogItem::End(end)) => end,
            // A reader that went away without saying how the stream ended, or an item this crate
            // does not know: the body was cut short, never a clean end.
            Some(_) | None => break Err(cut_short(cx)),
        };
        break match end {
            StreamEnd::Eof => finish(&mut stdout, &mut stderr, parse, &mut batch),
            StreamEnd::Cancelled => Err(ended(cx.err().unwrap_or(ContextError::Canceled))),
            StreamEnd::Failed(error) => Err(failed_stream(cx, &error)),
            _ => Err(cut_short(cx)),
        };
    };
    flush(&mut batch, &mut chunk).await?;
    outcome.map_err(LogStreamError::Docker)
}

/// The last line of each pipe at a clean end.
fn finish(
    stdout: &mut Scanner,
    stderr: &mut Scanner,
    parse: &LineParser<'_>,
    batch: &mut Vec<LogLine>,
) -> Result<(), Error> {
    for (scanner, name) in [(stdout, "stdout"), (stderr, "stderr")] {
        if let Some(text) = scanner.finish() {
            batch.extend(parse(&text, name)?);
        }
    }
    Ok(())
}

async fn flush<E>(
    batch: &mut Vec<LogLine>,
    chunk: &mut impl Deliver<E>,
) -> Result<(), LogStreamError<E>> {
    if batch.is_empty() {
        return Ok(());
    }
    chunk.deliver(std::mem::take(batch)).await
}

/// Where the scanned batches go (Go's `chunkFn`). Its future is declared `Send`, so a stream can
/// run on a spawned task: the compiler cannot prove an `async` closure's borrowing future `Send`
/// for every lifetime, so the handlers are closures returning an owned future, or this trait.
pub(crate) trait Deliver<E>: Send {
    /// Hands one batch on.
    fn deliver(
        &mut self,
        lines: Vec<LogLine>,
    ) -> impl Future<Output = Result<(), LogStreamError<E>>> + Send + '_;
}

impl<E, F, Fut> Deliver<E> for F
where
    F: FnMut(Vec<LogLine>) -> Fut + Send,
    Fut: Future<Output = Result<(), LogStreamError<E>>> + Send + 'static,
{
    fn deliver(
        &mut self,
        lines: Vec<LogLine>,
    ) -> impl Future<Output = Result<(), LogStreamError<E>>> + Send + '_ {
        self(lines)
    }
}

/// A caller's handler, its refusal the stream's [`LogStreamError::Chunk`].
pub(crate) struct Chunked<F>(pub(crate) F);

impl<E, F, Fut> Deliver<E> for Chunked<F>
where
    E: Send + 'static,
    F: FnMut(Vec<LogLine>) -> Fut + Send,
    Fut: Future<Output = Result<(), E>> + Send + 'static,
{
    fn deliver(
        &mut self,
        lines: Vec<LogLine>,
    ) -> impl Future<Output = Result<(), LogStreamError<E>>> + Send + '_ {
        let sent = (self.0)(lines);
        async move { sent.await.map_err(LogStreamError::Chunk) }
    }
}

/// A stream the context ended: the context's own error, as the scanner reports it.
fn ended(why: ContextError) -> Error {
    let kind = match why {
        ContextError::Canceled => ErrorKind::Cancelled,
        ContextError::DeadlineExceeded => ErrorKind::Timeout,
    };
    Error::new(kind, format!("scan stdout: read stream: {why}"))
}

/// A stream whose reader ended without an end it names: the context's error when it has ended,
/// else a body cut short, as Go's read of a truncated body reports it (`io.ErrUnexpectedEOF`).
fn cut_short(cx: &CallContext) -> Error {
    cx.err().map_or_else(
        || Error::new(ErrorKind::Other, "scan stdout: read stream: unexpected EOF"),
        ended,
    )
}

/// A stream that failed (`endingStream`): the context's error when it has ended, else the
/// transport's (`read stream: …`) or the demultiplexer's (`error from daemon in stream: …`).
fn failed_stream(cx: &CallContext, error: &docker_client::Error) -> Error {
    if let Some(why) = cx.err() {
        return ended(why);
    }
    let failed = Error::read(error);
    let kind = failed.kind();
    // The demultiplexer's own failures carry their text bare, as Go's StdCopy returns them.
    if let Some(BollardError::DockerStreamError { error: text }) = error.engine() {
        return Error::new(kind, format!("scan stdout: {text}"));
    }
    Error::new(kind, format!("scan stdout: read stream: {failed}"))
}

#[cfg(test)]
#[path = "logstream_tests.rs"]
pub(crate) mod tests;
