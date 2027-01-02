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

//! Go: `email_test.go`, on a scripted SMTP server (`fakeSMTPServer`).

use std::path::PathBuf;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use rcgen::{CertificateParams, KeyPair};
use rustls::pki_types::pem::PemObject as _;
use rustls::pki_types::{CertificateDer, PrivateKeyDer};
use service_kit::tokio_util::sync::CancellationToken;
use tokio::io::{AsyncBufReadExt as _, AsyncRead, AsyncWrite, AsyncWriteExt as _, BufReader};
use tokio::net::TcpListener;
use tokio_rustls::TlsAcceptor;

use super::*;
use crate::notify::EventName;
use crate::notify::testing::note;

/// A connection, before or after STARTTLS.
trait Stream: AsyncRead + AsyncWrite + Unpin + Send {}
impl<T: AsyncRead + AsyncWrite + Unpin + Send> Stream for T {}

/// What the server saw.
#[derive(Debug, Default, Clone)]
struct Seen {
    mail_from: String,
    rcpt_to: Vec<String>,
    body: String,
    auth: bool,
}

/// A scripted SMTP server (`fakeSMTPServer`): EHLO, STARTTLS when it has a certificate, AUTH,
/// MAIL, RCPT, DATA and QUIT, one conversation at a time.
struct FakeSmtp {
    port: u16,
    seen: Arc<Mutex<Seen>>,
}

impl FakeSmtp {
    async fn start(offer_starttls: bool, address: &str) -> Self {
        let listener = TcpListener::bind(address).await.expect("a listener");
        let port = listener.local_addr().expect("its address").port();
        let seen = Arc::new(Mutex::new(Seen::default()));
        let tls = offer_starttls.then(acceptor);
        let record = Arc::clone(&seen);
        tokio::spawn(async move {
            while let Ok((stream, _)) = listener.accept().await {
                let _ = converse(Box::new(stream), tls.clone(), &record).await;
            }
        });
        Self { port, seen }
    }

    fn seen(&self) -> Seen {
        self.seen.lock().expect("lock").clone()
    }
}

/// A TLS acceptor presenting a certificate nobody trusts (`generateTestTLSConfig`).
fn acceptor() -> TlsAcceptor {
    let key = KeyPair::generate().expect("a key");
    let certificate = CertificateParams::new(vec!["127.0.0.1".to_owned()])
        .expect("certificate params")
        .self_signed(&key)
        .expect("a certificate");
    let config = rustls::ServerConfig::builder_with_provider(Arc::new(
        rustls::crypto::aws_lc_rs::default_provider(),
    ))
    .with_safe_default_protocol_versions()
    .expect("versions")
    .with_no_client_auth()
    .with_single_cert(
        vec![CertificateDer::from_pem_slice(certificate.pem().as_bytes()).expect("PEM")],
        PrivateKeyDer::from_pem_slice(key.serialize_pem().as_bytes()).expect("key PEM"),
    )
    .expect("a server config");
    TlsAcceptor::from(Arc::new(config))
}

async fn converse(
    stream: Box<dyn Stream>,
    tls: Option<TlsAcceptor>,
    seen: &Mutex<Seen>,
) -> std::io::Result<()> {
    let mut reader = BufReader::new(stream);
    reader
        .get_mut()
        .write_all(b"220 fake.smtp ESMTP\r\n")
        .await?;
    let mut line = String::new();
    loop {
        line.clear();
        if reader.read_line(&mut line).await? == 0 {
            return Ok(());
        }
        let command = line.trim_end_matches(['\r', '\n']).to_owned();
        let answer: &[u8] = if command.starts_with("EHLO") {
            if tls.is_some() {
                b"250-fake.smtp\r\n250 STARTTLS\r\n"
            } else {
                b"250 fake.smtp\r\n"
            }
        } else if command.starts_with("STARTTLS") {
            reader
                .get_mut()
                .write_all(b"220 2.0.0 ready to start TLS\r\n")
                .await?;
            let Some(acceptor) = &tls else {
                return Ok(());
            };
            let upgraded = acceptor.accept(reader.into_inner()).await?;
            reader = BufReader::new(Box::new(upgraded));
            continue;
        } else if command.starts_with("AUTH") {
            seen.lock().expect("lock").auth = true;
            b"235 2.7.0 authenticated\r\n"
        } else if command.starts_with("MAIL FROM:") {
            seen.lock().expect("lock").mail_from = command;
            b"250 OK\r\n"
        } else if command.starts_with("RCPT TO:") {
            seen.lock().expect("lock").rcpt_to.push(command);
            b"250 OK\r\n"
        } else if command.starts_with("DATA") {
            reader
                .get_mut()
                .write_all(b"354 End data with <CR><LF>.<CR><LF>\r\n")
                .await?;
            let mut body = String::new();
            loop {
                let mut data = String::new();
                if reader.read_line(&mut data).await? == 0 || data == ".\r\n" {
                    break;
                }
                body.push_str(&data);
            }
            seen.lock().expect("lock").body = body;
            b"250 OK\r\n"
        } else if command.starts_with("QUIT") {
            reader.get_mut().write_all(b"221 Bye\r\n").await?;
            return Ok(());
        } else {
            b"500 unrecognized command\r\n"
        };
        reader.get_mut().write_all(answer).await?;
    }
}

