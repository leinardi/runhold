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

//! The expected values come from a Go run of `internal/composedecl` (a portgen test).

use jiff::tz::Offset;
use runhold_protocol::wire::ComposeProjectDeclarations;

use super::*;

const VERSION: i64 = COMPOSE_PROJECTS_SNAPSHOT_VERSION;

fn strings(values: &[&str]) -> Vec<String> {
    values.iter().map(|value| (*value).to_owned()).collect()
}

fn numbered(prefix: &str, count: usize) -> Vec<String> {
    (0..count).map(|idx| format!("{prefix}{idx}")).collect()
}

fn project(name: &str) -> ComposeProjectDeclarations {
    ComposeProjectDeclarations {
        project: name.to_owned(),
        ..ComposeProjectDeclarations::default()
    }
}

fn snapshot(complete: bool, projects: Vec<ComposeProjectDeclarations>) -> ComposeProjectsSnapshot {
    ComposeProjectsSnapshot {
        version: VERSION,
        complete,
        projects,
        ..ComposeProjectsSnapshot::default()
    }
}

fn sanitized(input: &ComposeProjectsSnapshot) -> Snapshot {
    sanitize(input).unwrap_or_else(|| panic!("the snapshot was refused: {input:?}"))
}

/// Go: `TestSanitizeRefusesASchemaItCannotRead`, its subtests as table rows. Its "nothing at
/// all" row (a nil pointer) has no Rust counterpart: `sanitize` takes a reference.
#[test]
fn sanitize_refuses_a_schema_it_cannot_read() {
    let cases = [
        ("no version", 0),
        ("a negative version", -1),
        ("a version from later", VERSION + 1),
    ];

    for (name, version) in cases {
        let input = ComposeProjectsSnapshot {
            version,
            ..ComposeProjectsSnapshot::default()
        };

        // Refused rather than reinterpreted: a newer agent's meaning is not something to guess
        // at, and guessing changes which resources read as in use.
        assert_eq!(sanitize(&input), None, "{name}");
    }
}

/// Go: `TestSanitizeKeepsWhatItCanAndSortsIt`, compared whole against the Go run's result.
#[test]
fn sanitize_keeps_what_it_can_and_sorts_it() {
    let collected_at = GoTime::parse_rfc3339("2026-11-16T10:20:30.123456Z")
        .unwrap_or_else(|error| panic!("{error}"));
    let input = ComposeProjectsSnapshot {
        version: VERSION,
        generation: 7,
        collected_at,
        complete: true,
        incomplete_reason: String::new(),
        projects: vec![
            ComposeProjectDeclarations {
                project: "media".to_owned(),
                services: strings(&["web", "api", "web"]),
                network_keys: strings(&["backend", "default"]),
                volume_keys: strings(&["data"]),
            },
            ComposeProjectDeclarations {
                services: strings(&["site"]),
                ..project("blog")
            },
        ],
    };

    let want = Snapshot {
        generation: 7,
        collected_at,
        complete: true,
        incomplete_reason: String::new(),
        projects: vec![
            Project {
                project: "blog".to_owned(),
                services: strings(&["site"]),
                ..Project::default()
            },
            Project {
                project: "media".to_owned(),
                services: strings(&["api", "web"]),
                network_keys: strings(&["backend", "default"]),
                volume_keys: strings(&["data"]),
            },
        ],
    };
    assert_eq!(sanitize(&input), Some(want));
}

/// Go: `TestSanitizeDegradesToUnknownRatherThanTruncatingQuietly`, subtest "more projects than
/// fit".
#[test]
fn sanitize_degrades_on_more_projects_than_fit() {
    let projects = numbered("project-", MAX_PROJECTS + 5)
        .iter()
        .map(|name| project(name))
        .collect();
    let result = sanitized(&snapshot(true, projects));

    assert_eq!(result.projects.len(), MAX_PROJECTS);
    // The point of the cap is the flag: a shortened set that still read as complete would report
    // the resources of the projects it dropped as unused.
    assert!(!result.complete);
    assert_eq!(
        result.incomplete_reason,
        "the agent reported more Compose projects than one snapshot may carry"
    );
}

/// Go: `TestSanitizeDegradesToUnknownRatherThanTruncatingQuietly`, subtest "more names than
/// fit".
#[test]
fn sanitize_degrades_on_more_names_than_fit() {
    let input = snapshot(
        true,
        vec![ComposeProjectDeclarations {
            volume_keys: numbered("volume-", MAX_VOLUME_KEYS + 3),
            ..project("media")
        }],
    );
    let result = sanitized(&input);

    assert_eq!(result.projects[0].volume_keys.len(), MAX_VOLUME_KEYS);
    assert!(
        !result.complete,
        "a project cut short was reported complete"
    );
}

