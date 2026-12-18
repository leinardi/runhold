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

//! Go's `composescan_test.go`: one Rust test per Go test, its subtests as table rows.

use std::fmt::Write as _;
use std::path::Path;
use std::time::Duration;

use runhold_docker::{CallContext, ContextError};

use super::{
    BASE_COMPOSE, Error, Limits, Project, mkdir, must_scan, new_project, resolved, scan, scan_with,
    text, want_paths, want_refusal, write,
};

/// Go: `TestScanCollectsTheConfiguredFilesThemselves`
#[test]
fn scan_collects_the_configured_files_themselves() {
    let (_dir, mut project) = new_project(&[("compose.yaml", BASE_COMPOSE), (".env", "TZ=UTC\n")]);
    project.env_files = vec![".env".to_owned()];
    let findings = must_scan(&project);
    // The configured files are paths the daemon reads too, so they are proven like any other. An
    // agent that proved only what it discovered would leave its own inputs unproven.
    want_paths(&project, &findings, &["compose.yaml", ".env"]);
    assert_eq!(
        findings.images.get("web").map(String::as_str),
        Some("nginx:1.29")
    );
}

/// Go: `TestScanReadsEveryAcceptedPathForm` (its subtests are the rows).
#[test]
fn scan_reads_every_accepted_path_form() {
    let cases = [
        ("env_file as a string", "    env_file: web.env\n", ""),
        ("env_file as a list", "    env_file:\n      - web.env\n", ""),
        // `required: false` says Compose tolerates the file being absent, which says nothing
        // about whether the agent and the daemon agree on where it is.
        (
            "env_file as path/required mappings",
            "    env_file:\n      - path: web.env\n        required: false\n",
            "",
        ),
        ("label_file as a string", "    label_file: web.env\n", ""),
        (
            "label_file as a list",
            "    label_file:\n      - web.env\n",
            "",
        ),
        (
            "short syntax bind mount",
            "    volumes:\n      - ./web.env:/etc/app.env:ro\n",
            "",
        ),
        (
            "long syntax bind mount",
            "    volumes:\n      - type: bind\n        source: web.env\n        target: \
                /etc/app.env\n",
            "",
        ),
        // `type` is optional and Compose infers it from the source. Inferring it the same way
        // here is the difference between proving this path and silently skipping it.
        (
            "long syntax mount with the type left out",
            "    volumes:\n      - source: ./web.env\n        target: /etc/app.env\n",
            "",
        ),
        (
            "file-backed top level config",
            "",
            "configs:\n  app:\n    file: web.env\n",
        ),
        (
            "file-backed top level secret",
            "",
            "secrets:\n  app:\n    file: web.env\n",
        ),
    ];
    for (name, service, top) in cases {
        let compose = format!("{BASE_COMPOSE}{service}{top}");
        let (_dir, project) = new_project(&[("compose.yaml", &compose), ("web.env", "TZ=UTC\n")]);
        let findings =
            scan_with(&project, &Limits::DEFAULT).unwrap_or_else(|error| panic!("{name}: {error}"));
        want_paths(&project, &findings, &["compose.yaml", "web.env"]);
    }
}

/// Go: `TestScanRefusesShapesItCannotFollow` (its subtests are the rows).
#[test]
fn scan_refuses_shapes_it_cannot_follow() {
    let base = BASE_COMPOSE;
    let cases = [
        (format!("include:\n  - other.yaml\n{base}"), "`include:`"),
        (
            format!("{base}    extends:\n      file: other.yaml\n      service: base\n"),
            "`extends:`",
        ),
        // --no-build stops a build context being used; its presence still means the project's
        // source model contains one this scanner does not follow.
        (format!("{base}    build:\n      context: .\n"), "`build:`"),
        (
            "services:\n  db:\n    provider:\n      type: awesomecloud\n".to_owned(),
            "provider-backed",
        ),
        // The one that would otherwise pass every gate: `--pull always` refreshes all of a
        // service's image sources, so this mount's content would change while the dispatch
        // binding, the credential check and the postcondition all reasoned about Config.Image.
        (
            format!(
                "{base}    volumes:\n      - type: image\n        source: \
                    registry.example/data:1\n        target: /data\n"
            ),
            "mounts an image",
        ),
        (
            "services:\n  web:\n    container_name: web\n".to_owned(),
            "names no image",
        ),
    ];
    for (compose, contains) in cases {
        let (_dir, project) =
            new_project(&[("compose.yaml", &compose), ("other.yaml", BASE_COMPOSE)]);
        want_refusal(&project, contains);
    }
}

