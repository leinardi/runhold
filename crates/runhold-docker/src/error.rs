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

//! A failed Docker call, with Go's text: the operation's prefix (`docker info: `), then what moby's
//! client says (`Error response from daemon: <the engine's message>`, `context deadline exceeded`,
//! `context canceled`), and the kind a caller acts on, which Go asks of `errdefs`.

use std::fmt;

use docker_client::bollard::errors::Error as BollardError;

/// What a caller does with a failed call.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum ErrorKind {
    /// The engine answered 404, or the ID could not name anything (`errdefs.IsNotFound`).
    NotFound,
    /// The engine answered 409 (`errdefs.IsConflict`).
    Conflict,
    /// The call's bound passed (`context.DeadlineExceeded`).
    Timeout,
    /// The engine could not be reached, or the connection broke.
    Unavailable,
    /// The caller cancelled the call (`context.Canceled`).
    Cancelled,
    /// The service's spec has no container, so it writes no log to read
    /// (`ErrServiceLogsUnsupported`).
    ServiceLogsUnsupported,
    /// The log driver forwards the output elsewhere, so the engine cannot read it back
    /// (`ErrLogDriverUnsupported`).
    LogDriverUnsupported,
    /// An exec into a container that is not running, paused or restarting: the engine answered
    /// 409 to the exec create (`ErrContainerNotRunning`).
    ContainerNotRunning,
    /// A resource Runhold does not support removing; nothing was sent (`ErrRemovalUnsupported`).
    RemovalUnsupported,
    /// A service Runhold cannot update without changing what it declares; nothing was sent
    /// (`ErrServiceUpdateUnsupported`).
    ServiceUpdateUnsupported,
    /// Anything else: another engine answer, an answer that does not decode, a setting refused.
    Other,
}

/// A failed Docker call.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Error {
    kind: ErrorKind,
    message: String,
}

impl Error {
    /// An error of `kind` with `message` as its whole text.
    pub(crate) fn new(kind: ErrorKind, message: impl Into<String>) -> Self {
        Self {
            kind,
            message: message.into(),
        }
    }

    /// The failure of a call to the engine at `host`, `context: <moby's text>` (Go's
    /// `fmt.Errorf("context: %w", err)`).
    pub(crate) fn call(host: &str, context: &str, error: &docker_client::Error) -> Self {
        Self::new(
            kind_of(error.kind()),
            format!("{context}: {}", moby_text(host, error)),
        )
    }

    /// The failure of a call Go passes on unwrapped, moby's text alone.
    pub(crate) fn bare(host: &str, error: &docker_client::Error) -> Self {
        Self::new(kind_of(error.kind()), moby_text(host, error))
    }

    /// A stream that broke after its request was answered: moby reads it raw, with none of
    /// `doRequest`'s wording for a connection that could not be made.
    pub(crate) fn read(error: &docker_client::Error) -> Self {
        Self::new(kind_of(error.kind()), engine_text(error))
    }

    /// An answer that does not decode as Go's types do.
    pub(crate) fn decode(context: &str, error: &serde_json::Error) -> Self {
        Self::new(ErrorKind::Other, format!("{context}: {error}"))
    }

    /// An error of `kind` whose text is Go's sentinel, then `detail`
    /// (`fmt.Errorf("%w: …", ErrX, …)`).
    pub(crate) fn sentinel(kind: ErrorKind, detail: &str) -> Self {
        let sentinel = match kind {
            ErrorKind::ServiceLogsUnsupported => {
                "service has no container, so it has no logs to read"
            }
            ErrorKind::LogDriverUnsupported => "logging driver does not support reading logs back",
            ErrorKind::ContainerNotRunning => "the container is not running",
            ErrorKind::RemovalUnsupported => "removal is not supported for this resource",
            ErrorKind::ServiceUpdateUnsupported => {
                "service update is not supported for this service"
            }
            ErrorKind::NotFound
            | ErrorKind::Conflict
            | ErrorKind::Timeout
            | ErrorKind::Unavailable
            | ErrorKind::Cancelled
            | ErrorKind::Other => "",
        };
        Self::new(kind, format!("{sentinel}: {detail}"))
    }

    /// The same error under one more prefix, its kind kept.
    #[must_use]
    pub(crate) fn wrap(self, context: &str) -> Self {
        Self::new(self.kind, format!("{context}: {}", self.message))
    }

    /// The kind of failure.
    #[must_use]
    pub const fn kind(&self) -> ErrorKind {
        self.kind
    }

    /// Whether the engine said the object is not there.
    #[must_use]
    pub fn is_not_found(&self) -> bool {
        self.kind == ErrorKind::NotFound
    }
}

impl fmt::Display for Error {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.message)
    }
}

