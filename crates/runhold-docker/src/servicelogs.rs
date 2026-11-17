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

//! A service's log stream, aggregated across its tasks, each line attributed to the task and the
//! node that wrote it (`internal/dockerclient/servicelogs.go`). Everything here reads.
//!
//! The engine is asked for timestamps and details whatever the caller shows: the timestamp is what
//! `until` is checked against, and the details token (`com.docker.swarm.task.id=…,…`) is the only
//! place the engine says which task wrote a line. Only the task and node IDs in it cross the wire:
//! the token also carries `--log-opt` labels and environment values, so a line whose shape is not
//! the daemon's fails the stream closed rather than forwarding a token nobody parsed.
//!
//! The engine neither sends nor honours `until` for a service, so it is enforced here: lines
//! stamped after it are dropped one by one, and a followed stream ends at `until` plus a grace for
//! a slow node's lines, which is then no error.

use std::collections::HashMap;
use std::time::Duration;

use docker_client::demux::Framing;
use docker_client::logs::{self, LogItem};
use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::go_text::quote;
use runhold_protocol::wire::{LogLine, valid_log_node, valid_swarm_object_id};
use tokio::sync::mpsc;

use crate::client::Client;
use crate::context::{CallContext, ContextError};
use crate::error::{Error, ErrorKind};
use crate::logs::ServiceLogInfo;
use crate::logstream::{
    Chunked, Deliver, FRAME_CAPACITY, LogStreamError, deliver_lines, engine_timestamp,
    tail_or_default,
};

/// How long a followed stream stays open past `until` (`serviceLogUntilGrace`): a manager
/// aggregates every node's lines, and one a slow node wrote just before `until` can arrive after.
const SERVICE_LOG_UNTIL_GRACE: Duration = Duration::from_secs(2);

const DETAIL_TASK_ID: &str = "com.docker.swarm.task.id";
const DETAIL_NODE_ID: &str = "com.docker.swarm.node.id";

/// What the engine writes, on its system-error stream or as a bare raw line, when it cannot read
/// one task's logs.
const DAEMON_LOG_ERROR_PREFIX: &str = "Error grabbing logs: ";

/// The engine's `daemon/logger.ErrReadLogsNotSupported` text, as it arrives in the stream.
const READ_LOGS_NOT_SUPPORTED_TEXT: &str = "configured logging driver does not support reading";

/// `errServiceLogFraming`'s text: a line that is not `<timestamp> <details> <message>`.
const SERVICE_LOG_FRAMING: &str = "service log line has an unexpected shape";

/// `errDaemonLogRead`'s text.
const DAEMON_LOG_READ: &str = "daemon could not read a task's logs";

/// The lengths the engine's fixed-width RFC 3339 nano stamp can have: with `Z`, with an offset.
const DAEMON_STAMP_LENS: [usize; 2] = [
    "2006-01-02T15:04:05.000000000Z".len(),
    "2006-01-02T15:04:05.000000000+07:00".len(),
];

/// A service log stream's request (`ServiceLogOptions`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ServiceLogOptions {
    /// The lines from the end, or `all`; empty is 100.
    pub tail: String,
    /// Whether the stream stays open for new lines.
    pub follow: bool,
    /// Whether the lines handed on carry their timestamp.
    pub timestamps: bool,
    /// RFC 3339 or a Unix timestamp; empty is unbounded.
    pub since: String,
    /// Enforced here, not by the engine; `None` is unbounded.
    pub until: Option<Timestamp>,
}

/// The attribution lookups (`serviceLogResolver`): a task's slot and node, a node's hostname.
/// Its futures are declared `Send`, so a stream attributing its lines can run on a spawned task.
pub(crate) trait LogResolver: Sync {
    /// `ResolveTask`.
    fn resolve_task(
        &self,
        cx: &CallContext,
        task_id: &str,
    ) -> impl Future<Output = Result<(i64, String), Error>> + Send;
    /// `NodeHostname`.
    fn node_hostname(
        &self,
        cx: &CallContext,
        node_id: &str,
    ) -> impl Future<Output = Result<String, Error>> + Send;
}

impl LogResolver for Client {
    fn resolve_task(
        &self,
        cx: &CallContext,
        task_id: &str,
    ) -> impl Future<Output = Result<(i64, String), Error>> + Send {
        Self::resolve_task(self, cx, task_id)
    }

