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

//! Go's `environment_test.go`: the agent's own environment is established once per process, and
//! only once it is established completely.

use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::time::Duration;

use futures_util::future::{BoxFuture, join_all};
use runhold_docker::CallContext;

use super::capability::identity_bind;
use super::{Change, SOCKET_DENIED, Scratch, change, write};
use crate::compose::probe::{LookupFailure, Mount, MountLookup};
use crate::compose::report::Builder;

/// Answers the agent's self-inspection with an identity bind over `dir`, counting the lookups and
/// failing while `failing` is set (`countingMounts`).
struct CountingMounts {
    dir: PathBuf,
    calls: AtomicUsize,
    failing: AtomicBool,
    delay: Duration,
}

impl MountLookup for CountingMounts {
    fn mounts<'call>(
        &'call self,
        _cx: &'call CallContext,
        _container_id: &'call str,
    ) -> BoxFuture<'call, Result<Vec<Mount>, LookupFailure>> {
        Box::pin(async move {
            self.calls.fetch_add(1, Ordering::SeqCst);
            if !self.delay.is_zero() {
                // Long enough that every concurrent report arrives while this one is in flight.
                tokio::time::sleep(self.delay).await;
            }
            if self.failing.load(Ordering::SeqCst) {
                return Err(LookupFailure::from(SOCKET_DENIED));
            }
            Ok(identity_bind(&self.dir))
        })
    }
}

/// A containerized builder over a working project, and its lookup (`containerBuilder`).
fn container_builder(scratch: &mut Scratch, delay: Duration) -> (Builder, Arc<CountingMounts>) {
    let (dir, projects) = scratch.working_project();
    let mounts = Arc::new(CountingMounts {
        dir,
        calls: AtomicUsize::new(0),
        failing: AtomicBool::new(false),
        delay,
    });
    let mut options = scratch.options(projects);
    options.root = scratch.container_root();
    options.mounts = Some(Arc::clone(&mounts) as Arc<dyn MountLookup>);
    (Builder::new(options), mounts)
}

#[track_caller]
fn require_eligible(report: &runhold_protocol::wire::ComposeCapability, want: bool) {
    assert!(
        report.projects.len() == 1 && report.projects[0].refresh_eligible == want,
        "projects = {:?}, want one with eligible={want}",
        report.projects
    );
}

/// Go: `TestBuildEstablishesTheEnvironmentOnce`
#[tokio::test]
async fn build_establishes_the_environment_once() {
    let mut scratch = Scratch::default();
    let (builder, mounts) = container_builder(&mut scratch, Duration::ZERO);
    for _ in 0..5 {
        require_eligible(&builder.build(&CallContext::new()).await, true);
    }
    assert_eq!(mounts.calls.load(Ordering::SeqCst), 1, "over five reports");
}

/// Go: `TestBuildSharesAColdDetection`: overlapping heartbeats of an old and a new session still
/// inspect once.
#[tokio::test]
async fn build_shares_a_cold_detection() {
    let mut scratch = Scratch::default();
    let (builder, mounts) = container_builder(&mut scratch, Duration::from_millis(100));
    let cx = CallContext::new();
    join_all((0..8).map(|_| builder.build(&cx))).await;
    assert_eq!(
        mounts.calls.load(Ordering::SeqCst),
        1,
        "across 8 concurrent cold reports"
    );
}

/// Go: `TestBuildRetriesAFailedDetection`: a failed self-inspection is used for its own report,
/// where it is refused, and never kept.
#[tokio::test]
async fn build_retries_a_failed_detection() {
    let mut scratch = Scratch::default();
    let (builder, mounts) = container_builder(&mut scratch, Duration::ZERO);
    mounts.failing.store(true, Ordering::SeqCst);
    require_eligible(&builder.build(&CallContext::new()).await, false);
    require_eligible(&builder.build(&CallContext::new()).await, false);
    assert_eq!(mounts.calls.load(Ordering::SeqCst), 2, "never cached");
    mounts.failing.store(false, Ordering::SeqCst);
    require_eligible(&builder.build(&CallContext::new()).await, true);
    require_eligible(&builder.build(&CallContext::new()).await, true);
    assert_eq!(
        mounts.calls.load(Ordering::SeqCst),
        3,
        "retried once more, then kept"
    );
}

/// Go: `TestBuildRefusesAnUndeterminedEnvironment`: an agent that cannot read its own
/// `/proc/self` is not assumed native, and the answer is never kept.
#[tokio::test]
async fn build_refuses_an_undetermined_environment() {
    let mut scratch = Scratch::default();
    let (_, projects) = scratch.working_project();
    let mut options = scratch.options(projects);
    let mountinfo = options.root.join("proc/self/mountinfo");
    // A directory where the file should be: it exists and cannot be read, whoever runs the test.
    change(&mountinfo, &Change::Remove);
    change(&mountinfo, &Change::Mkdir);
    options.mounts = None;
    let builder = Builder::new(options);

    let report = builder.build(&CallContext::new()).await;
    require_eligible(&report, false);
    assert!(
        report.projects[0]
            .reason
            .contains("could not establish whether it runs in a container"),
        "{:?}",
        report.projects[0].reason
    );

    change(&mountinfo, &Change::Remove);
    write(
        &mountinfo,
        "653 652 0:59 / / rw,relatime - ext4 /dev/sda1 rw\n",
    );
    require_eligible(&builder.build(&CallContext::new()).await, true);
}