/// Go: `TestSanitizeDegradesToUnknownRatherThanTruncatingQuietly`, subtest "a name nothing
/// could match".
#[test]
fn sanitize_degrades_on_a_name_nothing_could_match() {
    let input = snapshot(
        true,
        vec![
            ComposeProjectDeclarations {
                network_keys: strings(&["backend", "  "]),
                ..project("media")
            },
            project("  "),
            project(&"p".repeat(MAX_NAME_BYTES + 1)),
        ],
    );
    let result = sanitized(&input);

    // Dropping a name silently would understate what a project declares, which is the direction
    // that ends with a resource being called safe to remove.
    let want = Snapshot {
        complete: false,
        incomplete_reason: "the agent reported a networks entry with no usable name (and more)"
            .to_owned(),
        projects: vec![Project {
            project: "media".to_owned(),
            network_keys: strings(&["backend"]),
            ..Project::default()
        }],
        ..Snapshot::default()
    };
    assert_eq!(result, want);
}

/// Go: `TestSanitizeDegradesToUnknownRatherThanTruncatingQuietly`, subtest "the same project
/// twice"; the second spelling is padded, as trimming happens before the duplicate check.
#[test]
fn sanitize_degrades_on_the_same_project_twice() {
    let input = snapshot(
        true,
        vec![
            ComposeProjectDeclarations {
                volume_keys: strings(&["data"]),
                ..project("media")
            },
            ComposeProjectDeclarations {
                volume_keys: strings(&["other"]),
                ..project(" media ")
            },
        ],
    );
    let result = sanitized(&input);

    // One is kept and the set stops being authoritative, rather than one silently overwriting
    // the other.
    let want = Snapshot {
        complete: false,
        incomplete_reason:
            "the agent reported a project with no usable name, or the same project twice".to_owned(),
        projects: vec![Project {
            project: "media".to_owned(),
            volume_keys: strings(&["data"]),
            ..Project::default()
        }],
        ..Snapshot::default()
    };
    assert_eq!(result, want);
}

/// Go: `TestSanitizeNeverUpgradesAnIncompleteSnapshot`.
#[test]
fn sanitize_never_upgrades_an_incomplete_snapshot() {
    let input = ComposeProjectsSnapshot {
        incomplete_reason: "one project could not be enumerated".to_owned(),
        ..snapshot(false, vec![project("media")])
    };
    let result = sanitized(&input);

    // The agent knows its acquisition failed; nothing here may decide otherwise because the part
    // that did arrive looks fine.
    assert!(!result.complete);
    assert_eq!(
        result.incomplete_reason,
        "one project could not be enumerated"
    );
}

/// The reasons and kept names of the Go run's other `Sanitize` cases.
#[test]
fn sanitize_matches_the_go_reasons() {
    let services = |values: Vec<String>| ComposeProjectDeclarations {
        services: values,
        ..project("m")
    };
    let networks = |values: Vec<String>| ComposeProjectDeclarations {
        network_keys: values,
        ..project("m")
    };
    let volumes = |values: Vec<String>| ComposeProjectDeclarations {
        volume_keys: values,
        ..project("m")
    };
    let with_reason = |complete: bool, reason: &str, projects| ComposeProjectsSnapshot {
        incomplete_reason: reason.to_owned(),
        ..snapshot(complete, projects)
    };

    let cases: Vec<(&str, ComposeProjectsSnapshot, bool, &str)> = vec![
        ("empty project list", snapshot(true, vec![]), true, ""),
        (
            "too many services",
            snapshot(true, vec![services(numbered("s", MAX_SERVICES + 1))]),
            false,
            "the agent reported more services than one project may declare",
        ),
        (
            "too many networks",
            snapshot(true, vec![networks(numbered("n", MAX_NETWORK_KEYS + 1))]),
            false,
            "the agent reported more networks than one project may declare",
        ),
        (
            "too many volumes",
            snapshot(true, vec![volumes(numbered("v", MAX_VOLUME_KEYS + 1))]),
            false,
            "the agent reported more volumes than one project may declare",
        ),
        (
            "bad service entries",
            snapshot(
                true,
                vec![services(strings(&["ok", " ", &"s".repeat(257)]))],
            ),
            false,
            "the agent reported a services entry with no usable name (and more)",
        ),
        (
            "bad network entry",
            snapshot(true, vec![networks(strings(&[""]))]),
            false,
            "the agent reported a networks entry with no usable name",
        ),
        (
            "bad volume entry",
            snapshot(true, vec![volumes(strings(&["\t"]))]),
            false,
            "the agent reported a volumes entry with no usable name",
        ),
        (
            "agent reason then a problem",
            with_reason(false, "agent said", vec![project("")]),
            false,
            "agent said (and more)",
        ),
        (
            "agent reason already followed",
            with_reason(true, "x (and more)", vec![project("")]),
            false,
            "x (and more)",
        ),
        (
            "complete with a reason",
            with_reason(true, "odd", vec![]),
            true,
            "odd",
        ),
        (
            "many problems",
            snapshot(
                true,
                vec![
                    project(""),
                    services(strings(&[""])),
                    ComposeProjectDeclarations {
                        volume_keys: numbered("v", 200),
                        ..project("b")
                    },
                ],
            ),
            false,
            "the agent reported a project with no usable name, or the same project twice \
             (and more)",
        ),
    ];

    for (name, input, complete, reason) in cases {
        let result = sanitized(&input);
        assert_eq!(result.complete, complete, "{name}");
        assert_eq!(result.incomplete_reason, reason, "{name}");
    }
}

