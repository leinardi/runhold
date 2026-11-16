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

//! Go's `cliversion_test.go`: the Compose CLI version is forked for only when the plugin changes,
//! and at least hourly. Linux only in Go, as here: off Linux there is no stamp to cache on.

use std::collections::BTreeMap;
use std::path::Path;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use clock::FakeClock;
use futures_util::future::{BoxFuture, join_all};
use jiff::SignedDuration;
use runhold_docker::CallContext;

use super::{Change, Scratch, TEST_DOCKER_HOST, canceled, change, executable};
use crate::compose::probe::{ProbeError, Runner, require_plugin};
use crate::compose::report::{Builder, Options};
use crate::compose::scan::Limits;

/// One way of replacing the plugin at a path.
type Mutation = fn(&Path);

/// A step a [`ForkCounter`] takes while its next fork runs.
type During = Box<dyn FnOnce() + Send>;

/// Counts `version --short` forks and records which binary each ran (`forkCounter`).
#[derive(Default)]
pub(super) struct ForkCounter {
    paths: Mutex<Vec<String>>,
    during: Mutex<Option<During>>,
    fail: AtomicBool,
    delay: Mutex<Duration>,
}

impl ForkCounter {
    fn forks(&self) -> usize {
        self.paths.lock().expect("lock").len()
    }

    fn last_path(&self) -> String {
        self.paths
            .lock()
            .expect("lock")
            .last()
            .expect("a fork")
            .clone()
    }
}

impl Runner for ForkCounter {
    fn run<'call>(
        &'call self,
        cx: &'call CallContext,
        name: &'call str,
        args: &'call [&'call str],
    ) -> BoxFuture<'call, Result<Vec<u8>, ProbeError>> {
        Box::pin(async move {
            if args.len() != 2 || args[0] != "version" {
                return Ok(Vec::new());
            }
            self.paths.lock().expect("lock").push(name.to_owned());
            let during = self.during.lock().expect("lock").take();
            if let Some(during) = during {
                during();
            }
            let delay = *self.delay.lock().expect("lock");
            if !delay.is_zero() {
                tokio::time::sleep(delay).await;
            }
            if self.fail.load(Ordering::SeqCst) {
                return Err(ProbeError::Failed("exit status 1".to_owned()));
            }
            if let Some(why) = cx.err() {
                return Err(ProbeError::Failed(format!("probe: {}", why.text())));
            }
            Ok(b"2.40.0\n".to_vec())
        })
    }
}

/// A builder over one plugin, its fork counter and its clock (`cliHarness`).
struct CliHarness {
    builder: Builder,
    runner: Arc<ForkCounter>,
    clock: FakeClock,
    plugin: String,
    _scratch: Scratch,
}

impl CliHarness {
    fn new(mut scratch: Scratch, plugin: String) -> Self {
        let runner = Arc::new(ForkCounter::default());
        let clock = scratch.clock();
        let builder = Builder::new(Options {
            projects: BTreeMap::new(),
            runner: Arc::clone(&runner) as Arc<dyn Runner>,
            plugin_path: plugin.clone(),
            root: scratch.native_root(),
            mounts: None,
            docker_config_dir: String::new(),
            docker_host: TEST_DOCKER_HOST.to_owned(),
            limits: Limits::DEFAULT,
            clock: Arc::new(clock.clone()),
        });
        Self {
            builder,
            runner,
            clock,
            plugin,
            _scratch: scratch,
        }
    }

    /// A harness over a freshly installed plugin (`pinnedPlugin`).
    fn pinned() -> Self {
        let mut scratch = Scratch::default();
        let plugin = scratch.plugin();
        Self::new(scratch, plugin)
    }

    async fn build(&self) {
        self.builder.build(&CallContext::new()).await;
    }

    #[track_caller]
    fn require_forks(&self, want: usize, why: &str) {
        assert_eq!(self.runner.forks(), want, "{why}");
    }
}

/// Go: `TestCLIVersionIsProbedOnceWhileThePluginIsUnchanged`
#[tokio::test]
async fn cli_version_is_probed_once_while_the_plugin_is_unchanged() {
    let harness = CliHarness::pinned();
    for _ in 0..5 {
        harness.build().await;
    }
    harness.require_forks(1, "five reports of an unchanged plugin");
    let report = harness.builder.build(&CallContext::new()).await;
    assert_eq!(report.cli_version, "2.40.0", "the cached version");
}

/// Go: `TestCLIVersionIsReprobedWhenThePluginChanges`, one row per subtest: every way of
/// replacing the binary moves its stamp.
#[tokio::test]
async fn cli_version_is_reprobed_when_the_plugin_changes() {
    let cases: [(&str, Mutation); 4] = [
        ("rewritten", |plugin| {
            executable(plugin, "#!/bin/sh\necho a different binary\n");
        }),
        ("chmod", |plugin| change(plugin, &Change::Chmod(0o750))),
        ("replaced by rename", |plugin| {
            let replacement = plugin.with_extension("new");
            executable(&replacement, "#!/bin/sh\n");
            change(plugin, &Change::Rename { from: &replacement });
        }),
        // Same inode, same size, mtime put back: only ctime tells.
        ("rewritten in place with its mtime restored", |plugin| {
            change(plugin, &Change::RewriteKeepingMtime { body: "#!/bin/X\n" });
        }),
    ];
    for (name, mutate) in cases {
        let harness = CliHarness::pinned();
        harness.build().await;
        harness.build().await;
        harness.require_forks(1, &format!("{name}: the plugin has not changed yet"));
        mutate(Path::new(&harness.plugin));
        harness.build().await;
        harness.require_forks(2, &format!("{name}: the plugin changed"));
    }
}

