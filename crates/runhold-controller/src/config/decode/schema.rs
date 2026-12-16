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

//! The controller's keys (`internal/config/types.go`), read section by section over Go's
//! defaults (`defaults.go`). A key Go's defaults do not name starts at its zero value.

use std::path::{Path, PathBuf};

use config_layer::{Map, Problems};

use super::keys::keys;
use super::{Decoded, Parent, Walker};
use crate::config::sections::{
    ApiToken, AuditSink, AuditSinkKind, Email, Registry, RegistryAuth, Retention, Route,
    RouteMatch, Secret, TargetSelector, TokenChannel,
};
use crate::config::{AuthMode, ControllerConfig, LogFormat, LogLevel};

/// Reads `tree` over the defaults, pushing a problem for each key that does not read; such a key
/// keeps its default and no rule is checked on it.
pub(in crate::config) fn decode(tree: &Map, file: &Path, problems: &mut Problems) -> Decoded {
    let mut walker = Walker::new(file, problems);
    let mut config = ControllerConfig::default();
    walker.unknown_keys(tree, "", &keys(""));
    let root = Parent::Map(tree);
    server(&mut walker, root, &mut config);
    log(&mut walker, root, &mut config);
    let db = walker.section(root, "db", &keys("db"));
    let path = walker.text(db, "db.path", "runhold.db");
    config.db.path = PathBuf::from(path);
    auth(&mut walker, root, &mut config);
    image(&mut walker, root, &mut config);
    let agents = walker.section(root, "agents", &keys("agents"));
    let defaults = &mut config.agents;
    defaults.ping_interval =
        walker.duration(agents, "agents.ping_interval", defaults.ping_interval);
    defaults.ping_timeout = walker.duration(agents, "agents.ping_timeout", defaults.ping_timeout);
    telemetry(&mut walker, root, &mut config);
    terminal(&mut walker, root, &mut config);
    maintenance(&mut walker, root, &mut config);
    retentions(&mut walker, root, &mut config);
    metrics(&mut walker, root, &mut config);
    notifications(&mut walker, root, &mut config);
    config.audit.sinks = audit_sinks(&mut walker, root);
    config.registries = registries(&mut walker, root);
    walker.finish(config)
}

fn server(walker: &mut Walker<'_>, root: Parent<'_>, config: &mut ControllerConfig) {
    let server = walker.section(root, "server", &keys("server"));
    let defaults = &mut config.server;
    defaults.addr = walker.text(server, "server.addr", &defaults.addr);
    defaults.shutdown_timeout =
        walker.integer(server, "server.shutdown_timeout", defaults.shutdown_timeout);
    defaults.trusted_proxies = walker.texts(server, "server.trusted_proxies", &[]);
}

fn log(walker: &mut Walker<'_>, root: Parent<'_>, config: &mut ControllerConfig) {
    let log = walker.section(root, "log", &keys("log"));
    let path = "log.format";
    let text = walker.text(log, path, "text");
    config.log.format = LogFormat::parse(&text).unwrap_or_else(|| {
        if let super::Slot::Value(node) = walker.slot(log, path) {
            walker.problem(
                path,
                node,
                "the plain format is not supported: use text or json",
            );
        }
        LogFormat::Text
    });
    config.log.level = LogLevel::parse(&walker.text(log, "log.level", "info"));
    config.log.include_time = walker.boolean(log, "log.include_time", true);
}

fn auth(walker: &mut Walker<'_>, root: Parent<'_>, config: &mut ControllerConfig) {
    let auth = walker.section(root, "auth", &keys("auth"));
    let mode = walker.text(auth, "auth.mode", "");
    match AuthMode::parse(&mode) {
        Some(parsed) => config.auth.mode = parsed,
        None => walker.mode_problem(&mode),
    }
    let token = walker.text(auth, "auth.bootstrap_token", "");
    config.auth.bootstrap_token = Secret::from(token);
    let proxy = walker.section(auth, "auth.reverse_proxy", &keys("auth.reverse_proxy"));
    config.auth.reverse_proxy.trusted_header_user =
        walker.text(proxy, "auth.reverse_proxy.trusted_header_user", "");
    config.auth.reverse_proxy.role_map = walker.text_map(proxy, "auth.reverse_proxy.role_map");
    let local = walker.section(auth, "auth.local_admin", &keys("auth.local_admin"));
    let password_file = walker.text(local, "auth.local_admin.password_file", "");
    config.auth.local_admin.password_file = PathBuf::from(password_file);
    let entries = walker.entries(auth, "auth.api_tokens", &keys("auth.api_tokens"));
    config.auth.api_tokens = entries
        .into_iter()
        .map(|(entry, fields)| ApiToken {
            name: walker.text(fields, &format!("{entry}.name"), ""),
            role: walker.text(fields, &format!("{entry}.role"), ""),
            token_file: PathBuf::from(walker.text(fields, &format!("{entry}.token_file"), "")),
        })
        .collect();
}