    fn node_hostname(
        &self,
        cx: &CallContext,
        node_id: &str,
    ) -> impl Future<Output = Result<String, Error>> + Send {
        Self::node_hostname(self, cx, node_id)
    }
}

impl Client {
    /// Streams a service's log aggregated across its tasks (`StreamServiceLogs`), handing each
    /// batch to `chunk`; every line carries its task, slot and node. `info` is what
    /// [`Client::service_log_target`] answered for the same service.
    ///
    /// # Errors
    ///
    /// No error when the stream ended because `until` was reached. [`LogStreamError::Chunk`] with
    /// the handler's error; [`LogStreamError::Docker`] with [`ErrorKind::LogDriverUnsupported`]
    /// (the engine's own words) when a task's node cannot read its logs back, `service logs
    /// "<id>": …` when the request fails, the stream's and the attribution's failures, and the
    /// context's own error when it ended first.
    pub async fn stream_service_logs<E, F, Fut>(
        &self,
        cx: &CallContext,
        id: &str,
        options: &ServiceLogOptions,
        info: &ServiceLogInfo,
        chunk: F,
    ) -> Result<(), LogStreamError<E>>
    where
        E: Send + 'static,
        F: FnMut(Vec<LogLine>) -> Fut + Send,
        Fut: Future<Output = Result<(), E>> + Send + 'static,
    {
        let framing = if info.multiplexed {
            Framing::Multiplexed
        } else {
            Framing::Raw
        };
        let context = format!("service logs {}", quote(id));
        let context = &context;
        let source = move |follow: bool, stream: CallContext| async move {
            let mut request = logs::ServiceLogsOptions::default();
            request.stdout = true;
            request.stderr = true;
            request.follow = follow;
            request.timestamps = true;
            request.details = true;
            request.tail = Some(tail_or_default(&options.tail).to_owned());
            // moby converts `since` as it does a container's (finding 35).
            request.since = engine_timestamp("since", &options.since)
                .map_err(|message| Error::new(ErrorKind::Other, format!("{context}: {message}")))?;
            let config = self.config(&stream).await?;
            logs::service_logs(
                &config,
                id,
                &request,
                framing,
                stream.remaining(),
                FRAME_CAPACITY,
                stream.cancellation_at_deadline(),
            )
            .await
            .map_err(|error| Error::call(self.daemon_host(), context, &error))
        };
        stream_service_logs(
            cx,
            Stream {
                source,
                resolver: self,
                options,
                now: self.now(),
                grace: SERVICE_LOG_UNTIL_GRACE,
            },
            Chunked(chunk),
        )
        .await
    }
}

/// One service log stream's parts, apart from the handler.
pub(crate) struct Stream<'stream, S, R> {
    /// Opens the engine's stream with the effective `follow`, under the stream's context.
    pub(crate) source: S,
    pub(crate) resolver: &'stream R,
    pub(crate) options: &'stream ServiceLogOptions,
    /// The time `until` is compared with.
    pub(crate) now: Timestamp,
    pub(crate) grace: Duration,
}

/// `streamServiceLogs`: owns the `until` bound. The stream's context is made and read back here
/// alone, so a caller cannot mistake its own cancellation for the window closing.
pub(crate) async fn stream_service_logs<S, SFut, R, E>(
    cx: &CallContext,
    parts: Stream<'_, S, R>,
    chunk: impl Deliver<E>,
) -> Result<(), LogStreamError<E>>
where
    S: FnOnce(bool, CallContext) -> SFut,
    SFut: Future<Output = Result<mpsc::Receiver<LogItem>, Error>> + Send,
    R: LogResolver,
    E: Send + 'static,
{
    let options = parts.options;
    let mut follow = options.follow;
    let mut stream = cx.with_cancel();
    if let Some(until) = options.until {
        if until <= parts.now {
            // The window is already closed: the stream ends at the end of what the engine has.
            follow = false;
        } else if follow {
            let left = until.duration_since(parts.now).unsigned_abs() + parts.grace;
            stream = cx.with_timeout(left);
        }
    }
    let parse = service_line_parser(options.timestamps, options.until);
    let items = match (parts.source)(follow, stream.clone()).await {
        Ok(items) => items,
        Err(error) => return until_outcome(cx, &stream, Err(LogStreamError::Docker(error))),
    };
    // The lookups run under the caller's context, not the stream's: lines still buffered when the
    // until deadline fires are in the window, and their lookup must not fail on that deadline.
    let attributed = Attributed {
        attributor: Attributor::new(parts.resolver),
        cx,
        next: chunk,
    };
    let outcome = deliver_lines(&stream, items, &parse, attributed)
        .await
        .map_err(classify);
    stream.cancel();
    until_outcome(cx, &stream, outcome)
}

