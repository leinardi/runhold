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

use super::*;
use crate::notify::testing::{note, route};
use crate::notify::{EventName, Severity};

fn image_note(event: EventName, severity: Severity) -> Notification {
    Notification {
        severity,
        resource_type: "image".to_owned(),
        resource_id: "nginx:1.2.3".to_owned(),
        ..note(event)
    }
}

/// Go: `TestResolveChannels_ExplicitRouteGate`
#[test]
fn explicit_route_gate() {
    let cases = [
        (
            "a severity-only route does not catch a release",
            EventName::ReleaseMajorAvailable,
            Severity::Info,
            route("", "info", "", &["webhook"]),
            false,
        ),
        (
            "a resource-type-only route does not catch a release either",
            EventName::ReleaseMinorPatchAvailable,
            Severity::Info,
            route("", "", "image", &["webhook"]),
            false,
        ),
        (
            "a catch-all route does not catch a release",
            EventName::ReleaseMajorAvailable,
            Severity::Info,
            route("", "", "", &["webhook"]),
            false,
        ),
        (
            "a route that names the event does",
            EventName::ReleaseMajorAvailable,
            Severity::Info,
            route("release.major_available", "", "", &["webhook"]),
            true,
        ),
        (
            "naming the other release event is not naming this one",
            EventName::ReleaseMajorAvailable,
            Severity::Info,
            route("release.minor_patch_available", "", "", &["webhook"]),
            false,
        ),
        (
            "a wildcard route still catches everything else",
            EventName::ImageCheckStale,
            Severity::Warning,
            route("", "", "", &["webhook"]),
            true,
        ),
    ];
    for (name, event, severity, route, matched) in cases {
        let routes = [route];
        let send_to = resolve_channels(&routes, &image_note(event, severity));
        assert_eq!(send_to.is_some(), matched, "{name}");
        if let Some(send_to) = send_to {
            assert!(
                !send_to.is_empty(),
                "{name}: a matching route reported no channels"
            );
        }
    }
}

/// Go: `TestResolveChannels_FirstMatchWins`
#[test]
fn first_match_wins() {
    let routes = [
        route("digest_refresh.applied", "", "", &[]),
        route("", "", "", &["webhook"]),
    ];
    let note = Notification {
        resource_type: "service".to_owned(),
        ..note(EventName::DigestRefreshApplied)
    };

    let send_to = resolve_channels(&routes, &note).expect("the first route applies");

    assert!(send_to.is_empty(), "{send_to:?}");
}

/// Go: `TestResolveChannels_ExplicitRouteGateDoesNotDependOnSeverity`
#[test]
fn explicit_route_gate_does_not_depend_on_severity() {
    let routes = [route("", "warning", "", &["webhook"])];

    let send_to = resolve_channels(
        &routes,
        &image_note(EventName::ReleaseMajorAvailable, Severity::Warning),
    );

    assert!(send_to.is_none());
}
