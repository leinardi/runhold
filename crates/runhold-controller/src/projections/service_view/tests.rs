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

use super::*;

/// Go: `TestFlags`
#[test]
fn flags() {
    let managed = Some(r#"{"runhold.managed":"true"}"#);
    let cases: [(&str, Vec<&'static str>, Conditions<'_>, Vec<&str>); 3] = [
        (
            "managed and quiet",
            Vec::new(),
            Conditions {
                labels: managed,
                ..Conditions::default()
            },
            Vec::new(),
        ),
        (
            "every condition, in badge order",
            Vec::new(),
            Conditions {
                update_state: STATE_UPDATE_AVAILABLE,
                rollback: true,
                agent_offline: true,
                ..Conditions::default()
            },
            vec![
                "image-digest-drift",
                "rollback-detected",
                "unmanaged-resource",
                "agent-offline",
            ],
        ),
        (
            "base badges are kept and not repeated",
            vec!["orphaned-compose-container", "agent-offline"],
            Conditions {
                labels: managed,
                agent_offline: true,
                ..Conditions::default()
            },
            vec!["orphaned-compose-container", "agent-offline"],
        ),
    ];
    for (name, base, conditions, want) in cases {
        assert_eq!(super::flags(base, &conditions), want, "{name}");
    }
}