/// Go's run: an empty list is kept as no names, a name of exactly the limit is kept, and Go's
/// `TrimSpace` set is Rust's `trim` (U+0085 and U+3000 trimmed; U+200B and U+FEFF kept).
#[test]
fn sanitize_matches_the_go_names() {
    let at_limit = snapshot(
        true,
        vec![ComposeProjectDeclarations {
            services: vec!["s".repeat(MAX_NAME_BYTES)],
            ..project(&"p".repeat(MAX_NAME_BYTES))
        }],
    );
    let result = sanitized(&at_limit);
    assert!(result.complete);
    assert_eq!(result.projects[0].project.len(), MAX_NAME_BYTES);
    assert_eq!(
        result.projects[0].services,
        vec!["s".repeat(MAX_NAME_BYTES)]
    );

    let empty = snapshot(
        true,
        vec![ComposeProjectDeclarations {
            services: Vec::new(),
            ..project("a")
        }],
    );
    assert_eq!(
        sanitized(&empty).projects,
        vec![Project {
            project: "a".to_owned(),
            ..Project::default()
        }]
    );

    let spaces = snapshot(
        true,
        vec![ComposeProjectDeclarations {
            services: strings(&["\u{85}web ", "\u{200b}zw\u{200b}", "\u{feff}bom"]),
            network_keys: strings(&["  "]),
            ..project(" media\u{3000}")
        }],
    );
    let want = Snapshot {
        complete: false,
        incomplete_reason: "the agent reported a networks entry with no usable name".to_owned(),
        projects: vec![Project {
            project: "media".to_owned(),
            services: strings(&["web", "\u{200b}zw\u{200b}", "\u{feff}bom"]),
            ..Project::default()
        }],
        ..Snapshot::default()
    };
    assert_eq!(sanitized(&spaces), want);
}

/// Go's run: the agent's reason is cut to 512 bytes at a character start, and " (and more)" is
/// then appended past the bound (a Go quirk kept).
#[test]
fn sanitize_truncates_the_reason_as_go_does() {
    let cases = [
        ("a".repeat(511) + "\u{e9}tail", "a".repeat(511), false),
        ("b".repeat(600), "b".repeat(512) + " (and more)", true),
        (
            "c".repeat(509) + "\u{20ac}",
            "c".repeat(509) + "\u{20ac}",
            false,
        ),
        ("c".repeat(510) + "\u{20ac}x", "c".repeat(510), false),
    ];

    for (reason, want, with_problem) in cases {
        let projects = if with_problem {
            vec![project("")]
        } else {
            Vec::new()
        };
        let input = ComposeProjectsSnapshot {
            incomplete_reason: reason.clone(),
            ..snapshot(false, projects)
        };
        assert_eq!(sanitized(&input).incomplete_reason, want, "{reason}");
    }
}

