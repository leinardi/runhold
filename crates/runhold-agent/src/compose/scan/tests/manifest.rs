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

//! Go's `manifest_test.go`: the classification manifest against the pinned plugin's schema, the
//! scanner's own `match` arms, the scanner's behaviour and the Dockerfile that installs the plugin.

use std::collections::BTreeMap;
use std::path::PathBuf;

use super::super::yaml::{self, Kind, Node};
use super::{BASE_COMPOSE, Findings, must_scan, new_project, want_paths, want_refusal};
use crate::compose::scan::{
    Class, MANIFEST_SOURCE, Manifest, ManifestError, load_manifest, parse_manifest,
};

/// The checked-in key list of the pinned plugin's schema, the other half of the classification
/// contract (a copy of Go's `testdata/plugin-schema-v5.6.1.yaml`).
const SCHEMA: &str = include_str!("../testdata/plugin-schema-v5.6.1.yaml");

/// The scanner source whose `match` arms the manifest must cover.
const INSPECT_SOURCE: &str = include_str!("../inspect.rs");

/// A path under the repository root.
fn repository(path: &str) -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("../..")
        .join(path)
}

fn manifest() -> Manifest {
    load_manifest().expect("the shipped manifest")
}

fn scopes() -> [(&'static str, BTreeMap<String, Class>); 2] {
    let manifest = manifest();
    [
        ("topLevel", manifest.top_level),
        ("service", manifest.service),
    ]
}

/// What an `accept` key's fixture must produce: a proven path, an image for `web`, or an external
/// declaration (kind, key, name).
struct Accept {
    compose: String,
    path: Option<&'static str>,
    image: Option<&'static str>,
    external: Option<(&'static str, &'static str, &'static str)>,
}

fn accept_fixtures() -> BTreeMap<&'static str, Accept> {
    let fixture = |compose: String, path, image, external| Accept {
        compose,
        path,
        image,
        external,
    };
    let base = BASE_COMPOSE;
    BTreeMap::from([
        (
            "topLevel.services",
            fixture(base.to_owned(), None, Some("nginx:1.29"), None),
        ),
        (
            "topLevel.configs",
            fixture(
                format!("{base}configs:\n  app:\n    file: web.env\n"),
                Some("web.env"),
                None,
                None,
            ),
        ),
        (
            "topLevel.secrets",
            fixture(
                format!("{base}secrets:\n  app:\n    file: web.env\n"),
                Some("web.env"),
                None,
                None,
            ),
        ),
        (
            "service.image",
            fixture(base.to_owned(), None, Some("nginx:1.29"), None),
        ),
        (
            "service.env_file",
            fixture(
                format!("{base}    env_file: web.env\n"),
                Some("web.env"),
                None,
                None,
            ),
        ),
        (
            "service.label_file",
            fixture(
                format!("{base}    label_file: web.env\n"),
                Some("web.env"),
                None,
                None,
            ),
        ),
        (
            "service.volumes",
            fixture(
                format!("{base}    volumes:\n      - ./web.env:/etc/app.env\n"),
                Some("web.env"),
                None,
                None,
            ),
        ),
        // Networks and volumes name no path and no image: what the scanner takes from them is
        // which resources Compose will not create, and what they are really called.
        (
            "topLevel.networks",
            fixture(
                format!("{base}networks:\n  shared:\n    external: true\n    name: proxy\n"),
                None,
                None,
                Some(("network", "shared", "proxy")),
            ),
        ),
        // No `name:` override, so the key is the name, which is what Compose itself looks for.
        (
            "topLevel.volumes",
            fixture(
                format!("{base}volumes:\n  data:\n    external: true\n"),
                None,
                None,
                Some(("volume", "data", "data")),
            ),
        ),
    ])
}

/// Each `deny` key's fixture: its presence alone must refuse the project.
fn deny_fixtures() -> BTreeMap<&'static str, String> {
    let base = BASE_COMPOSE;
    BTreeMap::from([
        (
            "topLevel.include",
            format!("include:\n  - other.yaml\n{base}"),
        ),
        (
            "service.extends",
            format!("{base}    extends:\n      file: other.yaml\n      service: base\n"),
        ),
        (
            "service.build",
            format!("{base}    build:\n      context: .\n"),
        ),
        (
            "service.provider",
            "services:\n  db:\n    provider:\n      type: awesomecloud\n".to_owned(),
        ),
        (
            "topLevel.models",
            format!("models:\n  llm:\n    model: ai/smollm2\n{base}"),
        ),
        (
            "topLevel.jobs",
            format!(
                "jobs:\n  migrate:\n    image: busybox:1.37\n    triggers:\n      manual: \
                    true\n{base}"
            ),
        ),
        (
            "service.models",
            format!("{base}    models:\n      - llm\n"),
        ),
        (
            "service.pre_start",
            format!(
                "{base}    pre_start:\n      - image: busybox:1.37\n        command: [\"true\"]\n"
            ),
        ),
    ])
}

