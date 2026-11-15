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

//! Credentials removed from free text before it is stored or exported, and secrets from inspect
//! documents (`internal/redact`).

mod inspect;

use std::sync::LazyLock;

use regex::Regex;

use crate::pattern::compile;

pub use self::inspect::{InspectError, MARKER, config_data, inspect_env};

/// The userinfo of a URL embedded in text: up to the last `@` before the next white space or
/// quote, so a password with an unescaped `@` or `/` is removed whole. Go's `\s` is
/// `[\t\n\f\r ]`, spelled out since Rust's is Unicode.
static URL_USERINFO: LazyLock<Regex> = LazyLock::new(|| compile("://[^\t\n\x0C\r \"']*@"));

/// The value of a `ticket` query parameter, up to the next separator, fragment, white space,
/// quote or backslash (slog escapes a quote as `\"`).
static QUERY_TICKET: LazyLock<Regex> =
    LazyLock::new(|| compile("([?&]ticket=)[^&#\t\n\x0C\r \"'\\\\]*"));

/// Replaces the userinfo of every URL in `text` with `***`, keeping the scheme and host
/// (`redact.URLUserinfo`): `tcp://user:secret@host:2376` becomes `tcp://***@host:2376`.
#[must_use]
pub fn url_userinfo(text: &str) -> String {
    URL_USERINFO.replace_all(text, "://***@").into_owned()
}

/// Replaces the value of every `ticket` query parameter in `text` with `***`
/// (`redact.QueryTicket`).
#[must_use]
pub fn query_ticket(text: &str) -> String {
    QUERY_TICKET.replace_all(text, "${1}***").into_owned()
}

/// Every scrubber of this module (`redact.Credentials`): what free text from outside the
/// controller passes through before it is stored or exported.
#[must_use]
pub fn credentials(text: &str) -> String {
    query_ticket(&url_userinfo(text))
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Go: `TestURLUserinfo`
    #[test]
    fn url_userinfo_cases() {
        let cases = [
            (
                r#"Get "tcp://user:hunter2@host:2376/v1.47/_ping": dial tcp: refused"#,
                r#"Get "tcp://***@host:2376/v1.47/_ping": dial tcp: refused"#,
            ),
            (
                "https://token@registry.example",
                "https://***@registry.example",
            ),
            ("tcp://u:p@ss@host:2376", "tcp://***@host:2376"),
            ("tcp://u:pa/ss@host:2376", "tcp://***@host:2376"),
            (
                "Cannot connect to the Docker daemon at unix:///var/run/docker.sock",
                "Cannot connect to the Docker daemon at unix:///var/run/docker.sock",
            ),
            (
                "tcp://host:2376 refused for admin@example.com",
                "tcp://host:2376 refused for admin@example.com",
            ),
            ("a://x:y@h1 b://z@h2", "a://***@h1 b://***@h2"),
            ("", ""),
        ];
        for (input, want) in cases {
            assert_eq!(url_userinfo(input), want, "{input:?}");
        }
    }

    /// Go: `TestQueryTicket`
    #[test]
    fn query_ticket_cases() {
        let cases = [
            (
                "/api/stream/events?ticket=abc-DEF_123",
                "/api/stream/events?ticket=***",
            ),
            (
                "/api/stream/terminal?ticket=abc&containerId=c1",
                "/api/stream/terminal?ticket=***&containerId=c1",
            ),
            (
                "/api/stream/terminal?containerId=c1&ticket=abc",
                "/api/stream/terminal?containerId=c1&ticket=***",
            ),
            (
                r#"GET "wss://h/api/stream/events?ticket=abc": 401"#,
                r#"GET "wss://h/api/stream/events?ticket=***": 401"#,
            ),
            (
                r#"{"err":"Get \"wss://h/api/stream/events?ticket=abc\": 401"}"#,
                r#"{"err":"Get \"wss://h/api/stream/events?ticket=***\": 401"}"#,
            ),
            ("/x?ticket=abc#frag", "/x?ticket=***#frag"),
            ("/a?ticket=1 /b?ticket=2", "/a?ticket=*** /b?ticket=***"),
            ("the ticket=abc was rejected", "the ticket=abc was rejected"),
            ("/x?subticket=abc", "/x?subticket=abc"),
            ("", ""),
        ];
        for (input, want) in cases {
            assert_eq!(query_ticket(input), want, "{input:?}");
        }
    }

    /// Go: `TestCredentials_AppliesEveryScrubber`
    #[test]
    fn credentials_applies_every_scrubber() {
        assert_eq!(
            credentials("dial wss://u:p@host/api/stream/events?ticket=abc failed"),
            "dial wss://***@host/api/stream/events?ticket=*** failed"
        );
    }

    #[test]
    fn white_space_is_go_s() {
        // Go's \s stops at a tab, a form feed and the rest of [\t\n\f\r ], not at a vertical
        // tab or a non-ASCII space, which Rust's Unicode \s would.
        assert_eq!(url_userinfo("a://u\u{0b}p@h"), "a://***@h");
        assert_eq!(url_userinfo("a://u\u{a0}p@h"), "a://***@h");
        assert_eq!(url_userinfo("a://u\u{0c}p@h"), "a://u\u{0c}p@h");
    }
}
