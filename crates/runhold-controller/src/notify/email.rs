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

//! The email channel (`email.go`): a plain-text message over SMTP, upgraded with STARTTLS,
//! authenticated when a password is configured.
//!
//! The conversation is driven step by step on lettre's connection, as Go's `net/smtp` client drives
//! it, so the steps, their order and their refusals stay Go's: `EHLO localhost`, STARTTLS when
//! advertised, `AUTH PLAIN` sent whatever the server advertises, but refused before it is sent
//! over an unencrypted connection to anything but a localhost name (`smtp.PlainAuth`).
//!
//! One step is not Go's (difference 35): a server that advertises no STARTTLS is refused after
//! its greeting, before any password, address or message, unless
//! `notifications.channels.email.allow_plaintext` opts in, for a relay on a trusted network that
//! offers none. Go sent in plain text to such a server whatever the configuration said.

use std::fmt;
use std::future::Future;
use std::time::Duration;

use lettre::address::Address;
use lettre::transport::smtp::authentication::{Credentials, Mechanism};
use lettre::transport::smtp::client::{AsyncSmtpConnection, TlsParameters, TlsVersion};
use lettre::transport::smtp::commands::{Auth, Data, Mail, Rcpt};
use lettre::transport::smtp::extension::{ClientId, Extension, MailBodyParameter, MailParameter};
use service_kit::tokio_util::sync::CancellationToken;
use tokio::net::TcpStream;
use tokio::time::Instant;

use super::Notification;
use super::channel::{
    Channel, ChannelError, ChannelErrorClass, SecretFileError, Sending, channel_timeout,
    notification_body, read_secret_file,
};
use crate::config::Email;

/// The channel's routing name (`emailChannelName`).
const NAME: &str = "email";

/// The name Go's client greets with (`net/smtp`'s default `localName`).
const HELLO_NAME: &str = "localhost";

/// Why the email channel could not be built.
#[derive(Debug, thiserror::Error)]
#[error("email channel: {0}")]
pub struct EmailBuildError(#[source] pub SecretFileError);

/// The email channel (`EmailChannel`).
pub struct EmailChannel {
    host: String,
    port: i64,
    from: String,
    to: Vec<String>,
    password: String,
    allow_plaintext: bool,
    timeout: Duration,
}

impl fmt::Debug for EmailChannel {
    /// Never the password.
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("EmailChannel")
            .field("host", &self.host)
            .field("port", &self.port)
            .field("allow_plaintext", &self.allow_plaintext)
            .finish_non_exhaustive()
    }
}

/// How one step of the conversation failed: the send's deadline, the notifier's stop, or the
/// step's own error.
enum StepFailure {
    Deadline,
    Stopped,
    Failed(String),
}

impl EmailChannel {
    /// The channel `config` describes, its SMTP password read from `password_file`
    /// (`NewEmailChannel`); a zero `timeout` is the default.
    ///
    /// # Errors
    ///
    /// [`EmailBuildError`] when the password file cannot be read.
    pub fn new(config: &Email, timeout: Duration) -> Result<Self, EmailBuildError> {
        let password = read_secret_file(&config.password_file).map_err(EmailBuildError)?;
        Ok(Self {
            host: config.smtp_host.clone(),
            port: config.smtp_port,
            from: config.from.clone(),
            to: config.to.clone(),
            password,
            allow_plaintext: config.allow_plaintext,
            timeout: channel_timeout(timeout),
        })
    }

    /// `net.JoinHostPort`: an IPv6 literal in brackets.
    fn address(&self) -> String {
        if self.host.contains(':') {
            format!("[{}]:{}", self.host, self.port)
        } else {
            format!("{}:{}", self.host, self.port)
        }
    }

    /// The RFC 5322 plain-text message (`message`). Its bare line feeds become CRLF as Go's
    /// `textproto` dot writer writes them.
    fn message(&self, note: &Notification) -> Vec<u8> {
        let text = format!(
            "From: {}\r\nTo: {}\r\nSubject: runhold: {}\r\nContent-Type: text/plain; \
             charset=utf-8\r\n\r\n{}\r\n",
            self.from,
            self.to.join(", "),
            note.event,
            notification_body(note),
        );
        crlf(text.as_bytes())
    }