impl std::error::Error for Error {}

/// moby's `checkResponseErr` for a refusal docker-client read as `message`: the body's `message`,
/// or the body itself when it has none.
fn refusal_text(status: u16, message: &str) -> String {
    let reason = http::StatusCode::from_u16(status)
        .ok()
        .and_then(|code| code.canonical_reason())
        .unwrap_or_default();
    if message.is_empty() {
        return format!(
            "request returned {status} {reason}; check if the server supports the requested API \
             version"
        );
    }
    // A JSON object as the message is a JSON body without one, which docker-client passes on
    // whole.
    if serde_json::from_str::<serde_json::Value>(message).is_ok_and(|body| body.is_object()) {
        return format!(
            "Error response from daemon: API returned a {status} ({reason}) but provided no \
             error-message"
        );
    }
    format!("Error response from daemon: {}", message.trim())
}

const fn kind_of(kind: docker_client::ErrorKind) -> ErrorKind {
    match kind {
        docker_client::ErrorKind::NotFound => ErrorKind::NotFound,
        docker_client::ErrorKind::Conflict => ErrorKind::Conflict,
        docker_client::ErrorKind::Timeout => ErrorKind::Timeout,
        docker_client::ErrorKind::Unavailable => ErrorKind::Unavailable,
        docker_client::ErrorKind::Cancelled => ErrorKind::Cancelled,
        docker_client::ErrorKind::Other => ErrorKind::Other,
    }
}

/// What moby's client says for `error`: the engine's refusal as `Error response from daemon:
/// <message>`, a passed bound as `context deadline exceeded`, a cancellation as `context
/// canceled`, a connection that could not be made as moby's `doRequest` words it (finding 86),
/// and docker-client's own text for the rest.
fn moby_text(host: &str, error: &docker_client::Error) -> String {
    dial_failure(host, error).unwrap_or_else(|| engine_text(error))
}

/// [`moby_text`] but for a connection that could not be made.
fn engine_text(error: &docker_client::Error) -> String {
    match (error.kind(), error.engine()) {
        (
            _,
            Some(BollardError::DockerResponseServerError {
                status_code,
                message,
            }),
        ) => refusal_text(*status_code, message),
        (docker_client::ErrorKind::Timeout, _) => "context deadline exceeded".to_owned(),
        (docker_client::ErrorKind::Cancelled, _) => "context canceled".to_owned(),
        _ => error.to_string(),
    }
}

/// moby's `doRequest` for a connection that could not be made to `host` (`connectionFailed` and
/// its siblings, moby client v0.6.2 `request.go`): a refused or timed-out dial, permission denied
/// on the socket, or a socket path that does not exist. `None` for every other failure, whose
/// text stays docker-client's.
fn dial_failure(host: &str, error: &docker_client::Error) -> Option<String> {
    if !matches!(error.kind(), docker_client::ErrorKind::Unavailable) {
        return None;
    }
    let missing_socket = matches!(error.engine(), Some(BollardError::SocketNotFoundError(_)));
    let cause = if missing_socket {
        Some(std::io::ErrorKind::NotFound)
    } else {
        io_cause(error)
    };
    let cause = cause?;
    if matches!(
        cause,
        std::io::ErrorKind::ConnectionRefused | std::io::ErrorKind::TimedOut
    ) {
        return Some(connection_failed(host));
    }
    if cause == std::io::ErrorKind::PermissionDenied {
        return Some(format!(
            "permission denied while trying to connect to the docker API at {host}"
        ));
    }
    if cause == std::io::ErrorKind::NotFound {
        let path = host.strip_prefix("unix://")?;
        return Some(format!(
            "failed to connect to the docker API at {host}; check if the path is correct and if \
             the daemon is running: dial unix {path}: connect: no such file or directory"
        ));
    }
    None
}

/// moby's `connectionFailed`.
fn connection_failed(host: &str) -> String {
    if host.is_empty() {
        "Cannot connect to the Docker daemon. Is the docker daemon running on this host?".to_owned()
    } else {
        format!("Cannot connect to the Docker daemon at {host}. Is the docker daemon running?")
    }
}

/// The kind of the I/O error under `error`: bollard's own `IOError` (which names no source), or
/// the first one in its cause chain, where hyper keeps the dial's failure.
fn io_cause(error: &docker_client::Error) -> Option<std::io::ErrorKind> {
    if let Some(BollardError::IOError { err }) = error.engine() {
        return Some(err.kind());
    }
    let mut cause: Option<&(dyn std::error::Error + 'static)> = std::error::Error::source(error);
    while let Some(current) = cause {
        if let Some(io) = current.downcast_ref::<std::io::Error>() {
            return Some(io.kind());
        }
        cause = current.source();
    }
    None
}
