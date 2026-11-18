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
 */

//! The startup credential check (`cmd/controller/main_test.go`), and the helpers the auth and
//! limiter tests share: a request, a gate that records what it is told, credential files and a
//! log capture.

use std::io::ErrorKind;
use std::net::SocketAddr;
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};

use base64::Engine as _;
use http::{HeaderMap, HeaderValue, Method};
use tempfile::TempDir;

use super::admission::{Attempt, Cost, Gate, Reason, Refusal};
use super::*;
use crate::clientip::tests::peer;
use crate::config::{ApiToken, LocalAdmin, ReverseProxy};
use crate::logger::{self, Output, tests::Buffer};

/// A request a test builds, viewed as a check reads it.
#[derive(Debug, Clone)]
pub(crate) struct TestRequest {
    method: Method,
    path: String,
    peer: Option<SocketAddr>,
    headers: HeaderMap,
}

impl TestRequest {
    /// `GET /` from `remote_addr`, Go's `RemoteAddr` text (`httptest`'s default is
    /// `192.0.2.1:1234`).
    pub(crate) fn from(remote_addr: &str) -> Self {
        Self {
            method: Method::GET,
            path: "/".to_owned(),
            peer: peer(remote_addr),
            headers: HeaderMap::new(),
        }
    }

    pub(crate) fn path(mut self, path: &str) -> Self {
        path.clone_into(&mut self.path);
        self
    }

    /// Adds a header line.
    pub(crate) fn header(mut self, name: &'static str, value: &str) -> Self {
        self.headers
            .append(name, HeaderValue::from_str(value).expect("a header value"));
        self
    }

    /// Adds a header whose value is raw bytes, which need not be UTF-8.
    pub(crate) fn header_bytes(mut self, name: &'static str, value: &[u8]) -> Self {
        self.headers.append(
            name,
            HeaderValue::from_bytes(value).expect("a header value"),
        );
        self
    }

    /// Go's `SetBasicAuth`.
    pub(crate) fn basic(self, user: &str, password: &str) -> Self {
        let encoded =
            base64::engine::general_purpose::STANDARD.encode(format!("{user}:{password}"));
        self.header("authorization", &format!("Basic {encoded}"))
    }

    pub(crate) fn view(&self) -> Request<'_> {
        Request {
            method: &self.method,
            path: &self.path,
            peer: self.peer,
            headers: &self.headers,
        }
    }
}

/// What a [`FakeGate`] was asked and told.
#[derive(Debug, Default)]
pub(crate) struct Seen {
    pub(crate) admits: usize,
    pub(crate) modes: Vec<AuthMode>,
    pub(crate) costs: Vec<Cost>,
    pub(crate) successes: usize,
    pub(crate) failures: Vec<Reason>,
}

/// Admits until told to refuse, and records what it was asked and told. Each peer is its own
/// client.
#[derive(Debug, Default)]
pub(crate) struct FakeGate {
    pub(crate) refuse: AtomicBool,
    seen: Arc<Mutex<Seen>>,
}

impl FakeGate {
    pub(crate) fn seen<T>(&self, read: impl FnOnce(&Seen) -> T) -> T {
        read(&self.seen.lock().expect("lock"))
    }
}

impl Gate for FakeGate {
    fn admit(&self, _: &Request<'_>, mode: AuthMode, cost: Cost) -> Result<Attempt, Refusal> {
        {
            let mut seen = self.seen.lock().expect("lock");
            seen.admits += 1;
            seen.modes.push(mode);
            seen.costs.push(cost);
        }
        if self.refuse.load(Ordering::SeqCst) {
            return Err(Refusal {
                reason: Reason::Throttled,
                retry_after: std::time::Duration::from_secs(6),
            });
        }
        let seen = Arc::clone(&self.seen);
        Ok(Attempt::new(move |ending| {
            let mut seen = seen.lock().expect("lock");
            match ending {
                Ok(()) => seen.successes += 1,
                Err(reason) => seen.failures.push(reason),
            }
        }))
    }

    fn client(&self, request: &Request<'_>) -> String {
        request
            .peer
            .map(|peer| peer.to_string())
            .unwrap_or_default()
    }
}

/// A file holding `content` in a directory of its own.
#[expect(
    clippy::disallowed_methods,
    reason = "a test writes the credential file the check reads"
)]
pub(crate) fn write_file(content: &[u8]) -> (TempDir, PathBuf) {
    let dir = tempfile::tempdir().expect("a temporary directory");
    let path = dir.path().join("credential");
    std::fs::write(&path, content).expect("write the file");
    (dir, path)
}

/// A bcrypt hash of `password` at Go's `bcrypt.MinCost`, as Go's `GenerateFromPassword` writes it
/// (`$2a$`).
pub(crate) fn hash_of(password: &str) -> String {
    bcrypt::hash_with_salt(password, 4, [7; 16])
        .expect("a hash")
        .format_for_version(bcrypt::Version::TwoA)
}

/// Captures what is logged, in the text format without the time, while the guard lives.
pub(crate) fn capture_logs() -> (Buffer, tracing::dispatcher::DefaultGuard) {
    let buffer = Buffer::default();
    let dispatch = logger::build(
        crate::config::Log {
            format: crate::config::LogFormat::Text,
            level: crate::config::LogLevel::Info,
            include_time: false,
        },
        Output::new(buffer.clone()),
    );
    let guard = tracing_setup::testing::set_default(&dispatch);
    (buffer, guard)
}

