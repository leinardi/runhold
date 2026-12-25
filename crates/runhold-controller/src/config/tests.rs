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

use std::fmt::Write as _;
use std::path::{Path, PathBuf};

use config_layer::yaml;
use config_layer::{Location, Problem, Source};

use super::{AuthMode, ControllerConfig, LoadError, LogFormat, LogLevel, from_tree, load};

pub(super) const FILE: &str = "/etc/runhold/controller.yaml";

/// A minimal auth section that passes validation (Go's `validAuthYAML`): `local_admin` rather
/// than `none`, so it adds no warning of its own.
pub(super) const VALID_AUTH: &str = "auth:\n  mode: local_admin\n  local_admin:\n    \
                                     password_file: /run/secrets/runhold_admin_password\n";

/// Loads `text` as the file at [`FILE`], with `environment`.
pub(super) fn load_text(
    text: &str,
    environment: &[(&str, &str)],
) -> Result<ControllerConfig, LoadError> {
    let tree = yaml::parse(text).expect("valid YAML");
    let environment: Vec<(String, String)> = environment
        .iter()
        .map(|&(name, value)| (name.to_owned(), value.to_owned()))
        .collect();
    from_tree(tree, Path::new(FILE), &environment)
}

/// Loads [`VALID_AUTH`] followed by `text` (Go's `writeControllerConfig`), which must be valid.
pub(super) fn loaded(text: &str) -> ControllerConfig {
    loaded_with(text, &[])
}

/// [`loaded`] with `environment`.
pub(super) fn loaded_with(text: &str, environment: &[(&str, &str)]) -> ControllerConfig {
    load_text(&format!("{VALID_AUTH}{text}"), environment)
        .unwrap_or_else(|error| panic!("want a valid configuration for {text:?}, got {error}"))
}

/// The problems of `text` loaded as written, with no auth section added (Go's `loadYAML`).
pub(super) fn problems(text: &str, environment: &[(&str, &str)]) -> Vec<Problem> {
    match load_text(text, environment) {
        Err(LoadError::Problems(problems)) => problems,
        other => panic!("want problems for {text:?}, got {other:?}"),
    }
}

/// The problems of [`VALID_AUTH`] followed by `text` (Go's `assertLoadRejects`).
pub(super) fn refused(text: &str) -> Vec<Problem> {
    problems(&format!("{VALID_AUTH}{text}"), &[])
}

/// The paths of `problems`.
pub(super) fn paths(problems: &[Problem]) -> Vec<&str> {
    problems
        .iter()
        .map(|problem| problem.path.as_str())
        .collect()
}

pub(super) fn yaml_at(line: u64, column: u64) -> Source {
    Source::Yaml {
        file: PathBuf::from(FILE),
        location: Location { line, column },
    }
}

/// Go: `TestLoad_AuthModeEmptyIsRejected`
#[test]
fn load_auth_mode_empty_is_rejected() {
    let found = problems("server:\n  addr: \":8080\"\n", &[]);
    assert_eq!(paths(&found), ["auth.mode"]);
    assert!(
        found[0].message.starts_with("must be set"),
        "{}",
        found[0].message
    );
    assert_eq!(found[0].source, Source::Missing, "a required key not set");
}

/// Go: `TestLoad_AuthModeUnknownIsRejected`
#[test]
fn load_auth_mode_unknown_is_rejected() {
    let found = problems("auth:\n  mode: oidc\n", &[]);
    assert_eq!(paths(&found), ["auth.mode"]);
    assert_eq!(
        found[0].message,
        "\"oidc\": must be one of none, reverse_proxy, local_admin, api_tokens"
    );
    assert_eq!(found[0].source, yaml_at(2, 9));
}

/// Go: `TestLoad_AuthModeNoneIsAcceptedWithWarning`
#[test]
fn load_auth_mode_none_is_accepted_with_warning() {
    let config = load_text("auth:\n  mode: none\n", &[]).expect("valid");
    assert_eq!(config.auth.mode, AuthMode::None);
    let warnings = config.warnings();
    assert_eq!(warnings.len(), 1, "{warnings:?}");
    assert!(warnings[0].contains("auth.mode is none"), "{warnings:?}");
}

