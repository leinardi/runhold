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

//! The Compose suites' fixtures (Go's `helpers_compose_test.go`, the private-registry half of
//! `helpers_registry_test.go`, `runTool` and `copyInto` of `compose_credentials_test.go`, and
//! `unixProxy` of `helpers_agent_test.go`): a Compose project run through the *pinned* plugin as
//! a container on the manager's own daemon, an authenticated `registry:2` on the node's loopback,
//! and a Unix socket in front of the node's TCP daemon endpoint.

use std::cell::RefCell;
use std::collections::{BTreeMap, HashMap};
use std::future::Future;
use std::path::{Path, PathBuf};
use std::rc::Rc;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use bollard::Docker;
use bollard::auth::DockerCredentials;
use bollard::container::LogOutput;
use bollard::errors::Error as DockerError;
use bollard::models::{
    ContainerCreateBody, ContainerSummary, HostConfig, NetworkCreateRequest, PortBinding,
    VolumeCreateRequest,
};
use bollard::query_parameters::{
    CreateContainerOptions, ListContainersOptions, ListNetworksOptions, ListVolumesOptions,
    LogsOptions, PushImageOptions, RemoveContainerOptions, RemoveImageOptions,
    StartContainerOptions, TagImageOptions, UploadToContainerOptions, WaitContainerOptions,
};
use futures_util::StreamExt as _;
use runhold_protocol::labels::compose as compose_labels;
use testenv::config::{ENV_IDS, LABELS};
use testenv::wait::{Attempt, poll_for};
use testenv_core::context::Context;
use tokio::io::copy_bidirectional;
use tokio::net::{TcpStream, UnixListener};
use tokio::task::JoinHandle;

use crate::docker::pull_image;
use crate::testing::{Fatal, OrFatal as _, TestHandle, cluster, swarm};

/// Go's `composeAppImage`: what the fixture projects declare, the smallest image that stays
/// running.
pub const COMPOSE_APP_IMAGE: &str = "alpine:3.21";

/// Go's `composeWait`: bounds one plugin invocation or registry-facing call, an image pull
/// included.
pub const COMPOSE_WAIT: Duration = Duration::from_mins(2);

/// Go's `composeConfigDir`: where a fixture's Docker config lands inside the plugin container.
const COMPOSE_CONFIG_DIR: &str = "/docker-config";

