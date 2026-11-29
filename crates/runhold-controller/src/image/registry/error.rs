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
//! The registry client's failures: Go's error tree as far as the callers read it (the sentinel a
//! failure classifies as, and its text), and the classification itself (`errors.go`).
//!
//! [`Failure`] is the unclassified tree a request produces, shaped as Go's: a `url.Error` around
//! what a round trip returned, go-containerregistry's `transport.Error` for a status answer, the
//! two pings' `multierrs`. [`classify`] turns it into the public [`Error`], whose `Display` is
//! the text Go's `err.Error()` gives, which a check row stores as its failure detail.

use std::fmt;

use runhold_protocol::go_text::quote;

/// `ErrHostBackoff`'s text.
pub(super) const HOST_BACKOFF: &str = "registry rate limit reached: host is in backoff";

/// What a failure classifies as: the Go sentinel it wraps.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Kind {
    /// `ErrNoCredential`: a 401 or 403 for a host no credential was matched for.
    NoCredential,
    /// `ErrAuthFailed`: a 401 with a matched credential.
    AuthFailed,
    /// `ErrForbidden`: a 403 with a matched credential.
    Forbidden,
    /// `ErrNotFound`: a 404.
    NotFound,
    /// `ErrRateLimited`: a 429, or a host still in its backoff.
    RateLimited,
    /// `ErrTLS`: the registry's certificate is not trusted.
    Tls,
    /// `ErrManifestMismatch`: no manifest for the platform, or a digest-only reference.
    ManifestMismatch,
    /// `ErrTransport`: any other transport or network failure.
    Transport,
    /// No sentinel: a failure Go returns unwrapped (a manifest index that does not decode). A
    /// check classifies it as a transport failure, but it is not `ErrTransport`.
    Other,
}

/// A failed registry call (the `error` `ResolveDigest` and `ListTags` return).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Error {
    kind: Kind,
    host_backoff: bool,
    tag_list_too_large: bool,
    body_too_large: bool,
    text: String,
}

impl Error {
    pub(super) fn new(kind: Kind, text: String) -> Self {
        Self {
            kind,
            host_backoff: false,
            tag_list_too_large: false,
            body_too_large: false,
            text,
        }
    }

    /// The sentinel it wraps.
    #[must_use]
    pub const fn kind(&self) -> Kind {
        self.kind
    }

    /// Whether the host was in backoff and nothing was asked (`ErrHostBackoff`, which also
    /// classifies as [`Kind::RateLimited`]).
    #[must_use]
    pub const fn is_host_backoff(&self) -> bool {
        self.host_backoff
    }

    /// Whether the repository has more tags than the hard limit (`ErrTagListTooLarge`, which also
    /// classifies as [`Kind::Transport`]).
    #[must_use]
    pub const fn is_tag_list_too_large(&self) -> bool {
        self.tag_list_too_large
    }

    /// Whether a tag-list page outgrew its byte cap (Go's `*http.MaxBytesError` in the chain).
    #[must_use]
    pub const fn is_body_too_large(&self) -> bool {
        self.body_too_large
    }

    pub(super) fn tag_list_too_large(text: String) -> Self {
        Self {
            tag_list_too_large: true,
            ..Self::new(Kind::Transport, text)
        }
    }
}

#[cfg(test)]
impl Error {
    /// A failure of `kind` saying `text`, as a test double of the client returns one.
    pub(crate) fn for_tests(kind: Kind, text: &str) -> Self {
        Self::new(kind, text.to_owned())
    }
}

impl fmt::Display for Error {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.text)
    }
}

impl std::error::Error for Error {}

/// One diagnostic of a registry's error body (`transport.Diagnostic`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct Diagnostic {
    /// `code`.
    pub(super) code: String,
    /// `message`.
    pub(super) message: String,
    /// `detail`, already written for an operator (`wire::detail_text`); `None` when absent or
    /// null.
    pub(super) detail: Option<String>,
}

/// A status answer the caller did not accept (`transport.Error`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct StatusError {
    /// The method of the request answered.
    pub(super) method: String,
    /// Its URL, redacted as `redact.URL` writes it.
    pub(super) url: String,
    /// The status.
    pub(super) status: u16,
    /// The body's `errors`, when it decoded as a registry error.
    pub(super) diagnostics: Vec<Diagnostic>,
    /// The body as text.
    pub(super) raw_body: String,
}

impl fmt::Display for StatusError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(formatter, "{} {}: ", self.method, self.url)?;
        match self.diagnostics.as_slice() {
            [] => {
                let text = status_text(self.status);
                if self.raw_body.is_empty() {
                    if self.method == "HEAD" {
                        write!(
                            formatter,
                            "unexpected status code {} {text} (HEAD responses have no body, use GET for details)",
                            self.status
                        )
                    } else {
                        write!(formatter, "unexpected status code {} {text}", self.status)
                    }
                } else {
                    write!(
                        formatter,
                        "unexpected status code {} {text}: {}",
                        self.status, self.raw_body
                    )
                }
            }
            [one] => write_diagnostic(formatter, one),
            many => {
                formatter.write_str("multiple errors returned: ")?;
                for (index, diagnostic) in many.iter().enumerate() {
                    if index > 0 {
                        formatter.write_str("; ")?;
                    }
                    write_diagnostic(formatter, diagnostic)?;
                }
                Ok(())
            }
        }
    }
}

