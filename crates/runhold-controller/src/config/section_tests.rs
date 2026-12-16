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

//! Go's `internal/config/config_test.go`, section by section.

use jiff::SignedDuration;

use super::tests::{loaded, loaded_with, paths, refused};

pub(super) const fn secs(count: i64) -> SignedDuration {
    SignedDuration::from_secs(count)
}

pub(super) const fn mins(count: i64) -> SignedDuration {
    SignedDuration::from_secs(count * 60)
}

pub(super) const fn hours(count: i64) -> SignedDuration {
    SignedDuration::from_secs(count * 3600)
}

/// Asserts that `text` (after the auth section) is refused, with a problem at `path`.
pub(super) fn refused_at(text: &str, path: &str) {
    let found = refused(text);
    assert!(paths(&found).contains(&path), "{text:?}: {found:?}");
}

/// Go: `TestLoad_TerminalDefaults`
#[test]
fn load_terminal_defaults() {
    let config = loaded("");
    let terminal = &config.terminal;
    assert!(terminal.enabled);
    assert_eq!(terminal.default_shells, ["/bin/bash", "/bin/sh"]);
    assert_eq!(terminal.max_idle, mins(30));
    assert_eq!(terminal.max_session_lifetime, hours(4));
    assert!(!terminal.require_reauth);
    assert!(!terminal.record_metadata);
    assert_eq!(
        (
            terminal.max_sessions,
            terminal.max_sessions_per_owner,
            terminal.max_sessions_per_agent
        ),
        (32, 8, 8)
    );
    assert!(config.warnings().is_empty(), "{:?}", config.warnings());
}

/// Go: `TestLoad_TerminalValidation`
#[test]
fn load_terminal_validation() {
    for (text, path, message) in [
        (
            "max_idle: -1s",
            "terminal.max_idle",
            "\"1s ago\": must not be negative (0 disables the idle timeout)",
        ),
        (
            "max_session_lifetime: -1m",
            "terminal.max_session_lifetime",
            "\"1m ago\": must not be negative (0 disables the lifetime cap)",
        ),
        (
            "enabled: true\n  default_shells: []",
            "terminal.default_shells",
            "must list at least one shell when terminal.enabled is true",
        ),
        (
            "default_shells: [\"/bin/sh\", \"  \"]",
            "terminal.default_shells[1]",
            "must not be empty",
        ),
        (
            "max_sessions: 0",
            "terminal.max_sessions",
            "0: must be greater than 0 (use terminal.enabled: false to disable terminals)",
        ),
        (
            "max_sessions_per_owner: -1",
            "terminal.max_sessions_per_owner",
            "-1: must be greater than 0 (use terminal.enabled: false to disable terminals)",
        ),
        (
            "max_sessions_per_agent: 0",
            "terminal.max_sessions_per_agent",
            "0: must be greater than 0 (use terminal.enabled: false to disable terminals)",
        ),
        (
            "max_sessions: 4\n  max_sessions_per_owner: 5",
            "terminal.max_sessions_per_owner",
            "5: must not exceed terminal.max_sessions 4",
        ),
        (
            "max_sessions: 4\n  max_sessions_per_agent: 5",
            "terminal.max_sessions_per_agent",
            "5: must not exceed terminal.max_sessions 4",
        ),
    ] {
        // Every problem is reported (difference 5): a per-agent cap left at its default of 8 is
        // above a global cap of 4 too.
        let found = refused(&format!("terminal:\n  {text}\n"));
        let at: Vec<&str> = found
            .iter()
            .filter(|problem| problem.path == path)
            .map(|problem| problem.message.as_str())
            .collect();
        assert_eq!(at, [message], "{text}: {found:?}");
    }
}

/// Go: `TestLoad_TerminalZeroDurationsAccepted`
#[test]
fn load_terminal_zero_durations_accepted() {
    let config = loaded(
        "terminal:\n  max_idle: 0\n  max_session_lifetime: 0\n  require_reauth: false\n  \
         record_metadata: false\n",
    );
    assert!(config.terminal.max_idle.is_zero());
    assert!(config.terminal.max_session_lifetime.is_zero());
    let warnings = config.warnings();
    assert_eq!(warnings.len(), 1, "{warnings:?}");
    assert!(warnings[0].contains("terminal.max_idle"), "{warnings:?}");
}

