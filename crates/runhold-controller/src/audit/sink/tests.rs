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

use std::net::SocketAddr;
use std::sync::atomic::AtomicUsize;

use axum::body::Bytes;
use axum::http::StatusCode;
use serde_json::Value;
use tokio::io::AsyncReadExt as _;
use tokio::net::TcpListener;
use tokio::sync::{Notify, mpsc::UnboundedReceiver};

use super::*;
use crate::audit::tests::event;
use crate::audit::{AuditPublisher as _, Auditor};
use crate::db::testing::memory;
use crate::hub::testing::{test_clock, wait_for};

/// How long a test waits for an asynchronous delivery.
const WAIT: Duration = Duration::from_secs(2);

/// A webhook endpoint answering `status`, forwarding each body it receives.
async fn webhook(
    status: StatusCode,
) -> (
    String,
    UnboundedReceiver<Value>,
    crate::http::server::HttpServer,
) {
    let (bodies, received) = mpsc::unbounded_channel();
    let router = axum::Router::new().fallback(move |body: Bytes| {
        let bodies = bodies.clone();
        async move {
            let _ = bodies.send(serde_json::from_slice(&body).unwrap_or(Value::Null));
            status
        }
    });
    let (addr, server) = crate::http::server::tests::serve(router).await;
    (format!("http://{addr}/hook"), received, server)
}

fn webhook_sink(url: &str) -> Arc<dyn Sink> {
    Arc::new(WebhookSink::new(url, None).expect("a webhook sink"))
}

/// A sink that hands every delivered event to the test (`countingSink`).
#[derive(Debug)]
struct Counting {
    delivered: mpsc::UnboundedSender<Event>,
}

impl Sink for Counting {
    fn name(&self) -> &'static str {
        "counting"
    }

    fn target(&self) -> &'static str {
        "memory"
    }

    fn deliver<'a>(&'a self, event: &'a Event) -> Delivery<'a> {
        let _ = self.delivered.send(event.clone());
        Box::pin(std::future::ready(Ok(())))
    }

    fn timed_out(&self) -> DeliveryError {
        DeliveryError("timed out".to_owned())
    }
}

fn counting() -> (Arc<dyn Sink>, UnboundedReceiver<Event>) {
    let (delivered, received) = mpsc::unbounded_channel();
    (Arc::new(Counting { delivered }), received)
}

/// Fails unless nothing more arrives within 100 ms.
async fn assert_nothing_more<T: std::fmt::Debug>(received: &mut UnboundedReceiver<T>) {
    if let Ok(Some(more)) = tokio::time::timeout(Duration::from_millis(100), received.recv()).await
    {
        panic!("delivered twice: {more:?}");
    }
}

async fn audit_rows(db: &sqlx::SqlitePool) -> i64 {
    sqlx::query_scalar("SELECT COUNT(*) FROM audit_events")
        .fetch_one(db)
        .await
        .expect("a count")
}

/// An event the database accepts.
fn storable(operation_id: &str) -> Event {
    let mut stored = event("service.restart");
    operation_id.clone_into(&mut stored.operation_id);
    "admin".clone_into(&mut stored.actor);
    "svc-1".clone_into(&mut stored.target_id);
    stored
}

/// Go: `TestSinkAuditor_WebhookDeliversWithOperationID`
#[tokio::test]
async fn webhook_delivers_with_operation_id() {
    let (url, mut bodies, _server) = webhook(StatusCode::OK).await;
    let sinks = SinkAuditor::new(vec![webhook_sink(&url)], &test_clock());
    let auditor = Auditor::new(memory().await, None, Some(sinks));

    auditor.record(&mut storable("op-1")).await.unwrap();

    let payload = tokio::time::timeout(WAIT, bodies.recv())
        .await
        .expect("the webhook received no payload")
        .expect("a body");
    assert_eq!(payload["operationId"], "op-1");
    assert_eq!(payload["action"], "service.restart");
    auditor.close(Instant::now() + WAIT).await.unwrap();
}

