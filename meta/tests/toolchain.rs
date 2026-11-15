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
 * Adapted from bitgauge/meta/tests/toolchain.rs at 9be3b0d20765, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The Rust release is one value everywhere it is written, so a bump in one file cannot leave
//! another building, linting or testing with the old one: `rust-toolchain.toml`'s channel and the
//! root `Cargo.toml`'s `workspace.package.rust-version`. The toolchain also lists both musl
//! targets the static release binaries are built for.
//!
//! The pin is rust-common's `repo_meta::toolchain::one_value`; each check is a function of the
//! text, so each is also run on an in-memory copy built to break it. The Go-side pins (Node, the
//! Dockerfiles, `ShellCheck`) stay with Go's `test/toolchain` until the cutover.

use repo_meta::toolchain::{self, PinSource};
use repo_meta::{Problem, report};

const RUST_TOOLCHAIN: &str = "rust-toolchain.toml";
const ROOT_MANIFEST: &str = "Cargo.toml";
/// The release binaries' targets (docs/rust-port.md, difference 12).
const MUSL_TARGETS: [&str; 2] = ["x86_64-unknown-linux-musl", "aarch64-unknown-linux-musl"];

fn read(file: &str) -> String {
    meta::repo().read(file)
}

/// The Rust release problems of a toolchain file and a root manifest.
fn rust_line_problems(toolchain_file: &str, manifest: &str) -> Vec<Problem> {
    toolchain::one_value(
        "Rust release",
        &[
            PinSource::rust_channel(RUST_TOOLCHAIN, toolchain_file),
            PinSource::rust_version(ROOT_MANIFEST, manifest),
        ],
        &[],
    )
}

/// The musl targets a toolchain file does not list.
fn missing_targets(toolchain_file: &str) -> Vec<&'static str> {
    let targets = toolchain::toolchain_targets(toolchain_file);
    MUSL_TARGETS
        .into_iter()
        .filter(|target| !targets.iter().any(|listed| listed == target))
        .collect()
}

/// `text` with its first `from` replaced by `to`; panics when `from` is absent, so a control
/// cannot pass because its mutation missed.
fn mutated(text: &str, from: &str, to: &str) -> String {
    assert!(
        text.contains(from),
        "the control's input does not contain {from:?}"
    );
    text.replacen(from, to, 1)
}

#[test]
fn rust_release_is_one_value() {
    let problems = rust_line_problems(&read(RUST_TOOLCHAIN), &read(ROOT_MANIFEST));
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn toolchain_lists_both_musl_targets() {
    let missing = missing_targets(&read(RUST_TOOLCHAIN));
    assert!(
        missing.is_empty(),
        "{RUST_TOOLCHAIN} does not list {missing:?}"
    );
}

/// The controls: another release in either file, a channel that is not an exact release, and a
/// dropped musl target are each found.
#[test]
fn the_controls_break_each_rule() {
    let toolchain_file = read(RUST_TOOLCHAIN);
    let manifest = read(ROOT_MANIFEST);
    let release = toolchain::rust_release(RUST_TOOLCHAIN, &toolchain_file)
        .unwrap_or_else(|problem| panic!("{problem}"));
    let channel = format!("channel = \"{release}\"");
    let rust_version = format!("rust-version = \"{release}\"");

    for (what, toolchain_text, manifest_text) in [
        (
            "another channel",
            mutated(&toolchain_file, &channel, "channel = \"1.97.0\""),
            manifest.clone(),
        ),
        (
            "a channel that is not an exact release",
            mutated(&toolchain_file, &channel, "channel = \"stable\""),
            manifest.clone(),
        ),
        (
            "another rust-version",
            toolchain_file.clone(),
            mutated(&manifest, &rust_version, "rust-version = \"1.97.0\""),
        ),
        (
            "a rust-version of the language line only",
            toolchain_file.clone(),
            mutated(&manifest, &rust_version, "rust-version = \"1.98\""),
        ),
    ] {
        assert!(
            !rust_line_problems(&toolchain_text, &manifest_text).is_empty(),
            "the control with {what} found nothing"
        );
    }

    for target in MUSL_TARGETS {
        let dropped = mutated(
            &toolchain_file,
            &format!("\"{target}\""),
            "\"x86_64-unknown-linux-gnu\"",
        );
        assert_eq!(missing_targets(&dropped), [target], "dropping {target}");
    }
}
