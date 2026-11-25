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

//! The Go apitoken tests, ported on the check's decision: the router (M4 phase 4) writes the
//! status, the challenge and `Retry-After` from it. Also the one startup read and difference
//! 39's refusal of one file under two roles, and the seam that counts the opens.

use std::cell::RefCell;
use std::sync::Arc;
use std::sync::atomic::Ordering;

use super::*;
use crate::auth::tests::{FakeGate, TestRequest, write_file};

thread_local! {
    /// The token files opened on this thread while an [`OpenLog`] is recording.
    static OPENS: RefCell<Option<Vec<PathBuf>>> = const { RefCell::new(None) };
}

/// Notes one open of a token file, for an [`OpenLog`] recording on this thread.
pub(crate) fn record_open(path: &Path) {
    OPENS.with_borrow_mut(|opens| {
        if let Some(opens) = opens {
            opens.push(path.to_path_buf());
        }
    });
}

/// Records every token file opened on this thread from [`OpenLog::start`] until it is dropped;
/// a `current_thread` test runtime keeps startup on that thread.
pub(crate) struct OpenLog;

impl OpenLog {
    pub(crate) fn start() -> Self {
        OPENS.set(Some(Vec::new()));
        Self
    }

    /// The files opened since [`OpenLog::start`], in order; recording ends here.
    pub(crate) fn finish(self) -> Vec<PathBuf> {
        let opened = OPENS.with_borrow(|opens| opens.clone().unwrap_or_default());
        drop(self);
        opened
    }
}

impl Drop for OpenLog {
    fn drop(&mut self) {
        OPENS.set(None);
    }
}

/// One `auth.api_tokens` entry.
pub(crate) fn entry(name: &str, role: &str, path: &Path) -> config::ApiToken {
    config::ApiToken {
        name: name.to_owned(),
        role: role.to_owned(),
        token_file: path.to_path_buf(),
    }
}

fn check(gate: &Arc<FakeGate>, tokens: &[(&str, Role, &Path)]) -> ApiTokens {
    let configs: Vec<config::ApiToken> = tokens
        .iter()
        .map(|(name, role, path)| entry(name, role.as_str(), path))
        .collect();
    let loaded = load(&configs).expect("the token files load");
    ApiTokens::new(loaded, Arc::clone(gate) as Arc<dyn Gate>)
}

fn bearer(value: &str) -> TestRequest {
    TestRequest::from("192.0.2.1:1234").header("authorization", value)
}

const MISSING: Denial = Denial::Unauthenticated {
    challenge: Some(CHALLENGE_MISSING),
};
const INVALID: Denial = Denial::Unauthenticated {
    challenge: Some(CHALLENGE_INVALID),
};

/// Go: `TestLoadTokens`. Go's loader also returned the tokens that did load beside the error;
/// the one startup load refuses the whole set instead, as Go's startup did before any of them was
/// used (`checkAuthFiles`), so only the refusals are compared.
#[test]
fn load_reports_every_unusable_file() {
    let (_good_dir, good) = write_file(b"good-secret");
    let (_empty_dir, empty) = write_file(b" \n");
    let missing_dir = tempfile::tempdir().expect("a temporary directory");
    let missing = missing_dir.path().join("absent");
    let cases: [(&str, Vec<config::ApiToken>, &[&str]); 4] = [
        ("all_good", vec![entry("ci", "viewer", &good)], &[]),
        (
            "missing",
            vec![entry("ci", "viewer", &missing)],
            &["ci", "absent"],
        ),
        (
            "empty",
            vec![entry("ci", "viewer", &empty)],
            &["ci", "credential"],
        ),
        (
            "one_bad_of_two",
            vec![entry("ok", "viewer", &good), entry("bad", "viewer", &empty)],
            &["bad", "credential"],
        ),
    ];
    for (name, configs, named) in cases {
        let problems = match load(&configs) {
            Ok(loaded) => {
                assert!(named.is_empty(), "{name}: no error");
                assert_eq!(loaded.len(), configs.len(), "{name}");
                continue;
            }
            Err(problems) => problems,
        };
        let text = problems.to_string();
        match name {
            "missing" => assert!(
                matches!(&problems.0[..], [TokenFileError::Read { source, .. }]
                    if source.kind() == std::io::ErrorKind::NotFound),
                "{name}: {problems:?}"
            ),
            _ => assert!(
                matches!(&problems.0[..], [TokenFileError::Empty { .. }]),
                "{name}: {problems:?}"
            ),
        }
        for want in named {
            assert!(
                text.contains(want),
                "{name}: {text:?} does not name {want:?}"
            );
        }
        assert!(
            !text.contains("good-secret"),
            "{name}: {text:?} quotes a token"
        );
    }
}

