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

//! Every text the probe gives, against what Go gave for the same input: the `GO` table below is
//! the output of a portgen run of `internal/composeprobe` (go1.26.11), labels and values as
//! printed, the temporary root written `<tmp>` and a detection root `<root>`.

use std::time::Duration;

use futures_util::future::BoxFuture;
use runhold_docker::{CallContext, ContextError};
use runhold_protocol::go_text::quote;

use super::{CONTAINER_ID, Fixture, masked, spawning};
use crate::compose::probe::environment::{ProcEvidence, detect_environment_with};
use crate::compose::probe::go_bytes::quote_bytes;
use crate::compose::probe::go_os::errno_text;
use crate::compose::probe::plugin::{PLUGIN_DIRS, require_plugin_in};
use crate::compose::probe::{
    Environment, ExecRunner, LookupFailure, MAX_OUTPUT_BYTES, Mount, MountLookup, ProbeError,
    Runner as _, probe_cli_at, probe_daemon_endpoint, probe_readable, prove_path_identity,
};

/// The value Go printed for `label`.
fn go(label: &str) -> &'static str {
    GO.iter()
        .find(|(printed, _)| *printed == label)
        .map_or_else(|| panic!("no Go value for {label:?}"), |(_, value)| *value)
}

/// Go's `errText`: the error's text, `<nil>` for none.
fn shown<T>(answer: &Result<T, ProbeError>) -> String {
    answer
        .as_ref()
        .err()
        .map_or_else(|| "<nil>".to_owned(), ToString::to_string)
}

#[test]
fn errno_texts_are_gos() {
    assert_eq!(errno_text(2), "no such file or directory");
    assert_eq!(errno_text(40), "too many levels of symbolic links");
    assert_eq!(errno_text(41), "errno 41");
    assert_eq!(errno_text(132), "operation not possible due to RF-kill");
    assert_eq!(errno_text(133), "errno 133");
    assert_eq!(errno_text(4095), "errno 4095");
}

#[test]
fn require_plugin_texts_are_gos() {
    let fixture = Fixture::new();
    let empty = fixture.dir("empty");
    let check = |label: &str, got: &Result<String, ProbeError>| {
        let text = match got {
            Ok(found) => format!("{found} | <nil>"),
            Err(error) => format!(" | {error}"),
        };
        assert_eq!(masked(&fixture, &text), go(label), "{label}");
    };
    let refusal = |label: &str, got: &Result<String, ProbeError>| {
        assert_eq!(masked(&fixture, &shown(got)), go(label), "{label}");
    };

    refusal(
        "requirePlugin none",
        &require_plugin_in(&fixture.text("none/docker-compose"), &["/a", "/b"], b""),
    );
    refusal("requirePlugin no dirs", &require_plugin_in("/x", &[], b""));
    // Go changes into the fixture so the bare name resolves; the climb reaches the same file from
    // the test's own working directory.
    let relative_plugin = fixture.script("rel/docker-compose", "#!/bin/sh\n");
    let cwd = std::env::current_dir().expect("a working directory");
    let climb = "../".repeat(cwd.components().count().saturating_sub(1));
    let relative = format!("{climb}{}", relative_plugin.trim_start_matches('/'));
    assert_eq!(
        shown(&require_plugin_in(&relative, &[], b"")),
        go("requirePlugin relative").replacen("docker-compose", &relative, 1)
    );
    let relative_dir = format!("{climb}{}", fixture.text("rel").trim_start_matches('/'));
    check(
        "requirePlugin relative PATH",
        &require_plugin_in("/nope", &[], relative_dir.as_bytes()),
    );
    let unclean = format!("{}//rel/:{}", fixture.text(""), fixture.text(""));
    check(
        "requirePlugin unclean PATH",
        &require_plugin_in("/nope", &[], unclean.as_bytes()),
    );
    // Go reads ":" from inside the plugin's directory; an empty element is "." either way, and a
    // match there is relative, so refused.
    check(
        "requirePlugin empty PATH element",
        &require_plugin_in("/nope", &[], b":"),
    );
    let target = fixture.script("real/docker-compose", "#!/bin/sh\n");
    fixture.symlink("link-compose", target.as_ref());
    fixture.symlink("dangling-compose", &fixture.path("missing"));
    check(
        "requirePlugin symlink",
        &require_plugin_in(&fixture.text("link-compose"), &[], b""),
    );
    check(
        "requirePlugin dangling",
        &require_plugin_in(&fixture.text("dangling-compose"), &[], empty.as_bytes()),
    );
    fixture.dir("d1/docker-compose");
    fixture.script("d2/docker-compose", "#!/bin/sh\n");
    let unclean_dir = format!("{}/", fixture.text("d2"));
    check(
        "requirePlugin dir then file, unclean dir",
        &require_plugin_in("/nope", &[&fixture.text("d1"), &unclean_dir], b""),
    );
    let other = fixture.file("other/docker-compose", b"#!/bin/sh\n", 0o601);
    check(
        "requirePlugin other-x",
        &require_plugin_in(&other, &[], b""),
    );
    // The stand-in reporter's text (`link/compose.rs`) is this refusal with the image's defaults.
    let defaults = require_plugin_in("/x", &PLUGIN_DIRS, b"");
    if let Err(error) = defaults {
        assert!(
            error.to_string().contains(
                "in /usr/local/lib/docker/cli-plugins, /usr/local/libexec/docker/cli-plugins, \
                 /usr/lib/docker/cli-plugins, /usr/libexec/docker/cli-plugins, or as"
            ),
            "{error}"
        );
    }
}