fn image(walker: &mut Walker<'_>, root: Parent<'_>, config: &mut ControllerConfig) {
    let image = walker.section(root, "image", &keys("image"));
    let defaults = &mut config.image;
    let policy = walker.text(image, "image.update_policy", "");
    defaults.update_policy = walker.update_policy(&policy);
    let release_check = walker.text(image, "image.release_check", "");
    defaults.release_check = walker.release_check(&release_check);
    defaults.release_check_interval = walker.duration(
        image,
        "image.release_check_interval",
        defaults.release_check_interval,
    );
    defaults.release_tag_hard_limit = walker.integer(
        image,
        "image.release_tag_hard_limit",
        defaults.release_tag_hard_limit,
    );
}

fn telemetry(walker: &mut Walker<'_>, root: Parent<'_>, config: &mut ControllerConfig) {
    let telemetry = walker.section(root, "telemetry", &keys("telemetry"));
    let disk = walker.section(telemetry, "telemetry.disk", &keys("telemetry.disk"));
    let defaults = &mut config.telemetry.disk;
    defaults.warn_used_percent = walker.integer(
        disk,
        "telemetry.disk.warn_used_percent",
        defaults.warn_used_percent,
    );
    defaults.critical_used_percent = walker.integer(
        disk,
        "telemetry.disk.critical_used_percent",
        defaults.critical_used_percent,
    );
    defaults.stale_after =
        walker.duration(disk, "telemetry.disk.stale_after", defaults.stale_after);
    let container = walker.section(
        telemetry,
        "telemetry.container",
        &keys("telemetry.container"),
    );
    let defaults = &mut config.telemetry.container;
    defaults.restart_recent_window = walker.duration(
        container,
        "telemetry.container.restart_recent_window",
        defaults.restart_recent_window,
    );
}

fn terminal(walker: &mut Walker<'_>, root: Parent<'_>, config: &mut ControllerConfig) {
    let terminal = walker.section(root, "terminal", &keys("terminal"));
    let defaults = &mut config.terminal;
    defaults.enabled = walker.boolean(terminal, "terminal.enabled", defaults.enabled);
    defaults.default_shells = walker.texts(
        terminal,
        "terminal.default_shells",
        &["/bin/bash", "/bin/sh"],
    );
    defaults.max_idle = walker.duration(terminal, "terminal.max_idle", defaults.max_idle);
    defaults.max_session_lifetime = walker.duration(
        terminal,
        "terminal.max_session_lifetime",
        defaults.max_session_lifetime,
    );
    for (path, value) in [
        ("terminal.max_sessions", &mut defaults.max_sessions),
        (
            "terminal.max_sessions_per_owner",
            &mut defaults.max_sessions_per_owner,
        ),
        (
            "terminal.max_sessions_per_agent",
            &mut defaults.max_sessions_per_agent,
        ),
    ] {
        *value = walker.integer(terminal, path, *value);
    }
    defaults.require_reauth = walker.boolean(terminal, "terminal.require_reauth", false);
    defaults.record_metadata = walker.boolean(terminal, "terminal.record_metadata", false);
}