/// One sequence of text scalars under a key of the schema's root mapping.
fn schema_keys<'node>(root: &'node Node, scope: &str) -> Vec<&'node str> {
    let entries = root
        .content
        .chunks(2)
        .find_map(|pair| match pair {
            [key, value] if key.value == scope => Some(value),
            _ => None,
        })
        .unwrap_or_else(|| panic!("the schema has no {scope} list"));
    assert_eq!(entries.kind, Kind::Sequence, "{scope}");
    entries
        .content
        .iter()
        .map(|entry| entry.value.as_str())
        .collect()
}

/// Go: `TestManifestClassifiesEveryKeyOfThePinnedSchema`
///
/// The test that makes "every other key is inert" an assertion rather than an assumption: without
/// it the manifest only grows by hand, and a key nobody thought about is silently treated as
/// inert, which is how `models:` would have got in.
#[test]
fn manifest_classifies_every_key_of_the_pinned_schema() {
    let root = yaml::parse(SCHEMA.as_bytes(), usize::MAX)
        .expect("parse the schema")
        .expect("a document");
    for (scope, classified) in scopes() {
        let keys = schema_keys(&root, scope);
        for key in &keys {
            assert!(
                classified.contains_key(*key),
                "the pinned plugin has {scope} key {key:?}, which the manifest does not classify; \
                 it would be treated as inert without anyone having decided that"
            );
        }
        // The other direction too: a manifest entry for a key the plugin does not have is a stale
        // classification, and stale entries are how a reader comes to trust a list that is wrong.
        for key in classified.keys() {
            assert!(
                keys.contains(&key.as_str()),
                "the manifest classifies {scope} key {key:?}, which the schema does not list"
            );
        }
    }
}

/// Every string literal a `match` arm in the named function of `inspect.rs` branches on.
fn match_arm_keys(function: &str) -> Vec<String> {
    let start = INSPECT_SOURCE
        .find(&format!("fn {function}("))
        .unwrap_or_else(|| panic!("inspect.rs has no {function}"));
    let body = &INSPECT_SOURCE[start..];
    let end = body.find("\n    }\n").expect("the end of the function");
    let keys: Vec<String> = body[..end]
        .lines()
        .map(str::trim_start)
        .filter(|line| line.starts_with('"'))
        .filter_map(|line| line.split_once("=>"))
        .flat_map(|(pattern, _)| pattern.split('|'))
        .map(|literal| literal.trim().trim_matches('"').to_owned())
        .collect();
    assert!(
        !keys.is_empty(),
        "{function} has no match arms in inspect.rs; this test is no longer reading the scanner"
    );
    keys
}

/// Go: `TestManifestClassifiesEveryKeyTheScannerActsOn`
///
/// Reads the scanner's own `match` arms rather than a second hand-written list: adding an arm
/// without classifying it is exactly the drift this test exists to catch.
#[test]
fn manifest_classifies_every_key_the_scanner_acts_on() {
    let manifest = manifest();
    for (scope, function, classified) in [
        ("topLevel", "inspect_top_level", &manifest.top_level),
        ("service", "inspect_service", &manifest.service),
    ] {
        for key in match_arm_keys(function) {
            let class = classified.get(&key).unwrap_or_else(|| {
                panic!(
                    "the scanner acts on {scope} key {key:?}, which the manifest does not classify"
                )
            });
            assert_ne!(
                *class,
                Class::Inert,
                "the scanner acts on {scope} key {key:?}, so classifying it inert is false"
            );
        }
    }
}