/// Go: `TestScanRefusesAmbiguousYAML` (its subtests are the rows).
#[test]
fn scan_refuses_ambiguous_yaml() {
    let cases = [
        // Refused anywhere in the document, not only in path positions: partial rejection cannot
        // bound how much an alias expands to.
        (
            format!("x-shared: &shared\n  restart: always\n{BASE_COMPOSE}"),
            "anchors are not supported (&shared)",
        ),
        (
            "x-shared: &shared\n  restart: always\nservices:\n  web:\n    image: \
                nginx:1.29\n    <<: *shared\n"
                .to_owned(),
            "anchors are not supported (&shared)",
        ),
        (
            "services:\n  web:\n    image: nginx:1.29\n    <<:\n      restart: always\n".to_owned(),
            "merge keys",
        ),
        // Whichever value wins, the scanner would be guessing about the file the daemon reads.
        (
            "services:\n  web:\n    image: nginx:1.29\n    env_file: a.env\n    env_file: b.env\n"
                .to_owned(),
            "duplicate mapping key",
        ),
    ];
    for (compose, contains) in cases {
        let (_dir, project) =
            new_project(&[("compose.yaml", &compose), ("a.env", ""), ("b.env", "")]);
        want_refusal(&project, contains);
    }
}

/// A readable file outside the project, returned as its absolute path. Readable on purpose: a
/// refusal must come from where the path lands, not from the file being missing.
fn escaped_file(root: &Path) -> String {
    let path = root.join("outside").join("escaped.env");
    write(&path, b"TZ=UTC\n");
    text(&path)
}

/// Go: `TestScanEnforcesTheOnePathRootPolicy` (its subtests are the rows).
#[test]
fn scan_enforces_the_one_path_root_policy() {
    type Setup = fn(&Path, &Path) -> String;
    let cases: [(&str, Setup, &str); 6] = [
        // No "canonicalize it and check whether it escapes" branch exists for absolute paths;
        // they are refused outright.
        (
            "an absolute path",
            |root, _| escaped_file(root),
            "is absolute",
        ),
        (
            "a relative path that climbs out",
            |root, _| {
                escaped_file(root);
                "../outside/escaped.env".to_owned()
            },
            "outside working_dir",
        ),
        // The reason canonicalization happens before the containment check: this path never
        // mentions the directory it lands in.
        (
            "a symlink that resolves out",
            |root, work| {
                std::os::unix::fs::symlink(escaped_file(root), work.join("link.env"))
                    .expect("symlink");
                "link.env".to_owned()
            },
            "outside working_dir",
        ),
        // `~` expands against whoever runs Compose, which the agent and the operator need not
        // share.
        (
            "a home-relative path",
            |_, _| "~/escaped.env".to_owned(),
            "home-relative",
        ),
        (
            "a path that does not exist",
            |_, _| "absent.env".to_owned(),
            "cannot be resolved",
        ),
        // Rendering the project is exactly what this scanner refuses to do, so a path it cannot
        // read literally is a path it cannot prove.
        (
            "an interpolated path",
            |_, _| "${CONFIG_DIR}/web.env".to_owned(),
            "interpolated",
        ),
    ];
    for (_name, setup, contains) in cases {
        // The project sits one level down so that a case has somewhere outside it to escape to.
        let root = tempfile::tempdir().expect("tempdir");
        let work = root.path().join("work");
        mkdir(&work);
        write(&work.join("web.env"), b"TZ=UTC\n");
        let value = setup(root.path(), &work);
        let compose = format!("{BASE_COMPOSE}    env_file: \"{value}\"\n");
        write(&work.join("compose.yaml"), compose.as_bytes());
        let project = Project {
            working_dir: text(&work),
            config_files: vec!["compose.yaml".to_owned()],
            env_files: Vec::new(),
        };
        want_refusal(&project, contains);
    }
}

