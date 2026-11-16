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

//! The reports compared byte for byte with what Go's builder answered for the same inputs, from a
//! portgen run (`.arl/portgen-phase6/composereport/`, copied to `testdata/go_values.tsv`). Paths
//! are masked as the Go run masked them: `<project>`, `<plugindir>`, `<dockercfg>`, and `<root>`
//! for the fake root (the Go run named it by its temporary directory's base).

use std::collections::{BTreeMap, HashMap};
use std::fmt::Write as _;
use std::io;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};

use clock::FakeClock;
use jiff::Timestamp;
use runhold_docker::CallContext;
use runhold_protocol::go_json;
use runhold_protocol::go_text::quote;

use super::{
    COMPOSE_FILE, Change, SOCKET_DENIED, Scratch, TEST_DOCKER_HOST, canceled, change,
    interrupted_cli, missing_cli, runner, working_cli, write,
};
use crate::compose::decl::{MAX_NAME_BYTES, MAX_PROJECTS, MAX_VOLUME_KEYS};
use crate::compose::probe::{LookupFailure, Mount, MountLookup, ProbeError};
use crate::compose::report::{Builder, Options};
use crate::compose::scan::Limits;
use crate::config::{ComposeProject, Log, LogFormat, LogLevel};
use crate::logger::{Output, build as build_logger};

/// The Go run's values by label.
fn golden() -> HashMap<&'static str, &'static str> {
    include_str!("testdata/go_values.tsv")
        .lines()
        .filter_map(|line| line.split_once('\t'))
        .collect()
}

/// Directories named as the Go run named them, and the masks that turn them back into labels.
#[derive(Default)]
struct Fixtures {
    scratch: Scratch,
    masks: Vec<(String, String)>,
}

impl Fixtures {
    /// A directory whose path reads as `<base>` once masked.
    fn named(&mut self, base: &str) -> PathBuf {
        let dir = self.scratch.dir().join(base);
        change(&dir, &Change::Mkdir);
        let label = format!("<{base}>");
        let resolved = super::text(&std::fs::canonicalize(&dir).expect("resolve"));
        self.masks.push((resolved, label.clone()));
        self.masks.push((super::text(&dir), label));
        dir
    }

    fn mask(&self, text: &str) -> String {
        self.masks
            .iter()
            .fold(text.to_owned(), |text, (path, label)| {
                text.replace(path, label)
            })
    }

    fn project_dir(&mut self) -> PathBuf {
        let dir = self.named("project");
        write(&dir.join("compose.yaml"), COMPOSE_FILE);
        write(&dir.join("web.env"), "TZ=UTC\n");
        dir
    }

    fn plugin(&mut self) -> String {
        let path = self.named("plugindir").join("docker-compose");
        super::executable(&path, "#!/bin/sh\n");
        super::text(&path)
    }

    fn docker_config(&mut self, body: &str) -> String {
        let dir = self.named("dockercfg");
        write(&dir.join("config.json"), body);
        super::text(&dir)
    }

    /// Options as the Go run built them, before each scenario's own changes.
    fn options(&mut self, projects: BTreeMap<String, ComposeProject>) -> Options {
        Options {
            projects,
            runner: runner(working_cli),
            plugin_path: self.plugin(),
            root: self.scratch.native_root(),
            mounts: None,
            docker_config_dir: String::new(),
            docker_host: TEST_DOCKER_HOST.to_owned(),
            limits: Limits::DEFAULT,
            clock: Arc::new(self.scratch.clock()),
        }
    }
}

/// One project named `name` over `dir`, keyed by its name.
fn one(name: &str, dir: &Path) -> BTreeMap<String, ComposeProject> {
    BTreeMap::from([(name.to_owned(), super::project(name, dir))])
}

#[track_caller]
fn assert_json<T: serde::Serialize>(fixtures: &Fixtures, label: &str, value: &T) {
    let encoded = go_json::to_string(value).expect("encode");
    assert_eq!(fixtures.mask(&encoded), golden()[label], "{label}");
}

#[track_caller]
fn assert_text(fixtures: &Fixtures, label: &str, value: &str) {
    assert_eq!(quote(&fixtures.mask(value)), golden()[label], "{label}");
}

