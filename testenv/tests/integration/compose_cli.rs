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

//! What the *pinned* Compose plugin does against a real daemon (Go's `compose_cli_test.go` and
//! `compose_credentials_test.go`): the measurements the Compose refresh is built on. Each one is
//! asserted, so a plugin bump that changes any of them fails here rather than silently changing
//! what a refresh does. See the Go file's header for what was measured and why it matters.
//!
//! None of these runs a Runhold binary: the plugin runs as a container on the manager's daemon,
//! so the two cells of the matrix run the same measurement. Go runs most subtests in parallel;
//! this runner runs them one after another, which only costs time (every fixture is keyed by its
//! own project name, and the image-deleting cases already ran serially in Go).

use std::time::Duration;

use runhold_agent::compose::auth::{self, PermitError, Resolution};
use runhold_agent::compose::probe::{ProbeError, probe_cli};
use runhold_docker::CallContext;
use runhold_protocol::labels::compose as compose_labels;
use std::sync::{Mutex, PoisonError};

use crate::compose_fixture::{
    BASE_PROJECT, COMPOSE_APP_IMAGE, ComposeFixture, REGISTRY_HOST, compose_op, inline_auth_config,
    label, non_empty_lines, pinned_docker_cli_image, private_image, refresh_argv,
    remove_image_if_present, require_image_absent, run_tool,
};
use crate::docker::pull_image;
use crate::testing::{OrFatal as _, TestHandle, TestResult, swarm};

/// Go's `replacementGap`: longer than the one-second resolution of a volume's creation time.
const REPLACEMENT_GAP: Duration = Duration::from_millis(1100);

/// `want` and `got` hold the same lines, in any order (testify's `ElementsMatch`).
fn same_elements(want: &[&str], got: &[String]) -> bool {
    let mut want: Vec<&str> = want.to_vec();
    let mut got: Vec<&str> = got.iter().map(String::as_str).collect();
    want.sort_unstable();
    got.sort_unstable();
    want == got
}

/// Go: `TestComposeCLI_ConfigHashIsStableAndDigestIndependent`.
pub async fn config_hash_is_stable_and_digest_independent(test: TestHandle) -> TestResult {
    let fix = ComposeFixture::new(&test, &[("compose.yaml", BASE_PROJECT)]).await?;

    // Computed before the image exists locally: a hash folding in a resolved digest would fail
    // or differ from the post-pull answer.
    remove_image_if_present(&test, COMPOSE_APP_IMAGE).await;
    require_image_absent(&test, COMPOSE_APP_IMAGE).await?;
    let before_pull = fix.hash(&test, &[]).await?;

    pull_image(&test, swarm(), COMPOSE_APP_IMAGE).await?;
    let after_pull = fix.hash(&test, &[]).await?;
    if before_pull != after_pull {
        test.error(format!(
            "config --hash moved when the image was pulled ({before_pull} then {after_pull}), so \
             it is not digest-independent"
        ));
    }
    let again = fix.hash(&test, &[]).await?;
    if again != after_pull {
        test.error(format!(
            "config --hash is not stable across two invocations: {after_pull} then {again}"
        ));
    }

    // The hash the CLI reports is the one Compose stamps on what it creates.
    fix.must_run(&test, &refresh_argv(&[])).await?;
    let running = fix.service_containers(&test, "web").await?;
    let [container] = running.as_slice() else {
        return Err(test.fatal(format!(
            "the fixture project must start exactly one container, started {}",
            running.len()
        )));
    };
    let stamped = label(container, compose_labels::CONFIG_HASH);
    if stamped != Some(after_pull.as_str()) {
        test.error(format!(
            "config --hash {after_pull} does not match the config-hash label {stamped:?}"
        ));
    }

    // An edit that is not the image reference must move it.
    fix.write(
        "compose.yaml",
        &format!("{BASE_PROJECT}    environment:\n      TZ: UTC\n"),
    );
    if fix.hash(&test, &[]).await? == after_pull {
        test.error("config --hash did not move when the declaration changed");
    }
    Ok(())
}

