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

//! The report's tests: the ported Go tests, one per Go test (`/// Go: ...`), grouped by the Go
//! file they come from, and the values a Go run printed
//! (`.arl/portgen-phase6/composereport/`), in `go_values`.

mod capability;
mod cli_version;
mod decl_cache;
mod declarations;
mod environment;
mod go_values;

use std::collections::BTreeMap;
use std::fs::FileTimes;
use std::os::unix::fs::PermissionsExt as _;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use clock::FakeClock;
use jiff::{SignedDuration, Timestamp};
use runhold_docker::CallContext;

use super::{Builder, Options};
use crate::compose::probe::{ProbeError, Runner};
use crate::compose::scan::Limits;
use crate::config::ComposeProject;

/// The Compose file every working project has: one service reading `web.env`.
pub(super) const COMPOSE_FILE: &str = "services:\n  web:\n    image: nginx:1.29\n    env_file: \
                                       web.env\n";

/// An endpoint a Compose child can be pinned to. Every test that is not about the endpoint uses
/// it, so those tests observe what they are about rather than the refusal an unset endpoint gives.
pub(super) const TEST_DOCKER_HOST: &str = "unix:///var/run/docker.sock";

/// The full-length ID `container_root` names.
pub(super) const CONTAINER_ID: &str =
    "3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809";

/// What exec reports when the Compose plugin is not installed (`errNoPlugin`).
pub(super) fn no_plugin() -> ProbeError {
    ProbeError::Failed(r#""compose" is not a docker command"#.to_owned())
}

/// What inspecting the agent's own container fails with when the socket is denied
/// (`errSocketDenied`).
pub(super) const SOCKET_DENIED: &str = "permission denied on the Docker socket";

/// One filesystem change a test makes.
pub(super) enum Change<'body> {
    Write {
        body: &'body str,
        mode: u32,
    },
    Mkdir,
    Remove,
    Symlink {
        target: &'body Path,
    },
    Rename {
        from: &'body Path,
    },
    Chmod(u32),
    /// The same inode rewritten, then its mtime put back.
    RewriteKeepingMtime {
        body: &'body str,
    },
}

#[expect(
    clippy::disallowed_methods,
    reason = "the tests write the fixtures the report stamps and scans"
)]
pub(super) fn change(path: &Path, change: &Change<'_>) {
    use std::io::Write as _;
    match change {
        &Change::Write { body, mode } => {
            std::fs::write(path, body).expect("write");
            std::fs::set_permissions(path, std::fs::Permissions::from_mode(mode)).expect("chmod");
        }
        Change::Mkdir => std::fs::create_dir_all(path).expect("mkdir"),
        Change::Remove => {
            if path.is_dir() && !path.is_symlink() {
                std::fs::remove_dir(path).expect("rmdir");
            } else {
                std::fs::remove_file(path).expect("remove");
            }
        }
        &Change::Symlink { target } => std::os::unix::fs::symlink(target, path).expect("symlink"),
        &Change::Rename { from } => std::fs::rename(from, path).expect("rename"),
        &Change::Chmod(mode) => {
            std::fs::set_permissions(path, std::fs::Permissions::from_mode(mode)).expect("chmod");
        }
        &Change::RewriteKeepingMtime { body } => {
            let modified = std::fs::metadata(path)
                .and_then(|found| found.modified())
                .expect("stat");
            // A real elapsed window: kernel timestamps can be as coarse as a scheduler tick, so a
            // rewrite in the same tick as the creation could leave ctime unmoved.
            std::thread::sleep(std::time::Duration::from_millis(20));
            let mut file = std::fs::OpenOptions::new()
                .write(true)
                .open(path)
                .expect("open");
            file.write_all(body.as_bytes()).expect("rewrite");
            file.set_times(
                FileTimes::new()
                    .set_modified(modified)
                    .set_accessed(modified),
            )
            .expect("restore mtime");
        }
    }
}

/// Writes a regular file (`write`).
pub(super) fn write(path: &Path, body: &str) {
    change(path, &Change::Write { body, mode: 0o600 });
}

/// Writes a runnable file (`executable`).
pub(super) fn executable(path: &Path, body: &str) {
    change(path, &Change::Write { body, mode: 0o700 });
}

/// A path as text, as Go's tests hold paths.
pub(super) fn text(path: &Path) -> String {
    path.to_str().expect("a UTF-8 path").to_owned()
}

/// Temporary directories, removed when dropped.
#[derive(Default)]
pub(super) struct Scratch {
    dirs: Vec<tempfile::TempDir>,
}

impl Scratch {
    /// A new empty directory (`t.TempDir`).
    pub(super) fn dir(&mut self) -> PathBuf {
        let dir = tempfile::tempdir().expect("a temporary directory");
        let path = dir.path().to_owned();
        self.dirs.push(dir);
        path
    }

