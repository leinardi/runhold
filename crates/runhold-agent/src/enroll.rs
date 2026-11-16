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

//! Enrollment (`cmd/agent/enroll.go`): one `POST /api/agents/enroll` with the bootstrap token as
//! the bearer token, retried only while the controller provably never saw it (decision 4).
//!
//! Enrollment is not idempotent: a hostname enrolls once, so a retry after the controller
//! committed the first attempt is answered 409 and the agent is left with no token. Only a
//! connection that was never established (a dial failure, or the attempt's deadline before any
//! connection) and the limiter's 429, which answers before anything is written, are retried. A
//! TLS failure is fatal; a failure once the request was handed to the connection, and a 5xx that
//! may come from a proxy in front of a controller that did commit, are fatal with the recovery.
//! Any other answer, a redirect included, is the controller's refusal (difference 17).

use std::sync::Arc;
use std::time::Duration;

use bytes::Bytes;
use clock::Clock;
use http_body_util::{BodyExt as _, Full};
use hyper::Request;
use hyper::client::conn::http1;
use hyper::header::{AUTHORIZATION, CONTENT_TYPE, HOST, RETRY_AFTER};
use hyper::http::uri::Scheme;
use hyper::{StatusCode, Uri};
use hyper_util::rt::TokioIo;
use jiff::Timestamp;
use runhold_docker::{CallContext, ContextError, EngineInfo};
use rustls::ClientConfig;
use rustls::pki_types::ServerName;
use serde::{Deserialize, Serialize};
use tokio::io::{AsyncRead, AsyncWrite};
use tokio::net::TcpStream;
use tokio_rustls::TlsConnector;

use crate::config::BootstrapToken;
use crate::state::State;

/// The first wait between attempts: the WebSocket reconnect's, so an agent started before its
/// controller waits for it the same way whether it is enrolled yet or not.
pub const BACKOFF_MIN: Duration = Duration::from_secs(1);
/// The longest wait, a `Retry-After` included.
pub const BACKOFF_MAX: Duration = Duration::from_secs(60);
/// One attempt's bound: a peer that accepts and never answers would otherwise hold a fresh agent
/// forever.
pub const ATTEMPT_TIMEOUT: Duration = Duration::from_secs(30);

const NOT_SENT: &str = "the enrollment request never reached the controller";
const OUTCOME_UNKNOWN: &str = "the controller may have recorded this enrollment; revoke this agent in the controller, then restart it";
const REFUSED: &str = "the controller refused this enrollment";
const RATE_LIMITED: &str = "the controller rate-limited this enrollment";

/// The enrollment body. The bootstrap token is not in it: it is sent as the bearer token.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct EnrollBody {
    /// The engine's host name, or this host's when the engine is unreachable.
    pub hostname: String,
    /// The engine's operating system.
    pub os: String,
    /// The engine's architecture.
    pub arch: String,
    /// The engine's version.
    #[serde(rename = "engineVersion")]
    pub engine_version: String,
    /// `manager`, `worker` or `none`.
    #[serde(rename = "swarmRole")]
    pub swarm_role: String,
}

impl EnrollBody {
    /// Go's `enrollBody`: the engine's facts, or `hostname` and `none` without an engine.
    #[must_use]
    pub fn new(info: Option<&EngineInfo>, hostname: impl FnOnce() -> String) -> Self {
        match info {
            Some(info) => Self {
                hostname: info.hostname.clone(),
                os: info.os.clone(),
                arch: info.arch.clone(),
                engine_version: info.engine_version.clone(),
                swarm_role: info.swarm_role.clone(),
            },
            None => Self {
                hostname: hostname(),
                os: String::new(),
                arch: String::new(),
                engine_version: String::new(),
                swarm_role: "none".to_owned(),
            },
        }
    }
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct EnrollResponse {
    #[serde(rename = "agentId")]
    agent_id: String,
    #[serde(rename = "agentToken")]
    agent_token: String,
}

/// Why enrollment failed. The bootstrap token is in no message.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{message}")]
pub struct EnrollError {
    message: String,
    kind: Kind,
    retry_after: Duration,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Kind {
    /// Provably unprocessed: tried again.
    Retryable,
    /// The controller saw nothing, and waiting will not fix it (TLS, a bad URL).
    Fatal,
    /// The controller may have committed the enrollment.
    OutcomeUnknown,
    /// The controller answered with a refusal.
    Refused,
    /// The agent is shutting down.
    Cancelled,
}

impl EnrollError {
    fn new(kind: Kind, message: String) -> Self {
        Self {
            message,
            kind,
            retry_after: Duration::ZERO,
        }
    }