/// One file under two roles is refused at load by its device and inode, whatever spells it: the
/// same path, a symlink and a hard link (difference 39). The error names both entries, index and
/// name, and never the token.
#[test]
fn one_file_under_two_roles_is_refused_by_its_identity() {
    let (dir, path) = write_file(b"shared-secret");
    let symlink = dir.path().join("symlink");
    std::os::unix::fs::symlink(&path, &symlink).expect("a symlink");
    let hard_link = dir.path().join("hard-link");
    std::fs::hard_link(&path, &hard_link).expect("a hard link");
    for (name, other) in [
        ("same_path", &path),
        ("symlink", &symlink),
        ("hard_link", &hard_link),
    ] {
        let configs = [entry("ops", "admin", &path), entry("ci", "viewer", other)];
        let Err(error) = load(&configs) else {
            panic!("{name}: one file under two roles loaded");
        };
        assert!(
            matches!(
                &error.0[..],
                [TokenFileError::SharedAcrossRoles { index: 1, first_index: 0, name: second, first_name, .. }]
                    if second == "ci" && first_name == "ops"
            ),
            "{name}: {error:?}"
        );
        let text = error.to_string();
        for want in [
            "\"ci\" (entry 1)",
            "\"ops\" (entry 0)",
            "under another role",
        ] {
            assert!(
                text.contains(want),
                "{name}: {text:?} does not name {want:?}"
            );
        }
        assert!(
            !text.contains("shared-secret"),
            "{name}: {text:?} quotes the token"
        );
    }
}

/// The negative controls: two distinct files under two roles load, and so does one file under
/// one role with two names, which difference 39 does not cover (finding 223).
#[test]
fn distinct_files_and_one_role_per_file_load() {
    let (_viewer_dir, viewer) = write_file(b"viewer-secret");
    let (_admin_dir, admin) = write_file(b"admin-secret");
    let gate = Arc::new(FakeGate::default());
    let loaded = load(&[
        entry("ci", "viewer", &viewer),
        entry("ops", "admin", &admin),
    ])
    .expect("two files load");
    let tokens = ApiTokens::new(loaded, Arc::clone(&gate) as Arc<dyn Gate>);
    let roles = ["viewer-secret", "admin-secret"].map(|token| {
        tokens
            .authenticate(&bearer(&format!("Bearer {token}")).view())
            .map(|identity| identity.role)
    });
    assert_eq!(roles, [Ok(Role::Viewer), Ok(Role::Admin)]);

    let loaded = load(&[
        entry("ci", "viewer", &viewer),
        entry("ci-2", "viewer", &viewer),
    ])
    .expect("one file under one role loads");
    assert_eq!(loaded.len(), 2);
}

/// The one read: startup opens each token file exactly once, and the check compares against the
/// bytes that read. A file replaced after the load changes nothing, so nothing reread it.
#[test]
#[expect(
    clippy::disallowed_methods,
    reason = "the test replaces a token file after the load"
)]
fn load_opens_each_file_once_and_the_check_keeps_what_it_read() {
    let (_first_dir, first) = write_file(b"first-secret");
    let (_second_dir, second) = write_file(b"second-secret");
    let log = OpenLog::start();
    let loaded = load(&[
        entry("ci", "viewer", &first),
        entry("ops", "admin", &second),
    ])
    .expect("the files load");
    assert_eq!(log.finish(), [first.clone(), second]);

    let replacement = first.with_file_name("replacement");
    std::fs::write(&replacement, b"replaced-secret").expect("write the replacement");
    std::fs::rename(&replacement, &first).expect("replace the file");
    let log = OpenLog::start();
    let gate = Arc::new(FakeGate::default());
    let tokens = ApiTokens::new(loaded, Arc::clone(&gate) as Arc<dyn Gate>);
    assert_eq!(
        tokens
            .authenticate(&bearer("Bearer first-secret").view())
            .map(|identity| identity.actor),
        Ok("ci".to_owned())
    );
    assert_eq!(
        tokens.authenticate(&bearer("Bearer replaced-secret").view()),
        Err(INVALID)
    );
    assert_eq!(
        log.finish(),
        Vec::<PathBuf>::new(),
        "a file was opened again"
    );
}

/// Go: `TestMiddleware_ValidBearerToken`
#[test]
fn valid_bearer_token() {
    let (_dir, path) = write_file(b"super-secret-viewer-token");
    let gate = Arc::new(FakeGate::default());
    let got = check(&gate, &[("ci-viewer", Role::Viewer, &path)])
        .authenticate(&bearer("Bearer super-secret-viewer-token").view());
    assert_eq!(
        got,
        Ok(Identity {
            actor: "ci-viewer".to_owned(),
            role: Role::Viewer,
            source: Source::ApiToken,
        })
    );
    assert_eq!(Source::ApiToken.as_str(), "api_token");
}

/// Go: `TestMiddleware_QueryTokenIsNeverAccepted`. The check reads only the `Authorization`
/// header; a request carrying the token in its query string alone has none.
#[test]
fn query_token_is_never_accepted() {
    let (_dir, path) = write_file(b"ws-token");
    let gate = Arc::new(FakeGate::default());
    let request = TestRequest::from("192.0.2.1:1234").path("/?token=ws-token");
    let got = check(&gate, &[("ws", Role::Viewer, &path)]).authenticate(&request.view());
    assert_eq!(got, Err(MISSING));
}