    /// The whole conversation, every step bounded by `deadline` and ended by `stop`.
    async fn converse(
        &self,
        note: &Notification,
        deadline: Instant,
        stop: &CancellationToken,
    ) -> Result<(), ChannelError> {
        let addr = self.address();
        let stream = match step(deadline, stop, async {
            TcpStream::connect(&addr)
                .await
                .map_err(|error| error.to_string())
        })
        .await
        {
            Ok(stream) => stream,
            // Go's dialer maps its context's end to errors that read as the context's.
            Err(StepFailure::Deadline) => {
                return Err(ChannelError::new(
                    ChannelErrorClass::Timeout,
                    format!("dial smtp {addr}: dial tcp {addr}: i/o timeout"),
                ));
            }
            Err(StepFailure::Stopped) => {
                return Err(ChannelError::new(
                    ChannelErrorClass::Timeout,
                    format!("dial smtp {addr}: dial tcp {addr}: operation was canceled"),
                ));
            }
            Err(StepFailure::Failed(error)) => {
                return Err(ChannelError::new(
                    ChannelErrorClass::Other,
                    format!("dial smtp {addr}: dial tcp {addr}: {error}"),
                ));
            }
        };
        let hello = ClientId::Domain(HELLO_NAME.to_owned());
        let mut connection = after_dial(
            &format!("smtp client {addr}"),
            step(deadline, stop, async {
                AsyncSmtpConnection::connect_with_transport(Box::new(stream), &hello)
                    .await
                    .map_err(|error| error.to_string())
            })
            .await,
        )?;
        let result = self
            .exchange(&mut connection, &hello, note, deadline, stop)
            .await;
        if result.is_err() {
            // Go's deferred Close: the connection goes without a QUIT.
            connection.abort().await;
        }
        result
    }

    /// STARTTLS (required unless plain text is opted in), AUTH, MAIL, RCPT, DATA and QUIT on an
    /// open connection.
    async fn exchange(
        &self,
        connection: &mut AsyncSmtpConnection,
        hello: &ClientId,
        note: &Notification,
        deadline: Instant,
        stop: &CancellationToken,
    ) -> Result<(), ChannelError> {
        self.secure(connection, hello, deadline, stop).await?;
        if !self.password.is_empty() {
            self.authenticate(connection, deadline, stop).await?;
        }
        let mut parameters = Vec::new();
        if connection
            .server_info()
            .supports_feature(Extension::EightBitMime)
        {
            parameters.push(MailParameter::Body(MailBodyParameter::EightBitMime));
        }
        if connection
            .server_info()
            .supports_feature(Extension::SmtpUtfEight)
        {
            parameters.push(MailParameter::SmtpUtfEight);
        }
        let from = parse_address(&self.from, &format!("smtp mail from {}", self.from))?;
        after_dial(
            &format!("smtp mail from {}", self.from),
            step(deadline, stop, async {
                connection
                    .command(Mail::new(Some(from), parameters))
                    .await
                    .map(drop)
                    .map_err(|error| error.to_string())
            })
            .await,
        )?;
        for recipient in &self.to {
            let label = format!("smtp rcpt to {recipient}");
            let address = parse_address(recipient, &label)?;
            after_dial(
                &label,
                step(deadline, stop, async {
                    connection
                        .command(Rcpt::new(address, Vec::new()))
                        .await
                        .map(drop)
                        .map_err(|error| error.to_string())
                })
                .await,
            )?;
        }
        after_dial(
            "smtp data",
            step(deadline, stop, async {
                connection
                    .command(Data)
                    .await
                    .map(drop)
                    .map_err(|error| error.to_string())
            })
            .await,
        )?;
        let message = self.message(note);
        after_dial(
            "smtp close body",
            step(deadline, stop, async {
                connection
                    .message(&message)
                    .await
                    .map(drop)
                    .map_err(|error| error.to_string())
            })
            .await,
        )?;
        after_dial(
            "smtp quit",
            step(deadline, stop, async {
                connection
                    .quit()
                    .await
                    .map(drop)
                    .map_err(|error| error.to_string())
            })
            .await,
        )
    }