    /// Whether the controller may have recorded the enrollment: the message names the recovery.
    #[must_use]
    pub fn outcome_unknown(&self) -> bool {
        self.kind == Kind::OutcomeUnknown
            || (self.kind == Kind::Refused && self.message.ends_with(OUTCOME_UNKNOWN))
    }

    /// Whether the controller answered with a refusal.
    #[must_use]
    pub fn refused(&self) -> bool {
        self.kind == Kind::Refused
    }

    /// Whether the agent's shutdown ended it.
    #[must_use]
    pub fn cancelled(&self) -> bool {
        self.kind == Kind::Cancelled
    }

    /// Whether another attempt cannot collide with an enrollment already committed.
    #[must_use]
    pub fn retryable(&self) -> bool {
        self.kind == Kind::Retryable
    }

    /// Whether the attempt's own deadline ended it.
    #[must_use]
    pub fn timed_out(&self) -> bool {
        self.message.contains(ContextError::DeadlineExceeded.text())
    }
}

/// One attempt's target, built once and sent as often as the controller proves it never saw the
/// previous one.
#[derive(Debug, Clone)]
pub struct Attempt {
    uri: Uri,
    url: String,
    token: BootstrapToken,
    body: Bytes,
    tls: Arc<ClientConfig>,
    timeout: Duration,
}

impl Attempt {
    /// An attempt to enroll at `controller_url` (its `ws://`/`wss://` read as `http://`/`https://`)
    /// with `token` and `body`, over `tls`.
    ///
    /// # Errors
    ///
    /// A fatal [`EnrollError`] when the URL is not an `http`/`https` URL.
    pub fn new(
        controller_url: &str,
        token: BootstrapToken,
        body: &EnrollBody,
        tls: Arc<ClientConfig>,
    ) -> Result<Self, EnrollError> {
        let base = controller_url
            .replace("wss://", "https://")
            .replace("ws://", "http://");
        let url = format!("{base}/api/agents/enroll");
        let uri: Uri = url.parse().map_err(|error| {
            EnrollError::new(
                Kind::Fatal,
                format!("create enroll request: parse {url:?}: {error}"),
            )
        })?;
        let body = serde_json::to_vec(body).map_err(|error| {
            EnrollError::new(Kind::Fatal, format!("marshal enroll request: {error}"))
        })?;
        Ok(Self {
            uri,
            url,
            token,
            body: Bytes::from(body),
            tls,
            timeout: ATTEMPT_TIMEOUT,
        })
    }

    /// The same attempt with another bound, for tests.
    #[must_use]
    pub const fn with_timeout(mut self, timeout: Duration) -> Self {
        self.timeout = timeout;
        self
    }