/// Go: `TestCLIVersionFollowsARetargetedSymlink`
#[tokio::test]
async fn cli_version_follows_a_retargeted_symlink() {
    let mut scratch = Scratch::default();
    let dir = scratch.dir();
    let (first, second, link) = (
        dir.join("compose-a"),
        dir.join("compose-b"),
        dir.join("docker-compose"),
    );
    executable(&first, "#!/bin/sh\n");
    executable(&second, "#!/bin/sh\n");
    change(&link, &Change::Symlink { target: &first });

    let harness = CliHarness::new(scratch, super::text(&link));
    harness.build().await;
    harness.build().await;
    harness.require_forks(1, "the link has not moved yet");

    change(&link, &Change::Remove);
    change(&link, &Change::Symlink { target: &second });
    harness.build().await;
    harness.require_forks(2, "the link points at another binary");
}

/// Go: `TestCLIVersionIsNeverCachedFromAFailure`, subtest "the probe failed".
#[tokio::test]
async fn cli_version_is_never_cached_from_a_failed_probe() {
    let harness = CliHarness::pinned();
    harness.runner.fail.store(true, Ordering::SeqCst);
    harness.build().await;
    harness.build().await;
    harness.require_forks(2, "a failed probe must not be cached");
    harness.runner.fail.store(false, Ordering::SeqCst);
    harness.build().await;
    harness.build().await;
    harness.require_forks(3, "the first success is cached");
}

/// Go: `TestCLIVersionIsNeverCachedFromAFailure`, subtest "the probe was interrupted".
#[tokio::test]
async fn cli_version_is_never_cached_from_an_interrupted_probe() {
    let harness = CliHarness::pinned();
    harness.builder.build(&canceled()).await;
    harness.build().await;
    harness.require_forks(2, "an interrupted probe must not be cached");
}

/// Go: `TestCLIVersionIsNotCachedFromARacyStamp`
#[tokio::test]
async fn cli_version_is_not_cached_from_a_racy_stamp() {
    let harness = CliHarness::pinned();
    // Back to the files' own time: the plugin was just written.
    harness.clock.advance(-SignedDuration::from_mins(1));
    harness.build().await;
    harness.build().await;
    harness.require_forks(2, "a racy stamp must not be cached");
}

/// Go: `TestCLIVersionIsReprobedAtLeastHourly`
#[tokio::test]
async fn cli_version_is_reprobed_at_least_hourly() {
    let harness = CliHarness::pinned();
    harness.build().await;
    harness
        .clock
        .advance(SignedDuration::from_hours(1) - SignedDuration::from_secs(1));
    harness.build().await;
    harness.require_forks(1, "inside the hour the cached version stands");
    harness.clock.advance(SignedDuration::from_secs(1));
    harness.build().await;
    harness.require_forks(2, "at the hour the plugin is probed again");
}

/// Go: `TestCLIVersionSharesAColdProbe`: concurrent reports that miss the cache fork once.
#[tokio::test]
async fn cli_version_shares_a_cold_probe() {
    let harness = CliHarness::pinned();
    // Long enough that every report arrives while the fork is in flight.
    *harness.runner.delay.lock().expect("lock") = Duration::from_millis(100);
    let cx = CallContext::new();
    join_all((0..8).map(|_| harness.builder.build(&cx))).await;
    harness.require_forks(1, "concurrent cold reports share one fork");
}

/// Go: `TestCLIVersionProbesThePluginItStamped`: a higher-precedence plugin that appears while
/// the probe runs must not have its version recorded under the plugin that was stamped.
#[tokio::test]
async fn cli_version_probes_the_plugin_it_stamped() {
    let mut scratch = Scratch::default();
    let pinned = scratch.dir().join("docker-compose");
    let pinned_text = super::text(&pinned);
    let Ok(fallback) = require_plugin(&pinned_text) else {
        // Go skips here too: no Compose plugin installed outside the pinned path.
        return;
    };
    let harness = CliHarness::new(scratch, pinned_text.clone());
    *harness.runner.during.lock().expect("lock") =
        Some(Box::new(move || executable(&pinned, "#!/bin/sh\n")));

    harness.build().await;
    harness.require_forks(1, "the first report probes");
    assert_eq!(
        harness.runner.last_path(),
        fallback,
        "the probe ran another binary than the one this report resolved and stamped"
    );

    harness.build().await;
    harness.require_forks(
        2,
        "the pinned plugin appeared, so the next report probes it",
    );
    assert_eq!(harness.runner.last_path(), pinned_text);
}

/// Go: `TestCLIVersionReprobesADifferentResolvedPath`: the cache is keyed on the path as well as
/// its stamp.
#[tokio::test]
async fn cli_version_reprobes_a_different_resolved_path() {
    let harness = CliHarness::pinned();
    harness.build().await;
    harness.build().await;
    harness.require_forks(1, "a stable pinned plugin");

    // The pinned plugin goes away, so resolution falls back to whatever is installed elsewhere.
    change(Path::new(&harness.plugin), &Change::Remove);
    let Ok(fallback) = require_plugin(&harness.plugin) else {
        // Go skips here too: no Compose plugin installed outside the pinned path.
        return;
    };
    harness.build().await;
    harness.require_forks(2, "the resolved path changed");
    assert_eq!(harness.runner.last_path(), fallback);
}