fn maintenance(walker: &mut Walker<'_>, root: Parent<'_>, config: &mut ControllerConfig) {
    let section = walker.section(root, "maintenance", &keys("maintenance"));
    let defaults = &mut config.maintenance;
    defaults.timezone = walker.text(section, "maintenance.timezone", "UTC");

    let path = "maintenance.digest_refresh";
    let digest = walker.section(section, path, &keys(path));
    let job = &mut defaults.digest_refresh;
    job.enabled = walker.boolean(digest, &format!("{path}.enabled"), false);
    job.schedule = walker.text(digest, &format!("{path}.schedule"), &job.schedule);
    job.concurrency = walker.integer(digest, &format!("{path}.concurrency"), 1);
    job.dry_run = walker.boolean(digest, &format!("{path}.dry_run"), false);
    job.resume_window =
        walker.duration(digest, &format!("{path}.resume_window"), job.resume_window);
    job.rollout_timeout = walker.duration(
        digest,
        &format!("{path}.rollout_timeout"),
        job.rollout_timeout,
    );
    let targets = walker.section(
        digest,
        &format!("{path}.targets"),
        &keys(&format!("{path}.targets")),
    );
    job.targets.swarm_services =
        walker.selector(targets, &format!("{path}.targets.swarm_services"), true);
    job.targets.compose_containers = walker.selector(
        targets,
        &format!("{path}.targets.compose_containers"),
        false,
    );
    let notify = walker.section(
        digest,
        &format!("{path}.notify"),
        &keys(&format!("{path}.notify")),
    );
    job.notify.on_success = walker.boolean(notify, &format!("{path}.notify.on_success"), false);
    job.notify.on_change = walker.boolean(notify, &format!("{path}.notify.on_change"), true);
    job.notify.on_failure = walker.boolean(notify, &format!("{path}.notify.on_failure"), true);

    let path = "maintenance.image_scan";
    let scan = walker.section(section, path, &keys(path));
    let job = &mut defaults.image_scan;
    job.enabled = walker.boolean(scan, &format!("{path}.enabled"), false);
    job.schedule = walker.text(scan, &format!("{path}.schedule"), &job.schedule);
    job.mode = walker.text(scan, &format!("{path}.mode"), &job.mode);
    job.stale_after = walker.duration(scan, &format!("{path}.stale_after"), job.stale_after);
    let notify = walker.section(
        scan,
        &format!("{path}.notify"),
        &keys(&format!("{path}.notify")),
    );
    job.notify.on_success = walker.boolean(notify, &format!("{path}.notify.on_success"), false);
    job.notify.on_failure = walker.boolean(notify, &format!("{path}.notify.on_failure"), true);

    prune(walker, section, config);
}

fn prune(walker: &mut Walker<'_>, section: Parent<'_>, config: &mut ControllerConfig) {
    let path = "maintenance.prune";
    let prune = walker.section(section, path, &keys(path));
    let job = &mut config.maintenance.prune;
    job.enabled = walker.boolean(prune, &format!("{path}.enabled"), false);
    job.schedule = walker.text(prune, &format!("{path}.schedule"), &job.schedule);
    job.concurrency_per_node = walker.integer(prune, &format!("{path}.concurrency_per_node"), 1);
    job.jitter = walker.duration(prune, &format!("{path}.jitter"), job.jitter);
    job.dry_run = walker.boolean(prune, &format!("{path}.dry_run"), false);
    let targets_path = format!("{path}.targets");
    let targets = walker.section(prune, &targets_path, &keys(&targets_path));
    job.targets.nodes = walker.texts(targets, &format!("{targets_path}.nodes"), &["all"]);
    job.targets.include_labels =
        walker.text_map(targets, &format!("{targets_path}.include_labels"));
    job.targets.exclude_labels =
        walker.text_map(targets, &format!("{targets_path}.exclude_labels"));
    let policy_path = format!("{path}.policy");
    let policy = walker.section(prune, &policy_path, &keys(&policy_path));
    let rules = &mut job.policy;
    rules.until = walker.duration(policy, &format!("{policy_path}.until"), rules.until);
    for (key, value) in [
        ("containers", &mut rules.containers),
        ("networks", &mut rules.networks),
        ("images", &mut rules.images),
        ("build_cache", &mut rules.build_cache),
        ("all_images", &mut rules.all_images),
        ("volumes", &mut rules.volumes),
    ] {
        *value = walker.boolean(policy, &format!("{policy_path}.{key}"), *value);
    }
    rules.volume_prune_acknowledgement = walker.text(
        policy,
        &format!("{policy_path}.volume_prune_acknowledgement"),
        "",
    );
    let notify_path = format!("{path}.notify");
    let notify = walker.section(prune, &notify_path, &keys(&notify_path));
    job.notify.on_success = walker.boolean(notify, &format!("{notify_path}.on_success"), false);
    job.notify.on_reclaimed_space_over = walker.text(
        notify,
        &format!("{notify_path}.on_reclaimed_space_over"),
        "5GB",
    );
    job.notify.on_failure = walker.boolean(notify, &format!("{notify_path}.on_failure"), true);
}