fn write_diagnostic(formatter: &mut fmt::Formatter<'_>, diagnostic: &Diagnostic) -> fmt::Result {
    write!(formatter, "{}: {}", diagnostic.code, diagnostic.message)?;
    if let Some(detail) = &diagnostic.detail {
        write!(formatter, "; {detail}")?;
    }
    Ok(())
}

/// An unclassified failure, shaped as the Go error tree it ports.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum Failure {
    /// `transport.Error`.
    Status(StatusError),
    /// `*url.Error`: what `http.Client.Do` wraps a failed round trip in.
    Url {
        /// `Get`, `Post`.
        op: String,
        /// The URL, quoted when written.
        url: String,
        /// What failed.
        source: Box<Self>,
    },
    /// The throttle's refusal (`ErrHostBackoff`).
    Backoff {
        /// The host as the caller named it.
        host: String,
        /// `manifests` or `tags`.
        class: &'static str,
        /// When the host may be asked again, RFC 3339 in UTC.
        until: String,
    },
    /// The network or TLS failed; the text is reqwest's (finding 164).
    Network {
        /// The text.
        text: String,
        /// The certificate was not trusted (Go's `x509.UnknownAuthorityError` or
        /// `CertificateInvalidError`).
        untrusted_certificate: bool,
        /// go-containerregistry's retry predicate retries it (a reset, an EOF, a timeout).
        temporary: bool,
    },
    /// The two pings both failed (`multierrs`).
    Multi(Vec<Self>),
    /// A tag-list page outgrew its cap (`*http.MaxBytesError`).
    BodyTooLarge,
    /// Any other text.
    Message(String),
    /// `fmt.Errorf("<prefix>: %w", inner)`.
    Context {
        /// The prefix.
        prefix: String,
        /// What it wraps.
        source: Box<Self>,
    },
}

impl Failure {
    /// A text-only failure.
    pub(super) fn message(text: impl Into<String>) -> Self {
        Self::Message(text.into())
    }

    /// `fmt.Errorf("<prefix>: %w", self)`.
    pub(super) fn context(self, prefix: impl Into<String>) -> Self {
        Self::Context {
            prefix: prefix.into(),
            source: Box::new(self),
        }
    }

    /// `errors.Is(err, ErrHostBackoff)`, through every wrap and both pings.
    pub(super) fn is_backoff(&self) -> bool {
        match self {
            Self::Backoff { .. } => true,
            Self::Url { source, .. } | Self::Context { source, .. } => source.is_backoff(),
            Self::Multi(all) => all.iter().any(Self::is_backoff),
            Self::Status(_) | Self::Network { .. } | Self::BodyTooLarge | Self::Message(_) => false,
        }
    }

    /// `errors.AsType[*transport.Error]`: the first status answer in the tree.
    pub(super) fn status(&self) -> Option<u16> {
        match self {
            Self::Status(status) => Some(status.status),
            Self::Url { source, .. } | Self::Context { source, .. } => source.status(),
            Self::Multi(all) => all.iter().find_map(Self::status),
            Self::Backoff { .. } | Self::Network { .. } | Self::BodyTooLarge | Self::Message(_) => {
                None
            }
        }
    }

    /// `errors.As(err, &urlErr) && isTLSError(urlErr.Err)`: the first `url.Error` in the tree
    /// wraps an untrusted certificate.
    pub(super) fn is_tls(&self) -> bool {
        self.first_url().is_some_and(Self::untrusted_certificate)
    }

    fn first_url(&self) -> Option<&Self> {
        match self {
            Self::Url { source, .. } => Some(source),
            Self::Context { source, .. } => source.first_url(),
            Self::Multi(all) => all.iter().find_map(Self::first_url),
            Self::Status(_)
            | Self::Backoff { .. }
            | Self::Network { .. }
            | Self::BodyTooLarge
            | Self::Message(_) => None,
        }
    }

    fn untrusted_certificate(&self) -> bool {
        match self {
            Self::Network {
                untrusted_certificate,
                ..
            } => *untrusted_certificate,
            Self::Url { source, .. } | Self::Context { source, .. } => {
                source.untrusted_certificate()
            }
            Self::Multi(all) => all.iter().any(Self::untrusted_certificate),
            Self::Status(_) | Self::Backoff { .. } | Self::BodyTooLarge | Self::Message(_) => false,
        }
    }

    /// `errors.As(err, &*http.MaxBytesError)`.
    pub(super) fn is_body_too_large(&self) -> bool {
        match self {
            Self::BodyTooLarge => true,
            Self::Url { source, .. } | Self::Context { source, .. } => source.is_body_too_large(),
            Self::Multi(all) => all.iter().any(Self::is_body_too_large),
            Self::Status(_) | Self::Backoff { .. } | Self::Network { .. } | Self::Message(_) => {
                false
            }
        }
    }