/// Go: `TestScanRefusesADirectoryEscapeThroughASymlinkedWorkingDir`
#[test]
fn scan_refuses_a_directory_escape_through_a_symlinked_working_dir() {
    // working_dir itself is canonicalized before anything is measured against it. Without that,
    // a project reached through a symlinked root would compare resolved paths against an
    // unresolved prefix and every path would look like an escape.
    let root = tempfile::tempdir().expect("tempdir");
    let actual = root.path().join("real");
    write(
        &actual.join("compose.yaml"),
        format!("{BASE_COMPOSE}    env_file: web.env\n").as_bytes(),
    );
    write(&actual.join("web.env"), b"TZ=UTC\n");
    let link = root.path().join("link");
    std::os::unix::fs::symlink(&actual, &link).expect("symlink");
    let project = Project {
        working_dir: text(&link),
        config_files: vec!["compose.yaml".to_owned()],
        env_files: Vec::new(),
    };
    let findings = must_scan(&project);
    assert_eq!(findings.paths.len(), 2, "{:?}", findings.paths);
    let real = resolved(&actual);
    for path in &findings.paths {
        assert!(
            path.starts_with(&real),
            "{path:?} was not canonicalized beneath {real:?}"
        );
    }
}

/// A project's files, as names and contents.
type Files<'text> = &'text [(&'text str, &'text str)];

