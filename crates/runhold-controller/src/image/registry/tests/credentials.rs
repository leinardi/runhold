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
//! The secrets, the credential store and the error classification (`registry_test.go`).

use std::path::PathBuf;

use tempfile::TempDir;

use super::super::error::{Diagnostic, Failure, StatusError, classify};
use super::super::{CredentialStore, Kind, Secret};
use crate::auth::tests::write_file;
use crate::config::{Registry, RegistryAuth};

fn file_registry(host: &str, user: PathBuf, pass: PathBuf) -> Registry {
    Registry {
        host: host.to_owned(),
        auth: RegistryAuth {
            kind: "file".to_owned(),
            username_file: user,
            password_file: pass,
            ..RegistryAuth::default()
        },
    }
}

/// A user file and a password file holding `user` and `pass`, each in a directory of its own.
fn files(user: &str, pass: &str) -> ([TempDir; 2], PathBuf, PathBuf) {
    let (user_dir, user_file) = write_file(user.as_bytes());
    let (pass_dir, pass_file) = write_file(pass.as_bytes());
    ([user_dir, pass_dir], user_file, pass_file)
}

fn refused(registries: &[Registry]) -> String {
    CredentialStore::new(registries).unwrap_err().to_string()
}

/// Go: `TestSecret_Redaction`
#[test]
fn secret_redaction() {
    let (_dir, path) = write_file(b"hunter2\n");
    let secret = Secret::from_file(&path).unwrap();
    assert_eq!(
        secret.expose(),
        b"hunter2",
        "the raw value, trailing newline trimmed"
    );
    assert_eq!(secret.to_string(), "***");
    assert_eq!(format!("{secret:?}"), "***");
    assert_eq!(serde_json::to_string(&secret).unwrap(), r#""***""#);
}

/// Go: `TestSecret_FileNotFound`
#[test]
fn secret_file_not_found() {
    let error = Secret::from_file(std::path::Path::new("/nonexistent/path/to/secret")).unwrap_err();
    assert_eq!(
        error.to_string(),
        r#"read secret file "/nonexistent/path/to/secret": open /nonexistent/path/to/secret: no such file or directory"#
    );
}

/// Go: `TestNewCredentialStore_RejectsPlaintextPassword`
#[test]
fn new_credential_store_rejects_plaintext_password() {
    let mut registry = file_registry("ghcr.io", "/some/user".into(), "/some/pass".into());
    registry.auth.password = "secret123".to_owned().into();
    assert_eq!(
        refused(&[registry]),
        r#"registry "ghcr.io": plaintext password is not allowed; use password_file or password_env instead"#
    );
}

/// Go: `TestNewCredentialStore_RejectsUnsupportedAuthType`
#[test]
fn new_credential_store_rejects_unsupported_auth_type() {
    let registry = Registry {
        host: "ghcr.io".to_owned(),
        auth: RegistryAuth {
            kind: "oauth".to_owned(),
            ..RegistryAuth::default()
        },
    };
    assert_eq!(
        refused(&[registry]),
        r#"registry "ghcr.io": unsupported auth type "oauth"; supported types are "file" and "env""#
    );
}

/// Go: `TestNewCredentialStore_LoadsCredentialsFromFiles`
#[test]
fn new_credential_store_loads_credentials_from_files() {
    let (_dir, user, pass) = files("myuser", "mytoken\n");
    let store = CredentialStore::new(&[file_registry("ghcr.io", user, pass)]).unwrap();
    let credential = store
        .credential_for("ghcr.io")
        .expect("the known host is matched");
    assert_eq!(credential.username(), b"myuser");
    assert_eq!(
        credential.password.expose(),
        b"mytoken",
        "the trailing newline is trimmed"
    );
    assert!(
        store.credential_for("registry.example.com").is_none(),
        "an unknown host is anonymous and unmatched"
    );
}

/// Go: `TestNewCredentialStore_RejectsConflictingAliases`
#[test]
fn new_credential_store_rejects_conflicting_aliases() {
    let (_dir, user, pass) = files("u", "p");
    let registries = [
        file_registry("docker.io", user.clone(), pass.clone()),
        file_registry("registry-1.docker.io", user, pass),
    ];
    assert_eq!(
        refused(&registries),
        r#"registry "registry-1.docker.io": normalizes to "index.docker.io", which is already configured by another registries[] entry"#
    );
}

/// Go: `TestNewCredentialStore_RejectsUnparseableHost`
#[test]
fn new_credential_store_rejects_unparseable_host() {
    let registry = Registry {
        host: "not a valid host/with spaces".to_owned(),
        auth: RegistryAuth {
            kind: "file".to_owned(),
            ..RegistryAuth::default()
        },
    };
    assert_eq!(
        refused(&[registry]),
        r#"registry "not a valid host/with spaces": registry host "not a valid host/with spaces": registries must be valid RFC 3986 URI authorities: not a valid host/with spaces"#
    );
}

/// Go: `TestNewCredentialStore_RejectsSchemeOnlyHost`
#[test]
fn new_credential_store_rejects_scheme_only_host() {
    let registry = Registry {
        host: "https://".to_owned(),
        auth: RegistryAuth {
            kind: "file".to_owned(),
            ..RegistryAuth::default()
        },
    };
    assert_eq!(
        refused(&[registry]),
        r#"registry "https://": registry host "https://": strips down to an empty authority"#
    );
}

/// Go: `TestNewCredentialStore_AliasMatchesConfiguredHost`
#[test]
fn new_credential_store_alias_matches_configured_host() {
    let (_dir, user, pass) = files("myuser", "mytoken");
    let store =
        CredentialStore::new(&[file_registry("https://index.docker.io/v1/", user, pass)]).unwrap();
    let credential = store
        .credential_for("docker.io")
        .expect("docker.io matches the legacy spelling");
    assert_eq!(credential.username(), b"myuser");
}

/// Go: `TestNewCredentialStore_EmptyConfig`
#[test]
fn new_credential_store_empty_config() {
    let store = CredentialStore::new(&[]).unwrap();
    assert!(store.credential_for("docker.io").is_none());
}

/// The file-type rules Go's `loadCredential` applies, in its words.
#[test]
fn new_credential_store_names_the_missing_file() {
    let registry = file_registry("ghcr.io", PathBuf::new(), "/x".into());
    assert_eq!(
        refused(&[registry]),
        r#"registry "ghcr.io": username_file is required for auth type "file""#
    );
    let missing = file_registry(
        "ghcr.io",
        "/nonexistent/user".into(),
        "/nonexistent/pass".into(),
    );
    assert_eq!(
        refused(&[missing]),
        r#"registry "ghcr.io": load username: read secret file "/nonexistent/user": open /nonexistent/user: no such file or directory"#
    );
}

fn status(status: u16) -> Failure {
    Failure::Status(StatusError {
        method: "GET".to_owned(),
        url: "https://registry.example.com/v2/".to_owned(),
        status,
        diagnostics: Vec::new(),
        raw_body: String::new(),
    })
}

/// Go: `TestClassifyError`
#[test]
fn classify_error() {
    for (code, matched, want) in [
        (401, true, Kind::AuthFailed),
        (403, true, Kind::Forbidden),
        (401, false, Kind::NoCredential),
        (403, false, Kind::NoCredential),
        (404, true, Kind::NotFound),
        (429, true, Kind::RateLimited),
        (500, true, Kind::Transport),
    ] {
        let classified = classify(&status(code), matched, "registry.example.com");
        assert_eq!(
            classified.kind(),
            want,
            "{code} matched={matched}: {classified}"
        );
    }
}

/// Go: `TestClassifyError_NoCredentialNamesHost`
#[test]
fn classify_error_no_credential_names_host() {
    let classified = classify(&status(401), false, "ghcr.io");
    assert_eq!(
        classified.to_string(),
        "no credential configured for registry: ghcr.io: GET https://registry.example.com/v2/: \
         unexpected status code 401 Unauthorized"
    );
}

/// go-containerregistry's `transport.Error` texts: one diagnostic, several, a raw body, and a
/// detail printed as Go's `%v`.
#[test]
fn status_error_texts() {
    let with = |diagnostics: Vec<Diagnostic>, raw_body: &str| {
        Failure::Status(StatusError {
            method: "GET".to_owned(),
            url: "https://r/v2/a/manifests/1".to_owned(),
            status: 404,
            diagnostics,
            raw_body: raw_body.to_owned(),
        })
        .to_string()
    };
    let diagnostic = |code: &str, message: &str, detail: Option<&str>| Diagnostic {
        code: code.to_owned(),
        message: message.to_owned(),
        detail: detail.map(str::to_owned),
    };
    assert_eq!(
        with(
            vec![diagnostic("MANIFEST_UNKNOWN", "manifest unknown", None)],
            "{}"
        ),
        "GET https://r/v2/a/manifests/1: MANIFEST_UNKNOWN: manifest unknown"
    );
    assert_eq!(
        with(
            vec![
                diagnostic("A", "one", Some("repository:x:pull")),
                diagnostic("B", "two", None)
            ],
            "{}"
        ),
        "GET https://r/v2/a/manifests/1: multiple errors returned: A: one; repository:x:pull; B: two"
    );
    assert_eq!(
        with(Vec::new(), "not json"),
        "GET https://r/v2/a/manifests/1: unexpected status code 404 Not Found: not json"
    );
}