/// Go: `TestLoad_MissingConfigFileIsAnError`
#[test]
fn load_missing_config_file_is_an_error() {
    let directory = tempfile::tempdir().expect("a temporary directory");
    let missing = directory.path().join("does-not-exist.yaml");
    let error = load(Some(&missing), &[]).expect_err("refused");
    assert!(
        matches!(error, LoadError::File(yaml::FileError::NotFound { .. })),
        "{error:?}"
    );
}

/// Go: `TestLoad_EmptyPathNeedsAuthModeFromEnv`
#[test]
fn load_empty_path_needs_auth_mode_from_env() {
    let environment = [("RUNHOLD_AUTH__MODE".to_owned(), String::new())];
    let error = load(None, &environment).expect_err("an empty mode");
    assert!(matches!(error, LoadError::Problems(_)), "{error:?}");

    let environment = [("RUNHOLD_AUTH__MODE".to_owned(), "none".to_owned())];
    let config = load(None, &environment).expect("the mode from the environment");
    assert_eq!(config.auth.mode, AuthMode::None);
}

/// Go: `TestLoad_TrustedProxiesFromEnv`
#[test]
fn load_trusted_proxies_from_env() {
    let config = load_text(
        "",
        &[
            ("RUNHOLD_AUTH__MODE", "none"),
            ("RUNHOLD_SERVER__TRUSTED_PROXIES", "10.0.0.0/24,fd00::/64"),
        ],
    )
    .expect("valid");
    assert_eq!(config.server.trusted_proxies, ["10.0.0.0/24", "fd00::/64"]);
    assert_eq!(config.server.trusted_proxy_prefixes().len(), 2);
}

/// Go: `TestLoad_EnvMapKeysKeepTheirCase`
#[test]
fn load_env_map_keys_keep_their_case() {
    let config = load_text(
        "",
        &[
            ("RUNHOLD_AUTH__MODE", "reverse_proxy"),
            ("RUNHOLD_SERVER__TRUSTED_PROXIES", "10.0.0.0/8"),
            ("RUNHOLD_AUTH__REVERSE_PROXY__ROLE_MAP__Alice", "admin"),
            (
                "RUNHOLD_MAINTENANCE__DIGEST_REFRESH__TARGETS__SWARM_SERVICES__INCLUDE_LABELS__Com_Example_Tier",
                "Gold",
            ),
            (
                "RUNHOLD_MAINTENANCE__PRUNE__TARGETS__EXCLUDE_LABELS__Node_Class",
                "edge",
            ),
        ],
    )
    .expect("valid");
    let role_map = &config.auth.reverse_proxy.role_map;
    assert_eq!(role_map.get("Alice").map(String::as_str), Some("admin"));
    assert!(!role_map.contains_key("alice"), "{role_map:?}");
    let include = &config
        .maintenance
        .digest_refresh
        .targets
        .swarm_services
        .include_labels;
    assert_eq!(
        include.get("Com_Example_Tier").map(String::as_str),
        Some("Gold")
    );
    let exclude = &config.maintenance.prune.targets.exclude_labels;
    assert_eq!(exclude.get("Node_Class").map(String::as_str), Some("edge"));
}