/// Go: `TestSinkAuditor_WebhookFailureMarksUnhealthy`
#[tokio::test]
async fn webhook_failure_marks_unhealthy() {
    let (url, _bodies, _server) = webhook(StatusCode::INTERNAL_SERVER_ERROR).await;
    let sinks = SinkAuditor::new(vec![webhook_sink(&url)], &test_clock());

    sinks.fan_out(&storable("op-2"));

    wait_for(WAIT, "the sink to record a delivery attempt", || {
        sinks.status()[0].last_attempt.is_some()
    })
    .await;
    let status = &sinks.status()[0];
    assert!(!status.healthy, "unhealthy after a 500");
    assert_eq!(
        status.last_error,
        format!(
            "audit webhook {url} returned status 500: audit webhook returned non-success status"
        )
    );
    sinks.close(Instant::now() + WAIT).await.unwrap();
}

/// Go: `TestSinkAuditor_InnerFailureSkipsFanout`
#[tokio::test]
async fn inner_failure_skips_fanout() {
    let (sink, mut delivered) = counting();
    let db = memory().await;
    let auditor = Auditor::new(
        db.clone(),
        None,
        Some(SinkAuditor::new(vec![sink], &test_clock())),
    );
    db.close().await;

    let recorded = auditor.record(&mut storable("op-3")).await;

    assert!(recorded.is_err(), "the closed database refused the row");
    auditor.close(Instant::now() + WAIT).await.unwrap();
    assert!(
        delivered.try_recv().is_err(),
        "a failed record must not fan out"
    );
}

/// Go: `TestSinkAuditor_FanoutDeliversWithoutRecording`
#[tokio::test]
async fn fanout_delivers_without_recording() {
    let (sink, mut delivered) = counting();
    let db = memory().await;
    let auditor = Auditor::new(
        db.clone(),
        None,
        Some(SinkAuditor::new(vec![sink], &test_clock())),
    );

    auditor.publish_audit(&storable("op-fanout"));

    let got = tokio::time::timeout(WAIT, delivered.recv())
        .await
        .expect("the sink received no event")
        .expect("an event");
    assert_eq!(got.operation_id, "op-fanout");
    assert_nothing_more(&mut delivered).await;
    assert_eq!(audit_rows(&db).await, 0, "a publish never writes");
    auditor.close(Instant::now() + WAIT).await.unwrap();
}

/// Go: `TestSinkAuditor_RecordDeliversOnce`
#[tokio::test]
async fn record_delivers_once() {
    let (sink, mut delivered) = counting();
    let auditor = Auditor::new(
        memory().await,
        None,
        Some(SinkAuditor::new(vec![sink], &test_clock())),
    );

    auditor.record(&mut storable("op-once")).await.unwrap();

    tokio::time::timeout(WAIT, delivered.recv())
        .await
        .expect("the sink received no event");
    assert_nothing_more(&mut delivered).await;
    auditor.close(Instant::now() + WAIT).await.unwrap();
}

/// Go: `TestParseSyslogAddress`
#[test]
fn parse_syslog_address_takes_udp_and_tcp_only() {
    assert_eq!(
        parse_syslog_address("udp://syslog.local:514"),
        Ok((syslog::Network::Udp, "syslog.local:514".to_owned()))
    );
    assert_eq!(
        parse_syslog_address("tcp://10.0.0.1:601"),
        Ok((syslog::Network::Tcp, "10.0.0.1:601".to_owned()))
    );
    // The texts from a Go run (target/portgen-phase6/audit_zz_portgen_test.go).
    for (address, refusal) in [
        (
            "",
            r#"audit syslog sink: address "" must be of the form udp://host:port or tcp://host:port"#,
        ),
        (
            "syslog.local:514",
            r#"audit syslog sink: address "syslog.local:514" must be of the form udp://host:port or tcp://host:port"#,
        ),
        (
            "http://syslog.local:514",
            r#"audit syslog sink: address "http://syslog.local:514": scheme must be udp or tcp"#,
        ),
    ] {
        let refused = parse_syslog_address(address).expect_err(address);
        assert_eq!(refused.to_string(), refusal);
    }
}

