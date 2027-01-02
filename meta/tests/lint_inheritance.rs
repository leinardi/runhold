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
 * Adapted from bitgauge/meta/tests/lint_inheritance.rs at 9be3b0d20765, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The lint set and the lint boundary reach every crate they should, and only those.
//!
//! - The shared lint set is declared once, in the root `[workspace.lints]`, and a member only obeys
//!   it when its own manifest opts in: `[lints]` is not inherited by workspace members.
//! - The boundary's lists live in clippy configuration files, and clippy reads the one nearest to
//!   each crate's manifest. There is no root `clippy.toml`: each of the four product crates has
//!   its own with every production ban (and `runhold-docker` the bollard mutations as well), and
//!   `meta` and `testenv` have their own with none.
//! - A scratch crate under a product crate's `clippy.toml` with a file write in a plain module
//!   fails clippy, which proves the bans are live and not only listed.
//!
//! The workspace half is rust-common's `repo_meta::workspace`, run with this workspace's members;
//! the clippy files are Runhold's own lint boundary (docs/features/technical-stack/rust.md, Lint
//! boundary). Each check is a function of the files, so each is also run on input built to break
//! it.

use std::fs;

use meta::cargo;
use repo_meta::workspace;
use repo_meta::{report, strings};
use toml::Table;

/// The workspace members, exactly and in order.
const MEMBERS: &[&str] = &[
    "crates/runhold-protocol",
    "crates/runhold-docker",
    "crates/runhold-agent",
    "crates/runhold-controller",
    "meta",
    "testenv",
    "contract",
];

/// The product crates, each with its own `clippy.toml` carrying the production bans.
const PRODUCT_CRATES: &[&str] = &[
    "crates/runhold-protocol",
    "crates/runhold-docker",
    "crates/runhold-agent",
    "crates/runhold-controller",
];

/// The test crates, each with its own `clippy.toml` carrying none.
const TEST_CRATES: &[&str] = &["meta", "testenv", "contract"];

/// Every method a product crate's `clippy.toml` must disallow: the file writes, the wall clock and
/// the process spawns.
const PRODUCTION_METHOD_BANS: &[&str] = &[
    "std::fs::write",
    "std::fs::File::create",
    "std::fs::File::create_new",
    "std::fs::OpenOptions::open",
    "std::fs::create_dir",
    "std::fs::create_dir_all",
    "std::fs::remove_file",
    "std::fs::remove_dir",
    "std::fs::remove_dir_all",
    "std::fs::rename",
    "std::time::SystemTime::now",
    "std::time::Instant::now",
    "jiff::Timestamp::now",
    "jiff::ZonedDateTime::now",
    "std::process::Command::new",
    "tokio::process::Command::new",
];

/// Every macro a product crate's `clippy.toml` must disallow.
const PRODUCTION_MACRO_BANS: &[&str] = &[
    "std::print",
    "std::println",
    "std::eprint",
    "std::eprintln",
    "std::dbg",
];

/// The bollard calls `runhold-docker`'s `clippy.toml` must also disallow, the `IaC` mutation
/// review: every bollard 0.22.0 call that changes Docker state. The reads, the streams (logs,
/// stats, events, attach, wait) and the exports are not on it.
const BOLLARD_MUTATIONS: &[&str] = &[
    "bollard::Docker::build_image",
    "bollard::Docker::cancel_build",
    "bollard::Docker::commit_container",
    "bollard::Docker::connect_network",
    "bollard::Docker::create_checkpoint",
    "bollard::Docker::create_config",
    "bollard::Docker::create_container",
    "bollard::Docker::create_exec",
    "bollard::Docker::create_image",
    "bollard::Docker::create_network",
    "bollard::Docker::create_plugin",
    "bollard::Docker::create_secret",
    "bollard::Docker::create_service",
    "bollard::Docker::create_volume",
    "bollard::Docker::delete_checkpoint",
    "bollard::Docker::delete_config",
    "bollard::Docker::delete_node",
    "bollard::Docker::delete_secret",
    "bollard::Docker::delete_service",
    "bollard::Docker::disable_plugin",
    "bollard::Docker::disconnect_network",
    "bollard::Docker::enable_plugin",
    "bollard::Docker::import_image",
    "bollard::Docker::import_image_stream",
    "bollard::Docker::init_swarm",
    "bollard::Docker::install_plugin",
    "bollard::Docker::join_swarm",
    "bollard::Docker::kill_container",
    "bollard::Docker::leave_swarm",
    "bollard::Docker::pause_container",
    "bollard::Docker::prune_build",
    "bollard::Docker::prune_containers",
    "bollard::Docker::prune_images",
    "bollard::Docker::prune_networks",
    "bollard::Docker::prune_volumes",
    "bollard::Docker::push_image",
    "bollard::Docker::push_plugin",
    "bollard::Docker::remove_container",
    "bollard::Docker::remove_image",
    "bollard::Docker::remove_network",
    "bollard::Docker::remove_plugin",
    "bollard::Docker::remove_volume",
    "bollard::Docker::rename_container",
    "bollard::Docker::resize_container_tty",
    "bollard::Docker::resize_exec",
    "bollard::Docker::restart_container",
    "bollard::Docker::set_plugin_config",
    "bollard::Docker::start_container",
    "bollard::Docker::start_exec",
    "bollard::Docker::stop_container",
    "bollard::Docker::tag_image",
    "bollard::Docker::unpause_container",
    "bollard::Docker::update_config",
    "bollard::Docker::update_container",
    "bollard::Docker::update_node",
    "bollard::Docker::update_secret",
    "bollard::Docker::update_service",
    "bollard::Docker::update_swarm",
    "bollard::Docker::upgrade_plugin",
    "bollard::Docker::upload_to_container",
    "bollard::Docker::upload_to_container_streaming",
];

