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

//! QA-151: a registry's error details and a challenge's parameters read as the registry's own
//! grammar writes them, not as Go's `%v` dump.

use std::collections::BTreeMap;

use super::super::session::challenge_params;
use super::super::wire::diagnostics;

/// The details of `body`'s errors, in order.
fn details(body: &str) -> Vec<Option<String>> {
    diagnostics(body.as_bytes())
        .into_iter()
        .map(|diagnostic| diagnostic.detail)
        .collect()
}

/// Distribution's refusal of an anonymous pull, as the lab's registry answered it.
#[test]
fn a_denied_access_reads_as_its_token_scope() {
    let body = r#"{"errors":[{"code":"UNAUTHORIZED","message":"authentication required","detail":[{"Type":"repository","Class":"","Name":"library/herdquay","Action":"pull"}]}]}"#;
    assert_eq!(
        details(body),
        [Some("repository:library/herdquay:pull".to_owned())]
    );
}

#[test]
fn several_accesses_join_their_actions_per_resource() {
    let body = r#"{"errors":[{"code":"DENIED","message":"denied","detail":[
        {"Type":"repository","Name":"acme/app","Action":"pull"},
        {"Type":"repository","Name":"acme/app","Action":"push"},
        {"Type":"repository","Class":"plugin","Name":"acme/tool","Action":"pull"}]}]}"#;
    assert_eq!(
        details(body),
        [Some(
            "repository:acme/app:pull,push repository(plugin):acme/tool:pull".to_owned()
        )]
    );
}

#[test]
fn a_detail_that_is_no_access_reads_as_its_json() {
    let body = r#"{"errors":[
        {"code":"A","message":"one","detail":{"Tag":"1.2","limit":5}},
        {"code":"B","message":"two","detail":"plain words"},
        {"code":"C","message":"three","detail":[{"Type":"repository","Name":"x"}]},
        {"code":"D","message":"four","detail":null}]}"#;
    assert_eq!(
        details(body),
        [
            Some(r#"{"Tag":"1.2","limit":5}"#.to_owned()),
            Some("plain words".to_owned()),
            Some(r#"[{"Name":"x","Type":"repository"}]"#.to_owned()),
            None,
        ]
    );
}

#[test]
fn a_challenge_s_parameters_read_as_the_header_writes_them() {
    let parameters = BTreeMap::from([
        ("scope".to_owned(), "repository:acme/app:pull".to_owned()),
        ("service".to_owned(), "registry.example".to_owned()),
    ]);
    assert_eq!(
        challenge_params(&parameters),
        r#"scope="repository:acme/app:pull", service="registry.example""#
    );
}