    /// One attempt, its failure classified.
    async fn send(&self, cx: &CallContext, clock: &dyn Clock) -> Result<State, EnrollError> {
        let attempt = cx.with_timeout(self.timeout);
        let wrap = |kind: Kind, error: String| {
            let message = match kind {
                Kind::Retryable => format!("enroll request: {NOT_SENT}: {error}"),
                Kind::OutcomeUnknown => format!("enroll request: {error}: {OUTCOME_UNKNOWN}"),
                Kind::Fatal | Kind::Refused | Kind::Cancelled => {
                    format!("enroll request: {error}")
                }
            };
            // The parent's end is the agent stopping, never the controller's doing.
            let kind = if cx.err().is_some() {
                Kind::Cancelled
            } else {
                kind
            };
            EnrollError::new(kind, message)
        };
        let post = |error: &dyn std::fmt::Display| format!("Post {:?}: {error}", self.url);
        let scheme = self.uri.scheme().cloned();
        let tls = match scheme {
            Some(ref scheme) if *scheme == Scheme::HTTPS => true,
            Some(ref scheme) if *scheme == Scheme::HTTP => false,
            _ => {
                let error = format!(
                    "unsupported protocol scheme {:?}",
                    self.uri.scheme_str().unwrap_or("")
                );
                return Err(wrap(Kind::Fatal, post(&error)));
            }
        };
        let Some(host) = self.uri.host() else {
            return Err(wrap(Kind::Fatal, post(&"no host in request URL")));
        };
        let tcp_port = self.uri.port_u16().unwrap_or(if tls { 443 } else { 80 });
        let bare_host = host.trim_start_matches('[').trim_end_matches(']');

        // Until the TCP connection is up nothing reached the controller at all.
        let tcp = match within(&attempt, TcpStream::connect((bare_host, tcp_port))).await {
            Ok(Ok(tcp)) => tcp,
            Ok(Err(error)) => {
                return Err(wrap(
                    Kind::Retryable,
                    post(&format!("dial tcp {host}:{tcp_port}: {error}")),
                ));
            }
            Err(why) => return Err(wrap(Kind::Retryable, post(&why))),
        };
        let response = if tls {
            let name = ServerName::try_from(bare_host.to_owned())
                .map_err(|error| wrap(Kind::Fatal, post(&error)))?;
            // Until the handshake is done no byte of the request was written.
            let stream = match within(
                &attempt,
                TlsConnector::from(Arc::clone(&self.tls)).connect(name, tcp),
            )
            .await
            {
                Ok(Ok(stream)) => stream,
                Ok(Err(error)) => return Err(wrap(Kind::Fatal, post(&format!("tls: {error}")))),
                Err(why) => return Err(wrap(Kind::Fatal, post(&why))),
            };
            self.exchange(&attempt, stream, clock).await
        } else {
            self.exchange(&attempt, tcp, clock).await
        };
        response.map_err(|failure| match failure {
            Exchange::Answer(error) => error,
            Exchange::Lost(error) => wrap(Kind::OutcomeUnknown, post(&error)),
        })
    }