    /// STARTTLS when the server offers it, at TLS 1.2 or later; a server that offers none is
    /// refused unless plain text is opted in (difference 35).
    async fn secure(
        &self,
        connection: &mut AsyncSmtpConnection,
        hello: &ClientId,
        deadline: Instant,
        stop: &CancellationToken,
    ) -> Result<(), ChannelError> {
        if !connection.can_starttls() {
            if self.allow_plaintext {
                return Ok(());
            }
            return Err(ChannelError::new(
                ChannelErrorClass::Other,
                format!(
                    "smtp starttls {}: the server does not offer STARTTLS, and \
                     notifications.channels.email.allow_plaintext is not set",
                    self.host
                ),
            ));
        }
        let tls = TlsParameters::builder(self.host.clone())
            .set_min_tls_version(TlsVersion::Tlsv12)
            .build_rustls()
            .map_err(|error| {
                ChannelError::new(
                    ChannelErrorClass::Other,
                    format!("smtp starttls {}: {error}", self.host),
                )
            })?;
        after_dial(
            &format!("smtp starttls {}", self.host),
            step(deadline, stop, async {
                connection
                    .starttls(tls, hello)
                    .await
                    .map_err(|error| error.to_string())
            })
            .await,
        )
    }

    /// `AUTH PLAIN` as `smtp.PlainAuth` sends it: refused over an unencrypted connection unless
    /// the server is a localhost name, and sent whatever the server advertises.
    async fn authenticate(
        &self,
        connection: &mut AsyncSmtpConnection,
        deadline: Instant,
        stop: &CancellationToken,
    ) -> Result<(), ChannelError> {
        let label = format!("smtp auth {}", self.host);
        if !connection.is_encrypted() && !is_localhost(&self.host) {
            return Err(ChannelError::new(
                ChannelErrorClass::Other,
                format!("{label}: unencrypted connection"),
            ));
        }
        let credentials = Credentials::new(self.from.clone(), self.password.clone());
        let command = Auth::new(Mechanism::Plain, credentials, None).map_err(|error| {
            ChannelError::new(ChannelErrorClass::Other, format!("{label}: {error}"))
        })?;
        after_dial(
            &label,
            step(deadline, stop, async {
                connection
                    .command(command)
                    .await
                    .map(drop)
                    .map_err(|error| error.to_string())
            })
            .await,
        )
    }
}

impl Channel for EmailChannel {
    fn name(&self) -> &str {
        NAME
    }

    fn send<'a>(&'a self, stop: &'a CancellationToken, note: &'a Notification) -> Sending<'a> {
        Box::pin(async move {
            self.converse(note, Instant::now() + self.timeout, stop)
                .await
        })
    }
}

/// Runs one step until `deadline` or `stop`.
async fn step<T>(
    deadline: Instant,
    stop: &CancellationToken,
    work: impl Future<Output = Result<T, String>>,
) -> Result<T, StepFailure> {
    tokio::select! {
        result = tokio::time::timeout_at(deadline, work) => match result {
            Ok(Ok(value)) => Ok(value),
            Ok(Err(error)) => Err(StepFailure::Failed(error)),
            Err(_) => Err(StepFailure::Deadline),
        },
        () = stop.cancelled() => Err(StepFailure::Stopped),
    }
}

/// A step after the dial, worded as Go's: its context closes the connection, so every call
/// blocked on it fails on the closed connection, which Go does not class as a timeout.
fn after_dial<T>(label: &str, result: Result<T, StepFailure>) -> Result<T, ChannelError> {
    result.map_err(|failure| match failure {
        StepFailure::Deadline | StepFailure::Stopped => ChannelError::new(
            ChannelErrorClass::Other,
            format!("{label}: use of closed network connection"),
        ),
        StepFailure::Failed(error) => {
            ChannelError::new(ChannelErrorClass::Other, format!("{label}: {error}"))
        }
    })
}

/// An address lettre's commands take; one it refuses fails the step, as the server would.
fn parse_address(text: &str, label: &str) -> Result<Address, ChannelError> {
    text.parse::<Address>()
        .map_err(|error| ChannelError::new(ChannelErrorClass::Other, format!("{label}: {error}")))
}

/// `smtp.PlainAuth`'s exemption from the encryption requirement (`isLocalhost`).
fn is_localhost(host: &str) -> bool {
    matches!(host, "localhost" | "127.0.0.1" | "::1")
}

/// Every bare line feed as CRLF, as Go's `textproto.Writer.DotWriter` writes a message.
fn crlf(text: &[u8]) -> Vec<u8> {
    let mut out = Vec::with_capacity(text.len() + 8);
    let mut previous = 0_u8;
    for &byte in text {
        if byte == b'\n' && previous != b'\r' {
            out.push(b'\r');
        }
        out.push(byte);
        previous = byte;
    }
    out
}

#[cfg(test)]
mod tests;
