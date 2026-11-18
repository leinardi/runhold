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
//! status, the challenge and `Retry-After` from it.

use std::sync::Arc;
use std::sync::atomic::Ordering;

use super::*;
use crate::auth::tests::{FakeGate, TestRequest, write_file};

fn check(gate: &Arc<FakeGate>, tokens: &[(&str, Role, &Path)]) -> ApiTokens {
    let configs: Vec<TokenConfig> = tokens
        .iter()
        .map(|(name, role, path)| TokenConfig {
            name: (*name).to_owned(),
            role: *role,
            token_file: path.to_path_buf(),
        })
        .collect();
    ApiTokens::new(&configs, Arc::clone(gate) as Arc<dyn Gate>)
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

/// Go: `TestLoadTokens`
#[test]
fn load_tokens_reports_every_unusable_file() {
    let (_good_dir, good) = write_file(b"good-secret");
    let (_empty_dir, empty) = write_file(b" \n");
    let missing_dir = tempfile::tempdir().expect("a temporary directory");
    let missing = missing_dir.path().join("absent");
    let config = |name: &str, path: &Path| TokenConfig {
        name: name.to_owned(),
        role: Role::Viewer,
        token_file: path.to_path_buf(),
    };
    let cases: [(&str, Vec<TokenConfig>, usize, &[&str]); 4] = [
        ("all_good", vec![config("ci", &good)], 1, &[]),
        (
            "missing",
            vec![config("ci", &missing)],
            0,
            &["ci", "absent"],
        ),
        (
            "empty",
            vec![config("ci", &empty)],
            0,
            &["ci", "credential"],
        ),
        (
            "one_bad_of_two",
            vec![config("ok", &good), config("bad", &empty)],
            1,
            &["bad", "credential"],
        ),
    ];
    for (name, configs, loaded, named) in cases {
        let (tokens, problems) = load_tokens(&configs);
        assert_eq!(tokens.len(), loaded, "{name}");
        let Some(problems) = problems else {
            assert!(named.is_empty(), "{name}: no error");
            continue;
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

/// A token whose file cannot be used authenticates nobody, while the tokens that loaded keep
/// working, and with the closed gate nothing is compared at all.
#[test]
fn an_unusable_file_drops_only_its_token() {
    let (_dir, good) = write_file(b"good");
    let (_empty_dir, empty) = write_file(b"\n");
    let gate = Arc::new(FakeGate::default());
    let tokens = check(
        &gate,
        &[("good", Role::Viewer, &good), ("bad", Role::Admin, &empty)],
    );
    assert!(tokens.authenticate(&bearer("Bearer good").view()).is_ok());
    assert_eq!(tokens.authenticate(&bearer("Bearer ").view()), Err(MISSING));
    let closed = ApiTokens::new(
        &[TokenConfig {
            name: "good".to_owned(),
            role: Role::Viewer,
            token_file: good.clone(),
        }],
        Arc::new(crate::auth::admission::ClosedGate),
    );
    assert!(matches!(
        closed.authenticate(&bearer("Bearer good").view()),
        Err(Denial::Refused(_))
    ));
}