/// `testEmailConfig`: TLS required, as the shipped default (difference 35).
fn email_config(host: &str, port: u16, password_file: PathBuf) -> Email {
    Email {
        enabled: true,
        smtp_host: host.to_owned(),
        smtp_port: i64::from(port),
        from: "runhold@example.com".to_owned(),
        to: vec!["admin@example.com".to_owned()],
        password_file,
        allow_plaintext: false,
    }
}

/// [`email_config`] for a local relay that offers no STARTTLS: plain text opted in
/// (`notifications.channels.email.allow_plaintext`, difference 35).
fn plaintext_config(host: &str, port: u16, password_file: PathBuf) -> Email {
    Email {
        allow_plaintext: true,
        ..email_config(host, port, password_file)
    }
}

/// Difference 35: by default a server that offers no STARTTLS is refused after its greeting,
/// before any password, sender or message is sent.
#[tokio::test]
async fn send_without_starttls_is_refused_by_default() {
    let server = FakeSmtp::start(false, "127.0.0.1:0").await;
    let (_dir, password) = crate::auth::tests::write_file(b"hunter2");
    let channel = EmailChannel::new(
        &email_config("127.0.0.1", server.port, password),
        Duration::from_secs(1),
    )
    .expect("an email channel");

    let error = channel
        .send(&CancellationToken::new(), &note(EventName::PruneCompleted))
        .await
        .expect_err("a refusal");

    assert_eq!(
        error.to_string(),
        "smtp starttls 127.0.0.1: the server does not offer STARTTLS, and \
         notifications.channels.email.allow_plaintext is not set"
    );
    let seen = server.seen();
    assert!(!seen.auth);
    assert!(seen.mail_from.is_empty());
    assert!(seen.body.is_empty());
}

/// Go: `TestEmailChannel_SendStartTLSVerificationFailureReturnsError`
#[tokio::test]
async fn send_starttls_verification_failure_returns_error() {
    let server = FakeSmtp::start(true, "127.0.0.1:0").await;
    let channel = EmailChannel::new(
        &email_config("127.0.0.1", server.port, PathBuf::new()),
        Duration::from_secs(1),
    )
    .expect("an email channel");

    let error = channel
        .send(&CancellationToken::new(), &note(EventName::PruneCompleted))
        .await
        .expect_err("an untrusted certificate");

    let text = error.to_string();
    assert!(text.starts_with("smtp starttls 127.0.0.1: "), "{text}");
    // The certificate, judged by the handshake, not a missing provider or version.
    assert!(text.contains("invalid peer certificate"), "{text}");
    assert!(server.seen().mail_from.is_empty());
}

/// Go: `TestEmailChannel_SendWithoutStartTLSSupport`, with plain text opted in (difference 35).
#[tokio::test]
async fn send_without_starttls_support() {
    let server = FakeSmtp::start(false, "127.0.0.1:0").await;
    let channel = EmailChannel::new(
        &plaintext_config("127.0.0.1", server.port, PathBuf::new()),
        Duration::from_secs(1),
    )
    .expect("an email channel");

    channel
        .send(
            &CancellationToken::new(),
            &Notification {
                summary: "prune reclaimed 1.2GB".to_owned(),
                link: "/maintenance/prune?runId=1".to_owned(),
                ..note(EventName::PruneCompleted)
            },
        )
        .await
        .expect("a delivery");

    let seen = server.seen();
    assert_eq!(seen.mail_from, "MAIL FROM:<runhold@example.com>");
    assert_eq!(seen.rcpt_to, ["RCPT TO:<admin@example.com>"]);
    // Go's message, its bare line feeds written as CRLF by the dot writer (portgen).
    assert_eq!(
        seen.body,
        "From: runhold@example.com\r\nTo: admin@example.com\r\nSubject: runhold: \
         prune.completed\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nprune reclaimed \
         1.2GB\r\n\r\n/maintenance/prune?runId=1\r\n"
    );
    assert!(!seen.auth);
}

