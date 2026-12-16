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

//! The controller's keys: what a variable may set, and what a section may hold.

/// Every key the controller reads, a list of sections without its index, `*` for a map's key.
const LEAVES: &[&str] = &[
    "server.addr",
    "server.shutdown_timeout",
    "server.trusted_proxies",
    "log.format",
    "log.level",
    "log.include_time",
    "db.path",
    "auth.mode",
    "auth.bootstrap_token",
    "auth.reverse_proxy.trusted_header_user",
    "auth.reverse_proxy.role_map.*",
    "auth.local_admin.password_file",
    "auth.api_tokens.name",
    "auth.api_tokens.role",
    "auth.api_tokens.token_file",
    "image.update_policy",
    "image.release_check",
    "image.release_check_interval",
    "image.release_tag_hard_limit",
    "agents.ping_interval",
    "agents.ping_timeout",
    "telemetry.disk.warn_used_percent",
    "telemetry.disk.critical_used_percent",
    "telemetry.disk.stale_after",
    "telemetry.container.restart_recent_window",
    "terminal.enabled",
    "terminal.default_shells",
    "terminal.max_idle",
    "terminal.max_session_lifetime",
    "terminal.max_sessions",
    "terminal.max_sessions_per_owner",
    "terminal.max_sessions_per_agent",
    "terminal.require_reauth",
    "terminal.record_metadata",
    "maintenance.timezone",
    "maintenance.digest_refresh.enabled",
    "maintenance.digest_refresh.schedule",
    "maintenance.digest_refresh.concurrency",
    "maintenance.digest_refresh.dry_run",
    "maintenance.digest_refresh.resume_window",
    "maintenance.digest_refresh.rollout_timeout",
    "maintenance.digest_refresh.targets.swarm_services.enabled",
    "maintenance.digest_refresh.targets.swarm_services.include_labels.*",
    "maintenance.digest_refresh.targets.swarm_services.exclude_labels.*",
    "maintenance.digest_refresh.targets.compose_containers.enabled",
    "maintenance.digest_refresh.targets.compose_containers.include_labels.*",
    "maintenance.digest_refresh.targets.compose_containers.exclude_labels.*",
    "maintenance.digest_refresh.notify.on_success",
    "maintenance.digest_refresh.notify.on_change",
    "maintenance.digest_refresh.notify.on_failure",
    "maintenance.image_scan.enabled",
    "maintenance.image_scan.schedule",
    "maintenance.image_scan.mode",
    "maintenance.image_scan.stale_after",
    "maintenance.image_scan.notify.on_success",
    "maintenance.image_scan.notify.on_failure",
    "maintenance.prune.enabled",
    "maintenance.prune.schedule",
    "maintenance.prune.concurrency_per_node",
    "maintenance.prune.jitter",
    "maintenance.prune.dry_run",
    "maintenance.prune.targets.nodes",
    "maintenance.prune.targets.include_labels.*",
    "maintenance.prune.targets.exclude_labels.*",
    "maintenance.prune.policy.until",
    "maintenance.prune.policy.containers",
    "maintenance.prune.policy.networks",
    "maintenance.prune.policy.images",
    "maintenance.prune.policy.build_cache",
    "maintenance.prune.policy.all_images",
    "maintenance.prune.policy.volumes",
    "maintenance.prune.policy.volume_prune_acknowledgement",
    "maintenance.prune.notify.on_success",
    "maintenance.prune.notify.on_reclaimed_space_over",
    "maintenance.prune.notify.on_failure",
    "inventory.completeness_stale_after",
    "resources.reclaim_candidate_after",
    "events.retention",
    "events.prune_interval",
    "tasks.retention",
    "tasks.prune_interval",
    "service_update_history.retention",
    "service_update_history.prune_interval",
    "metrics.prometheus.enabled",
    "metrics.prometheus.path",
    "notifications.channels.email.enabled",
    "notifications.channels.email.smtp_host",
    "notifications.channels.email.smtp_port",
    "notifications.channels.email.from",
    "notifications.channels.email.to",
    "notifications.channels.email.password_file",
    "notifications.channels.email.allow_plaintext",
    "notifications.channels.webhook.enabled",
    "notifications.channels.webhook.url",
    "notifications.channels.webhook.token_file",
    "notifications.channels.gotify.enabled",
    "notifications.channels.gotify.url",
    "notifications.channels.gotify.token_file",
    "notifications.channels.apprise.enabled",
    "notifications.channels.apprise.url",
    "notifications.routes.match.event",
    "notifications.routes.match.severity",
    "notifications.routes.match.resource_type",
    "notifications.routes.send_to",
    "notifications.dedup_window",
    "notifications.flap_suppression_window",
    "notifications.history_retention",
    "notifications.history_prune_interval",
    "audit.sinks.type",
    "audit.sinks.url",
    "audit.sinks.address",
    "audit.sinks.token_file",
    "audit.sinks.token",
    "registries.host",
    "registries.auth.type",
    "registries.auth.username_file",
    "registries.auth.password_file",
    "registries.auth.username_env",
    "registries.auth.password_env",
    "registries.auth.password",
];

/// Whether `path` (lowercased, a map key as written) is a key the controller reads. A section is
/// not a key: a variable can set only a leaf.
pub(super) fn is_known(path: &[&str]) -> bool {
    LEAVES.iter().any(|leaf| {
        let segments: Vec<&str> = leaf.split('.').collect();
        segments.len() == path.len()
            && segments
                .iter()
                .zip(path)
                .all(|(want, got)| *want == *got || (*want == "*" && !got.is_empty()))
    })
}

/// The keys right below `section` (a schema path, as in [`LEAVES`]).
pub(super) fn keys(section: &str) -> Vec<&'static str> {
    let mut keys: Vec<&'static str> = Vec::new();
    for leaf in LEAVES {
        let key = if section.is_empty() {
            leaf.split('.').next()
        } else {
            leaf.strip_prefix(section)
                .and_then(|rest| rest.strip_prefix('.'))
                .and_then(|rest| rest.split('.').next())
        };
        if let Some(key) = key
            && !keys.contains(&key)
        {
            keys.push(key);
        }
    }
    keys
}