/// Paths that must stay allowed: the injected clock's source follows tokio's paused clock.
const MUST_STAY_ALLOWED: &[&str] = &["tokio::time::Instant::now"];

const DOCKER_CRATE: &str = "crates/runhold-docker";

fn parse(text: &str, origin: &str) -> Table {
    text.parse::<Table>()
        .unwrap_or_else(|error| panic!("parse {origin}: {error}"))
}

fn read_toml(relative: &str) -> Table {
    parse(&meta::repo().read(relative), relative)
}

fn clippy_config(member: &str) -> String {
    format!("{member}/clippy.toml")
}

/// The `path` of every entry of a clippy configuration list such as `disallowed-methods`.
fn listed_paths(config: &Table, key: &str) -> Vec<String> {
    config
        .get(key)
        .and_then(toml::Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|entry| {
            entry
                .as_str()
                .or_else(|| entry.get("path").and_then(toml::Value::as_str))
                .map(str::to_owned)
        })
        .collect()
}

fn allows_unwrap_and_expect_in_tests(origin: &str, config: &Table) -> Vec<String> {
    ["allow-unwrap-in-tests", "allow-expect-in-tests"]
        .into_iter()
        .filter(|key| config.get(*key).and_then(toml::Value::as_bool) != Some(true))
        .map(|key| format!("{origin} must set {key} = true"))
        .collect()
}

/// What is wrong with a product crate's `clippy.toml`, if anything; `mutations` adds the bollard
/// calls to the required bans.
fn product_config_problems(origin: &str, config: &Table, mutations: bool) -> Vec<String> {
    let methods = listed_paths(config, "disallowed-methods");
    let macros = listed_paths(config, "disallowed-macros");
    let required_methods =
        PRODUCTION_METHOD_BANS
            .iter()
            .chain(if mutations { BOLLARD_MUTATIONS } else { &[] });
    let mut problems: Vec<String> = required_methods
        .filter(|path| !methods.iter().any(|listed| listed == *path))
        .map(|path| format!("{origin} does not disallow the method {path}"))
        .collect();
    problems.extend(
        PRODUCTION_MACRO_BANS
            .iter()
            .filter(|path| !macros.iter().any(|listed| listed == *path))
            .map(|path| format!("{origin} does not disallow the macro {path}")),
    );
    problems.extend(
        MUST_STAY_ALLOWED
            .iter()
            .filter(|path| methods.iter().any(|listed| listed == *path))
            .map(|path| format!("{origin} disallows {path}, the injected clock's source")),
    );
    if !mutations {
        problems.extend(
            BOLLARD_MUTATIONS
                .iter()
                .filter(|path| methods.iter().any(|listed| listed == *path))
                .map(|path| {
                    format!("{origin} disallows {path}; only {DOCKER_CRATE} links bollard")
                }),
        );
    }
    problems.extend(allows_unwrap_and_expect_in_tests(origin, config));
    problems
}

/// What is wrong with a test crate's `clippy.toml`, if anything: it carries no boundary list.
fn test_config_problems(origin: &str, config: &Table) -> Vec<String> {
    let mut problems: Vec<String> = [
        "disallowed-methods",
        "disallowed-macros",
        "disallowed-types",
    ]
    .into_iter()
    .filter(|key| config.contains_key(*key))
    .map(|key| format!("{origin} sets {key}; the test crates carry no production bans"))
    .collect();
    problems.extend(allows_unwrap_and_expect_in_tests(origin, config));
    problems
}

#[test]
fn root_manifest_declares_the_workspace_lints() {
    let problems = workspace::root_lint_problems(&read_toml("Cargo.toml"));
    assert!(problems.is_empty(), "{}", report(&problems));
}

