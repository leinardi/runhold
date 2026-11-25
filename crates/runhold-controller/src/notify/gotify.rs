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

//! The Gotify channel (`gotify.go`): a `POST` to `{url}/message` with the app token.

use std::fmt;
use std::time::Duration;

use runhold_protocol::go_json;
use serde::Serialize;
use service_kit::tokio_util::sync::CancellationToken;

use super::channel::{
    BuildError, Channel, ChannelError, ChannelErrorClass, JsonPost, Sending, channel_timeout,
    http_client, notification_body, post_json, read_secret_file,
};
use super::{Notification, Severity};
use crate::config::TokenChannel;

/// The channel's routing name (`gotifyChannelName`).
const NAME: &str = "gotify";

/// Gotify's 0-10 priorities: warning and critical rise past the common "high priority" cut of 5
/// that bypasses do-not-disturb (`gotifyPriority*`).
const fn priority(severity: Severity) -> u8 {
    match severity {
        Severity::Critical => 8,
        Severity::Warning => 5,
        Severity::Info => 2,
    }
}

/// The JSON body (`gotifyPayload`).
#[derive(Serialize)]
struct Payload<'a> {
    title: &'a str,
    message: &'a str,
    priority: u8,
}

/// The Gotify channel (`GotifyChannel`).
pub struct GotifyChannel {
    url: String,
    token: String,
    timeout: Duration,
    client: reqwest::Client,
}

impl fmt::Debug for GotifyChannel {
    /// Never the token.
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("GotifyChannel")
            .field("timeout", &self.timeout)
            .finish_non_exhaustive()
    }
}

impl GotifyChannel {
    /// The channel `config` describes, its app token read from `token_file` (`NewGotifyChannel`);
    /// a zero `timeout` is the default.
    ///
    /// # Errors
    ///
    /// [`BuildError`] when the token file cannot be read or the client cannot be built.
    pub fn new(config: &TokenChannel, timeout: Duration) -> Result<Self, BuildError> {
        let token = read_secret_file(&config.token_file).map_err(|source| BuildError::Secret {
            channel: NAME,
            source,
        })?;
        Ok(Self {
            url: config.url.trim_end_matches('/').to_owned(),
            token,
            timeout: channel_timeout(timeout),
            client: http_client(NAME)?,
        })
    }
}

impl Channel for GotifyChannel {
    fn name(&self) -> &str {
        NAME
    }

    fn send<'a>(&'a self, stop: &'a CancellationToken, note: &'a Notification) -> Sending<'a> {
        Box::pin(async move {
            let title = format!("{}: {}", note.resource_type, note.event);
            let message = notification_body(note);
            let body = go_json::to_vec(&Payload {
                title: &title,
                message: &message,
                priority: priority(note.severity),
            })
            .map_err(|error| {
                ChannelError::new(
                    ChannelErrorClass::Other,
                    format!("marshal gotify payload: {error}"),
                )
            })?;
            let url = format!("{}/message", self.url);
            post_json(
                &self.client,
                JsonPost {
                    url: &url,
                    body,
                    // Set even when empty, as Go's Header.Set does.
                    headers: &[("x-gotify-key", self.token.clone())],
                    timeout: self.timeout,
                    send_label: "send gotify message to",
                    status_label: "gotify",
                    target: &self.url,
                },
                stop,
            )
            .await
        })
    }
}