    /// The request over an established connection, and the controller's answer.
    async fn exchange<S>(
        &self,
        attempt: &CallContext,
        stream: S,
        clock: &dyn Clock,
    ) -> Result<State, Exchange>
    where
        S: AsyncRead + AsyncWrite + Unpin + Send + 'static,
    {
        let lost = |why: &dyn std::fmt::Display| Exchange::Lost(why.to_string());
        let (mut sender, connection) = within(attempt, http1::handshake(TokioIo::new(stream)))
            .await
            .map_err(|why| lost(&why))?
            .map_err(|error| lost(&error))?;
        let driver = tokio::spawn(connection);
        let authority = self
            .uri
            .authority()
            .map_or("", |authority| authority.as_str());
        let path = self.uri.path_and_query().map_or("/", |path| path.as_str());
        let request = Request::post(path)
            .header(HOST, authority)
            .header(CONTENT_TYPE, "application/json")
            .header(AUTHORIZATION, format!("Bearer {}", self.token.expose()))
            .body(Full::new(self.body.clone()))
            .map_err(|error| lost(&error))?;
        let answered = async {
            let response = sender.send_request(request).await?;
            let (parts, body) = response.into_parts();
            let body = body.collect().await?.to_bytes();
            Ok::<_, hyper::Error>((parts, body))
        };
        let result = within(attempt, answered).await;
        driver.abort();
        let (parts, body) = result
            .map_err(|why| lost(&why))?
            .map_err(|error| lost(&error))?;
        decode(parts.status, &parts.headers, &body, clock.now()).map_err(Exchange::Answer)
    }
}

/// How an exchange failed: the controller's answer, or a connection lost after the request was
/// handed to it.
enum Exchange {
    Answer(EnrollError),
    Lost(String),
}

/// `future`, unless `cx` is done first.
async fn within<F: Future>(cx: &CallContext, future: F) -> Result<F::Output, ContextError> {
    tokio::select! {
        output = future => Ok(output),
        why = cx.done() => Err(why),
    }
}

/// Go's `decodeEnrollResponse`: 201 is the state; 429 the limiter, retried; a 5xx carries the
/// recovery; anything else is a refusal.
fn decode(
    status: StatusCode,
    headers: &hyper::HeaderMap,
    body: &[u8],
    now: Timestamp,
) -> Result<State, EnrollError> {
    let code = status.as_u16();
    if status == StatusCode::CREATED {
        // json.Decoder: the first value, whatever follows it.
        let decoded = serde_json::Deserializer::from_slice(body)
            .into_iter::<EnrollResponse>()
            .next()
            .unwrap_or_else(|| serde_json::from_slice::<EnrollResponse>(b""));
        return decoded
            .map(|response| State {
                agent_id: response.agent_id,
                token: response.agent_token,
            })
            .map_err(|error| {
                EnrollError::new(
                    Kind::OutcomeUnknown,
                    format!("decode enroll response: {error}: {OUTCOME_UNKNOWN}"),
                )
            });
    }
    if status == StatusCode::TOO_MANY_REQUESTS {
        let retry_after = headers
            .get(RETRY_AFTER)
            .and_then(|value| value.to_str().ok())
            .map_or(Duration::ZERO, |value| retry_after(value, now));
        return Err(EnrollError {
            message: format!("{RATE_LIMITED} (HTTP {code})"),
            kind: Kind::Retryable,
            retry_after,
        });
    }
    let message = if status.is_server_error() {
        format!("{REFUSED} (HTTP {code}): {OUTCOME_UNKNOWN}")
    } else {
        format!("{REFUSED} (HTTP {code})")
    };
    Err(EnrollError::new(Kind::Refused, message))
}

/// `internal/retryafter`'s `Parse`: whole seconds (`strconv.Atoi`), else an HTTP date; zero for
/// anything unreadable, in the past or not positive.
fn retry_after(value: &str, now: Timestamp) -> Duration {
    if value.is_empty() {
        return Duration::ZERO;
    }
    if let Some(seconds) = go_atoi(value) {
        return u64::try_from(seconds).map_or(Duration::ZERO, Duration::from_secs);
    }
    let Ok(when) = httpdate::parse_http_date(value) else {
        return Duration::ZERO;
    };
    let Ok(when) = Timestamp::try_from(when) else {
        return Duration::ZERO;
    };
    let delay = now.duration_until(when);
    Duration::try_from(delay).unwrap_or(Duration::ZERO)
}

/// `strconv.Atoi`: an optional sign and decimal digits, in range.
fn go_atoi(value: &str) -> Option<i64> {
    let digits = value.strip_prefix(['+', '-']).unwrap_or(value);
    if digits.is_empty() || !digits.bytes().all(|byte| byte.is_ascii_digit()) {
        return None;
    }
    value.strip_prefix('+').unwrap_or(value).parse().ok()
}

/// Enrolls with `attempt` until it succeeds, fails in a way that is not provably unprocessed, or
/// `cx` ends. The wait doubles from [`BACKOFF_MIN`] to [`BACKOFF_MAX`]; a longer `Retry-After`
/// is waited out instead, still capped, since a retry the limiter said it will refuse only spends
/// the next token sooner. `sleep` waits and says whether `cx` is still live.
///
/// # Errors
///
/// The [`EnrollError`] that ended it.
pub async fn enroll<S, F>(
    cx: &CallContext,
    attempt: &Attempt,
    clock: &dyn Clock,
    mut sleep: S,
) -> Result<State, EnrollError>
where
    S: FnMut(Duration) -> F,
    F: Future<Output = bool>,
{
    let mut backoff = BACKOFF_MIN;
    loop {
        let error = match attempt.send(cx, clock).await {
            Ok(state) => {
                tracing::info!("enrolled with controller");
                return Ok(state);
            }
            Err(error) => error,
        };
        if cx.err().is_some() || !error.retryable() {
            return Err(error);
        }
        let delay = backoff.max(error.retry_after.min(BACKOFF_MAX));
        tracing::warn!(err = %error, retry_in = ?delay, "enrollment did not reach the controller; retrying");
        if !sleep(delay).await {
            let why = cx.err().unwrap_or(ContextError::Canceled);
            return Err(EnrollError::new(
                Kind::Cancelled,
                format!("enrollment abandoned while waiting to retry: {why}"),
            ));
        }
        backoff = (backoff * 2).min(BACKOFF_MAX);
    }
}

/// The real backoff wait: `delay`, or less when `cx` ends first.
pub async fn sleep(cx: &CallContext, delay: Duration) -> bool {
    tokio::select! {
        () = tokio::time::sleep(delay) => cx.err().is_none(),
        _ = cx.done() => false,
    }
}

#[cfg(test)]
mod tests;