/// Go: `TestFitsWireGuardsTheConnectionItself`, with the Go run's sizes.
#[test]
fn fits_wire_guards_the_connection_itself() {
    let small = snapshot(false, vec![project("media")]);
    assert_eq!(
        fits_wire(&small),
        WireFit {
            fits: true,
            encoded_bytes: 115
        }
    );

    // An oversized envelope does not arrive truncated: it drops the connection, and one that is
    // always oversized reconnects forever, so the producer checks before sending.
    let huge = snapshot(
        false,
        (0..MAX_PROJECTS)
            .map(|idx| ComposeProjectDeclarations {
                volume_keys: (0..MAX_VOLUME_KEYS)
                    .map(|key| format!("{}{key}", "v".repeat(MAX_NAME_BYTES)))
                    .collect(),
                ..project(&format!("project-{idx}"))
            })
            .collect(),
    );
    assert_eq!(
        fits_wire(&huge),
        WireFit {
            fits: false,
            encoded_bytes: 2_141_909
        }
    );
}

/// The Go run's encodings, byte for byte: what the controller receives is what Go would send.
#[test]
fn fits_wire_measures_the_go_encoding() {
    let full = ComposeProjectsSnapshot {
        version: VERSION,
        generation: 42,
        collected_at: GoTime::parse_rfc3339("2026-11-16T10:20:30.123456Z")
            .unwrap_or_else(|error| panic!("{error}")),
        complete: false,
        incomplete_reason: "why <&>\u{2028}".to_owned(),
        projects: vec![
            ComposeProjectDeclarations {
                project: "a<b>&c".to_owned(),
                services: strings(&["web"]),
                network_keys: strings(&["default"]),
                volume_keys: strings(&["data"]),
            },
            ComposeProjectDeclarations {
                services: Vec::new(),
                ..project("empty")
            },
        ],
    };
    let offset = ComposeProjectsSnapshot {
        collected_at: GoTime::parse_rfc3339("2026-01-02T03:04:05.0000001+01:00")
            .unwrap_or_else(|error| panic!("{error}")),
        ..snapshot(true, Vec::new())
    };

    let cases = [
        (
            snapshot(false, vec![project("media")]),
            r#"{"version":1,"generation":0,"collectedAt":"0001-01-01T00:00:00Z","complete":false,"projects":[{"project":"media"}]}"#,
        ),
        (
            ComposeProjectsSnapshot::default(),
            r#"{"version":0,"generation":0,"collectedAt":"0001-01-01T00:00:00Z","complete":false}"#,
        ),
        (
            full,
            r#"{"version":1,"generation":42,"collectedAt":"2026-11-16T10:20:30.123456Z","complete":false,"incompleteReason":"why \u003c\u0026\u003e\u2028","projects":[{"project":"a\u003cb\u003e\u0026c","services":["web"],"networkKeys":["default"],"volumeKeys":["data"]},{"project":"empty"}]}"#,
        ),
        (
            offset,
            r#"{"version":1,"generation":0,"collectedAt":"2026-01-02T03:04:05.0000001+01:00","complete":true}"#,
        ),
    ];

    for (input, want) in cases {
        let encoded = go_json::to_string(&input).unwrap_or_else(|error| panic!("{error}"));
        assert_eq!(encoded, want);
        assert_eq!(
            fits_wire(&input),
            WireFit {
                fits: true,
                encoded_bytes: want.len()
            }
        );
    }
}

/// Go's run: an encoding of exactly `MAX_ENCODED_BYTES` fits and one byte more does not.
#[test]
fn fits_wire_boundary_is_inclusive() {
    for (pad, fits, encoded_bytes) in [(1_048_472, true, 1_048_576), (1_048_473, false, 1_048_577)]
    {
        let input = ComposeProjectsSnapshot {
            incomplete_reason: "x".repeat(pad),
            ..snapshot(false, Vec::new())
        };
        assert_eq!(
            fits_wire(&input),
            WireFit {
                fits,
                encoded_bytes
            }
        );
    }
}

/// Go's run: a stamp `json.Marshal` refuses is reported as not fitting, size 0. Go's case was
/// the year 10000, which a `GoTime` cannot hold; the year -1 is Go's other side of the same
/// refusal (`year outside of range [0,9999]`).
#[test]
fn fits_wire_refuses_what_cannot_be_encoded() {
    let year = Offset::UTC
        .to_timestamp(jiff::civil::datetime(-1, 1, 1, 0, 0, 0, 0))
        .unwrap_or_else(|error| panic!("{error}"));
    let input = ComposeProjectsSnapshot {
        collected_at: GoTime::utc(year),
        ..snapshot(false, Vec::new())
    };
    assert_eq!(
        fits_wire(&input),
        WireFit {
            fits: false,
            encoded_bytes: 0
        }
    );
}