/// Go's `baseProject`: one service that stays running.
pub const BASE_PROJECT: &str = "services:
  web:
    image: alpine:3.21
    command: [\"sleep\", \"600\"]
";

/// Go's `registryImage`.
const REGISTRY_IMAGE: &str = "registry:2";
/// Go's `registryUser`.
const REGISTRY_USER: &str = "runhold";
/// Go's `registryPassword`: the test registry's own throwaway password.
const REGISTRY_PASSWORD: &str = "correct-horse-battery-staple";
/// Go's `registryPort`.
const REGISTRY_PORT: &str = "5000";
/// Go's `registryHost`: the node's loopback, which Docker treats as an insecure registry.
pub const REGISTRY_HOST: &str = "127.0.0.1:5000";
/// Go's `htpasswdLine`, for the account above. Go hashes at run time; registry:2 verifies any
/// bcrypt salt alike, so one hash printed by Go's `bcrypt.GenerateFromPassword` (the portgen run
/// under `.arl/phase7/compose/`) serves every run without a bcrypt dependency.
const HTPASSWD: &str = "runhold:$2a$10$eE.jl6ktzTTohE.0Pqh3AOjI8ibFH.GNNPgJAZMiCU1ad4bPIYl6K\n";
/// base64 of `runhold:correct-horse-battery-staple`, the inline `auth` of Go's
/// `inlineAuthConfig`.
const INLINE_AUTH: &str = "cnVuaG9sZDpjb3JyZWN0LWhvcnNlLWJhdHRlcnktc3RhcGxl";
/// How often a push into a registry that has just started is retried (Go's `require.Eventually`
/// tick).
const PUSH_RETRY: Duration = Duration::from_secs(2);

/// A tar block.
const BLOCK: usize = 512;

/// One Docker call under Go's `opCtx()`: [`COMPOSE_WAIT`] on a background context, so a
/// teardown that runs after the test's context ended still cleans up.
pub async fn compose_op<V>(
    call: impl Future<Output = Result<V, DockerError>>,
) -> Result<V, String> {
    Context::background()
        .with_timeout(COMPOSE_WAIT)
        .run(call)
        .await
        .map_err(|ended| ended.to_string())?
        .map_err(|error| error.to_string())
}

/// Go's `composeBinImage`: the plugin build Runhold pins, read from the classification manifest
/// so a bump moves this harness too.
pub fn compose_bin_image(test: &TestHandle) -> Result<String, Fatal> {
    let manifest = runhold_agent::compose::scan::load_manifest().map_err(|error| {
        test.fatal(format!("load the Compose classification manifest: {error}"))
    })?;
    let plugin = manifest.plugin;
    if plugin.image.is_empty() || plugin.version.is_empty() || plugin.digest.is_empty() {
        return Err(test.fatal(format!(
            "the manifest names no complete plugin build: {plugin:?}"
        )));
    }
    Ok(format!(
        "{}:{}@{}",
        plugin.image, plugin.version, plugin.digest
    ))
}

/// A tar archive of regular files (`name`, `content`), mode 0600, owned by root, as Go's
/// `archive/tar` writes a `Header{Name, Mode, Size}`.
pub fn tar_files(files: &[(String, Vec<u8>)]) -> Vec<u8> {
    let mut archive = Vec::new();
    for (name, content) in files {
        let mut header = [0_u8; BLOCK];
        let mut put = |offset: usize, field: &[u8]| {
            header[offset..offset + field.len()].copy_from_slice(field);
        };
        put(0, name.as_bytes());
        put(100, b"0000600\0");
        put(108, b"0000000\0");
        put(116, b"0000000\0");
        put(124, format!("{:011o}\0", content.len()).as_bytes());
        put(136, b"00000000000\0");
        put(148, b"        ");
        put(156, b"0");
        put(257, b"ustar\0");
        put(263, b"00");
        let checksum: u32 = header.iter().map(|byte| u32::from(*byte)).sum();
        header[148..156].copy_from_slice(format!("{checksum:06o}\0 ").as_bytes());
        archive.extend_from_slice(&header);
        archive.extend_from_slice(content);
        archive.resize(archive.len().div_ceil(BLOCK) * BLOCK, 0);
    }
    archive.resize(archive.len() + 2 * BLOCK, 0);
    archive
}

/// Go's `copyInto`: `files` written into a created container before it starts.
async fn copy_into(
    docker: &Docker,
    container_id: &str,
    files: &[(String, Vec<u8>)],
) -> Result<(), String> {
    compose_op(docker.upload_to_container(
        container_id,
        Some(UploadToContainerOptions {
            path: "/".to_owned(),
            ..UploadToContainerOptions::default()
        }),
        bollard::body_full(tar_files(files).into()),
    ))
    .await
    .map_err(|error| format!("copy files into the container: {error}"))
}

/// What a finished container wrote, demultiplexed (Go's `containerOutput`).
async fn container_output(docker: &Docker, container_id: &str) -> Result<(String, String), String> {
    let read = async {
        let mut logs = docker.logs(
            container_id,
            Some(LogsOptions {
                stdout: true,
                stderr: true,
                ..LogsOptions::default()
            }),
        );
        let (mut stdout, mut stderr) = (String::new(), String::new());
        while let Some(chunk) = logs.next().await {
            match chunk? {
                LogOutput::StdOut { message } => {
                    stdout.push_str(&String::from_utf8_lossy(&message));
                }
                LogOutput::StdErr { message } => {
                    stderr.push_str(&String::from_utf8_lossy(&message));
                }
                LogOutput::StdIn { .. } | LogOutput::Console { .. } => {}
            }
        }
        Ok::<_, DockerError>((stdout, stderr))
    };
    compose_op(read)
        .await
        .map_err(|error| format!("read the container's output: {error}"))
}

/// The exit code of a container that has been started, once it stops. bollard reports a
/// non-zero exit as an error carrying the code.
async fn wait_exit(docker: &Docker, container_id: &str) -> Result<i64, String> {
    let wait = async {
        let mut waited = docker.wait_container(
            container_id,
            Some(WaitContainerOptions {
                condition: "not-running".to_owned(),
            }),
        );
        match waited.next().await {
            Some(Ok(response)) => Ok(response.status_code),
            Some(Err(DockerError::DockerContainerWaitError { code, .. })) => Ok(code),
            Some(Err(error)) => Err(error),
            None => Ok(0),
        }
    };
    compose_op(wait)
        .await
        .map_err(|error| format!("wait for the container: {error}"))
}

/// Force-removes `container_id` when `test` ends, on a context of its own.
fn remove_on_cleanup(test: &TestHandle, docker: &Docker, container_id: &str) {
    let (docker, container_id) = (docker.clone(), container_id.to_owned());
    test.cleanup(move || async move {
        let _ = compose_op(docker.remove_container(
            &container_id,
            Some(RemoveContainerOptions {
                force: true,
                ..RemoveContainerOptions::default()
            }),
        ))
        .await;
    });
}

/// One container run to completion: what it printed and its exit code.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ComposeResult {
    pub stdout: String,
    pub stderr: String,
    pub exit_code: i64,
}

