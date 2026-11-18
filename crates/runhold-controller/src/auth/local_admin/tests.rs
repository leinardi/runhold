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

//! The Go localadmin tests, ported on the check's decision: the router (M4 phase 4) writes the
//! status, the challenge and `Retry-After` from it.

use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use super::*;
use crate::auth::tests::{FakeGate, TestRequest, hash_of, write_file};

const DENIED: Denial = Denial::Unauthenticated {
    challenge: Some(CHALLENGE),
};

fn admin() -> Identity {
    Identity {
        actor: "admin".to_owned(),
        role: Role::Admin,
        source: Source::LocalAdmin,
    }
}

/// A comparison that counts its calls, then runs bcrypt.
fn counting_bcrypt(compares: &Arc<AtomicUsize>) -> Compare {
    let compares = Arc::clone(compares);
    Arc::new(move |hash, password| {
        compares.fetch_add(1, Ordering::SeqCst);
        bcrypt_hash::matches(hash, password)
    })
}

fn gated(gate: &Arc<FakeGate>, path: &Path, compare: Compare) -> LocalAdmin {
    LocalAdmin::with_compare(path, Arc::clone(gate) as Arc<dyn Gate>, compare)
}

async fn serve_from(check: &LocalAdmin, peer: &str, password: &str) -> Result<Identity, Denial> {
    check
        .authenticate(&TestRequest::from(peer).basic("admin", password).view())
        .await
}

async fn serve(check: &LocalAdmin, password: &str) -> Result<Identity, Denial> {
    serve_from(check, "192.0.2.1:1234", password).await
}

/// Go: `TestMiddleware_CorrectPassword`
#[tokio::test]
async fn correct_password() {
    let (_dir, path) = write_file(hash_of("hunter2").as_bytes());
    let gate = Arc::new(FakeGate::default());
    let check = LocalAdmin::new(&path, Arc::clone(&gate) as Arc<dyn Gate>);
    assert_eq!(serve(&check, "hunter2").await, Ok(admin()));
    gate.seen(|seen| {
        assert_eq!((seen.admits, seen.successes), (1, 1));
        assert!(seen.failures.is_empty(), "{:?}", seen.failures);
        assert_eq!(seen.costs, [Cost::Expensive]);
        assert_eq!(seen.modes, [AuthMode::LocalAdmin]);
    });
    assert_eq!(Source::LocalAdmin.as_str(), "local_admin");
}

