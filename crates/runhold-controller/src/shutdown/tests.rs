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

//! The sequence's order and budgets, on a fake controller and tokio's paused clock: every wait
//! below is virtual time, so the proportions are exact.

use std::future::{Future, pending};
use std::sync::Mutex;
use std::time::Duration;

use tokio::time::{Instant, sleep_until};

use super::{Budgets, Step, StepError, Target, run};
use crate::config::{Log, LogFormat, LogLevel};
use crate::logger::{self, Output, tests::Buffer};

const BUDGETS: Budgets = Budgets {
    grace: Duration::from_secs(30),
    terminal: Duration::from_secs(16),
    reserve: Duration::from_secs(5),
};

/// How each fallible step of the fake behaves.
#[derive(Debug, Clone, Copy, Default)]
enum Behaviour {
    #[default]
    Succeed,
    Fail,
    Hang,
    /// Fails with an open operation named just before the deadline it is given.
    FailNamingAtDeadline,
}

/// A controller that records each step, the time left when it started, and behaves as told.
#[derive(Debug, Default)]
struct Fake {
    steps: Mutex<Vec<(&'static str, Duration)>>,
    http: Behaviour,
    drain: Behaviour,
    wait: Behaviour,
    auditor: Behaviour,
}

impl Fake {
    fn record(&self, step: &'static str, deadline: Instant) {
        let left = deadline.saturating_duration_since(Instant::now());
        self.steps.lock().expect("lock").push((step, left));
    }

    fn names(&self) -> Vec<&'static str> {
        self.steps
            .lock()
            .expect("lock")
            .iter()
            .map(|(name, _)| *name)
            .collect()
    }

    fn left(&self, step: &str) -> Duration {
        self.steps
            .lock()
            .expect("lock")
            .iter()
            .find_map(|(name, left)| (*name == step).then_some(*left))
            .unwrap_or_else(|| panic!("{step} never ran"))
    }

    fn step(
        &self,
        name: &'static str,
        deadline: Instant,
        behaviour: Behaviour,
    ) -> impl Future<Output = Result<(), StepError>> + Send + use<> {
        self.record(name, deadline);
        async move {
            match behaviour {
                Behaviour::Succeed => Ok(()),
                Behaviour::Fail => Err(StepError::Failed(format!("fake {name} failed"))),
                Behaviour::Hang => pending().await,
                Behaviour::FailNamingAtDeadline => {
                    sleep_until(
                        deadline
                            .checked_sub(Duration::from_millis(1))
                            .unwrap_or(deadline),
                    )
                    .await;
                    Err(StepError::Failed(
                        "operations still open (op-stuck)".to_owned(),
                    ))
                }
            }
        }
    }
}

impl Target for Fake {
    fn close_maintenance_admission(&self) {
        self.steps
            .lock()
            .expect("lock")
            .push(("maintenance_admission", Duration::ZERO));
    }

    async fn stop_terminal(&self, deadline: Instant) {
        self.record("terminal", deadline);
    }

    async fn stop_maintenance(&self, deadline: Instant) {
        self.record("maintenance", deadline);
    }

    async fn stop_notifications(&self, deadline: Instant) {
        self.record("notifications", deadline);
    }

    fn shutdown_http(
        &self,
        deadline: Instant,
    ) -> impl Future<Output = Result<(), StepError>> + Send {
        self.step("http", deadline, self.http)
    }

    fn close_admission(&self) {
        self.steps
            .lock()
            .expect("lock")
            .push(("close_admission", Duration::ZERO));
    }

    fn hand_off_operations(&self) {
        self.steps
            .lock()
            .expect("lock")
            .push(("hand_off", Duration::ZERO));
    }

    fn drain_agent_sessions(
        &self,
        deadline: Instant,
    ) -> impl Future<Output = Result<(), StepError>> + Send {
        self.step("drain", deadline, self.drain)
    }

    fn wait_operations(
        &self,
        deadline: Instant,
    ) -> impl Future<Output = Result<(), StepError>> + Send {
        self.step("wait", deadline, self.wait)
    }

    fn close_auditor(
        &self,
        deadline: Instant,
    ) -> impl Future<Output = Result<(), StepError>> + Send {
        self.step("auditor", deadline, self.auditor)
    }
}

const ORDER: [&str; 10] = [
    "maintenance_admission",
    "terminal",
    "maintenance",
    "notifications",
    "http",
    "close_admission",
    "hand_off",
    "drain",
    "wait",
    "auditor",
];