/// Go: `TestSinkAuditor_RealDBPopulatesOperationID`
#[tokio::test]
async fn real_db_populates_operation_id() {
    let (url, mut bodies, _server) = webhook(StatusCode::OK).await;
    let auditor = Auditor::new(
        memory().await,
        None,
        Some(SinkAuditor::new(vec![webhook_sink(&url)], &test_clock())),
    );
    // Left empty on purpose, as the terminal and maintenance callers leave it.
    let mut started = storable("");
    started.target_type = crate::audit::TargetType::Container;
    "c1".clone_into(&mut started.target_id);
    "terminal.start".clone_into(&mut started.action);

    auditor.record(&mut started).await.unwrap();

    let payload = tokio::time::timeout(WAIT, bodies.recv())
        .await
        .expect("the webhook received no payload")
        .expect("a body");
    assert!(
        !started.operation_id.is_empty(),
        "an operation ID is generated"
    );
    assert_eq!(payload["operationId"], started.operation_id.as_str());
    auditor.close(Instant::now() + WAIT).await.unwrap();
}

/// Go: `TestWebhookSink_TargetRedactsCredentials`
#[test]
fn webhook_target_redacts_credentials() {
    let sink = WebhookSink::new("https://user:pass@example.local/audit", None).unwrap();
    assert_eq!(sink.target(), "https://example.local/audit");
}

/// Go: `TestWebhookSink_TargetRedactsQueryToken`
#[test]
fn webhook_target_redacts_query_token() {
    let sink = WebhookSink::new("https://collector.local/hook?token=super-secret", None).unwrap();
    assert_eq!(sink.target(), "https://collector.local/hook");
    // Go's text for a URL with all three (target/portgen-phase6/audit_zz_portgen_test.go).
    assert_eq!(
        redact_url("https://user:pw@hooks.example.com:8443/a/b?token=x#frag"),
        "https://hooks.example.com:8443/a/b"
    );
    assert_eq!(
        redact_url("https://hooks.example.com/a"),
        "https://hooks.example.com/a"
    );
}

/// Go: `TestSinkAuditor_CloseAbandonsBacklog`
#[tokio::test]
async fn close_abandons_backlog() {
    let hits = Arc::new(AtomicUsize::new(0));
    let started = Arc::new(Notify::new());
    let proceed = Arc::new(Notify::new());
    let router = {
        let (hits, started, proceed) = (
            Arc::clone(&hits),
            Arc::clone(&started),
            Arc::clone(&proceed),
        );
        axum::Router::new().fallback(move || {
            let (hits, started, proceed) = (
                Arc::clone(&hits),
                Arc::clone(&started),
                Arc::clone(&proceed),
            );
            async move {
                if hits.fetch_add(1, Ordering::SeqCst) == 0 {
                    started.notify_one();
                }
                proceed.notified().await;
                StatusCode::OK
            }
        })
    };
    let (addr, _server) = crate::http::server::tests::serve(router).await;
    let sinks = Arc::new(SinkAuditor::new(
        vec![webhook_sink(&format!("http://{addr}/hook"))],
        &test_clock(),
    ));
    for _ in 0..20 {
        sinks.fan_out(&storable("op"));
    }
    tokio::time::timeout(WAIT, started.notified())
        .await
        .expect("the first delivery never started");

    let closing = tokio::spawn({
        let sinks = Arc::clone(&sinks);
        async move { sinks.close(Instant::now() + Duration::from_secs(30)).await }
    });
    // The workers are told to stop before the in-flight delivery is released: until then a
    // worker may take the next event, which is not what is pinned here.
    tokio::time::timeout(WAIT, sinks.stop.cancelled())
        .await
        .expect("the close never signalled the workers");
    proceed.notify_one();
    tokio::time::timeout(Duration::from_secs(3), closing)
        .await
        .expect("the close is draining the backlog")
        .unwrap()
        .unwrap();
    assert_eq!(hits.load(Ordering::SeqCst), 1, "the backlog is abandoned");
}

/// A listener that accepts and never answers or reads, forwarding each accepted connection.
async fn silent_listener() -> (SocketAddr, UnboundedReceiver<tokio::net::TcpStream>) {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    let (accepted, received) = mpsc::unbounded_channel();
    tokio::spawn(async move {
        while let Ok((stream, _)) = listener.accept().await {
            // Small buffers on the side that never reads, so the sender fills them sooner.
            let _ = socket2::SockRef::from(&stream).set_recv_buffer_size(4096);
            if accepted.send(stream).is_err() {
                return;
            }
        }
    });
    (addr, received)
}