/// Go: `TestMiddleware_WrongToken`
#[test]
fn wrong_token() {
    let (_dir, path) = write_file(b"correct-token");
    let gate = Arc::new(FakeGate::default());
    let got = check(&gate, &[("t", Role::Viewer, &path)])
        .authenticate(&bearer("Bearer wrong-token").view());
    assert_eq!(got, Err(INVALID));
    assert_eq!(
        CHALLENGE_INVALID,
        r#"Bearer realm="runhold", error="invalid_token""#
    );
}

/// Go: `TestMiddleware_ReportsEachComparisonToTheGate`
#[test]
fn reports_each_comparison_to_the_gate() {
    let (_dir, path) = write_file(b"right");
    let gate = Arc::new(FakeGate::default());
    let tokens = check(&gate, &[("t", Role::Viewer, &path)]);
    for token in ["wrong", "right"] {
        let _ = tokens.authenticate(&bearer(&format!("Bearer {token}")).view());
    }
    gate.seen(|seen| {
        assert_eq!(seen.successes, 1);
        assert_eq!(seen.failures, [Reason::UnknownToken]);
        assert!(
            seen.costs.iter().all(|cost| *cost == Cost::Cheap),
            "{:?}",
            seen.costs
        );
        assert!(seen.modes.iter().all(|mode| *mode == AuthMode::ApiTokens));
    });
}

/// Go: `TestMiddleware_RefusedAdmissionAnswers429`
#[test]
fn refused_admission_answers_429() {
    let (_dir, path) = write_file(b"right");
    let gate = Arc::new(FakeGate::default());
    gate.refuse.store(true, Ordering::SeqCst);
    let got =
        check(&gate, &[("t", Role::Viewer, &path)]).authenticate(&bearer("Bearer right").view());
    let Err(Denial::Refused(refusal)) = got else {
        panic!("want a refusal, got {got:?}");
    };
    assert_eq!(refusal.retry_after.as_secs(), 6);
}

/// Go: `TestMiddleware_SchemeIsCaseInsensitive`
#[test]
fn scheme_is_case_insensitive() {
    let (_dir, path) = write_file(b"case-token");
    let gate = Arc::new(FakeGate::default());
    let tokens = check(&gate, &[("t", Role::Viewer, &path)]);
    for (name, header, authenticated) in [
        ("canonical", "Bearer case-token", true),
        ("lower_case", "bearer case-token", true),
        ("upper_case", "BEARER case-token", true),
        ("mixed_case", "bEaReR case-token", true),
        ("other_scheme", "Token case-token", false),
        ("no_separator", "Bearercase-token", false),
    ] {
        let got = tokens.authenticate(&bearer(header).view());
        assert_eq!(got.is_ok(), authenticated, "{name}: {got:?}");
    }
}

/// Go: `TestMiddleware_NoToken`
#[test]
fn no_token() {
    let (_dir, path) = write_file(b"some-token");
    let gate = Arc::new(FakeGate::default());
    let got = check(&gate, &[("t", Role::Viewer, &path)])
        .authenticate(&TestRequest::from("192.0.2.1:1234").view());
    assert_eq!(got, Err(MISSING));
    assert_eq!(CHALLENGE_MISSING, r#"Bearer realm="runhold""#);
    assert_eq!(gate.seen(|seen| seen.admits), 0);
}

/// Go: `TestMiddleware_AdminToken`
#[test]
fn admin_token() {
    let (_dir, path) = write_file(b"admin-secret");
    let gate = Arc::new(FakeGate::default());
    let got = check(&gate, &[("ops", Role::Admin, &path)])
        .authenticate(&bearer("Bearer admin-secret").view());
    assert_eq!(got.map(|identity| identity.role), Ok(Role::Admin));
}

/// A token whose file cannot be used refuses the whole set, so startup stops rather than
/// serving with that token left out (the path-taking constructor that logged and skipped it is
/// gone), and with the closed gate nothing is compared at all.
#[test]
fn an_unusable_file_refuses_the_set() {
    let (_dir, good) = write_file(b"good");
    let (_empty_dir, empty) = write_file(b"\n");
    let error = load(&[
        entry("good", "viewer", &good),
        entry("bad", "admin", &empty),
    ])
    .expect_err("an empty file is refused");
    assert!(
        matches!(&error.0[..], [TokenFileError::Empty { name, .. }] if name == "bad"),
        "{error:?}"
    );
    let closed = ApiTokens::new(
        load(&[entry("good", "viewer", &good)]).expect("the file loads"),
        Arc::new(crate::auth::admission::ClosedGate),
    );
    assert!(matches!(
        closed.authenticate(&bearer("Bearer good").view()),
        Err(Denial::Refused(_))
    ));
}