/// Go: `TestLoad_AuthModeRequiredFields`
#[test]
fn load_auth_mode_required_fields() {
    let cases: &[(&str, &str, &str, &str)] = &[
        (
            "local admin without password file",
            "auth:\n  mode: local_admin\n",
            "auth.local_admin.password_file",
            "required",
        ),
        (
            "api tokens without tokens",
            "auth:\n  mode: api_tokens\n",
            "auth.api_tokens",
            "at least one token",
        ),
        (
            "api token without name",
            "auth:\n  mode: api_tokens\n  api_tokens:\n    - role: admin\n      token_file: \
             /run/secrets/t\n",
            "auth.api_tokens[0].name",
            "must not be empty",
        ),
        (
            "api token without token file",
            "auth:\n  mode: api_tokens\n  api_tokens:\n    - name: ci\n      role: admin\n",
            "auth.api_tokens[0].token_file",
            "must not be empty",
        ),
        (
            "api token with unknown role",
            "auth:\n  mode: api_tokens\n  api_tokens:\n    - name: ci\n      role: owner\n      \
             token_file: /run/secrets/t\n",
            "auth.api_tokens[0].role",
            "\"owner\": must be viewer or admin",
        ),
        (
            "api tokens with one name",
            "auth:\n  mode: api_tokens\n  api_tokens:\n    - name: ci\n      role: admin\n      \
             token_file: /run/secrets/a\n    - name: ci\n      role: viewer\n      token_file: \
             /run/secrets/b\n",
            "auth.api_tokens[1].name",
            "\"ci\": duplicate name",
        ),
        (
            "api tokens with one path under two roles",
            "auth:\n  mode: api_tokens\n  api_tokens:\n    - name: ops\n      role: admin\n      \
             token_file: /run/secrets/t\n    - name: ci\n      role: viewer\n      token_file: \
             /run/secrets/t\n",
            "auth.api_tokens[1].token_file",
            "\"/run/secrets/t\": the token file of auth.api_tokens[0]",
        ),
        (
            "api tokens with a ./ spelling of one path under two roles",
            "auth:\n  mode: api_tokens\n  api_tokens:\n    - name: ops\n      role: admin\n      \
             token_file: /run/secrets/t\n    - name: ci\n      role: viewer\n      token_file: \
             /run/secrets/./t\n",
            "auth.api_tokens[1].token_file",
            "\"/run/secrets/./t\": the token file of auth.api_tokens[0]",
        ),
        (
            "reverse proxy role map with unknown role",
            "server:\n  trusted_proxies: [10.0.0.0/24]\nauth:\n  mode: reverse_proxy\n  \
             reverse_proxy:\n    role_map:\n      alice: superuser\n",
            "auth.reverse_proxy.role_map.alice",
            "\"superuser\": must be viewer or admin",
        ),
        (
            "reverse proxy without trusted proxies",
            "auth:\n  mode: reverse_proxy\n",
            "server.trusted_proxies",
            "required when auth.mode is reverse_proxy",
        ),
        (
            "trusted proxy not a CIDR",
            "server:\n  trusted_proxies: [10.0.0.1]\nauth:\n  mode: none\n",
            "server.trusted_proxies[0]",
            "\"10.0.0.1\": must be a CIDR network",
        ),
    ];
    for (name, text, path, message) in cases {
        let found = problems(text, &[]);
        assert_eq!(paths(&found), [*path], "{name}: {found:?}");
        assert!(
            found[0].message.starts_with(message),
            "{name}: {}",
            found[0].message
        );
    }
}

/// Go: `TestLoad_AuthModeValidConfigs`
#[test]
fn load_auth_mode_valid_configs() {
    for text in [
        "server:\n  trusted_proxies: [10.0.0.0/24]\nauth:\n  mode: reverse_proxy\n  \
         reverse_proxy:\n    role_map:\n      alice: admin\n      bob: viewer\n",
        VALID_AUTH,
        "auth:\n  mode: api_tokens\n  api_tokens:\n    - name: ci\n      role: viewer\n      \
         token_file: /run/secrets/t\n",
        // One file under one role with two names (difference 39 covers two roles only).
        "auth:\n  mode: api_tokens\n  api_tokens:\n    - name: ci\n      role: viewer\n      \
         token_file: /run/secrets/t\n    - name: ci-2\n      role: viewer\n      token_file: \
         /run/secrets/t\n",
    ] {
        if let Err(error) = load_text(text, &[]) {
            panic!("{text:?}: {error}");
        }
    }
}