/// The budget the close is given, and how long past it the close may take.
const CLOSE_BUDGET: Duration = Duration::from_millis(100);
const CLOSE_ALLOWANCE: Duration = Duration::from_millis(100);

/// Go: `TestSinkAuditor_CloseInterruptsAHangingWebhook`
#[tokio::test]
async fn close_interrupts_a_hanging_webhook() {
    let (addr, mut accepted) = silent_listener().await;
    let exited = Arc::new(Notify::new());
    let on_exit: Arc<dyn Fn() + Send + Sync> = {
        let exited = Arc::clone(&exited);
        Arc::new(move || exited.notify_one())
    };
    let sinks = SinkAuditor::with_exit_hook(
        vec![webhook_sink(&format!("http://{addr}/hook"))],
        &test_clock(),
        &on_exit,
    );
    sinks.fan_out(&storable("op-hanging"));
    let mut connection = tokio::time::timeout(Duration::from_secs(5), accepted.recv())
        .await
        .expect("the webhook never received the delivery")
        .expect("a connection");
    // The request reached the peer, which never answers.
    let mut head = [0_u8; 16];
    connection.read_exact(&mut head).await.unwrap();

    let started = Instant::now();
    let closed = sinks.close(Instant::now() + CLOSE_BUDGET).await;

    assert_eq!(closed, Err(CloseError { interrupted: 1 }));
    assert!(
        started.elapsed() <= CLOSE_BUDGET + CLOSE_ALLOWANCE,
        "{:?}",
        started.elapsed()
    );
    tokio::time::timeout(Duration::ZERO, exited.notified())
        .await
        .expect("the close returned before the worker task ended");
    assert!(
        !sinks.status()[0].healthy,
        "an interrupted delivery is not healthy"
    );
}

/// Go: `TestSinkAuditor_CloseInterruptsABlockedSyslogWrite`
#[tokio::test]
async fn close_interrupts_a_blocked_syslog_write() {
    let (addr, mut accepted) = silent_listener().await;
    let sink = Arc::new(SyslogSink::new(&format!("tcp://{addr}"), test_clock()).unwrap());
    let exited = Arc::new(Notify::new());
    let on_exit: Arc<dyn Fn() + Send + Sync> = {
        let exited = Arc::clone(&exited);
        Arc::new(move || exited.notify_one())
    };
    let sinks = SinkAuditor::with_exit_hook(
        vec![Arc::clone(&sink) as Arc<dyn Sink>],
        &test_clock(),
        &on_exit,
    );
    let mut huge = storable("op-blocked");
    // Far more than a loopback socket's buffers together, so a peer that never reads blocks it.
    huge.target_name = "x".repeat(32 << 20);
    sinks.fan_out(&huge);
    let _first = tokio::time::timeout(Duration::from_secs(5), accepted.recv())
        .await
        .expect("the syslog sink never connected")
        .expect("a connection");
    // An ordering barrier over a real window: the delivery must still be running, which with a
    // peer that never reads means its write is blocked.
    tokio::time::sleep(Duration::from_millis(200)).await;
    assert!(
        tokio::time::timeout(Duration::ZERO, exited.notified())
            .await
            .is_err(),
        "the worker ended before the close; the write was never blocked"
    );

    let closed = sinks.close(Instant::now() + CLOSE_BUDGET).await;

    assert_eq!(closed, Err(CloseError { interrupted: 1 }));
    tokio::time::timeout(CLOSE_ALLOWANCE, exited.notified())
        .await
        .expect("the worker task did not end after the close's deadline");
    assert!(!sink.has_connection(), "the broken connection was kept");
    tokio::time::timeout(Duration::from_secs(5), sink.deliver(&storable("op-after")))
        .await
        .expect("the next delivery in time")
        .expect("the next delivery");
    tokio::time::timeout(Duration::from_secs(5), accepted.recv())
        .await
        .expect("the next delivery did not redial")
        .expect("a connection");
}

/// A sink that answers once per event, failing every time.
#[derive(Debug)]
struct Refusing;