impl ComposeResult {
    /// Both streams, for assertions that do not care which carried the message.
    pub fn combined(&self) -> String {
        format!("{}{}", self.stdout, self.stderr)
    }
}

/// Runs a short-lived container of `image` on the manager's daemon with its socket bound in,
/// `files` copied in before it starts, labelled with the run's envid and removed when `test`
/// ends.
async fn run_container(
    test: &TestHandle,
    image: &str,
    entrypoint: Option<Vec<String>>,
    cmd: Vec<String>,
    env: Vec<String>,
    working_dir: Option<String>,
    files: &[(String, Vec<u8>)],
) -> Result<ComposeResult, String> {
    let docker = swarm();
    let body = ContainerCreateBody {
        image: Some(image.to_owned()),
        entrypoint,
        cmd: Some(cmd),
        working_dir,
        env: Some(env),
        labels: Some(HashMap::from([(
            LABELS.env_id.to_owned(),
            cluster().spec.env_id.clone(),
        )])),
        host_config: Some(HostConfig {
            binds: Some(vec!["/var/run/docker.sock:/var/run/docker.sock".to_owned()]),
            ..HostConfig::default()
        }),
        ..ContainerCreateBody::default()
    };
    // Boxed: bollard's create future trips clippy::large_futures in every caller.
    let created = Box::pin(compose_op(
        docker.create_container(None::<CreateContainerOptions>, body),
    ))
    .await
    .map_err(|error| format!("create the {image} container: {error}"))?;
    remove_on_cleanup(test, docker, &created.id);
    if !files.is_empty() {
        copy_into(docker, &created.id, files).await?;
    }
    compose_op(docker.start_container(&created.id, None::<StartContainerOptions>))
        .await
        .map_err(|error| format!("start the {image} container: {error}"))?;
    let exit_code = wait_exit(docker, &created.id).await?;
    let (stdout, stderr) = container_output(docker, &created.id).await?;
    Ok(ComposeResult {
        stdout,
        stderr,
        exit_code,
    })
}

/// Go's `runTool`: one tool container against the cluster's own daemon.
pub async fn run_tool(
    test: &TestHandle,
    image: &str,
    cmd: &[&str],
) -> Result<ComposeResult, Fatal> {
    run_container(
        test,
        image,
        None,
        cmd.iter().map(|arg| (*arg).to_owned()).collect(),
        vec!["DOCKER_HOST=unix:///var/run/docker.sock".to_owned()],
        None,
        &[],
    )
    .await
    .map_err(|error| test.fatal(error))
}

/// Go's `composeProjectName`: a Compose-legal project name from the test's own name, its last 40
/// characters.
pub fn compose_project_name(test_name: &str) -> String {
    const MAX_NAME: usize = 40;
    let name: String = test_name
        .chars()
        .map(|rune| match rune {
            'a'..='z' | '0'..='9' => rune,
            'A'..='Z' => rune.to_ascii_lowercase(),
            _ => '-',
        })
        .collect();
    let tail = &name[name.len().saturating_sub(MAX_NAME)..];
    tail.trim_matches('-').to_owned()
}

/// The project's state, shared with its teardown so the teardown sees the files as they are
/// when the test ends, as Go's `t.Cleanup` closure does.
#[derive(Debug)]
struct Project {
    plugin: String,
    name: String,
    files: RefCell<BTreeMap<String, String>>,
    docker_config: RefCell<Option<String>>,
}

/// Go's `composeFixture`: one Compose project, run through the pinned plugin as a container on
/// the manager's daemon (the binary under test is the pinned image's, byte for byte), its
/// resources removed by `compose down` when the test ends.
#[derive(Debug, Clone)]
pub struct ComposeFixture(Rc<Project>);