/// Two entries with one name, and one token file under two roles, are each reported at the
/// later entry's span, naming the earlier entry, one line per clash; a `./` spelling of one path
/// is the same file (difference 39).
#[test]
fn load_api_tokens_refuses_ambiguous_entries() {
    let tokens = |entries: &[(&str, &str, &str)]| {
        entries.iter().fold(
            "auth:\n  mode: api_tokens\n  api_tokens:\n".to_owned(),
            |mut text, (name, role, file)| {
                let _ = write!(
                    text,
                    "    - name: {name}\n      role: {role}\n      token_file: {file}\n"
                );
                text
            },
        )
    };
    let cases: [(&str, String, &str, &str, Source); 3] = [
        (
            "same name",
            tokens(&[
                ("ci", "admin", "/run/secrets/a"),
                ("ci", "viewer", "/run/secrets/b"),
            ]),
            "auth.api_tokens[1].name",
            "\"ci\": duplicate name; auth.api_tokens[0] has the same name",
            yaml_at(7, 13),
        ),
        (
            "same path under two roles",
            tokens(&[
                ("ops", "admin", "/run/secrets/t"),
                ("ci", "viewer", "/run/secrets/t"),
            ]),
            "auth.api_tokens[1].token_file",
            "\"/run/secrets/t\": the token file of auth.api_tokens[0] (\"ops\", role admin) under \
             role viewer; one token file holds one role",
            yaml_at(9, 19),
        ),
        (
            "a ./ spelling of one path",
            tokens(&[
                ("ops", "admin", "secrets/t"),
                ("ci", "viewer", "./secrets//t"),
            ]),
            "auth.api_tokens[1].token_file",
            "\"./secrets//t\": the token file of auth.api_tokens[0] (\"ops\", role admin) under \
             role viewer; one token file holds one role",
            yaml_at(9, 19),
        ),
    ];
    for (name, text, path, message, source) in cases {
        let found = problems(&text, &[]);
        assert_eq!(paths(&found), [path], "{name}: {found:?}");
        assert_eq!(found[0].message, message, "{name}");
        assert_eq!(found[0].source, source, "{name}");
    }

    let both = problems(
        &tokens(&[
            ("ci", "admin", "/run/secrets/t"),
            ("ci", "viewer", "/run/secrets/t"),
        ]),
        &[],
    );
    assert_eq!(
        paths(&both),
        ["auth.api_tokens[1].name", "auth.api_tokens[1].token_file"],
        "one line per clash: {both:?}"
    );
}

/// A role is checked in its own mode only, as Go's `validateAuth` checks it.
#[test]
fn a_role_is_checked_in_its_own_mode_only() {
    let config = load_text(
        "auth:\n  mode: none\n  reverse_proxy:\n    role_map:\n      alice: superuser\n  \
         api_tokens:\n    - name: ci\n      role: owner\n",
        &[],
    )
    .expect("valid in mode none");
    assert_eq!(config.auth.reverse_proxy.role_map["alice"], "superuser");
    assert_eq!(config.auth.api_tokens[0].role, "owner");
}

/// A mapping where a list of sections is expected is its one entry, from the file or the
/// environment, as mapstructure's weak decode lifts it; an indexed variable is an unknown key.
#[test]
fn a_mapping_is_a_list_of_one() {
    let lifted = load_text(
        "auth:\n  mode: api_tokens\n  api_tokens:\n    name: ci\n    role: admin\n    \
         token_file: /f\n",
        &[],
    )
    .expect("valid");
    assert_eq!(lifted.auth.api_tokens.len(), 1);
    assert_eq!(lifted.auth.api_tokens[0].name, "ci");

    let from_environment = load_text(
        "",
        &[
            ("RUNHOLD_AUTH__MODE", "api_tokens"),
            ("RUNHOLD_AUTH__API_TOKENS__NAME", "ci"),
            ("RUNHOLD_AUTH__API_TOKENS__ROLE", "admin"),
            ("RUNHOLD_AUTH__API_TOKENS__TOKEN_FILE", "/t"),
        ],
    )
    .expect("valid");
    assert_eq!(
        from_environment.auth.api_tokens[0].token_file,
        PathBuf::from("/t")
    );

    let indexed = problems(
        "",
        &[
            ("RUNHOLD_AUTH__MODE", "api_tokens"),
            ("RUNHOLD_AUTH__API_TOKENS__0__NAME", "ci"),
        ],
    );
    assert!(
        paths(&indexed).contains(&"auth.api_tokens.0.name"),
        "{indexed:?}"
    );

    let scalar = problems("auth:\n  mode: api_tokens\n  api_tokens:\n    - x\n", &[]);
    assert_eq!(scalar[1].path, "auth.api_tokens[0]", "{scalar:?}");
    assert_eq!(scalar[1].message, "expected a map, got text");
}