fn retentions(walker: &mut Walker<'_>, root: Parent<'_>, config: &mut ControllerConfig) {
    let inventory = walker.section(root, "inventory", &keys("inventory"));
    config.inventory.completeness_stale_after = walker.duration(
        inventory,
        "inventory.completeness_stale_after",
        config.inventory.completeness_stale_after,
    );
    let resources = walker.section(root, "resources", &keys("resources"));
    config.resources.reclaim_candidate_after = walker.duration(
        resources,
        "resources.reclaim_candidate_after",
        config.resources.reclaim_candidate_after,
    );
    for (name, sweep) in [
        ("events", &mut config.events),
        ("tasks", &mut config.tasks),
        ("service_update_history", &mut config.service_update_history),
    ] {
        let section = walker.section(root, name, &keys(name));
        *sweep = Retention {
            retention: walker.duration(section, &format!("{name}.retention"), sweep.retention),
            prune_interval: walker.duration(
                section,
                &format!("{name}.prune_interval"),
                sweep.prune_interval,
            ),
        };
    }
}

fn metrics(walker: &mut Walker<'_>, root: Parent<'_>, config: &mut ControllerConfig) {
    let metrics = walker.section(root, "metrics", &keys("metrics"));
    let prometheus = walker.section(metrics, "metrics.prometheus", &keys("metrics.prometheus"));
    let defaults = &mut config.metrics.prometheus;
    defaults.enabled = walker.boolean(prometheus, "metrics.prometheus.enabled", false);
    defaults.path = walker.text(prometheus, "metrics.prometheus.path", &defaults.path);
}

fn notifications(walker: &mut Walker<'_>, root: Parent<'_>, config: &mut ControllerConfig) {
    let section = walker.section(root, "notifications", &keys("notifications"));
    let defaults = &mut config.notifications;
    let channels_path = "notifications.channels";
    let channels = walker.section(section, channels_path, &keys(channels_path));
    let path = "notifications.channels.email";
    let email = walker.section(channels, path, &keys(path));
    defaults.channels.email = Email {
        enabled: walker.boolean(email, &format!("{path}.enabled"), false),
        smtp_host: walker.text(email, &format!("{path}.smtp_host"), ""),
        smtp_port: walker.integer(email, &format!("{path}.smtp_port"), 0),
        from: walker.text(email, &format!("{path}.from"), ""),
        to: walker.texts(email, &format!("{path}.to"), &[]),
        password_file: PathBuf::from(walker.text(email, &format!("{path}.password_file"), "")),
        allow_plaintext: walker.boolean(email, &format!("{path}.allow_plaintext"), false),
    };
    defaults.channels.webhook = walker.token_channel(channels, "notifications.channels.webhook");
    defaults.channels.gotify = walker.token_channel(channels, "notifications.channels.gotify");
    let path = "notifications.channels.apprise";
    let apprise = walker.section(channels, path, &keys(path));
    defaults.channels.apprise.enabled = walker.boolean(apprise, &format!("{path}.enabled"), false);
    defaults.channels.apprise.url = walker.text(apprise, &format!("{path}.url"), "");

    let entries = walker.entries(
        section,
        "notifications.routes",
        &keys("notifications.routes"),
    );
    defaults.routes = entries
        .into_iter()
        .map(|(entry, fields)| {
            let match_path = format!("{entry}.match");
            let matcher = walker.section(fields, &match_path, &keys("notifications.routes.match"));
            Route {
                matcher: RouteMatch {
                    event: walker.text(matcher, &format!("{match_path}.event"), ""),
                    severity: walker.text(matcher, &format!("{match_path}.severity"), ""),
                    resource_type: walker.text(matcher, &format!("{match_path}.resource_type"), ""),
                },
                send_to: walker.texts(fields, &format!("{entry}.send_to"), &[]),
            }
        })
        .collect();
    for (key, value) in [
        ("dedup_window", &mut defaults.dedup_window),
        (
            "flap_suppression_window",
            &mut defaults.flap_suppression_window,
        ),
        ("history_retention", &mut defaults.history_retention),
        (
            "history_prune_interval",
            &mut defaults.history_prune_interval,
        ),
    ] {
        *value = walker.duration(section, &format!("notifications.{key}"), *value);
    }
}

fn audit_sinks(walker: &mut Walker<'_>, root: Parent<'_>) -> Vec<AuditSink> {
    let audit = walker.section(root, "audit", &keys("audit"));
    let entries = walker.entries(audit, "audit.sinks", &keys("audit.sinks"));
    entries
        .into_iter()
        .map(|(entry, fields)| {
            let kind_path = format!("{entry}.type");
            let kind = walker.text(fields, &kind_path, "");
            AuditSink {
                kind: walker.sink_kind(&kind_path, &kind),
                url: walker.text(fields, &format!("{entry}.url"), ""),
                address: walker.text(fields, &format!("{entry}.address"), ""),
                token_file: PathBuf::from(walker.text(fields, &format!("{entry}.token_file"), "")),
                token: Secret::from(walker.text(fields, &format!("{entry}.token"), "")),
            }
        })
        .collect()
}

