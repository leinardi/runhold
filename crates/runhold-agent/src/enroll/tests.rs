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

use std::path::Path;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use clock::FakeClock;
use jiff::Timestamp;
use runhold_docker::CallContext;
use tokio::net::TcpListener;

use super::{
    Attempt, BACKOFF_MAX, BACKOFF_MIN, EnrollBody, EnrollError, enroll, retry_after, sleep,
};
use crate::config::{BootstrapToken, Tls};
use crate::state::State;
use crate::test_support::{Answer, SelfSigned, Server};
use crate::tls::client_config;

const TOKEN: &str = "retry-bootstrap-token";

fn body() -> EnrollBody {
    EnrollBody::new(None, || "castor".to_owned())
}

fn attempt(url: &str, tls: &Tls, timeout: Duration) -> Attempt {
    Attempt::new(
        url,
        BootstrapToken::from(TOKEN.to_owned()),
        &body(),
        client_config(tls).expect("TLS settings"),
    )
    .expect("a URL")
    .with_timeout(timeout)
}

fn no_tls() -> Tls {
    Tls {
        ca_file: Path::new("").to_owned(),
        skip_verify: false,
    }
}

fn clock() -> FakeClock {
    FakeClock::new(Timestamp::UNIX_EPOCH)
}

/// The backoff wait, recorded and never slept; `on_sleep` runs first with the call's number.
#[derive(Clone, Default)]
struct Recorder(Arc<Mutex<Vec<Duration>>>);

impl Recorder {
    fn record(&self, delay: Duration) -> usize {
        let mut delays = self.0.lock().expect("lock");
        delays.push(delay);
        delays.len()
    }

    fn delays(&self) -> Vec<Duration> {
        self.0.lock().expect("lock").clone()
    }
}

async fn run(
    cx: &CallContext,
    attempt: &Attempt,
    recorder: &Recorder,
) -> Result<State, EnrollError> {
    enroll(cx, attempt, &clock(), |delay| {
        recorder.record(delay);
        let live = cx.err().is_none();
        async move { live }
    })
    .await
}

fn assert_enrolled(result: Result<State, EnrollError>) {
    let state = result.expect("enrolled");
    assert_eq!(state.agent_id, "agent-1");
    assert_eq!(state.token, "tok-1");
}

/// Go's `assertFatal`: one request, no wait, the recovery named only when the controller may
/// have recorded the enrollment, and never the token.
fn assert_fatal(error: &EnrollError, server: &Server, recorder: &Recorder, may_be_recorded: bool) {
    assert_eq!(server.requests(), 1, "{error}");
    assert_eq!(
        recorder.delays(),
        Vec::<Duration>::new(),
        "{error}: the failure is fatal"
    );
    assert_eq!(error.outcome_unknown(), may_be_recorded, "{error}");
    if may_be_recorded {
        assert!(error.to_string().contains("revoke this agent"), "{error}");
    }
    assert!(!error.to_string().contains(TOKEN), "{error}");
}

/// Go: `TestEnroll_RetriesWhileTheControllerIsNotListening`: the agent comes up before the
/// controller, the first dial is refused, and it enrolls once the controller listens.
#[tokio::test]
async fn enroll_retries_while_the_controller_is_not_listening() {
    let reserved = std::net::TcpListener::bind("127.0.0.1:0").expect("bind");
    let addr = reserved.local_addr().expect("address");
    drop(reserved);
    let server: Arc<Mutex<Option<Server>>> = Arc::default();
    let attempt = attempt(&format!("http://{addr}"), &no_tls(), Duration::from_secs(1));
    let recorder = Recorder::default();
    let cx = CallContext::new();
    let result = enroll(&cx, &attempt, &clock(), |delay| {
        let call = recorder.record(delay);
        let server = Arc::clone(&server);
        async move {
            if call == 1 {
                let listener = TcpListener::bind(addr).await.expect("listen again");
                *server.lock().expect("lock") =
                    Some(Server::on(listener, |_, _| Answer::enrolled()));
            }
            true
        }
    })
    .await;
    assert_enrolled(result);
    assert_eq!(recorder.delays(), [BACKOFF_MIN]);
    let requests = server.lock().expect("lock").as_ref().map(Server::requests);
    assert_eq!(requests, Some(1));
}