/// Go: `TestMiddleware_WrongPassword`
#[tokio::test]
async fn wrong_password() {
    let (_dir, path) = write_file(hash_of("hunter2").as_bytes());
    let gate = Arc::new(FakeGate::default());
    let check = LocalAdmin::new(&path, Arc::clone(&gate) as Arc<dyn Gate>);
    assert_eq!(serve(&check, "wrongpassword").await, Err(DENIED));
    assert_eq!(CHALLENGE, r#"Basic realm="runhold""#);
    gate.seen(|seen| {
        assert_eq!(seen.successes, 0);
        assert_eq!(seen.failures, [Reason::BadPassword]);
    });
}

/// Go: `TestMiddleware_NoCredentials`
#[tokio::test]
async fn no_credentials() {
    let (_dir, path) = write_file(hash_of("hunter2").as_bytes());
    let gate = Arc::new(FakeGate::default());
    let check = LocalAdmin::new(&path, Arc::clone(&gate) as Arc<dyn Gate>);
    let got = check
        .authenticate(&TestRequest::from("192.0.2.1:1234").view())
        .await;
    assert_eq!(got, Err(DENIED));
    assert_eq!(gate.seen(|seen| seen.admits), 0);
}

/// Go: `TestMiddleware_MissingFile`
#[tokio::test]
async fn missing_file() {
    let gate = Arc::new(FakeGate::default());
    let check = LocalAdmin::new(Path::new("/nonexistent/path.hash"), gate);
    assert_eq!(serve(&check, "anything").await, Err(DENIED));
}

/// Go: `TestLoadHash`
#[test]
fn load_hash_accepts_only_a_bcrypt_hash() {
    let hash = hash_of("hunter2");
    let missing_dir = tempfile::tempdir().expect("a temporary directory");
    let missing = missing_dir.path().join("absent.hash");
    let file = |content: &str| write_file(content.as_bytes());
    let cases = [
        ("bcrypt_hash", Some(file(&hash)), None),
        (
            "bcrypt_hash_with_newline",
            Some(file(&format!("{hash}\n"))),
            None,
        ),
        ("missing", None, Some("read")),
        ("empty", Some(file("")), Some("empty")),
        ("whitespace", Some(file(" \n\t")), Some("empty")),
        ("plaintext", Some(file("hunter2")), Some("not bcrypt")),
        (
            "truncated_hash",
            Some(file("$2a$10$abc")),
            Some("not bcrypt"),
        ),
    ];
    for (name, written, want) in cases {
        let path = written
            .as_ref()
            .map_or(missing.clone(), |(_, path)| path.clone());
        let got = load_hash(&path);
        let Some(want) = want else {
            let loaded = got.unwrap_or_else(|error| panic!("{name}: {error}"));
            assert_eq!(loaded.0, hash.as_bytes(), "{name}");
            continue;
        };
        let error = got.expect_err(name);
        let kind = match &error {
            LoadHashError::Read { source, .. } if source.kind() == std::io::ErrorKind::NotFound => {
                "read"
            }
            LoadHashError::Read { .. } => "other read",
            LoadHashError::Empty { .. } => "empty",
            LoadHashError::NotBcrypt { .. } => "not bcrypt",
        };
        assert_eq!(kind, want, "{name}: {error}");
        let text = error.to_string();
        assert!(
            text.contains(&path.display().to_string()),
            "{name}: {text:?} does not name the path"
        );
        assert!(
            !text.contains("hunter2") && !text.contains("'h'"),
            "{name}: {text:?} quotes the content"
        );
    }
}

/// Go: `TestMiddleware_UnusableFileRejectsEveryRequest`
#[tokio::test]
async fn unusable_file_rejects_every_request() {
    for content in ["", "hunter2"] {
        let (_dir, path) = write_file(content.as_bytes());
        let gate = Arc::new(FakeGate::default());
        let check = gated(
            &gate,
            &path,
            Arc::new(|hash: &[u8], password: &[u8]| hash == password),
        );
        assert_eq!(serve(&check, content).await, Err(DENIED), "{content:?}");
    }
}

/// Go: `TestMiddleware_RefusedAdmissionComparesNothing`
#[tokio::test]
async fn refused_admission_compares_nothing() {
    let (_dir, path) = write_file(hash_of("hunter2").as_bytes());
    let compares = Arc::new(AtomicUsize::new(0));
    let gate = Arc::new(FakeGate::default());
    gate.refuse.store(true, Ordering::SeqCst);
    let check = gated(&gate, &path, counting_bcrypt(&compares));
    let got = serve(&check, "guess").await;
    let Err(Denial::Refused(refusal)) = got else {
        panic!("want a refusal, got {got:?}");
    };
    assert_eq!(refusal.retry_after, Duration::from_secs(6));
    assert_eq!(compares.load(Ordering::SeqCst), 0);
}

/// Go: `TestMiddleware_VerifiedPasswordSkipsBcryptAndTheGate`
#[tokio::test]
async fn verified_password_skips_bcrypt_and_the_gate() {
    let (_dir, path) = write_file(hash_of("hunter2").as_bytes());
    let compares = Arc::new(AtomicUsize::new(0));
    let gate = Arc::new(FakeGate::default());
    let check = gated(&gate, &path, counting_bcrypt(&compares));
    assert_eq!(serve(&check, "hunter2").await, Ok(admin()));
    gate.refuse.store(true, Ordering::SeqCst);
    assert!(matches!(
        serve(&check, "guess").await,
        Err(Denial::Refused(_))
    ));
    for _ in 0..5 {
        assert_eq!(
            serve(&check, "hunter2").await,
            Ok(admin()),
            "while throttled"
        );
    }
    assert_eq!(compares.load(Ordering::SeqCst), 1);
    assert_eq!(gate.seen(|seen| seen.admits), 2);
}

/// Go: `TestMiddleware_VerifiedPasswordAnswersOnlyTheClientThatProvedIt`
#[tokio::test]
async fn verified_password_answers_only_the_client_that_proved_it() {
    let (_dir, path) = write_file(hash_of("hunter2").as_bytes());
    let gate = Arc::new(FakeGate::default());
    let check = LocalAdmin::new(&path, Arc::clone(&gate) as Arc<dyn Gate>);
    assert_eq!(
        serve_from(&check, "192.0.2.1:1234", "hunter2").await,
        Ok(admin())
    );
    gate.refuse.store(true, Ordering::SeqCst);
    assert!(
        matches!(
            serve_from(&check, "198.51.100.9:4000", "hunter2").await,
            Err(Denial::Refused(_))
        ),
        "a throttled client sending the verified password"
    );
    assert_eq!(
        serve_from(&check, "192.0.2.1:1234", "hunter2").await,
        Ok(admin()),
        "the operator's own client, from the cache"
    );
}

/// Go: `TestMiddleware_ConcurrentFirstRequestsShareOneComparison`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn concurrent_first_requests_share_one_comparison() {
    const CALLERS: usize = 20;
    let (_dir, path) = write_file(hash_of("hunter2").as_bytes());
    let compares = Arc::new(AtomicUsize::new(0));
    let gate = Arc::new(FakeGate::default());
    let counted = Arc::clone(&compares);
    let check = gated(
        &gate,
        &path,
        Arc::new(move |hash: &[u8], password: &[u8]| {
            counted.fetch_add(1, Ordering::SeqCst);
            // A real elapsed window, bcrypt's cost, so the others arrive mid-comparison.
            std::thread::sleep(Duration::from_millis(20));
            bcrypt_hash::matches(hash, password)
        }),
    );
    let start = Arc::new(tokio::sync::Barrier::new(CALLERS));
    let mut callers = tokio::task::JoinSet::new();
    for _ in 0..CALLERS {
        let (check, start) = (check.clone(), Arc::clone(&start));
        callers.spawn(async move {
            start.wait().await;
            serve(&check, "hunter2").await
        });
    }
    while let Some(answer) = callers.join_next().await {
        assert_eq!(answer.expect("a caller"), Ok(admin()));
    }
    assert_eq!(compares.load(Ordering::SeqCst), 1);
    assert_eq!(gate.seen(|seen| seen.admits), 1);
}