/// Go: `TestRunShutdown_Order`
#[tokio::test(start_paused = true)]
async fn run_shutdown_order() {
    let fake = Fake::default();
    assert_eq!(run(&fake, BUDGETS).await, Ok(()));
    assert_eq!(fake.names(), ORDER);
    assert_eq!(fake.left("terminal"), BUDGETS.terminal);
    assert_eq!(
        Some(fake.left("http")),
        BUDGETS.grace.checked_sub(BUDGETS.reserve)
    );
}

/// Go: `TestRunShutdown_HTTPErrorStillDrainsAndKeepsEveryError`
#[tokio::test(start_paused = true)]
async fn run_shutdown_http_error_still_drains_and_keeps_every_error() {
    let fake = Fake {
        http: Behaviour::Fail,
        drain: Behaviour::Fail,
        wait: Behaviour::Fail,
        auditor: Behaviour::Fail,
        ..Fake::default()
    };
    let error = run(&fake, BUDGETS).await.expect_err("every step failed");
    assert_eq!(fake.names(), ORDER);
    for step in [Step::Http, Step::Drain, Step::Operations, Step::Auditor] {
        assert!(
            error.failed(step).is_some(),
            "{step} is missing from {error}"
        );
    }
    assert_eq!(
        error.to_string(),
        concat!(
            "server shutdown: fake http failed
",
            "drain agent sessions: fake drain failed
",
            "wait for operations: fake wait failed
",
            "close auditor: fake auditor failed",
        )
    );
}

/// Go: `TestRunShutdown_HungHTTPShutdownLeavesTheReserve`
#[tokio::test(start_paused = true)]
async fn run_shutdown_hung_http_shutdown_leaves_the_reserve() {
    let fake = Fake {
        http: Behaviour::Hang,
        ..Fake::default()
    };
    let error = run(&fake, BUDGETS)
        .await
        .expect_err("the HTTP shutdown hung");
    assert_eq!(error.failed(Step::Http), Some(&StepError::TimedOut));
    assert_eq!(fake.names(), ORDER);
    assert_eq!(fake.left("drain"), BUDGETS.reserve);
}

/// Go: `TestRunShutdown_OperationOpenAtTheDeadlineIsNamed`
#[tokio::test(start_paused = true)]
async fn run_shutdown_operation_open_at_the_deadline_is_named() {
    let fake = Fake {
        wait: Behaviour::FailNamingAtDeadline,
        ..Fake::default()
    };
    let buffer = Buffer::default();
    let dispatch = logger::build(
        Log {
            format: LogFormat::Json,
            level: LogLevel::Info,
            include_time: false,
        },
        Output::new(buffer.clone()),
    );
    let _guard = tracing_setup::testing::set_default(&dispatch);
    let started = Instant::now();
    let error = run(&fake, BUDGETS)
        .await
        .expect_err("an operation stayed open");
    assert!(error.to_string().contains("op-stuck"), "{error}");
    let logged = buffer.text();
    assert!(
        logged.contains(
            r#""message":"shutdown","err":"wait for operations: operations still open (op-stuck)""#
        ),
        "the open operation is not logged: {logged}"
    );
    assert!(
        started.elapsed() <= BUDGETS.grace,
        "{:?}",
        started.elapsed()
    );
}

/// Go: `TestRunShutdown_HangingSinkDeliveryIsInterrupted`, on the sequence: an auditor close
/// that hangs is cut at the drain deadline, so the whole call returns within the budget.
#[tokio::test(start_paused = true)]
async fn run_shutdown_hanging_sink_delivery_is_interrupted() {
    let fake = Fake {
        auditor: Behaviour::Hang,
        ..Fake::default()
    };
    let started = Instant::now();
    let error = run(&fake, BUDGETS)
        .await
        .expect_err("the auditor close hung");
    assert_eq!(error.failed(Step::Auditor), Some(&StepError::TimedOut));
    assert_eq!(started.elapsed(), BUDGETS.grace);
}

/// A drain that hangs is cut too, and the wait and the auditor close still run.
#[tokio::test(start_paused = true)]
async fn a_hung_drain_still_runs_the_later_steps() {
    let fake = Fake {
        drain: Behaviour::Hang,
        ..Fake::default()
    };
    let error = run(&fake, BUDGETS).await.expect_err("the drain hung");
    assert_eq!(error.failed(Step::Drain), Some(&StepError::TimedOut));
    assert_eq!(fake.names(), ORDER);
}