fn auth(mode: AuthMode) -> Auth {
    Auth {
        mode,
        bootstrap_token: crate::config::Secret::default(),
        reverse_proxy: ReverseProxy::default(),
        local_admin: LocalAdmin::default(),
        api_tokens: Vec::new(),
    }
}

fn local_admin(path: PathBuf) -> Auth {
    let mut auth = auth(AuthMode::LocalAdmin);
    auth.local_admin.password_file = path;
    auth
}

fn api_tokens(paths: &[&PathBuf]) -> Auth {
    let mut auth = auth(AuthMode::ApiTokens);
    auth.api_tokens = paths
        .iter()
        .zip('a'..)
        .map(|(path, letter)| ApiToken {
            name: format!("token-{letter}"),
            role: "viewer".to_owned(),
            token_file: (*path).clone(),
        })
        .collect();
    auth
}

/// Recognises the kind of a refusal.
type Kind = dyn Fn(&AuthFilesError) -> bool;

/// Go: `TestCheckAuthFiles`
#[test]
fn check_auth_files_refuses_unusable_files() {
    let (_hash_dir, hash) = write_file(hash_of("hunter2").as_bytes());
    let (_empty_dir, empty) = write_file(b"");
    let (_plain_dir, plaintext) = write_file(b"hunter2");
    let (_good_dir, good) = write_file(b"secret-a");
    let (_newline_dir, newline) = write_file(b"\n");
    let missing_dir = tempfile::tempdir().expect("a temporary directory");
    let missing = missing_dir.path().join("absent");

    for (name, auth) in [
        ("local_admin_hash", local_admin(hash.clone())),
        ("api_tokens_good", api_tokens(&[&good])),
        ("reverse_proxy_reads_no_file", auth(AuthMode::ReverseProxy)),
        ("none_reads_no_file", auth(AuthMode::None)),
    ] {
        check_auth_files(&auth).unwrap_or_else(|error| panic!("{name}: {error}"));
    }

    let not_found = |error: &AuthFilesError| match error {
        AuthFilesError::LocalAdmin(local_admin::LoadHashError::Read { source, .. }) => {
            source.kind() == ErrorKind::NotFound
        }
        AuthFilesError::ApiTokens(api_token::LoadTokensError(problems)) => {
            problems.iter().any(|problem| {
                matches!(problem, api_token::TokenFileError::Read { source, .. }
                    if source.kind() == ErrorKind::NotFound)
            })
        }
        AuthFilesError::LocalAdmin(_) => false,
    };
    let empty_password = |error: &AuthFilesError| {
        matches!(
            error,
            AuthFilesError::LocalAdmin(local_admin::LoadHashError::Empty { .. })
        )
    };
    let not_bcrypt = |error: &AuthFilesError| {
        matches!(
            error,
            AuthFilesError::LocalAdmin(local_admin::LoadHashError::NotBcrypt { .. })
        )
    };
    let empty_token = |error: &AuthFilesError| match error {
        AuthFilesError::ApiTokens(api_token::LoadTokensError(problems)) => problems
            .iter()
            .all(|problem| matches!(problem, api_token::TokenFileError::Empty { .. })),
        AuthFilesError::LocalAdmin(_) => false,
    };
    let cases: [(&str, Auth, &Kind, &str); 5] = [
        (
            "local_admin_missing",
            local_admin(missing.clone()),
            &not_found,
            "auth.local_admin.password_file",
        ),
        (
            "local_admin_empty",
            local_admin(empty),
            &empty_password,
            "auth.local_admin.password_file",
        ),
        (
            "local_admin_plaintext",
            local_admin(plaintext),
            &not_bcrypt,
            "auth.local_admin.password_file",
        ),
        (
            "api_tokens_missing",
            api_tokens(&[&good, &missing]),
            &not_found,
            "auth.api_tokens",
        ),
        (
            "api_tokens_empty",
            api_tokens(&[&newline]),
            &empty_token,
            "auth.api_tokens",
        ),
    ];
    for (name, auth, kind, key) in cases {
        let error = check_auth_files(&auth).expect_err(name);
        assert!(kind(&error), "{name}: {error:?}");
        let text = error.to_string();
        assert!(
            text.starts_with(key),
            "{name}: {text:?} does not lead with {key}"
        );
        assert!(
            !text.contains("hunter2") && !text.contains("secret-a"),
            "{name}: {text:?} quotes a credential"
        );
    }
}

/// Go's `strings.TrimSpace`, on the cases a credential file meets.
#[test]
fn trim_space_trims_unicode_space_and_stops_at_invalid_bytes() {
    for (input, want) in [
        (&b" \t token \r\n"[..], &b"token"[..]),
        ("\u{a0}token\u{85}".as_bytes(), b"token"),
        (b"  ", b""),
        (b"", b""),
        (b" \xfftoken\xff ", b"\xfftoken\xff"),
        (b"a b", b"a b"),
    ] {
        assert_eq!(trim_space(input), want, "{input:?}");
    }
}
