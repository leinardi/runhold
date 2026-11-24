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

//! Go's `internal/config/config_test.go`, the notification, metrics, audit, registry, image,
//! agent and telemetry sections.

use super::section_tests::{hours, mins, refused_at, secs};
use super::tests::{loaded, loaded_with, paths, refused};
use super::{AuditSinkKind, ReleaseCheck};

/// Go: `TestLoad_NotificationsDefaults`
#[test]
fn load_notifications_defaults() {
    let notifications = loaded("").notifications;
    assert!(notifications.routes.is_empty());
    assert_eq!(notifications.dedup_window, mins(15));
    assert_eq!(notifications.flap_suppression_window, mins(5));
    assert!(!notifications.channels.email.enabled);
}

/// Difference 35: `notifications.channels.email.allow_plaintext` is off unless set, from the
/// file or the environment, so a server without STARTTLS is refused by default.
#[test]
fn email_plaintext_is_opt_in() {
    assert!(!loaded("").notifications.channels.email.allow_plaintext);
    let from_file =
        loaded("notifications:\n  channels:\n    email:\n      allow_plaintext: true\n");
    assert!(from_file.notifications.channels.email.allow_plaintext);
    let from_environment = loaded_with(
        "",
        &[(
            "RUNHOLD_NOTIFICATIONS__CHANNELS__EMAIL__ALLOW_PLAINTEXT",
            "true",
        )],
    );
    assert!(
        from_environment
            .notifications
            .channels
            .email
            .allow_plaintext
    );
    refused_at(
        "notifications:\n  channels:\n    email:\n      allow_plaintext: \"yes\"\n",
        "notifications.channels.email.allow_plaintext",
    );
}

/// Go: `TestLoad_NotificationsValidation`
#[test]
fn load_notifications_validation() {
    for (text, path) in [
        (
            "channels:\n    email:\n      enabled: true",
            "notifications.channels.email",
        ),
        (
            "channels:\n    webhook:\n      enabled: true",
            "notifications.channels.webhook",
        ),
        (
            "routes:\n    - match:\n        event: digest_refresh.failed\n      send_to: \
             [\"email-admin\"]",
            "notifications.routes[0].send_to[0]",
        ),
        (
            "routes:\n    - match:\n        event: digest-refresh.failed\n      send_to: []",
            "notifications.routes[0].match.event",
        ),
        (
            "routes:\n    - match:\n        severity: urgent\n      send_to: []",
            "notifications.routes[0].match.severity",
        ),
    ] {
        refused_at(&format!("notifications:\n  {text}\n"), path);
    }
}

/// Go: `TestLoad_NotificationsRouteKnownEventAccepted`
#[test]
fn load_notifications_route_known_event_accepted() {
    loaded(
        "notifications:\n  routes:\n    - match:\n        event: digest_refresh.failed\n      \
         send_to: []\n",
    );
}

/// Go: `TestLoad_NotificationsRouteImageScanFailedAndImageCheckStaleAccepted`
#[test]
fn load_notifications_route_image_scan_failed_and_image_check_stale_accepted() {
    loaded(
        "notifications:\n  routes:\n    - match:\n        event: image_scan.failed\n      send_to: \
         []\n    - match:\n        event: image_check.stale\n      send_to: []\n",
    );
}

/// Go: `TestLoad_NotificationsRouteExplicitSuppressionAccepted`
#[test]
fn load_notifications_route_explicit_suppression_accepted() {
    let routes = loaded(
        "notifications:\n  routes:\n    - match:\n        event: digest_refresh.skipped\n      \
         send_to: []\n",
    )
    .notifications
    .routes;
    assert_eq!(routes.len(), 1);
    assert!(routes[0].send_to.is_empty());
    assert_eq!(routes[0].matcher.event, "digest_refresh.skipped");
}

/// Go: `TestLoad_MetricsDefaults`
#[test]
fn load_metrics_defaults() {
    let prometheus = loaded("").metrics.prometheus;
    assert!(!prometheus.enabled);
    assert_eq!(prometheus.path, "/metrics");
}

/// Go: `TestLoad_MetricsEnabledWithCustomPath`
#[test]
fn load_metrics_enabled_with_custom_path() {
    let prometheus =
        loaded("metrics:\n  prometheus:\n    enabled: true\n    path: /internal/metrics\n")
            .metrics
            .prometheus;
    assert!(prometheus.enabled);
    assert_eq!(prometheus.path, "/internal/metrics");
}

/// Go: `TestLoad_MetricsRelativePathRejected`
#[test]
fn load_metrics_relative_path_rejected() {
    refused_at(
        "metrics:\n  prometheus:\n    enabled: true\n    path: metrics\n",
        "metrics.prometheus.path",
    );
}

