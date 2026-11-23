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

//! The registry's JSON bodies keyed as `encoding/json` keys them (finding 164): a key names its
//! field case-insensitively, by Go's folding, and a later key for the same field wins. Each
//! expectation is go-containerregistry v0.22.1's own decode of the same body, captured with a
//! throwaway Go test (the phase 8 commit body holds it).

use serde_json::json;

use super::super::testing::{OCI_MANIFEST, Reply, Seen, digest_of, handler};
use super::super::{Error, RemoteDigest};
use super::{Stub, client, linux, reference};
use runhold_protocol::platform::Platform;

/// The OCI index media type.
const OCI_INDEX: &str = "application/vnd.oci.image.index.v1+json";

fn authorization(seen: &Seen) -> &str {
    seen.headers
        .get("authorization")
        .and_then(|value| value.to_str().ok())
        .unwrap_or_default()
}

/// A small image manifest.
fn manifest_body() -> Vec<u8> {
    json!({"schemaVersion": 2, "mediaType": OCI_MANIFEST, "config": {"size": 7, "digest": digest_of(b"config")}, "layers": []})
        .to_string()
        .into_bytes()
}

/// Resolves an image through an anonymous bearer exchange whose token endpoint answers
/// `token_body`; the registry admits only `Bearer <admitted>`.
async fn resolve_with_token(
    token_body: &'static str,
    admitted: &'static str,
) -> Result<RemoteDigest, Error> {
    let host = std::sync::Arc::new(std::sync::OnceLock::<String>::new());
    let realm_host = std::sync::Arc::clone(&host);
    let stub = Stub::start(handler(move |seen| {
        let realm = format!(
            r#"Bearer realm="http://{}/token",service="stub""#,
            realm_host.get().map_or("", String::as_str)
        );
        let reply = match seen.path.as_str() {
            "/token" => Reply::status(200)
                .header("Content-Type", "application/json")
                .body(token_body.as_bytes().to_vec()),
            _ if authorization(&seen) == format!("Bearer {admitted}") => {
                if seen.path == "/v2/" {
                    Reply::status(200)
                } else {
                    Reply::status(200)
                        .header("Content-Type", OCI_MANIFEST)
                        .body(manifest_body())
                }
            }
            _ => Reply::status(401).header("WWW-Authenticate", &realm),
        };
        async move { reply }
    }))
    .await;
    host.set(stub.host()).expect("set once");
    client()
        .resolve_digest(
            &reference(&format!("{}/test/app:1.0.0", stub.host())),
            &linux("amd64"),
        )
        .await
}

