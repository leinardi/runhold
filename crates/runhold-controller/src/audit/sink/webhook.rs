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
//! The webhook sink (`sink_webhook.go`): one JSON `POST` per event, with an optional bearer token.

use std::error::Error as _;
use std::fmt;

use runhold_protocol::go_json;

use super::{Delivery, DeliveryError, Sink, SinkConfigError};
use crate::audit::{Event, SinkPayload};

/// The webhook sink (`webhookSink`).
pub struct WebhookSink {
    url: String,
    /// The URL with any userinfo, query and fragment stripped: safe on `/readyz` and in logs.
    target: String,
    token: Option<String>,
    client: reqwest::Client,
}

impl fmt::Debug for WebhookSink {
    /// Never the URL or the token, which can carry credentials.
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("WebhookSink")
            .field("target", &self.target)
            .finish_non_exhaustive()
    }
}

impl WebhookSink {
    /// A sink posting to `url`, with `token` as its bearer (`newWebhookSink`).
    ///
    /// # Errors
    ///
    /// [`SinkConfigError::Client`] when the HTTP client cannot be built.
    pub fn new(url: &str, token: Option<String>) -> Result<Self, SinkConfigError> {
        let client = reqwest::Client::builder()
            .build()
            .map_err(SinkConfigError::Client)?;
        Ok(Self {
            url: url.to_owned(),
            target: redact_url(url),
            token: token.filter(|token| !token.is_empty()),
            client,
        })
    }

    async fn post(&self, body: Vec<u8>) -> Result<(), DeliveryError> {
        let mut request = self
            .client
            .post(&self.url)
            .header(reqwest::header::CONTENT_TYPE, "application/json")
            .body(body);
        if let Some(token) = &self.token {
            request = request.bearer_auth(token);
        }
        let mut response = request.send().await.map_err(|error| {
            DeliveryError(format!(
                "send audit webhook to {}: {}",
                self.target,
                error_text(error)
            ))
        })?;
        // Read to the end without keeping it, so the connection can be reused (Go's io.Copy to
        // io.Discard); a failed read changes nothing about the answer.
        while let Ok(Some(_)) = response.chunk().await {}
        let status = response.status().as_u16();
        if status >= 300 {
            return Err(DeliveryError(format!(
                "audit webhook {} returned status {status}: audit webhook returned non-success \
                 status",
                self.target
            )));
        }
        Ok(())
    }
}

impl Sink for WebhookSink {
    fn name(&self) -> &'static str {
        "webhook"
    }

    fn target(&self) -> &str {
        &self.target
    }

    fn deliver<'a>(&'a self, event: &'a Event) -> Delivery<'a> {
        Box::pin(async move {
            let body = go_json::to_vec(&SinkPayload::new(event)).map_err(|error| {
                DeliveryError(format!("marshal audit webhook payload: {error}"))
            })?;
            self.post(body).await
        })
    }

    fn timed_out(&self) -> DeliveryError {
        DeliveryError(format!(
            "send audit webhook to {}: context deadline exceeded",
            self.target
        ))
    }
}

/// The client's failure and its causes, without the URL, which can carry a credential in its
/// query (finding 134).
pub(crate) fn error_text(error: reqwest::Error) -> String {
    let error = error.without_url();
    let mut text = error.to_string();
    let mut source = error.source();
    while let Some(cause) = source {
        let cause_text = cause.to_string();
        if !text.ends_with(&cause_text) {
            text.push_str(": ");
            text.push_str(&cause_text);
        }
        source = cause.source();
    }
    text
}

/// `raw` without its userinfo, query and fragment (`redactURL`); unchanged when it has none.
///
/// Go reserialises the parsed URL; this cuts the same parts out of the text, which agrees with
/// Go for every URL that passed the config's validation (an absolute `http` or `https` URL).
#[must_use]
pub fn redact_url(raw: &str) -> String {
    let without_fragment = raw.split_once('#').map_or(raw, |(head, _)| head);
    let without_query = without_fragment
        .split_once('?')
        .map_or(without_fragment, |(head, _)| head);
    let Some((scheme, rest)) = without_query.split_once("://") else {
        return without_query.to_owned();
    };
    let authority_end = rest.find('/').unwrap_or(rest.len());
    let (authority, path) = rest.split_at(authority_end);
    let host = authority
        .rsplit_once('@')
        .map_or(authority, |(_, host)| host);
    format!("{scheme}://{host}{path}")
}
