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
 * Adapted from swarm-scheduler-exporter/meta/tests/docker_boundary.rs at 2b6846a0f521, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! The Docker SDK boundary, the Rust form of Go's depguard rule and `test/sdkboundary`: only
//! `runhold-docker` and `testenv` reach the Docker SDK (docs/rust-port.md, Lint boundary).
//!
//! - No manifest but theirs names `bollard` or `docker-client` in any dependency table (normal,
//!   dev or build, target-specific or not, under its own name or as a renamed `package`); the
//!   root's `[workspace.dependencies]` may declare them for those two to inherit.
//! - No source under a `src/` outside those two crates names `bollard` or `docker_client`, in code
//!   or in a comment, `extern crate` included.
//!
//! M3 phase 2 adds the client-call rules inside `runhold-docker`. Each rule is a function over the
//! files' text, so each has a negative control.

use std::sync::LazyLock;

use regex::Regex;
use repo_meta::workspace::{member_manifest, members};
use toml::{Table, Value};

/// The crates that are the Docker SDK, by their package name.
const SDK_CRATES: &[&str] = &["bollard", "docker-client"];
/// The members that may depend on them.
const ALLOWED_MEMBERS: &[&str] = &["crates/runhold-docker", "testenv"];
const DEPENDENCY_TABLES: &[&str] = &["dependencies", "dev-dependencies", "build-dependencies"];

static SDK_NAMED: LazyLock<Regex> =
    LazyLock::new(|| repo_meta::pattern(r"\b(bollard|docker_client|docker-client)\b"));

/// One dependency entry: the table it sits in, its key, the crate it names (its `package` if
/// renamed) and whether it inherits the root's entry (`workspace = true`).
struct Dependency {
    table: String,
    key: String,
    crate_name: String,
    inherits: bool,
}

/// Every dependency entry of a manifest, target-specific and workspace tables included.
fn dependencies(manifest: &Table) -> Vec<Dependency> {
    let mut tables: Vec<(String, &Table)> = Vec::new();
    for name in DEPENDENCY_TABLES {
        if let Some(table) = manifest.get(*name).and_then(Value::as_table) {
            tables.push(((*name).to_owned(), table));
        }
    }
    if let Some(targets) = manifest.get("target").and_then(Value::as_table) {
        for (target, contents) in targets {
            for name in DEPENDENCY_TABLES {
                if let Some(table) = contents.get(*name).and_then(Value::as_table) {
                    tables.push((format!("target.{target}.{name}"), table));
                }
            }
        }
    }
    if let Some(table) = manifest
        .get("workspace")
        .and_then(|workspace| workspace.get("dependencies"))
        .and_then(Value::as_table)
    {
        tables.push(("workspace.dependencies".to_owned(), table));
    }
    tables
        .into_iter()
        .flat_map(|(table, entries)| {
            entries.iter().map(move |(key, entry)| Dependency {
                table: table.clone(),
                key: key.clone(),
                crate_name: entry
                    .get("package")
                    .and_then(Value::as_str)
                    .unwrap_or(key)
                    .to_owned(),
                inherits: entry.get("workspace").and_then(Value::as_bool) == Some(true),
            })
        })
        .collect()
}

