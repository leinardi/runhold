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

//! The agent's log streams (`internal/agent/logstream`): a container's, a Swarm service's and
//! the agent's own. Each runs on its own task, sends its lines as `logs.chunk` frames and ends
//! with exactly one `logs.end`; a stop, a `stop_all` or the session ending stops it.

mod agentlogs;
mod source;

use std::collections::HashMap;
use std::sync::{Arc, Mutex, MutexGuard};

use runhold_docker::{CallContext, ErrorKind, LogStreamOptions, ServiceLogOptions};
use runhold_protocol::go_text::quote;
use runhold_protocol::wire::{ErrorCode, LogLine, LogsChunkPayload, LogsEndPayload, Message};

pub use self::source::{Chunks, LogSource};
use crate::engine::Failure;
use crate::logger::Canceller;
use crate::outbound::{Outbound, SendError};

/// The log streams this agent runs, by stream ID (`logstream.Manager`). A cheap handle.
#[derive(Clone)]
pub struct LogStreams {
    shared: Arc<Shared>,
}

impl std::fmt::Debug for LogStreams {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("LogStreams").finish_non_exhaustive()
    }
}

struct Shared {
    source: Arc<dyn LogSource>,
    streams: Mutex<HashMap<String, Stopper>>,
}

/// What ends one stream: its context, and the ring reader it holds, if any.
struct Stopper {
    cx: CallContext,
    reader: Option<Canceller>,
}

impl Stopper {
    fn stop(&self) {
        self.cx.cancel();
        if let Some(reader) = &self.reader {
            reader.cancel();
        }
    }
}

/// Which engine read a stream makes.
enum Target {
    Container(LogStreamOptions),
    Service(ServiceLogOptions),
}

impl LogStreams {
    /// Streams read from `source`.
    #[must_use]
    pub fn new(source: Arc<dyn LogSource>) -> Self {
        Self {
            shared: Arc::new(Shared {
                source,
                streams: Mutex::new(HashMap::new()),
            }),
        }
    }

    #[expect(clippy::expect_used, reason = "lock poisoning is fatal")]
    fn streams(&self) -> MutexGuard<'_, HashMap<String, Stopper>> {
        self.shared
            .streams
            .lock()
            .expect("log streams lock poisoned")
    }

    /// Starts streaming the container's log under `stream_id`, and returns at once.
    pub fn start(
        &self,
        cx: &CallContext,
        stream_id: &str,
        container_id: &str,
        options: LogStreamOptions,
        outbound: Outbound,
    ) {
        self.launch(
            cx,
            stream_id,
            container_id,
            Target::Container(options),
            outbound,
        );
    }

    /// Starts streaming a Swarm service's log, aggregated across its tasks; only a manager's
    /// engine serves one. It ends and stops as a container's does.
    pub fn start_service(
        &self,
        cx: &CallContext,
        stream_id: &str,
        service_id: &str,
        options: ServiceLogOptions,
        outbound: Outbound,
    ) {
        self.launch(
            cx,
            stream_id,
            service_id,
            Target::Service(options),
            outbound,
        );
    }

    /// Stops the stream; nothing when there is none.
    pub fn stop(&self, stream_id: &str) {
        if let Some(stopper) = self.streams().get(stream_id) {
            stopper.stop();
        }
    }

    /// Stops every stream.
    pub fn stop_all(&self) {
        for stopper in self.streams().values() {
            stopper.stop();
        }
    }

    /// Registers the stream under `stream_id`; a second start under the same ID replaces the
    /// first's entry, as Go's map assignment does.
    fn register(&self, stream_id: &str, stopper: Stopper) {
        self.streams().insert(stream_id.to_owned(), stopper);
    }

    /// The stream's end: its context cancelled and its entry gone.
    fn unregister(&self, stream_id: &str, cx: &CallContext) {
        cx.cancel();
        self.streams().remove(stream_id);
    }

    fn launch(
        &self,
        cx: &CallContext,
        stream_id: &str,
        target_id: &str,
        target: Target,
        outbound: Outbound,
    ) {
        let stream = cx.with_cancel();
        self.register(
            stream_id,
            Stopper {
                cx: stream.clone(),
                reader: None,
            },
        );
        let (streams, stream_id, target_id) =
            (self.clone(), stream_id.to_owned(), target_id.to_owned());
        tokio::spawn(async move {
            streams
                .run(&stream, &stream_id, &target_id, target, &outbound)
                .await;
            streams.unregister(&stream_id, &stream);
        });
    }

    async fn run(
        &self,
        cx: &CallContext,
        stream_id: &str,
        target_id: &str,
        target: Target,
        outbound: &Outbound,
    ) {
        let source = &*self.shared.source;
        let chunks = Chunks::new(stream_id, outbound.clone());
        let outcome = match target {
            Target::Service(options) => {
                match stream_service(source, cx, stream_id, target_id, &options, &chunks).await {
                    Ran::Ended => return,
                    Ran::Finished(outcome) => outcome,
                }
            }
            Target::Container(options) => {
                if refuse_unreadable_container(source, cx, stream_id, target_id, outbound).await {
                    return;
                }
                let outcome = source
                    .stream_container_logs(cx, target_id, &options, &chunks)
                    .await;
                if let Err(error) = &outcome
                    && refused_by_driver(cx, stream_id, error, outbound).await
                {
                    return;
                }
                outcome
            }
        };
        finish(cx, stream_id, outcome, outbound).await;
    }
}

