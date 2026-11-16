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

//! The way a part of the agent sends a message to the controller (Go's `collector.SendFn`): one
//! message at a time, written whole, an error once the session is going away.

use std::sync::Arc;

use futures_util::future::BoxFuture;
use runhold_protocol::wire::Message;

/// Why a message could not be sent: the connection is broken, and the caller stops.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{0}")]
pub struct SendError(pub String);

type SendFn = dyn Fn(Message) -> BoxFuture<'static, Result<(), SendError>> + Send + Sync;

/// A cheap handle that sends one message.
#[derive(Clone)]
pub struct Outbound(Arc<SendFn>);

impl std::fmt::Debug for Outbound {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.write_str("Outbound")
    }
}

impl Outbound {
    /// A handle sending through `send`.
    #[must_use]
    pub fn new(
        send: impl Fn(Message) -> BoxFuture<'static, Result<(), SendError>> + Send + Sync + 'static,
    ) -> Self {
        Self(Arc::new(send))
    }

    /// Sends `message`.
    ///
    /// # Errors
    ///
    /// [`SendError`] when the session is going away.
    pub async fn send(&self, message: Message) -> Result<(), SendError> {
        (self.0)(message).await
    }

    /// A handle that keeps every message, for a test, failing from the send numbered `fail_from`
    /// (from 1) on, if given.
    #[cfg(test)]
    pub(crate) fn recording(
        fail_from: Option<usize>,
    ) -> (Self, Arc<std::sync::Mutex<Vec<Message>>>) {
        let sent: Arc<std::sync::Mutex<Vec<Message>>> = Arc::default();
        let kept = Arc::clone(&sent);
        let outbound = Self::new(move |message| {
            let mut sent = kept.lock().expect("lock");
            let result = match fail_from {
                Some(from) if sent.len() + 1 >= from => {
                    Err(SendError("connection closed".to_owned()))
                }
                _ => {
                    sent.push(message);
                    Ok(())
                }
            };
            Box::pin(async move { result })
        });
        (outbound, sent)
    }
}
