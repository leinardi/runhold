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

//! Go's `validateNotifications`: windows that are not negative, the fields each enabled channel
//! needs to deliver, and routes that reference only known names, since a typo
//! (`digest-refresh.failed`) would otherwise make a route that never matches anything.

use config_layer::text::quote;

use super::{Report, quoted};

/// The canonical event names of `notifications.md`, the set `internal/notify` registers. A
/// `release.*` event is routed only by a route that names it.
const EVENTS: &[&str] = &[
    "digest_refresh.applied",
    "digest_refresh.skipped",
    "digest_refresh.failed",
    "image_scan.completed",
    "image_scan.failed",
    "image_check.stale",
    "release.major_available",
    "release.minor_patch_available",
    "prune.completed",
    "prune.threshold_exceeded",
    "prune.failed",
    "service.update_failed",
    "service.rolled_back",
    "agent.offline",
    "node.unhealthy",
];

const SEVERITIES: &[&str] = &["info", "warning", "critical"];

/// The channel kinds, and `ui-only`: no external delivery.
const CHANNELS: &[&str] = &["email", "webhook", "gotify", "apprise", "ui-only"];

pub(super) fn validate(report: &mut Report<'_>) {
    let notifications = &report.config().notifications;
    for (key, value) in [
        ("dedup_window", notifications.dedup_window),
        (
            "flap_suppression_window",
            notifications.flap_suppression_window,
        ),
    ] {
        if value.is_negative() {
            let message = format!("{}: must not be negative", quoted(value));
            report.push(&format!("notifications.{key}"), &[], message);
        }
    }
    // An unbounded history would let the dispatch table grow without limit.
    report.positive(
        "notifications.history_retention",
        notifications.history_retention,
    );
    report.positive(
        "notifications.history_prune_interval",
        notifications.history_prune_interval,
    );

    let channels = &notifications.channels;
    let email = &channels.email;
    if email.enabled && (email.smtp_host.is_empty() || email.from.is_empty() || email.to.is_empty())
    {
        report.push(
            "notifications.channels.email",
            &["notifications.channels.email.enabled"],
            "enabled requires smtp_host, from, and at least one to address",
        );
    }
    for (name, enabled, url) in [
        ("webhook", channels.webhook.enabled, &channels.webhook.url),
        ("gotify", channels.gotify.enabled, &channels.gotify.url),
        ("apprise", channels.apprise.enabled, &channels.apprise.url),
    ] {
        if enabled && url.is_empty() {
            let path = format!("notifications.channels.{name}");
            report.push(&path, &[&format!("{path}.enabled")], "enabled requires url");
        }
    }

    for (index, route) in notifications.routes.iter().enumerate() {
        let entry = format!("notifications.routes[{index}]");
        let event = &route.matcher.event;
        if !event.is_empty() && !EVENTS.contains(&event.as_str()) {
            let message = format!("unknown event {}", quote(event));
            report.push(&format!("{entry}.match.event"), &[], message);
        }
        let severity = &route.matcher.severity;
        if !severity.is_empty() && !SEVERITIES.contains(&severity.as_str()) {
            let message = format!("unknown severity {}", quote(severity));
            report.push(&format!("{entry}.match.severity"), &[], message);
        }
        for (position, name) in route.send_to.iter().enumerate() {
            if !CHANNELS.contains(&name.as_str()) {
                let path = format!("{entry}.send_to[{position}]");
                let message = format!("unknown channel {}", quote(name));
                report.push(&path, &[&format!("{entry}.send_to")], message);
            }
        }
    }
}