/// Go: `TestLoad_TerminalDisabledSkipsShellAndWarning`
#[test]
fn load_terminal_disabled_skips_shell_and_warning() {
    let config = loaded(
        "terminal:\n  enabled: false\n  default_shells: []\n  max_idle: 0\n  \
         max_session_lifetime: 0\n",
    );
    assert!(config.warnings().is_empty(), "{:?}", config.warnings());
}

/// Go: `TestLoad_UnenforcedTerminalPolicyWarning`
#[test]
fn load_unenforced_terminal_policy_warning() {
    let keys = ["terminal.require_reauth", "terminal.record_metadata"];
    for (text, named) in [
        ("enabled: true", &[][..]),
        ("require_reauth: true\n  record_metadata: true", &keys[..]),
        ("require_reauth: true\n  record_metadata: false", &keys[..1]),
        ("require_reauth: false\n  record_metadata: true", &keys[1..]),
        ("require_reauth: false\n  record_metadata: false", &[][..]),
    ] {
        let warnings = loaded(&format!("terminal:\n  {text}\n")).warnings();
        if named.is_empty() {
            assert!(warnings.is_empty(), "{text}: {warnings:?}");
            continue;
        }
        assert_eq!(warnings.len(), 1, "{text}: {warnings:?}");
        for key in keys {
            assert_eq!(
                warnings[0].contains(key),
                named.contains(&key),
                "{text}: {key}"
            );
        }
        assert!(warnings[0].contains("not enforced"), "{warnings:?}");
    }
    let both = loaded("terminal:\n  require_reauth: true\n  record_metadata: true\n").warnings();
    assert!(
        both[0].starts_with("terminal.require_reauth and terminal.record_metadata are accepted"),
        "{both:?}"
    );
}

/// Go: `TestLoad_TerminalYAMLOverride`
#[test]
fn load_terminal_yaml_override() {
    let config = loaded("terminal:\n  enabled: false\n  max_session_lifetime: 1h\n");
    assert!(!config.terminal.enabled);
    assert_eq!(config.terminal.max_session_lifetime, hours(1));
}

/// Go: `TestLoad_MaintenanceDefaults`
#[test]
fn load_maintenance_defaults() {
    let maintenance = loaded("").maintenance;
    assert_eq!(maintenance.timezone, "UTC");
    let digest = &maintenance.digest_refresh;
    assert!(!digest.enabled);
    assert_eq!(digest.schedule, "0 4 * * *");
    assert_eq!(digest.concurrency, 1);
    assert!(digest.targets.swarm_services.enabled);
    assert!(!digest.targets.compose_containers.enabled);
    assert_eq!(maintenance.image_scan.mode, "monitor-only");
}

/// Go: `TestLoad_MaintenanceInvalidCron`
#[test]
fn load_maintenance_invalid_cron() {
    let found =
        refused("maintenance:\n  digest_refresh:\n    schedule: \"not a cron expression\"\n");
    assert_eq!(paths(&found), ["maintenance.digest_refresh.schedule"]);
    assert_eq!(
        found[0].message,
        "\"not a cron expression\": expected exactly 5 fields, found 4: [not a cron expression]"
    );
}

/// Go: `TestLoad_MaintenanceInvalidTimezone`
#[test]
fn load_maintenance_invalid_timezone() {
    refused_at(
        "maintenance:\n  timezone: \"Not/A_Zone\"\n",
        "maintenance.timezone",
    );
}

/// Go: `TestLoad_MaintenanceEmptyTimezoneNormalizesToUTC`
#[test]
fn load_maintenance_empty_timezone_normalizes_to_utc() {
    assert_eq!(
        loaded("maintenance:\n  timezone: \"\"\n")
            .maintenance
            .timezone,
        "UTC"
    );
}