/// Go stopped at the first problem; every one is reported (difference 5), sorted by path.
#[test]
fn every_problem_is_reported() {
    let found = problems(
        "log:\n  format: plain\nagents:\n  ping_interval: 1s\nterminal:\n  max_sessions: 0\n",
        &[("RUNHOLD_PPROF_ADDR", "127.0.0.1:6060")],
    );
    let found: Vec<String> = found.iter().map(ToString::to_string).collect();
    assert_eq!(
        found,
        [
            format!("agents.ping_interval: \"1s\": must be at least 5s ({FILE}:4:18)"),
            "auth.mode: must be set to one of none, reverse_proxy, local_admin, api_tokens (none \
             disables authentication and is for local development only) (not set)"
                .to_owned(),
            format!(
                "log.format: the plain format is not supported: use text or json ({FILE}:2:11)"
            ),
            "pprof_addr: unknown key (environment variable RUNHOLD_PPROF_ADDR)".to_owned(),
            format!(
                "terminal.max_sessions: 0: must be greater than 0 (use terminal.enabled: false to \
                 disable terminals) ({FILE}:6:17)"
            ),
        ]
    );
}

/// Every unknown key and variable is a problem (difference 13), but the fixed non-config list and
/// the variables a registry's `*_env` key names (finding 11).
#[test]
fn unknown_keys_and_variables_are_problems() {
    let found = problems(
        &format!(
            "{VALID_AUTH}server:\n  public_url: x\nregistries:\n  - host: \
             ghcr.io\n    auth:\n      type: env\n      username_env: RUNHOLD_REGISTRY_USER\n      \
             password_env: RUNHOLD_REGISTRY_PASS\n      token: x\nextra: 1\n"
        ),
        &[
            ("RUNHOLD_DEBUG_ENDPOINTS", "1"),
            ("RUNHOLD_REGISTRY_USER", "bot"),
            ("RUNHOLD_REGISTRY_PASS", "s3cr3t"),
            ("RUNHOLD_SERVER__ADDRESS", "x"),
            ("RUNHOLD_SERVER", "x"),
            ("RUNHOLD_COMPOSE_PROJECTS__Media__PROJECT_NAME", "x"),
            ("OTHER_VARIABLE", "x"),
        ],
    );
    assert_eq!(
        paths(&found),
        [
            "compose_projects.Media.project_name",
            "extra",
            "registries[0].auth.token",
            "server",
            "server.address",
            "server.public_url",
        ]
    );
    assert!(found.iter().all(|problem| problem.message == "unknown key"));
}

/// A `null` is the type's zero value, as Go's koanf and mapstructure leave it; a `null` section
/// zeroes every field below it, defaults included.
#[test]
fn a_null_is_the_zero_value() {
    let config = loaded(
        "db:\n  path:\nlog:\n  include_time: ~\nterminal:\n  enabled: false\n  default_shells:\n",
    );
    assert_eq!(config.db.path, PathBuf::new());
    assert!(!config.log.include_time);
    assert!(config.terminal.default_shells.is_empty());

    let found = refused("terminal:\n");
    assert_eq!(
        paths(&found),
        [
            "terminal.max_sessions",
            "terminal.max_sessions_per_agent",
            "terminal.max_sessions_per_owner",
        ]
    );
    assert_eq!(
        found[0].source,
        yaml_at(5, 9),
        "the null section's own span"
    );
}