/// Go: `TestMiddleware_NoGateComparesNothing`. A Rust check always has a gate; the closed one
/// stands for Go's nil.
#[tokio::test]
async fn closed_gate_compares_nothing() {
    let (_dir, path) = write_file(hash_of("hunter2").as_bytes());
    let compares = Arc::new(AtomicUsize::new(0));
    let counted = Arc::clone(&compares);
    let check = LocalAdmin::with_compare(
        &path,
        Arc::new(crate::auth::admission::ClosedGate),
        Arc::new(move |_: &[u8], _: &[u8]| {
            counted.fetch_add(1, Ordering::SeqCst);
            true
        }),
    );
    assert!(matches!(
        serve(&check, "hunter2").await,
        Err(Denial::Refused(_))
    ));
    assert_eq!(compares.load(Ordering::SeqCst), 0);
}

/// A request dropped mid-comparison neither stops the comparison nor leaves its attempt open:
/// the gate hears the outcome, and the password is remembered.
#[tokio::test]
async fn a_dropped_request_still_finishes_its_comparison() {
    let (_dir, path) = write_file(hash_of("hunter2").as_bytes());
    let gate = Arc::new(FakeGate::default());
    let (entered, entered_rx) = std::sync::mpsc::channel();
    let (release, release_rx) = std::sync::mpsc::channel::<()>();
    let release_rx = Arc::new(Mutex::new(release_rx));
    let check = gated(
        &gate,
        &path,
        Arc::new(move |hash: &[u8], password: &[u8]| {
            let _ = entered.send(());
            let _ = release_rx.lock().expect("lock").recv();
            bcrypt_hash::matches(hash, password)
        }),
    );
    let request = TestRequest::from("192.0.2.1:1234").basic("admin", "hunter2");
    let view = request.view();
    let mut pending = Box::pin(check.authenticate(&view));
    tokio::select! {
        biased;
        _ = &mut pending => panic!("answered before the comparison ran"),
        () = tokio::task::yield_now() => {}
    }
    tokio::task::spawn_blocking(move || entered_rx.recv().expect("the comparison started"))
        .await
        .expect("waited");
    drop(pending);
    release.send(()).expect("released");
    for _ in 0..200 {
        if gate.seen(|seen| seen.successes) == 1 {
            break;
        }
        tokio::time::sleep(Duration::from_millis(5)).await;
    }
    assert_eq!(gate.seen(|seen| seen.successes), 1);
    assert_eq!(serve(&check, "hunter2").await, Ok(admin()));
    assert_eq!(gate.seen(|seen| seen.admits), 1, "served from the cache");
}