impl Sink for Refusing {
    fn name(&self) -> &'static str {
        "refusing"
    }

    fn target(&self) -> &'static str {
        "nowhere"
    }

    fn deliver<'a>(&'a self, _event: &'a Event) -> Delivery<'a> {
        Box::pin(std::future::pending())
    }

    fn timed_out(&self) -> DeliveryError {
        DeliveryError("timed out".to_owned())
    }
}

/// A full queue drops the event and says so: the 256 queued plus the one in flight fit, the rest
/// are counted, and the sink reads unhealthy.
#[tokio::test]
async fn a_full_queue_drops_and_counts() {
    let sinks = SinkAuditor::new(vec![Arc::new(Refusing) as Arc<dyn Sink>], &test_clock());
    sinks.fan_out(&storable("op-0"));
    wait_for(WAIT, "the first delivery to be in flight", || {
        sinks.workers[0].busy.load(Ordering::SeqCst)
    })
    .await;
    for index in 0..QUEUE_SIZE + 3 {
        sinks.fan_out(&storable(&format!("op-{index}")));
    }
    let status = &sinks.status()[0];
    assert_eq!(status.dropped, 3);
    assert!(!status.healthy);
    assert_eq!(
        status.last_error,
        "delivery queue full \u{2014} event dropped"
    );
    assert!(status.last_attempt.is_some());
    assert_eq!(
        sinks
            .close(Instant::now() + Duration::from_millis(10))
            .await,
        Err(CloseError { interrupted: 1 })
    );
    // After the close nothing is queued or counted.
    sinks.fan_out(&storable("op-late"));
    assert_eq!(sinks.status()[0].dropped, 3);
}

/// A syslog line over TCP is Go's: priority, the local time stamp, the host, the tag, the JSON
/// payload, a newline.
#[tokio::test]
async fn a_syslog_line_is_gos() {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    let sink = SyslogSink::new(&format!("tcp://{addr}"), test_clock()).unwrap();
    let mut source = storable("op-line");
    source.prev_state = "running".to_owned();

    let reading = tokio::spawn(async move {
        let (mut stream, _) = listener.accept().await.unwrap();
        let mut line = Vec::new();
        let mut byte = [0_u8; 1];
        while stream.read_exact(&mut byte).await.is_ok() && byte[0] != b'\n' {
            line.push(byte[0]);
        }
        String::from_utf8(line).unwrap()
    });
    sink.deliver(&source).await.unwrap();
    let line = reading.await.unwrap();

    let (head, body) = line.split_once(" runhold-audit: ").expect("the tag");
    assert!(head.starts_with("<30>"), "{head}");
    let payload: Value = serde_json::from_str(body).unwrap();
    assert_eq!(payload["operationId"], "op-line");
    assert_eq!(payload["prevState"], "running");
}

/// A token file's trailing white space is not part of the token, and an unreadable one names
/// the file.
#[test]
fn the_token_file_is_trimmed() {
    use std::io::Write as _;
    let mut file = tempfile::NamedTempFile::new().unwrap();
    file.write_all(b"s3cret \t\r\n").unwrap();
    assert_eq!(
        read_sink_token(file.path()).unwrap(),
        Some("s3cret".to_owned())
    );
    let directory = tempfile::tempdir().unwrap();
    assert_eq!(read_sink_token(Path::new("")).unwrap(), None);
    let missing = directory.path().join("missing");
    let refused = read_sink_token(&missing).unwrap_err().to_string();
    assert!(
        refused.starts_with(&format!(
            "audit webhook sink: read audit sink token file {:?}: ",
            missing.display().to_string()
        )),
        "{refused}"
    );
}

/// An auditor exporting to a counting sink and announcing on a bus, with the bus's subscription.
async fn bus_auditor() -> (
    Auditor,
    UnboundedReceiver<Event>,
    crate::eventbus::Subscription,
) {
    let (sink, delivered) = counting();
    let bus = crate::eventbus::Bus::new();
    let subscription = bus.subscribe();
    let auditor = Auditor::new(
        memory().await,
        Some(bus),
        Some(SinkAuditor::new(vec![sink], &test_clock())),
    );
    (auditor, delivered, subscription)
}