/// Go: `TestEmailChannel_SendAuthenticatesWhenPasswordConfigured`, with plain text opted in to a
/// localhost relay (difference 35).
#[tokio::test]
async fn send_authenticates_when_password_configured() {
    let server = FakeSmtp::start(false, "127.0.0.1:0").await;
    let (_dir, password) = crate::auth::tests::write_file(b"hunter2\n");
    let channel = EmailChannel::new(
        &plaintext_config("127.0.0.1", server.port, password),
        Duration::from_secs(1),
    )
    .expect("an email channel");

    channel
        .send(&CancellationToken::new(), &note(EventName::PruneCompleted))
        .await
        .expect("a delivery");

    assert!(server.seen().auth);
}

/// `smtp.PlainAuth` refuses to send the password over an unencrypted connection to a server
/// that is no localhost name, before anything is sent, even with plain text opted in.
#[tokio::test]
async fn send_refuses_plain_auth_unencrypted_to_a_remote_name() {
    let server = FakeSmtp::start(false, "127.0.0.2:0").await;
    let (_dir, password) = crate::auth::tests::write_file(b"hunter2");
    let channel = EmailChannel::new(
        &plaintext_config("127.0.0.2", server.port, password),
        Duration::from_secs(1),
    )
    .expect("an email channel");

    let error = channel
        .send(&CancellationToken::new(), &note(EventName::PruneCompleted))
        .await
        .expect_err("a refusal");

    assert_eq!(
        error.to_string(),
        "smtp auth 127.0.0.2: unencrypted connection"
    );
    assert!(!server.seen().auth);
}

/// Go: `TestEmailChannel_SendUnreachableHostReturnsError`
#[tokio::test]
async fn send_unreachable_host_returns_error() {
    let channel = EmailChannel::new(
        &email_config("127.0.0.1", 1, PathBuf::new()),
        Duration::from_millis(200),
    )
    .expect("an email channel");

    let error = channel
        .send(&CancellationToken::new(), &note(EventName::PruneFailed))
        .await
        .expect_err("an unreachable host");

    assert!(
        error
            .to_string()
            .starts_with("dial smtp 127.0.0.1:1: dial tcp 127.0.0.1:1: "),
        "{error}"
    );
}

/// Go: `TestEmailChannel_SendTimesOutWhenServerHangsAfterConnect`
#[tokio::test]
async fn send_times_out_when_server_hangs_after_connect() {
    let listener = TcpListener::bind("127.0.0.1:0").await.expect("a listener");
    let port = listener.local_addr().expect("its address").port();
    let accepted = tokio::spawn(async move { listener.accept().await.map(|(stream, _)| stream) });
    let channel = EmailChannel::new(
        &email_config("127.0.0.1", port, PathBuf::new()),
        Duration::from_millis(100),
    )
    .expect("an email channel");

    let start = tokio::time::Instant::now();
    let error = channel
        .send(&CancellationToken::new(), &note(EventName::PruneFailed))
        .await
        .expect_err("a server that never speaks");

    assert!(
        start.elapsed() < Duration::from_secs(2),
        "{:?}",
        start.elapsed()
    );
    assert_eq!(
        error.to_string(),
        format!("smtp client 127.0.0.1:{port}: use of closed network connection")
    );
    drop(accepted.await);
}

/// Go: `TestEmailChannel_SendMissingPasswordFileReturnsError`
#[test]
fn send_missing_password_file_returns_error() {
    let dir = tempfile::tempdir().expect("a temporary directory");

    let error = EmailChannel::new(
        &Email {
            smtp_host: "127.0.0.1".to_owned(),
            password_file: dir.path().join("missing"),
            ..Email::default()
        },
        Duration::from_secs(1),
    )
    .expect_err("a missing password file");

    assert_eq!(error.0.kind(), std::io::ErrorKind::NotFound);
}

/// Go: `TestEmailChannel_Name`
#[test]
fn name() {
    let channel = EmailChannel::new(
        &Email {
            smtp_host: "127.0.0.1".to_owned(),
            ..Email::default()
        },
        Duration::from_secs(1),
    )
    .expect("an email channel");

    assert_eq!(channel.name(), "email");
}

/// The message as Go's `message` renders it (portgen), before the wire's CRLF.
#[test]
fn the_message_is_gos() {
    let channel = EmailChannel {
        host: String::new(),
        port: 0,
        from: "a@x".to_owned(),
        to: vec!["b@x".to_owned(), "c@x".to_owned()],
        password: String::new(),
        allow_plaintext: false,
        timeout: Duration::ZERO,
    };

    let message = channel.message(&Notification {
        summary: "s & <t>".to_owned(),
        link: "/workloads/svc".to_owned(),
        ..note(EventName::ServiceRolledBack)
    });

    assert_eq!(
        String::from_utf8(message).expect("UTF-8"),
        "From: a@x\r\nTo: b@x, c@x\r\nSubject: runhold: service.rolled_back\r\nContent-Type: \
         text/plain; charset=utf-8\r\n\r\ns & <t>\r\n\r\n/workloads/svc\r\n"
    );
}