#[tokio::test]
async fn exec_runner_texts_are_gos() {
    let _spawning = spawning().await;
    let fixture = Fixture::new();
    let runner = ExecRunner::with_inherited_path(fixture.dir("empty"));
    let failing = fixture.script(
        "bin/failing",
        "#!/bin/sh\necho out\necho 'some error' >&2\nexit 3\n",
    );
    let long_err = fixture.script(
        "bin/longerr",
        "#!/bin/sh\nprintf 'é%.0s' $(seq 1 40) >&2\nexit 1\n",
    );
    let signaled = fixture.script("bin/signaled", "#!/bin/sh\nkill -TERM $$\n");
    let not_exec = fixture.file("bin/notexec", b"#!/bin/sh\n", 0o644);
    let garbage = fixture.file("bin/garbage", b"\x00\x01\x02garbage", 0o755);
    let exact = fixture.script(
        "bin/exact",
        &format!("#!/bin/sh\nhead -c {MAX_OUTPUT_BYTES} /dev/zero\n"),
    );
    let over = fixture.script(
        "bin/over",
        &format!("#!/bin/sh\nhead -c {} /dev/zero\n", MAX_OUTPUT_BYTES + 1),
    );
    let over_failed = fixture.script(
        "bin/over2",
        &format!(
            "#!/bin/sh\nhead -c {} /dev/zero\nexit 4\n",
            MAX_OUTPUT_BYTES + 1
        ),
    );
    let sleeper = fixture.script("bin/sleeper", "#!/bin/sh\nexec sleep 5\n");
    let stdin = fixture.script("bin/stdin", "#!/bin/sh\ncat\nprintf done\n");
    let env = fixture.script("bin/env", "#!/bin/sh\nenv | sort\n");
    let cx = CallContext::new();
    let canceled = CallContext::new();
    canceled.cancel();
    let cases = [
        (
            "ExecRunner unresolvable",
            "runhold-no-such-command".to_owned(),
            vec!["a"],
            &cx,
        ),
        ("ExecRunner exit 3", failing.clone(), vec!["a"], &cx),
        ("ExecRunner long stderr", long_err, vec![], &cx),
        ("ExecRunner SIGTERM", signaled, vec![], &cx),
        ("ExecRunner not executable", not_exec, vec![], &cx),
        ("ExecRunner exec format", garbage, vec![], &cx),
        (
            "ExecRunner absent path",
            fixture.text("bin/absent"),
            vec![],
            &cx,
        ),
        ("ExecRunner directory", fixture.text("bin"), vec![], &cx),
        ("ExecRunner over budget", over, vec![], &cx),
        (
            "ExecRunner over budget and failed",
            over_failed,
            vec![],
            &cx,
        ),
        (
            "ExecRunner canceled before start",
            failing,
            vec![],
            &canceled,
        ),
    ];
    for (label, name, args, cx) in cases {
        let answer = runner.run(cx, &name, &args).await;
        assert_eq!(masked(&fixture, &shown(&answer)), go(label), "{label}");
    }

    let out = runner.run(&cx, &exact, &[]).await;
    assert_eq!(
        format!("{} | {}", out.as_ref().map_or(0, Vec::len), shown(&out)),
        go("ExecRunner exact budget")
    );
    let short = cx.with_timeout(Duration::from_millis(200));
    let answer = runner.run(&short, &sleeper, &[]).await;
    assert_eq!(masked(&fixture, &shown(&answer)), go("ExecRunner deadline"));
    // stdin is /dev/null, so `cat` ends at once.
    let answer = runner.run(&cx, &stdin, &[]).await;
    let out = String::from_utf8(answer.clone().unwrap_or_default()).expect("text");
    assert_eq!(
        format!("{out} | {}", shown(&answer)),
        go("ExecRunner stdin")
    );
    // The shell sets PWD from the working directory, which Go's test had changed.
    let answer = runner.run(&cx, &env, &[]).await;
    let out = String::from_utf8(answer.clone().unwrap_or_default()).expect("text");
    let kept: String = out
        .lines()
        .filter(|line| !line.starts_with("PWD="))
        .fold(String::new(), |kept, line| kept + line + "\n");
    let want: String = go("ExecRunner env")
        .lines()
        .filter(|line| !line.starts_with("PWD="))
        .fold(String::new(), |kept, line| kept + line + "\n");
    assert_eq!(kept, want.replace(" | <nil>\n", ""));
    assert!(answer.is_ok(), "{answer:?}");
}