/// Fails unless exactly one event with `operation_id` reaches the sink (`expectOneDelivery`).
async fn expect_one_delivery(delivered: &mut UnboundedReceiver<Event>, operation_id: &str) {
    let got = tokio::time::timeout(WAIT, delivered.recv())
        .await
        .expect("the sink received no event")
        .expect("an event");
    assert_eq!(got.operation_id, operation_id);
    assert_nothing_more(delivered).await;
}

/// A dispatcher-settled event, appended inside the settle transaction and announced only through
/// `publish_audit`, reaches the sinks exactly once.
/// Go: `TestBusAuditor_PublishAuditFansOutOnce`
#[tokio::test]
async fn bus_auditor_publish_audit_fans_out_once() {
    let (auditor, mut delivered, _subscription) = bus_auditor().await;

    auditor.publish_audit(&storable("op-dispatch"));

    expect_one_delivery(&mut delivered, "op-dispatch").await;
    auditor.close(Instant::now() + WAIT).await.unwrap();
}

/// `record` exports once, and the announcement that follows it delivers nothing more.
/// Go: `TestBusAuditor_RecordFansOutOnce`
#[tokio::test]
async fn bus_auditor_record_fans_out_once() {
    let (auditor, mut delivered, _subscription) = bus_auditor().await;

    auditor.record(&mut storable("op-record")).await.unwrap();

    expect_one_delivery(&mut delivered, "op-record").await;
    auditor.close(Instant::now() + WAIT).await.unwrap();
}

/// The bus carries the safe projection, never the event: the before-state holds a terminal's
/// command and the error text a credential (security.md §5.7).
/// Go: `TestBusAuditor_PublishesProjectionWithoutPrevState`
#[tokio::test]
async fn bus_auditor_publishes_the_projection_without_the_prev_state() {
    let bus = crate::eventbus::Bus::new();
    let mut subscription = bus.subscribe();
    let auditor = Auditor::new(memory().await, Some(bus), None);
    let mut terminal = storable("op-terminal");
    "terminal.start".clone_into(&mut terminal.action);
    r#"{"cmd":"mysql -psecret"}"#.clone_into(&mut terminal.prev_state);
    "connect tcp://user:secret@host:2376".clone_into(&mut terminal.error_details);

    auditor.publish_audit(&terminal);

    let published = tokio::time::timeout(WAIT, subscription.recv())
        .await
        .expect("no event published on the bus")
        .expect("an event");
    assert_eq!(published.event_type, crate::eventbus::EventType::AuditEvent);
    let encoded = String::from_utf8(published.to_json().expect("JSON")).expect("text");
    assert!(
        !encoded.to_lowercase().contains("prevstate"),
        "prev_state reached the stream payload: {encoded}"
    );
    assert!(
        !encoded.contains("mysql -psecret"),
        "the terminal command reached the stream payload: {encoded}"
    );
    assert!(
        !encoded.contains("user:secret"),
        "a credential reached the stream payload: {encoded}"
    );
}

/// An event a handler appended in its own transaction (a quarantine acknowledgement, a revoke)
/// is announced by one `publish_audit`, which reaches the browser stream and the sinks once each.
/// Go: `TestBusAuditor_PublishAuditReachesBothChannelsExactlyOnce`
#[tokio::test]
async fn bus_auditor_publish_audit_reaches_both_channels_exactly_once() {
    let (auditor, mut delivered, mut subscription) = bus_auditor().await;
    let mut acknowledgement = storable("op-acknowledge");
    "quarantine.acknowledge".clone_into(&mut acknowledgement.action);

    auditor.publish_audit(&acknowledgement);

    let published = tokio::time::timeout(WAIT, subscription.recv())
        .await
        .expect("the browser stream was told nothing")
        .expect("an event");
    assert_eq!(published.event_type, crate::eventbus::EventType::AuditEvent);
    if let Ok(Some(again)) =
        tokio::time::timeout(Duration::from_millis(100), subscription.recv()).await
    {
        panic!("the browser stream was told twice: {again:?}");
    }
    expect_one_delivery(&mut delivered, "op-acknowledge").await;
    auditor.close(Instant::now() + WAIT).await.unwrap();
}