/// Go: `TestLoad_MetricsReservedPathRejected`
#[test]
fn load_metrics_reserved_path_rejected() {
    for path in ["/healthz", "/readyz", "/api", "/api/services"] {
        refused_at(
            &format!("metrics:\n  prometheus:\n    enabled: true\n    path: {path}\n"),
            "metrics.prometheus.path",
        );
    }
}

/// Go: `TestLoad_MetricsPathNotValidatedWhenDisabled`
#[test]
fn load_metrics_path_not_validated_when_disabled() {
    loaded("metrics:\n  prometheus:\n    enabled: false\n    path: /healthz\n");
}

/// Go: `TestLoad_AuditSinksValid`
#[test]
fn load_audit_sinks_valid() {
    let sinks = loaded(
        "audit:\n  sinks:\n    - type: webhook\n      url: https://example.local/audit\n      \
         token_file: /run/secrets/audit_token\n    - type: syslog\n      address: \
         udp://syslog.local:514\n",
    )
    .audit
    .sinks;
    assert_eq!(sinks.len(), 2);
    assert_eq!(sinks[0].kind, AuditSinkKind::Webhook);
    assert_eq!(sinks[0].url, "https://example.local/audit");
    assert_eq!(sinks[1].kind, AuditSinkKind::Syslog);
    assert_eq!(sinks[1].address, "udp://syslog.local:514");
}

/// Go: `TestLoad_AuditSinkValidation`
#[test]
fn load_audit_sink_validation() {
    for (sink, path) in [
        (
            "type: webhook\n      url: https://example.local/audit\n      token: super-secret",
            "audit.sinks[0].token",
        ),
        ("type: webhook", "audit.sinks[0].url"),
        ("type: kafka", "audit.sinks[0].type"),
        (
            "type: webhook\n      url: https://user:pass@example.local/audit",
            "audit.sinks[0].url",
        ),
        ("type: syslog", "audit.sinks[0].address"),
    ] {
        let text = format!("audit:\n  sinks:\n    - {sink}\n");
        refused_at(&text, path);
        let shown: Vec<String> = refused(&text).iter().map(ToString::to_string).collect();
        assert!(
            !shown
                .iter()
                .any(|line| line.contains("pass") || line.contains("super-secret")),
            "{shown:?}"
        );
    }
}

/// Go: `TestLoad_AuditSinkWebhookInvalidURLRejected`
#[test]
fn load_audit_sink_webhook_invalid_url_rejected() {
    // `http://:8080/audit` has a host (`:8080`) but no host name.
    for url in [
        "/audit",
        "ftp://collector/audit",
        "https:///audit",
        "http://:8080/audit",
    ] {
        let found = refused(&format!(
            "audit:\n  sinks:\n    - type: webhook\n      url: {url}\n"
        ));
        assert_eq!(paths(&found), ["audit.sinks[0].url"], "{url}");
        assert_eq!(
            found[0].message, "webhook url must be an absolute http:// or https:// URL with a host",
            "{url}"
        );
    }
}

/// Go: `TestLoad_RegistryValidation`
#[test]
fn load_registry_validation() {
    for host in [
        "\"\"",
        "\"   \"",
        "\"not a valid host/with spaces\"",
        "\"https://\"",
    ] {
        refused_at(
            &format!(
                "registries:\n  - host: {host}\n    auth:\n      type: file\n      username_file: \
                 /some/user\n      password_file: /some/pass\n"
            ),
            "registries[0].host",
        );
    }
}

/// Go: `TestLoad_RegistryValidHostAccepted`
#[test]
fn load_registry_valid_host_accepted() {
    let registries = loaded(
        "registries:\n  - host: \"ghcr.io\"\n    auth:\n      type: file\n      username_file: \
         /some/user\n      password_file: /some/pass\n",
    )
    .registries;
    assert_eq!(registries[0].host, "ghcr.io");
    assert_eq!(registries[0].auth.kind, "file");
}

/// Go: `TestLoad_ReleaseDetectionDefaults`
#[test]
fn load_release_detection_defaults() {
    let image = loaded("").image;
    assert_eq!(image.release_check, None, "unset, not semver");
    assert_eq!(image.release_check_interval, hours(6));
    assert_eq!(image.release_tag_hard_limit, 50_000);
}

/// Go: `TestLoad_ReleaseDetectionOverrides`
#[test]
fn load_release_detection_overrides() {
    let image = loaded(
        "image:\n  release_check: off\n  release_check_interval: 24h\n  \
         release_tag_hard_limit: 2000\n",
    )
    .image;
    assert_eq!(image.release_check, Some(ReleaseCheck::Off));
    assert_eq!(image.release_check_interval, hours(24));
    assert_eq!(image.release_tag_hard_limit, 2000);
}

