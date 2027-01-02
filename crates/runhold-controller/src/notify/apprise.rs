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

//! The Apprise channel (`apprise.go`): a `POST` to an Apprise API server's stateless
//! `{url}/notify`, which fans out to whatever the operator configured there.

use std::time::Duration;

use runhold_protocol::go_json;
use serde::Serialize;
use service_kit::tokio_util::sync::CancellationToken;

use super::channel::{
    Channel, ChannelError, ChannelErrorClass, JsonPost, Sending, channel_timeout,
    notification_body, post_json,
};
use super::{Notification, Severity};
use crate::config::Apprise;
use crate::http::client;

/// The channel's routing name (`appriseChannelName`).
const NAME: &str = "apprise";

/// The routing tag on every notification (`appriseTarget`), so an Apprise config can target one
/// dedicated URL group.
const TAG: &str = "runhold";

/// Apprise's notification type for a severity (`appriseType`).
const fn apprise_type(severity: Severity) -> &'static str {
    match severity {
        Severity::Critical => "failure",
        Severity::Warning => "warning",
        Severity::Info => "info",
    }
}

/// The JSON body (`apprisePayload`).
#[derive(Serialize)]
struct Payload<'a> {
    title: &'a str,
    body: &'a str,
    #[serde(rename = "type")]
    kind: &'static str,
    tag: &'static str,
}

/// The Apprise channel (`AppriseChannel`); its downstream credentials are the Apprise server's.
#[derive(Debug)]
pub struct AppriseChannel {
    url: String,
    timeout: Duration,
    /// None when the client could not be built; every send then fails (Go's `&http.Client{}`
    /// cannot fail, so the constructor does not either).
    client: Option<reqwest::Client>,
}

impl AppriseChannel {
    /// The channel `config` describes (`NewAppriseChannel`); a zero `timeout` is the default.
    #[must_use]
    pub fn new(config: &Apprise, timeout: Duration) -> Self {
        let client = client::build(|builder| builder);
        if let Err(error) = &client {
            tracing::error!(err = %error, "build apprise notification client");
        }
        Self {
            url: config.url.trim_end_matches('/').to_owned(),
            timeout: channel_timeout(timeout),
            client: client.ok(),
        }
    }
}

impl Channel for AppriseChannel {
    fn name(&self) -> &str {
        NAME
    }

    fn send<'a>(&'a self, stop: &'a CancellationToken, note: &'a Notification) -> Sending<'a> {
        Box::pin(async move {
            let title = format!("{}: {}", note.resource_type, note.event);
            let text = notification_body(note);
            let body = go_json::to_vec(&Payload {
                title: &title,
                body: &text,
                kind: apprise_type(note.severity),
                tag: TAG,
            })
            .map_err(|error| {
                ChannelError::new(
                    ChannelErrorClass::Other,
                    format!("marshal apprise payload: {error}"),
                )
            })?;
            let Some(client) = &self.client else {
                return Err(ChannelError::new(
                    ChannelErrorClass::Other,
                    format!(
                        "send apprise notification to {}: no HTTP client",
                        super::channel::origin(&self.url)
                    ),
                ));
            };
            let url = format!("{}/notify", self.url);
            post_json(
                client,
                JsonPost {
                    url: &url,
                    body,
                    headers: &[],
                    timeout: self.timeout,
                    send_label: "send apprise notification to",
                    status_label: "apprise",
                    target: &self.url,
                },
                stop,
            )
            .await
        })
    }
}
