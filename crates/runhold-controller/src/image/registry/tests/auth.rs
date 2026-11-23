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
//! Basic and Bearer against a stub registry: no Go test of its own covers these (the Go client
//! relies on go-containerregistry's), so they pin what the port took from its `transport`
//! package: Basic only to the host the credential names, the token exchange with the scope and
//! service, and the secret never in a URL.

use std::sync::{Arc, Mutex, PoisonError};

use base64::Engine as _;
use serde_json::json;
use tempfile::TempDir;

use super::super::testing::{Reply, Seen, handler};
use super::super::{Client, CredentialStore, Kind};
use super::{Stub, linux, reference};
use crate::auth::tests::write_file;
use crate::config::{Registry, RegistryAuth};

const USER: &str = "runhold";
const PASSWORD: &str = "correct-horse-battery-staple";

fn basic() -> String {
    format!(
        "Basic {}",
        base64::engine::general_purpose::STANDARD.encode(format!("{USER}:{PASSWORD}"))
    )
}

/// A client with the test credential configured for `host`.
fn authenticated(host: &str) -> ([TempDir; 2], Client) {
    let (user_dir, user) = write_file(USER.as_bytes());
    let (pass_dir, pass) = write_file(format!("{PASSWORD}\n").as_bytes());
    let store = CredentialStore::new(&[Registry {
        host: host.to_owned(),
        auth: RegistryAuth {
            kind: "file".to_owned(),
            username_file: user,
            password_file: pass,
            ..RegistryAuth::default()
        },
    }])
    .unwrap();
    (
        [user_dir, pass_dir],
        Client::builder(Some(store)).build().unwrap(),
    )
}

fn authorization(seen: &Seen) -> &str {
    seen.headers
        .get("authorization")
        .and_then(|value| value.to_str().ok())
        .unwrap_or_default()
}

fn manifest() -> Reply {
    Reply::status(200)
        .header("Content-Type", super::super::testing::OCI_MANIFEST)
        .body(
            json!({"schemaVersion": 2, "config": {"size": 7, "digest": super::super::testing::digest_of(b"config")}, "layers": []})
                .to_string()
                .into_bytes(),
        )
}

/// A recorder of every request a stub saw.
type Log = Arc<Mutex<Vec<Seen>>>;

fn requests(log: &Log) -> Vec<Seen> {
    log.lock().unwrap_or_else(PoisonError::into_inner).clone()
}

#[tokio::test]
async fn basic_challenge_sends_the_configured_credential() {
    let log = Log::default();
    let recorded = Arc::clone(&log);
    let stub = Stub::start(handler(move |seen| {
        recorded
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .push(seen.clone());
        let reply = if authorization(&seen) == basic() {
            if seen.path == "/v2/" {
                Reply::status(200)
            } else {
                manifest()
            }
        } else {
            Reply::status(401).header("WWW-Authenticate", r#"Basic realm="registry""#)
        };
        async move { reply }
    }))
    .await;
    let (_dir, client) = authenticated(&stub.host());

    let resolved = client
        .resolve_digest(
            &reference(&format!("{}/test/app:1.0.0", stub.host())),
            &linux("amd64"),
        )
        .await
        .unwrap();
    assert!(!resolved.anonymous, "a matched credential is not anonymous");
    assert_eq!(resolved.size_bytes, 7);
    let seen = requests(&log);
    assert!(
        seen.iter().any(
            |request| request.path.contains("/manifests/") && authorization(request) == basic()
        ),
        "{seen:?}"
    );
    assert!(
        seen.iter().all(|request| !request.query.contains(PASSWORD)),
        "the password never travels in a URL"
    );
}

#[tokio::test]
async fn bearer_challenge_exchanges_the_credential_for_a_token() {
    let log = Log::default();
    let recorded = Arc::clone(&log);
    let realm = Arc::new(Mutex::new(String::new()));
    let realm_of_stub = Arc::clone(&realm);
    let stub = Stub::start(handler(move |seen| {
        recorded
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .push(seen.clone());
        let challenge = format!(
            r#"Bearer realm="{}",service="stub-registry""#,
            realm_of_stub.lock().unwrap_or_else(PoisonError::into_inner)
        );
        let reply = match seen.path.as_str() {
            "/token" if authorization(&seen) == basic() => {
                Reply::json(200, &json!({"token": "issued-token"}))
            }
            "/token" => Reply::status(401),
            _ if authorization(&seen) == "Bearer issued-token" => {
                if seen.path == "/v2/" {
                    Reply::status(200)
                } else {
                    manifest()
                }
            }
            _ => Reply::status(401).header("WWW-Authenticate", &challenge),
        };
        async move { reply }
    }))
    .await;
    *realm.lock().unwrap_or_else(PoisonError::into_inner) = format!("http://{}/token", stub.host());
    let (_dir, client) = authenticated(&stub.host());

    client
        .resolve_digest(
            &reference(&format!("{}/test/app:1.0.0", stub.host())),
            &linux("amd64"),
        )
        .await
        .unwrap();
    let seen = requests(&log);
    let token = seen
        .iter()
        .find(|request| request.path == "/token")
        .expect("a token request");
    assert_eq!(token.param("service"), Some("stub-registry"));
    assert_eq!(token.param("scope"), Some("repository%3Atest%2Fapp%3Apull"));
    assert!(
        seen.iter()
            .any(|request| request.path.contains("/manifests/")
                && authorization(request) == "Bearer issued-token"),
        "{seen:?}"
    );
}

#[tokio::test]
async fn a_refused_credential_is_auth_failed_and_an_absent_one_names_the_host() {
    let stub = Stub::start(handler(|_| async {
        Reply::status(401).header("WWW-Authenticate", r#"Basic realm="registry""#)
    }))
    .await;
    let image = reference(&format!("{}/test/app:1.0.0", stub.host()));

    let (_dir, client) = authenticated(&stub.host());
    let refused = client.list_tags(&image).await.unwrap_err();
    assert_eq!(refused.kind(), Kind::AuthFailed, "{refused}");

    let anonymous = Client::builder(None)
        .build()
        .unwrap()
        .list_tags(&image)
        .await
        .unwrap_err();
    assert_eq!(anonymous.kind(), Kind::NoCredential, "{anonymous}");
    assert!(anonymous.to_string().contains(&stub.host()), "{anonymous}");
}
