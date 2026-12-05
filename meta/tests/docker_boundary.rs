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
//! `runhold-docker` and `testenv` reach the Docker SDK (docs/features/technical-stack/rust.md, Lint
//! boundary).
//!
//! - No manifest but theirs names `bollard` or `docker-client` in any dependency table (normal,
//!   dev or build, target-specific or not, under its own name or as a renamed `package`); the
//!   root's `[workspace.dependencies]` may declare them for those two to inherit.
//! - No source under a `src/` outside those two crates names `bollard` or `docker_client`, in code
//!   or in a comment, `extern crate` included.
//!
//! - Inside `runhold-docker`, docker-client's transport (its raw reads, ping, connection, event
//!   stream and streaming modules) is called in `client.rs`, `events.rs` and the four streaming
//!   modules alone (`exec.rs`, `logstream.rs`, `servicelogs.rs`, `stats.rs`), so every other
//!   module reaches the engine through the client's methods; and no source builds a request or
//!   names an HTTP method. How each module puts an ID into its path is not checked here: the
//!   tests pin each path on the wire.
//! - Its raw changes (`raw_request`) are sent from `client.rs` alone, and the client's change
//!   methods (`post`, `delete`, `update_service_raw`) are called from `ops.rs` and `prune.rs`
//!   alone: the mutations, each reviewed against the IaC-safety invariant.
//!
//! Each rule is a function over the files' text, so each has a negative control.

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

/// The Docker crate's sources, and its two that may call docker-client's transport.
const DOCKER_SRC: &str = "crates/runhold-docker/src/";
const TRANSPORT_FILES: &[&str] = &[
    "client.rs",
    "events.rs",
    "exec.rs",
    "logstream.rs",
    "servicelogs.rs",
    "stats.rs",
];
/// The one source that sends a raw change, and the two that call the client's change methods.
const RAW_REQUEST_FILE: &str = "client.rs";
const MUTATION_FILES: &[&str] = &["ops.rs", "prune.rs"];

/// A call into docker-client's transport: a raw read, the event stream, a connection or a
/// negotiation, or one of the streaming modules.
static TRANSPORT_CALL: LazyLock<Regex> = LazyLock::new(|| {
    repo_meta::pattern(
        r"\b(raw_get::get|events_established|connect|negotiate|exec::\w+|logs::\w+|stats::\w+|attach::\w+|raw_spec::\w+)\s*\(",
    )
});
/// A raw change sent through docker-client.
static RAW_REQUEST_CALL: LazyLock<Regex> =
    LazyLock::new(|| repo_meta::pattern(r"\braw_request::\w+\s*\("));
/// A call to one of the client's change methods.
static MUTATION_CALL: LazyLock<Regex> = LazyLock::new(|| {
    repo_meta::pattern(r"(\.|\bClient::|\bSelf::)(post|delete|update_service_raw)\s*\(")
});
/// A request built by hand, or an HTTP method named.
static REQUEST_BUILT: LazyLock<Regex> =
    LazyLock::new(|| repo_meta::pattern(r"\b(Method::[A-Z]+|Request::builder|http::Request)\b"));

/// The client-call rule over the Docker crate's non-test sources, `(path, text)` pairs: one
/// message per line that breaks it.
fn client_call_violations(sources: &[(&str, &str)]) -> Vec<String> {
    let mut violations = Vec::new();
    for (path, text) in sources {
        let Some(file) = path.strip_prefix(DOCKER_SRC) else {
            continue;
        };
        let transport_allowed = TRANSPORT_FILES.contains(&file);
        for (index, line) in production_lines(text) {
            let code = line.split("//").next().unwrap_or_default();
            if !transport_allowed && TRANSPORT_CALL.is_match(code) {
                violations.push(format!(
                    "{path}:{index}: calls docker-client's transport outside {}",
                    TRANSPORT_FILES.join(", ")
                ));
            }
            if file != RAW_REQUEST_FILE && RAW_REQUEST_CALL.is_match(code) {
                violations.push(format!(
                    "{path}:{index}: sends a raw change outside {RAW_REQUEST_FILE}"
                ));
            }
            if !MUTATION_FILES.contains(&file) && MUTATION_CALL.is_match(code) {
                violations.push(format!(
                    "{path}:{index}: calls a change method outside {}, the reviewed mutations",
                    MUTATION_FILES.join(" and ")
                ));
            }
            if REQUEST_BUILT.is_match(code) {
                violations.push(format!("{path}:{index}: builds a request by hand"));
            }
        }
    }
    violations
}

/// The lines of `text` before its first `#[cfg(test)]`, numbered from 1: a module's tests close
/// it, so what follows is test code.
fn production_lines(text: &str) -> impl Iterator<Item = (usize, &str)> {
    text.lines()
        .take_while(|line| line.trim() != "#[cfg(test)]")
        .enumerate()
        .map(|(index, line)| (index + 1, line))
}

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