/// One external declaration reached the findings under the right kind.
fn want_external(findings: &Findings, (kind, key, name): (&str, &str, &str)) {
    let declared = if kind == "volume" {
        &findings.external_volumes
    } else {
        &findings.external_networks
    };
    let got = declared
        .get(key)
        .unwrap_or_else(|| panic!("external {kind} {key:?} was not recorded ({declared:?})"));
    assert_eq!(got, name, "external {kind} {key:?}");
}

/// Go: `TestManifestAcceptKeysAreActuallyRead`
///
/// A key classified `accept` that the scanner does not read would claim coverage the project
/// never gets.
#[test]
fn manifest_accept_keys_are_actually_read() {
    let fixtures = accept_fixtures();
    for (scope, keys) in scopes() {
        for (key, _) in keys
            .into_iter()
            .filter(|(_, class)| *class == Class::Accept)
        {
            let name = format!("{scope}.{key}");
            let fixture = fixtures.get(name.as_str()).unwrap_or_else(|| {
                panic!("{name} is classified accept but no fixture proves the scanner reads it")
            });
            let (_dir, project) =
                new_project(&[("compose.yaml", &fixture.compose), ("web.env", "TZ=UTC\n")]);
            let findings = must_scan(&project);
            if let Some(path) = fixture.path {
                want_paths(&project, &findings, &["compose.yaml", path]);
            }
            if let Some(image) = fixture.image {
                assert_eq!(
                    findings.images.get("web").map(String::as_str),
                    Some(image),
                    "{name}"
                );
            }
            if let Some(external) = fixture.external {
                want_external(&findings, external);
            }
        }
    }
}

/// Go: `TestManifestDenyKeysAreActuallyRefused`
#[test]
fn manifest_deny_keys_are_actually_refused() {
    let fixtures = deny_fixtures();
    for (scope, keys) in scopes() {
        for (key, _) in keys.into_iter().filter(|(_, class)| *class == Class::Deny) {
            let name = format!("{scope}.{key}");
            let compose = fixtures.get(name.as_str()).unwrap_or_else(|| {
                panic!("{name} is classified deny but no fixture proves the scanner refuses it")
            });
            let (_dir, project) =
                new_project(&[("compose.yaml", compose), ("other.yaml", BASE_COMPOSE)]);
            want_refusal(&project, "");
        }
    }
}

/// Go: `TestManifestInertKeysAreIgnoredEvenWhenTheyLookLikePaths`
///
/// Gives every inert key a value that would be read as a path if the scanner read that key at
/// all. This proves the scanner ignores the key; that Compose gives it no path- or image-bearing
/// meaning is a reading of the pinned schema recorded in the manifest for a human to re-check.
#[test]
fn manifest_inert_keys_are_ignored_even_when_they_look_like_paths() {
    for (scope, keys) in scopes() {
        for (key, _) in keys.into_iter().filter(|(_, class)| *class == Class::Inert) {
            let compose = if scope == "topLevel" {
                format!("{BASE_COMPOSE}{key}: ./probe.env\n")
            } else {
                format!("{BASE_COMPOSE}    {key}: ./probe.env\n")
            };
            let (_dir, project) =
                new_project(&[("compose.yaml", &compose), ("probe.env", "TZ=UTC\n")]);
            let findings = must_scan(&project);
            // Only the compose file itself: the probe path must not have been picked up, and no
            // second image may have appeared from a key nobody reads.
            want_paths(&project, &findings, &["compose.yaml"]);
            assert_eq!(
                findings.images,
                BTreeMap::from([("web".to_owned(), "nginx:1.29".to_owned())]),
                "{scope}.{key}"
            );
        }
    }
}

