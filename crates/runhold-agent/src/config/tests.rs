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

use std::path::{Path, PathBuf};

use config_layer::yaml::{self, Booleans};
use config_layer::{Location, Problem, Source};
use jiff::SignedDuration;

use super::{AgentConfig, LoadError, LogFormat, LogLevel, from_tree, load};

pub(super) const FILE: &str = "/etc/runhold/agent.yaml";

/// Loads `text` as the file at [`FILE`], with `environment`.
pub(super) fn load_text(
    text: &str,
    environment: &[(&str, &str)],
) -> Result<AgentConfig, LoadError> {
    let tree = yaml::parse(text, Booleans::GoYamlV3).expect("valid YAML");
    let environment: Vec<(String, String)> = environment
        .iter()
        .map(|&(name, value)| (name.to_owned(), value.to_owned()))
        .collect();
    from_tree(tree, Path::new(FILE), &environment)
}

fn loaded(text: &str) -> AgentConfig {
    load_text(text, &[]).expect("a valid configuration")
}

fn problems(text: &str, environment: &[(&str, &str)]) -> Vec<Problem> {
    match load_text(text, environment) {
        Err(LoadError::Problems(problems)) => problems,
        other => panic!("want problems for {text:?}, got {other:?}"),
    }
}

fn yaml_at(line: u64, column: u64) -> Source {
    Source::Yaml {
        file: PathBuf::from(FILE),
        location: Location { line, column },
    }
}

const fn secs(count: i64) -> SignedDuration {
    SignedDuration::from_secs(count)
}

/// Go: `TestLoadAgent_Defaults`
#[test]
fn load_agent_defaults() {
    let config = load(None, &[]).expect("the defaults are valid");
    assert_eq!(config.controller.url, "ws://localhost:8080");
    assert!(!config.controller.tls.skip_verify);
    assert_eq!(config.controller.tls.ca_file, PathBuf::new());
    assert_eq!(config.data_dir, PathBuf::from("/var/lib/runhold/agent"));
    assert!(config.controller.bootstrap_token.is_empty());
    assert_eq!(config.log.format, LogFormat::Text, "finding 15");
    assert_eq!(config.log.level, LogLevel::Info);
    assert!(config.log.include_time);
}

/// Go: `TestLoadAgent_TLSFromYAML`
#[test]
fn load_agent_tls_from_yaml() {
    let config = loaded(
        "controller:\n  url: \"wss://controller.example.com\"\n  tls:\n    ca_file: \
         \"/etc/runhold/ca.pem\"\n    skip_verify: false\n",
    );
    assert_eq!(config.controller.url, "wss://controller.example.com");
    assert_eq!(
        config.controller.tls.ca_file,
        PathBuf::from("/etc/runhold/ca.pem")
    );
    assert!(!config.controller.tls.skip_verify);
}

/// Go: `TestLoadAgent_TLSSkipVerify`
#[test]
fn load_agent_tls_skip_verify() {
    let config = loaded("controller:\n  tls:\n    skip_verify: true\n");
    assert!(config.controller.tls.skip_verify);
}

/// Go: `TestLoadAgent_ComposeProjects`
#[test]
fn load_agent_compose_projects() {
    let config = loaded(
        "compose_projects:\n  media:\n    project_name: media\n    working_dir: \
         /srv/compose/media\n    config_files: [compose.yaml, compose.prod.yaml]\n    env_files: \
         [.env]\n    profiles: [gpu]\n",
    );
    let project = &config.compose_projects["media"];
    assert_eq!(project.project_name, "media");
    assert_eq!(project.working_dir, PathBuf::from("/srv/compose/media"));
    assert_eq!(project.config_files, ["compose.yaml", "compose.prod.yaml"]);
    assert_eq!(project.env_files, [".env"]);
    assert_eq!(project.profiles, ["gpu"]);
}

/// Go: `TestLoadAgent_DefaultsToNoComposeProjects`
#[test]
fn load_agent_defaults_to_no_compose_projects() {
    assert!(load(None, &[]).expect("valid").compose_projects.is_empty());
}