impl ComposeFixture {
    /// Go's `newComposeFixture`: pulls the plugin and the app image, names the project after the
    /// test, and guarantees its teardown.
    pub async fn new(test: &TestHandle, files: &[(&str, &str)]) -> Result<Self, Fatal> {
        let plugin = compose_bin_image(test)?;
        pull_image(test, swarm(), &plugin).await?;
        pull_image(test, swarm(), COMPOSE_APP_IMAGE).await?;
        let fixture = Self(Rc::new(Project {
            plugin,
            name: ENV_IDS
                .resource_name(&cluster().spec.env_id, &compose_project_name(&test.name())),
            files: RefCell::new(
                files
                    .iter()
                    .map(|(name, content)| ((*name).to_owned(), (*content).to_owned()))
                    .collect(),
            ),
            docker_config: RefCell::new(None),
        }));
        let (cleanup_t, cleanup_fixture) = (test.clone(), fixture.clone());
        test.cleanup(move || async move { cleanup_fixture.down(&cleanup_t).await });
        Ok(fixture)
    }

    /// The Compose project name.
    pub fn name(&self) -> &str {
        &self.0.name
    }

    /// Go's `write`: replaces one of the project's files between two invocations.
    pub fn write(&self, name: &str, content: &str) {
        self.0
            .files
            .borrow_mut()
            .insert(name.to_owned(), content.to_owned());
    }

    /// Gives the plugin `config` as its `DOCKER_CONFIG/config.json`.
    pub fn set_docker_config(&self, config: String) {
        *self.0.docker_config.borrow_mut() = Some(config);
    }

    /// Go's `tryRun`: one plugin invocation, without the fatal assertions, for the teardown.
    pub async fn try_run(&self, test: &TestHandle, args: &[&str]) -> Result<ComposeResult, String> {
        let mut command_line = vec![
            "--project-name".to_owned(),
            self.0.name.clone(),
            "--project-directory".to_owned(),
            "/project".to_owned(),
        ];
        command_line.extend(args.iter().map(|arg| (*arg).to_owned()));
        let mut env = vec!["DOCKER_HOST=unix:///var/run/docker.sock".to_owned()];
        let mut files: Vec<(String, Vec<u8>)> = self
            .0
            .files
            .borrow()
            .iter()
            .map(|(name, content)| (format!("project/{name}"), content.clone().into_bytes()))
            .collect();
        if let Some(config) = self.0.docker_config.borrow().as_ref() {
            env.push(format!("DOCKER_CONFIG={COMPOSE_CONFIG_DIR}"));
            files.push((
                format!("{}/config.json", COMPOSE_CONFIG_DIR.trim_start_matches('/')),
                config.clone().into_bytes(),
            ));
        }
        run_container(
            test,
            &self.0.plugin,
            Some(vec!["/docker-compose".to_owned()]),
            command_line,
            env,
            Some("/project".to_owned()),
            &files,
        )
        .await
        .map_err(|error| format!("invoke the pinned Compose plugin: {error}"))
    }

    /// Go's `run`: a failure to invoke the plugin at all is fatal.
    pub async fn run(&self, test: &TestHandle, args: &[&str]) -> Result<ComposeResult, Fatal> {
        self.try_run(test, args).await.or_fatal(test)
    }

    /// Go's `mustRun`: the invocation must also succeed.
    pub async fn must_run(&self, test: &TestHandle, args: &[&str]) -> Result<ComposeResult, Fatal> {
        let result = self.run(test, args).await?;
        if result.exit_code != 0 {
            return Err(test.fatal(format!("compose {args:?} failed: {}", result.combined())));
        }
        Ok(result)
    }

    /// Go's `down`: removes everything the project created; failures are logged, never fatal.
    async fn down(&self, test: &TestHandle) {
        match self
            .try_run(
                test,
                &["down", "--volumes", "--remove-orphans", "--timeout", "1"],
            )
            .await
        {
            Err(error) => test.log(format!(
                "compose down for {} could not run: {error}",
                self.0.name
            )),
            Ok(result) if result.exit_code != 0 => test.log(format!(
                "compose down for {} exited {}: {}",
                self.0.name,
                result.exit_code,
                result.combined()
            )),
            Ok(_) => {}
        }
    }

    /// Go's `containers`: the project's own containers, by Compose's project label.
    pub async fn containers(&self, test: &TestHandle) -> Result<Vec<ContainerSummary>, Fatal> {
        compose_op(swarm().list_containers(Some(ListContainersOptions {
            all: true,
            filters: Some(HashMap::from([(
                "label".to_owned(),
                vec![format!("{}={}", compose_labels::PROJECT, self.0.name)],
            )])),
            ..ListContainersOptions::default()
        })))
        .await
        .map_err(|error| test.fatal(format!("list the project's containers: {error}")))
    }