/// Go: `TestEveryAcceptedServiceResolvesToExactlyOneImage` (its subtests are the rows).
#[test]
fn every_accepted_service_resolves_to_exactly_one_image() {
    // The invariant the rest of the Compose refresh design rests on. Every downstream step (the
    // dispatch binding, the registry credential check, the audit record, the postcondition)
    // names one image per service. If a future Compose version adds another way to name one,
    // this fails rather than the guarantee quietly weakening.
    let one_file = format!(
        "services:\n  web:\n    image: nginx:1.29\n  api:\n    image: \
            registry.example/api@sha256:{}\n  worker:\n    image: \
                registry.example/worker:2\n    volumes:\n      - ./web.env:/etc/app.env\n",
        "a".repeat(64)
    );
    let cases: [(Files<'_>, &[&str]); 2] = [
        (
            &[("compose.yaml", &one_file), ("web.env", "TZ=UTC\n")],
            &["compose.yaml"],
        ),
        // The project shape the plan documents. The invariant is a property of the merged
        // project: an override that redeclares a service without naming an image again has not
        // created a second service, and has not left the first one imageless.
        (
            &[
                ("compose.yaml", "services:\n  web:\n    image: nginx:1.29\n"),
                (
                    "compose.prod.yaml",
                    "services:\n  web:\n    environment:\n      TZ: UTC\n  api:\n    image: \
                        registry.example/api:3\n",
                ),
            ],
            &["compose.yaml", "compose.prod.yaml"],
        ),
    ];
    for (files, config) in cases {
        let (_dir, mut project) = new_project(files);
        project.config_files = config.iter().map(|name| (*name).to_owned()).collect();
        let findings = must_scan(&project);
        assert_eq!(
            findings.services.len(),
            findings.images.len(),
            "{findings:?}"
        );
        for service in &findings.services {
            assert!(
                findings
                    .images
                    .get(service)
                    .is_some_and(|image| !image.is_empty()),
                "service {service:?} resolved to no image"
            );
        }
    }
}

/// Go: `TestScanTreatsAServiceRedeclaredByAnOverrideAsOneService`
#[test]
fn scan_treats_a_service_redeclared_by_an_override_as_one_service() {
    // The plan's own project shape is two files, and an override routinely redeclares a service
    // to change its environment without naming an image again. Counting that as a second service
    // would break the one-image-per-service invariant on the ordinary project, and requiring the
    // override to name an image would refuse a project Compose considers perfectly valid.
    let (_dir, mut project) = new_project(&[
        (
            "compose.yaml",
            "services:\n  web:\n    image: nginx:1.29\n  api:\n    image: registry.example/api:3\n",
        ),
        (
            "compose.prod.yaml",
            "services:\n  web:\n    environment:\n      TZ: UTC\n  api:\n    image: \
                registry.example/api:4\n",
        ),
    ]);
    project.config_files = vec!["compose.yaml".to_owned(), "compose.prod.yaml".to_owned()];
    let findings = must_scan(&project);
    assert_eq!(findings.services, ["api", "web"]);
    assert_eq!(findings.services.len(), findings.images.len());
    // Later file wins, which is Compose's own override order.
    assert_eq!(
        findings.images.get("api").map(String::as_str),
        Some("registry.example/api:4")
    );
}

/// Go: `TestScanProvesAnOptionalEnvFileOnlyWhenItIsThere` (its three subtests in order).
#[test]
fn scan_proves_an_optional_env_file_only_when_it_is_there() {
    let optional = |name: &str| {
        format!("{BASE_COMPOSE}    env_file:\n      - path: {name}\n        required: false\n")
    };

    // Absent: Compose carries on without it, so nothing reads it and there is nothing to prove.
    // Refusing here would make a project Compose considers valid permanently unrefreshable.
    let (_dir, project) = new_project(&[("compose.yaml", &optional("absent.env"))]);
    want_paths(&project, &must_scan(&project), &["compose.yaml"]);

    // Present, it is read, and where it resolves matters exactly as much as for a required one.
    let (_dir, project) = new_project(&[
        ("compose.yaml", &optional("web.env")),
        ("web.env", "TZ=UTC\n"),
    ]);
    want_paths(&project, &must_scan(&project), &["compose.yaml", "web.env"]);

    // Present but outside the project.
    let root = tempfile::tempdir().expect("tempdir");
    let work = root.path().join("work");
    mkdir(&work);
    escaped_file(root.path());
    write(
        &work.join("compose.yaml"),
        optional("../outside/escaped.env").as_bytes(),
    );
    let project = Project {
        working_dir: text(&work),
        config_files: vec!["compose.yaml".to_owned()],
        env_files: Vec::new(),
    };
    want_refusal(&project, "outside working_dir");
}

/// Go: `TestScanReadsBooleansAsYAMLDoes` (its subtests are the rows).
///
/// yaml.v3 resolves `true`, `True` and `TRUE` all to !!bool while keeping whichever was written,
/// and compose-go decodes the same file with the same library, so a raw text compare against
/// "true" would agree with Compose for one spelling of three.
#[test]
fn scan_reads_booleans_as_yaml_does() {
    for spelling in ["true", "True", "TRUE"] {
        let compose = format!("{BASE_COMPOSE}networks:\n  shared:\n    external: {spelling}\n");
        let (_dir, project) = new_project(&[("compose.yaml", &compose)]);
        let findings = must_scan(&project);
        assert_eq!(
            findings.external_networks.get("shared").map(String::as_str),
            Some("shared"),
            "external {spelling}"
        );
    }
    for spelling in ["false", "False", "FALSE"] {
        // Compose carries on without the file, so an absent one must not refuse the project.
        let compose = format!(
            "{BASE_COMPOSE}    env_file:\n      - path: absent.env\n        required: {spelling}\n"
        );
        let (_dir, project) = new_project(&[("compose.yaml", &compose)]);
        want_paths(&project, &must_scan(&project), &["compose.yaml"]);
    }
    let compose = format!("{BASE_COMPOSE}networks:\n  shared:\n    external: yes-please\n");
    let (_dir, project) = new_project(&[("compose.yaml", &compose)]);
    want_refusal(&project, "does not accept");
}

/// Go: `TestScanReportsACallerGoingAwayAsInterruptedRatherThanRefused`
#[test]
fn scan_reports_a_caller_going_away_as_interrupted_rather_than_refused() {
    // A refusal is documented as permanent: the caller records it as the project's reason for
    // being unrefreshable and stops asking. An agent shutting down mid-scan is not that.
    let (_dir, project) = new_project(&[("compose.yaml", BASE_COMPOSE)]);
    let cx = CallContext::new();
    cx.cancel();
    let error = scan(&cx, &project, &Limits::DEFAULT).expect_err("canceled");
    assert_eq!(error, Error::Interrupted(ContextError::Canceled));
    assert!(
        !error.is_refused(),
        "a canceled scan was reported as a refusal ({error})"
    );
    assert_eq!(
        error.to_string(),
        "compose scan interrupted: context canceled"
    );
}

/// Go: `TestDefaultLimitsAreTheOnesTheMilestoneFixed`
#[test]
fn default_limits_are_the_ones_the_milestone_fixed() {
    let limits = Limits::default();
    assert_eq!(limits.max_files, 16);
    assert_eq!(limits.max_bytes_per_file, 1 << 20);
    assert_eq!(limits.max_bytes_aggregate, 4 << 20);
    assert_eq!(limits.max_depth, 32);
    assert_eq!(limits.max_nodes_per_file, 20_000);
    assert_eq!(limits.max_nodes_aggregate, 100_000);
    assert_eq!(limits.max_paths, 256);
    assert_eq!(limits.max_path_bytes, 4096);
    assert_eq!(limits.deadline, Duration::from_secs(2));
}

/// A limit the boundary test walks: its name, the files, the config files, how far to search,
/// and how to set it.
type LimitCase = (
    &'static str,
    &'static [(&'static str, &'static str)],
    &'static [&'static str],
    usize,
    fn(&mut Limits, usize),
);