/// No Go test: `transport.Token` as `json.Unmarshal` decodes each body, captured from Go.
/// The token answer's keys match case-insensitively, by Go's folding, the last one winning.
#[tokio::test]
async fn the_token_answer_keys_match_as_go_matches_them() {
    for (body, admitted) in [
        (r#"{"Token":"upper"}"#, "upper"),
        (r#"{"access_token":"a","ACCESS_TOKEN":"b"}"#, "b"),
        (r#"{"ACCESS_TOKEN":"b","access_token":"a"}"#, "a"),
        (r#"{"token":"t","Token":null}"#, "t"),
        (r#"{"to\u212aen":"kelvin"}"#, "kelvin"),
        (r#"{"Refresh_Token":"r","token":"x"}"#, "x"),
    ] {
        let resolved = resolve_with_token(body, admitted).await;
        assert!(resolved.is_ok(), "{body}: {resolved:?}");
    }
    // A mistyped field refuses the whole answer, as Go's decoder does.
    let refused = resolve_with_token(r#"{"expires_in":"soon","token":"x"}"#, "x").await;
    assert!(refused.is_err(), "a mistyped expires_in is refused");
}

/// A registry answering `body` with `media_type` for the tag, and `child` by its digest.
async fn manifest_registry(
    media_type: &'static str,
    body: Vec<u8>,
    child: Option<Vec<u8>>,
) -> Stub {
    Stub::start(handler(move |seen| {
        let reply = if seen.path == "/v2/" {
            Reply::status(200)
        } else if seen.path.ends_with("/manifests/1.0.0") {
            Reply::status(200)
                .header("Content-Type", media_type)
                .body(body.clone())
        } else if let Some(child) = child
            .as_ref()
            .filter(|child| seen.path.ends_with(&digest_of(child)))
        {
            Reply::status(200)
                .header("Content-Type", OCI_MANIFEST)
                .body(child.clone())
        } else {
            Reply::status(404)
        };
        async move { reply }
    }))
    .await
}

/// No Go test: the bodies as `v1.ParseIndexManifest` decodes them, captured from Go.
/// An index's keys, nested ones included, match case-insensitively: the platform entry is
/// found under `Manifests`, `Digest` and `PLATFORM`, and a later `MANIFESTS` replaces it.
#[tokio::test]
async fn an_index_is_read_with_go_key_matching() {
    let child = manifest_body();
    let index = format!(
        r#"{{"Manifests":[{{"Digest":"{}","PLATFORM":{{"OS":"linux","Architecture":"arm64","Variant":"v8"}},"Size":{}}}]}}"#,
        digest_of(&child),
        child.len()
    );
    let stub = manifest_registry(OCI_INDEX, index.clone().into_bytes(), Some(child.clone())).await;
    let arm = Platform {
        os: "linux".to_owned(),
        arch: "arm64".to_owned(),
        variant: "v8".to_owned(),
    };
    let image = reference(&format!("{}/test/app:1.0.0", stub.host()));
    let resolved = client()
        .resolve_digest(&image, &arm)
        .await
        .expect("the platform entry is found");
    assert_eq!(resolved.digest, digest_of(&child));
    assert_eq!(resolved.index_digest, digest_of(index.as_bytes()));

    let replaced = format!(
        r#"{{"manifests":[{{"digest":"{}","platform":{{"os":"linux","architecture":"arm64","variant":"v8"}}}}],"MANIFESTS":[]}}"#,
        digest_of(&child)
    );
    let stub = manifest_registry(OCI_INDEX, replaced.into_bytes(), Some(child)).await;
    let image = reference(&format!("{}/test/app:1.0.0", stub.host()));
    assert!(
        client().resolve_digest(&image, &arm).await.is_err(),
        "the later, empty MANIFESTS leaves no entry for the platform"
    );
}

/// No Go test: the bodies as `v1.ParseManifest` decodes them, captured from Go.
/// The size is read with Go's key matching: `Config`, `LAYERS` and `SIZE` count (22), and a
/// repeated `config` is the last one (3).
#[tokio::test]
async fn a_manifest_size_is_read_with_go_key_matching() {
    for (body, size) in [
        (
            format!(
                r#"{{"schemaVersion":2,"mediaType":"{OCI_MANIFEST}","Config":{{"Size":10}},"LAYERS":[{{"size":5}},{{"SIZE":7}}]}}"#
            ),
            22,
        ),
        (
            format!(
                r#"{{"schemaVersion":2,"mediaType":"{OCI_MANIFEST}","config":{{"size":10}},"config":{{"size":3}}}}"#
            ),
            3,
        ),
    ] {
        let stub = manifest_registry(OCI_MANIFEST, body.clone().into_bytes(), None).await;
        let image = reference(&format!("{}/test/app:1.0.0", stub.host()));
        let resolved = client()
            .resolve_digest(&image, &linux("amd64"))
            .await
            .expect("resolves");
        assert_eq!(resolved.size_bytes, size, "{body}");
    }
}

/// No Go test: `remote.Tags` as `json.NewDecoder(r).Decode` decodes each page, captured from Go.
/// A tag page's keys match case-insensitively, the last one winning, and a `next` that is not a
/// string refuses the page.
#[tokio::test]
async fn a_tag_page_is_read_with_go_key_matching() {
    for (body, want) in [
        (r#"{"Tags":["a","b"],"tags":["c"]}"#, Some(vec!["c"])),
        (r#"{"TAGS":["x"],"Name":"repo"}"#, Some(vec!["x"])),
        (r#"{"tags":["x"],"next":5}"#, None),
    ] {
        let stub = Stub::start(handler(move |seen| {
            let reply = if seen.path == "/v2/" {
                Reply::status(200)
            } else {
                Reply::status(200)
                    .header("Content-Type", "application/json")
                    .body(body.as_bytes().to_vec())
            };
            async move { reply }
        }))
        .await;
        let listed = client()
            .list_tags(&reference(&format!("{}/test/app:1.0.0", stub.host())))
            .await;
        match want {
            Some(want) => assert_eq!(listed.expect(body), want, "{body}"),
            None => assert!(listed.is_err(), "{body}: {listed:?}"),
        }
    }
}
