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

//! The channel seam (`channel.go`, `channels.go`, `secret.go`): one external system a
//! notification is delivered to, the shared plain-text body and per-channel timeout, the
//! `*_file` secret read, and the channels the configuration enables.

use std::collections::HashMap;
use std::fmt;
use std::future::Future;
use std::path::Path;
use std::pin::Pin;
use std::sync::Arc;
use std::time::Duration;

use service_kit::tokio_util::sync::CancellationToken;

use super::{AppriseChannel, EmailChannel, GotifyChannel, Notification, WebhookChannel};
use crate::config::Channels;

/// The `send_to` identifier that means "no external delivery" (`channelUIOnly`).
pub(super) const CHANNEL_UI_ONLY: &str = "ui-only";

/// One send's bound for a channel given none (`defaultChannelTimeout`), so one slow channel
/// never holds the notifier or the others.
pub(super) const DEFAULT_CHANNEL_TIMEOUT: Duration = Duration::from_secs(10);

/// `timeout`, or [`DEFAULT_CHANNEL_TIMEOUT`] for zero (`channelTimeout`).
pub(super) fn channel_timeout(timeout: Duration) -> Duration {
    if timeout.is_zero() {
        DEFAULT_CHANNEL_TIMEOUT
    } else {
        timeout
    }
}

/// The plain-text body: the summary, then the deep link on its own paragraph when there is one
/// (`notificationBody`). The webhook sends the link as its own field instead.
pub(super) fn notification_body(note: &Notification) -> String {
    if note.link.is_empty() {
        note.summary.clone()
    } else {
        format!("{}\n\n{}", note.summary, note.link)
    }
}

/// What a failed send is, for the delivery history's bounded `error_class`
/// (`classifyDeliveryError`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ChannelErrorClass {
    /// `timeout`: the send's deadline passed, or the notifier stopped (Go's
    /// `context.DeadlineExceeded` and `context.Canceled`).
    Timeout,
    /// `rejected`: the endpoint answered outside the success range (`errChannelNonSuccess`).
    Rejected,
    /// `error`: anything else.
    Other,
}

impl ChannelErrorClass {
    /// The stored text.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Timeout => "timeout",
            Self::Rejected => "rejected",
            Self::Other => "error",
        }
    }
}

/// A send that did not deliver: its class and Go's text.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{text}")]
pub struct ChannelError {
    class: ChannelErrorClass,
    text: String,
}

impl ChannelError {
    /// A failure of `class` reading `text`.
    #[must_use]
    pub fn new(class: ChannelErrorClass, text: impl Into<String>) -> Self {
        Self {
            class,
            text: text.into(),
        }
    }

    /// Its class.
    #[must_use]
    pub const fn class(&self) -> ChannelErrorClass {
        self.class
    }
}

/// What [`Channel::send`] returns.
pub type Sending<'a> = Pin<Box<dyn Future<Output = Result<(), ChannelError>> + Send + 'a>>;

/// One external system a notification is delivered to (`Channel`). Its name is the identifier
/// `notifications.routes[].send_to` uses.
pub trait Channel: Send + Sync + fmt::Debug {
    /// The routing identifier.
    fn name(&self) -> &str;

    /// Delivers `note`. `stop` is the notifier's lifetime (Go's context): a channel ends its send
    /// when it is cancelled, as Go's do through their request context.
    fn send<'a>(&'a self, stop: &'a CancellationToken, note: &'a Notification) -> Sending<'a>;
}

/// A channel credential file that could not be read.
#[derive(Debug, thiserror::Error)]
#[error(
    "read secret file {}: {source}",
    runhold_protocol::go_text::quote(path)
)]
pub struct SecretFileError {
    path: String,
    #[source]
    source: std::io::Error,
}

impl SecretFileError {
    /// The read's own failure.
    #[must_use]
    pub fn kind(&self) -> std::io::ErrorKind {
        self.source.kind()
    }
}

/// A channel credential from `path`, trailing white space trimmed (`readSecretFile`): secrets
/// come from Docker secrets, never inline. No path is "no credential", an empty one.
pub(super) fn read_secret_file(path: &Path) -> Result<String, SecretFileError> {
    if path.as_os_str().is_empty() {
        return Ok(String::new());
    }
    let data = std::fs::read(path).map_err(|source| SecretFileError {
        path: path.display().to_string(),
        source,
    })?;
    Ok(String::from_utf8_lossy(&data)
        .trim_end_matches([' ', '\t', '\r', '\n'])
        .to_owned())
}

/// One channel per enabled entry of `config`, keyed by its name (`BuildChannels`). A channel that
/// cannot be built (its `*_file` secret unreadable) is logged and left out rather than failing
/// startup; a route naming it then fails its delivery with a warning.
#[must_use]
pub fn build_channels(config: &Channels) -> HashMap<String, Arc<dyn Channel>> {
    let mut channels: HashMap<String, Arc<dyn Channel>> = HashMap::new();
    let mut add = |channel: Arc<dyn Channel>| {
        channels.insert(channel.name().to_owned(), channel);
    };
    if config.email.enabled {
        match EmailChannel::new(&config.email, Duration::ZERO) {
            Ok(channel) => add(Arc::new(channel)),
            Err(error) => tracing::error!(err = %error, "build email notification channel"),
        }
    }
    if config.webhook.enabled {
        match WebhookChannel::new(&config.webhook, Duration::ZERO) {
            Ok(channel) => add(Arc::new(channel)),
            Err(error) => tracing::error!(err = %error, "build webhook notification channel"),
        }
    }
    if config.gotify.enabled {
        match GotifyChannel::new(&config.gotify, Duration::ZERO) {
            Ok(channel) => add(Arc::new(channel)),
            Err(error) => tracing::error!(err = %error, "build gotify notification channel"),
        }
    }
    if config.apprise.enabled {
        add(Arc::new(AppriseChannel::new(
            &config.apprise,
            Duration::ZERO,
        )));
    }
    channels
}