/// How a service stream went: it sent its own end, or its outcome is for [`finish`].
enum Ran {
    Ended,
    Finished(Result<(), Failure>),
}

/// Ends the stream as unsupported when the container's driver cannot be read back, and says
/// whether it did; a failed check lets the read itself answer.
async fn refuse_unreadable_container(
    source: &dyn LogSource,
    cx: &CallContext,
    stream_id: &str,
    container_id: &str,
    outbound: &Outbound,
) -> bool {
    match source.container_log_driver(cx, container_id).await {
        Err(error) => {
            tracing::warn!(stream_id, err = %error, "logstream: driver check");
            false
        }
        Ok(driver) if driver.readable => false,
        Ok(driver) => {
            send_driver_unsupported(stream_id, &driver.driver, outbound).await;
            true
        }
    }
}

async fn stream_service(
    source: &dyn LogSource,
    cx: &CallContext,
    stream_id: &str,
    service_id: &str,
    options: &ServiceLogOptions,
    chunks: &Chunks,
) -> Ran {
    let outbound = chunks.outbound();
    let info = match source.service_log_target(cx, service_id).await {
        Err(error) if error.kind() == ErrorKind::ServiceLogsUnsupported => {
            tracing::info!(stream_id, "logstream: service has no container");
            send_end(
                stream_id,
                "unsupported",
                ErrorCode::ServiceLogsUnsupported,
                error.to_string(),
                outbound,
            )
            .await;
            return Ran::Ended;
        }
        Err(error) => {
            return Ran::Finished(Err(Failure::new(
                error.kind(),
                format!("service log target: {error}"),
            )));
        }
        Ok(info) if !info.readable => {
            send_driver_unsupported(stream_id, &info.driver, outbound).await;
            return Ran::Ended;
        }
        Ok(info) => info,
    };
    match source
        .stream_service_logs(cx, service_id, options, &info, chunks)
        .await
    {
        // With no explicit driver each node's default applies, and a node whose default cannot
        // be read back fails the stream at its first task there.
        Err(error) if refused_by_driver(cx, stream_id, &error, outbound).await => Ran::Ended,
        Err(error) => Ran::Finished(Err(Failure::new(
            error.kind(),
            format!("stream service logs: {error}"),
        ))),
        // Includes the stream reaching its `until`, which ends `eof` like any natural end.
        Ok(()) => Ran::Finished(Ok(())),
    }
}

/// Ends the stream as unsupported, in the daemon's own words, when the daemon refused the read for
/// the logging driver, and says whether it did. The pre-check cannot see every refusal: a cache
/// disabled daemon-wide, or an engine older than dual logging. A stop that raced it is still a stop.
async fn refused_by_driver(
    cx: &CallContext,
    stream_id: &str,
    error: &Failure,
    outbound: &Outbound,
) -> bool {
    if error.kind() != ErrorKind::LogDriverUnsupported || cx.err().is_some() {
        return false;
    }
    tracing::info!(stream_id, err = %error, "logstream: log driver unsupported");
    send_end(
        stream_id,
        "unsupported",
        ErrorCode::LogDriverUnsupported,
        error.to_string(),
        outbound,
    )
    .await;
    true
}

async fn send_driver_unsupported(stream_id: &str, driver: &str, outbound: &Outbound) {
    tracing::info!(stream_id, driver, "logstream: unsupported log driver");
    send_end(
        stream_id,
        "unsupported",
        ErrorCode::LogDriverUnsupported,
        format!(
            "logging driver {} does not support reading logs back",
            quote(driver)
        ),
        outbound,
    )
    .await;
}

/// The end of a stream that ran. A stop reads `stopped`; a real failure `error`, never `eof`,
/// which would read as the log simply running out.
async fn finish(
    cx: &CallContext,
    stream_id: &str,
    outcome: Result<(), Failure>,
    outbound: &Outbound,
) {
    let failure = outcome
        .err()
        .filter(|error| error.kind() != ErrorKind::Cancelled);
    if let Some(error) = &failure {
        tracing::warn!(stream_id, err = %error, "logstream: stream error");
    }
    if cx.err().is_some() {
        send_end(
            stream_id,
            "stopped",
            ErrorCode::default(),
            String::new(),
            outbound,
        )
        .await;
    } else if let Some(error) = failure {
        send_end(
            stream_id,
            "error",
            ErrorCode::Internal,
            error.to_string(),
            outbound,
        )
        .await;
    } else {
        send_end(
            stream_id,
            "eof",
            ErrorCode::default(),
            String::new(),
            outbound,
        )
        .await;
    }
}

async fn send_end(
    stream_id: &str,
    reason: &str,
    code: ErrorCode,
    message: String,
    outbound: &Outbound,
) {
    let end = LogsEndPayload {
        stream_id: stream_id.to_owned(),
        reason: reason.to_owned(),
        code,
        message,
    };
    if let Err(error) = outbound.send(Message::LogsEnd(end)).await {
        tracing::warn!(stream_id, err = %error, "logstream: send end frame");
    }
}

/// One `logs.chunk` frame.
async fn send_chunk(
    stream_id: &str,
    lines: Vec<LogLine>,
    outbound: &Outbound,
) -> Result<(), SendError> {
    outbound
        .send(Message::LogsChunk(LogsChunkPayload {
            stream_id: stream_id.to_owned(),
            lines: Some(lines),
        }))
        .await
}

#[cfg(test)]
mod tests;