/// Go: `TestLoadAgent_RejectsUnusableComposeProjects`
#[test]
fn load_agent_rejects_unusable_compose_projects() {
    let head = "compose_projects:\n  media:\n    project_name: media\n    working_dir: /srv/compose/media\n";
    let cases: &[(&str, String, &str, &str)] = &[
        (
            "no project name",
            "compose_projects:\n  media:\n    working_dir: /srv/compose/media\n    config_files: \
             [compose.yaml]\n"
                .to_owned(),
            "compose_projects.media.project_name",
            "invalid compose project: project_name is required",
        ),
        (
            "two entries claiming the same project",
            "compose_projects:\n  a:\n    project_name: media\n    working_dir: /srv/compose/a\n    \
             config_files: [compose.yaml]\n  b:\n    project_name: media\n    working_dir: \
             /srv/compose/b\n    config_files: [compose.yaml]\n"
                .to_owned(),
            "compose_projects.b.project_name",
            "invalid compose project: project_name \"media\" is already declared by \
             compose_projects.a",
        ),
        (
            "a relative working_dir",
            "compose_projects:\n  media:\n    project_name: media\n    working_dir: \
             compose/media\n    config_files: [compose.yaml]\n"
                .to_owned(),
            "compose_projects.media.working_dir",
            "invalid compose project: working_dir \"compose/media\" must be absolute — a relative \
             one resolves against the agent's working directory, which is not a property of the \
             project",
        ),
        (
            "no config files",
            format!("{head}    config_files: []\n"),
            "compose_projects.media.config_files",
            "invalid compose project: config_files must name at least one file",
        ),
        (
            "an absolute config file",
            format!("{head}    config_files: [/etc/compose.yaml]\n"),
            "compose_projects.media.config_files[0]",
            "invalid compose project: config_files entry \"/etc/compose.yaml\" must be relative to \
             working_dir",
        ),
        (
            "an absolute env file",
            format!("{head}    config_files: [compose.yaml]\n    env_files: [/etc/media.env]\n"),
            "compose_projects.media.env_files[0]",
            "invalid compose project: env_files entry \"/etc/media.env\" must be relative to \
             working_dir",
        ),
        (
            "an empty path entry",
            format!("{head}    config_files: [compose.yaml, \"\"]\n"),
            "compose_projects.media.config_files[1]",
            "invalid compose project: config_files contains an empty entry",
        ),
    ];
    for (name, text, path, message) in cases {
        let found = problems(text, &[]);
        assert_eq!(found.len(), 1, "{name}: {found:?}");
        assert_eq!(found[0].path, *path, "{name}");
        assert_eq!(found[0].message, *message, "{name}");
    }
}

/// A missing field is reported at the entry that should hold it, a written one at its own value.
#[test]
fn a_project_problem_names_where_the_entry_is() {
    let found = problems(
        "compose_projects:\n  media:\n    working_dir: compose\n    config_files: [compose.yaml]\n",
        &[],
    );
    let sources: Vec<(&str, &Source)> = found
        .iter()
        .map(|problem| (problem.path.as_str(), &problem.source))
        .collect();
    assert_eq!(
        sources,
        [
            ("compose_projects.media.project_name", &yaml_at(3, 5)),
            ("compose_projects.media.working_dir", &yaml_at(3, 18)),
        ]
    );
}

/// Go stopped at the first problem; every one is reported (difference 5).
#[test]
fn every_problem_is_reported() {
    let found = problems(
        "controller:\n  heartbeat_interval: 1s\ntelemetry:\n  disk_interval: 10s\n  \
         volume_interval: -1h\nlog:\n  format: plain\n",
        &[("RUNHOLD_PPROF_ADDR", "127.0.0.1:6060")],
    );
    let found: Vec<String> = found.iter().map(ToString::to_string).collect();
    assert_eq!(
        found,
        [
            format!("controller.heartbeat_interval: \"1s\": must be at least 5s ({FILE}:2:23)"),
            format!(
                "log.format: the plain format is not supported: use text or json ({FILE}:7:11)"
            ),
            "pprof_addr: unknown key (environment variable RUNHOLD_PPROF_ADDR)".to_owned(),
            format!(
                "telemetry.disk_interval: \"10s\": must be 0 (disabled) or at least 1m ({FILE}:4:18)"
            ),
            format!(
                "telemetry.volume_interval: invalid telemetry.volume_interval \"1h ago\": must be 0 \
                 (disabled) or positive ({FILE}:5:20)"
            ),
        ]
    );
}

/// Go: `TestLoadAgent_HeartbeatIntervalDefault`
#[test]
fn load_agent_heartbeat_interval_default() {
    let config = load(None, &[]).expect("valid");
    assert_eq!(config.controller.heartbeat_interval, secs(30));
}

