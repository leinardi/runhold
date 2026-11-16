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

//! Go: `internal/agent/composerefresh/composerefresh_test.go`.

use std::collections::BTreeMap;
use std::os::unix::fs::PermissionsExt as _;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use runhold_docker::{CallContext, ContainerHealth, ContainerInfo};
use runhold_protocol::labels::compose as labels;
use runhold_protocol::wire::{
    COMPOSE_REFRESH_REQUEST_VERSION, ComposeRefreshBinding, ComposeRefreshRequest,
    ComposeRefreshResult,
};

use super::{Options, Refresher};
use crate::compose::cli::{self, Answer, Facts, Node};
use crate::compose::probe::{ExecRunner, ProbeError};
use crate::compose::scan::Limits;
use crate::config::ComposeProject;
use crate::engine::Failure;

/// An engine that shows the same containers every time and has no healthcheck to read.
struct FixedNode(Facts);

impl Node for FixedNode {
    fn observe<'call>(&'call self, _: &'call CallContext) -> Answer<'call, Facts> {
        let facts = self.0.clone();
        Box::pin(async move { Ok(facts) })
    }

    fn health<'call>(
        &'call self,
        _: &'call CallContext,
        _: &'call str,
    ) -> Answer<'call, ContainerHealth> {
        Box::pin(async { Err(Failure::other("no healthcheck in this test")) })
    }
}

/// Go's zero `Options`, with nothing configured and an engine that shows nothing.
fn options() -> Options {
    Options {
        projects: BTreeMap::new(),
        runner: Arc::new(ExecRunner::new()),
        plugin_path: String::new(),
        root: PathBuf::new(),
        mounts: None,
        docker_config_dir: String::new(),
        docker_host: String::new(),
        limits: Limits::DEFAULT,
        node: Arc::new(FixedNode(Facts::default())),
    }
}

fn project(name: &str, dir: &Path, config_files: &[&str]) -> ComposeProject {
    ComposeProject {
        project_name: name.to_owned(),
        working_dir: dir.to_path_buf(),
        config_files: config_files.iter().map(|&file| file.to_owned()).collect(),
        ..ComposeProject::default()
    }
}

fn request(version: i64, project: &str, binding: ComposeRefreshBinding) -> ComposeRefreshRequest {
    ComposeRefreshRequest {
        version,
        project: project.to_owned(),
        service: "web".to_owned(),
        binding,
    }
}

fn binding(anonymously_resolved: bool) -> ComposeRefreshBinding {
    ComposeRefreshBinding {
        image_ref: "nginx:1".to_owned(),
        platform_os: "linux".to_owned(),
        platform_arch: "amd64".to_owned(),
        registry_host: "docker.io".to_owned(),
        anonymously_resolved,
    }
}

async fn handle(refresher: &Refresher, request: &ComposeRefreshRequest) -> ComposeRefreshResult {
    refresher
        .handle(&CallContext::new(), Some(request))
        .await
        .expect("an answer, not an error")
}

#[expect(
    clippy::disallowed_methods,
    reason = "the test writes the project, plugin and procfs fixtures the refresher reads"
)]
fn write(path: &Path, body: &str, mode: u32) {
    if let Some(parent) = path.parent() {
        std::fs::create_dir_all(parent).expect("mkdir");
    }
    std::fs::write(path, body).expect("write a fixture");
    std::fs::set_permissions(path, std::fs::Permissions::from_mode(mode)).expect("chmod");
}

/// Go: `TestHandleRefusesWhatItWasNotConfiguredFor`
#[tokio::test]
async fn handle_refuses_what_it_was_not_configured_for() {
    let dir = tempfile::tempdir().expect("a directory");
    let mut options = options();
    options
        .projects
        .insert("media".to_owned(), project("media", dir.path(), &[]));
    let refresher = Refresher::new(options);
    let result = handle(
        &refresher,
        &request(COMPOSE_REFRESH_REQUEST_VERSION, "shop", binding(false)),
    )
    .await;
    assert_eq!(
        result.determination,
        cli::Determination::Refused.as_str(),
        "a refusal"
    );
    assert_eq!(result.refusal, cli::Reason::ProjectNotConfigured.as_str());
    // Nothing ran, so nothing is uncertain: a refusal must not leave the target blocked behind an
    // acknowledgement nobody owes.
    assert!(!result.quarantine, "a refusal asked for a quarantine");
}

/// Go: `TestHandleRefusesABindingItCannotUnderstand`
#[tokio::test]
async fn handle_refuses_a_binding_it_cannot_understand() {
    let refresher = Refresher::new(options());
    let result = handle(
        &refresher,
        &request(
            COMPOSE_REFRESH_REQUEST_VERSION + 1,
            "media",
            ComposeRefreshBinding::default(),
        ),
    )
    .await;
    assert_eq!(result.refusal, cli::Reason::BindingMismatch.as_str());
}

/// Go: `TestHandleRefusesAnUndeterminedEnvironment`
#[tokio::test]
async fn handle_refuses_an_undetermined_environment() {
    let dir = tempfile::tempdir().expect("a directory");
    write(
        &dir.path().join("compose.yaml"),
        "services:\n  web:\n    image: nginx:1\n",
        0o600,
    );
    let plugin = dir.path().join("docker-compose");
    write(&plugin, "#!/bin/false\n", 0o700);
    // A directory where /proc/self/mountinfo should be: it exists and cannot be read.
    let root = tempfile::tempdir().expect("a root");
    let mountinfo = root.path().join("proc/self/mountinfo");
    write(&mountinfo.join("placeholder"), "", 0o600);
    write(
        &root.path().join("proc/self/cgroup"),
        "0::/user.slice/user-1000.slice\n",
        0o600,
    );
    let instance = ContainerInfo {
        container_id: "container-1".to_owned(),
        name: "media-web-1".to_owned(),
        image_ref: "nginx:1".to_owned(),
        status: "running".to_owned(),
        platform_os: "linux".to_owned(),
        platform_arch: "amd64".to_owned(),
        labels: Some(BTreeMap::from([
            (labels::PROJECT.to_owned(), "media".to_owned()),
            (labels::SERVICE.to_owned(), "web".to_owned()),
            (labels::CONTAINER_NUMBER.to_owned(), "1".to_owned()),
            (labels::CONFIG_HASH.to_owned(), "hash".to_owned()),
        ])),
        ..ContainerInfo::default()
    };
    let mut options = options();
    options.projects.insert(
        "media".to_owned(),
        project("media", dir.path(), &["compose.yaml"]),
    );
    options.runner = Arc::new(
        |_: &CallContext, _: &str, _: &[&str]| -> Result<Vec<u8>, ProbeError> {
            Ok(b"v2.40.0".to_vec())
        },
    );
    options.plugin_path = plugin.to_str().expect("a UTF-8 path").to_owned();
    options.root = root.path().to_path_buf();
    options.node = Arc::new(FixedNode(Facts {
        containers: vec![instance],
        ..Facts::default()
    }));
    let refresher = Refresher::new(options);
    let result = handle(
        &refresher,
        &request(COMPOSE_REFRESH_REQUEST_VERSION, "media", binding(true)),
    )
    .await;
    assert_eq!(
        result.refusal,
        cli::Reason::PathIdentityUnproven.as_str(),
        "{}",
        result.detail
    );
}