/// `untilOutcome`: no error only when the until deadline ended the stream, the caller's context
/// still live; any other error stands, even one that came as the deadline fired.
fn until_outcome<E>(
    parent: &CallContext,
    stream: &CallContext,
    outcome: Result<(), LogStreamError<E>>,
) -> Result<(), LogStreamError<E>> {
    let until_reached =
        parent.err().is_none() && stream.err() == Some(ContextError::DeadlineExceeded);
    match outcome {
        Err(LogStreamError::Docker(error))
            if until_reached
                && matches!(error.kind(), ErrorKind::Cancelled | ErrorKind::Timeout) =>
        {
            Ok(())
        }
        other => other,
    }
}

/// `classifyServiceLogError`: the engine refusing to read a task's logs because of its node's
/// logging driver, found in the text in both framings, the engine's own words kept.
fn classify<E>(error: LogStreamError<E>) -> LogStreamError<E> {
    let LogStreamError::Docker(error) = error else {
        return error;
    };
    let text = error.to_string();
    if error.kind() == ErrorKind::LogDriverUnsupported
        || !text.contains(READ_LOGS_NOT_SUPPORTED_TEXT)
    {
        return LogStreamError::Docker(error);
    }
    let daemon = text
        .split_once(DAEMON_LOG_ERROR_PREFIX)
        .map_or(text.as_str(), |(_, daemon)| daemon);
    LogStreamError::Docker(Error::new(ErrorKind::LogDriverUnsupported, daemon.trim()))
}

/// `serviceLineParser`: one scanned line of a stream asked for with timestamps and details.
///
/// A scanned line can hold several messages: the engine splits a long application line into
/// partial messages, and the manager interleaves every task's messages as they arrive. Each has
/// its own prefix, and every prefix is cut off; a continuation of the same task is joined onto its
/// line, another task's message is a line of its own. Lines stamped after `until` are dropped one
/// by one, since order across tasks is not guaranteed.
pub(crate) fn service_line_parser(
    timestamps: bool,
    until: Option<Timestamp>,
) -> impl Fn(&str, &str) -> Result<Vec<LogLine>, Error> {
    move |text: &str, stream: &str| {
        if let Some(daemon) = text.strip_prefix(DAEMON_LOG_ERROR_PREFIX) {
            // The prefix is kept, so the text reads as a multiplexed stream's abort does.
            return Err(Error::new(
                ErrorKind::Other,
                format!("{DAEMON_LOG_READ}: {DAEMON_LOG_ERROR_PREFIX}{daemon}"),
            ));
        }
        let mut lines: Vec<LogLine> = Vec::new();
        let mut previous_details: Option<String> = None;
        let mut previous_kept = false;
        for segment in split_service_messages(text) {
            let message = parse_service_message(segment)?;
            if !message.details.is_empty() && previous_details.as_deref() == Some(message.details) {
                // A continuation shares its first part's timestamp, so it shares its fate too.
                if previous_kept && let Some(last) = lines.last_mut() {
                    last.line.push_str(message.message);
                }
                continue;
            }
            previous_details = Some(message.details.to_owned());
            previous_kept = until.is_none_or(|until| message.at <= until);
            if !previous_kept {
                continue;
            }
            lines.push(LogLine {
                ts: if timestamps {
                    message.stamp.to_owned()
                } else {
                    String::new()
                },
                stream: stream.to_owned(),
                line: message.message.to_owned(),
                task: message.task_id,
                node: message.node_id,
                ..LogLine::default()
            });
        }
        Ok(lines)
    }
}

/// One engine message cut out of a scanned line.
struct ServiceMessage<'text> {
    stamp: &'text str,
    at: Timestamp,
    details: &'text str,
    task_id: String,
    node_id: String,
    message: &'text str,
}

