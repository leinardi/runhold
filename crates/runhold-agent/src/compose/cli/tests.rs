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

//! The ported Go tests of `internal/composecli`, one per Go test (`/// Go: ...`), by Go test file,
//! and the values a Go run printed (`.arl/portgen-phase6/composecli/`), in `go_values`.

mod exec;
mod go_values;
mod outcome;
mod preflight;
mod refresh;

use std::collections::BTreeMap;
use std::os::unix::fs::PermissionsExt as _;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use runhold_docker::{CallContext, ContainerInfo, NetworkInfo};
use runhold_protocol::labels::compose;

use super::{Binding, Facts, Options, Target};
use crate::compose::auth;
use crate::compose::probe::{Environment, ProbeError};
use crate::compose::scan::Limits;
use crate::config::ComposeProject;

pub(super) use crate::test_support::spawning;

/// What the CLI reports and what the containers carry: a bare sha256 in hex (`theHash`).
pub(super) const THE_HASH: &str =
    "bc2a642545e35d2067017bb7cfa5bab943c06eea98c44be0ff7e73f4357537b2";
/// A different declaration, for the drift case (`otherHash`).
pub(super) const OTHER_HASH: &str =
    "0000000000000000000000000000000000000000000000000000000000000000";
/// The minimal project (`composeFile`).
pub(super) const COMPOSE_FILE: &str = "services:\n  web:\n    image: nginx:1\n";

/// Stands in for whatever a failed invocation returns (`errCLIFailed`).
pub(super) fn cli_failed() -> ProbeError {
    ProbeError::Failed("compose invocation failed".to_owned())
}

#[expect(
    clippy::disallowed_methods,
    reason = "the tests write the project files and plugin scripts the code under test reads"
)]
pub(super) fn write(path: &Path, body: &str, mode: u32) {
    std::fs::write(path, body).expect("write a fixture");
    std::fs::set_permissions(path, std::fs::Permissions::from_mode(mode)).expect("chmod");
}

/// A temporary directory's path as text, as Go's tests hold paths.
pub(super) fn text(path: &Path) -> String {
    path.to_str().expect("a UTF-8 path").to_owned()
}

/// The canned Compose CLI (`world.run`): keyed on the subcommand and its arguments, so a case says
/// what Compose answered without restating the project identity every invocation carries.
#[derive(Clone, Default)]
pub(super) struct Canned {
    pub(super) runs: BTreeMap<String, String>,
    pub(super) errors: BTreeMap<String, ProbeError>,
    /// The invocation during which the caller's context ends: the runner then fails as the real
    /// one does when its child is killed for the context.
    pub(super) cancel_on: Option<String>,
}

impl Canned {
    fn answer(&self, cx: &CallContext, args: &[&str]) -> Result<Vec<u8>, ProbeError> {
        let key = invocation_key(args);
        if self.cancel_on.as_ref() == Some(&key) {
            cx.cancel();
            return Err(ProbeError::Failed("context canceled".to_owned()));
        }
        if let Some(error) = self.errors.get(&key) {
            return Err(error.clone());
        }
        let Some(out) = self.runs.get(&key) else {
            panic!("unstubbed Compose invocation {key:?}");
        };
        Ok(out.clone().into_bytes())
    }
}

/// An argv reduced to everything from the subcommand on (`invocationKey`).
fn invocation_key(args: &[&str]) -> String {
    let from = args
        .iter()
        .position(|arg| *arg == "config" || *arg == "version")
        .unwrap_or(0);
    args.get(from..).unwrap_or_default().join(" ")
}

/// The passing world every refusal case is a single mutation away from (`world`, `newWorld`).
pub(super) struct World {
    pub(super) dir: tempfile::TempDir,
    pub(super) canned: Canned,
    pub(super) project: ComposeProject,
    pub(super) plugin_path: String,
    pub(super) environment: Environment,
    pub(super) docker_config: Option<auth::Config>,
    pub(super) facts: Facts,
    pub(super) target: Target,
    pub(super) binding: Binding,
}