const TWO_FILES: &[(&str, &str)] = &[
    ("compose.yaml", BASE_COMPOSE),
    ("compose.2yaml", BASE_COMPOSE),
];

/// Go: `TestEveryLimitRefusesAtItsBoundary` (its subtests are the rows).
///
/// The boundary is found rather than hardcoded: each case finds the smallest limit that still
/// passes and then asserts one less refuses, which is the statement "the limit is inclusive and
/// it is enforced" for whatever the fixture's real size happens to be.
#[test]
fn every_limit_refuses_at_its_boundary() {
    let cases: [LimitCase; 8] = [
        (
            "config files scanned",
            TWO_FILES,
            &["compose.yaml", "compose.2yaml"],
            4,
            |limits, value| {
                limits.max_files = value;
            },
        ),
        (
            "bytes per file",
            &[("compose.yaml", BASE_COMPOSE)],
            &[],
            512,
            |limits, value| {
                limits.max_bytes_per_file = u64::try_from(value).expect("small");
            },
        ),
        (
            "bytes aggregate",
            TWO_FILES,
            &["compose.yaml", "compose.2yaml"],
            512,
            |limits, value| {
                limits.max_bytes_aggregate = u64::try_from(value).expect("small");
            },
        ),
        (
            "YAML nesting depth",
            &[("compose.yaml", BASE_COMPOSE)],
            &[],
            32,
            |limits, value| {
                limits.max_depth = value;
            },
        ),
        (
            "YAML nodes per file",
            &[("compose.yaml", BASE_COMPOSE)],
            &[],
            64,
            |limits, value| {
                limits.max_nodes_per_file = value;
            },
        ),
        (
            "YAML nodes aggregate",
            TWO_FILES,
            &["compose.yaml", "compose.2yaml"],
            64,
            |limits, value| {
                limits.max_nodes_aggregate = value;
            },
        ),
        (
            "discovered paths",
            &[
                (
                    "compose.yaml",
                    "services:\n  web:\n    image: \
                        nginx:1.29\n    env_file:\n      - a.env\n      - b.env\n",
                ),
                ("a.env", ""),
                ("b.env", ""),
            ],
            &[],
            8,
            |limits, value| limits.max_paths = value,
        ),
        (
            "bytes per path",
            &[
                (
                    "compose.yaml",
                    "services:\n  web:\n    image: nginx:1.29\n    env_file: web.env\n",
                ),
                ("web.env", ""),
            ],
            &[],
            32,
            |limits, value| limits.max_path_bytes = value,
        ),
    ];
    for (name, files, config, search, set) in cases {
        let (_dir, mut project) = new_project(files);
        if !config.is_empty() {
            project.config_files = config.iter().map(|file| (*file).to_owned()).collect();
        }
        let boundary = smallest_passing_limit(name, &project, search, set);
        let mut limits = Limits::DEFAULT;
        set(&mut limits, boundary - 1);
        let error = scan_with(&project, &limits).expect_err(name);
        assert!(
            error.is_refused(),
            "{name}: a limit of {} (one below the passing {boundary}) gave {error}",
            boundary - 1
        );
    }
}

