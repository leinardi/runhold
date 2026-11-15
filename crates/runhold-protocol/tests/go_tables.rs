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

//! The shared vocabulary against Go's own answers: the registry hosts
//! (`testenv/fixtures/registry/hosts.json`), the image references
//! (`testenv/fixtures/image/references.json`) and the credential scrubber
//! (`testenv/fixtures/redact/credentials.json`).

use std::fs;
use std::path::PathBuf;

use serde_json::Value;

fn fixture(relative: &str) -> Value {
    let path = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("../../testenv/fixtures")
        .join(relative);
    let text =
        fs::read_to_string(&path).unwrap_or_else(|error| panic!("{}: {error}", path.display()));
    serde_json::from_str(&text).unwrap_or_else(|error| panic!("{}: {error}", path.display()))
}

fn rows(relative: &str) -> Vec<Value> {
    let rows = fixture(relative)["rows"]
        .as_array()
        .unwrap_or_else(|| panic!("{relative} has no rows array"))
        .clone();
    assert!(!rows.is_empty(), "{relative} has no rows");
    rows
}

fn text<'row>(row: &'row Value, key: &str) -> &'row str {
    row[key].as_str().unwrap_or("")
}

/// Every host of the table normalises, or is refused with Go's text.
#[test]
fn registry_hosts_match_go() {
    for row in rows("registry/hosts.json") {
        let input = text(&row, "input");
        let got = runhold_protocol::registry::hostnorm::normalize(input);
        match row.get("error") {
            Some(error) => assert_eq!(
                got.map_err(|error| error.to_string()),
                Err(error.as_str().unwrap().to_owned()),
                "{input:?}"
            ),
            None => assert_eq!(got.ok().as_deref(), Some(text(&row, "output")), "{input:?}"),
        }
    }
}

/// `redact.Credentials` over the inputs of Go's tests and its edge cases.
#[test]
fn credentials_match_go() {
    for row in rows("redact/credentials.json") {
        let input = text(&row, "input");
        assert_eq!(
            runhold_protocol::redact::credentials(input),
            text(&row, "output"),
            "{} {}",
            text(&row, "source"),
            text(&row, "name")
        );
    }
}

/// `image.Parse` and its predicates, and distribution/reference's normalisation, over the table.
#[test]
fn image_references_match_go() {
    use runhold_protocol::image::{self, reference::Reference};
    for row in rows("image/references.json") {
        let input = text(&row, "input");
        match image::parse(input) {
            Ok(parsed) => {
                assert!(
                    row.get("error").is_none(),
                    "{input:?}: Go refused it, Rust read {parsed:?}"
                );
                assert_eq!(parsed.registry, text(&row, "registry"), "{input:?}");
                assert_eq!(parsed.repository, text(&row, "repository"), "{input:?}");
                assert_eq!(parsed.tag, text(&row, "tag"), "{input:?}");
                assert_eq!(parsed.digest, text(&row, "digest"), "{input:?}");
                assert_eq!(parsed.has_tag, row["hasTag"], "{input:?}");
                assert_eq!(parsed.has_digest, row["hasDigest"], "{input:?}");
                assert_eq!(image::base_ref(&parsed), text(&row, "baseRef"), "{input:?}");
                assert_eq!(image::is_semver_pinned(&parsed), row["semver"], "{input:?}");
            }
            Err(error) => assert_eq!(error.to_string(), text(&row, "error"), "{input:?}"),
        }
        assert_eq!(
            image::base_ref_of(input),
            text(&row, "baseRefOf"),
            "{input:?}"
        );
        assert_eq!(image::is_image_id(input), row["imageId"], "{input:?}");
        assert_eq!(image::digest_of(input), text(&row, "digestOf"), "{input:?}");
        match Reference::parse_normalized_named(input) {
            Ok(named) => {
                assert_eq!(named.to_string(), text(&row, "normalized"), "{input:?}");
                assert_eq!(
                    named.tag_name_only().familiar_string(),
                    text(&row, "familiar"),
                    "{input:?}"
                );
            }
            Err(error) => assert_eq!(
                error.to_string(),
                text(&row, "normalizedError"),
                "{input:?}"
            ),
        }
    }
}