fn framing_error() -> Error {
    Error::new(ErrorKind::Other, SERVICE_LOG_FRAMING)
}

/// `parseServiceMessage`: one `<timestamp> <details> <message>`; anything else fails closed.
fn parse_service_message(segment: &str) -> Result<ServiceMessage<'_>, Error> {
    let (stamp, rest) = segment.split_once(' ').ok_or_else(framing_error)?;
    let at = GoTime::parse_rfc3339(stamp)
        .ok()
        .and_then(|time| time.timestamp())
        .ok_or_else(framing_error)?;
    let (details, message) = rest.split_once(' ').ok_or_else(framing_error)?;
    let (task_id, node_id) = swarm_details(details)?;
    Ok(ServiceMessage {
        stamp,
        at,
        details,
        task_id,
        node_id,
        message,
    })
}

/// The task key, unescaped in every details token a service stream carries.
const SWARM_TASK_KEY: &str = "com.docker.swarm.task.id=";

/// `splitServiceMessages`: `text` cut at the start of every engine message after the first. A
/// message starts with an engine stamp, a space, a well-formed details token holding the task
/// key, and a space; application text that merely mentions the key has not that shape.
fn split_service_messages(text: &str) -> Vec<&str> {
    let mut starts = Vec::new();
    let mut offset = 0;
    while let Some(found) = text[offset..].find(SWARM_TASK_KEY) {
        let key = offset + found;
        offset = key + SWARM_TASK_KEY.len();
        if let Some(start) = embedded_message_start(text, key)
            && start > 0
        {
            starts.push(start);
        }
    }
    let mut segments = Vec::with_capacity(starts.len() + 1);
    let mut previous = 0;
    for start in starts {
        segments.push(&text[previous..start]);
        previous = start;
    }
    segments.push(&text[previous..]);
    segments
}

/// `embeddedMessageStart`: where the message whose details token holds the task key at `key`
/// starts, when the text there is a message prefix.
fn embedded_message_start(text: &str, key: usize) -> Option<usize> {
    let token_start = text[..key].rfind(' ')? + 1;
    // A token running to the end has no message after it, which the engine never writes; it is
    // still cut off, so that parsing it fails the stream rather than forwarding it.
    let token_end = text[token_start..]
        .find(' ')
        .map_or(text.len(), |length| token_start + length);
    swarm_details(&text[token_start..token_end]).ok()?;
    let stamp_end = token_start - 1;
    let stamp_len = trailing_stamp_len(&text[..stamp_end])?;
    Some(stamp_end - stamp_len)
}

/// `trailingStampLen`: the length of the engine stamp `text` ends with.
fn trailing_stamp_len(text: &str) -> Option<usize> {
    DAEMON_STAMP_LENS.into_iter().find(|&length| {
        text.len() >= length
            && text.is_char_boundary(text.len() - length)
            && GoTime::parse_rfc3339(&text[text.len() - length..]).is_ok()
    })
}

/// `swarmDetails`: the task and node IDs in a details token, the engine's sorted, comma-joined
/// `key=value` list with both halves query-escaped. An ID that is not a Swarm ID is dropped; a
/// token that is not such a list fails the stream.
fn swarm_details(details: &str) -> Result<(String, String), Error> {
    let (mut task_id, mut node_id) = (String::new(), String::new());
    if details.is_empty() {
        return Ok((task_id, node_id));
    }
    for pair in details.split(',') {
        let (raw_key, raw_value) = pair.split_once('=').ok_or_else(framing_error)?;
        let key = query_unescape(raw_key).ok_or_else(framing_error)?;
        if key != DETAIL_TASK_ID && key != DETAIL_NODE_ID {
            continue;
        }
        let Some(value) = query_unescape(raw_value).filter(|value| valid_swarm_object_id(value))
        else {
            continue;
        };
        if key == DETAIL_TASK_ID {
            task_id = value;
        } else {
            node_id = value;
        }
    }
    Ok((task_id, node_id))
}

