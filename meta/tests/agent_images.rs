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

//! The two agent images: `agent-compose` is the agent image plus the Docker CLI and the Compose
//! plugin, and nothing else may tell them apart.
//!
//! - Both build the same binary: their build stages are the same instructions, base included, so
//!   a base bump or a build flag in one file alone cannot ship two binaries under one claim.
//! - The two tools the Compose refresh shells out to are named by tag and digest, so the verify
//!   stage's guarantees are about specific bytes, and each is found, so the check covers them.
//! - Both run on the same shell-less base.
//! - `agent-compose` installs the plugin where the agent's `DEFAULT_PLUGIN_PATH` looks for it:
//!   two hand-kept halves of one fact, either of which moved alone is silent, since the agent then
//!   searches the standard plugin directories and the inherited `PATH`.
//! - The default agent ships no Compose tooling: the opt-in is the image.
//!
//! Each check is a function of the text, with negative controls.

use std::sync::LazyLock;

use regex::Regex;
use repo_meta::dockerfile::{self, Stage};

const AGENT: &str = "deployments/docker/agent.Dockerfile";
const AGENT_COMPOSE: &str = "deployments/docker/agent-compose.Dockerfile";
/// Declares the agent's `compose::probe::DEFAULT_PLUGIN_PATH`.
const PLUGIN_SOURCE: &str = "crates/runhold-agent/src/compose/probe/plugin.rs";

/// The Docker CLI, in the short or the fully qualified form, and the Compose plugin.
static DOCKER_CLI: LazyLock<Regex> = LazyLock::new(|| repo_meta::pattern(r"(^|/)docker:\S+"));
static COMPOSE_BIN: LazyLock<Regex> = LazyLock::new(|| repo_meta::pattern(r"compose-bin:\S+"));
/// Any trace of the Compose tooling in a line.
static TOOLING: LazyLock<Regex> =
    LazyLock::new(|| repo_meta::pattern(r"(^|[\s/])docker:\S+|compose-bin:\S+|cli-plugins"));
static PLUGIN_CONST: LazyLock<Regex> = LazyLock::new(|| {
    repo_meta::pattern(r#"(?m)^pub const DEFAULT_PLUGIN_PATH: &str = "([^"]+)";$"#)
});

fn read(path: &str) -> String {
    meta::repo().read(path)
}

fn stages(path: &str, content: &str) -> Vec<Stage> {
    dockerfile::parse(content).unwrap_or_else(|error| panic!("{path}: {error}"))
}

/// The stage called `name`, its FROM included, one line per instruction; empty without one.
fn stage_lines(stages: &[Stage], name: &str) -> Vec<String> {
    stages
        .iter()
        .filter(|stage| stage.name == name)
        .flat_map(|stage| {
            std::iter::once(format!(
                "FROM --platform={} {}",
                stage.platform, stage.image
            ))
            .chain(
                stage
                    .instructions
                    .iter()
                    .map(|instruction| format!("{} {}", instruction.keyword, instruction.args)),
            )
        })
        .collect()
}

/// The two build stages differ, or one is missing.
fn build_problems(agent: &[Stage], compose: &[Stage]) -> Vec<String> {
    let plain = stage_lines(agent, "build");
    if plain.is_empty() {
        return vec![format!("{AGENT} has no build stage")];
    }
    let with_tools = stage_lines(compose, "build");
    if plain == with_tools {
        return Vec::new();
    }
    vec![format!(
        "the two agent images no longer build the same binary:\n{AGENT}:\n{}\n\n{AGENT_COMPOSE}:\n{}",
        plain.join("\n"),
        with_tools.join("\n")
    )]
}

/// A tool no stage is based on, or a stage on it not pinned by tag and digest.
fn tool_problems(compose: &[Stage]) -> Vec<String> {
    let mut problems = Vec::new();
    for (tool, pattern) in [
        ("the Docker CLI", &*DOCKER_CLI),
        ("the Compose plugin", &*COMPOSE_BIN),
    ] {
        let based: Vec<&Stage> = compose
            .iter()
            .filter(|stage| pattern.is_match(&stage.image))
            .collect();
        if based.is_empty() {
            problems.push(format!(
                "no stage of {AGENT_COMPOSE} is based on {tool}; the digest check covers nothing"
            ));
        }
        for stage in based {
            if !dockerfile::digest_pinned(&stage.image) {
                problems.push(format!(
                    "{tool} is not pinned by tag and digest: {}",
                    stage.image
                ));
            }
        }
    }
    problems
}

/// The base stage's image, or a problem.
fn base_image<'stages>(path: &str, stages: &'stages [Stage]) -> Result<&'stages str, String> {
    dockerfile::stage_named(path, stages, "base")
        .map(|stage| stage.image.as_str())
        .map_err(|problem| problem.to_string())
}