/// Go's `newHandler` and `parseLevel`, in any case; `plain` is the one refusal (difference 1).
#[test]
fn log_format_and_level_read_as_go_does() {
    assert_eq!(loaded("").log.format, LogFormat::Text, "finding 15");
    for (text, format) in [
        ("json", LogFormat::Json),
        ("JSON", LogFormat::Json),
        ("text", LogFormat::Text),
        ("xml", LogFormat::Text),
    ] {
        let config = loaded(&format!("log:\n  format: \"{text}\"\n"));
        assert_eq!(config.log.format, format, "{text}");
    }
    let found = refused("log:\n  format: PLAIN\n");
    assert_eq!(paths(&found), ["log.format"]);
    for (text, level) in [
        ("debug", LogLevel::Debug),
        ("Warning", LogLevel::Warn),
        ("fatal", LogLevel::Error),
        ("verbose", LogLevel::Info),
    ] {
        assert_eq!(loaded(&format!("log:\n  level: {text}\n")).log.level, level);
    }
}

/// The environment overrides the file, key by key; a map merges, a list is replaced whole.
#[test]
fn the_environment_overrides_the_file() {
    let config = loaded_with(
        "server:\n  addr: \":9000\"\n  shutdown_timeout: 10\n  trusted_proxies: [10.0.0.0/8]\n\
         maintenance:\n  prune:\n    targets:\n      include_labels:\n        a: x\n",
        &[
            ("RUNHOLD_SERVER__ADDR", ":7000"),
            ("RUNHOLD_SERVER__TRUSTED_PROXIES", "fd00::/64"),
            (
                "RUNHOLD_MAINTENANCE__PRUNE__TARGETS__INCLUDE_LABELS__b",
                "y",
            ),
            ("RUNHOLD_TERMINAL__ENABLED", "f"),
        ],
    );
    assert_eq!(config.server.addr, ":7000");
    assert_eq!(config.server.shutdown_timeout, 10);
    assert_eq!(config.server.trusted_proxies, ["fd00::/64"]);
    assert_eq!(config.maintenance.prune.targets.include_labels.len(), 2);
    assert!(!config.terminal.enabled, "strconv.ParseBool's spelling");
}

/// No secret shows in a `Debug` of the configuration.
#[test]
fn secrets_are_not_shown() {
    let config = load_text(
        "auth:\n  mode: none\n  bootstrap_token: s3cr3t-token\nregistries:\n  - host: ghcr.io\n    \
         auth:\n      password: s3cr3t-password\n",
        &[],
    )
    .expect("valid: the registry store refuses an inline password, not the loader");
    assert_eq!(config.auth.bootstrap_token.expose(), "s3cr3t-token");
    let shown = format!("{config:?}");
    assert!(!shown.contains("s3cr3t"), "{shown}");
}

/// `Default` is Go's defaults, but for `log.format` (finding 15) and a mode that fails closed.
#[test]
fn the_default_is_the_loaded_defaults() {
    let mut config = loaded("");
    config.auth.local_admin.password_file = PathBuf::new();
    assert_eq!(config, ControllerConfig::default());
}

/// A map key set from the environment cannot hold a dot: koanf nests it, and Go then refuses the
/// map it made where text is expected. In the file, the key is kept whole, as in Go.
#[test]
fn an_environment_map_key_cannot_hold_a_dot() {
    let found = problems(
        &format!(
            "{VALID_AUTH}maintenance:\n  prune:\n    targets:\n      include_labels:\n        a.b: x\n"
        ),
        &[(
            "RUNHOLD_MAINTENANCE__PRUNE__TARGETS__INCLUDE_LABELS__com.example.tier",
            "x",
        )],
    );
    assert_eq!(
        paths(&found),
        ["maintenance.prune.targets.include_labels.com.example.tier"]
    );
    assert_eq!(
        found[0].source,
        Source::Environment {
            variable: "RUNHOLD_MAINTENANCE__PRUNE__TARGETS__INCLUDE_LABELS__com.example.tier"
                .to_owned()
        }
    );
}

/// A decimal with a leading zero is text (difference 14): an integer key refuses it, and a text key
/// keeps it as written.
#[test]
fn a_decimal_with_a_leading_zero_is_text() {
    let found = refused("server:\n  shutdown_timeout: 08\n");
    assert_eq!(paths(&found), ["server.shutdown_timeout"]);
    let config =
        loaded("maintenance:\n  prune:\n    targets:\n      include_labels:\n        a: 08\n");
    assert_eq!(config.maintenance.prune.targets.include_labels["a"], "08");
}