/// The manifest rule over `(path, text)` pairs, the root manifest at `Cargo.toml`: one message
/// per violation.
fn manifest_violations(manifests: &[(&str, &str)]) -> Vec<String> {
    let allowed: Vec<String> = ALLOWED_MEMBERS
        .iter()
        .map(|member| member_manifest(member))
        .collect();
    let parsed: Vec<(&str, Table)> = manifests
        .iter()
        .map(|(path, text)| {
            let manifest: Table = text
                .parse()
                .unwrap_or_else(|error| panic!("parse {path}: {error}"));
            (*path, manifest)
        })
        .collect();
    // The root's [workspace.dependencies] by key, with the crate each names: a member entry with
    // `workspace = true` inherits the root entry, its `package` rename included.
    let inherited: Vec<Dependency> = parsed
        .iter()
        .filter(|(path, _)| *path == "Cargo.toml")
        .flat_map(|(_, manifest)| dependencies(manifest))
        .filter(|dependency| dependency.table == "workspace.dependencies")
        .collect();
    let mut violations = Vec::new();
    for (path, manifest) in &parsed {
        for mut dependency in dependencies(manifest) {
            if dependency.inherits
                && let Some(root) = inherited.iter().find(|root| root.key == dependency.key)
            {
                dependency.crate_name.clone_from(&root.crate_name);
            }
            if !SDK_CRATES.contains(&dependency.crate_name.as_str()) {
                continue;
            }
            let root_declaration =
                *path == "Cargo.toml" && dependency.table == "workspace.dependencies";
            if root_declaration || allowed.iter().any(|manifest| manifest == path) {
                continue;
            }
            violations.push(format!(
                "{path} [{}] {}: only {} may depend on the Docker SDK",
                dependency.table,
                dependency.crate_name,
                ALLOWED_MEMBERS.join(" and ")
            ));
        }
    }
    violations
}

/// The source rule over `(path, text)` pairs: each line of a file outside the allowed two crates
/// that names the SDK, as `path:line`.
fn source_violations(sources: &[(&str, &str)]) -> Vec<String> {
    let mut violations = Vec::new();
    for (path, text) in sources {
        if ALLOWED_MEMBERS
            .iter()
            .any(|member| path.starts_with(&format!("{member}/")))
        {
            continue;
        }
        for (index, line) in text.lines().enumerate() {
            if SDK_NAMED.is_match(line) {
                violations.push(format!(
                    "{path}:{}: names the Docker SDK outside {}",
                    index + 1,
                    ALLOWED_MEMBERS.join(" and ")
                ));
            }
        }
    }
    violations
}

fn root_members() -> Vec<String> {
    let root: Table = meta::repo()
        .read("Cargo.toml")
        .parse()
        .unwrap_or_else(|error| panic!("parse Cargo.toml: {error}"));
    members(&root).unwrap_or_else(|problem| panic!("{problem}"))
}

/// The workspace manifests: the root, then each member's.
fn workspace_manifests() -> Vec<(String, String)> {
    let repo = meta::repo();
    let mut manifests = vec![("Cargo.toml".to_owned(), repo.read("Cargo.toml"))];
    for member in root_members() {
        let path = member_manifest(&member);
        let text = repo.read(&path);
        manifests.push((path, text));
    }
    manifests
}

/// Every Rust source under a member's `src/`.
fn member_sources() -> Vec<(String, String)> {
    let repo = meta::repo();
    let mut files = Vec::new();
    for member in root_members() {
        files.extend(repo.files_under(&format!("{member}/src"), &[".rs"]));
    }
    assert!(
        !files.is_empty(),
        "no member sources found; the scan would check nothing"
    );
    repo.read_all(&files)
}

fn borrowed(files: &[(String, String)]) -> Vec<(&str, &str)> {
    files
        .iter()
        .map(|(path, text)| (path.as_str(), text.as_str()))
        .collect()
}

/// Go: `TestBoundaryAllowsExactlyTheFourTrees` (the Rust boundary has two: the Docker crate and
/// the harness).
#[test]
fn only_the_docker_crate_and_the_harness_depend_on_the_sdk() {
    let violations = manifest_violations(&borrowed(&workspace_manifests()));
    assert!(violations.is_empty(), "{}", violations.join("\n"));
}

#[test]
fn no_other_source_names_the_sdk() {
    let violations = source_violations(&borrowed(&member_sources()));
    assert!(violations.is_empty(), "{}", violations.join("\n"));
}

const ROOT_OK: &str = "[workspace]\nmembers = []\n[workspace.dependencies]\n\
                       docker-client = { git = \"https://github.com/leinardi/rust-common\" }\n";