/// Go: `TestLoad_MaintenanceDigestRefreshTargetKinds`
#[test]
fn load_maintenance_digest_refresh_target_kinds() {
    for (swarm, compose) in [(true, false), (false, true), (true, true), (false, false)] {
        let text = format!(
            "maintenance:\n  digest_refresh:\n    targets:\n      swarm_services:\n        \
             enabled: {swarm}\n      compose_containers:\n        enabled: {compose}\n"
        );
        if !swarm && !compose {
            refused_at(&text, "maintenance.digest_refresh.targets");
            continue;
        }
        let targets = loaded(&text).maintenance.digest_refresh.targets;
        assert_eq!(
            (
                targets.swarm_services.enabled,
                targets.compose_containers.enabled
            ),
            (swarm, compose)
        );
    }
}

/// Go: `TestLoad_MaintenanceInvalidScanMode`
#[test]
fn load_maintenance_invalid_scan_mode() {
    refused_at(
        "maintenance:\n  image_scan:\n    mode: \"aggressive\"\n",
        "maintenance.image_scan.mode",
    );
}

/// Go: `TestLoad_MaintenanceScheduleEnvOverride`
#[test]
fn load_maintenance_schedule_env_override() {
    let config = loaded_with(
        "",
        &[(
            "RUNHOLD_MAINTENANCE__DIGEST_REFRESH__SCHEDULE",
            "*/5 * * * *",
        )],
    );
    assert_eq!(config.maintenance.digest_refresh.schedule, "*/5 * * * *");
}

/// Go: `TestLoad_TerminalDefaultShellsEnvOverride`
#[test]
fn load_terminal_default_shells_env_override() {
    let config = loaded_with(
        "",
        &[("RUNHOLD_TERMINAL__DEFAULT_SHELLS", "/bin/ash,/bin/dash")],
    );
    assert_eq!(config.terminal.default_shells, ["/bin/ash", "/bin/dash"]);
}

/// Go: `TestLoad_PruneDefaults`
#[test]
fn load_prune_defaults() {
    let prune = loaded("").maintenance.prune;
    assert!(!prune.enabled);
    assert_eq!(prune.schedule, "30 4 * * 0");
    assert!(prune.targets.is_all(), "{:?}", prune.targets.nodes);
    assert_eq!(prune.policy.until, hours(168));
    assert!(!prune.policy.volumes);
    assert_eq!(prune.concurrency_per_node, 1);
    assert_eq!(prune.jitter, mins(5));
}

/// Go: `TestLoad_PruneInvalidCron`
#[test]
fn load_prune_invalid_cron() {
    refused_at(
        "maintenance:\n  prune:\n    schedule: \"not a cron expression\"\n",
        "maintenance.prune.schedule",
    );
}

/// Go: `TestLoad_PruneVolumesWithoutAcknowledgementRejected`
#[test]
fn load_prune_volumes_without_acknowledgement_rejected() {
    refused_at(
        "maintenance:\n  prune:\n    policy:\n      volumes: true\n",
        "maintenance.prune.policy.volumes",
    );
}

/// Go: `TestLoad_PruneVolumesWithWrongAcknowledgementRejected`
#[test]
fn load_prune_volumes_with_wrong_acknowledgement_rejected() {
    refused_at(
        "maintenance:\n  prune:\n    policy:\n      volumes: true\n      \
         volume_prune_acknowledgement: \"yes please\"\n",
        "maintenance.prune.policy.volumes",
    );
}

/// Go: `TestLoad_PruneVolumesWithAcknowledgementAccepted`
#[test]
fn load_prune_volumes_with_acknowledgement_accepted() {
    let config = loaded(
        "maintenance:\n  prune:\n    policy:\n      volumes: true\n      \
         volume_prune_acknowledgement: \"I_UNDERSTAND_THIS_CAN_DELETE_DATA\"\n",
    );
    assert!(config.maintenance.prune.policy.volumes);
}

/// Go: `TestLoad_PruneTargetsNodeList`
#[test]
fn load_prune_targets_node_list() {
    let targets =
        loaded("maintenance:\n  prune:\n    targets:\n      nodes: [\"node-1\", \"node-2\"]\n")
            .maintenance
            .prune
            .targets;
    assert!(!targets.is_all());
    assert_eq!(targets.nodes, ["node-1", "node-2"]);
}