/// The lowest value of one limit at which the project still scans.
fn smallest_passing_limit(
    name: &str,
    project: &Project,
    search: usize,
    set: fn(&mut Limits, usize),
) -> usize {
    for value in 1..=search {
        let mut limits = Limits::DEFAULT;
        set(&mut limits, value);
        match scan_with(project, &limits) {
            Ok(_) => {
                assert!(
                    value > 1,
                    "{name}: the fixture passes at a limit of 1, so there is no boundary below it"
                );
                return value;
            }
            Err(error) => assert!(
                error.is_refused(),
                "{name}: at a limit of {value} the scan failed for an unrelated reason: {error}"
            ),
        }
    }
    panic!("{name}: the fixture never passed, up to a limit of {search}");
}

/// Go: `TestScanRefusesWhenItRunsOutOfTime`
#[test]
fn scan_refuses_when_it_runs_out_of_time() {
    let (_dir, project) = new_project(&[("compose.yaml", BASE_COMPOSE)]);
    let limits = Limits {
        deadline: Duration::from_nanos(1),
        ..Limits::DEFAULT
    };
    let error = scan_with(&project, &limits).expect_err("past the deadline");
    assert!(error.is_refused(), "{error}");
    assert_eq!(
        error.to_string(),
        "compose project refused: scan deadline exceeded after 1ns"
    );
}

/// No Go test: a file needing more repairs than any fixed count is still read as yaml.v3 reads
/// it, since only the scan's deadline bounds the reparses (the corpus case "comments after quotes
/// many" holds Go's answer for the same shape, four times over).
#[test]
fn scan_reads_a_file_needing_many_repairs() {
    let mut compose = String::new();
    for index in 0..100 {
        writeln!(compose, "x-note-{index}: 'v'#{index}").expect("write to a String");
    }
    compose.push_str(BASE_COMPOSE);
    let (_dir, project) = new_project(&[("compose.yaml", &compose)]);
    let findings = must_scan(&project);
    assert_eq!(findings.services, vec!["web".to_owned()]);
    assert_eq!(
        findings.images.get("web").map(String::as_str),
        Some("nginx:1.29")
    );
}

/// No Go test: a block scalar that ends the file without a line break gets none, and a byte
/// order mark where a token starts is text, both as libyaml (and so Compose) reads them.
#[test]
fn scan_reads_a_block_scalar_at_the_end_and_a_bom_as_compose_does() {
    let compose = format!("{BASE_COMPOSE}    env_file: |\n      web.env");
    let (_dir, project) = new_project(&[("compose.yaml", &compose), ("web.env", "TZ=UTC\n")]);
    want_paths(&project, &must_scan(&project), &["compose.yaml", "web.env"]);

    let compose = "services:\n  web:\n    image: \u{FEFF}nginx:1.29\n";
    let (_dir, project) = new_project(&[("compose.yaml", compose)]);
    assert_eq!(
        must_scan(&project).images.get("web").map(String::as_str),
        Some("\u{FEFF}nginx:1.29")
    );
}