/// Go: `TestLoadAgent_HeartbeatIntervalFromYAML`
#[test]
fn load_agent_heartbeat_interval_from_yaml() {
    let config = loaded("controller:\n  heartbeat_interval: 15s\n");
    assert_eq!(config.controller.heartbeat_interval, secs(15));
}

/// Go: `TestLoadAgent_HeartbeatIntervalBelowFloorRejected`
#[test]
fn load_agent_heartbeat_interval_below_floor_rejected() {
    let found = problems("controller:\n  heartbeat_interval: 1s\n", &[]);
    assert_eq!(found[0].path, "controller.heartbeat_interval");
}

/// Go: `TestLoadAgent_DiskIntervalDefault`
#[test]
fn load_agent_disk_interval_default() {
    assert_eq!(
        load(None, &[]).expect("valid").telemetry.disk_interval,
        secs(600)
    );
}

/// Go: `TestLoadAgent_DiskIntervalZeroDisables`
#[test]
fn load_agent_disk_interval_zero_disables() {
    let config = loaded("telemetry:\n  disk_interval: 0\n");
    assert_eq!(config.telemetry.disk_interval, SignedDuration::ZERO);
}

/// Go: `TestLoadAgent_DiskIntervalBelowFloorRejected`
#[test]
fn load_agent_disk_interval_below_floor_rejected() {
    let found = problems("telemetry:\n  disk_interval: 10s\n", &[]);
    assert_eq!(found[0].path, "telemetry.disk_interval");
}

/// Go: `TestLoadAgent_VolumeIntervalDefault`
#[test]
fn load_agent_volume_interval_default() {
    let config = load(None, &[]).expect("valid");
    assert_eq!(config.telemetry.volume_interval, secs(6 * 3600));
}

/// Go: `TestLoadAgent_VolumeInterval`
#[test]
fn load_agent_volume_interval() {
    let cases: &[(&str, &str, Option<SignedDuration>)] = &[
        (
            "zero disables the estimate",
            "  volume_interval: 0\n",
            Some(SignedDuration::ZERO),
        ),
        (
            "equal to disk_interval",
            "  disk_interval: 10m\n  volume_interval: 10m\n",
            Some(secs(600)),
        ),
        (
            "below disk_interval is refused",
            "  disk_interval: 10m\n  volume_interval: 5m\n",
            None,
        ),
        (
            "negative with disk sampling on is refused",
            "  disk_interval: 10m\n  volume_interval: -1h\n",
            None,
        ),
        (
            "negative with disk sampling off is refused",
            "  disk_interval: 0\n  volume_interval: -1h\n",
            None,
        ),
        (
            "any positive value with disk sampling off",
            "  disk_interval: 0\n  volume_interval: 1m\n",
            Some(secs(60)),
        ),
    ];
    for (name, text, want) in cases {
        let text = format!("telemetry:\n{text}");
        if let Some(want) = want {
            assert_eq!(loaded(&text).telemetry.volume_interval, *want, "{name}");
        } else {
            let found = problems(&text, &[]);
            assert_eq!(found.len(), 1, "{name}: {found:?}");
            assert!(
                found[0].message.contains("telemetry.volume_interval"),
                "{name}: {found:?}"
            );
        }
    }
}

/// Go: `TestLoadAgent_EnvComposeProjectKeyKeepsItsCase`
#[test]
fn load_agent_env_compose_project_key_keeps_its_case() {
    let config = load_text(
        "",
        &[
            (
                "RUNHOLD_COMPOSE_PROJECTS__MediaStack__PROJECT_NAME",
                "media",
            ),
            (
                "RUNHOLD_COMPOSE_PROJECTS__MediaStack__WORKING_DIR",
                "/srv/media",
            ),
            (
                "RUNHOLD_COMPOSE_PROJECTS__MediaStack__CONFIG_FILES",
                "compose.yaml",
            ),
        ],
    )
    .expect("valid");
    assert_eq!(
        config.compose_projects.len(),
        1,
        "{:?}",
        config.compose_projects
    );
    let project = &config.compose_projects["MediaStack"];
    assert_eq!(project.project_name, "media");
    assert_eq!(project.working_dir, PathBuf::from("/srv/media"));
    assert_eq!(project.config_files, ["compose.yaml"], "one item, lifted");
}

