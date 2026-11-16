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

//! The scan's tests: Go's `composescan_test.go` and `manifest_test.go`, and the differential
//! corpus taken from Go's `Scan`.

mod corpus;
mod manifest;
mod scan;

use std::path::Path;

use runhold_docker::CallContext;
use tempfile::TempDir;

use super::{Error, Findings, Limits, Project, scan};

/// The smallest project this scanner accepts: one service, one image, nothing else.
const BASE_COMPOSE: &str = "services:\n  web:\n    image: nginx:1.29\n";

#[expect(
    clippy::disallowed_methods,
    reason = "a test writes the project it scans"
)]
fn write(path: &Path, content: &[u8]) {
    if let Some(parent) = path.parent() {
        std::fs::create_dir_all(parent).expect("mkdir");
    }
    std::fs::write(path, content).expect("write");
}

#[expect(
    clippy::disallowed_methods,
    reason = "a test lays out the project it scans"
)]
fn mkdir(path: &Path) {
    std::fs::create_dir_all(path).expect("mkdir");
}

fn text(path: &Path) -> String {
    path.to_str().expect("UTF-8 path").to_owned()
}

/// A project of `files` in a new directory, configured with `compose.yaml`.
fn new_project(files: &[(&str, &str)]) -> (TempDir, Project) {
    let dir = tempfile::tempdir().expect("tempdir");
    for (name, content) in files {
        write(&dir.path().join(name), content.as_bytes());
    }
    let project = Project {
        working_dir: text(dir.path()),
        config_files: vec!["compose.yaml".to_owned()],
        env_files: Vec::new(),
    };
    (dir, project)
}

fn scan_with(project: &Project, limits: &Limits) -> Result<Findings, Error> {
    scan(&CallContext::new(), project, limits)
}

fn must_scan(project: &Project) -> Findings {
    scan_with(project, &Limits::DEFAULT).unwrap_or_else(|error| panic!("scan: {error}"))
}

/// Asserts a refusal that mentions `contains` once the project's directories are masked: a
/// temporary directory's name could otherwise supply the words.
fn want_refusal(project: &Project, contains: &str) {
    let error = scan_with(project, &Limits::DEFAULT).expect_err("a refusal");
    assert!(error.is_refused(), "{error} is not a refusal");
    let mut message = error.to_string();
    let parent = Path::new(&project.working_dir)
        .parent()
        .map(text)
        .unwrap_or_default();
    for dir in [project.working_dir.as_str(), parent.as_str()] {
        message = message.replace(dir, "<project>");
    }
    assert!(
        message.contains(contains),
        "refusal {message:?} does not mention {contains:?}, so an operator is not told what to \
         change"
    );
}

/// Asserts the scan found exactly these project-relative paths.
fn want_paths(project: &Project, findings: &Findings, want: &[&str]) {
    let root = resolved(Path::new(&project.working_dir));
    let mut got: Vec<String> = findings
        .paths
        .iter()
        .map(|path| {
            let rel = super::gofs::rel(&root, path).expect("beneath the root");
            assert!(
                !rel.starts_with(".."),
                "path {path:?} is not beneath {root:?}"
            );
            rel
        })
        .collect();
    got.sort_unstable();
    let mut want: Vec<String> = want.iter().map(|path| (*path).to_owned()).collect();
    want.sort_unstable();
    assert_eq!(got, want);
}

fn resolved(path: &Path) -> String {
    text(&std::fs::canonicalize(path).expect("canonicalize"))
}