/// Negative controls for the manifest rule: each manifest below escapes it one way, and the
/// allowed uses pass.
#[test]
fn the_manifest_rule_rejects_each_escape() {
    let ok = [
        ("Cargo.toml", ROOT_OK),
        (
            "crates/runhold-docker/Cargo.toml",
            "[dependencies]\ndocker-client.workspace = true\n",
        ),
        (
            "testenv/Cargo.toml",
            "[dependencies]\nbollard = { version = \"=0.21.1\", optional = true }\n",
        ),
        (
            "crates/runhold-agent/Cargo.toml",
            "[dependencies]\nserde = \"1\"\n",
        ),
    ];
    assert_eq!(manifest_violations(&ok), Vec::<String>::new());

    for (name, path, text) in [
        (
            "a normal dependency",
            "crates/runhold-agent/Cargo.toml",
            "[dependencies]\nbollard = \"0.21\"\n",
        ),
        (
            "a dev-dependency",
            "crates/runhold-controller/Cargo.toml",
            "[dev-dependencies]\ndocker-client.workspace = true\n",
        ),
        (
            "a build-dependency",
            "crates/runhold-protocol/Cargo.toml",
            "[build-dependencies]\nbollard = \"0.21\"\n",
        ),
        (
            "a target-specific table",
            "crates/runhold-agent/Cargo.toml",
            "[target.'cfg(unix)'.dependencies]\nbollard = \"0.21\"\n",
        ),
        (
            "a renamed package",
            "crates/runhold-controller/Cargo.toml",
            "[dependencies]\nsdk = { package = \"docker-client\", git = \"https://github.com/leinardi/rust-common\" }\n",
        ),
        (
            "the meta crate",
            "meta/Cargo.toml",
            "[dev-dependencies]\nbollard = \"0.21\"\n",
        ),
        (
            "a root package's own table",
            "Cargo.toml",
            "[workspace]\nmembers = []\n[dependencies]\nbollard = \"0.21\"\n",
        ),
    ] {
        let violations = manifest_violations(&[(path, text)]);
        assert_eq!(violations.len(), 1, "{name}: {violations:?}");
    }

    // A root entry renaming the SDK, inherited under its key: the member reaches bollard though
    // its own entry names neither the crate nor a package. The allowed member may still inherit it.
    let renamed_root = "[workspace]\nmembers = []\n[workspace.dependencies]\n\
                        sdk = { package = \"bollard\", version = \"0.21\" }\n";
    assert_eq!(
        manifest_violations(&[
            ("Cargo.toml", renamed_root),
            (
                "crates/runhold-agent/Cargo.toml",
                "[dependencies]\nsdk.workspace = true\n"
            ),
            (
                "crates/runhold-docker/Cargo.toml",
                "[dependencies]\nsdk.workspace = true\n"
            ),
        ]),
        [
            "crates/runhold-agent/Cargo.toml [dependencies] bollard: only crates/runhold-docker and \
          testenv may depend on the Docker SDK"
        ]
    );
}

/// Negative controls for the source rule: a use, a path, `extern crate` and a comment outside
/// the two crates are each found; the same lines inside them pass.
#[test]
fn the_source_rule_rejects_each_reference() {
    for line in [
        "use bollard::Docker;",
        "let client = docker_client::Client::new();",
        "extern crate bollard;",
        "// talks to docker-client here",
    ] {
        assert_eq!(
            source_violations(&[("crates/runhold-agent/src/lib.rs", line)]),
            [
                "crates/runhold-agent/src/lib.rs:1: names the Docker SDK outside \
                 crates/runhold-docker and testenv"
            ],
            "{line}"
        );
        assert_eq!(
            source_violations(&[
                ("crates/runhold-docker/src/lib.rs", line),
                ("testenv/src/cluster.rs", line),
            ]),
            Vec::<String>::new(),
            "{line} inside the boundary"
        );
    }
    // A word that only contains the name is not a reference.
    assert_eq!(
        source_violations(&[("crates/runhold-agent/src/lib.rs", "let bollards = 2;")]),
        Vec::<String>::new()
    );
}