/// Every member, listed explicitly and exactly as [`MEMBERS`], opts into the workspace lints
/// (`lint_opt_in` also checks the root's lint tables).
#[test]
fn every_workspace_member_opts_into_the_workspace_lints() {
    let problems = workspace::lint_opt_in(&meta::repo(), Some(MEMBERS));
    assert!(problems.is_empty(), "{}", report(&problems));
}

#[test]
fn product_clippy_configs_carry_every_production_ban() {
    let mut problems = Vec::new();
    for member in PRODUCT_CRATES {
        let origin = clippy_config(member);
        problems.extend(product_config_problems(
            &origin,
            &read_toml(&origin),
            *member == DOCKER_CRATE,
        ));
    }
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

#[test]
fn test_crates_have_their_own_clippy_config_without_the_bans() {
    let mut problems = Vec::new();
    for member in TEST_CRATES {
        let origin = clippy_config(member);
        problems.extend(test_config_problems(&origin, &read_toml(&origin)));
    }
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// Only the six configuration files of the boundary exist: a root one would govern any crate
/// that lost its own, a `.clippy.toml` beside one of them would replace it, and one anywhere else
/// would govern nothing yet look as if it did.
#[test]
fn no_other_clippy_configuration_exists() {
    let mut found = meta::repo().tracked_or_new(&["*clippy.toml"]);
    found.sort();
    let mut expected: Vec<String> = MEMBERS.iter().map(|member| clippy_config(member)).collect();
    expected.sort();
    assert_eq!(found, expected, "unexpected clippy configuration files");
}

/// Negative control: a root without the lint tables is refused.
#[test]
fn a_root_without_the_lint_tables_is_refused() {
    let missing = parse("[workspace]\nmembers = [\"meta\"]\n", "fixture");
    assert_eq!(
        strings(&workspace::root_lint_problems(&missing)),
        ["the root Cargo.toml has no [workspace.lints] table"]
    );
}

/// Negative control: a member that does not opt in, one that opts out, a glob and a member list
/// that is not the expected one are each refused.
#[test]
fn a_member_without_the_opt_in_is_refused() {
    let root = parse(
        "[workspace]\nmembers = [\"crates/runhold-protocol\", \"crates/runhold-docker\", \
         \"crates/runhold-agent\", \"crates/runhold-controller\", \"meta\", \"testenv\", \
         \"contract\", \"crates/*\"]\n",
        "fixture",
    );
    let problems = workspace::member_opt_in_problems(
        &root,
        |member| {
            Ok(match member {
                "meta" => parse("[lints]\nworkspace = false\n", member),
                "testenv" => parse("[package]\nname = \"testenv\"\n", member),
                _ => parse("[lints]\nworkspace = true\n", member),
            })
        },
        Some(MEMBERS),
    );
    assert_eq!(
        strings(&problems),
        [
            "meta/Cargo.toml does not declare [lints] workspace = true",
            "testenv/Cargo.toml does not declare [lints] workspace = true",
            "member \"crates/*\" is a glob; list members explicitly so this check sees each one",
        ]
    );
    let fewer = parse(
        "[workspace]\nmembers = [\"crates/runhold-agent\", \"meta\", \"testenv\"]\n",
        "fixture",
    );
    let problems = workspace::member_opt_in_problems(
        &fewer,
        |member| Ok(parse("[lints]\nworkspace = true\n", member)),
        Some(MEMBERS),
    );
    assert!(
        !problems.is_empty(),
        "a member list missing three crates passed"
    );
}

/// Negative control: a product configuration missing a ban, or banning the clock source, is
/// refused; the docker crate's missing a bollard mutation is refused, and another product crate
/// banning one is refused; a test crate's configuration carrying a ban is refused.
#[test]
fn a_weakened_clippy_config_is_refused() {
    let origin = clippy_config("crates/runhold-agent");
    let mut weakened = read_toml(&origin);
    let methods = weakened
        .get_mut("disallowed-methods")
        .and_then(toml::Value::as_array_mut)
        .expect("the agent's clippy.toml has a disallowed-methods list");
    methods.retain(|entry| {
        !matches!(
            entry.get("path").and_then(toml::Value::as_str),
            Some("std::fs::write" | "std::process::Command::new")
        )
    });
    methods.push(toml::Value::String("tokio::time::Instant::now".to_owned()));
    methods.push(toml::Value::String(
        "bollard::Docker::remove_container".to_owned(),
    ));
    assert_eq!(
        product_config_problems(&origin, &weakened, false),
        [
            format!("{origin} does not disallow the method std::fs::write"),
            format!("{origin} does not disallow the method std::process::Command::new"),
            format!("{origin} disallows tokio::time::Instant::now, the injected clock's source"),
            format!(
                "{origin} disallows bollard::Docker::remove_container; only crates/runhold-docker \
                 links bollard"
            ),
        ]
    );

    let origin = clippy_config(DOCKER_CRATE);
    let mut weakened = read_toml(&origin);
    weakened
        .get_mut("disallowed-methods")
        .and_then(toml::Value::as_array_mut)
        .expect("the docker crate's clippy.toml has a disallowed-methods list")
        .retain(|entry| {
            entry.get("path").and_then(toml::Value::as_str)
                != Some("bollard::Docker::update_service")
        });
    assert_eq!(
        product_config_problems(&origin, &weakened, true),
        [format!(
            "{origin} does not disallow the method bollard::Docker::update_service"
        )]
    );

    let banned = parse(
        "allow-unwrap-in-tests = true\nallow-expect-in-tests = true\n\
         disallowed-methods = [\"std::fs::write\"]\n",
        "fixture",
    );
    assert_eq!(
        test_config_problems("meta/clippy.toml", &banned),
        ["meta/clippy.toml sets disallowed-methods; the test crates carry no production bans"]
    );
}

/// The lints of the root manifest, as a TOML table for a scratch workspace.
fn workspace_lints_table() -> toml::Value {
    read_toml("Cargo.toml")
        .get("workspace")
        .and_then(|workspace| workspace.get("lints"))
        .cloned()
        .unwrap_or_else(|| panic!("the root Cargo.toml has no [workspace.lints]"))
}

/// Runs clippy on a scratch crate that carries the agent's `clippy.toml`, the
/// `rust-toolchain.toml` and the workspace lints, with `body` as a plain (non-test) module.
/// Returns whether clippy passed, and its output.
fn clippy_on_scratch_crate(body: &str) -> (bool, String) {
    let scratch =
        tempfile::tempdir().unwrap_or_else(|error| panic!("create a scratch directory: {error}"));
    let dir = scratch.path();
    let mut workspace = Table::new();
    workspace.insert("members".to_owned(), toml::Value::Array(Vec::new()));
    workspace.insert("lints".to_owned(), workspace_lints_table());
    let mut manifest = parse(
        "[package]\nname = \"scratch\"\nversion = \"0.0.0\"\nedition = \"2024\"\n\
         publish = false\n[lints]\nworkspace = true\n",
        "fixture",
    );
    manifest.insert("workspace".to_owned(), toml::Value::Table(workspace));
    fs::write(dir.join("Cargo.toml"), manifest.to_string())
        .unwrap_or_else(|error| panic!("write the scratch manifest: {error}"));
    for (from, to) in [
        ("crates/runhold-agent/clippy.toml", "clippy.toml"),
        ("rust-toolchain.toml", "rust-toolchain.toml"),
    ] {
        fs::copy(meta::repo().path(from), dir.join(to))
            .unwrap_or_else(|error| panic!("copy {from}: {error}"));
    }
    fs::create_dir(dir.join("src")).unwrap_or_else(|error| panic!("create src: {error}"));
    fs::write(
        dir.join("src/lib.rs"),
        "//! Scratch crate.\n\nmod plain;\n\npub use plain::store;\n",
    )
    .unwrap_or_else(|error| panic!("write lib.rs: {error}"));
    fs::write(dir.join("src/plain.rs"), body)
        .unwrap_or_else(|error| panic!("write the plain module: {error}"));
    let output = cargo::output(
        cargo::command(dir)
            .args(["clippy", "--offline", "--quiet", "--", "-D", "warnings"])
            .env("CARGO_TARGET_DIR", dir.join("target")),
    );
    let text = format!(
        "{}{}",
        String::from_utf8_lossy(&output.stdout),
        String::from_utf8_lossy(&output.stderr)
    );
    (output.status.success(), text)
}

/// The product bans are live: a file write in a plain module of a crate under a product crate's
/// `clippy.toml` fails clippy, naming the lint, while the same crate without it passes.
#[test]
fn a_file_write_under_a_product_clippy_config_fails_clippy() {
    let (passed, output) = clippy_on_scratch_crate(
        "//! A plain module.\n\n/// Stores a result.\n///\n/// # Errors\n///\n/// The write \
         fails.\npub fn store() -> std::io::Result<()> {\n    std::fs::write(\"result.json\", \"{}\")\n}\n",
    );
    assert!(!passed, "clippy accepted std::fs::write:\n{output}");
    assert!(
        output.contains("disallowed_methods") && output.contains("std::fs::write"),
        "clippy failed, but not on the ban:\n{output}"
    );
    let (passed, output) = clippy_on_scratch_crate(
        "//! A plain module.\n\n/// Stores nothing.\n///\n/// # Errors\n///\n/// Never.\n\
         pub fn store() -> std::io::Result<()> {\n    Ok(())\n}\n",
    );
    assert!(
        passed,
        "the scratch crate fails clippy without the write:\n{output}"
    );
}
