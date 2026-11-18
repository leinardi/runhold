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

//! The Go bearer test, ported.

use super::*;

/// Go: `TestToken`
#[test]
fn token_reads_the_bearer_credential() {
    for (name, header, want) in [
        ("canonical", "Bearer abc", Some("abc")),
        ("lower_case_scheme", "bearer abc", Some("abc")),
        ("upper_case_scheme", "BEARER abc", Some("abc")),
        ("mixed_case_scheme", "bEaReR abc", Some("abc")),
        ("padded_token", "Bearer   abc  ", Some("abc")),
        (
            "agent_credential",
            "Bearer agent-1:raw",
            Some("agent-1:raw"),
        ),
        ("empty", "", None),
        ("scheme_only", "Bearer", None),
        ("scheme_and_space", "Bearer ", None),
        ("scheme_and_blanks", "Bearer    ", None),
        ("basic_scheme", "Basic dXNlcjpwYXNz", None),
        ("scheme_prefix_only", "Bearerabc", None),
        ("longer_scheme", "Bearers abc", None),
    ] {
        assert_eq!(token(header.as_bytes()), want.map(str::as_bytes), "{name}");
    }
}
