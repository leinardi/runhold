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

//! The probe's tests: the ported Go tests, one per Go test (`/// Go: ...`), and the values a Go
//! run printed (`.arl/portgen-phase6/composeprobe/`), in `go_values`.

mod cli;
mod environment;
mod exec;
mod go_values;
mod identity;

use std::os::unix::fs::PermissionsExt as _;
use std::path::{Path, PathBuf};

pub(super) use crate::test_support::spawning;

/// A full-length ID, the form the kernel's bookkeeping carries.
pub(super) const CONTAINER_ID: &str =
    "3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809";

/// A temporary directory of fixtures, removed when dropped.
pub(super) struct Fixture {
    dir: tempfile::TempDir,
}

/// What [`put`] creates.
enum Entry<'body> {
    File { body: &'body [u8], mode: u32 },
    Dir,
    Symlink(&'body Path),
}

#[expect(
    clippy::disallowed_methods,
    reason = "the tests write the fixtures the probe reads"
)]
fn put(path: &Path, entry: &Entry<'_>) {
    if let Some(parent) = path.parent() {
        std::fs::create_dir_all(parent).expect("mkdir");
    }
    match entry {
        &Entry::File { body, mode } => {
            std::fs::write(path, body).expect("write");
            std::fs::set_permissions(path, std::fs::Permissions::from_mode(mode)).expect("chmod");
        }
        Entry::Dir => std::fs::create_dir_all(path).expect("mkdir"),
        &Entry::Symlink(target) => std::os::unix::fs::symlink(target, path).expect("symlink"),
    }
}

impl Fixture {
    pub(super) fn new() -> Self {
        Self {
            dir: tempfile::tempdir().expect("a temporary directory"),
        }
    }

    pub(super) fn root(&self) -> &Path {
        self.dir.path()
    }

    pub(super) fn path(&self, name: &str) -> PathBuf {
        self.dir.path().join(name)
    }

    /// The fixture's path of `name` as text, as Go's tests hold paths.
    pub(super) fn text(&self, name: &str) -> String {
        self.path(name).to_str().expect("a UTF-8 path").to_owned()
    }

    /// A file holding `body` with `mode`; its path.
    pub(super) fn file(&self, name: &str, body: &[u8], mode: u32) -> String {
        put(&self.path(name), &Entry::File { body, mode });
        self.text(name)
    }

    /// A runnable script (`executableFixture`); its path.
    pub(super) fn script(&self, name: &str, body: &str) -> String {
        self.file(name, body.as_bytes(), 0o700)
    }

    /// A directory; its path.
    pub(super) fn dir(&self, name: &str) -> String {
        put(&self.path(name), &Entry::Dir);
        self.text(name)
    }

    pub(super) fn symlink(&self, name: &str, target: &Path) {
        put(&self.path(name), &Entry::Symlink(target));
    }

    /// Files under the root, `<dir>` making a directory (`envFixture`, `writeProcFixture`).
    pub(super) fn tree(&self, files: &[(&str, &str)]) {
        for (name, content) in files {
            if *content == "<dir>" {
                self.dir(name);
            } else {
                self.file(name, content.as_bytes(), 0o600);
            }
        }
    }
}

/// `text` with the fixture's root written `<tmp>`, as the Go run printed its paths.
pub(super) fn masked(fixture: &Fixture, text: &str) -> String {
    text.replace(fixture.root().to_str().expect("a UTF-8 path"), "<tmp>")
}