    /// Go's `serviceContainers`.
    pub async fn service_containers(
        &self,
        test: &TestHandle,
        service: &str,
    ) -> Result<Vec<ContainerSummary>, Fatal> {
        Ok(self
            .containers(test)
            .await?
            .into_iter()
            .filter(|summary| label(summary, compose_labels::SERVICE) == Some(service))
            .collect())
    }

    /// The project's `<project>_<name>` resource name.
    fn resource(&self, name: &str) -> String {
        format!("{}_{name}", self.0.name)
    }

    /// Go's `volumeCreatedAt`: the daemon's creation time of one of the project's volumes.
    pub async fn volume_created_at(&self, test: &TestHandle, name: &str) -> Result<String, Fatal> {
        let want = self.resource(name);
        let found = compose_op(swarm().list_volumes(Some(ListVolumesOptions {
            filters: Some(HashMap::from([("name".to_owned(), vec![want.clone()])])),
        })))
        .await
        .map_err(|error| test.fatal(format!("list volumes: {error}")))?;
        found
            .volumes
            .unwrap_or_default()
            .into_iter()
            .find(|volume| volume.name == want)
            .map(|volume| volume.created_at.unwrap_or_default())
            .ok_or_else(|| test.fatal(format!("volume {name:?} is not on the daemon")))
    }

    /// Go's `precreate`: one of the project's declared resources created ahead of `up`, labelled
    /// as Compose labels its own so the plugin adopts it.
    pub async fn precreate(&self, test: &TestHandle, name: &str) -> Result<(), Fatal> {
        let mut labels = HashMap::from([
            (compose_labels::PROJECT.to_owned(), self.0.name.clone()),
            (LABELS.env_id.to_owned(), cluster().spec.env_id.clone()),
        ]);
        let created = if matches!(name, "used" | "unused") {
            labels.insert(compose_labels::NETWORK.to_owned(), name.to_owned());
            compose_op(swarm().create_network(NetworkCreateRequest {
                name: self.resource(name),
                labels: Some(labels),
                ..NetworkCreateRequest::default()
            }))
            .await
            .map(|_| ())
        } else {
            labels.insert(compose_labels::VOLUME.to_owned(), name.to_owned());
            compose_op(swarm().create_volume(VolumeCreateRequest {
                name: Some(self.resource(name)),
                labels: Some(labels),
                ..VolumeCreateRequest::default()
            }))
            .await
            .map(|_| ())
        };
        created.map_err(|error| test.fatal(format!("pre-create {name:?}: {error}")))
    }

    /// Go's `hasNetwork`.
    pub async fn has_network(&self, test: &TestHandle, name: &str) -> Result<bool, Fatal> {
        let want = self.resource(name);
        let found = compose_op(swarm().list_networks(Some(ListNetworksOptions {
            filters: Some(HashMap::from([("name".to_owned(), vec![want.clone()])])),
        })))
        .await
        .map_err(|error| test.fatal(format!("list networks: {error}")))?;
        Ok(found
            .iter()
            .any(|network| network.name.as_deref() == Some(want.as_str())))
    }

    /// Go's `hasVolume`.
    pub async fn has_volume(&self, test: &TestHandle, name: &str) -> Result<bool, Fatal> {
        let want = self.resource(name);
        let found = compose_op(swarm().list_volumes(Some(ListVolumesOptions {
            filters: Some(HashMap::from([("name".to_owned(), vec![want.clone()])])),
        })))
        .await
        .map_err(|error| test.fatal(format!("list volumes: {error}")))?;
        Ok(found
            .volumes
            .unwrap_or_default()
            .iter()
            .any(|volume| volume.name == want))
    }

    /// Go's `hash`: `config --hash web`'s answer, printed as `web <hash>`; `extra` carries
    /// invocation-wide flags such as an enabled profile.
    pub async fn hash(&self, test: &TestHandle, extra: &[&str]) -> Result<String, Fatal> {
        const SERVICE: &str = "web";
        let mut args = extra.to_vec();
        args.extend(["config", "--hash", SERVICE]);
        let result = self.must_run(test, &args).await?;
        let lines = non_empty_lines(&result.stdout);
        let [line] = lines.as_slice() else {
            return Err(test.fatal(format!("config --hash {SERVICE} printed {lines:?}")));
        };
        let fields: Vec<&str> = line.split_whitespace().collect();
        let [service, hash] = fields.as_slice() else {
            return Err(test.fatal(format!("config --hash {SERVICE} printed {line:?}")));
        };
        if *service != SERVICE {
            return Err(test.fatal(format!("config --hash named a different service: {line:?}")));
        }
        Ok((*hash).to_owned())
    }
}