/// The agents run on different bases, or on one with a shell.
fn base_problems(agent: &[Stage], compose: &[Stage]) -> Vec<String> {
    match (base_image(AGENT, agent), base_image(AGENT_COMPOSE, compose)) {
        (Ok(plain), Ok(with_tools)) if plain != with_tools => vec![format!(
            "the agents' bases differ: {AGENT} on {plain}, {AGENT_COMPOSE} on {with_tools}"
        )],
        (Ok(plain), Ok(_)) if dockerfile::repository(plain) != "dhi.io/static" => vec![format!(
            "the agents run on {plain}, want the shell-less dhi.io/static"
        )],
        (Ok(_), Ok(_)) => Vec::new(),
        (plain, with_tools) => [plain.err(), with_tools.err()]
            .into_iter()
            .flatten()
            .collect(),
    }
}

/// What the shipped image runs: the base stage's instructions and the runtime target's.
fn shipped_lines(stages: &[Stage]) -> Vec<String> {
    ["base", "runtime"]
        .iter()
        .flat_map(|name| stage_lines(stages, name).into_iter().skip(1))
        .collect()
}

/// No COPY of the shipped image installs the plugin at `plugin`.
fn plugin_problems(compose: &[Stage], plugin: &str) -> Vec<String> {
    let suffix = format!(" {plugin}");
    let shipped = shipped_lines(compose);
    if shipped
        .iter()
        .any(|line| line.starts_with("COPY ") && line.ends_with(&suffix))
    {
        return Vec::new();
    }
    vec![format!(
        "no COPY of {AGENT_COMPOSE}'s shipped stages installs the Compose plugin at {plugin}, \
         where the agent looks for it:\n{}",
        shipped.join("\n")
    )]
}

/// The agent's default plugin path.
fn plugin_path(source: &str) -> Option<String> {
    PLUGIN_CONST
        .captures(source)
        .map(|captures| captures[1].to_owned())
}

/// Every line of the default agent that names the Compose tooling.
fn tooling_problems(agent: &[Stage]) -> Vec<String> {
    agent
        .iter()
        .flat_map(|stage| {
            std::iter::once(format!("FROM {}", stage.image)).chain(
                stage
                    .instructions
                    .iter()
                    .map(|instruction| format!("{} {}", instruction.keyword, instruction.args)),
            )
        })
        .filter(|line| TOOLING.is_match(line))
        .map(|line| format!("the default agent image {AGENT} names Compose tooling: {line}"))
        .collect()
}