    /// A directory holding a working project's files (`workingProject`), and the project.
    pub(super) fn working_project(&mut self) -> (PathBuf, BTreeMap<String, ComposeProject>) {
        let dir = self.dir();
        write(&dir.join("compose.yaml"), COMPOSE_FILE);
        write(&dir.join("web.env"), "TZ=UTC\n");
        let projects = BTreeMap::from([("media".to_owned(), project("media", &dir))]);
        (dir, projects)
    }

    /// A Compose plugin the probe can resolve (`pluginFixture`, `pinnedPlugin`), so what a test
    /// observes is the builder rather than whichever Compose the machine has. The runner is
    /// faked in every test, so the file is never executed.
    pub(super) fn plugin(&mut self) -> String {
        let path = self.dir().join("docker-compose");
        executable(&path, "#!/bin/sh\n");
        text(&path)
    }

    /// A root that reads as native (`nativeRoot`): no `/.dockerenv`, and both proc files read and
    /// naming no container. Native needs that positive evidence.
    pub(super) fn native_root(&mut self) -> PathBuf {
        let root = self.dir();
        change(&root.join("proc/self"), &Change::Mkdir);
        write(
            &root.join("proc/self/mountinfo"),
            "653 652 0:59 / / rw,relatime - ext4 /dev/sda1 rw\n",
        );
        write(
            &root.join("proc/self/cgroup"),
            "0::/user.slice/user-1000.slice\n",
        );
        root
    }

    /// A root that reads as a container (`containerRoot`): Docker's marker file, and a mount
    /// table naming the container's own directory.
    pub(super) fn container_root(&mut self) -> PathBuf {
        let root = self.dir();
        write(&root.join(".dockerenv"), "");
        change(&root.join("proc/self"), &Change::Mkdir);
        write(
            &root.join("proc/self/mountinfo"),
            &format!(
                "665 657 254:1 /var/lib/docker/containers/{CONTAINER_ID}/resolv.conf \
                 /etc/resolv.conf rw,relatime - ext4 /dev/sda1 rw\n"
            ),
        );
        root
    }

    /// The filesystem's own idea of now: the mtime of a file written this instant. The tests
    /// read no wall clock; what they need is a time relative to the files they write.
    pub(super) fn file_now(&mut self) -> Timestamp {
        let marker = self.dir().join("now");
        write(&marker, "");
        let modified = std::fs::metadata(&marker)
            .and_then(|found| found.modified())
            .expect("stat");
        Timestamp::try_from(modified).expect("a representable time")
    }

    /// A clock a minute past the files written so far, so they are outside the racy window.
    pub(super) fn clock(&mut self) -> FakeClock {
        FakeClock::new(self.file_now() + SignedDuration::from_mins(1))
    }

    /// Options as Go's `build` helper fills them: a fixture plugin, a pinnable endpoint, a
    /// native root and a CLI that answers.
    pub(super) fn options(&mut self, projects: BTreeMap<String, ComposeProject>) -> Options {
        Options {
            projects,
            runner: Arc::new(working_cli),
            plugin_path: self.plugin(),
            root: self.native_root(),
            mounts: None,
            docker_config_dir: String::new(),
            docker_host: TEST_DOCKER_HOST.to_owned(),
            limits: Limits::DEFAULT,
            clock: Arc::new(self.clock()),
        }
    }
}

/// A project of one config file in `dir`.
pub(super) fn project(name: &str, dir: &Path) -> ComposeProject {
    ComposeProject {
        project_name: name.to_owned(),
        working_dir: dir.to_owned(),
        config_files: vec!["compose.yaml".to_owned()],
        env_files: Vec::new(),
        profiles: Vec::new(),
    }
}

/// Answers as a present Compose plugin does (`workingCLI`).
#[expect(clippy::unnecessary_wraps, reason = "a runner answers a Result")]
pub(super) fn working_cli(
    _cx: &CallContext,
    _name: &str,
    _args: &[&str],
) -> Result<Vec<u8>, ProbeError> {
    Ok(b"2.40.0\n".to_vec())
}

/// Answers as a missing plugin does.
pub(super) fn missing_cli(
    _cx: &CallContext,
    _name: &str,
    _args: &[&str],
) -> Result<Vec<u8>, ProbeError> {
    Err(no_plugin())
}

/// Fails as a run whose context ended does (`return nil, ctx.Err()`).
pub(super) fn interrupted_cli(
    cx: &CallContext,
    _name: &str,
    _args: &[&str],
) -> Result<Vec<u8>, ProbeError> {
    Err(ProbeError::Failed(
        cx.err()
            .map_or("not interrupted", |why| why.text())
            .to_owned(),
    ))
}

/// A context already canceled.
pub(super) fn canceled() -> CallContext {
    let cx = CallContext::new();
    cx.cancel();
    cx
}

/// Whether a runner is a [`Runner`], so a closure can be handed in as one.
pub(super) fn runner(run: impl Runner + 'static) -> Arc<dyn Runner> {
    Arc::new(run)
}

/// The builder's capability report for `options` under a fresh context.
pub(super) async fn build(options: Options) -> runhold_protocol::wire::ComposeCapability {
    Builder::new(options).build(&CallContext::new()).await
}