/// Go: `TestEnroll_RetriesWhenRateLimited`
#[tokio::test]
async fn enroll_retries_when_rate_limited() {
    let server = Server::http(|index, _| {
        if index == 0 {
            Answer::status(429)
        } else {
            Answer::enrolled()
        }
    })
    .await;
    let recorder = Recorder::default();
    let result = run(
        &CallContext::new(),
        &attempt(&server.url("http"), &no_tls(), Duration::from_secs(1)),
        &recorder,
    )
    .await;
    assert_enrolled(result);
    assert_eq!(server.requests(), 2);
}

/// Go: `TestEnroll_HonoursRetryAfter`: a longer `Retry-After` is waited out, never past the
/// ceiling; a shorter, missing or unreadable one leaves the backoff alone.
#[tokio::test]
async fn enroll_honours_retry_after() {
    const ANSWERS: [&str; 5] = ["30", "", "1", "3600", "garbage"];
    let server = Server::http(|index, _| match ANSWERS.get(index) {
        None => Answer::enrolled(),
        Some(&"") => Answer::status(429),
        Some(value) => Answer::Respond(
            429,
            vec![("Retry-After".to_owned(), (*value).to_owned())],
            String::new(),
        ),
    })
    .await;
    let recorder = Recorder::default();
    let result = run(
        &CallContext::new(),
        &attempt(&server.url("http"), &no_tls(), Duration::from_secs(1)),
        &recorder,
    )
    .await;
    assert_enrolled(result);
    let secs = Duration::from_secs;
    assert_eq!(
        recorder.delays(),
        [secs(30), secs(2), secs(4), BACKOFF_MAX, secs(16)]
    );
}

/// `Retry-After` as Go's `retryafter.Parse` reads it.
#[test]
fn retry_after_reads_seconds_and_dates() {
    let now = "2026-01-01T00:00:00Z".parse::<Timestamp>().expect("a time");
    for (value, want) in [
        ("", 0),
        ("5", 5),
        ("+5", 5),
        ("-5", 0),
        ("0", 0),
        ("05", 5),
        (" 5", 0),
        ("1.5", 0),
        ("Thu, 01 Jan 2026 00:00:10 GMT", 10),
        ("Wed, 31 Dec 2025 23:59:00 GMT", 0),
        ("garbage", 0),
    ] {
        assert_eq!(
            retry_after(value, now),
            Duration::from_secs(want),
            "{value:?}"
        );
    }
}

/// Go: `TestEnroll_BackoffDoublesToItsCeiling`
#[tokio::test]
async fn enroll_backoff_doubles_to_its_ceiling() {
    let server = Server::http(|index, _| {
        if index < 8 {
            Answer::status(429)
        } else {
            Answer::enrolled()
        }
    })
    .await;
    let recorder = Recorder::default();
    let result = run(
        &CallContext::new(),
        &attempt(&server.url("http"), &no_tls(), Duration::from_secs(1)),
        &recorder,
    )
    .await;
    assert_enrolled(result);
    let want: Vec<Duration> = [1, 2, 4, 8, 16, 32, 60, 60]
        .into_iter()
        .map(Duration::from_secs)
        .collect();
    assert_eq!(recorder.delays(), want);
}

/// Go: `TestEnroll_ControllerDecisionsAreFatal`, and a redirect, which is not followed
/// (difference 17).
#[tokio::test]
async fn enroll_controller_decisions_are_fatal() {
    for (status, may_be_recorded) in [
        (401, false),
        (403, false),
        (409, false),
        (500, true),
        (503, true),
        (307, false),
    ] {
        let server = Server::http(move |index, _| {
            if index == 0 {
                Answer::Respond(
                    status,
                    vec![("Location".to_owned(), "/elsewhere".to_owned())],
                    String::new(),
                )
            } else {
                Answer::enrolled()
            }
        })
        .await;
        let recorder = Recorder::default();
        let error = run(
            &CallContext::new(),
            &attempt(&server.url("http"), &no_tls(), Duration::from_secs(1)),
            &recorder,
        )
        .await
        .expect_err("fatal");
        assert_fatal(&error, &server, &recorder, may_be_recorded);
        assert!(error.refused(), "{status}: {error} is not a refusal");
        assert!(
            error.to_string().starts_with(&format!(
                "the controller refused this enrollment (HTTP {status})"
            )),
            "{error}"
        );
    }
}