#[tokio::test]
async fn probe_cli_at_texts_are_gos() {
    let cx = CallContext::new();
    let failing = |_: &CallContext, _: &str, _: &[&str]| {
        Err(ProbeError::Failed(
            r#""compose" is not a docker command"#.to_owned(),
        ))
    };
    assert_eq!(
        shown(&probe_cli_at(&cx, &failing, "/p/docker-compose").await),
        go("ProbeCLIAt failed")
    );
    let outputs: [&[u8]; 10] = [
        b"",
        b"v2",
        b"Usage:  docker compose [OPTIONS]",
        "\u{a0} 2.40.0 \u{85}\n".as_bytes(),
        b"x\xffy\"\\\n\t",
        "é".repeat(40).leak().as_bytes(),
        format!("{}é", "a".repeat(63)).leak().as_bytes(),
        "\u{2028}v2".as_bytes(),
        b"2.40.0\xff",
        "v٢.1".as_bytes(),
    ];
    for output in outputs {
        let label = format!("ProbeCLIAt {}", quote_bytes(output));
        let runner = |_: &CallContext, _: &str, _: &[&str]| Ok(output.to_vec());
        let answer = probe_cli_at(&cx, &runner, "/p/docker-compose").await;
        let version = answer.clone().unwrap_or_default();
        let printed = format!("{} | {}", quote(&version), shown(&answer));
        if output == b"2.40.0\xff" {
            // Go answers the invalid byte itself; the port refuses a version that is not UTF-8
            // (finding 79).
            assert_eq!(
                printed,
                "\"\" | compose probe refused: `/p/docker-compose version --short` answered \
                 \"2.40.0\\xff\", which is not UTF-8",
                "{label}"
            );
            assert_eq!(go(&label), "\"2.40.0\\xff\" | <nil>");
        } else {
            assert_eq!(printed, go(&label), "{label}");
        }
    }
    let canceled = CallContext::new();
    canceled.cancel();
    let echo = |call: &CallContext, _: &str, _: &[&str]| {
        Err(ProbeError::Failed(
            call.err()
                .map(ContextError::text)
                .unwrap_or_default()
                .to_owned(),
        ))
    };
    assert_eq!(
        shown(&probe_cli_at(&canceled, &echo, "/p/docker-compose").await),
        go("ProbeCLIAt canceled")
    );
    let expired = cx.with_timeout(Duration::from_nanos(1));
    tokio::time::sleep(Duration::from_millis(1)).await;
    let whatever =
        |_: &CallContext, _: &str, _: &[&str]| Err(ProbeError::Failed("whatever".into()));
    assert_eq!(
        shown(&probe_cli_at(&expired, &whatever, "/p/docker-compose").await),
        go("ProbeCLIAt deadline")
    );
    let answered = |_: &CallContext, _: &str, _: &[&str]| Ok(b"2.40.0".to_vec());
    assert_eq!(
        shown(&probe_cli_at(&canceled, &answered, "/p/docker-compose").await),
        go("ProbeCLIAt canceled but answered")
    );
}

#[test]
fn probe_readable_texts_are_gos() {
    let fixture = Fixture::new();
    let failing = fixture.script("bin/failing", "#!/bin/sh\n");
    let unreadable = fixture.file("unreadable", b"", 0o000);
    let cases = [
        ("ProbeReadable absent", fixture.text("absent.env")),
        ("ProbeReadable NUL", "a\u{0}b".to_owned()),
        ("ProbeReadable empty", String::new()),
        ("ProbeReadable notdir", format!("{failing}/x")),
        ("ProbeReadable unreadable", unreadable.clone()),
    ];
    for (label, path) in cases {
        let answer = probe_readable(&[path]);
        if label == "ProbeReadable unreadable" && answer.is_ok() {
            // Root opens a file with no permission bits: Go's value was captured as a user.
            continue;
        }
        let shown = masked(&fixture, &shown(&answer)).replace('\u{0}', "\\x00");
        assert_eq!(shown, go(label).replace('\u{0}', "\\x00"), "{label}");
    }
}

#[test]
fn probe_daemon_endpoint_texts_are_gos() {
    let long_host = format!("tcp://{}", "h".repeat(70));
    let accented = "é".repeat(40);
    let hosts = [
        "",
        "  ",
        "unix://",
        " unix:// ",
        "unix:///var/run/docker.sock",
        "tcp://10.0.0.1:2375",
        "\u{a0}unix:///x\u{85}",
        "unix:/x",
        "UNIX:///x",
        "npipe:////./pipe/docker_engine",
        &accented,
        &long_host,
    ];
    for host in hosts {
        let label = format!("ProbeDaemonEndpoint {}", quote(host));
        assert_eq!(shown(&probe_daemon_endpoint(host)), go(&label), "{label}");
    }
}

#[test]
fn prove_path_identity_texts_are_gos() {
    let bind = super::identity::bind;
    let contained = |mounts: Vec<Mount>| Environment {
        containerized: true,
        container_id: CONTAINER_ID.to_owned(),
        mounts,
        ..Environment::default()
    };
    let undetermined = Environment {
        undetermined: "a; b".to_owned(),
        ..Environment::default()
    };
    let unidentified = Environment {
        containerized: true,
        ..Environment::default()
    };
    assert_eq!(
        shown(&prove_path_identity(&undetermined, &["/x"])),
        go("Prove undetermined")
    );
    assert_eq!(
        shown(&prove_path_identity(&unidentified, &["/x"])),
        go("Prove no ID")
    );
    let identity = contained(vec![bind("/srv/compose", "/srv/compose"), bind("/", "/")]);
    assert_eq!(
        shown(&prove_path_identity(&identity, &["compose.yaml"])),
        go("Prove relative")
    );
    assert_eq!(
        shown(&prove_path_identity(&identity, &["/anything/at/all"])),
        go("Prove root bind")
    );
    let narrow = contained(vec![
        bind("/srv/compose/", "/srv/compose/"),
        bind("/srv/x/.", "/srv/x"),
        bind("/srv/y/./", "/srv/y/./"),
        bind("", ""),
    ]);
    for path in [
        "/srv/compose",
        "/srv/compose/",
        "/srv/compose/a/../b",
        "/srv/compose/../other",
        "/srv/x/a",
        "/srv/y/a",
        "/srv/y",
        "//srv/compose/a",
        "/srv/compose-a",
        ".",
        "/",
    ] {
        let label = format!("Prove narrow {path}");
        assert_eq!(
            shown(&prove_path_identity(&narrow, &[path])),
            go(&label),
            "{label}"
        );
    }
    let empty = contained(vec![bind("", "")]);
    assert_eq!(
        shown(&prove_path_identity(&empty, &["/x"])),
        go("Prove empty bind on /x")
    );
    assert_eq!(
        shown(&prove_path_identity::<&str>(&empty, &[])),
        go("Prove no paths")
    );
}

/// The Go run's lookup: one mount, or a failure for the all-`e` ID.
struct GoLookup;

