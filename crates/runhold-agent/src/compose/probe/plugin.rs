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

//! Which Compose binary the agent runs, and which version it is: one resolver for the probe and
//! the refresh, so the version an operator is shown belongs to the binary that runs.

use runhold_docker::CallContext;

use super::go_bytes::{quote_bytes, text, trim_space, truncate};
use super::go_path::{exec_look_path, executable_file, is_abs, join};
use super::runner::process_path_list;
use super::{ProbeError, Runner};

/// Where Runhold's own agent image installs the pinned Compose plugin.
pub const DEFAULT_PLUGIN_PATH: &str = "/usr/local/lib/docker/cli-plugins/docker-compose";

/// The directories a Docker CLI plugin is installed into (`pluginDirs`).
///
/// Searched by this module itself, which is the difference that matters: letting the Docker CLI
/// resolve the plugin would consult `$DOCKER_CONFIG/cli-plugins` and `cliPluginsExtraDirs` from a
/// file the operator mounts. Reading these directories reaches the same binary without asking
/// operator data where to look.
pub(super) const PLUGIN_DIRS: [&str; 4] = [
    "/usr/local/lib/docker/cli-plugins",
    "/usr/local/libexec/docker/cli-plugins",
    "/usr/lib/docker/cli-plugins",
    "/usr/libexec/docker/cli-plugins",
];

/// The plugin binary's name, which is also the name Compose ships standalone.
pub(super) const PLUGIN_NAME: &str = "docker-compose";

/// The two arguments of the probe: `version --short` is the only form whose output is a bare
/// version, so a changed banner cannot be misread as a changed version.
const VERSION_ARGS: [&str; 2] = ["version", "--short"];

/// The version of the Compose binary this agent would actually run (`ProbeCLI`).
///
/// It resolves through [`require_plugin`], and only that way: a probe that answered through
/// `docker compose` while a refresh ran a pinned path would report another binary's version.
///
/// # Errors
///
/// A refusal when no binary resolves, when it fails or when it answers no version; an
/// interruption when `cx` ended, which says nothing about Compose.
pub async fn probe_cli(
    cx: &CallContext,
    runner: &dyn Runner,
    plugin_path: &str,
) -> Result<String, ProbeError> {
    probe_cli_in(cx, runner, plugin_path, &PLUGIN_DIRS, &process_path_list()).await
}

/// [`probe_cli`] with the search directories and the agent's `PATH` given (`probeCLI`), so a test
/// can establish what it answers with no Compose installed anywhere.
pub(super) async fn probe_cli_in(
    cx: &CallContext,
    runner: &dyn Runner,
    plugin_path: &str,
    dirs: &[&str],
    path_list: &[u8],
) -> Result<String, ProbeError> {
    let resolved = require_plugin_in(plugin_path, dirs, path_list)?;
    probe_cli_at(cx, runner, &resolved).await
}

/// The version of exactly the binary at `resolved`, which the caller resolved with
/// [`require_plugin`] (`ProbeCLIAt`).
///
/// It never resolves on its own: a caller that stamps the file it resolved and then probes must
/// probe that file, and a second resolution could pick a plugin that appeared meanwhile.
///
/// # Errors
///
/// As [`probe_cli`]: a refusal when the binary fails or answers no version, an interruption when
/// `cx` ended.
pub async fn probe_cli_at(
    cx: &CallContext,
    runner: &dyn Runner,
    resolved: &str,
) -> Result<String, ProbeError> {
    let out = match runner.run(cx, resolved, &VERSION_ARGS).await {
        Ok(out) => out,
        Err(error) => {
            // A timeout is not a refusal: a refusal says the answer will not change.
            if let Some(why) = cx.err() {
                return Err(ProbeError::Interrupted(why));
            }
            return Err(ProbeError::refused(format!(
                "`{resolved} {}` failed: {error}",
                VERSION_ARGS.join(" ")
            )));
        }
    };
    let version = trim_space(&out);
    if !version_shaped(version) {
        return Err(ProbeError::refused(format!(
            "`{resolved} version --short` answered {}, which is not a version",
            quote_bytes(&truncate(version))
        )));
    }
    // Go returns the bytes as they are; a Rust string cannot hold them, so a version that is not
    // UTF-8 is refused rather than reported altered (maintainer's decision, finding 79).
    match std::str::from_utf8(version) {
        Ok(version) => Ok(version.to_owned()),
        Err(_) => Err(ProbeError::refused(format!(
            "`{resolved} version --short` answered {}, which is not UTF-8",
            quote_bytes(&truncate(version))
        ))),
    }
}

/// Go's `^v?\d+\.\d+` (`versionShape`), deliberately loose: it rejects an empty answer, a usage
/// message or a shell error, without guessing how a future plugin numbers itself.
fn version_shaped(version: &[u8]) -> bool {
    let rest = version.strip_prefix(b"v").unwrap_or(version);
    let major = rest.iter().take_while(|byte| byte.is_ascii_digit()).count();
    major > 0
        && rest.get(major) == Some(&b'.')
        && rest.get(major + 1).is_some_and(u8::is_ascii_digit)
}

/// The Compose binary a mutating invocation may use, as an absolute path (`RequirePlugin`).
///
/// A refresh never goes through `docker compose`: the CLI would decide which binary runs, out of
/// directories an operator's config can redirect. `plugin_path` empty means the image's pinned
/// location. A native agent that installed Compose elsewhere is served by the standard plugin
/// directories and then the agent's own `PATH`, never by a config file.
///
/// # Errors
///
/// A refusal when nothing resolves to an executable file, or when the pinned path is relative,
/// since which binary it names would depend on the working directory.
pub fn require_plugin(plugin_path: &str) -> Result<String, ProbeError> {
    require_plugin_in(plugin_path, &PLUGIN_DIRS, &process_path_list())
}

/// [`require_plugin`] with the search directories and the agent's `PATH` given (`requirePlugin`).
pub(super) fn require_plugin_in(
    plugin_path: &str,
    dirs: &[&str],
    path_list: &[u8],
) -> Result<String, ProbeError> {
    let plugin_path = if plugin_path.is_empty() {
        DEFAULT_PLUGIN_PATH
    } else {
        plugin_path
    };
    if executable_file(plugin_path.as_bytes()) {
        if !is_abs(plugin_path.as_bytes()) {
            return Err(ProbeError::refused(format!(
                "{plugin_path} is not an absolute path, so which binary it names depends on the \
                 working directory"
            )));
        }
        return Ok(plugin_path.to_owned());
    }
    for dir in dirs {
        let candidate = join(&[dir.as_bytes(), PLUGIN_NAME.as_bytes()]);
        if executable_file(&candidate) {
            // Joined from text, so still text.
            return Ok(text(&candidate));
        }
    }
    exec_look_path(PLUGIN_NAME.as_bytes(), path_list)
        .filter(|found| is_abs(found))
        // A path that is not UTF-8 cannot be handed on as text without naming another file.
        .and_then(|found| String::from_utf8(found).ok())
        .ok_or_else(|| {
            ProbeError::refused(format!(
                "no Compose binary was found at {plugin_path}, in {}, or as an absolute path on \
                 the agent's own PATH",
                dirs.join(", ")
            ))
        })
}