/// Go's `(?m)^FROM\s+(\S+?):(\S+?)@(sha256:[0-9a-f]{64})\s`: a `FROM` line's image, version and
/// digest, when its first word is a pinned reference.
fn pinned_from(line: &str) -> Option<(&str, &str, &str)> {
    let rest = line.strip_prefix("FROM")?;
    if !rest.starts_with(char::is_whitespace) {
        return None;
    }
    let rest = rest.trim_start();
    let reference = rest.split(char::is_whitespace).next()?;
    // The pattern needs whitespace after the digest, so a reference ending the file is no match.
    if rest.len() == reference.len() {
        return None;
    }
    let (name, digest) = reference.split_once('@')?;
    let (image, version) = name.split_once(':')?;
    let hex = digest.strip_prefix("sha256:")?;
    let valid = !image.is_empty()
        && !version.is_empty()
        && hex.len() == 64
        && hex
            .bytes()
            .all(|byte| matches!(byte, b'0'..=b'9' | b'a'..=b'f'));
    valid.then_some((image, version, digest))
}

/// Go: `TestManifestPinsThePluginTheDockerfileInstalls`
///
/// The Dockerfile read is still Go's `deployments/docker/agent-compose.Dockerfile`, the one that
/// installs the plugin until the Rust images replace it.
#[test]
fn manifest_pins_the_plugin_the_dockerfile_installs() {
    let manifest = manifest();
    let path = repository("deployments/docker/agent-compose.Dockerfile");
    let dockerfile = std::fs::read_to_string(&path).expect("read the Dockerfile");
    let pins: Vec<_> = dockerfile
        .lines()
        .filter_map(pinned_from)
        .filter(|(image, _, _)| *image == manifest.plugin.image)
        .collect();
    assert!(
        !pins.is_empty(),
        "{} installs no image named {:?}; the manifest classifies a plugin nothing ships",
        path.display(),
        manifest.plugin.image
    );
    // A plugin bump changes this line, and this test is what makes the bump fail until every key
    // of the new schema has been re-classified in the manifest.
    for (image, version, digest) in pins {
        assert_eq!(version, manifest.plugin.version, "the version of {image}");
        assert_eq!(digest, manifest.plugin.digest, "the digest of {image}");
    }
}

/// Go: `TestParseManifestRejectsAClassItCannotAct`
#[test]
fn parse_manifest_rejects_a_class_it_cannot_act() {
    // A typo'd class is worse than a missing key: the key looks classified, and every behaviour
    // test above skips it because it matches neither accept, deny, nor inert.
    let error = parse_manifest(b"plugin:\n  version: v2.40.0\ntopLevel:\n  services: acccept\n")
        .expect_err("a typo'd class");
    assert!(
        matches!(error, ManifestError::UnknownClass { .. }),
        "{error:?}"
    );
    assert_eq!(
        error.to_string(),
        "compose classification manifest: topLevel.services has unknown class \"acccept\""
    );

    let error = parse_manifest(b"plugin:\n  version: [not, a, string]\n").expect_err("not one");
    assert_eq!(
        error.to_string(),
        "parse compose classification manifest: yaml: unmarshal errors:\n  line 2: cannot \
         unmarshal !!seq into string"
    );
}

/// Go: `TestShippedManifestIsWellFormed`
///
/// Every class of the shipped file parsed into one of the three by construction, so what is left
/// to assert is the pin.
#[test]
fn shipped_manifest_is_well_formed() {
    let manifest = manifest();
    for (scope, keys) in scopes() {
        assert!(!keys.is_empty(), "the manifest classifies no {scope} key");
    }
    assert!(
        !manifest.plugin.digest.is_empty(),
        "the manifest names no plugin digest, so it classifies no particular build"
    );
}

/// The embedded copies are the Go package's files while it ships: the manifest and the schema
/// list are the same contract on both sides.
#[test]
fn copies_match_the_go_package() {
    for (copy, original) in [
        (MANIFEST_SOURCE, "internal/composescan/manifest.yaml"),
        (
            SCHEMA,
            "internal/composescan/testdata/plugin-schema-v5.6.1.yaml",
        ),
    ] {
        let path = repository(original);
        let Ok(go) = std::fs::read_to_string(&path) else {
            // The Go package is gone: the copies are the originals now.
            continue;
        };
        assert_eq!(
            copy,
            go,
            "{} has drifted from its Rust copy",
            path.display()
        );
    }
}
