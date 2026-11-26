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

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::future::BoxFuture;
use runhold_docker::{CallContext, EngineInfo};

use super::{EngineInfoSource, Probe};

/// Replays its answers in order, the last repeating.
pub(crate) struct Stub {
    answers: Vec<Result<EngineInfo, String>>,
    calls: AtomicUsize,
}

impl Stub {
    pub(crate) fn new(answers: Vec<Result<EngineInfo, String>>) -> Arc<Self> {
        Arc::new(Self {
            answers,
            calls: AtomicUsize::new(0),
        })
    }
}

impl EngineInfoSource for Stub {
    fn info<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> BoxFuture<'call, Result<EngineInfo, String>> {
        let call = self.calls.fetch_add(1, Ordering::SeqCst);
        let answer = self.answers[call.min(self.answers.len() - 1)].clone();
        Box::pin(async move { answer })
    }
}

#[expect(clippy::unnecessary_wraps, reason = "an answer the stub replays")]
pub(crate) fn ok() -> Result<EngineInfo, String> {
    Ok(EngineInfo {
        hostname: "test-host".to_owned(),
        engine_version: "27.0.0".to_owned(),
        ..EngineInfo::default()
    })
}

fn err() -> Result<EngineInfo, String> {
    Err("connection refused".to_owned())
}

/// Go: `TestProbe_InitiallyUnavailable`
#[test]
fn probe_initially_unavailable() {
    let probe = Probe::new(Stub::new(vec![ok()]));
    assert!(!probe.available());
    assert_eq!(probe.snapshot().err_msg, "");
}

/// Go: `TestProbe_Recheck_BecomesAvailable`
#[tokio::test]
async fn probe_recheck_becomes_available() {
    let probe = Probe::new(Stub::new(vec![ok()]));
    let snapshot = probe.recheck(&CallContext::new()).await;
    assert!(snapshot.available);
    assert_eq!(
        snapshot.info.map(|info| info.hostname).as_deref(),
        Some("test-host")
    );
    assert!(probe.available());
}

/// Go: `TestProbe_Recheck_BecomesUnavailable`
#[tokio::test]
async fn probe_recheck_becomes_unavailable() {
    let probe = Probe::new(Stub::new(vec![ok(), err()]));
    probe.recheck(&CallContext::new()).await;
    let snapshot = probe.recheck(&CallContext::new()).await;
    assert!(!snapshot.available);
    assert_eq!(snapshot.err_msg, "connection refused");
    assert!(snapshot.info.is_none());
    assert!(!probe.available());
}

/// Go: `TestProbe_OnChange_FiresOnTransition`
#[tokio::test]
async fn probe_on_change_fires_on_transition() {
    let probe = Probe::new(Stub::new(vec![ok(), ok(), err(), ok()]));
    let calls = Arc::new(Mutex::new(Vec::new()));
    {
        let calls = Arc::clone(&calls);
        probe.on_change(move |snapshot| calls.lock().expect("lock").push(snapshot.available));
    }
    for _ in 0..4 {
        probe.recheck(&CallContext::new()).await;
    }
    assert_eq!(*calls.lock().expect("lock"), [true, false, true]);
}

/// Go: `TestProbe_OnChange_FiresOnFirstFailedCheck`
#[tokio::test]
async fn probe_on_change_fires_on_first_failed_check() {
    let probe = Probe::new(Stub::new(vec![err(), err(), ok()]));
    let calls = Arc::new(Mutex::new(Vec::new()));
    {
        let calls = Arc::clone(&calls);
        probe.on_change(move |snapshot| {
            calls
                .lock()
                .expect("lock")
                .push((snapshot.available, snapshot.err_msg.clone()));
        });
    }
    for _ in 0..3 {
        probe.recheck(&CallContext::new()).await;
    }
    assert_eq!(
        *calls.lock().expect("lock"),
        [
            (false, "connection refused".to_owned()),
            (true, String::new())
        ]
    );
}