/// A container's label.
pub fn label<'summary>(summary: &'summary ContainerSummary, key: &str) -> Option<&'summary str> {
    summary.labels.as_ref()?.get(key).map(String::as_str)
}

/// Go's `refreshArgv`: the exact argv the milestone pins for a Compose digest refresh, for the
/// service `web` frozen at one replica.
pub const REFRESH_ARGV: [&str; 9] = [
    "up",
    "--detach",
    "--pull",
    "always",
    "--no-deps",
    "--no-build",
    "--scale",
    "web=1",
    "web",
];

/// The pinned refresh argv, after `prefix` (an enabled profile).
pub fn refresh_argv<'arg>(prefix: &[&'arg str]) -> Vec<&'arg str> {
    let mut argv = prefix.to_vec();
    argv.extend_from_slice(&REFRESH_ARGV);
    argv
}

/// Go's `nonEmptyLines`: the trimmed, non-empty lines of `out`.
pub fn non_empty_lines(out: &str) -> Vec<String> {
    out.split('\n')
        .map(str::trim)
        .filter(|line| !line.is_empty())
        .map(str::to_owned)
        .collect()
}

/// Go's `removeImageIfPresent`: drops an image so a later invocation resolves it from scratch.
pub async fn remove_image_if_present(test: &TestHandle, reference: &str) {
    let removed = compose_op(swarm().remove_image(
        reference,
        Some(RemoveImageOptions {
            force: true,
            ..RemoveImageOptions::default()
        }),
        None,
    ))
    .await;
    if let Err(error) = removed
        && !error.contains("404")
        && !error.to_lowercase().contains("no such image")
    {
        test.log(format!("remove image {reference:?}: {error}"));
    }
}

/// Go's `requireImageAbsent`: the image is genuinely gone, or the before-and-after comparison
/// would prove nothing.
pub async fn require_image_absent(test: &TestHandle, reference: &str) -> Result<(), Fatal> {
    match swarm().inspect_image(reference).await {
        Err(DockerError::DockerResponseServerError {
            status_code: 404, ..
        }) => Ok(()),
        other => Err(test.fatal(format!(
            "image {reference:?} is still present (inspect returned {other:?}), so this case \
             would compare two post-pull answers and prove nothing"
        ))),
    }
}

/// `reference` split into the repository and the tag `tag_image` takes.
fn repo_and_tag(reference: &str) -> (&str, &str) {
    match reference.rfind(':') {
        Some(colon) if !reference[colon..].contains('/') => {
            (&reference[..colon], &reference[colon + 1..])
        }
        _ => (reference, "latest"),
    }
}

/// Go's `tagImage`: `target` points at the local image `source`.
pub async fn tag_image(source: &str, target: &str) -> Result<(), String> {
    let (repo, tag) = repo_and_tag(target);
    compose_op(swarm().tag_image(
        source,
        Some(TagImageOptions {
            repo: Some(repo.to_owned()),
            tag: Some(tag.to_owned()),
        }),
    ))
    .await
    .map_err(|error| format!("tag {source} as {target}: {error}"))
}

/// Go's `inlineAuthConfig`: only `auths`, only inline material.
pub fn inline_auth_config() -> String {
    serde_json::json!({ "auths": { REGISTRY_HOST: { "auth": INLINE_AUTH } } }).to_string()
}