/// Go's `bcrypt.Cost` and `CompareHashAndPassword` decide which hashes load and which
/// passwords match, including the forms the `bcrypt` crate's own parser refuses. The table is a
/// Go run's (golang.org/x/crypto v0.58.0), with the same forms built from a Go hash.
#[test]
fn hashes_read_as_go_reads_them() {
    let hash = hash_of("hunter2");
    let rest = &hash[7..];
    for (name, stored, loads, matches_hunter2) in [
        ("2a", hash.clone(), true, true),
        ("2b", format!("$2b$04${rest}"), true, true),
        ("2y", format!("$2y$04${rest}"), true, true),
        ("no_minor", format!("$2$04${rest}"), true, true),
        ("major_1", format!("$1$04${rest}"), true, true),
        ("signed_cost", format!("$2a$+4${rest}"), true, true),
        ("major_3", format!("$3a$04${rest}"), false, false),
        ("cost_3", format!("$2a$03${rest}"), false, false),
        ("cost_32", format!("$2a$32${rest}"), false, false),
        ("trailing_byte", format!("{hash}x"), true, true),
        ("short_hash", hash[..59].to_owned(), true, false),
        ("no_dollar", format!("x{}", &hash[1..]), false, false),
    ] {
        assert_eq!(
            bcrypt_hash::Parsed::parse(stored.as_bytes()).is_some(),
            loads,
            "{name}"
        );
        assert_eq!(
            bcrypt_hash::matches(stored.as_bytes(), b"hunter2"),
            matches_hunter2,
            "{name}"
        );
        assert!(
            !bcrypt_hash::matches(stored.as_bytes(), b"hunter3"),
            "{name}"
        );
    }
}

/// Go's `Request.BasicAuth`: the scheme in any ASCII case, padded standard base64 with line
/// breaks skipped, and the text after the first colon.
#[test]
fn basic_password_reads_as_go() {
    for (header, want) in [
        ("Basic YWRtaW46aHVudGVyMg==", Some("hunter2")),
        ("basic YWRtaW46aHVudGVyMg==", Some("hunter2")),
        ("BASIC YWRtaW46aHVudGVyMg==", Some("hunter2")),
        ("Basic YWRtaW46aHVu\r\ndGVyMg==", Some("hunter2")),
        ("Basic YWRtaW46OmE6", Some(":a:")),
        ("Basic Og==", Some("")),
        ("Basic YWRtaW46aHVudGVyMg", None),
        ("Basic YWRtaW4=", None),
        ("Basic  YWRtaW46aHVudGVyMg==", None),
        ("Basic", None),
        ("Bearer YWRtaW46aHVudGVyMg==", None),
    ] {
        assert_eq!(
            basic_password(header.as_bytes()).as_deref(),
            want.map(str::as_bytes),
            "{header:?}"
        );
    }
}

/// A comparison task that ends without an outcome (here, its runtime shut down mid-comparison)
/// forgets its flight, so a later request does not wait on one nobody will finish.
#[test]
fn an_unfinished_flight_is_forgotten() {
    let (_dir, path) = write_file(hash_of("hunter2").as_bytes());
    let gate = Arc::new(FakeGate::default());
    let (entered, entered_rx) = std::sync::mpsc::channel();
    let (release, release_rx) = std::sync::mpsc::channel::<()>();
    let release_rx = Arc::new(Mutex::new(release_rx));
    let check = gated(
        &gate,
        &path,
        Arc::new(move |hash: &[u8], password: &[u8]| {
            let _ = entered.send(());
            let _ = release_rx.lock().expect("lock").recv();
            bcrypt_hash::matches(hash, password)
        }),
    );
    let runtime = tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()
        .expect("a runtime");
    let started = check.clone();
    runtime.spawn(async move {
        let _ = serve(&started, "hunter2").await;
    });
    runtime.block_on(async {
        tokio::task::spawn_blocking(move || entered_rx.recv().expect("the comparison started"))
            .await
            .expect("waited");
    });
    assert_eq!(lock(&check.inner.flights).len(), 1, "the flight is open");
    runtime.shutdown_background();
    assert!(
        lock(&check.inner.flights).is_empty(),
        "the flight outlived its task"
    );
    release.send(()).expect("released");
}