impl World {
    pub(super) fn new() -> Self {
        let dir = tempfile::tempdir().expect("a temporary directory");
        let canned = Canned {
            runs: [
                ("version --short", "v2.40.0"),
                ("config --services", "web\n"),
                ("config --hash web", &format!("web {THE_HASH}")),
                ("config --networks", "default\n"),
                ("config --volumes", ""),
            ]
            .into_iter()
            .map(|(key, out)| (key.to_owned(), out.to_owned()))
            .collect(),
            errors: BTreeMap::new(),
            cancel_on: None,
        };
        let mut world = Self {
            project: ComposeProject {
                project_name: "media".to_owned(),
                working_dir: dir.path().to_path_buf(),
                config_files: vec!["compose.yaml".to_owned()],
                ..ComposeProject::default()
            },
            plugin_path: String::new(),
            dir,
            canned,
            environment: Environment::default(),
            docker_config: None,
            facts: Facts {
                networks: vec![NetworkInfo {
                    network_id: "net-1".to_owned(),
                    name: "media_default".to_owned(),
                    labels: Some(labels(&[
                        (compose::PROJECT, "media"),
                        (compose::NETWORK, "default"),
                    ])),
                    ..NetworkInfo::default()
                }],
                ..Facts::default()
            },
            target: Target {
                project: "media".to_owned(),
                service: "web".to_owned(),
            },
            // No Docker config is mounted, so the passing world is one the controller resolved
            // anonymously; the credential path has its own case.
            binding: Binding {
                image_ref: "nginx:1".to_owned(),
                platform_os: "linux".to_owned(),
                platform_arch: "amd64".to_owned(),
                registry_host: "docker.io".to_owned(),
                anonymously_resolved: true,
            },
        };
        world.write_compose(COMPOSE_FILE);
        // An executable where the pinned plugin would be; the preflight never runs it.
        world.plugin_path = world.write_file("docker-compose", "#!/bin/false\n", 0o700);
        world.add_instance("container-1", "nginx:1", THE_HASH, "1");
        world
    }

    pub(super) fn path(&self, name: &str) -> PathBuf {
        self.dir.path().join(name)
    }

    pub(super) fn write_compose(&self, body: &str) {
        self.write_file("compose.yaml", body, 0o600);
    }

    pub(super) fn write_file(&self, name: &str, body: &str, mode: u32) -> String {
        let path = self.path(name);
        write(&path, body, mode);
        text(&path)
    }

    pub(super) fn add_instance(&mut self, id: &str, image_ref: &str, hash: &str, number: &str) {
        self.facts
            .containers
            .push(instance(id, image_ref, hash, number));
    }

    pub(super) fn options(&self) -> Options {
        let canned = self.canned.clone();
        Options {
            project: self.project.clone(),
            runner: Arc::new(move |cx: &CallContext, _: &str, args: &[&str]| {
                canned.answer(cx, args)
            }),
            plugin_path: self.plugin_path.clone(),
            environment: self.environment.clone(),
            docker_config: self.docker_config.clone(),
            limits: Limits::DEFAULT,
        }
    }

    pub(super) async fn preflight(&self) -> Result<super::Admission, super::Error> {
        super::preflight(
            &CallContext::new(),
            &self.options(),
            &self.target,
            &self.binding,
            &self.facts,
        )
        .await
    }

    pub(super) fn label_mut(&mut self, container: usize, key: &str) -> &mut String {
        self.facts
            .containers
            .get_mut(container)
            .expect("the container")
            .labels
            .get_or_insert_default()
            .entry(key.to_owned())
            .or_default()
    }

    pub(super) fn remove_label(&mut self, container: usize, key: &str) {
        if let Some(labels) = &mut self.container_mut(container).labels {
            labels.remove(key);
        }
    }

    pub(super) fn container_mut(&mut self, container: usize) -> &mut ContainerInfo {
        self.facts
            .containers
            .get_mut(container)
            .expect("the container")
    }
}

/// A running service instance with its Compose labels.
pub(super) fn instance(id: &str, image_ref: &str, hash: &str, number: &str) -> ContainerInfo {
    ContainerInfo {
        container_id: id.to_owned(),
        name: format!("media-web-{number}"),
        image_ref: image_ref.to_owned(),
        status: "running".to_owned(),
        platform_os: "linux".to_owned(),
        platform_arch: "amd64".to_owned(),
        labels: Some(labels(&[
            (compose::PROJECT, "media"),
            (compose::SERVICE, "web"),
            (compose::CONTAINER_NUMBER, number),
            (compose::CONFIG_HASH, hash),
        ])),
        ..ContainerInfo::default()
    }
}

pub(super) fn labels(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs
        .iter()
        .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
        .collect()
}

/// A minimal, allowlist-clean Docker config holding one inline credential (`loadDockerConfig`).
pub(super) fn load_docker_config(host: &str) -> (tempfile::TempDir, auth::Config) {
    let dir = tempfile::tempdir().expect("a temporary directory");
    // Not a real credential: base64 of "user:pass", which is what an inline auth entry carries.
    let body = format!(r#"{{"auths":{{"{host}":{{"auth":"dXNlcjpwYXNz"}}}}}}"#);
    write(&dir.path().join("config.json"), &body, 0o600);
    let config = auth::Config::load(&text(dir.path())).expect("the docker config loads");
    (dir, config)
}