/// Go's `startPrivateRegistry`: `registry:2` with htpasswd authentication, published on the
/// node's loopback, removed when `test` ends.
pub async fn start_private_registry(test: &TestHandle) -> Result<(), Fatal> {
    let docker = swarm();
    pull_image(test, docker, REGISTRY_IMAGE).await?;
    let body = ContainerCreateBody {
        image: Some(REGISTRY_IMAGE.to_owned()),
        env: Some(vec![
            "REGISTRY_AUTH=htpasswd".to_owned(),
            "REGISTRY_AUTH_HTPASSWD_REALM=Runhold Test Registry".to_owned(),
            "REGISTRY_AUTH_HTPASSWD_PATH=/auth/htpasswd".to_owned(),
        ]),
        labels: Some(HashMap::from([(
            LABELS.env_id.to_owned(),
            cluster().spec.env_id.clone(),
        )])),
        host_config: Some(HostConfig {
            port_bindings: Some(HashMap::from([(
                format!("{REGISTRY_PORT}/tcp"),
                Some(vec![PortBinding {
                    host_ip: Some("127.0.0.1".to_owned()),
                    host_port: Some(REGISTRY_PORT.to_owned()),
                }]),
            )])),
            ..HostConfig::default()
        }),
        ..ContainerCreateBody::default()
    };
    let name = ENV_IDS.resource_name(&cluster().spec.env_id, "registry");
    let created = Box::pin(compose_op(docker.create_container(
        Some(CreateContainerOptions {
            name: Some(name),
            ..CreateContainerOptions::default()
        }),
        body,
    )))
    .await
    .map_err(|error| test.fatal(format!("create the private registry: {error}")))?;
    remove_on_cleanup(test, docker, &created.id);
    copy_into(
        docker,
        &created.id,
        &[("auth/htpasswd".to_owned(), HTPASSWD.as_bytes().to_vec())],
    )
    .await
    .or_fatal(test)?;
    compose_op(docker.start_container(&created.id, None::<StartContainerOptions>))
        .await
        .map_err(|error| test.fatal(format!("start the private registry: {error}")))
}

/// Go's `pushPrivateImage`: pushes with the credentials, retrying while the registry finishes
/// starting.
pub async fn push_private_image(test: &TestHandle, reference: &str) -> Result<(), Fatal> {
    let (repo, tag) = repo_and_tag(reference);
    let push_once = async || {
        let push = async {
            let mut progress = swarm().push_image(
                repo,
                Some(PushImageOptions {
                    tag: Some(tag.to_owned()),
                    ..PushImageOptions::default()
                }),
                Some(DockerCredentials {
                    username: Some(REGISTRY_USER.to_owned()),
                    password: Some(REGISTRY_PASSWORD.to_owned()),
                    serveraddress: Some(REGISTRY_HOST.to_owned()),
                    ..DockerCredentials::default()
                }),
            );
            // A failure in the stream (bollard maps the body's `errorDetail` to an error) means
            // the push did not happen, however clean the call looked.
            while let Some(message) = progress.next().await {
                message?;
            }
            Ok::<(), DockerError>(())
        };
        match compose_op(push).await {
            Ok(()) => Attempt::Done(()),
            Err(error) => {
                test.log(format!("push {reference}: {error}"));
                Attempt::Retry(error)
            }
        }
    };
    poll_with_interval(
        test.ctx(),
        COMPOSE_WAIT,
        PUSH_RETRY,
        "the image pushed to the private registry",
        push_once,
    )
    .await
    .or_fatal(test)
}

/// [`poll_for`] at `interval` rather than the harness's half second.
async fn poll_with_interval(
    ctx: &Context,
    timeout: Duration,
    interval: Duration,
    what: &str,
    mut check: impl AsyncFnMut() -> Attempt<()>,
) -> Result<(), String> {
    let mut last = String::new();
    poll_for(ctx, timeout, what, async || {
        match check().await {
            Attempt::Done(()) => return Attempt::Done(()),
            Attempt::Fail(why) => return Attempt::Fail(why),
            Attempt::Retry(why) => last = why,
        }
        // Slows the retries to Go's tick without a second polling loop.
        if ctx.run(tokio::time::sleep(interval)).await.is_err() {
            return Attempt::Fail(format!("context ended: {last}"));
        }
        Attempt::Retry(last.clone())
    })
    .await
}

/// Go's `privateImage`: an authenticated registry holding an image, whose reference is returned
/// with the local copy removed, so a later pull has to authenticate.
pub async fn private_image(test: &TestHandle) -> Result<String, Fatal> {
    start_private_registry(test).await?;
    pull_image(test, swarm(), COMPOSE_APP_IMAGE).await?;
    let reference = format!(
        "{REGISTRY_HOST}/{}:1",
        ENV_IDS.resource_name(&cluster().spec.env_id, "private")
    );
    tag_image(COMPOSE_APP_IMAGE, &reference)
        .await
        .or_fatal(test)?;
    push_private_image(test, &reference).await?;
    remove_image_if_present(test, &reference).await;
    Ok(reference)
}

/// Go's `pushAs`: `base` tagged into the private registry as `reference` and pushed, then the
/// local tag forgotten so a later `--pull always` has to reach the registry.
pub async fn push_as(test: &TestHandle, base: &str, reference: &str) -> Result<(), Fatal> {
    tag_image(base, reference).await.or_fatal(test)?;
    push_private_image(test, reference).await?;
    remove_image_if_present(test, reference).await;
    Ok(())
}