/// Go: `TestProbe_WaitAvailable_ReturnImmediatelyWhenAvailable`
#[tokio::test]
async fn probe_wait_available_return_immediately_when_available() {
    let probe = Probe::new(Stub::new(vec![ok()]));
    probe.recheck(&CallContext::new()).await;
    let cx = CallContext::new().with_timeout(Duration::from_millis(100));
    let snapshot = probe.wait_available(&cx).await.expect("available");
    assert!(snapshot.available);
}

/// Go: `TestProbe_WaitAvailable_BlocksUntilAvailable`
#[tokio::test]
async fn probe_wait_available_blocks_until_available() {
    let probe = Probe::new(Stub::new(vec![err(), ok()]));
    probe.recheck(&CallContext::new()).await;
    let cx = CallContext::new().with_timeout(Duration::from_secs(1));
    let recheck = {
        let probe = probe.clone();
        tokio::spawn(async move { probe.recheck(&CallContext::new()).await })
    };
    let snapshot = probe.wait_available(&cx).await.expect("available");
    recheck.await.expect("recheck");
    assert!(snapshot.available);
}

/// Go: `TestProbe_WaitAvailable_RespectsCancelation`
#[tokio::test]
async fn probe_wait_available_respects_cancelation() {
    let probe = Probe::new(Stub::new(vec![err()]));
    probe.recheck(&CallContext::new()).await;
    let cx = CallContext::new();
    cx.cancel();
    assert_eq!(probe.wait_available(&cx).await, None);
}

/// `run`'s schedule: checks at once, then backs off 4, 8, … s while unavailable (the backoff
/// doubles before the first wait, as Go's), and polls every 30 s once available.
#[tokio::test(start_paused = true)]
async fn probe_run_backs_off_then_polls() {
    let stub = Stub::new(vec![err(), err(), err(), ok()]);
    let probe = Probe::new(Arc::clone(&stub) as Arc<dyn EngineInfoSource>);
    let cx = CallContext::new();
    let running = {
        let (probe, cx) = (probe.clone(), cx.clone());
        tokio::spawn(async move { probe.run(&cx).await })
    };
    let calls = || stub.calls.load(Ordering::SeqCst);
    tokio::task::yield_now().await;
    assert_eq!(calls(), 1);
    for (wait, want) in [(4, 2), (8, 3), (16, 4), (30, 5)] {
        tokio::time::sleep(Duration::from_millis(wait * 1000 - 1)).await;
        assert_eq!(calls(), want - 1, "before {wait}s");
        tokio::time::sleep(Duration::from_millis(1)).await;
        tokio::task::yield_now().await;
        assert_eq!(calls(), want, "after {wait}s");
    }
    cx.cancel();
    running.await.expect("run ends");
}

/// `wait_checked` waits for the first completed check, a failed one included, and resolves at
/// once from then on.
#[tokio::test(start_paused = true)]
async fn probe_wait_checked_resolves_once_and_stays_resolved() {
    let probe = Probe::new(Stub::new(vec![err(), ok(), err()]));
    assert!(
        tokio::time::timeout(Duration::from_secs(60), probe.wait_checked())
            .await
            .is_err(),
        "unchecked: still waiting"
    );
    assert!(!probe.snapshot().checked);
    let waiting = {
        let probe = probe.clone();
        tokio::spawn(async move { probe.wait_checked().await })
    };
    probe.recheck(&CallContext::new()).await;
    tokio::time::timeout(Duration::from_secs(60), waiting)
        .await
        .expect("the failed check resolves it")
        .expect("the waiter ends");
    for _ in 0..2 {
        probe.recheck(&CallContext::new()).await;
        tokio::time::timeout(Duration::ZERO, probe.wait_checked())
            .await
            .expect("stays resolved");
        assert!(probe.snapshot().checked);
    }
}