/// Go: `TestLoad_PruneTargetsNodeLabelScope`
#[test]
fn load_prune_targets_node_label_scope() {
    let targets = loaded(
        "maintenance:\n  prune:\n    targets:\n      nodes: all\n      include_labels:\n        \
         runhold.scope: edge\n      exclude_labels:\n        runhold.prune.protect: \"true\"\n",
    )
    .maintenance
    .prune
    .targets;
    assert!(targets.is_all(), "a scalar lifted into a list");
    assert_eq!(targets.include_labels["runhold.scope"], "edge");
    assert_eq!(targets.exclude_labels["runhold.prune.protect"], "true");
}

/// Go: `TestLoad_DigestRefreshNotifyDefaults`
#[test]
fn load_digest_refresh_notify_defaults() {
    let notify = loaded("").maintenance.digest_refresh.notify;
    assert_eq!(
        (notify.on_success, notify.on_change, notify.on_failure),
        (false, true, true)
    );
}

/// Go: `TestLoad_ImageScanNotifyDefaults`
#[test]
fn load_image_scan_notify_defaults() {
    let notify = loaded("").maintenance.image_scan.notify;
    assert_eq!((notify.on_success, notify.on_failure), (false, true));
}

/// Go: `TestLoad_ImageScanStaleAfterDefault`
#[test]
fn load_image_scan_stale_after_default() {
    assert_eq!(loaded("").maintenance.image_scan.stale_after, hours(72));
}

/// Go: `TestLoad_ImageScanStaleAfterZeroDisables`
#[test]
fn load_image_scan_stale_after_zero_disables() {
    let config = loaded("maintenance:\n  image_scan:\n    stale_after: 0\n");
    assert!(config.maintenance.image_scan.stale_after.is_zero());
}

/// Go: `TestLoad_ImageScanStaleAfterCustom`
#[test]
fn load_image_scan_stale_after_custom() {
    let config = loaded("maintenance:\n  image_scan:\n    stale_after: 24h\n");
    assert_eq!(config.maintenance.image_scan.stale_after, hours(24));
}

/// Go: `TestLoad_StaleAfterValidation`
#[test]
fn load_stale_after_validation() {
    refused_at(
        "maintenance:\n  image_scan:\n    stale_after: -1h\n",
        "maintenance.image_scan.stale_after",
    );
    for value in ["0", "-1m"] {
        refused_at(
            &format!("inventory:\n  completeness_stale_after: {value}\n"),
            "inventory.completeness_stale_after",
        );
    }
}

/// A refreshed service's rollout holds its run's slot for ten minutes unless configured, and a
/// timeout of zero or less is refused: it would release every slot at once.
#[test]
fn load_digest_refresh_rollout_timeout() {
    assert_eq!(
        loaded("").maintenance.digest_refresh.rollout_timeout,
        mins(10)
    );
    let config = loaded(
        "maintenance:
  digest_refresh:
    rollout_timeout: 3m
",
    );
    assert_eq!(config.maintenance.digest_refresh.rollout_timeout, mins(3));
    for value in ["0", "-1m"] {
        refused_at(
            &format!(
                "maintenance:
  digest_refresh:
    rollout_timeout: {value}
"
            ),
            "maintenance.digest_refresh.rollout_timeout",
        );
    }
}

/// Go: `TestLoad_InventoryCompletenessStaleAfterDefault`
#[test]
fn load_inventory_completeness_stale_after_default() {
    assert_eq!(loaded("").inventory.completeness_stale_after, mins(15));
}

/// Go: `TestLoad_InventoryCompletenessStaleAfterCustom`
#[test]
fn load_inventory_completeness_stale_after_custom() {
    let config = loaded("inventory:\n  completeness_stale_after: 30m\n");
    assert_eq!(config.inventory.completeness_stale_after, mins(30));
}

/// Go: `TestLoad_PruneNotifyReclaimedSpaceInvalidRejected`
#[test]
fn load_prune_notify_reclaimed_space_invalid_rejected() {
    let found = refused(
        "maintenance:\n  prune:\n    notify:\n      on_reclaimed_space_over: \"not-a-size\"\n",
    );
    assert_eq!(
        paths(&found),
        ["maintenance.prune.notify.on_reclaimed_space_over"]
    );
    assert_eq!(
        found[0].message,
        "\"not-a-size\": byte size \"not-a-size\": unrecognized unit"
    );
}
