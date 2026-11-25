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

//! The webhook channel (`webhook.go`): one JSON `POST` to the configured URL, with an optional
//! bearer token.

use std::fmt;
use std::time::Duration;

use runhold_protocol::go_json::{self, GoTime};
use serde::Serialize;
use service_kit::tokio_util::sync::CancellationToken;

use super::Notification;
use super::channel::{
    BuildError, Channel, ChannelError, ChannelErrorClass, JsonPost, Sending, channel_timeout,
    http_client, post_json, read_secret_file,
};
use crate::config::TokenChannel;

/// The channel's routing name (`webhookChannelName`).
const NAME: &str = "webhook";

/// The JSON body (`webhookPayload`): identifiers, the event, the summary and the console link.
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Payload<'a> {
    event: &'static str,
    severity: &'static str,
    resource_type: &'a str,
    resource_id: &'a str,
    summary: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    link: &'a str,
    occurred_at: &'a GoTime,
}

/// The webhook channel (`WebhookChannel`).
pub struct WebhookChannel {
    url: String,
    token: String,
    timeout: Duration,
    client: reqwest::Client,
}

impl fmt::Debug for WebhookChannel {
    /// Never the token.
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("WebhookChannel")
            .field("timeout", &self.timeout)
            .finish_non_exhaustive()
    }
}

impl WebhookChannel {
    /// The channel `config` describes, its bearer token read from `token_file`
    /// (`NewWebhookChannel`); a zero `timeout` is the default.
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
            url: config.url.clone(),
            token,
            timeout: channel_timeout(timeout),
            client: http_client(NAME)?,
        })
    }
}

impl Channel for WebhookChannel {
    fn name(&self) -> &str {
        NAME
    }

    fn send<'a>(&'a self, stop: &'a CancellationToken, note: &'a Notification) -> Sending<'a> {
        Box::pin(async move {
            let body = go_json::to_vec(&Payload {
                event: note.event.as_str(),
                severity: note.severity.as_str(),
                resource_type: &note.resource_type,
                resource_id: &note.resource_id,
                summary: &note.summary,
                link: &note.link,
                occurred_at: &note.occurred_at,
            })
            .map_err(|error| {
                ChannelError::new(
                    ChannelErrorClass::Other,
                    format!("marshal webhook payload: {error}"),
                )
            })?;
            let headers = if self.token.is_empty() {
                Vec::new()
            } else {
                vec![("authorization", format!("Bearer {}", self.token))]
            };
            post_json(
                &self.client,
                JsonPost {
                    url: &self.url,
                    body,
                    headers: &headers,
                    timeout: self.timeout,
                    send_label: "send webhook to",
                    status_label: "webhook",
                    target: &self.url,
                },
                stop,
            )
            .await
        })
    }
}