/// No Go test: compose-go loads every document of a file, so a scan that read only the first
/// would prove the paths of a project Compose does not run. A second document refuses the file,
/// whether or not it is valid, and so does text after the first one that is not YAML.
#[test]
fn scan_reads_the_whole_stream() {
    for (after, line) in [
        ("---\nservices:\n  api:\n    image: nginx:1.29\n", 4),
        ("---\nfoo: [\n", 4),
        ("---\n", 4),
        ("...\n--- x\n", 5),
        ("...\nx: 1\n", 5),
    ] {
        let compose = format!("{BASE_COMPOSE}{after}");
        let (_dir, project) = new_project(&[("compose.yaml", &compose)]);
        want_refusal(
            &project,
            &format!("holds more than one YAML document (the second starts on line {line})"),
        );
    }
    for after in ["... x\n", "...\n\"b\n", "a: [\n"] {
        let compose = format!("{BASE_COMPOSE}{after}");
        let (_dir, project) = new_project(&[("compose.yaml", &compose)]);
        want_refusal(&project, "is not valid YAML");
    }
}

/// No Go test: the glued-comment repair separates only the `#` granit reports, right after the
/// token it is glued to, so every `#` that is part of a value comes out unchanged: in quoted
/// scalars (past an escaped quote too), over several lines, in block scalars and in plain ones.
#[test]
fn scan_repairs_only_a_glued_comment() {
    let images = [
        ("'nginx:1.29'#pin", "nginx:1.29"),
        ("\"nginx:1.29\"#pin", "nginx:1.29"),
        ("'a#b'", "a#b"),
        ("\"a#b\"", "a#b"),
        ("'a#b'#c", "a#b"),
        ("\"a\\\"#b\"", "a\"#b"),
        ("\"a\\\"#b\"#c", "a\"#b"),
        ("'it''s'#x", "it's"),
        ("'it''s#x'", "it's#x"),
        ("'it''#s'#x", "it'#s"),
        ("\"a\n      #b\"#c", "a #b"),
        ("'a\n      ''b''#c'#d", "a 'b'#c"),
        ("|\n      'v'#c\n", "'v'#c\n"),
        (">\n      'v'#c\n      \"w\"#d\n", "'v'#c \"w\"#d\n"),
        ("a#b", "a#b"),
        ("a#b #c", "a#b"),
    ];
    for (written, want) in images {
        let compose = format!("services:\n  web:\n    image: {written}\n");
        let (_dir, project) = new_project(&[("compose.yaml", &compose)]);
        let findings = scan_with(&project, &Limits::DEFAULT)
            .unwrap_or_else(|error| panic!("{written:?}: {error}"));
        assert_eq!(
            findings.images.get("web").map(String::as_str),
            Some(want),
            "{written:?}"
        );
    }

    // After a flow sequence's item, the comment runs to the end of the line.
    let compose = format!("{BASE_COMPOSE}    env_file: ['web.env'#c, 'x.env'\n      , 'a.env']\n");
    let (_dir, project) =
        new_project(&[("compose.yaml", &compose), ("web.env", ""), ("a.env", "")]);
    want_paths(
        &project,
        &must_scan(&project),
        &["compose.yaml", "web.env", "a.env"],
    );
}