impl MountLookup for GoLookup {
    fn mounts<'call>(
        &'call self,
        _cx: &'call CallContext,
        container_id: &'call str,
    ) -> BoxFuture<'call, Result<Vec<Mount>, LookupFailure>> {
        let failing = container_id == "e".repeat(64);
        Box::pin(async move {
            if failing {
                return Err("inspect own container: boom".into());
            }
            Ok(vec![super::identity::bind("/srv", "/srv")])
        })
    }
}

/// Go's `detect`: the environment and its problem with a lookup, then the problem without one.
async fn detect(label: &str, files: &[(&str, &str)], proc: ProcEvidence) {
    let fixture = Fixture::new();
    for (name, content) in files {
        match *content {
            "<loop>" => fixture.symlink(name, name.as_ref()),
            "<dir>" => {
                fixture.dir(name);
            }
            _ => {
                fixture.file(name, content.as_bytes(), 0o600);
            }
        }
    }
    let root = fixture.root().to_str().expect("text").to_owned();
    let mask = |text: &str| text.replace(&root, "<root>");
    let cx = CallContext::new();
    let lookups = std::sync::atomic::AtomicUsize::new(0);
    let counting = Counting {
        lookups: &lookups,
        inner: GoLookup,
    };
    let detected = detect_environment_with(&cx, fixture.root(), Some(&counting), proc).await;
    let environment = &detected.environment;
    let problem = detected
        .problem
        .as_ref()
        .map_or_else(|| "<nil>".to_owned(), ToString::to_string);
    let printed = format!(
        "containerized={} id={} undetermined={} mounts={} lookups={} err={}",
        environment.containerized,
        quote(&environment.container_id),
        quote(&mask(&environment.undetermined)),
        environment.mounts.len(),
        lookups.load(std::sync::atomic::Ordering::SeqCst),
        mask(&problem),
    );
    assert_eq!(printed, go(&format!("detect {label}")), "{label}");
    let without = detect_environment_with(&cx, fixture.root(), None, proc).await;
    let problem = without
        .problem
        .as_ref()
        .map_or_else(|| "<nil>".to_owned(), ToString::to_string);
    assert_eq!(
        mask(&problem),
        go(&format!("detect nil lookup {label}")),
        "{label} without a lookup"
    );
}

/// A lookup that counts the calls it passes on.
struct Counting<'count> {
    lookups: &'count std::sync::atomic::AtomicUsize,
    inner: GoLookup,
}

impl MountLookup for Counting<'_> {
    fn mounts<'call>(
        &'call self,
        cx: &'call CallContext,
        container_id: &'call str,
    ) -> BoxFuture<'call, Result<Vec<Mount>, LookupFailure>> {
        self.lookups
            .fetch_add(1, std::sync::atomic::Ordering::SeqCst);
        self.inner.mounts(cx, container_id)
    }
}

#[tokio::test]
async fn detection_texts_are_gos() {
    use ProcEvidence::{Optional, Required};

    let failing_cgroup = format!("0::/docker/{}\n", "e".repeat(64));
    detect("no proc linux", &[], Required).await;
    detect("no proc elsewhere", &[], Optional).await;
    detect(
        "mountinfo dir",
        &[
            ("proc/self/mountinfo", "<dir>"),
            ("proc/self/cgroup", "0::/\n"),
        ],
        Required,
    )
    .await;
    detect(
        "both dirs",
        &[
            ("proc/self/mountinfo", "<dir>"),
            ("proc/self/cgroup", "<dir>"),
        ],
        Required,
    )
    .await;
    let empty_proc = [("proc/self/mountinfo", ""), ("proc/self/cgroup", "")];
    for (label, dockerenv) in [
        ("dockerenv loop", "<loop>"),
        ("dockerenv dir", "<dir>"),
        ("dockerenv no id", ""),
    ] {
        let mut files = vec![(".dockerenv", dockerenv)];
        files.extend(empty_proc);
        detect(label, &files, Required).await;
    }
    detect("dockerenv only", &[(".dockerenv", "")], Required).await;
    detect(
        "lookup fails",
        &[
            ("proc/self/cgroup", &failing_cgroup),
            ("proc/self/mountinfo", ""),
        ],
        Required,
    )
    .await;
    detect("proc self is a file", &[("proc/self", "x")], Required).await;
}

#[tokio::test]
async fn cgroup_detection_texts_are_gos() {
    use ProcEvidence::Required;

    let hex = CONTAINER_ID;
    let upper = hex.to_uppercase();
    let ones = "1".repeat(64);
    let cgroups = [
        ("v2 scope", format!("0::/system.slice/docker-{hex}.scope\n")),
        ("v1 end", format!("1:name=systemd:/docker/{hex}")),
        ("start of text", format!("{hex}\n")),
        ("65 hex", format!("0::/docker/{hex}a\n")),
        ("vertical tab", format!("0::/docker/{hex}\u{b}")),
        ("form feed", format!("0::/docker/{hex}\u{c}")),
        ("colon before", format!("0::{hex}\n")),
        ("uppercase", format!("0::/docker/{upper}\n")),
        ("second line", format!("1:cpu:/\n0::/docker/{hex}\n")),
        ("dash terminator", format!("0::/x-{hex}-y\n")),
        ("kubepods slice", "0::/kubepods.slice/x\n".to_owned()),
        (
            "libpod no id",
            "0::/machine.slice/libpod-conmon\n".to_owned(),
        ),
        ("lxc", "0::/lxc/x\n".to_owned()),
        ("kubepods no slash", "0::kubepods\n".to_owned()),
        ("nel", format!("0::/docker/{hex}\u{85}")),
        ("two ids", format!("0::/a/{ones}/{hex}\n")),
        ("overlap", format!("0::/{}b/{hex}\n", "a".repeat(64))),
    ];
    for (label, cgroup) in &cgroups {
        detect(
            &format!("cgroup {label}"),
            &[("proc/self/mountinfo", ""), ("proc/self/cgroup", cgroup)],
            Required,
        )
        .await;
    }
    // Go's "invalid utf8" row: bytes no Rust string literal holds, written as a file directly.
    let fixture = Fixture::new();
    fixture.file("proc/self/mountinfo", b"", 0o600);
    fixture.file(
        "proc/self/cgroup",
        &[b"0::/\xff/", hex.as_bytes(), b"\xff"].concat(),
        0o600,
    );
    let detected = detect_environment_with(
        &CallContext::new(),
        fixture.root(),
        Some(&GoLookup),
        Required,
    )
    .await;
    assert_eq!(
        detected.environment,
        Environment::default(),
        "cgroup invalid utf8"
    );
    assert!(detected.problem.is_none(), "{:?}", detected.problem);
    assert_eq!(
        go("detect cgroup invalid utf8"),
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>"
    );
}

