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

//! The licence-header check (`scripts/check-license-headers.sh`, the `check-license-headers` hook)
//! run in a scratch repository: the Rust sources and configuration files it now governs, and the
//! shape of a provenance line, each with the file that must fail beside the one that must pass.

use std::path::{Path, PathBuf};

use repo_meta::scratch::ScratchRepo;

/// The notice every governed file carries, without its comment markers.
const NOTICE: &[&str] = &[
    "This file is part of Runhold.",
    "",
    "Copyright (c) 2026 Roberto Leinardi",
    "",
    "Runhold is free software: you can redistribute it and/or modify",
    "it under the terms of the GNU General Public License as published by",
    "the Free Software Foundation, either version 3 of the License, or",
    "(at your option) any later version.",
    "",
    "Runhold is distributed in the hope that it will be useful,",
    "but WITHOUT ANY WARRANTY; without even the implied warranty of",
    "MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the",
    "GNU General Public License for more details.",
    "",
    "You should have received a copy of the GNU General Public License",
    "along with Runhold.  If not, see <http://www.gnu.org/licenses/>.",
];

const GOOD_PROVENANCE: &str = "Adapted from bitgauge/src/cli.rs at 9be3b0d20765, originally \
                               GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.";

fn repo_root() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR")).join("..")
}

/// A Rust source with the notice, and `extra` lines after it inside the comment.
fn rust_source(extra: &[&str]) -> String {
    let mut text = String::from("/*\n");
    for line in NOTICE.iter().chain(extra) {
        text.push_str(format!(" * {line}").trim_end());
        text.push('\n');
    }
    text.push_str(" */\n\n//! A module.\n");
    text
}

/// A `#`-commented file with the notice, then `body`.
fn hash_commented(body: &str) -> String {
    let mut text = String::from("#\n");
    for line in NOTICE {
        text.push_str(format!("# {line}").trim_end());
        text.push('\n');
    }
    text.push_str("#\n");
    text.push_str(body);
    text
}

/// Runs the real script in a scratch repository holding it, a Makefile it reads
/// `MK_COMMON_FILES` from (both with their headers) and `files`, all staged: the script checks
/// what git tracks. Whether it passed, and its output.
fn checked(files: &[(&str, &str)]) -> (bool, String) {
    checked_with_makefile("MK_COMMON_FILES := help.mk\n", files)
}

/// [`checked`], with `makefile` as the Makefile's body after its header.
fn checked_with_makefile(makefile: &str, files: &[(&str, &str)]) -> (bool, String) {
    let scratch = ScratchRepo::new();
    let script = std::fs::read_to_string(repo_root().join("scripts/check-license-headers.sh"))
        .unwrap_or_else(|error| panic!("read the licence-header script: {error}"));
    scratch.write("scripts/check-license-headers.sh", &script);
    scratch.write("Makefile", &hash_commented(makefile));
    for (name, content) in files {
        scratch.write(name, content);
    }
    scratch.git(&["add", "--all"]);
    scratch.run(Path::new("bash"), &["scripts/check-license-headers.sh"])
}

fn assert_fails(files: &[(&str, &str)], culprit: &str, why: &str) {
    let (passed, output) = checked(files);
    assert!(!passed, "{why}: the check passed\n{output}");
    assert!(
        output.contains(culprit),
        "{why}: {culprit} is not named\n{output}"
    );
}

fn assert_passes(files: &[(&str, &str)], why: &str) {
    let (passed, output) = checked(files);
    assert!(passed, "{why}: the check failed\n{output}");
}

#[test]
fn a_rust_source_needs_the_header() {
    assert_fails(
        &[("crates/x/src/lib.rs", "//! A module.\n")],
        "crates/x/src/lib.rs",
        "an .rs without the header",
    );
    assert_passes(
        &[("crates/x/src/lib.rs", &rust_source(&[]))],
        "an .rs with the header",
    );
}

#[test]
fn the_rust_configuration_files_need_the_header() {
    for name in [
        "Cargo.toml",
        "crates/x/Cargo.toml",
        "crates/x/clippy.toml",
        "deny.toml",
        "deny-shipped-agent.toml",
        "rustfmt.toml",
        "rust-toolchain.toml",
        ".cargo/config.toml",
    ] {
        assert_fails(
            &[(name, "[package]\nname = \"x\"\n")],
            name,
            &format!("{name} without the header"),
        );
        assert_passes(
            &[(name, &hash_commented("[package]\nname = \"x\"\n"))],
            &format!("{name} with the header"),
        );
    }
    // Another TOML file is not governed.
    assert_passes(
        &[("lychee.toml", "exclude = []\n")],
        "an ungoverned TOML file",
    );
}

