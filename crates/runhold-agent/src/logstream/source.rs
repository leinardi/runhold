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

//! The engine reads a log stream makes (`logStreamer`), and where their batches go.

use futures_util::future::BoxFuture;
use runhold_docker::{
    CallContext, Client, LogDriver, LogStreamError, LogStreamOptions, ServiceLogInfo,
    ServiceLogOptions,
};
use runhold_protocol::wire::LogLine;

use crate::engine::Failure;
use crate::outbound::{Outbound, SendError};

/// Where one stream's batches go: each is a `logs.chunk` frame of its stream.
#[derive(Debug, Clone)]
pub struct Chunks {
    stream_id: String,
    outbound: Outbound,
}

impl Chunks {
    pub(super) fn new(stream_id: &str, outbound: Outbound) -> Self {
        Self {
            stream_id: stream_id.to_owned(),
            outbound,
        }
    }

    /// Sends one batch.
    ///
    /// # Errors
    ///
    /// The send's failure; the stream stops there.
    pub async fn send(&self, lines: Vec<LogLine>) -> Result<(), SendError> {
        super::send_chunk(&self.stream_id, lines, &self.outbound).await
    }

    pub(super) const fn outbound(&self) -> &Outbound {
        &self.outbound
    }
}

/// The engine's log reads (`logStreamer`).
pub trait LogSource: Send + Sync {
    /// The container's logging driver, and whether it reads back.
    fn container_log_driver<'call>(
        &'call self,
        cx: &'call CallContext,
        container_id: &'call str,
    ) -> BoxFuture<'call, Result<LogDriver, Failure>>;

    /// Streams the container's log into `chunks` until it ends or `cx` does.
    fn stream_container_logs<'call>(
        &'call self,
        cx: &'call CallContext,
        container_id: &'call str,
        options: &'call LogStreamOptions,
        chunks: &'call Chunks,
    ) -> BoxFuture<'call, Result<(), Failure>>;

    /// How the service's logs can be read.
    fn service_log_target<'call>(
        &'call self,
        cx: &'call CallContext,
        service_id: &'call str,
    ) -> BoxFuture<'call, Result<ServiceLogInfo, Failure>>;

    /// Streams the service's log into `chunks` until it ends, reaches `until` or `cx` ends.
    fn stream_service_logs<'call>(
        &'call self,
        cx: &'call CallContext,
        service_id: &'call str,
        options: &'call ServiceLogOptions,
        info: &'call ServiceLogInfo,
        chunks: &'call Chunks,
    ) -> BoxFuture<'call, Result<(), Failure>>;
}

/// A handler's refusal is the stream's error, as Go's `chunkFn` error is.
fn stream_failure(error: LogStreamError<SendError>) -> Failure {
    match error {
        LogStreamError::Docker(error) => error.into(),
        LogStreamError::Chunk(error) => Failure::other(error.to_string()),
    }
}

/// The batch handler: each batch sent by a future that owns its own handle.
fn sender(
    chunks: &Chunks,
) -> impl FnMut(Vec<LogLine>) -> BoxFuture<'static, Result<(), SendError>> + Send + use<> {
    let chunks = chunks.clone();
    move |lines| {
        let chunks = chunks.clone();
        Box::pin(async move { chunks.send(lines).await })
    }
}

impl LogSource for Client {
    fn container_log_driver<'call>(
        &'call self,
        cx: &'call CallContext,
        container_id: &'call str,
    ) -> BoxFuture<'call, Result<LogDriver, Failure>> {
        Box::pin(async move { Ok(Self::container_log_driver(self, cx, container_id).await?) })
    }

    fn stream_container_logs<'call>(
        &'call self,
        cx: &'call CallContext,
        container_id: &'call str,
        options: &'call LogStreamOptions,
        chunks: &'call Chunks,
    ) -> BoxFuture<'call, Result<(), Failure>> {
        Box::pin(async move {
            Self::stream_container_logs(self, cx, container_id, options, sender(chunks))
                .await
                .map_err(stream_failure)
        })
    }

    fn service_log_target<'call>(
        &'call self,
        cx: &'call CallContext,
        service_id: &'call str,
    ) -> BoxFuture<'call, Result<ServiceLogInfo, Failure>> {
        Box::pin(async move { Ok(Self::service_log_target(self, cx, service_id).await?) })
    }

    fn stream_service_logs<'call>(
        &'call self,
        cx: &'call CallContext,
        service_id: &'call str,
        options: &'call ServiceLogOptions,
        info: &'call ServiceLogInfo,
        chunks: &'call Chunks,
    ) -> BoxFuture<'call, Result<(), Failure>> {
        Box::pin(async move {
            Self::stream_service_logs(self, cx, service_id, options, info, sender(chunks))
                .await
                .map_err(stream_failure)
        })
    }
}