/// Every unknown key and variable is a problem (difference 13), but the fixed non-config list.
#[test]
fn unknown_keys_and_variables_are_problems() {
    let found = problems(
        "controller:\n  urll: x\n  tls:\n    verify: true\ncompose_projects:\n  m:\n    \
         project_name: m\n    working_dir: /m\n    config_files: [c.yaml]\n    profile: [a]\n\
         extra: 1\n",
        &[
            ("RUNHOLD_DEBUG_ENDPOINTS", "1"),
            ("RUNHOLD_CONTROLLER__URLL", "x"),
            ("RUNHOLD_CONTROLLER", "x"),
            ("OTHER_VARIABLE", "x"),
        ],
    );
    let paths: Vec<&str> = found.iter().map(|problem| problem.path.as_str()).collect();
    assert_eq!(
        paths,
        [
            "compose_projects.m.profile",
            "controller",
            "controller.tls.verify",
            "controller.urll",
            "controller.urll",
            "extra",
        ]
    );
    assert!(found.iter().all(|problem| problem.message == "unknown key"));
}

/// A `null` is the type's zero value, as Go's koanf and mapstructure leave it; a `null` section
/// zeroes every field below it, defaults included.
#[test]
fn a_null_is_the_zero_value() {
    let config = loaded(
        "data_dir:\nlog:\n  include_time: ~\ncontroller:\n  heartbeat_interval: 5s\n  tls:\n",
    );
    assert_eq!(config.data_dir, PathBuf::new());
    assert!(!config.log.include_time);
    assert_eq!(config.controller.url, "ws://localhost:8080");

    let found = problems("controller:\n", &[]);
    assert_eq!(found.len(), 1, "{found:?}");
    assert_eq!(found[0].path, "controller.heartbeat_interval");
    assert_eq!(found[0].message, "\"0s\": must be at least 5s");
    assert_eq!(found[0].source, yaml_at(1, 11));
}

/// Go's `newHandler` and `parseLevel`, in any case; `plain` is the one refusal (difference 1).
#[test]
fn log_format_and_level_read_as_go_does() {
    for (text, format) in [
        ("json", LogFormat::Json),
        ("JSON", LogFormat::Json),
        ("text", LogFormat::Text),
        ("xml", LogFormat::Text),
        ("", LogFormat::Text),
    ] {
        let config = loaded(&format!("log:\n  format: \"{text}\"\n"));
        assert_eq!(config.log.format, format, "{text}");
    }
    for text in ["plain", "PLAIN"] {
        let found = problems(&format!("log:\n  format: {text}\n"), &[]);
        assert_eq!(found[0].path, "log.format", "{text}");
    }
    for (text, level) in [
        ("debug", LogLevel::Debug),
        ("INFO", LogLevel::Info),
        ("warn", LogLevel::Warn),
        ("Warning", LogLevel::Warn),
        ("error", LogLevel::Error),
        ("fatal", LogLevel::Error),
        ("panic", LogLevel::Error),
        ("verbose", LogLevel::Info),
    ] {
        let config = loaded(&format!("log:\n  level: {text}\n"));
        assert_eq!(config.log.level, level, "{text}");
    }
}

/// The environment overrides the file, key by key.
#[test]
fn the_environment_overrides_the_file() {
    let config = load_text(
        "controller:\n  url: ws://file:8080\n  heartbeat_interval: 10s\n",
        &[
            ("RUNHOLD_CONTROLLER__URL", "wss://env:8443"),
            ("RUNHOLD_CONTROLLER__TLS__SKIP_VERIFY", "1"),
            ("RUNHOLD_DATA_DIR", "/data"),
        ],
    )
    .expect("valid");
    assert_eq!(config.controller.url, "wss://env:8443");
    assert_eq!(config.controller.heartbeat_interval, secs(10));
    assert!(config.controller.tls.skip_verify);
    assert_eq!(config.data_dir, PathBuf::from("/data"));
}

/// A missing file given with `--config` is an error, never a fall-back to the defaults.
#[test]
fn a_missing_config_file_is_an_error() {
    let error = load(Some(Path::new("/nonexistent/agent.yaml")), &[]).expect_err("refused");
    assert!(matches!(error, LoadError::File(_)), "{error:?}");
}

/// The bootstrap token never shows in a `Debug` of the configuration.
#[test]
fn the_bootstrap_token_is_not_shown() {
    let config = loaded("controller:\n  bootstrap_token: s3cr3t-token\n");
    assert_eq!(config.controller.bootstrap_token.expose(), "s3cr3t-token");
    let shown = format!("{config:?}");
    assert!(!shown.contains("s3cr3t"), "{shown}");
}