/// Go: `TestEnroll_ConnectionClosedWithoutAnAnswerIsFatal`
#[tokio::test]
async fn enroll_connection_closed_without_an_answer_is_fatal() {
    let server = Server::http(|_, _| Answer::Close).await;
    let recorder = Recorder::default();
    let error = run(
        &CallContext::new(),
        &attempt(&server.url("http"), &no_tls(), Duration::from_secs(1)),
        &recorder,
    )
    .await
    .expect_err("fatal");
    assert_fatal(&error, &server, &recorder, true);
}

/// Go: `TestEnroll_ControllerThatNeverAnswersIsFatal`
#[tokio::test]
async fn enroll_controller_that_never_answers_is_fatal() {
    let server = Server::http(|_, _| Answer::Hang).await;
    let recorder = Recorder::default();
    let error = run(
        &CallContext::new(),
        &attempt(&server.url("http"), &no_tls(), Duration::from_millis(100)),
        &recorder,
    )
    .await
    .expect_err("fatal");
    assert_fatal(&error, &server, &recorder, true);
    assert!(error.timed_out(), "{error} is not the attempt's timeout");
}

/// Go: `TestEnroll_CancelDuringBackoffReturnsPromptly`, through the real backoff sleep.
#[tokio::test]
async fn enroll_cancel_during_backoff_returns_promptly() {
    let cx = CallContext::new();
    let server = {
        let cx = cx.clone();
        Server::http(move |_, _| {
            let cx = cx.clone();
            tokio::spawn(async move {
                tokio::time::sleep(Duration::from_millis(100)).await;
                cx.cancel();
            });
            Answer::status(429)
        })
        .await
    };
    let started = tokio::time::Instant::now();
    let attempt = attempt(&server.url("http"), &no_tls(), Duration::from_secs(1));
    let error = enroll(&cx, &attempt, &clock(), |delay| sleep(&cx, delay))
        .await
        .expect_err("cancelled");
    assert!(error.cancelled(), "{error}");
    assert_eq!(
        error.to_string(),
        "enrollment abandoned while waiting to retry: context canceled"
    );
    assert!(
        started.elapsed() < BACKOFF_MIN,
        "returned after {:?}",
        started.elapsed()
    );
}

/// Go: `TestClassifySendError_DialTimeoutRetries`: a deadline while still dialing is retried; a
/// TLS handshake that fails or stalls is fatal without the recovery.
#[tokio::test]
async fn classify_send_error_dial_timeout_retries() {
    // A routable address that does not answer: the dial runs into the attempt's deadline.
    let recorder = Recorder::default();
    let cx = CallContext::new();
    let attempt = attempt(
        "http://10.255.255.1:9",
        &no_tls(),
        Duration::from_millis(50),
    );
    let error = enroll(&cx, &attempt, &clock(), |delay| {
        let call = recorder.record(delay);
        async move { call < 2 }
    })
    .await
    .expect_err("abandoned");
    assert_eq!(
        recorder.delays().len(),
        2,
        "{error}: each dial timeout was retried"
    );

    // A TLS server that never answers the handshake: connected, never handed over.
    let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind");
    let addr = listener.local_addr().expect("address");
    let _held = tokio::spawn(async move {
        let mut held = Vec::new();
        while let Ok((tcp, _)) = listener.accept().await {
            held.push(tcp);
        }
    });
    let recorder = Recorder::default();
    let error = run(
        &CallContext::new(),
        &self::attempt(
            &format!("https://{addr}"),
            &no_tls(),
            Duration::from_millis(100),
        ),
        &recorder,
    )
    .await
    .expect_err("fatal");
    assert!(!error.retryable() && !error.outcome_unknown(), "{error}");
    assert_eq!(recorder.delays(), Vec::<Duration>::new());
}