fn assert_no_problems(problems: &[String]) {
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// `text` with its first `from` replaced by `to`; the edit must hit, or the control checks
/// nothing.
fn edit(path: &str, text: &str, from: &str, to: &str) -> String {
    assert!(text.contains(from), "{path} does not contain {from:?}");
    text.replacen(from, to, 1)
}

/// Go: `TestAgentImagesShareTheSameBuild`.
#[test]
fn agent_images_build_the_same_binary() {
    assert_no_problems(&build_problems(
        &stages(AGENT, &read(AGENT)),
        &stages(AGENT_COMPOSE, &read(AGENT_COMPOSE)),
    ));
}

/// Go: `TestAgentComposePinsItsToolsByDigest`.
#[test]
fn compose_tools_are_pinned_by_digest() {
    assert_no_problems(&tool_problems(&stages(AGENT_COMPOSE, &read(AGENT_COMPOSE))));
}

/// Go: `TestAgentComposeRuntimeHasNoShell`.
#[test]
fn agents_run_on_one_shell_less_base() {
    assert_no_problems(&base_problems(
        &stages(AGENT, &read(AGENT)),
        &stages(AGENT_COMPOSE, &read(AGENT_COMPOSE)),
    ));
}

/// Go: `TestAgentComposeInstallsThePluginWhereTheAgentLooksForIt`.
#[test]
fn compose_plugin_sits_where_the_agent_looks() {
    let plugin = plugin_path(&read(PLUGIN_SOURCE)).unwrap_or_else(|| {
        panic!("{PLUGIN_SOURCE} declares no DEFAULT_PLUGIN_PATH; has the constant moved?")
    });
    assert_no_problems(&plugin_problems(
        &stages(AGENT_COMPOSE, &read(AGENT_COMPOSE)),
        &plugin,
    ));
}

/// Go: `TestDefaultAgentShipsNoComposeTooling`.
#[test]
fn default_agent_ships_no_compose_tooling() {
    assert_no_problems(&tooling_problems(&stages(AGENT, &read(AGENT))));
}

/// The controls: a build flag in one agent file alone, a tool by tag alone or written another way,
/// the agents on two bases, the plugin installed elsewhere or the path moved, and a Compose tool
/// in the default agent are each found.
#[test]
fn the_agent_image_controls_fail() {
    let agent_text = read(AGENT);
    let compose_text = read(AGENT_COMPOSE);
    let agent = stages(AGENT, &agent_text);
    let compose = stages(AGENT_COMPOSE, &compose_text);
    let plugin = plugin_path(&read(PLUGIN_SOURCE)).expect("the plugin path");
    assert!(
        build_problems(&agent, &compose).is_empty()
            && base_problems(&agent, &compose).is_empty()
            && tooling_problems(&agent).is_empty(),
        "the baseline"
    );

    let flagged = stages(
        AGENT,
        &edit(
            AGENT,
            &agent_text,
            "WORKDIR /src\n",
            "WORKDIR /src\nENV CARGO_PROFILE_RELEASE_LTO=false\n",
        ),
    );
    assert_eq!(
        build_problems(&flagged, &compose).len(),
        1,
        "a build flag in one file"
    );

    let cli = compose
        .iter()
        .find(|stage| DOCKER_CLI.is_match(&stage.image))
        .map(|stage| stage.image.clone())
        .expect("a Docker CLI stage");
    let (cli_tag, _) = cli.split_once('@').expect("the CLI pinned by digest");
    let unpinned = stages(
        AGENT_COMPOSE,
        &edit(AGENT_COMPOSE, &compose_text, &cli, cli_tag),
    );
    assert_eq!(tool_problems(&unpinned).len(), 1, "the CLI by tag alone");
    let mirrored = stages(
        AGENT_COMPOSE,
        &compose_text.replace("docker.io/docker/compose-bin:", "mirror.example/compose:"),
    );
    assert_eq!(
        tool_problems(&mirrored).len(),
        1,
        "the plugin written another way"
    );

    let other_base = stages(
        AGENT,
        &edit(
            AGENT,
            &agent_text,
            "dhi.io/static:20250419 AS base",
            "dhi.io/static:20250101 AS base",
        ),
    );
    assert_eq!(base_problems(&other_base, &compose).len(), 1, "two bases");

    assert_eq!(
        plugin_problems(&compose, "/usr/libexec/docker/cli-plugins/docker-compose").len(),
        1,
        "the agent looking elsewhere"
    );
    let moved = stages(
        AGENT_COMPOSE,
        &edit(
            AGENT_COMPOSE,
            &compose_text,
            &format!(" {plugin}\n"),
            " /opt/docker-compose\n",
        ),
    );
    assert_eq!(
        plugin_problems(&moved, &plugin).len(),
        1,
        "the plugin installed elsewhere"
    );

    let tooled = stages(
        AGENT,
        &edit(
            AGENT,
            &agent_text,
            "FROM base AS runtime\n",
            &format!("FROM base AS runtime\nCOPY --from=dist /docker-compose {plugin}\n"),
        ),
    );
    assert_eq!(
        tooling_problems(&tooled).len(),
        1,
        "Compose tooling in the default agent"
    );
}