/// Why an HTTP channel could not be built.
#[derive(Debug, thiserror::Error)]
pub enum BuildError {
    /// Its `token_file` could not be read.
    #[error("{channel} channel: {source}")]
    Secret {
        /// `webhook` or `gotify`.
        channel: &'static str,
        /// The read's failure.
        #[source]
        source: SecretFileError,
    },
    /// The HTTP client could not be built.
    #[error("{channel} channel: build the HTTP client: {source}")]
    Client {
        /// The channel.
        channel: &'static str,
        /// reqwest's failure.
        #[source]
        source: reqwest::Error,
    },
}

impl BuildError {
    /// The secret read's failure, when that is what it is.
    #[must_use]
    pub const fn secret(&self) -> Option<&SecretFileError> {
        match self {
            Self::Secret { source, .. } => Some(source),
            Self::Client { .. } => None,
        }
    }
}

/// An HTTP channel's client (`&http.Client{}`): rustls on ring with the system's roots, as the
/// audit webhook's (difference 25).
pub(super) fn http_client(channel: &'static str) -> Result<reqwest::Client, BuildError> {
    reqwest::Client::builder()
        .build()
        .map_err(|source| BuildError::Client { channel, source })
}

/// One JSON `POST` as Go's channels make it: `headers` set, the answer drained so the connection
/// can be reused, a status of 300 or more a rejection, all bounded by `timeout` and ended by
/// `stop`. `label` and `target` word the errors as Go's (`send webhook to <url>`,
/// `webhook <url> returned status 500`), every URL in them reduced to its [`origin`]
/// (difference 36), and reqwest's own text without the URL.
pub(super) async fn post_json(
    client: &reqwest::Client,
    request: JsonPost<'_>,
    stop: &CancellationToken,
) -> Result<(), ChannelError> {
    let JsonPost {
        url,
        body,
        headers,
        timeout,
        send_label,
        status_label,
        target,
    } = request;
    let target = origin(target);
    let shown = runhold_protocol::go_text::quote(&origin(url));
    let mut builder = client
        .post(url)
        .header(reqwest::header::CONTENT_TYPE, "application/json")
        .body(body);
    for (name, value) in headers {
        builder = builder.header(*name, value.as_str());
    }
    let exchange = async {
        let mut response = builder.send().await.map_err(|error| {
            ChannelError::new(
                ChannelErrorClass::Other,
                format!(
                    "{send_label} {target}: {}",
                    crate::audit::sink::error_text(error)
                ),
            )
        })?;
        // Read to the end without keeping it (Go's io.Copy to io.Discard); a failed read changes
        // nothing about the answer.
        while let Ok(Some(_)) = response.chunk().await {}
        let status = response.status().as_u16();
        if status >= 300 {
            return Err(ChannelError::new(
                ChannelErrorClass::Rejected,
                format!(
                    "{status_label} {target} returned status {status}: channel endpoint \
                     returned non-success status"
                ),
            ));
        }
        Ok(())
    };
    // Go's request context: the timeout reads as a deadline, the notifier's stop as a cancel,
    // both through url.Error's "Post \"<url>\": ..." wording.
    tokio::select! {
        result = tokio::time::timeout(timeout, exchange) => result.unwrap_or_else(|_| {
            Err(ChannelError::new(
                ChannelErrorClass::Timeout,
                format!("{send_label} {target}: Post {shown}: context deadline exceeded"),
            ))
        }),
        () = stop.cancelled() => Err(ChannelError::new(
            ChannelErrorClass::Timeout,
            format!("{send_label} {target}: Post {shown}: context canceled"),
        )),
    }
}

/// The marker [`origin`] writes in place of what it drops after the host.
pub(super) const ELIDED: &str = "/…";

/// What a channel's error text names of `raw` (difference 36): its scheme and `host[:port]`,
/// followed by [`ELIDED`] when anything else was there (userinfo, a path, a query or a
/// fragment), so none of it reaches the warn log: a Slack or Discord webhook carries its secret
/// in the path, which the audit webhook's `redact_url` keeps. A bare origin is written as it
/// is, as Go writes it. A URL that does not parse is [`ELIDED`] alone.
pub(super) fn origin(raw: &str) -> String {
    let Ok(url) = reqwest::Url::parse(raw) else {
        return ELIDED.to_owned();
    };
    let Some(host) = url.host_str() else {
        return ELIDED.to_owned();
    };
    let port = url
        .port()
        .map(|port| format!(":{port}"))
        .unwrap_or_default();
    let after_scheme = raw.split_once("://").map_or(raw, |(_, rest)| rest);
    let dropped = if after_scheme.contains(['/', '?', '#', '@']) {
        ELIDED
    } else {
        ""
    };
    format!("{}://{host}{port}{dropped}", url.scheme())
}

/// One [`post_json`] request.
pub(super) struct JsonPost<'a> {
    /// Where.
    pub(super) url: &'a str,
    /// The JSON body.
    pub(super) body: Vec<u8>,
    /// Extra headers.
    pub(super) headers: &'a [(&'static str, String)],
    /// The send's bound.
    pub(super) timeout: Duration,
    /// The transport failure's prefix (`send webhook to`).
    pub(super) send_label: &'static str,
    /// The rejection's prefix (`webhook`).
    pub(super) status_label: &'static str,
    /// The endpoint as Go's errors name it.
    pub(super) target: &'a str,
}

#[cfg(test)]
mod tests;