#[tokio::test]
async fn mountinfo_detection_texts_are_gos() {
    let hex = CONTAINER_ID;
    let ones = "1".repeat(64);
    let mountinfos = [
        (
            "docker resolv",
            format!(
                "665 657 254:1 /var/lib/docker/containers/{hex}/resolv.conf /etc/resolv.conf rw - ext4 /dev/sda1 rw\n"
            ),
        ),
        (
            "podman",
            format!(
                "690 689 0:44 /var/lib/containers/storage/overlay-containers/{hex}/userdata/hosts /etc/hosts rw - tmpfs "
            ),
        ),
        (
            "hostname",
            format!("1 2 3:4 /containers/{hex}/hostname /etc/hostname rw"),
        ),
        ("four fields", format!("1 2 3:4 /containers/{hex}/hostname")),
        (
            "tabs",
            format!("1\t2\t3:4\t/containers/{hex}/x\t/etc/hosts\trw"),
        ),
        (
            "nel separators",
            format!("1\u{85}2\u{85}3:4\u{85}/containers/{hex}/x\u{85}/etc/hosts\u{85}rw"),
        ),
        (
            "nbsp separators",
            format!("1\u{a0}2\u{a0}3:4\u{a0}/containers/{hex}/x\u{a0}/etc/hosts\u{a0}rw"),
        ),
        (
            "crlf",
            format!("1 2 3:4 /containers/{hex}/x /etc/hosts\r\n"),
        ),
        (
            "no trailing slash",
            format!("1 2 3:4 /containers/{hex} /etc/hosts rw"),
        ),
        (
            "other dest",
            format!("1 2 3:4 /containers/{hex}/x /etc/hostsx rw"),
        ),
        (
            "host shm",
            format!(
                "812 24 0:70 / /var/lib/docker/containers/{hex}/mounts/shm rw - tmpfs shm rw\n"
            ),
        ),
        (
            "leftmost",
            format!("1 2 3:4 /containers/{ones}x/containers/{hex}/x /etc/hosts rw"),
        ),
        (
            "first line wins",
            format!(
                "1 2 3:4 /containers/{ones}/x /etc/hosts rw\n1 2 3:4 /containers/{hex}/x /etc/hosts rw"
            ),
        ),
        (
            "leading space",
            format!(" 1 2 3:4 /containers/{hex}/x /etc/hosts rw"),
        ),
    ];
    for (label, mountinfo) in &mountinfos {
        detect(
            &format!("mountinfo {label}"),
            &[
                ("proc/self/mountinfo", mountinfo),
                ("proc/self/cgroup", "0::/\n"),
            ],
            ProcEvidence::Required,
        )
        .await;
    }
}