/// Go's `pushOver`: publishes `base` behind `reference`, then points the node's local tag back
/// at the image the running container was created from, by image ID (see Go's comment: a
/// retagged reference would make Docker report that container by image ID, which the refresh
/// preflight reads as a reference mismatch).
pub async fn push_over(test: &TestHandle, base: &str, reference: &str) -> Result<(), Fatal> {
    let running = compose_op(swarm().inspect_image(reference))
        .await
        .map_err(|error| test.fatal(format!("inspect {reference} before retagging it: {error}")))?;
    let running_id = running
        .id
        .ok_or_else(|| test.fatal(format!("{reference} has no image ID")))?;
    tag_image(base, reference).await.or_fatal(test)?;
    push_private_image(test, reference).await?;
    tag_image(&running_id, reference)
        .await
        .map_err(|error| test.fatal(format!("restore {reference} to {running_id}: {error}")))
}

/// Go's `pinnedDockerCLIImage`: the Docker CLI reference the Go agent-compose image pins, read
/// from its Dockerfile (`^FROM\s+(?:--platform=\S+\s+)?(\S*docker:\S+)`).
pub fn pinned_docker_cli_image(test: &TestHandle) -> Result<String, Fatal> {
    let path = Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../deployments/docker/agent-compose.Dockerfile");
    let dockerfile = std::fs::read_to_string(&path)
        .map_err(|error| test.fatal(format!("read {}: {error}", path.display())))?;
    dockerfile
        .lines()
        .find_map(|line| {
            let rest = line.strip_prefix("FROM")?;
            if !rest.starts_with([' ', '\t']) {
                return None;
            }
            let mut words = rest.split_whitespace();
            let mut image = words.next()?;
            if image.starts_with("--platform=") {
                image = words.next()?;
            }
            let at = image.find("docker:")?;
            (image.len() > at + "docker:".len()).then(|| image.to_owned())
        })
        .ok_or_else(|| {
            test.fatal("no Docker CLI FROM line found; this test no longer measures the pin")
        })
}

/// Go's `unixProxy`: a Unix socket forwarding to the node's TCP daemon endpoint, whose path is
/// returned. A Compose refresh refuses any endpoint it cannot pin a child process to, and the
/// `DinD` nodes publish their daemons over TCP; the socket is a genuine `unix://` endpoint in
/// front of the same daemon. Cleanup closes the listener and both ends of every spliced
/// connection, so an idle stream cannot hold the teardown.
pub fn unix_proxy(test: &TestHandle, docker_host: &str) -> Result<PathBuf, Fatal> {
    let upstream = docker_host
        .strip_prefix("tcp://")
        .ok_or_else(|| {
            test.fatal(format!(
                "the cluster's daemon endpoint is not TCP: {docker_host}"
            ))
        })?
        .to_owned();
    // Not under the test's own temporary directory: a Unix socket path is capped near 108 bytes.
    let dir = tempfile::Builder::new()
        .prefix("runhold-sock")
        .tempdir()
        .map_err(|error| test.fatal(format!("create the socket directory: {error}")))?;
    let path = dir.path().join("docker.sock");
    let listener = UnixListener::bind(&path)
        .map_err(|error| test.fatal(format!("listen on {}: {error}", path.display())))?;
    let splices: Arc<Mutex<Vec<JoinHandle<()>>>> = Arc::default();
    let accepted = Arc::clone(&splices);
    let accept = tokio::spawn(async move {
        while let Ok((mut down, _)) = listener.accept().await {
            let Ok(mut up) = TcpStream::connect(&upstream).await else {
                continue;
            };
            // Dropping a splice, which cleanup's abort does, closes both of its ends.
            let splice = tokio::spawn(async move {
                let _ = copy_bidirectional(&mut down, &mut up).await;
            });
            accepted
                .lock()
                .unwrap_or_else(PoisonError::into_inner)
                .push(splice);
        }
    });
    test.cleanup(move || async move {
        accept.abort();
        let _ = accept.await;
        let open: Vec<JoinHandle<()>> =
            std::mem::take(&mut *splices.lock().unwrap_or_else(PoisonError::into_inner));
        for splice in &open {
            splice.abort();
        }
        for splice in open {
            let _ = splice.await;
        }
        drop(dir);
    });
    Ok(path)
}