/// Go: `TestEnroll_SucceedsWithConfiguredCA`: enrollment uses `controller.tls`, so a controller
/// with a private certificate is trusted through `ca_file`; the token travels only as the bearer.
#[tokio::test]
async fn enroll_succeeds_with_configured_ca() {
    let certificate = SelfSigned::new();
    let server = Server::https(&certificate, |_, seen| {
        if seen.header("authorization") == Some(&format!("Bearer {TOKEN}"))
            && seen.head.starts_with("POST /api/agents/enroll ")
        {
            Answer::enrolled()
        } else {
            Answer::status(401)
        }
    })
    .await;
    let dir = tempfile::tempdir().expect("tempdir");
    let tls = Tls {
        ca_file: crate::tls::tests::file(&dir, &certificate.pem),
        skip_verify: false,
    };
    let recorder = Recorder::default();
    let result = run(
        &CallContext::new(),
        &attempt(&server.url("wss"), &tls, Duration::from_secs(5)),
        &recorder,
    )
    .await;
    assert_enrolled(result);
    let seen = server.seen();
    let sent: serde_json::Value = serde_json::from_slice(&seen[0].body).expect("JSON");
    assert_eq!(
        sent,
        serde_json::json!({"hostname": "castor", "os": "", "arch": "", "engineVersion": "", "swarmRole": "none"})
    );
    assert_eq!(seen[0].header("content-type"), Some("application/json"));
    assert!(!String::from_utf8_lossy(&seen[0].body).contains(TOKEN));
}

/// Go: `TestEnroll_FailsWithoutConfiguredCA`: without the CA the certificate is refused, and a
/// handshake failure is fatal without the recovery: the controller saw nothing.
#[tokio::test]
async fn enroll_fails_without_configured_ca() {
    let certificate = SelfSigned::new();
    let server = Server::https(&certificate, |_, _| Answer::enrolled()).await;
    let recorder = Recorder::default();
    let error = run(
        &CallContext::new(),
        &attempt(&server.url("https"), &no_tls(), Duration::from_secs(5)),
        &recorder,
    )
    .await
    .expect_err("refused");
    assert!(!error.retryable() && !error.outcome_unknown(), "{error}");
    assert_eq!(server.requests(), 0);
}

/// `skip_verify` without a CA file accepts the self-signed controller.
#[tokio::test]
async fn enroll_with_skip_verify_accepts_any_certificate() {
    let certificate = SelfSigned::new();
    let server = Server::https(&certificate, |_, _| Answer::enrolled()).await;
    let tls = Tls {
        skip_verify: true,
        ..no_tls()
    };
    let recorder = Recorder::default();
    let result = run(
        &CallContext::new(),
        &attempt(&server.url("https"), &tls, Duration::from_secs(5)),
        &recorder,
    )
    .await;
    assert_enrolled(result);
}

/// A pinned CA certificate is trusted as its own chain only for its own name, and a CA
/// certificate the CA file does not hold is not trusted as a leaf.
#[tokio::test]
async fn a_pinned_leaf_is_checked_for_its_name() {
    let certificate = SelfSigned::for_name("controller.example");
    let server = Server::https(&certificate, |_, _| Answer::enrolled()).await;
    let dir = tempfile::tempdir().expect("tempdir");
    let pinned = Tls {
        ca_file: crate::tls::tests::file(&dir, &certificate.pem),
        skip_verify: false,
    };
    let recorder = Recorder::default();
    let error = run(
        &CallContext::new(),
        &attempt(&server.url("https"), &pinned, Duration::from_secs(5)),
        &recorder,
    )
    .await
    .expect_err("refused");
    assert!(error.to_string().contains("NotValidForName"), "{error}");

    let other = SelfSigned::new();
    let server = Server::https(&other, |_, _| Answer::enrolled()).await;
    let error = run(
        &CallContext::new(),
        &attempt(&server.url("https"), &pinned, Duration::from_secs(5)),
        &recorder,
    )
    .await
    .expect_err("refused");
    assert!(
        error.to_string().contains("CaUsedAsEndEntity")
            || error.to_string().contains("UnknownIssuer"),
        "{error}"
    );
    assert_eq!(server.requests(), 0);
}