fn registries(walker: &mut Walker<'_>, root: Parent<'_>) -> Vec<Registry> {
    let entries = walker.entries(root, "registries", &keys("registries"));
    entries
        .into_iter()
        .map(|(entry, fields)| {
            let auth_path = format!("{entry}.auth");
            let auth = walker.section(fields, &auth_path, &keys("registries.auth"));
            let text = |walker: &mut Walker<'_>, key: &str| {
                walker.text(auth, &format!("{auth_path}.{key}"), "")
            };
            Registry {
                host: walker.text(fields, &format!("{entry}.host"), ""),
                auth: RegistryAuth {
                    kind: text(walker, "type"),
                    username_file: PathBuf::from(text(walker, "username_file")),
                    password_file: PathBuf::from(text(walker, "password_file")),
                    username_env: text(walker, "username_env"),
                    password_env: text(walker, "password_env"),
                    password: Secret::from(text(walker, "password")),
                },
            }
        })
        .collect()
}

impl Walker<'_> {
    /// A target kind's selector; `enabled` is the kind's default.
    fn selector(&mut self, targets: Parent<'_>, path: &str, enabled: bool) -> TargetSelector {
        let selector = self.section(targets, path, &keys(path));
        TargetSelector {
            enabled: self.boolean(selector, &format!("{path}.enabled"), enabled),
            include_labels: self.text_map(selector, &format!("{path}.include_labels")),
            exclude_labels: self.text_map(selector, &format!("{path}.exclude_labels")),
        }
    }

    fn token_channel(&mut self, channels: Parent<'_>, path: &str) -> TokenChannel {
        let channel = self.section(channels, path, &keys(path));
        TokenChannel {
            enabled: self.boolean(channel, &format!("{path}.enabled"), false),
            url: self.text(channel, &format!("{path}.url"), ""),
            token_file: PathBuf::from(self.text(channel, &format!("{path}.token_file"), "")),
        }
    }

    /// The problem for an `auth.mode` that names no mode, in Go's words, at where it was set.
    fn mode_problem(&mut self, mode: &str) {
        let message = if mode.is_empty() {
            "must be set to one of none, reverse_proxy, local_admin, api_tokens (none disables \
             authentication and is for local development only)"
                .to_owned()
        } else {
            format!("{mode:?}: must be one of none, reverse_proxy, local_admin, api_tokens")
        };
        self.enum_problem("auth.mode", message);
    }

    fn update_policy(&mut self, text: &str) -> Option<crate::config::UpdatePolicy> {
        use crate::config::UpdatePolicy;
        match text {
            "" => None,
            "digest-refresh" => Some(UpdatePolicy::DigestRefresh),
            "monitor-only" => Some(UpdatePolicy::MonitorOnly),
            "disabled" => Some(UpdatePolicy::Disabled),
            _ => {
                self.enum_problem(
                    "image.update_policy",
                    format!(
                        "{text:?}: must be one of digest-refresh, monitor-only, disabled, or empty"
                    ),
                );
                None
            }
        }
    }

    fn release_check(&mut self, text: &str) -> Option<crate::config::ReleaseCheck> {
        use crate::config::ReleaseCheck;
        match text {
            "" => None,
            "semver" => Some(ReleaseCheck::Semver),
            "off" => Some(ReleaseCheck::Off),
            _ => {
                self.enum_problem(
                    "image.release_check",
                    format!("{text:?}: must be semver, off, or empty"),
                );
                None
            }
        }
    }

    fn sink_kind(&mut self, path: &str, text: &str) -> AuditSinkKind {
        match text {
            "webhook" => AuditSinkKind::Webhook,
            "syslog" => AuditSinkKind::Syslog,
            _ => {
                self.enum_problem(path, format!("type {text:?}: must be webhook or syslog"));
                // Never used: the problem refuses the configuration.
                AuditSinkKind::Syslog
            }
        }
    }

    /// A value outside its set, reported once at where it was set.
    fn enum_problem(&mut self, path: &str, message: String) {
        if !self.refused.insert(path.to_owned()) {
            return;
        }
        let source = self
            .sources
            .get(path)
            .cloned()
            .unwrap_or(config_layer::Source::Missing);
        self.problems
            .push(config_layer::Problem::new(path, source, message));
    }
}