/// No Go test: the scan reads UTF-8 only, reads NEL as the line break it is to libyaml, and
/// refuses U+2028 and U+2029, which yaml.v3 and v4 read as line breaks and granit as text,
/// wherever they are: `x-a: 1 # c<U+2028>x-b: 2` is two keys to Compose and one in a comment to
/// granit.
#[test]
fn scan_reads_utf8_only() {
    let mut utf16 = vec![0xFF, 0xFE];
    utf16.extend(BASE_COMPOSE.encode_utf16().flat_map(u16::to_le_bytes));
    let (dir, project) = new_project(&[]);
    write(&dir.path().join("compose.yaml"), &utf16);
    want_refusal(&project, "is UTF-16: save it as UTF-8");

    let compose =
        "services:\n  web:\n    image: nginx:1.29\u{85}    # c\u{85}    env_file: web.env\n";
    let (_dir, project) = new_project(&[("compose.yaml", compose), ("web.env", "")]);
    want_paths(&project, &must_scan(&project), &["compose.yaml", "web.env"]);

    for (character, name) in [
        ('\u{2028}', "LINE SEPARATOR (U+2028)"),
        ('\u{2029}', "PARAGRAPH SEPARATOR (U+2029)"),
    ] {
        for compose in [
            format!("{BASE_COMPOSE}x-a: 1{character}"),
            format!("{BASE_COMPOSE}x-a: 1 # c{character}x-b: 2\n"),
            format!("{BASE_COMPOSE}x-a: \"1{character}2\"\n"),
        ] {
            let (_dir, project) = new_project(&[("compose.yaml", &compose)]);
            want_refusal(
                &project,
                &format!("has a {name} on line 4, which Compose reads as a line break"),
            );
        }
    }

    let (dir, project) = new_project(&[]);
    write(
        &dir.path().join("compose.yaml"),
        b"services:\n  web:\n    image: \xFF\n",
    );
    want_refusal(&project, "is not valid YAML: line 3: the text is not UTF-8");
    // Lines are counted as the parser breaks them: a lone CR, a CRLF once, and NEL.
    let (dir, project) = new_project(&[]);
    write(
        &dir.path().join("compose.yaml"),
        b"services:\r\n  web:\xC2\x85    image: \xFF\n",
    );
    want_refusal(&project, "is not valid YAML: line 3: the text is not UTF-8");
    let (_dir, project) =
        new_project(&[("compose.yaml", "services:\r  web:\r    image: a\u{7}\r")]);
    want_refusal(
        &project,
        "is not valid YAML: line 3, column 13: control character U+0007 is not allowed",
    );
    let (_dir, project) = new_project(&[(
        "compose.yaml",
        "services:\r\n  web:\r\n    image: a\u{7}\r\n",
    )]);
    want_refusal(
        &project,
        "is not valid YAML: line 3, column 13: control character U+0007 is not allowed",
    );
    let (_dir, project) =
        new_project(&[("compose.yaml", "services:\n  web:\n    image: a\u{7}\n")]);
    want_refusal(
        &project,
        "is not valid YAML: line 3, column 13: control character U+0007 is not allowed",
    );
    // Stricter than Compose: go.yaml.in/yaml/v4 takes a C1 control.
    let (_dir, project) =
        new_project(&[("compose.yaml", "services:\n  web:\n    image: x\u{80}y\n")]);
    want_refusal(&project, "control character U+0080 is not allowed");
}

/// The YAML problem in the refusal of a Compose file holding `compose`, or "accepted".
fn yaml_refusal(compose: &str) -> String {
    let (_dir, project) = new_project(&[("compose.yaml", compose)]);
    match scan_with(&project, &Limits::DEFAULT) {
        Ok(_) => "accepted".to_owned(),
        Err(error) => {
            assert!(error.is_refused(), "{error} is not a refusal");
            let message = error.to_string();
            message
                .split_once("is not valid YAML: ")
                .map_or(message.clone(), |(_, problem)| problem.to_owned())
        }
    }
}

/// No Go test: a quoted scalar that meets a document indicator or the end of the file refuses
/// it, after the document as in it, at the line granit reports: the quoted scalar's own, past a
/// quote in a comment and an escaped line break.
#[test]
fn scan_refuses_a_broken_quoted_scalar() {
    let after_document = [
        "\"b\n--- c\"\n",
        "'b\n...\n'\n",
        "&x \"b\n--- c\"\n",
        "\"b\n",
        "'b\n",
        "&x \"b\n",
    ]
    .map(|after| (format!("{BASE_COMPOSE}...\n{after}"), 5));
    let in_document = [
        ("x: 1\na: \"one\\\n--- two\"\n", 2),
        ("x: 1\na: \"one\\\r\n--- two\"\n", 2),
        ("x: 1\na: \"one\\\n--- two\n", 2),
        ("a: \"one\\\n...\n\"\n", 1),
        ("z: 1\na: # it's\n  \"x\n--- y\"\n", 3),
        ("z: 1\na: # say \"hi\"\n  'x\n--- y'\n", 3),
        ("z: 1\na: # it's\n  \"x\ny\n", 3),
    ]
    .map(|(compose, line)| (compose.to_owned(), line));
    for (compose, line) in after_document.into_iter().chain(in_document) {
        let problem = yaml_refusal(&compose);
        assert!(
            problem.starts_with(&format!("line {line}, column ")),
            "{compose:?}: {problem}"
        );
    }
}