/// Go's `url.QueryUnescape`: `+` as a space, `%XX` as its byte, a malformed escape refused. The
/// bytes are kept as text the way the IDs are checked: anything not ASCII fails that check.
fn query_unescape(text: &str) -> Option<String> {
    let bytes = text.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut index = 0;
    while let Some(&byte) = bytes.get(index) {
        match byte {
            b'%' => {
                let high = hex(*bytes.get(index + 1)?)?;
                let low = hex(*bytes.get(index + 2)?)?;
                out.push(high << 4 | low);
                index += 3;
            }
            b'+' => {
                out.push(b' ');
                index += 1;
            }
            other => {
                out.push(other);
                index += 1;
            }
        }
    }
    Some(String::from_utf8_lossy(&out).into_owned())
}

const fn hex(digit: u8) -> Option<u8> {
    match digit {
        b'0'..=b'9' => Some(digit - b'0'),
        b'a'..=b'f' => Some(digit - b'a' + 10),
        b'A'..=b'F' => Some(digit - b'A' + 10),
        _ => None,
    }
}

/// A task's attribution.
#[derive(Clone, Default)]
struct TaskAttribution {
    slot: i64,
    node_id: String,
}

/// The batches attributed, then handed on.
struct Attributed<'stream, R, D> {
    attributor: Attributor<'stream, R>,
    cx: &'stream CallContext,
    next: D,
}

impl<E: Send + 'static, R: LogResolver, D: Deliver<E>> Deliver<E> for Attributed<'_, R, D> {
    async fn deliver(&mut self, mut lines: Vec<LogLine>) -> Result<(), LogStreamError<E>> {
        self.attributor.attribute(self.cx, &mut lines).await?;
        self.next.deliver(lines).await
    }
}

/// `serviceLogAttributor`: each line's task resolved to its slot and its node to a hostname, once
/// per task and node for the life of one stream, negative answers included.
pub(crate) struct Attributor<'resolver, R> {
    resolver: &'resolver R,
    tasks: HashMap<String, TaskAttribution>,
    hosts: HashMap<String, String>,
}

impl<'resolver, R: LogResolver> Attributor<'resolver, R> {
    pub(crate) fn new(resolver: &'resolver R) -> Self {
        Self {
            resolver,
            tasks: HashMap::new(),
            hosts: HashMap::new(),
        }
    }

    /// Fills in each line's slot and turns its node into a hostname. A task or node the engine no
    /// longer knows is no error: the line keeps its task ID with no slot, or its node ID. Any other
    /// lookup failure ends the stream, which would otherwise silently lose its attribution.
    pub(crate) async fn attribute(
        &mut self,
        cx: &CallContext,
        lines: &mut [LogLine],
    ) -> Result<(), Error> {
        for line in lines {
            if !line.task.is_empty() {
                let task = self.task(cx, &line.task).await?;
                line.slot = task.slot;
                if line.node.is_empty() {
                    line.node = task.node_id;
                }
            }
            if !line.node.is_empty() {
                line.node = self.host(cx, &line.node).await?;
            }
        }
        Ok(())
    }

    async fn task(&mut self, cx: &CallContext, task_id: &str) -> Result<TaskAttribution, Error> {
        if let Some(cached) = self.tasks.get(task_id) {
            return Ok(cached.clone());
        }
        let resolved = match self.resolver.resolve_task(cx, task_id).await {
            Ok((slot, node_id)) => TaskAttribution {
                slot: slot.max(0),
                node_id: if valid_swarm_object_id(&node_id) {
                    node_id
                } else {
                    String::new()
                },
            },
            Err(error) if error.is_not_found() => TaskAttribution::default(),
            Err(error) => return Err(error.wrap("attribute service log line")),
        };
        self.tasks.insert(task_id.to_owned(), resolved.clone());
        Ok(resolved)
    }

    async fn host(&mut self, cx: &CallContext, node_id: &str) -> Result<String, Error> {
        if let Some(cached) = self.hosts.get(node_id) {
            return Ok(cached.clone());
        }
        let resolved = match self.resolver.node_hostname(cx, node_id).await {
            Ok(hostname) if valid_log_node(&hostname) => hostname,
            Ok(_) => node_id.to_owned(),
            Err(error) if error.is_not_found() => node_id.to_owned(),
            Err(error) => return Err(error.wrap("attribute service log line")),
        };
        self.hosts.insert(node_id.to_owned(), resolved.clone());
        Ok(resolved)
    }
}

#[cfg(test)]
#[path = "servicelogs_tests.rs"]
mod tests;