/// Go: `TestComposeCLI_NameListsRenderNoEnvironment`.
pub async fn name_lists_render_no_environment(test: TestHandle) -> TestResult {
    const SECRET: &str = "s3cr3t-must-not-appear";
    let project = format!(
        "services:
  web:
    image: {COMPOSE_APP_IMAGE}
    command: [\"sleep\", \"600\"]
    environment:
      INLINE_TOKEN: {SECRET}
      INTERPOLATED_TOKEN: ${{INTERPOLATED_TOKEN}}
    env_file: web.env
    networks: [front]
    volumes:
      - data:/data
  sidecar:
    image: {COMPOSE_APP_IMAGE}
    command: [\"sleep\", \"600\"]
networks:
  front: {{}}
volumes:
  data: {{}}
"
    );
    let web_env = format!("FILE_TOKEN={SECRET}\n");
    let dot_env = format!("INTERPOLATED_TOKEN={SECRET}\n");
    let fix = ComposeFixture::new(
        &test,
        &[
            ("compose.yaml", &project),
            ("web.env", &web_env),
            (".env", &dot_env),
        ],
    )
    .await?;

    let cases: [(&str, [&str; 2], &[&str]); 3] = [
        ("services", ["config", "--services"], &["sidecar", "web"]),
        // Measured: the implicit `default` network is listed too, since sidecar declares none.
        ("networks", ["config", "--networks"], &["default", "front"]),
        ("volumes", ["config", "--volumes"], &["data"]),
    ];
    for (name, args, want) in cases {
        test.run(name, async |sub| {
            let result = fix.must_run(&sub, &args).await?;
            let got = non_empty_lines(&result.stdout);
            if !same_elements(want, &got) {
                sub.error(format!(
                    "{args:?} emitted {got:?}, not the declared names {want:?}"
                ));
            }
            // The whole invocation: a warning on stderr would travel into a log just as well.
            if result.combined().contains(SECRET) {
                sub.error(format!("{args:?} rendered an environment value"));
            }
            Ok(())
        })
        .await;
    }
    Ok(())
}

/// What one excluded-field case checks after the pinned argv ran.
#[derive(Debug, Clone, Copy)]
enum Effect {
    /// The service has exactly one container.
    OneWebContainer(&'static str),
    /// No container exists for the `helper` dependency.
    NoHelper,
}

/// What a case does between the first `up` and the edit.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Before {
    Nothing,
    /// `down`, then the app image removed, so Compose has to obtain one.
    DownAndRemoveImage,
}

/// One row of Go's `TestComposeCLI_ArgvNeutralizesExcludedHashFields`.
struct ExcludedField {
    name: &'static str,
    base: String,
    edited: String,
    profile: Option<&'static str>,
    before: Before,
    effect: Effect,
}

/// Go: `TestComposeCLI_ArgvNeutralizesExcludedHashFields`.
pub async fn argv_neutralizes_excluded_hash_fields(test: TestHandle) -> TestResult {
    let deploy_base = format!("{BASE_PROJECT}    deploy:\n      replicas: 1\n");
    let cases = [
        ExcludedField {
            name: "deploy.replicas",
            base: deploy_base,
            edited: format!("{BASE_PROJECT}    deploy:\n      replicas: 2\n"),
            profile: None,
            before: Before::Nothing,
            effect: Effect::OneWebContainer(
                "the replica count changed under a refresh that only pins the image",
            ),
        },
        ExcludedField {
            name: "scale",
            base: BASE_PROJECT.to_owned(),
            edited: format!("{BASE_PROJECT}    scale: 3\n"),
            profile: None,
            before: Before::Nothing,
            effect: Effect::OneWebContainer(
                "the service scaled under a refresh that only pins the image",
            ),
        },
        ExcludedField {
            // Measured in Go: `--pull always` decides this one; `--no-build` stays as the
            // explicit guarantee.
            name: "build",
            base: BASE_PROJECT.to_owned(),
            edited: format!("{BASE_PROJECT}    build:\n      context: ./nowhere\n"),
            profile: None,
            before: Before::DownAndRemoveImage,
            effect: Effect::OneWebContainer(
                "the service did not come up, so a `build:` section changed what the refresh did",
            ),
        },
        ExcludedField {
            name: "depends_on",
            base: BASE_PROJECT.to_owned(),
            edited: format!(
                "{BASE_PROJECT}    depends_on: [helper]
  helper:
    image: {COMPOSE_APP_IMAGE}
    command: [\"sleep\", \"600\"]
"
            ),
            profile: None,
            before: Before::Nothing,
            effect: Effect::NoHelper,
        },
        ExcludedField {
            // With the image present the service comes up either way; it has to be gone.
            name: "pull_policy",
            base: BASE_PROJECT.to_owned(),
            edited: format!("{BASE_PROJECT}    pull_policy: never\n"),
            profile: None,
            before: Before::DownAndRemoveImage,
            effect: Effect::OneWebContainer(
                "the service did not come up, so --pull always did not override pull_policy",
            ),
        },
        ExcludedField {
            // A profiled service is absent without its profile, so both sides enable it, as an
            // agent configured for the project does.
            name: "profiles",
            base: BASE_PROJECT.to_owned(),
            edited: format!("{BASE_PROJECT}    profiles: [manual]\n"),
            profile: Some("manual"),
            before: Before::Nothing,
            effect: Effect::OneWebContainer(
                "naming the service did not start exactly the one service",
            ),
        },
    ];
    for case in &cases {
        test.run(case.name, async |sub| excluded_field(&sub, case).await)
            .await;
    }
    Ok(())
}

async fn excluded_field(sub: &TestHandle, case: &ExcludedField) -> TestResult {
    let fix = ComposeFixture::new(sub, &[("compose.yaml", &case.base)]).await?;
    let prefix: Vec<&str> = case
        .profile
        .map(|profile| vec!["--profile", profile])
        .unwrap_or_default();

    let before = fix.hash(sub, &prefix).await?;
    fix.must_run(sub, &refresh_argv(&prefix)).await?;
    if case.before == Before::DownAndRemoveImage {
        fix.must_run(sub, &["down", "--timeout", "1"]).await?;
        remove_image_if_present(sub, COMPOSE_APP_IMAGE).await;
        require_image_absent(sub, COMPOSE_APP_IMAGE).await?;
    }
    fix.write("compose.yaml", &case.edited);

    if fix.hash(sub, &prefix).await? != before {
        sub.error(
            "this build now hashes the edit; the parity gate catches it on its own, and this \
             case is no longer measuring what makes the argv load-bearing",
        );
    }
    let result = fix.run(sub, &refresh_argv(&prefix)).await?;
    if result.exit_code != 0 {
        return Err(sub.fatal(format!("the pinned argv failed: {}", result.combined())));
    }
    match case.effect {
        Effect::OneWebContainer(why) => {
            let web = fix.service_containers(sub, "web").await?;
            if web.len() != 1 {
                sub.error(format!("{why}: {} web containers", web.len()));
            }
        }
        Effect::NoHelper => {
            let helper = fix.service_containers(sub, "helper").await?;
            if !helper.is_empty() {
                sub.error(format!(
                    "a dependency was started under --no-deps: {} helper containers",
                    helper.len()
                ));
            }
        }
    }
    Ok(())
}

/// Go: `TestComposeCLI_ProfiledServiceIsAbsentWithoutItsProfile`.
pub async fn profiled_service_is_absent_without_its_profile(test: TestHandle) -> TestResult {
    let project = format!("{BASE_PROJECT}    profiles: [manual]\n");
    let fix = ComposeFixture::new(&test, &[("compose.yaml", &project)]).await?;

    let result = fix.run(&test, &["config", "--hash", "web"]).await?;
    if result.exit_code == 0 {
        test.error("config --hash found a service behind a profile nobody enabled");
    }
    if !result.combined().contains("web") {
        test.error(format!(
            "the failure does not name the service it could not find: {}",
            result.combined()
        ));
    }
    let services = non_empty_lines(&fix.must_run(&test, &["config", "--services"]).await?.stdout);
    if !services.is_empty() {
        test.error(format!(
            "config --services listed a service behind a profile nobody enabled: {services:?}"
        ));
    }
    let enabled = non_empty_lines(
        &fix.must_run(&test, &["--profile", "manual", "config", "--services"])
            .await?
            .stdout,
    );
    if enabled != ["web"] {
        test.error(format!(
            "enabling the configured profile did not bring the service back: {enabled:?}"
        ));
    }
    Ok(())
}

/// Go: `TestComposeCLI_WildcardProfileEnumeratesEveryService`.
pub async fn wildcard_profile_enumerates_every_service(test: TestHandle) -> TestResult {
    let project = format!(
        "{BASE_PROJECT}  gated:
    image: {COMPOSE_APP_IMAGE}
    command: [\"sleep\", \"600\"]
    profiles: [manual]
"
    );
    let fix = ComposeFixture::new(&test, &[("compose.yaml", &project)]).await?;

    let plain = non_empty_lines(&fix.must_run(&test, &["config", "--services"]).await?.stdout);
    if plain != ["web"] {
        test.error(format!(
            "config --services listed a profiled service nobody enabled: {plain:?}"
        ));
    }
    let every = non_empty_lines(
        &fix.must_run(&test, &["--profile", "*", "config", "--services"])
            .await?
            .stdout,
    );
    if !same_elements(&["gated", "web"], &every) {
        test.error(format!(
            "--profile \"*\" did not enumerate every service the project defines: {every:?}"
        ));
    }
    Ok(())
}

/// Go: `TestComposeCLI_UpCreatesMissingProjectResources`.
pub async fn up_creates_missing_project_resources(test: TestHandle) -> TestResult {
    let project = format!(
        "services:
  web:
    image: {COMPOSE_APP_IMAGE}
    command: [\"sleep\", \"600\"]
    networks: [used]
    volumes:
      - used-data:/data
networks:
  used: {{}}
  unused: {{}}
volumes:
  used-data: {{}}
  unused-data: {{}}
"
    );
    // Go's subtest names, with t.Run's spaces as underscores.
    let cases: [(&str, &[&str]); 4] = [
        ("nothing_present", &[]),
        (
            "only_what_the_service_uses_is_present",
            &["used", "used-data"],
        ),
        (
            "only_what_it_does_not_use_is_present",
            &["unused", "unused-data"],
        ),
        (
            "everything_present",
            &["used", "unused", "used-data", "unused-data"],
        ),
    ];
    for (name, present) in cases {
        test.run(name, async |sub| {
            let fix = ComposeFixture::new(&sub, &[("compose.yaml", &project)]).await?;
            for resource in present {
                fix.precreate(&sub, resource).await?;
            }
            let result = fix.run(&sub, &refresh_argv(&[])).await?;
            if result.exit_code != 0 {
                return Err(sub.fatal(format!("the pinned argv failed: {}", result.combined())));
            }
            // Measured: what the targeted service needs is created if missing.
            if !fix.has_network(&sub, "used").await? {
                sub.error("the network the service uses was not present after up");
            }
            if !fix.has_volume(&sub, "used-data").await? {
                sub.error("the volume the service uses was not present after up");
            }
            // And a declared resource the service does not reference keeps its presence.
            if fix.has_network(&sub, "unused").await? != present.contains(&"unused") {
                sub.error("a declared network the targeted service does not use changed presence");
            }
            if fix.has_volume(&sub, "unused-data").await? != present.contains(&"unused-data") {
                sub.error("a declared volume the targeted service does not use changed presence");
            }
            Ok(())
        })
        .await;
    }
    Ok(())
}

/// Go: `TestComposeCLI_VolumeIdentityMovesWhenReplaced`.
pub async fn volume_identity_moves_when_replaced(test: TestHandle) -> TestResult {
    let project = format!(
        "services:
  web:
    image: {COMPOSE_APP_IMAGE}
    command: [\"sleep\", \"600\"]
    volumes:
      - used-data:/data
volumes:
  used-data: {{}}
"
    );
    let fix = ComposeFixture::new(&test, &[("compose.yaml", &project)]).await?;
    fix.precreate(&test, "used-data").await?;
    let original = fix.volume_created_at(&test, "used-data").await?;
    if original.is_empty() {
        return Err(test.fatal(
            "the daemon reported no creation time for a local-driver volume, so nothing would \
             distinguish it from a replacement wearing its name",
        ));
    }

    // The creation time has a one-second resolution.
    tokio::time::sleep(REPLACEMENT_GAP).await;
    compose_op(swarm().remove_volume(
        &format!("{}_used-data", fix.name()),
        Some(testenv_core::bollard::query_parameters::RemoveVolumeOptions { force: true }),
    ))
    .await
    .map_err(|error| test.fatal(format!("remove the volume: {error}")))?;
    fix.precreate(&test, "used-data").await?;

    let replacement = fix.volume_created_at(&test, "used-data").await?;
    if replacement.is_empty() {
        return Err(test.fatal("the replacement reported no creation time"));
    }
    if original == replacement {
        test.error(format!(
            "a replaced volume reported the same creation time ({original}), so the replacement \
             would be invisible"
        ));
    }
    Ok(())
}

/// Go: `TestComposeCLI_PullNeedsInlineCredential`, with its three subtests. The third, "the
/// agent's policy agrees with what the daemon just did", calls the Rust agent's `compose::auth`
/// (the port of the `composeauth` Go's test calls) over the config file the daemon pulled with.
pub async fn pull_needs_inline_credential(test: TestHandle) -> TestResult {
    let reference = private_image(&test).await?;
    let project = format!(
        "services:
  web:
    image: {reference}
    command: [\"sleep\", \"600\"]
"
    );

    test.run("with_no_credential_the_pull_is_refused", async |sub| {
        let fix = ComposeFixture::new(&sub, &[("compose.yaml", &project)]).await?;
        let result = fix.run(&sub, &refresh_argv(&[])).await?;
        // The wording is the daemon's and the registry's: the outcome plus either's phrasing.
        if result.exit_code == 0 {
            return Err(sub.fatal(format!(
                "a private image pulled without a credential succeeded: {}",
                result.combined()
            )));
        }
        let combined = result.combined();
        let lower = combined.to_lowercase();
        if ![
            "no basic auth credentials",
            "unauthorized",
            "authentication required",
            "401",
        ]
        .iter()
        .any(|phrase| lower.contains(phrase))
        {
            sub.error(format!(
                "the failure is not an authentication failure: {combined}"
            ));
        }
        let web = fix.service_containers(&sub, "web").await?;
        if !web.is_empty() {
            sub.error("a container exists for a service whose image could not be pulled");
        }
        Ok(())
    })
    .await;

    test.run(
        "with_the_inline_credential_the_pull_succeeds",
        async |sub| {
            let fix = ComposeFixture::new(&sub, &[("compose.yaml", &project)]).await?;
            // The shape the agent validates and hands over: a config.json with only `auths`.
            fix.set_docker_config(inline_auth_config());
            let result = fix.run(&sub, &refresh_argv(&[])).await?;
            if result.exit_code != 0 {
                return Err(sub.fatal(format!(
                    "the credentialed pull failed: {}",
                    result.combined()
                )));
            }
            let web = fix.service_containers(&sub, "web").await?;
            if web.len() != 1 {
                return Err(sub.fatal(format!(
                    "want exactly one container for the service, got {}: {}",
                    web.len(),
                    result.combined()
                )));
            }
            Ok(())
        },
    )
    .await;

    test.run(
        "the_agent's_policy_agrees_with_what_the_daemon_just_did",
        async |sub| policy_agrees_with_the_daemon(&sub),
    )
    .await;
    Ok(())
}

/// The third subtest of Go's `TestComposeCLI_PullNeedsInlineCredential`: the agent's own
/// credential policy, over the config file the daemon just pulled with.
fn policy_agrees_with_the_daemon(sub: &TestHandle) -> TestResult {
    // The same config file, read by the code that decides whether a refresh may be
    // dispatched: without this the policy and the measurement could drift apart.
    let dir = tempfile::tempdir().or_fatal(sub)?;
    std::fs::write(
        dir.path().join(auth::CONFIG_FILE_NAME),
        inline_auth_config(),
    )
    .or_fatal(sub)?;
    let dir = dir
        .path()
        .to_str()
        .ok_or_else(|| sub.fatal("the temporary directory is not UTF-8"))?;
    let config = auth::Config::load(dir)
        .map_err(|error| sub.fatal(format!("an auths-only config was refused: {error}")))?;
    if let Err(error) = config.permit(REGISTRY_HOST, Resolution::NotAnonymous) {
        sub.error(format!(
            "the policy refuses a registry the daemon just pulled from with this file: \
             {error}"
        ));
    }
    let unlisted = config.permit("registry.invalid:5000", Resolution::NotAnonymous);
    if !matches!(unlisted, Err(PermitError::NoCredential(_))) {
        sub.error(format!(
            "the policy permits a registry this file names no credential for: {unlisted:?}"
        ));
    }
    // A public image needs none: requiring one would deny refresh to most of what people
    // run.
    if let Err(error) = config.permit(REGISTRY_HOST, Resolution::Anonymous) {
        sub.error(format!(
            "an anonymously resolved image was refused for want of a credential: {error}"
        ));
    }
    Ok(())
}

/// Go: `TestComposeCLI_PinnedToolsSpeakToClusterDaemon`. The probe is the Rust agent's
/// (`compose::probe::probe_cli`), the port of the Go probe Go's test calls.
pub async fn pinned_tools_speak_to_cluster_daemon(test: TestHandle) -> TestResult {
    test.run(
        "the_pinned_Docker_CLI_negotiates_with_the_daemon",
        async |sub| {
            let image = pinned_docker_cli_image(&sub)?;
            pull_image(&sub, swarm(), &image).await?;
            let result = run_tool(
                &sub,
                &image,
                &["version", "--format", "{{.Server.Version}}"],
            )
            .await?;
            if result.exit_code != 0 {
                return Err(sub.fatal(format!(
                    "the pinned Docker CLI could not talk to the daemon: {}",
                    result.combined()
                )));
            }
            if result.stdout.trim().is_empty() {
                sub.error("no server version was reported");
            }
            // Go's `(?i)client version .* too new|API version`.
            let combined = result.combined();
            let lower = combined.to_lowercase();
            let too_new = lower
                .find("client version ")
                .is_some_and(|at| lower[at..].contains(" too new"));
            if too_new || combined.contains("API version") {
                sub.error(format!(
                    "the client and the daemon disagree on the API version: {combined}"
                ));
            }
            Ok(())
        },
    )
    .await;

    test.run(
        "the_pinned_plugin_reports_a_version_the_agent's_probe_accepts",
        async |sub| plugin_version_accepted(&sub).await,
    )
    .await;
    Ok(())
}

/// The probe's own parsing over the real plugin's real output: the probe names the arguments, the
/// pinned plugin runs them in a container, and the probe reads what it printed.
async fn plugin_version_accepted(sub: &TestHandle) -> TestResult {
    let fix = ComposeFixture::new(sub, &[("compose.yaml", BASE_PROJECT)]).await?;
    // A file that exists only so the probe's own resolution succeeds; the runner ignores it.
    let scratch = tempfile::tempdir().or_fatal(sub)?;
    let plugin_file = scratch.path().join("docker-compose");
    write_executable(&plugin_file, b"#!/bin/sh\n").or_fatal(sub)?;
    let plugin_path = plugin_file.to_string_lossy().into_owned();

    // The probe's runner is synchronous and the plugin runs asynchronously in a container, so
    // the probe runs twice: once to learn the arguments it asks for, then over their output.
    let asked: Mutex<Vec<Vec<String>>> = Mutex::default();
    let record_args = |args: &[&str]| {
        asked
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .push(args.iter().map(|arg| (*arg).to_owned()).collect());
    };
    let learn = |_: &CallContext, _: &str, args: &[&str]| -> Result<Vec<u8>, ProbeError> {
        record_args(args);
        Ok(Vec::new())
    };
    let _ = probe_cli(&CallContext::new(), &learn, &plugin_path).await;
    let Some(plugin_args) = asked
        .lock()
        .unwrap_or_else(PoisonError::into_inner)
        .first()
        .cloned()
    else {
        return Err(sub.fatal("the probe never invoked the plugin"));
    };
    let arg_refs: Vec<&str> = plugin_args.iter().map(String::as_str).collect();
    let result = fix.run(sub, &arg_refs).await?;
    if result.exit_code != 0 {
        return Err(sub.fatal(format!(
            "compose {plugin_args:?} failed: {}",
            result.combined()
        )));
    }
    let stdout = result.stdout.into_bytes();
    let answer = |_: &CallContext, _: &str, args: &[&str]| -> Result<Vec<u8>, ProbeError> {
        record_args(args);
        Ok(stdout.clone())
    };
    let version = probe_cli(&CallContext::new(), &answer, &plugin_path)
        .await
        .map_err(|error| {
            sub.fatal(format!(
                "the pinned plugin's version was not accepted by the probe: {error}"
            ))
        })?;
    if version.is_empty() {
        sub.error("the probe accepted an empty version");
    }
    let calls = asked.lock().unwrap_or_else(PoisonError::into_inner).clone();
    if calls.len() != 2 || calls[0] != calls[1] {
        sub.error(format!(
            "the probe's two runs asked for different invocations: {calls:?}"
        ));
    }
    Ok(())
}

/// Writes `content` to `path` as an executable the probe can resolve (mode 0700).
fn write_executable(path: &std::path::Path, content: &[u8]) -> Result<(), String> {
    use std::io::Write as _;
    use std::os::unix::fs::OpenOptionsExt as _;
    let mut file = std::fs::OpenOptions::new()
        .write(true)
        .create_new(true)
        .mode(0o700)
        .open(path)
        .map_err(|error| format!("write the probe stub: {error}"))?;
    file.write_all(content)
        .map_err(|error| format!("write the probe stub: {error}"))
}