/// The Docker crate's non-test sources (its `*_tests.rs` files are test modules).
fn docker_sources() -> Vec<(String, String)> {
    let repo = meta::repo();
    let files: Vec<String> = repo
        .files_under("crates/runhold-docker/src", &[".rs"])
        .into_iter()
        .filter(|path| !path.ends_with("_tests.rs") && !path.ends_with("test_support.rs"))
        .collect();
    assert!(
        !files.is_empty() && files.iter().all(|path| path.starts_with(DOCKER_SRC)),
        "the runhold-docker sources are not where the rule looks: {files:?}"
    );
    repo.read_all(&files)
}

#[test]
fn the_docker_crate_calls_the_engine_only_through_its_client() {
    let violations = client_call_violations(&borrowed(&docker_sources()));
    assert!(violations.is_empty(), "{}", violations.join("\n"));
}

const TRANSPORT_ESCAPE: &str = "calls docker-client's transport outside client.rs, events.rs, \
                                exec.rs, logstream.rs, servicelogs.rs, stats.rs";
const MUTATION_ESCAPE: &str = "calls a change method outside ops.rs and prune.rs, the reviewed \
                               mutations";

/// Negative controls for the client-call rule: each line escapes it one way outside the transport
/// files; the same transport calls inside them, in a comment, or in a test module pass.
#[test]
fn the_client_call_rule_rejects_each_escape() {
    for (line, want) in [
        (
            "    let body = docker_client::raw_get::get(&config, \"/x\", \"\", t, &c).await?;",
            TRANSPORT_ESCAPE,
        ),
        (
            "    let stream = events_established(&config, None, t, &c).await?;",
            TRANSPORT_ESCAPE,
        ),
        (
            "    let docker = docker_client::connect(config)?;",
            TRANSPORT_ESCAPE,
        ),
        (
            "    let output = exec::start(&config, id).await?;",
            TRANSPORT_ESCAPE,
        ),
        (
            "    let request = Request::builder().method(Method::POST);",
            "builds a request by hand",
        ),
        (
            "    raw_request::post(&config, path, query, t, &c).await",
            "sends a raw change outside client.rs",
        ),
        (
            "    self.post(cx, context, &path, \"\").await?;",
            MUTATION_ESCAPE,
        ),
        (
            "    self.delete(cx, context, &path, \"\").await?;",
            MUTATION_ESCAPE,
        ),
        (
            "    self.update_service_raw(cx, context, id, version, &spec).await?;",
            MUTATION_ESCAPE,
        ),
        (
            "    Client::post(self, cx, context, &path, \"\").await?;",
            MUTATION_ESCAPE,
        ),
        (
            "    Self::delete(self, cx, context, &path, \"\").await?;",
            MUTATION_ESCAPE,
        ),
    ] {
        let violations = client_call_violations(&[("crates/runhold-docker/src/services.rs", line)]);
        assert!(
            violations.iter().any(|violation| violation
                == &format!("crates/runhold-docker/src/services.rs:1: {want}")),
            "{line}: {violations:?}"
        );
    }
    let passes = [
        (
            "crates/runhold-docker/src/client.rs",
            "    raw_get::get(&config, path, query, t, &c).await",
        ),
        (
            "crates/runhold-docker/src/events.rs",
            "    let stream = events_established(&c, None, t, &x).await?;",
        ),
        (
            "crates/runhold-docker/src/services.rs",
            "    // raw_get::get( is only called by the client",
        ),
        (
            "crates/runhold-docker/src/services.rs",
            "#[cfg(test)]\nmod tests {\n    let _ = raw_get::get(&c, \"/x\", \"\", t, &k);\n}",
        ),
        (
            "crates/runhold-agent/src/lib.rs",
            "    let _ = connect(config);",
        ),
        (
            "crates/runhold-docker/src/exec.rs",
            "    let output = exec::start(&config, id).await?;",
        ),
        (
            "crates/runhold-docker/src/client.rs",
            "    raw_request::delete(&config, path, query, t, &c).await",
        ),
        (
            "crates/runhold-docker/src/ops.rs",
            "    self.delete(cx, &context, &path, \"\").await.map(drop)",
        ),
        (
            "crates/runhold-docker/src/prune.rs",
            "    let body = self.post(cx, context, \"/build/prune\", &query).await?;",
        ),
    ];
    assert_eq!(client_call_violations(&passes), Vec::<String>::new());
    // A hand-built request is refused in the transport files too.
    assert_eq!(
        client_call_violations(&[(
            "crates/runhold-docker/src/client.rs",
            "let m = Method::GET;"
        )]),
        ["crates/runhold-docker/src/client.rs:1: builds a request by hand"]
    );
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