/// The portgen run's output, label and value, errno and signal rows left out.
const GO: &[(&str, &str)] = &[
    ("requirePlugin default", "<nil>"),
    (
        "requirePlugin none",
        "compose probe refused: no Compose binary was found at <tmp>/none/docker-compose, in /a, /b, or as an absolute path on the agent's own PATH",
    ),
    (
        "requirePlugin no dirs",
        "compose probe refused: no Compose binary was found at /x, in , or as an absolute path on the agent's own PATH",
    ),
    (
        "requirePlugin relative",
        "compose probe refused: docker-compose is not an absolute path, so which binary it names depends on the working directory",
    ),
    (
        "requirePlugin dot relative",
        "compose probe refused: ./docker-compose is not an absolute path, so which binary it names depends on the working directory",
    ),
    (
        "requirePlugin relative PATH",
        " | compose probe refused: no Compose binary was found at /nope, in , or as an absolute path on the agent's own PATH",
    ),
    (
        "requirePlugin unclean PATH",
        "<tmp>/rel/docker-compose | <nil>",
    ),
    (
        "requirePlugin empty PATH element",
        " | compose probe refused: no Compose binary was found at /nope, in , or as an absolute path on the agent's own PATH",
    ),
    ("requirePlugin symlink", "<tmp>/link-compose | <nil>"),
    (
        "requirePlugin dangling",
        " | compose probe refused: no Compose binary was found at <tmp>/dangling-compose, in , or as an absolute path on the agent's own PATH",
    ),
    (
        "requirePlugin dir then file, unclean dir",
        "<tmp>/d2/docker-compose | <nil>",
    ),
    (
        "requirePlugin other-x",
        "<tmp>/other/docker-compose | <nil>",
    ),
    (
        "ExecRunner unresolvable",
        "compose probe refused: runhold-no-such-command was not found in /usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin, nor on the agent's own PATH",
    ),
    (
        "ExecRunner exit 3",
        "run <tmp>/bin/failing: exit status 3: some error\n",
    ),
    (
        "ExecRunner long stderr",
        "run <tmp>/bin/longerr: exit status 1: éééééééééééééééééééééééééééééééé…",
    ),
    (
        "ExecRunner SIGTERM",
        "run <tmp>/bin/signaled: signal: terminated: ",
    ),
    (
        "ExecRunner not executable",
        "run <tmp>/bin/notexec: fork/exec <tmp>/bin/notexec: permission denied: ",
    ),
    (
        "ExecRunner exec format",
        "run <tmp>/bin/garbage: fork/exec <tmp>/bin/garbage: exec format error: ",
    ),
    (
        "ExecRunner absent path",
        "run <tmp>/bin/absent: fork/exec <tmp>/bin/absent: no such file or directory: ",
    ),
    (
        "ExecRunner directory",
        "run <tmp>/bin: fork/exec <tmp>/bin: permission denied: ",
    ),
    ("ExecRunner exact budget", "262144 | <nil>"),
    (
        "ExecRunner over budget",
        "compose probe refused: <tmp>/bin/over produced more than 262144 bytes of output",
    ),
    (
        "ExecRunner over budget and failed",
        "run <tmp>/bin/over2: exit status 4: ",
    ),
    (
        "ExecRunner canceled before start",
        "run <tmp>/bin/failing: context canceled: ",
    ),
    (
        "ExecRunner deadline",
        "run <tmp>/bin/sleeper: signal: killed: ",
    ),
    ("ExecRunner stdin", "done | <nil>"),
    (
        "ExecRunner env",
        "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\nPWD=<tmp>\n | <nil>",
    ),
    (
        "ProbeCLIAt failed",
        "compose probe refused: `/p/docker-compose version --short` failed: \"compose\" is not a docker command",
    ),
    (
        "ProbeCLIAt \"\"",
        "\"\" | compose probe refused: `/p/docker-compose version --short` answered \"\", which is not a version",
    ),
    (
        "ProbeCLIAt \"v2\"",
        "\"\" | compose probe refused: `/p/docker-compose version --short` answered \"v2\", which is not a version",
    ),
    (
        "ProbeCLIAt \"Usage:  docker compose [OPTIONS]\"",
        "\"\" | compose probe refused: `/p/docker-compose version --short` answered \"Usage:  docker compose [OPTIONS]\", which is not a version",
    ),
    (
        "ProbeCLIAt \"\\u00a0 2.40.0 \\u0085\\n\"",
        "\"2.40.0\" | <nil>",
    ),
    (
        "ProbeCLIAt \"x\\xffy\\\"\\\\\\n\\t\"",
        "\"\" | compose probe refused: `/p/docker-compose version --short` answered \"x\\xffy\\\"\\\\\", which is not a version",
    ),
    (
        "ProbeCLIAt \"éééééééééééééééééééééééééééééééééééééééé\"",
        "\"\" | compose probe refused: `/p/docker-compose version --short` answered \"éééééééééééééééééééééééééééééééé…\", which is not a version",
    ),
    (
        "ProbeCLIAt \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaé\"",
        "\"\" | compose probe refused: `/p/docker-compose version --short` answered \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\\xc3…\", which is not a version",
    ),
    (
        "ProbeCLIAt \"\\u2028v2\"",
        "\"\" | compose probe refused: `/p/docker-compose version --short` answered \"v2\", which is not a version",
    ),
    ("ProbeCLIAt \"2.40.0\\xff\"", "\"2.40.0\\xff\" | <nil>"),
    (
        "ProbeCLIAt \"v٢.1\"",
        "\"\" | compose probe refused: `/p/docker-compose version --short` answered \"v٢.1\", which is not a version",
    ),
    (
        "ProbeCLIAt canceled",
        "compose CLI probe interrupted: context canceled",
    ),
    (
        "ProbeCLIAt deadline",
        "compose CLI probe interrupted: context deadline exceeded",
    ),
    ("ProbeCLIAt canceled but answered", "<nil>"),
    (
        "ProbeReadable absent",
        "compose probe refused: <tmp>/absent.env cannot be read: open <tmp>/absent.env: no such file or directory",
    ),
    (
        "ProbeReadable NUL",
        "compose probe refused: a\u{0}b cannot be read: open a\u{0}b: invalid argument",
    ),
    (
        "ProbeReadable empty",
        "compose probe refused:  cannot be read: open : no such file or directory",
    ),
    (
        "ProbeReadable notdir",
        "compose probe refused: <tmp>/bin/failing/x cannot be read: open <tmp>/bin/failing/x: not a directory",
    ),
    (
        "ProbeReadable unreadable",
        "compose probe refused: <tmp>/unreadable cannot be read: open <tmp>/unreadable: permission denied",
    ),
    (
        "ProbeDaemonEndpoint \"\"",
        "compose probe refused: the agent's Docker endpoint is not known, so a child cannot be pinned to it",
    ),
    (
        "ProbeDaemonEndpoint \"  \"",
        "compose probe refused: the agent's Docker endpoint is not known, so a child cannot be pinned to it",
    ),
    (
        "ProbeDaemonEndpoint \"unix://\"",
        "compose probe refused: Compose refresh supports a unix:// Docker endpoint only, not unix://",
    ),
    (
        "ProbeDaemonEndpoint \" unix:// \"",
        "compose probe refused: Compose refresh supports a unix:// Docker endpoint only, not unix://",
    ),
    (
        "ProbeDaemonEndpoint \"unix:///var/run/docker.sock\"",
        "<nil>",
    ),
    (
        "ProbeDaemonEndpoint \"tcp://10.0.0.1:2375\"",
        "compose probe refused: Compose refresh supports a unix:// Docker endpoint only, not tcp://10.0.0.1:2375",
    ),
    ("ProbeDaemonEndpoint \"\\u00a0unix:///x\\u0085\"", "<nil>"),
    (
        "ProbeDaemonEndpoint \"unix:/x\"",
        "compose probe refused: Compose refresh supports a unix:// Docker endpoint only, not unix:/x",
    ),
    (
        "ProbeDaemonEndpoint \"UNIX:///x\"",
        "compose probe refused: Compose refresh supports a unix:// Docker endpoint only, not UNIX:///x",
    ),
    (
        "ProbeDaemonEndpoint \"npipe:////./pipe/docker_engine\"",
        "compose probe refused: Compose refresh supports a unix:// Docker endpoint only, not npipe:////./pipe/docker_engine",
    ),
    (
        "ProbeDaemonEndpoint \"éééééééééééééééééééééééééééééééééééééééé\"",
        "compose probe refused: Compose refresh supports a unix:// Docker endpoint only, not éééééééééééééééééééééééééééééééé…",
    ),
    (
        "ProbeDaemonEndpoint \"tcp://hhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhh\"",
        "compose probe refused: Compose refresh supports a unix:// Docker endpoint only, not tcp://hhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhh…",
    ),
    (
        "Prove undetermined",
        "compose probe refused: the agent could not establish whether it runs in a container: a; b",
    ),
    (
        "Prove no ID",
        "compose probe refused: the agent runs in a container but cannot identify its own container, so it cannot prove the files it reads are the files the daemon reads",
    ),
    (
        "Prove relative",
        "compose probe refused: compose.yaml is not absolute, so no mount can be shown to cover it",
    ),
    ("Prove root bind", "<nil>"),
    ("Prove narrow /srv/compose", "<nil>"),
    ("Prove narrow /srv/compose/", "<nil>"),
    ("Prove narrow /srv/compose/a/../b", "<nil>"),
    (
        "Prove narrow /srv/compose/../other",
        "compose probe refused: /srv/compose/../other is not covered by a bind mounted at its own path in container 3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809; the agent and the daemon would resolve it to different files",
    ),
    (
        "Prove narrow /srv/x/a",
        "compose probe refused: /srv/x/a is not covered by a bind mounted at its own path in container 3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809; the agent and the daemon would resolve it to different files",
    ),
    ("Prove narrow /srv/y/a", "<nil>"),
    ("Prove narrow /srv/y", "<nil>"),
    ("Prove narrow //srv/compose/a", "<nil>"),
    (
        "Prove narrow /srv/compose-a",
        "compose probe refused: /srv/compose-a is not covered by a bind mounted at its own path in container 3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809; the agent and the daemon would resolve it to different files",
    ),
    (
        "Prove narrow .",
        "compose probe refused: . is not absolute, so no mount can be shown to cover it",
    ),
    (
        "Prove narrow /",
        "compose probe refused: / is not covered by a bind mounted at its own path in container 3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809; the agent and the daemon would resolve it to different files",
    ),
    (
        "Prove empty bind on /x",
        "compose probe refused: /x is not covered by a bind mounted at its own path in container 3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809; the agent and the daemon would resolve it to different files",
    ),
    ("Prove no paths", "<nil>"),
    (
        "detect no proc linux",
        "containerized=false id=\"\" undetermined=\"read /proc/self/mountinfo: open <root>/proc/self/mountinfo: no such file or directory; read /proc/self/cgroup: open <root>/proc/self/cgroup: no such file or directory\" mounts=0 lookups=0 err=could not establish whether the agent runs in a container: read /proc/self/mountinfo: open <root>/proc/self/mountinfo: no such file or directory; read /proc/self/cgroup: open <root>/proc/self/cgroup: no such file or directory",
    ),
    (
        "detect nil lookup no proc linux",
        "could not establish whether the agent runs in a container: read /proc/self/mountinfo: open <root>/proc/self/mountinfo: no such file or directory; read /proc/self/cgroup: open <root>/proc/self/cgroup: no such file or directory",
    ),
    (
        "detect no proc elsewhere",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup no proc elsewhere", "<nil>"),
    (
        "detect mountinfo dir",
        "containerized=false id=\"\" undetermined=\"read /proc/self/mountinfo: read <root>/proc/self/mountinfo: is a directory\" mounts=0 lookups=0 err=could not establish whether the agent runs in a container: read /proc/self/mountinfo: read <root>/proc/self/mountinfo: is a directory",
    ),
    (
        "detect nil lookup mountinfo dir",
        "could not establish whether the agent runs in a container: read /proc/self/mountinfo: read <root>/proc/self/mountinfo: is a directory",
    ),
    (
        "detect both dirs",
        "containerized=false id=\"\" undetermined=\"read /proc/self/mountinfo: read <root>/proc/self/mountinfo: is a directory; read /proc/self/cgroup: read <root>/proc/self/cgroup: is a directory\" mounts=0 lookups=0 err=could not establish whether the agent runs in a container: read /proc/self/mountinfo: read <root>/proc/self/mountinfo: is a directory; read /proc/self/cgroup: read <root>/proc/self/cgroup: is a directory",
    ),
    (
        "detect nil lookup both dirs",
        "could not establish whether the agent runs in a container: read /proc/self/mountinfo: read <root>/proc/self/mountinfo: is a directory; read /proc/self/cgroup: read <root>/proc/self/cgroup: is a directory",
    ),
    (
        "detect dockerenv loop",
        "containerized=false id=\"\" undetermined=\"cannot stat /.dockerenv: stat <root>/.dockerenv: too many levels of symbolic links\" mounts=0 lookups=0 err=could not establish whether the agent runs in a container: cannot stat /.dockerenv: stat <root>/.dockerenv: too many levels of symbolic links",
    ),
    (
        "detect nil lookup dockerenv loop",
        "could not establish whether the agent runs in a container: cannot stat /.dockerenv: stat <root>/.dockerenv: too many levels of symbolic links",
    ),
    (
        "detect dockerenv dir",
        "containerized=true id=\"\" undetermined=\"\" mounts=0 lookups=0 err=the agent runs in a container but cannot identify it",
    ),
    (
        "detect nil lookup dockerenv dir",
        "the agent runs in a container but cannot identify it",
    ),
    (
        "detect dockerenv only",
        "containerized=true id=\"\" undetermined=\"\" mounts=0 lookups=0 err=the agent runs in a container but cannot identify it",
    ),
    (
        "detect nil lookup dockerenv only",
        "the agent runs in a container but cannot identify it",
    ),
    (
        "detect dockerenv no id",
        "containerized=true id=\"\" undetermined=\"\" mounts=0 lookups=0 err=the agent runs in a container but cannot identify it",
    ),
    (
        "detect nil lookup dockerenv no id",
        "the agent runs in a container but cannot identify it",
    ),
    (
        "detect lookup fails",
        "containerized=true id=\"\" undetermined=\"\" mounts=0 lookups=1 err=the agent's own container mounts could not be read: inspect own container: boom",
    ),
    (
        "detect nil lookup lookup fails",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect proc self is a file",
        "containerized=false id=\"\" undetermined=\"read /proc/self/mountinfo: open <root>/proc/self/mountinfo: not a directory; read /proc/self/cgroup: open <root>/proc/self/cgroup: not a directory\" mounts=0 lookups=0 err=could not establish whether the agent runs in a container: read /proc/self/mountinfo: open <root>/proc/self/mountinfo: not a directory; read /proc/self/cgroup: open <root>/proc/self/cgroup: not a directory",
    ),
    (
        "detect nil lookup proc self is a file",
        "could not establish whether the agent runs in a container: read /proc/self/mountinfo: open <root>/proc/self/mountinfo: not a directory; read /proc/self/cgroup: open <root>/proc/self/cgroup: not a directory",
    ),
    (
        "detect cgroup kubepods no slash",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup cgroup kubepods no slash", "<nil>"),
    (
        "detect cgroup start of text",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup cgroup start of text",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect cgroup colon before",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup cgroup colon before", "<nil>"),
    (
        "detect cgroup uppercase",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup cgroup uppercase", "<nil>"),
    (
        "detect cgroup dash terminator",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup cgroup dash terminator", "<nil>"),
    (
        "detect cgroup v1 end",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup cgroup v1 end",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect cgroup 65 hex",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup cgroup 65 hex", "<nil>"),
    (
        "detect cgroup form feed",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup cgroup form feed",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect cgroup invalid utf8",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup cgroup invalid utf8", "<nil>"),
    (
        "detect cgroup kubepods slice",
        "containerized=true id=\"\" undetermined=\"\" mounts=0 lookups=0 err=the agent runs in a container but cannot identify it",
    ),
    (
        "detect nil lookup cgroup kubepods slice",
        "the agent runs in a container but cannot identify it",
    ),
    (
        "detect cgroup lxc",
        "containerized=true id=\"\" undetermined=\"\" mounts=0 lookups=0 err=the agent runs in a container but cannot identify it",
    ),
    (
        "detect nil lookup cgroup lxc",
        "the agent runs in a container but cannot identify it",
    ),
    (
        "detect cgroup nel",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup cgroup nel", "<nil>"),
    (
        "detect cgroup two ids",
        "containerized=true id=\"1111111111111111111111111111111111111111111111111111111111111111\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup cgroup two ids",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect cgroup overlap",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup cgroup overlap",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect cgroup v2 scope",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup cgroup v2 scope",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect cgroup vertical tab",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup cgroup vertical tab", "<nil>"),
    (
        "detect cgroup second line",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup cgroup second line",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect cgroup libpod no id",
        "containerized=true id=\"\" undetermined=\"\" mounts=0 lookups=0 err=the agent runs in a container but cannot identify it",
    ),
    (
        "detect nil lookup cgroup libpod no id",
        "the agent runs in a container but cannot identify it",
    ),
    (
        "detect mountinfo other dest",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup mountinfo other dest", "<nil>"),
    (
        "detect mountinfo leftmost",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup mountinfo leftmost",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect mountinfo first line wins",
        "containerized=true id=\"1111111111111111111111111111111111111111111111111111111111111111\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup mountinfo first line wins",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect mountinfo docker resolv",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup mountinfo docker resolv",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect mountinfo hostname",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup mountinfo hostname",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect mountinfo four fields",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup mountinfo four fields", "<nil>"),
    (
        "detect mountinfo nel separators",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup mountinfo nel separators",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect mountinfo crlf",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup mountinfo crlf",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect mountinfo host shm",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup mountinfo host shm", "<nil>"),
    (
        "detect mountinfo leading space",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup mountinfo leading space",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect mountinfo podman",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup mountinfo podman",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect mountinfo tabs",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup mountinfo tabs",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect mountinfo nbsp separators",
        "containerized=true id=\"3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809\" undetermined=\"\" mounts=1 lookups=1 err=<nil>",
    ),
    (
        "detect nil lookup mountinfo nbsp separators",
        "the agent runs in a container but cannot inspect it",
    ),
    (
        "detect mountinfo no trailing slash",
        "containerized=false id=\"\" undetermined=\"\" mounts=0 lookups=0 err=<nil>",
    ),
    ("detect nil lookup mountinfo no trailing slash", "<nil>"),
];