/// Go: `TestLoad_ReleaseDetectionRejectsOutOfRange`
#[test]
fn load_release_detection_rejects_out_of_range() {
    for (text, path) in [
        ("release_check: latest-tag", "image.release_check"),
        ("release_check_interval: 1m", "image.release_check_interval"),
        ("release_tag_hard_limit: 10", "image.release_tag_hard_limit"),
    ] {
        refused_at(&format!("image:\n  {text}\n"), path);
    }
}

/// Go: `TestLoad_ReleaseCheckEnvOverride`
#[test]
fn load_release_check_env_override() {
    let image = loaded_with(
        "",
        &[
            ("RUNHOLD_IMAGE__RELEASE_CHECK", "off"),
            ("RUNHOLD_IMAGE__RELEASE_CHECK_INTERVAL", "12h"),
            ("RUNHOLD_IMAGE__RELEASE_TAG_HARD_LIMIT", "1500"),
        ],
    )
    .image;
    assert_eq!(image.release_check, Some(ReleaseCheck::Off));
    assert_eq!(image.release_check_interval, hours(12));
    assert_eq!(image.release_tag_hard_limit, 1500);
}

/// Go: `TestLoad_ReleaseCheckExplicitSemverIsNotTheSameAsUnset`
#[test]
fn load_release_check_explicit_semver_is_not_the_same_as_unset() {
    let image = loaded("image:\n  release_check: semver\n").image;
    assert_eq!(image.release_check, Some(ReleaseCheck::Semver));
}

/// Go: `TestLoad_AgentsPingDefaults`
#[test]
fn load_agents_ping_defaults() {
    let agents = loaded("").agents;
    assert_eq!(
        (agents.ping_interval, agents.ping_timeout),
        (secs(30), secs(10))
    );
}

/// Go: `TestLoad_AgentsPingRejected`
#[test]
fn load_agents_ping_rejected() {
    for (text, path) in [
        (
            "ping_interval: 1s\n  ping_timeout: 500ms",
            "agents.ping_interval",
        ),
        (
            "ping_interval: 30s\n  ping_timeout: 100ms",
            "agents.ping_timeout",
        ),
        (
            "ping_interval: 10s\n  ping_timeout: 10s",
            "agents.ping_timeout",
        ),
        (
            "ping_interval: 10s\n  ping_timeout: 20s",
            "agents.ping_timeout",
        ),
    ] {
        refused_at(&format!("agents:\n  {text}\n"), path);
    }
}

/// Go: `TestLoad_AgentsPingYAMLOverride`
#[test]
fn load_agents_ping_yaml_override() {
    let agents = loaded("agents:\n  ping_interval: 45s\n  ping_timeout: 5s\n").agents;
    assert_eq!(
        (agents.ping_interval, agents.ping_timeout),
        (secs(45), secs(5))
    );
}

/// Go: `TestLoad_TelemetryDefaults`
#[test]
fn load_telemetry_defaults() {
    let telemetry = loaded("").telemetry;
    assert_eq!(telemetry.disk.warn_used_percent, 85);
    assert_eq!(telemetry.disk.critical_used_percent, 95);
    assert_eq!(telemetry.disk.stale_after, mins(30));
    assert_eq!(telemetry.container.restart_recent_window, mins(15));
}

/// Go: `TestLoad_TelemetryRejectsBadThresholds`
#[test]
fn load_telemetry_rejects_bad_thresholds() {
    for (text, path) in [
        (
            "disk:\n    warn_used_percent: 0",
            "telemetry.disk.warn_used_percent",
        ),
        (
            "disk:\n    critical_used_percent: 101",
            "telemetry.disk.critical_used_percent",
        ),
        (
            "disk:\n    warn_used_percent: 95\n    critical_used_percent: 95",
            "telemetry.disk.warn_used_percent",
        ),
        (
            "disk:\n    warn_used_percent: 96\n    critical_used_percent: 95",
            "telemetry.disk.warn_used_percent",
        ),
        ("disk:\n    stale_after: 0s", "telemetry.disk.stale_after"),
        ("disk:\n    stale_after: -5m", "telemetry.disk.stale_after"),
        (
            "container:\n    restart_recent_window: 0s",
            "telemetry.container.restart_recent_window",
        ),
    ] {
        refused_at(&format!("telemetry:\n  {text}\n"), path);
    }
}

/// Go rewrites a concurrency below 1 to 1 and an empty scan mode to monitor-only.
#[test]
fn the_rewritten_values_read_as_go_reads_them() {
    let maintenance = loaded(
        "maintenance:\n  digest_refresh:\n    concurrency: 0\n  image_scan:\n    mode: \"\"\n  \
         prune:\n    concurrency_per_node: -3\n",
    )
    .maintenance;
    assert_eq!(maintenance.digest_refresh.concurrency, 1);
    assert_eq!(maintenance.image_scan.mode, "monitor-only");
    assert_eq!(maintenance.prune.concurrency_per_node, 1);
}