    /// Whether go-containerregistry's retry predicate retries it.
    pub(super) const fn is_temporary(&self) -> bool {
        matches!(
            self,
            Self::Network {
                temporary: true,
                ..
            }
        )
    }
}

impl fmt::Display for Failure {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Status(status) => status.fmt(formatter),
            Self::Url { op, url, source } => write!(formatter, "{op} {}: {source}", quote(url)),
            Self::Backoff { host, class, until } => {
                write!(formatter, "{HOST_BACKOFF}: {host} {class} until {until}")
            }
            Self::Network { text, .. } | Self::Message(text) => formatter.write_str(text),
            Self::Multi(all) => {
                for (index, failure) in all.iter().enumerate() {
                    if index > 0 {
                        formatter.write_str("; ")?;
                    }
                    failure.fmt(formatter)?;
                }
                Ok(())
            }
            Self::BodyTooLarge => formatter.write_str("http: request body too large"),
            Self::Context { prefix, source } => write!(formatter, "{prefix}: {source}"),
        }
    }
}

/// `classifyError`: wraps `failure` in the sentinel callers read. `matched` is whether a
/// credential was matched for `host` before the request; `host` names the registry so a missing
/// credential's text is actionable on its own.
pub(super) fn classify(failure: &Failure, matched: bool, host: &str) -> Error {
    let text = failure.to_string();
    let mut error = if failure.is_backoff() {
        // Already classified: the host is in backoff because it rate-limited Runhold earlier,
        // the same rate_limited condition rather than a transport failure.
        Error {
            host_backoff: true,
            ..Error::new(Kind::RateLimited, text)
        }
    } else if let Some(status) = failure.status() {
        classify_status(status, &text, matched, host)
    } else if failure.is_tls() {
        Error::new(
            Kind::Tls,
            format!("registry certificate not trusted: {text}"),
        )
    } else {
        Error::new(Kind::Transport, format!("registry transport error: {text}"))
    };
    error.body_too_large = failure.is_body_too_large();
    error
}

/// `classifyHTTPError` and `classifyAuthError`.
fn classify_status(status: u16, text: &str, matched: bool, host: &str) -> Error {
    match status {
        401 | 403 if !matched => Error::new(
            Kind::NoCredential,
            format!("no credential configured for registry: {host}: {text}"),
        ),
        401 => Error::new(Kind::AuthFailed, format!("registry auth failed: {text}")),
        403 => Error::new(
            Kind::Forbidden,
            format!("registry token lacks pull permission: {text}"),
        ),
        404 => Error::new(
            Kind::NotFound,
            format!("repository or tag not found: {text}"),
        ),
        429 => Error::new(
            Kind::RateLimited,
            format!("registry rate limit reached: {text}"),
        ),
        _ => Error::new(Kind::Transport, format!("registry transport error: {text}")),
    }
}

/// `http.StatusText`.
pub(super) const fn status_text(status: u16) -> &'static str {
    match status {
        100 => "Continue",
        101 => "Switching Protocols",
        102 => "Processing",
        103 => "Early Hints",
        200 => "OK",
        201 => "Created",
        202 => "Accepted",
        203 => "Non-Authoritative Information",
        204 => "No Content",
        205 => "Reset Content",
        206 => "Partial Content",
        207 => "Multi-Status",
        208 => "Already Reported",
        226 => "IM Used",
        300 => "Multiple Choices",
        301 => "Moved Permanently",
        302 => "Found",
        303 => "See Other",
        304 => "Not Modified",
        305 => "Use Proxy",
        307 => "Temporary Redirect",
        308 => "Permanent Redirect",
        400 => "Bad Request",
        401 => "Unauthorized",
        402 => "Payment Required",
        403 => "Forbidden",
        404 => "Not Found",
        405 => "Method Not Allowed",
        406 => "Not Acceptable",
        407 => "Proxy Authentication Required",
        408 => "Request Timeout",
        409 => "Conflict",
        410 => "Gone",
        411 => "Length Required",
        412 => "Precondition Failed",
        413 => "Request Entity Too Large",
        414 => "Request URI Too Long",
        415 => "Unsupported Media Type",
        416 => "Requested Range Not Satisfiable",
        417 => "Expectation Failed",
        418 => "I'm a teapot",
        421 => "Misdirected Request",
        422 => "Unprocessable Entity",
        423 => "Locked",
        424 => "Failed Dependency",
        425 => "Too Early",
        426 => "Upgrade Required",
        428 => "Precondition Required",
        429 => "Too Many Requests",
        431 => "Request Header Fields Too Large",
        451 => "Unavailable For Legal Reasons",
        500 => "Internal Server Error",
        501 => "Not Implemented",
        502 => "Bad Gateway",
        503 => "Service Unavailable",
        504 => "Gateway Timeout",
        505 => "HTTP Version Not Supported",
        506 => "Variant Also Negotiates",
        507 => "Insufficient Storage",
        508 => "Loop Detected",
        510 => "Not Extended",
        511 => "Network Authentication Required",
        _ => "",
    }
}