#[test]
fn a_provenance_line_has_the_required_shape() {
    assert_passes(
        &[("src/a.rs", &rust_source(&["", GOOD_PROVENANCE]))],
        "a well-formed provenance line",
    );
    for licence in ["MIT", "Apache-2.0"] {
        let line = GOOD_PROVENANCE.replace("GPL-3.0-or-later", licence);
        assert_passes(
            &[("src/a.rs", &rust_source(&["", &line]))],
            &format!("a provenance line with {licence}"),
        );
    }
    let bad = [
        (
            GOOD_PROVENANCE.replace("GPL-3.0-or-later", "BSD-3-Clause"),
            "a licence the sources do not carry",
        ),
        (GOOD_PROVENANCE.replace(" at 9be3b0d20765", ""), "no commit"),
        (
            GOOD_PROVENANCE.replace("9be3b0d20765", "main"),
            "a branch for the commit",
        ),
        (
            GOOD_PROVENANCE.replace("originally ", ""),
            "no \"originally\"",
        ),
        (
            GOOD_PROVENANCE.trim_end_matches('.').to_owned(),
            "no final period",
        ),
    ];
    for (line, why) in &bad {
        assert_fails(&[("src/a.rs", &rust_source(&["", line]))], "src/a.rs", why);
    }
    // The shape holds whatever the comment marker.
    let toml = hash_commented(&format!("# {}\n", bad[0].0));
    assert_fails(
        &[("Cargo.toml", &toml)],
        "Cargo.toml",
        "a bad line in a # comment",
    );
    let toml = hash_commented(&format!("# {GOOD_PROVENANCE}\n"));
    assert_passes(&[("Cargo.toml", &toml)], "a good line in a # comment");
}

/// The files are read many to a process: each is judged on its own lines, whatever its name, and a
/// header that starts past the window, or in part, is missing.
#[test]
fn each_file_is_judged_on_its_own_header() {
    let good = rust_source(&[]);
    let late = format!("{}{good}", "//\n".repeat(30));
    let partial = good.replace("(at your option) any later version", "");
    for (name, content, why) in [
        ("src/b.rs", "", "an empty file"),
        ("src/b.rs", late.as_str(), "a header past the window"),
        ("src/b.rs", partial.as_str(), "a header without its grant"),
        (
            "src/b=c.rs",
            "//! A module.\n",
            "a name awk reads as an assignment",
        ),
        ("src/b c.rs", "//! A module.\n", "a name with a space"),
    ] {
        assert_fails(
            &[("src/a.rs", &good), (name, content), ("src/z.rs", &good)],
            name,
            why,
        );
    }
    assert_passes(
        &[("src/a=b.rs", &good), ("src/b c.rs", &good)],
        "headers in files with such names",
    );
}

/// The make-common files are exempt, and the Makefile's `MK_COMMON_FILES` names them over its
/// continuation lines too (the release files are on the second line); a fragment it does not name,
/// or one named only by another variable, needs the header.
#[test]
fn the_make_common_files_are_read_over_continuation_lines() {
    let fragment = "ifndef X\nendif\n";
    let continued = "MK_COMMON_FILES := help.mk \\\n                   image.mk\n";
    let (passed, output) = checked_with_makefile(continued, &[(".mk/image.mk", fragment)]);
    assert!(
        passed,
        "a fragment named on a continuation line is checked\n{output}"
    );
    let (passed, output) = checked_with_makefile(continued, &[(".mk/local.mk", fragment)]);
    assert!(
        !passed && output.contains(".mk/local.mk"),
        "a fragment the list does not name passes\n{output}"
    );
    let (passed, output) = checked_with_makefile(
        "MK_COMMON_FILES := help.mk\nMK_LOCAL_FILES := image.mk\n",
        &[(".mk/image.mk", fragment)],
    );
    assert!(
        !passed && output.contains(".mk/image.mk"),
        "a fragment named after the list ended passes\n{output}"
    );
}

/// The control that the non-Rust sources did not move: a shell script still needs the header.
#[test]
fn a_shell_script_still_needs_the_header() {
    assert_fails(
        &[("scripts/x.sh", "#!/usr/bin/env bash\necho x\n")],
        "scripts/x.sh",
        "a .sh without the header",
    );
}
