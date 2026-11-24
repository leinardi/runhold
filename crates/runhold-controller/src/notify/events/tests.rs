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

use std::collections::HashSet;
use std::fmt::Write as _;

use super::*;

/// Go: `TestEventName_Emitted`
#[test]
fn every_event_is_emitted() {
    assert!(EVENT_NAMES.iter().all(|event| event.emitted()));
    assert_eq!(EVENT_NAMES.len(), 15);
}

/// Go: `TestEventName_RequiresExplicitRoute`
#[test]
fn only_releases_require_an_explicit_route() {
    for event in EVENT_NAMES {
        let explicit = matches!(
            event,
            EventName::ReleaseMajorAvailable | EventName::ReleaseMinorPatchAvailable
        );
        assert_eq!(event.requires_explicit_route(), explicit, "{event}");
    }
}

/// Go: `TestEventName_DefaultSeverity_ImageScanFailedAndImageCheckStale`
#[test]
fn default_severity_image_scan_failed_and_image_check_stale() {
    assert_eq!(
        EventName::ImageScanFailed.default_severity(),
        Severity::Critical
    );
    assert_eq!(
        EventName::ImageCheckStale.default_severity(),
        Severity::Warning
    );
}

/// Go: `TestEventName_ReleaseSeverity`
#[test]
fn release_severity_is_info() {
    for event in [
        EventName::ReleaseMajorAvailable,
        EventName::ReleaseMinorPatchAvailable,
    ] {
        assert_eq!(event.default_severity(), Severity::Info, "{event}");
    }
}

/// Go: `TestEventNames_AreUniqueAndNamed`
#[test]
fn event_names_are_unique_and_named() {
    let mut seen = HashSet::new();
    for event in EVENT_NAMES {
        assert!(!event.as_str().is_empty());
        assert!(seen.insert(event.as_str()), "{event} twice");
    }
}

/// Go: `TestEventNames_AreAllRoutableInConfig`
#[test]
#[expect(
    clippy::disallowed_methods,
    reason = "a test writes the config file the loader reads"
)]
fn event_names_are_all_routable_in_config() {
    let mut yaml = String::from("auth:\n  mode: none\nnotifications:\n  routes:\n");
    for event in EVENT_NAMES {
        let _ = writeln!(
            yaml,
            "    - match:\n        event: {event}\n      send_to: [ui-only]"
        );
    }
    let dir = tempfile::tempdir().expect("a temporary directory");
    let path = dir.path().join("runhold.yaml");
    std::fs::write(&path, yaml).expect("the config file");

    let loaded = crate::config::load(Some(&path), &[]);

    assert!(
        loaded.is_ok(),
        "{:?}",
        loaded.err().map(|error| error.to_string())
    );
}