struct Mounts(Result<Vec<Mount>, &'static str>);

impl MountLookup for Mounts {
    fn mounts<'call>(
        &'call self,
        _cx: &'call CallContext,
        _container_id: &'call str,
    ) -> futures_util::future::BoxFuture<'call, Result<Vec<Mount>, LookupFailure>> {
        let answer = self.0.clone().map_err(LookupFailure::from);
        Box::pin(async move { answer })
    }
}

/// The capability reports of the portgen run, `S1` to `S12`.
#[tokio::test]
async fn capability_matches_go() {
    // S1: an eligible project with every invocation field, and credentials.
    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    let config = fixtures.docker_config(concat!(
        r#"{"auths": {"ghcr.io": {"auth": "dGVzdDp0ZXN0"}, "docker.io": {"auth": "x"}, "#,
        r#""helper.example": {}}}"#,
    ));
    let mut projects = one("media", &dir);
    let media = projects.get_mut("media").expect("media");
    media.env_files = vec!["web.env".to_owned()];
    media.profiles = vec!["heavy".to_owned(), "gpu".to_owned()];
    let mut options = fixtures.options(projects);
    options.docker_config_dir = config;
    let report = Builder::new(options).build(&CallContext::new()).await;
    assert_json(&fixtures, "S1", &report);

    // S2: two agent refusals at once.
    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    let config = fixtures.docker_config(r#"{"auths": {}, "credsStore": "desktop"}"#);
    let mut options = fixtures.options(one("media", &dir));
    options.runner = runner(missing_cli);
    options.docker_config_dir = config;
    let report = Builder::new(options).build(&CallContext::new()).await;
    assert_json(&fixtures, "S2", &report);

    // S3: interrupted, no projects.
    let mut fixtures = Fixtures::default();
    let mut options = fixtures.options(BTreeMap::new());
    options.runner = runner(interrupted_cli);
    let report = Builder::new(options).build(&canceled()).await;
    assert_json(&fixtures, "S3", &report);

    // S4: interrupted, with an unpinnable endpoint and a refused config.
    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    let config = fixtures.docker_config(r#"{"auths": {"ghcr.io": {"auth": "c3VwZXItc2VjcmV0"}"#);
    let mut options = fixtures.options(one("media", &dir));
    options.runner = runner(interrupted_cli);
    options.docker_host = "tcp://10.0.0.1:2376".to_owned();
    options.docker_config_dir = config;
    let report = Builder::new(options).build(&canceled()).await;
    assert_json(&fixtures, "S4", &report);

    // S5: ten projects that could not be evaluated.
    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    let projects = (0..10)
        .map(|index| {
            let key = format!("p{index}");
            (key.clone(), super::project(&format!("name-{key}"), &dir))
        })
        .collect();
    let mut options = fixtures.options(projects);
    options.runner = runner(|cx: &CallContext, _: &str, _: &[&str]| {
        cx.cancel();
        Ok(b"v2.40.0-desktop.1 \n".to_vec())
    });
    let report = Builder::new(options).build(&CallContext::new()).await;
    assert_json(&fixtures, "S5", &report);

    // S6: 200 projects, truncated; S6b: the same 200, none evaluated.
    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    let projects: BTreeMap<_, _> = (0..200)
        .map(|index| {
            let key = format!("project-{index}");
            (key.clone(), super::project(&key, &dir))
        })
        .collect();
    let report = Builder::new(fixtures.options(projects.clone()))
        .build(&CallContext::new())
        .await;
    assert_text(&fixtures, "S6.reason", &report.capability_incomplete_reason);
    assert_eq!(
        format!(
            "{}\t{}\t{}",
            report.projects.len(),
            report.projects[0].project_name,
            report.projects[63].project_name
        ),
        golden()["S6.count"]
    );
    let mut options = fixtures.options(projects);
    options.runner = runner(|cx: &CallContext, _: &str, _: &[&str]| {
        cx.cancel();
        Ok(b"2.40.0\n".to_vec())
    });
    let report = Builder::new(options).build(&CallContext::new()).await;
    assert_text(
        &fixtures,
        "S6b.reason",
        &report.capability_incomplete_reason,
    );
}

/// The per-project reasons of the portgen run, `S7` to `S11`.
#[tokio::test]
async fn project_reasons_match_go() {
    async fn reason(fixtures: &Fixtures, label: &str, options: Options) {
        let report = Builder::new(options).build(&CallContext::new()).await;
        assert_text(fixtures, label, &report.projects[0].reason);
    }

    for host in ["", "tcp://10.0.0.1:2376", "unix:///run/docker.sock"] {
        let mut fixtures = Fixtures::default();
        let dir = fixtures.project_dir();
        let mut options = fixtures.options(one("media", &dir));
        host.clone_into(&mut options.docker_host);
        reason(&fixtures, &format!("S7 {host}"), options).await;
    }

    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    write(
        &dir.join("compose.yaml"),
        &format!("include:\n  - other.yaml\n{COMPOSE_FILE}"),
    );
    let options = fixtures.options(one("media", &dir));
    reason(&fixtures, "S8", options).await;

    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    change(&dir.join("web.env"), &Change::Remove);
    let options = fixtures.options(one("media", &dir));
    reason(&fixtures, "S9", options).await;

    for (label, mounts) in [
        ("S10a", Some(Ok(Vec::new()))),
        ("S10b", Some(Err(SOCKET_DENIED))),
        ("S10c", None),
    ] {
        let mut fixtures = Fixtures::default();
        let dir = fixtures.project_dir();
        let mut options = fixtures.options(one("media", &dir));
        options.root = fixtures.scratch.container_root();
        options.mounts = mounts.map(|answer| Arc::new(Mounts(answer)) as Arc<dyn MountLookup>);
        reason(&fixtures, label, options).await;
    }

    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    let options = fixtures.options(one("media", &dir));
    let mountinfo = options.root.join("proc/self/mountinfo");
    change(&mountinfo, &Change::Remove);
    change(&mountinfo, &Change::Mkdir);
    fixtures
        .masks
        .push((super::text(&options.root), "<root>".to_owned()));
    reason(&fixtures, "S11", options).await;

    // S12: a CLI that answers no version, a refused config and no endpoint, on one line.
    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    let config = fixtures.docker_config(r#"{"auths": {}, "proxies": {}}"#);
    let mut options = fixtures.options(one("media", &dir));
    options.runner =
        runner(|_: &CallContext, _: &str, _: &[&str]| Ok(b"usage:\nline two\n".to_vec()));
    options.docker_host = String::new();
    options.docker_config_dir = config;
    let report = Builder::new(options).build(&CallContext::new()).await;
    assert_json(&fixtures, "S12", &report);
}

/// The Go run's fixed clock: 2026-03-04 05:06:07.1234567 at +01:00.
fn fixed_clock() -> Arc<FakeClock> {
    Arc::new(FakeClock::new(
        "2026-03-04T04:06:07.1234567Z"
            .parse::<Timestamp>()
            .expect("a timestamp"),
    ))
}

/// The declared sets of the portgen run, `D1` to `D4`.
#[tokio::test]
async fn declarations_match_go() {
    // D1: trimming, repeats, blank lines and bytes that are not UTF-8; the argv.
    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    let mut projects = one("media", &dir);
    let media = projects.get_mut("media").expect("media");
    media.config_files = vec![
        "compose.yaml".to_owned(),
        "./sub/../compose.yaml".to_owned(),
    ];
    media.env_files = vec!["web.env".to_owned()];
    media.profiles = vec!["heavy".to_owned()];
    let recorded: Arc<Mutex<Vec<Vec<String>>>> = Arc::default();
    let mut options = fixtures.options(projects);
    options.clock = fixed_clock();
    options.runner = {
        let recorded = Arc::clone(&recorded);
        runner(
            move |_: &CallContext, _: &str, args: &[&str]| -> Result<Vec<u8>, ProbeError> {
                recorded
                    .lock()
                    .expect("lock")
                    .push(args.iter().map(ToString::to_string).collect());
                Ok(match args.last().copied() {
                    Some("--services") => b"web\r\n  api \nweb\n\xff\xfe\n\n db \n".to_vec(),
                    Some("--networks") => b"default\nbackend".to_vec(),
                    _ => Vec::new(),
                })
            },
        )
    };
    let snapshot = Builder::new(options).declared(&CallContext::new(), 7).await;
    // Go writes each byte that is not UTF-8 as the escape `\ufffd`; the name here is text, which
    // holds U+FFFD itself, and the encoder writes that character raw. The JSON means the same.
    let encoded = fixtures.mask(&go_json::to_string(&snapshot).expect("encode"));
    let go = golden()["D1"];
    assert!(go.contains(r#""\ufffd\ufffd""#));
    assert_eq!(encoded, go.replace(r"\ufffd", "\u{fffd}"), "D1");
    let argv = recorded.lock().expect("lock").clone();
    assert_json(&fixtures, "D1.argv", &argv);

    // D2: no projects, whatever the CLI would say.
    let mut fixtures = Fixtures::default();
    let mut options = fixtures.options(BTreeMap::new());
    options.clock = fixed_clock();
    options.runner = runner(missing_cli);
    let snapshot = Builder::new(options).declared(&CallContext::new(), 1).await;
    assert_json(&fixtures, "D2", &snapshot);

    // D3: more projects than one snapshot holds, two of them failing.
    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    let projects = (0..70)
        .map(|index| {
            let key = format!("project-{index:02}");
            (key.clone(), super::project(&key, &dir))
        })
        .collect();
    let mut options = fixtures.options(projects);
    options.clock = fixed_clock();
    options.runner = runner(|_: &CallContext, _: &str, args: &[&str]| {
        if args.windows(2).any(|pair| {
            pair[0] == "--project-name" && ["project-03", "project-07"].contains(&pair[1])
        }) {
            return Err(super::no_plugin());
        }
        Ok(b"x\n".to_vec())
    });
    let snapshot = Builder::new(options).declared(&CallContext::new(), 2).await;
    assert_text(&fixtures, "D3.reason", &snapshot.incomplete_reason);
    assert_eq!(snapshot.projects.len().to_string(), golden()["D3.count"]);

    // D4: a set over the wire budget, emptied and its size named.
    let mut fixtures = Fixtures::default();
    let dir = fixtures.project_dir();
    let projects = (0..MAX_PROJECTS)
        .map(|index| {
            let key = format!("project-{index}");
            (key.clone(), super::project(&key, &dir))
        })
        .collect();
    let long = "v".repeat(MAX_NAME_BYTES - 4);
    let mut options = fixtures.options(projects);
    options.clock = fixed_clock();
    options.runner = runner(move |_: &CallContext, _: &str, args: &[&str]| {
        if args.last() == Some(&"--services") {
            return Ok(b"web\n".to_vec());
        }
        let mut listed = String::new();
        for index in 0..MAX_VOLUME_KEYS {
            writeln!(listed, "{long}{index}").expect("write to a String");
        }
        Ok(listed.into_bytes())
    });
    let snapshot = Builder::new(options).declared(&CallContext::new(), 3).await;
    assert_json(&fixtures, "D4", &snapshot);
}

/// A sink a test reads back.
#[derive(Clone, Default)]
struct Buffer(Arc<Mutex<Vec<u8>>>);

impl io::Write for Buffer {
    fn write(&mut self, payload: &[u8]) -> io::Result<usize> {
        self.0.lock().expect("lock").extend_from_slice(payload);
        Ok(payload.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

/// An environment that could not be established is logged at debug, with Go's message and its
/// `err` field, and retried.
#[test]
fn an_unestablished_environment_is_logged() {
    let buffer = Buffer::default();
    let log = Log {
        format: LogFormat::Json,
        level: LogLevel::Debug,
        include_time: false,
    };
    let dispatch = build_logger(log, Output::new(buffer.clone(), None));
    let _guard = tracing_setup::testing::set_default(&dispatch);
    let runtime = tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()
        .expect("a runtime");
    runtime.block_on(async {
        let mut scratch = Scratch::default();
        let (_, projects) = scratch.working_project();
        let mut options = scratch.options(projects);
        // Containerized and identified, with no way to inspect itself.
        options.root = scratch.container_root();
        Builder::new(options).build(&CallContext::new()).await;
    });
    let logged = String::from_utf8(buffer.0.lock().expect("lock").clone()).expect("UTF-8");
    assert!(
        logged.contains(concat!(
            r#""message":"compose capability: agent environment not established; "#,
            r#"retrying next report","err":"the agent runs in a container but cannot "#,
            r#"inspect it""#,
        )),
        "{logged}"
    );
}
